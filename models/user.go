// Package models holds the data structures shared across Invigil.
package models

import (
	"encoding/json"
	"time"

	"github.com/lib/pq"
)

// Roles a user can hold.
const (
	RoleAdmin     = "admin"
	RoleManager   = "manager"
	RolePartner   = "partner"
	RoleProctor   = "proctor"
	RoleEvaluator = "evaluator"
	RoleCandidate = "candidate"
)

// AllRoles lists every valid role.
var AllRoles = []string{RoleAdmin, RoleManager, RolePartner, RoleProctor, RoleEvaluator, RoleCandidate}

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool {
	for _, v := range AllRoles {
		if v == r {
			return true
		}
	}
	return false
}

// User is an account. PasswordHash and OIDCSubject never leave the server.
type User struct {
	ID           int64          `db:"id" json:"id"`
	Email        string         `db:"email" json:"email"`
	FirstName    string         `db:"first_name" json:"first_name"`
	LastName     string         `db:"last_name" json:"last_name"`
	FullName     string         `db:"full_name" json:"full_name"`
	PasswordHash string         `db:"password_hash" json:"-"`
	OIDCSubject  string         `db:"oidc_subject" json:"-"`
	Enabled      bool           `db:"enabled" json:"enabled"`
	LastLogin    *time.Time     `db:"last_login" json:"last_login"`
	CreatedAt    time.Time      `db:"created_at" json:"created_at"`
	UpdatedAt    time.Time      `db:"updated_at" json:"updated_at"`
	Roles        pq.StringArray `db:"roles" json:"roles"`
	PartnerID    string         `db:"partner_id" json:"partner"`
	// Teams are the exam teams the user manages. QuestionTeams and
	// ResultTeams add the teams that share their questions or results
	// with one of those.
	Teams         pq.StringArray `db:"teams" json:"teams"`
	QuestionTeams pq.StringArray `db:"question_teams" json:"-"`
	ResultTeams   pq.StringArray `db:"result_teams" json:"-"`

	// Total is the unpaginated row count, set by list queries.
	Total int `db:"total" json:"-"`
}

// HasRole reports whether the user holds any of the given roles.
func (u *User) HasRole(roles ...string) bool {
	if u == nil {
		return false
	}
	for _, have := range u.Roles {
		for _, want := range roles {
			if have == want {
				return true
			}
		}
	}
	return false
}

// IsStaff reports whether the user is an admin or a manager. An admin runs
// the whole installation; what a manager may touch is narrowed by their
// exam teams (see core.Scope).
func (u *User) IsStaff() bool { return u.HasRole(RoleAdmin, RoleManager) }

// OnlyCandidate reports whether the user is signed in and only sits exams:
// no role that runs, proctors or marks them. Such a user has My exams in
// place of the dashboard, and no studio, calendar or admin.
func (u *User) OnlyCandidate() bool {
	return u != nil && !u.HasRole(RoleAdmin, RoleManager, RolePartner, RoleProctor, RoleEvaluator)
}

// Settings are the admin-editable application settings. Integration
// sections are pointers so an installation that only uses the config file
// keeps inheriting its values until an admin saves that section.
type Settings struct {
	// AllowedEmailDomains restricts new accounts to these domains. Empty allows any.
	AllowedEmailDomains []string `json:"allowed_email_domains"`
	// AllowSignup opens /signup, where anyone can make a candidate account
	// for an address they can read mail at. Off unless an admin turns it on.
	AllowSignup       bool   `json:"allow_signup"`
	LinkedinShareText string `json:"linkedin_share_text"`
	XShareText        string `json:"x_share_text"`
	DefaultTextModel  string `json:"default_text_model"`
	DefaultImageModel string `json:"default_image_model"`
	// RecordingRetentionDays is how many days after an attempt its
	// webcam and screen recordings are deleted. 0 means the default, a
	// year (DefaultRecordingRetentionDays).
	RecordingRetentionDays int `json:"recording_retention_days"`
	// OutboxRetentionDays is how many days after it was queued a message
	// that was sent or given up on is deleted from the outbox. 0 means the
	// default, 90 days (DefaultOutboxRetentionDays).
	OutboxRetentionDays int `json:"outbox_retention_days"`

	// Site is the name, look and defaults of this installation (Admin >
	// Settings > App). Empty fields fall back to the config file.
	Site SiteSettings `json:"site"`

	Email    *EmailSettings    `json:"email,omitempty"`
	Storage  *StorageSettings  `json:"storage,omitempty"`
	OIDC     *OIDCSettings     `json:"oidc,omitempty"`
	AI       *AISettings       `json:"ai,omitempty"`
	Payments *PaymentsSettings `json:"payments,omitempty"`
}

// RetentionDays is the recording retention in effect.
func (s Settings) RetentionDays() int {
	if s.RecordingRetentionDays <= 0 {
		return DefaultRecordingRetentionDays
	}
	return s.RecordingRetentionDays
}

