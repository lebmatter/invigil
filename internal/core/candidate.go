package core

import (
	"errors"
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"
	"github.com/microcosm-cc/bluemonday"

	"github.com/lebmatter/invigil/models"
)

// displayTime is how dates are shown on the candidate pages.
const displayTime = "02 Jan 2006, 15:04"

var textPolicy = bluemonday.StrictPolicy()

// shortText turns rich text into a plain-text summary of at most max
// characters.
func shortText(richText string, max int) string {
	text := strings.Join(strings.Fields(html.UnescapeString(textPolicy.Sanitize(richText))), " ")
	if r := []rune(text); len(r) > max {
		text = strings.TrimSpace(string(r[:max-1])) + "…"
	}
	return text
}

// --- joining a schedule ----------------------------------------------------

// Offer is a schedule as shown to someone who may join it: through an
// invite link, or the public registration page.
type Offer struct {
	// Valid is false when the schedule cannot be joined; Message says why.
	Valid    bool
	Message  string
	Schedule *models.Schedule
	Exam     *models.Exam
	Status   string
	// Registered is true when the user already holds a place.
	Registered bool
}

// holdsPlace reports whether the user has a registration on the schedule
// that was not cancelled. A finished or terminated attempt counts: nobody
// gets a second attempt by following the link again.
func (c *Core) holdsPlace(s *models.Schedule, userID int64) (bool, error) {
	var existing []struct {
		ID     string `db:"id"`
		Status string `db:"status"`
	}
	if err := c.q.GetCandidateRegistrations.Select(&existing, s.ID, userID); err != nil {
		return false, err
	}
	for _, e := range existing {
		if e.Status != models.SubCancelled {
			return true, nil
		}
	}
	return false, nil
}

func (c *Core) offer(u *models.User, code string, public bool) (*Offer, error) {
	s, err := c.GetScheduleByUUID(code)
	if err != nil {
		var ce *Error
		if errors.As(err, &ce) && ce.Code == 404 {
			if public {
				return &Offer{Message: "Invalid schedule link."}, nil
			}
			return &Offer{Message: "Invalid invitation link. The invitation code could not be found."}, nil
		}
		return nil, err
	}
	exam, err := c.getExam(s.ExamID)
	if err != nil {
		return nil, err
	}
	if public && !exam.IsPublic {
		return &Offer{Message: "This exam is not available for public registration."}, nil
	}
	if s.Status == models.StatusCompleted {
		return &Offer{Message: "This exam schedule has already been completed."}, nil
	}
	o := &Offer{Valid: true, Schedule: s, Exam: exam, Status: s.Status}
	if o.Registered, err = c.holdsPlace(s, u.ID); err != nil {
		return nil, err
	}
	return o, nil
}

// Invitation describes the schedule behind an invite code. The code is the
// credential: whoever has the link may join, public exam or not.
func (c *Core) Invitation(u *models.User, code string) (*Offer, error) {
	return c.offer(u, code, false)
}

// Registration describes a public exam's schedule on its registration page.
func (c *Core) Registration(u *models.User, code string) (*Offer, error) {
	return c.offer(u, code, true)
}

// join registers the user on an offer. It reports false when they were
// registered already.
func (c *Core) join(u *models.User, o *Offer) (bool, error) {
	if !o.Valid {
		return false, Invalid("%s", o.Message)
	}
	if o.Registered {
		return false, nil
	}
	// A paid place is given by the payment, never by asking for it.
	if o.Exam.EnablePayment && o.Exam.Price > 0 {
		return false, Forbidden("This exam requires payment to register.")
	}
	return c.register(o.Schedule, u.ID, nil)
}

// AcceptInvitation registers the user on the schedule behind an invite
// code. It reports false when they were registered already.
func (c *Core) AcceptInvitation(u *models.User, code string) (bool, error) {
	o, err := c.Invitation(u, code)
	if err != nil {
		return false, err
	}
	return c.join(u, o)
}

// RegisterFree registers the user for a schedule of a free public exam.
func (c *Core) RegisterFree(u *models.User, code string) (bool, error) {
	o, err := c.Registration(u, code)
	if err != nil {
		return false, err
	}
	return c.join(u, o)
}

// --- open exams ------------------------------------------------------------

// OpenSchedule is one date on which an open exam can be taken.
type OpenSchedule struct {
	ShortUUID    string
	Start        string
	ScheduleType string
	Badge        string
}

// OpenExam is a public exam with the schedules still open for registration.
type OpenExam struct {
	Title, Description, QuestionType, Image string
	Duration                                int
	Paid                                    bool
	Price                                   float64
	Schedules                               []OpenSchedule
	// First is the earliest start among Schedules, and When says it for a
	// card: the date and time of the only schedule, or the first date.
	First time.Time
	When  string
}

