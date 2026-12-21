package core

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"html/template"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Certificates are HTML pages rendered from a template the site's admins
// write. A certificate keeps the values it was issued with, so a later
// change to the exam does not rewrite one already handed out.

//go:embed certificate_default.html
var defaultCertificateHTML string

// DefaultCertificateTemplate is the id of the template installed with the site.
const DefaultCertificateTemplate = "Default Certificate"

const (
	maxCertificateTemplateLen = 200_000
	certDateLayout            = "02 Jan 2006"
)

func (c *Core) siteName() string {
	if c.opt.SiteName != "" {
		return c.opt.SiteName
	}
	return "Invigil"
}

// CertificateData is what a certificate template can print. The JSON names
// are the ones stored with each certificate.
type CertificateData struct {
	SiteName       string `json:"site_name"`
	StudentName    string `json:"student_name"`
	ExamTitle      string `json:"exam_title"`
	Score          string `json:"score"`
	MarksObtained  string `json:"marks_obtained"`
	TotalMarks     string `json:"total_marks"`
	PassPercentage string `json:"pass_percentage"`
	CompletionDate string `json:"completion_date"`
	ExamDuration   string `json:"exam_duration"`
	CertificateID  string `json:"certificate_id"`
	IssueDate      string `json:"issue_date"`
	ExpiryDate     string `json:"expiry_date"`
	PartnerName    string `json:"partner_name"`
	PartnerLogo    string `json:"partner_logo"`
}

// sampleCertificate fills a template for previews and for checking that a
// template renders.
func (c *Core) sampleCertificate() CertificateData {
	now := c.now()
	return CertificateData{
		SiteName: c.siteName(), StudentName: "Asha Example", ExamTitle: "Sample Examination", Score: "85",
		MarksObtained: "85", TotalMarks: "100", PassPercentage: "60", CompletionDate: now.Format(certDateLayout),
		ExamDuration: "60 minutes", CertificateID: "CERT-SAMPLE0000", IssueDate: now.Format(certDateLayout),
		ExpiryDate: now.AddDate(1, 0, 0).Format(certDateLayout), PartnerName: "", PartnerLogo: "",
	}
}

// renderCertificate fills a template. Values are escaped for where they
// land; the template's own markup is the admin's and is used as written.
func renderCertificate(html string, data CertificateData) (string, error) {
	t, err := template.New("certificate").Option("missingkey=error").Parse(html)
	if err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := t.Execute(&b, data); err != nil {
		return "", err
	}
	return b.String(), nil
}