// OutboxRetention is the outbox retention in effect, in days.
func (s Settings) OutboxRetention() int {
	if s.OutboxRetentionDays <= 0 {
		return DefaultOutboxRetentionDays
	}
	return s.OutboxRetentionDays
}

// Theme modes a site can open in before a visitor picks one.
const (
	ThemeLight  = "light"
	ThemeDark   = "dark"
	ThemeSystem = "system"
)

// SiteSettings brand the installation. Each empty field means the default:
// the config file's site name, the Invigil logo and favicon, the server's
// time zone, the indigo accent and a light page.
type SiteSettings struct {
	// Name is shown in page titles, the header, emails and certificates.
	Name string `json:"name"`
	// Logo and LogoDark are uploads ("/uploads/<name>") shown in the page
	// header on light and dark pages. LogoDark falls back to Logo.
	Logo     string `json:"logo"`
	LogoDark string `json:"logo_dark"`
	// Favicon is an upload shown as the browser tab icon.
	Favicon string `json:"favicon"`
	// ContactEmail is where candidates are told to write for help: shown in
	// the footer and error pages, and given to email templates.
	ContactEmail string `json:"contact_email"`
	// Timezone is an IANA zone name ("Asia/Kolkata"). Times written by the
	// server (emails, certificates, schedule cards, the recording
	// watermark) are in this zone, and a date and time typed without a zone
	// is read in it.
	Timezone string `json:"timezone"`
	// AccentColor is a "#rrggbb" colour for buttons, links and focus rings.
	// Dark pages use a lighter mix of it.
	AccentColor string `json:"accent_color"`
	// DefaultTheme is how pages open until a visitor picks light or dark:
	// ThemeLight, ThemeDark or ThemeSystem.
	DefaultTheme string `json:"default_theme"`
	// FooterHTML is the footer of the public pages: HTML that may use the
	// fields of core.FooterData. Empty is core.DefaultFooterHTML.
	FooterHTML string `json:"footer_html"`
}

// EmailSettings chooses how outgoing mail is delivered.
type EmailSettings struct {
	// Adapter is "smtp", "gmail" or "microsoft".
	Adapter   string                 `json:"adapter"`
	SMTP      SMTPSettings           `json:"smtp"`
	Gmail     GmailSettings          `json:"gmail"`
	Microsoft MicrosoftGraphSettings `json:"microsoft"`
	// RatePerMinute is how many emails go out a minute at most; 0 is the
	// adapter's default (mailer.DefaultRate).
	RatePerMinute int `json:"rate_per_minute"`
}

// SMTPSettings sends mail through any SMTP server or relay.
type SMTPSettings struct {
	Host     string `json:"host"`
	Port     int    `json:"port"`
	Username string `json:"username"`
	Password string `json:"password"`
	From     string `json:"from"`
	TLS      string `json:"tls"`
}

// GmailSettings sends mail through the Gmail API with OAuth credentials.
type GmailSettings struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	RefreshToken string `json:"refresh_token"`
	From         string `json:"from"`
}

// MicrosoftGraphSettings sends mail through Microsoft Graph.
type MicrosoftGraphSettings struct {
	TenantID     string `json:"tenant_id"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	From         string `json:"from"`
}

// StorageSettings says where recordings are kept: the filesystem, Garage,
// S3 or R2. The filesystem's directory is the config file's alone.
type StorageSettings struct {
	// Provider is "filesystem", "garage", "s3", "r2" or "none". Saved
	// settings from before it existed have none, and a bucket: Garage.
	Provider      string `json:"provider"`
	MaxSize       string `json:"max_size"`
	Endpoint      string `json:"endpoint"`
	Region        string `json:"region"`
	Bucket        string `json:"bucket"`
	AccessKey     string `json:"access_key"`
	SecretKey     string `json:"secret_key"`
	AdminEndpoint string `json:"admin_endpoint"`
	AdminToken    string `json:"admin_token"`
}

// DefaultRecordingRetentionDays is how long recordings are kept when no
// retention is saved: a year.
const DefaultRecordingRetentionDays = 365

// MaxRecordingRetentionDays bounds the retention setting at ten years.
const MaxRecordingRetentionDays = 3650

// DefaultOutboxRetentionDays is how long sent and failed messages are kept
// in the outbox when no retention is saved. Each holds a whole email,
// recipient and all, so it is not kept longer than it is useful.
const DefaultOutboxRetentionDays = 90

// MaxOutboxRetentionDays bounds the outbox retention at ten years.
const MaxOutboxRetentionDays = 3650

// StorageUsage is what recordings take and the room left: from Garage's
// admin API, from the recordings directory's disk, or (S3, R2) from what
// attempts have uploaded.
type StorageUsage struct {
	// Health is Garage's "healthy", "degraded" or "unavailable"; empty
	// for the other providers.
	Health         string `json:"health"`
	StorageNodes   int    `json:"storage_nodes"`
	StorageNodesUp int    `json:"storage_nodes_up"`
	BucketBytes    int64  `json:"bucket_bytes"`
	// BucketObjects is how many files there are; -1 when unknown.
	BucketObjects int64 `json:"bucket_objects"`
	// QuotaBytes and QuotaObjects are the bucket's hard limits; nil is none.
	QuotaBytes   *int64 `json:"quota_bytes"`
	QuotaObjects *int64 `json:"quota_objects"`
	// FreeBytes is the free space on the fullest data disk of a node that
	// is up, which is what limits new writes; -1 when unknown.
	FreeBytes int64      `json:"free_bytes"`
	Nodes     []NodeDisk `json:"nodes"`
}

// NodeDisk is one storage node's disks.
type NodeDisk struct {
	ID            string `json:"id"`
	Hostname      string `json:"hostname"`
	Zone          string `json:"zone"`
	Up            bool   `json:"up"`
	Available     int64  `json:"available"`
	Total         int64  `json:"total"`
	MetaAvailable int64  `json:"meta_available"`
	MetaTotal     int64  `json:"meta_total"`
}

// OIDCSettings configures single sign-on.
type OIDCSettings struct {
	Enabled      bool   `json:"enabled"`
	ProviderURL  string `json:"provider_url"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
	ProviderName string `json:"provider_name"`
	AutoCreate   bool   `json:"auto_create"`
}