// OpenExams lists public exams that can be registered for now: every
// Fixed schedule that has not started, and every Flexible one whose window
// is still open.
func (c *Core) OpenExams() ([]OpenExam, error) {
	now := c.now()
	var scheds []models.Schedule
	if err := c.q.QueryPublicSchedules.Select(&scheds, now); err != nil {
		return nil, err
	}
	out := []OpenExam{}
	at := map[string]int{}
	for i := range scheds {
		s := &scheds[i]
		status := s.StatusAt(now, 0)
		if status == models.StatusCompleted || s.ScheduleType == models.ScheduleFixed && status != models.StatusUpcoming {
			continue
		}
		idx, ok := at[s.ExamID]
		if !ok {
			exam, err := c.getExam(s.ExamID)
			if err != nil {
				return nil, err
			}
			out = append(out, OpenExam{
				Title: exam.Title, Description: shortText(exam.Description, 160), QuestionType: exam.QuestionType,
				Image: exam.Image, Duration: exam.Duration, Paid: exam.EnablePayment && exam.Price > 0, Price: exam.Price,
			})
			idx = len(out) - 1
			at[s.ExamID] = idx
		}
		badge := s.Badge
		if badge == "" {
			badge = "Exam"
		}
		out[idx].Schedules = append(out[idx].Schedules, OpenSchedule{
			ShortUUID: s.ShortUUID, Start: s.StartDateTime.In(c.Location()).Format(displayTime), ScheduleType: s.ScheduleType, Badge: badge,
		})
		if out[idx].First.IsZero() || s.StartDateTime.Time.Before(out[idx].First) {
			out[idx].First = s.StartDateTime.Time
		}
	}
	for i := range out {
		first := out[i].First.In(c.Location())
		if len(out[i].Schedules) == 1 {
			out[i].When = first.Format("Mon, 2 Jan · 15:04")
		} else {
			out[i].When = "From " + first.Format("2 Jan")
		}
	}
	return out, nil
}

// --- dashboard -------------------------------------------------------------

// DashCard is one card on the dashboard: an exam to take, or (for
// examiners) a session to proctor or evaluate.
type DashCard struct {
	Kind             string // exam, proctor, evaluate
	BadgeLabel       string
	RoleLabel        string
	RoleClass        string
	SubmissionStatus string
	Title            string
	Description      string
	StartTime        time.Time
	StartDisplay     string
	ScheduleType     string
	Duration         string
	FlexibleNote     string
	Certificate      bool
	// RequireSEB: the exam is taken in Safe Exam Browser.
	RequireSEB bool

	// A card has an action (a link), or a status, or neither.
	ActionLink     string
	ActionText     string
	ActionDisabled string // why the action cannot be used now, if it cannot
	StatusLabel    string
	StatusClass    string
}

// PastExam is a finished (or missed) exam in the candidate's history.
type PastExam struct {
	Submission   string
	ExamTitle    string
	StartTime    time.Time
	StartDisplay string
	ScheduleType string
	Status       string
	ResultStatus string
	// ShowResult is true when the score may be shown to the candidate.
	ShowResult  bool
	Leaderboard bool
	// Certificate is the id of the certificate issued for this attempt.
	Certificate string
}

// Page describes one page of a longer list.
type Page struct {
	Total, Page, PageSize, TotalPages int
}

func (p Page) HasPrev() bool { return p.Page > 1 }
func (p Page) HasNext() bool { return p.Page < p.TotalPages }

// From and To are the positions of the first and last rows on the page.
func (p Page) From() int { return (p.Page-1)*p.PageSize + 1 }
func (p Page) To() int   { return min(p.Page*p.PageSize, p.Total) }

// Dashboard is a user's own exams: live, upcoming and past.
type Dashboard struct {
	Live, Upcoming []DashCard
	// LiveFixed is true when a fixed-time exam is waiting for the candidate
	// right now; the page sends them to it.
	LiveFixed bool
	Past      []PastExam
	PastPage  Page
}

const pastPageSize = 20