// num prints a mark without a trailing ".0".
func num(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

// --- templates -------------------------------------------------------------

// CertificateTemplate is an editable certificate layout.
type CertificateTemplate struct {
	ID        string    `db:"id" json:"name"`
	HTML      string    `db:"html_template" json:"html_template"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
	ExamCount int       `db:"exam_count" json:"exam_count"`
}

// InstallDefaultCertificateTemplate adds the stock template if it is not
// there. An edited one is left alone.
func (c *Core) InstallDefaultCertificateTemplate() error {
	_, err := c.q.InsertCertTemplateIfMissing.Exec(DefaultCertificateTemplate, defaultCertificateHTML)
	return err
}

// CertificateTemplates lists the templates with their HTML, for staff.
func (c *Core) CertificateTemplates(u *models.User) ([]CertificateTemplate, error) {
	if err := staffOnly(u); err != nil {
		return nil, err
	}
	out := []CertificateTemplate{}
	err := c.q.QueryCertificateTemplates.Select(&out)
	return out, err
}

func adminOnly(u *models.User) error {
	if u == nil || !u.HasRole(models.RoleAdmin) {
		return Forbidden("")
	}
	return nil
}

// PreviewCertificateTemplate renders template HTML with sample values.
// Only admins write templates, so only they preview unsaved ones.
func (c *Core) PreviewCertificateTemplate(u *models.User, html string) (string, error) {
	if err := adminOnly(u); err != nil {
		return "", err
	}
	if len(html) > maxCertificateTemplateLen {
		return "", Invalid("The template is too long")
	}
	out, err := renderCertificate(html, c.sampleCertificate())
	if err != nil {
		return "", Invalid("Template error: %v", err)
	}
	return out, nil
}

// SaveCertificateTemplate creates or replaces a template. A template is a
// whole HTML page shown to candidates, so writing one is for admins only.
// It must render with sample values before it is stored.
func (c *Core) SaveCertificateTemplate(u *models.User, id, html string) (*CertificateTemplate, error) {
	if err := adminOnly(u); err != nil {
		return nil, err
	}
	id = strings.TrimSpace(id)
	if id == "" || len(id) > 140 || strings.ContainsAny(id, "/\\<>\"'") {
		return nil, Invalid("Give the template a plain name")
	}
	if strings.TrimSpace(html) == "" {
		return nil, Invalid("The template is empty")
	}
	if _, err := c.PreviewCertificateTemplate(u, html); err != nil {
		return nil, err
	}
	tr := c.track("certificate_template", "save_certificate_template", id)
	if _, err := c.q.UpsertCertificateTemplate.Exec(id, html); err != nil {
		return nil, err
	}
	tr.done(nil)
	var t CertificateTemplate
	if err := c.q.GetCertificateTemplate.Get(&t, id); err != nil {
		return nil, notFoundOr(err, "Certificate template")
	}
	return &t, nil
}

// DeleteCertificateTemplate removes a template no exam uses. Certificates
// already issued from it fall back to the stock layout.
func (c *Core) DeleteCertificateTemplate(u *models.User, id string) error {
	if err := adminOnly(u); err != nil {
		return err
	}
	var t CertificateTemplate
	if err := c.q.GetCertificateTemplate.Get(&t, id); err != nil {
		return notFoundOr(err, "Certificate template")
	}
	tr := c.track("certificate_template", "delete_certificate_template", id)
	res, err := c.q.DeleteCertificateTemplate.Exec(id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return Conflict("An exam still uses this template")
	}
	tr.done(nil)
	return nil
}

// --- certificates ----------------------------------------------------------

// Certificate is an issued certificate.
type Certificate struct {
	ID            string          `db:"id" json:"name"`
	ExamID        string          `db:"exam_id" json:"exam"`
	ScheduleID    string          `db:"schedule_id" json:"exam_schedule"`
	SubmissionID  string          `db:"submission_id" json:"exam_submission"`
	CandidateID   int64           `db:"candidate_id" json:"-"`
	CandidateName string          `db:"candidate_name" json:"candidate_name"`
	IssueDate     time.Time       `db:"issue_date" json:"issue_date"`
	ExpiryDate    *time.Time      `db:"expiry_date" json:"expiry_date"`
	TemplateID    *string         `db:"certificate_template_id" json:"certificate_template"`
	SavedParams   json.RawMessage `db:"saved_params" json:"-"`
	EmailSentAt   *time.Time      `db:"email_sent_at" json:"email_sent_at"`
	CreatedAt     time.Time       `db:"created_at" json:"created_at"`
	ExamTitle     string          `db:"exam_title" json:"exam_title"`
	PartnerID     *string         `db:"partner_id" json:"partner"`
	TeamID        *string         `db:"team_id" json:"team"`
	Candidate     string          `db:"candidate" json:"candidate"`
	Total         int             `db:"total" json:"-"`
}

// Expired reports whether the certificate's validity ran out before now.
func (ct *Certificate) Expired(now time.Time) bool {
	if ct.ExpiryDate == nil {
		return false
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return ct.ExpiryDate.Before(today)
}

func (c *Core) getCertificate(id string) (*Certificate, error) {
	var ct Certificate
	if err := c.q.GetCertificate.Get(&ct, strings.TrimSpace(id)); err != nil {
		return nil, notFoundOr(err, "Certificate")
	}
	return &ct, nil
}

// certIDAlphabet leaves out the characters people misread (0/O, 1/I/L).
const certIDAlphabet = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"

func newCertificateID() string {
	raw := NewToken()
	b := make([]byte, 12)
	for i := range b {
		b[i] = certIDAlphabet[int(raw[i])%len(certIDAlphabet)]
	}
	return "CERT-" + string(b)
}

// IssueResult counts what IssueCertificates did.
type IssueResult struct {
	Issued int `json:"issued"`
	// Emailed is how many of the issued certificates were mailed out.
	Emailed int `json:"emailed"`
}

// IssueCertificates gives a certificate to every candidate of a schedule
// who passed and has none yet, and emails each a link to it. The exam must
// have certification turned on and a template chosen.
func (c *Core) IssueCertificates(sc Scope, schedule string) (r0 IssueResult, err error) {
	defer func() {
		if r0.Issued > 0 || r0.Emailed > 0 {
			c.event("schedule", "send_certificates", schedule, map[string]any{"issued": r0.Issued, "emailed": r0.Emailed})
		}
	}()
	var res IssueResult
	s, err := c.GetSchedule(sc, schedule)
	if err != nil {
		return res, err
	}
	exam, err := c.getExam(s.ExamID)
	if err != nil {
		return res, err
	}
	if !exam.EnableCertification {
		return res, Invalid("This exam does not issue certificates")
	}
	if exam.CertificateTemplateID == nil {
		return res, Invalid("Choose a certificate template for this exam first")
	}
	// Papers whose time ran out are closed and scored before we look.
	c.sweepBeforeShowing()
	partnerName, partnerLogo := "", ""
	if exam.PartnerID != nil {
		if p, err := c.GetPartner(*exam.PartnerID); err == nil {
			partnerName, partnerLogo = p.ID, p.Logo
		}
	}

	var passed []struct {
		ID            string     `db:"id"`
		CandidateID   int64      `db:"candidate_id"`
		TotalMarks    float64    `db:"total_marks"`
		SubmittedTime *time.Time `db:"exam_submitted_time"`
		Candidate     string     `db:"candidate"`
		CandidateName string     `db:"candidate_name"`
	}
	if err := c.q.QueryCertifiableSubmissions.Select(&passed, s.ID); err != nil {
		return res, err
	}
	now := c.now()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	var expiry *time.Time
	if exam.Expiry > 0 {
		e := today.AddDate(exam.Expiry, 0, 0)
		expiry = &e
	}
	for _, p := range passed {
		id := newCertificateID()
		score := "0"
		if exam.TotalMarks > 0 {
			score = strconv.FormatFloat(p.TotalMarks/float64(exam.TotalMarks)*100, 'f', 2, 64)
			score = strings.TrimSuffix(strings.TrimRight(score, "0"), ".")
		}
		done := now
		if p.SubmittedTime != nil {
			done = *p.SubmittedTime
		}
		data := CertificateData{
			SiteName: c.siteName(), StudentName: p.CandidateName, ExamTitle: exam.Title, Score: score,
			MarksObtained: num(p.TotalMarks), TotalMarks: strconv.Itoa(exam.TotalMarks), PassPercentage: num(exam.PassPercentage),
			CompletionDate: done.UTC().Format(certDateLayout), ExamDuration: strconv.Itoa(exam.Duration) + " minutes",
			CertificateID: id, IssueDate: today.Format(certDateLayout), PartnerName: partnerName, PartnerLogo: partnerLogo,
		}
		if expiry != nil {
			data.ExpiryDate = expiry.Format(certDateLayout)
		}
		params, err := json.Marshal(data)
		if err != nil {
			return res, err
		}
		r, err := c.q.InsertCertificate.Exec(id, exam.ID, s.ID, p.ID, p.CandidateID, p.CandidateName, today, expiry,
			exam.CertificateTemplateID, params, c.now())
		if err != nil {
			return res, err
		}
		if n, _ := r.RowsAffected(); n == 0 {
			continue // someone else issued it meanwhile
		}
		res.Issued++
		if err := c.mailCertificate(id, p.Candidate, p.CandidateName, exam.Title); err != nil {
			return res, err
		}
		res.Emailed++
	}
	return res, nil
}

// mailCertificate queues the email carrying the certificate's link.
func (c *Core) mailCertificate(id, email, name, examTitle string) error {
	subject, body, err := c.RenderEmail(TplCertificate, map[string]any{
		"SiteName": c.siteName(), "Name": name, "ExamName": examTitle,
		"Link": c.opt.RootURL + "/certificate/" + id,
	})
	if err != nil {
		return err
	}
	if _, err := c.queueEmail(email, subject, body, &id); err != nil {
		return err
	}
	_, err = c.q.SetCertificateEmailed.Exec(id, c.now())
	return err
}

// ResendCertificate emails a certificate's link to its holder again.
func (c *Core) ResendCertificate(u *models.User, id string) error {
	if err := staffOnly(u); err != nil {
		return err
	}
	ct, err := c.getCertificate(id)
	if err != nil {
		return err
	}
	if err := c.mailCertificate(ct.ID, ct.Candidate, ct.CandidateName, ct.ExamTitle); err != nil {
		return err
	}
	c.event("certificate", "resend_certificate", ct.ID, nil)
	return nil
}

// QueryCertificates lists issued certificates for staff, newest first.
func (c *Core) QueryCertificates(u *models.User, search string, sort Sort, offset, limit int) ([]Certificate, int, error) {
	if err := staffOnly(u); err != nil {
		return nil, 0, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := []Certificate{}
	by, dir := sort.args("name", "candidate", "exam", "issued", "expires", "emailed")
	if err := c.q.QueryCertificates.Select(&out, strings.TrimSpace(search), max(offset, 0), limit, by, dir); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// CertificatePage renders a certificate for its holder, staff, or a member
// of the partner the exam belongs to.
func (c *Core) CertificatePage(u *models.User, id string) (string, error) {
	if u == nil {
		return "", Forbidden("")
	}
	ct, err := c.getCertificate(id)
	if err != nil {
		return "", err
	}
	ownPartner := ct.PartnerID != nil && u.PartnerID != "" && u.PartnerID == *ct.PartnerID
	if u.ID != ct.CandidateID && !seesResultsOf(u, ct.TeamID) && !ownPartner {
		// Whether an id exists is not told to someone who may not see it.
		return "", NotFound("Certificate")
	}
	return c.certificateHTML(ct)
}

// certificateHTML renders a certificate from its template and the values it
// was issued with.
func (c *Core) certificateHTML(ct *Certificate) (string, error) {
	var data CertificateData
	if err := json.Unmarshal(ct.SavedParams, &data); err != nil {
		return "", err
	}
	html := defaultCertificateHTML
	if ct.TemplateID != nil {
		var t CertificateTemplate
		if err := c.q.GetCertificateTemplate.Get(&t, *ct.TemplateID); err == nil {
			html = t.HTML
		}
	}
	out, err := renderCertificate(html, data)
	if err != nil {
		// A template broken after issue must not take certificates down.
		return renderCertificate(defaultCertificateHTML, data)
	}
	return out, nil
}

// SubmissionCertificate returns the id of the certificate issued for a
// submission, or "".
func (c *Core) submissionCertificate(submission string) string {
	var id string
	if err := c.q.GetSubmissionCertificateID.Get(&id, submission); err != nil {
		return ""
	}
	return id
}

// --- verification ----------------------------------------------------------

// Verification results.
const (
	VerifyValid    = "Valid"
	VerifyExpired  = "Expired"
	VerifyNotFound = "Not Found"
)

const verificationsPerMinute = 20

// Verification is the answer to "is this certificate genuine?".
type Verification struct {
	Found         bool   `json:"found"`
	Error         string `json:"error,omitempty"`
	ID            string `json:"id,omitempty"`
	CandidateName string `json:"candidate_name,omitempty"`
	ExamTitle     string `json:"exam_title,omitempty"`
	IssueDate     string `json:"issue_date,omitempty"`
	ExpiryDate    string `json:"expiry_date,omitempty"`
	IsExpired     bool   `json:"is_expired"`
	PartnerName   string `json:"partner_name,omitempty"`
	PartnerLogo   string `json:"partner_logo,omitempty"`
}

// VerifyCertificate looks a certificate id up for a signed-in user and
// records the request. It tells the holder's name and the exam, which is
// what a printed certificate already shows.
func (c *Core) VerifyCertificate(u *models.User, id, ip string) (*Verification, error) {
	if u == nil {
		return nil, Forbidden("")
	}
	id = strings.ToUpper(strings.TrimSpace(id))
	if id == "" {
		return nil, Invalid("Certificate ID is required.")
	}
	if len(id) > 64 {
		return nil, Invalid("That is not a certificate ID.")
	}
	// Ids are random, but nobody needs to try them by the thousand.
	if !c.limit.Allow("verify:"+strconv.FormatInt(u.ID, 10), verificationsPerMinute, time.Minute) {
		return nil, TooMany()
	}
	now := c.now()
	ct, err := c.getCertificate(id)
	if ErrCode(err) == 404 {
		if _, err := c.q.InsertCertificateVerification.Exec(id, u.ID, VerifyNotFound, ip, "", "", nil, nil, now); err != nil {
			return nil, err
		}
		return &Verification{Error: "No certificate found with this ID."}, nil
	}
	if err != nil {
		return nil, err
	}
	v := &Verification{
		Found: true, ID: ct.ID, CandidateName: ct.CandidateName, ExamTitle: ct.ExamTitle,
		IssueDate: ct.IssueDate.Format(certDateLayout), IsExpired: ct.Expired(now),
	}
	if ct.ExpiryDate != nil {
		v.ExpiryDate = ct.ExpiryDate.Format(certDateLayout)
	}
	if ct.PartnerID != nil {
		if p, err := c.GetPartner(*ct.PartnerID); err == nil {
			v.PartnerName, v.PartnerLogo = p.ID, p.Logo
		}
	}
	result := VerifyValid
	if v.IsExpired {
		result = VerifyExpired
	}
	_, err = c.q.InsertCertificateVerification.Exec(ct.ID, u.ID, result, ip, ct.CandidateName, ct.ExamTitle,
		ct.IssueDate, ct.ExpiryDate, now)
	if err != nil {
		return nil, err
	}
	return v, nil
}

// VerificationLog is one recorded verification request.
type VerificationLog struct {
	ID            int64     `db:"id" json:"id"`
	CertificateID string    `db:"certificate_id" json:"certificate_id"`
	Result        string    `db:"result" json:"result"`
	IPAddress     string    `db:"ip_address" json:"ip_address"`
	CandidateName string    `db:"candidate_name" json:"candidate_name"`
	ExamTitle     string    `db:"exam_title" json:"exam_title"`
	CreatedAt     time.Time `db:"created_at" json:"created_at"`
	VerifiedBy    string    `db:"verified_by" json:"verified_by"`
	Total         int       `db:"total" json:"-"`
}

// VerificationFilter narrows and orders the verification log. Result is
// one of the Verify* results.
type VerificationFilter struct {
	Search string
	Result string
	Sort   Sort
}

// CertificateVerifications lists verification requests for staff, newest
// first.
func (c *Core) CertificateVerifications(u *models.User, f VerificationFilter, offset, limit int) ([]VerificationLog, int, error) {
	if err := staffOnly(u); err != nil {
		return nil, 0, err
	}
	if !oneOf(f.Result, "", VerifyValid, VerifyExpired, VerifyNotFound) {
		return nil, 0, Invalid("Unknown result: %s", f.Result)
	}
	by, dir := f.Sort.args("when", "certificate", "result", "candidate", "exam", "verified_by")
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := []VerificationLog{}
	if err := c.q.QueryCertificateVerifications.Select(&out, max(offset, 0), limit, strings.TrimSpace(f.Search), f.Result, by, dir); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}