// AISettings configures the AI provider used by the studio.
type AISettings struct {
	// Provider is "openai", "github-copilot", "openrouter", "huggingface"
	// or "custom".
	Provider string `json:"provider"`
	APIKey   string `json:"api_key"`
	BaseURL  string `json:"base_url"`
}

// PaymentsSettings configures Razorpay for paid public exams.
type PaymentsSettings struct {
	KeyID     string `json:"key_id"`
	KeySecret string `json:"key_secret"`
	BaseURL   string `json:"base_url,omitempty"`
}

// EmailTemplate is an editable subject/body pair rendered with Go templates.
type EmailTemplate struct {
	ID      string `db:"id" json:"id"`
	Subject string `db:"subject" json:"subject"`
	Body    string `db:"body" json:"body"`
}

// OutboxMail is a queued email.
type OutboxMail struct {
	ID        int64  `db:"id" json:"id"`
	Recipient string `db:"recipient" json:"recipient"`
	Subject   string `db:"subject" json:"subject"`
	Body      string `db:"body" json:"body"`
	Status    string `db:"status" json:"status"`
	Attempts  int    `db:"attempts" json:"attempts"`
	LastError string `db:"last_error" json:"last_error"`
	// CertificateID is set on the mail that carries a certificate's link.
	CertificateID *string `db:"certificate_id" json:"certificate_id,omitempty"`
	// Priority orders due mail: 0 urgent, 1 normal, 2 bulk.
	Priority int       `db:"priority" json:"priority"`
	QueuedAt time.Time `db:"created_at" json:"queued_at"`
	// Attachments are added when the mail is sent; they are not stored.
	Attachments []Attachment `db:"-" json:"-"`
}

// Attachment is a file sent with a mail.
type Attachment struct {
	Name        string
	ContentType string
	Data        []byte
}

// User import statuses.
const (
	ImportPending = "Pending"
	ImportRunning = "Running"
	ImportDone    = "Done"
	ImportFailed  = "Failed"
)

// Kinds of bulk import.
const (
	ImportUsers      = "users"
	ImportBatchUsers = "batch_users"
	ImportQuestions  = "questions"
	ImportExam       = "exam"
)

// UserImport is a bulk import and how far it has got. User lists (kinds
// users and batch_users) run in the background; question and exam files are
// recorded when they end.
type UserImport struct {
	ID         int64  `db:"id" json:"id"`
	Kind       string `db:"kind" json:"kind"`
	Status     string `db:"status" json:"status"`
	SendInvite bool   `db:"send_invite" json:"send_invite"`
	// Target is what the file went into: a batch, a category or the exam made.
	Target    string `db:"target" json:"target"`
	Filename  string `db:"filename" json:"filename"`
	Total     int    `db:"total" json:"total"`
	Processed int    `db:"processed" json:"processed"`
	Created   int    `db:"created" json:"created"`
	Existing  int    `db:"existing" json:"existing"`
	Failed    int    `db:"failed" json:"failed"`
	// Failures are the first rows that failed: [{"line", "email", "error"}].
	Failures   json.RawMessage `db:"failures" json:"failures"`
	Error      string          `db:"error" json:"error"`
	CreatedAt  time.Time       `db:"created_at" json:"created_at"`
	FinishedAt *time.Time      `db:"finished_at" json:"finished_at"`
}

// BulkImport is a row of the import history, with who ran it.
type BulkImport struct {
	UserImport
	CreatedBy      *int64 `db:"created_by" json:"created_by"`
	CreatedByEmail string `db:"created_by_email" json:"created_by_email"`
	CreatedByName  string `db:"created_by_name" json:"created_by_name"`
}

// ImportFailure is a row of an import that could not be created.
type ImportFailure struct {
	Line  int    `json:"line"`
	Email string `json:"email"`
	Error string `json:"error"`
}