// CandidateDashboard builds the candidate's side of the dashboard.
// Submissions whose time has run out are closed on the way.
func (c *Core) CandidateDashboard(u *models.User, pastPage int) (*Dashboard, error) {
	var subs []models.Submission
	err := c.q.QueryCandidateSubmissions.Select(&subs, u.ID, pq.Array([]string{
		models.SubRegistered, models.SubStarted, models.SubSubmitted, models.SubTerminated, models.SubNotAttempted}))
	if err != nil {
		return nil, err
	}
	now := c.now()
	d := &Dashboard{Live: []DashCard{}, Upcoming: []DashCard{}, Past: []PastExam{}}
	exams := map[string]*models.Exam{}
	certs := map[string]string{}
	var issued []struct {
		Submission string `db:"submission_id"`
		ID         string `db:"id"`
	}
	if err := c.q.QueryCandidateCertificates.Select(&issued, u.ID); err != nil {
		return nil, err
	}
	for _, r := range issued {
		certs[r.Submission] = r.ID
	}

	for i := range subs {
		sub := &subs[i]
		s, err := c.getSchedule(sub.ScheduleID)
		if err != nil {
			return nil, err
		}
		if _, err := c.expire(sub, s); err != nil {
			return nil, err
		}
		exam := exams[sub.ExamID]
		if exam == nil {
			if exam, err = c.getExam(sub.ExamID); err != nil {
				return nil, err
			}
			exams[sub.ExamID] = exam
		}
		status := s.StatusAt(now, sub.AdditionalTimeGiven)

		if !sub.Open() || status == models.StatusCompleted {
			show, _ := scoreVisible(exam, sub, s, now.In(c.Location()))
			d.Past = append(d.Past, PastExam{
				Submission: sub.ID, ExamTitle: exam.Title, StartTime: s.StartDateTime.Time,
				StartDisplay: s.StartDateTime.In(c.Location()).Format(displayTime), ScheduleType: s.ScheduleType,
				Status: sub.Status, ResultStatus: sub.ResultStatus, ShowResult: show,
				Leaderboard: show && exam.Leaderboard != "" && exam.Leaderboard != "No Leaderboard",
				Certificate: certs[sub.ID],
			})
			continue
		}

		card := DashCard{
			Kind: "exam", BadgeLabel: s.Badge, SubmissionStatus: sub.Status, Title: exam.Title,
			Description: shortText(exam.Description, 160), StartTime: s.StartDateTime.Time,
			StartDisplay: s.StartDateTime.In(c.Location()).Format(displayTime), ScheduleType: s.ScheduleType,
			Duration: fmt.Sprintf("%d min", s.Duration), Certificate: exam.EnableCertification,
			RequireSEB: exam.RequireSEB,
		}
		if card.BadgeLabel == "" {
			card.BadgeLabel = "Exam"
		}
		if s.ScheduleType == models.ScheduleFlexible {
			end := s.End().Add(time.Duration(sub.AdditionalTimeGiven) * time.Minute)
			card.FlexibleNote = "Finish before " + end.In(c.Location()).Format("02 Jan, 15:04")
		}
		if status == models.StatusUpcoming {
			d.Upcoming = append(d.Upcoming, card)
			continue
		}
		card.ActionLink, card.ActionText = "/exam", "Start Exam"
		if sub.Status == models.SubStarted {
			card.ActionText = "Continue Exam"
		}
		if exam.RequireSEB {
			// The exam page offers to open it in SEB.
			card.ActionText += " in Safe Exam Browser"
		}
		if s.ScheduleType == models.ScheduleFixed {
			d.LiveFixed = true
		}
		d.Live = append(d.Live, card)
	}

	// An exam under way first, then fixed sittings waiting to start, then
	// flexible ones; each group by start time.
	rank := func(c *DashCard) int {
		switch {
		case c.ScheduleType != models.ScheduleFixed:
			return 2
		case c.SubmissionStatus == models.SubStarted:
			return 0
		}
		return 1
	}
	sort.SliceStable(d.Live, func(i, j int) bool {
		a, b := &d.Live[i], &d.Live[j]
		if rank(a) != rank(b) {
			return rank(a) < rank(b)
		}
		return a.StartTime.Before(b.StartTime)
	})
	// With a fixed sitting live, the exam page serves that one: the others
	// have to wait.
	if d.LiveFixed {
		for i := 1; i < len(d.Live); i++ {
			d.Live[i].ActionDisabled = "Finish your active exam first"
		}
	}
	sort.SliceStable(d.Upcoming, func(i, j int) bool { return d.Upcoming[i].StartTime.Before(d.Upcoming[j].StartTime) })
	sort.SliceStable(d.Past, func(i, j int) bool { return d.Past[i].StartTime.After(d.Past[j].StartTime) })

	total := len(d.Past)
	pages := (total + pastPageSize - 1) / pastPageSize
	pastPage = max(1, min(pastPage, max(pages, 1)))
	d.PastPage = Page{Total: total, Page: pastPage, PageSize: pastPageSize, TotalPages: pages}
	d.Past = d.Past[min((pastPage-1)*pastPageSize, total):min(pastPage*pastPageSize, total)]
	return d, nil
}
