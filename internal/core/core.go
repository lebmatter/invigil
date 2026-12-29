// Package core holds Invigil's domain logic. It knows nothing about HTTP.
package core

import (
	"crypto/rand"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/lebmatter/invigil/internal/analysis"
	"github.com/lebmatter/invigil/internal/cache"
	"github.com/lebmatter/invigil/internal/store"
	"github.com/lebmatter/invigil/models"
)

// Core is the entry point to all domain operations. It is a view of the
// shared engine for one actor: As gives the view of whoever is calling, so
// the changes it makes are recorded as theirs (audit.go). A Core from New
// acts as the system.
type Core struct {
	*engine
	actor Actor
	// mute keeps the view from recording: a bulk action works through a
	// muted view and records one row for the whole of it.
	mute bool
}

// engine is what every view of a Core shares.
type engine struct {
	db    *sqlx.DB
	q     *store.Queries
	an    *analysis.Analysis
	now   func() time.Time
	cache *cache.Cache
	// uploads and playbacks bound the recordings streaming through at
	// once (transfer.go).
	uploads   chan struct{}
	playbacks chan struct{}
	// typstRuns holds a slot for each certificate being drawn.
	typstRuns chan struct{}
	// samples are templates drawn with sample values (sampleDrawing).
	samplesMu sync.Mutex
	samples   map[string]*sampleDrawing
	// ticketSecret is the upload ticket signing key, read once.
	ticketMu     sync.Mutex
	ticketSecret []byte
	// stored is what recordings take, for the size limit (capacity.go).
	stored storedBytes
	limit  *cache.Limiter
	opt    Opt

	// mu protects the integration clients in opt, which admin settings
	// replace at runtime.
	mu sync.RWMutex

	// mailWake and importWake nudge the background workers when there is
	// new work, so they need not wait for their next timed pass.
	mailWake   chan struct{}
	importWake chan struct{}

	// passwordSlots bounds the bcrypt work running at once.
	passwordSlots chan struct{}
	// dummy is the hash compared against for an unknown email (dummyHash).
	dummy     []byte
	dummyOnce sync.Once

	// onPasswordCompare, when set (tests only), is told the bcrypt cost of
	// every password compare.
	onPasswordCompare func(cost int)

	// closeFault, when set (tests only), can make close fail for a
	// submission before it does anything.
	closeFault func(submission string) error

	// afterScore, when set (tests only), runs in close between reading a
	// paper's answers and closing it.
	afterScore func(submission string)
}

// Opt configures a Core.
type Opt struct {
	// RootURL is the public base URL, without a trailing slash.
	RootURL string
	// SiteName is printed on certificates and in the emails core sends
	// on its own. Defaults to "Invigil".
	SiteName string
	// Now is the clock. Defaults to time.Now.
	Now func() time.Time
	// BcryptCost overrides the password hashing cost (tests lower it).
	BcryptCost int
	// Uploads stores uploaded images. Nil disables uploads.
	Uploads UploadStore
	// Media is the recordings store. Nil disables video proctoring and
	// screen recording uploads.
	Media MediaStore
	// Payments is the payment gateway. Nil, or one that is not enabled,
	// means paid exams cannot be registered for online.
	Payments PaymentGateway
	// Notify pushes realtime events to users' open pages. Nil drops them;
	// every page also polls, so events are only ever a speed-up.
	Notify Notifier
	// Typst is the path of the typst program, which draws certificates.
	// Empty means certificates cannot be shown or attached to mail; they
	// are still issued and mailed as a link.
	Typst string
	// TypstFonts is a folder of extra fonts for certificates, or "".
	TypstFonts string
	// PasswordChecks is how many password hashes or checks may run at
	// once; others wait, up to 10 s, then get a 503. Defaults to half the
	// CPUs, at least 1.
	PasswordChecks int
	// MaxUploads and MaxPlaybacks are how many recordings may stream in
	// and out at once on this server. 0 means DefaultMaxUploads and
	// DefaultMaxPlaybacks.
	MaxUploads   int
	MaxPlaybacks int
	// NoRecording is for a demo site: exams show the candidate's camera
	// but record nothing, and never ask to share the screen.
	NoRecording bool
	// Log takes the errors core logs rather than returns (a change made
	// but not recorded in the audit log). Defaults to the standard logger.
	Log *log.Logger
}

func orDefault(n, def int) int {
	if n > 0 {
		return n
	}
	return def
}

// Notifier delivers a realtime event to one user.
type Notifier interface {
	Publish(userID int64, event string, data any)
	// Send delivers an event to everyone listening on a topic (a live
	// quiz's room) and reports how many that was.
	Send(topic, event string, data any) int
}

// notify sends an event to a user, if there is one and a Notifier is set.
func (c *Core) notify(userID *int64, event string, data any) {
	if userID == nil || c.opt.Notify == nil {
		return
	}
	c.opt.Notify.Publish(*userID, event, data)
}

// New returns a Core over an open database and its prepared queries.
func New(db *sqlx.DB, q *store.Queries, opt Opt) *Core {
	if opt.Now == nil {
		opt.Now = time.Now
	}
	if opt.PasswordChecks <= 0 {
		opt.PasswordChecks = defaultPasswordChecks()
	}
	c := &Core{engine: &engine{
		db:    db,
		q:     q,
		an:    analysis.New(db),
		now:   opt.Now,
		cache: cache.New(opt.Now),
		limit: cache.NewLimiter(opt.Now),
		opt:   opt,

		mailWake:   make(chan struct{}, 1),
		importWake: make(chan struct{}, 1),

		passwordSlots: make(chan struct{}, opt.PasswordChecks),
		uploads:       make(chan struct{}, orDefault(opt.MaxUploads, DefaultMaxUploads)),
		playbacks:     make(chan struct{}, orDefault(opt.MaxPlaybacks, DefaultMaxPlaybacks)),
		typstRuns:     make(chan struct{}, maxTypstRuns),
	}, actor: Actor{Channel: ChannelSystem}}
	// API dates are written in the site's time zone.
	models.SetZone(c.Location)
	// Made now, so the first unknown-email login is not the slow one.
	go c.dummyHash()
	return c
}

// Clocked returns a Core on the same database and settings that reads the
// time from now: the demo site makes a past with it.
func (c *Core) Clocked(now func() time.Time) *Core {
	opt := c.opt
	opt.Now = now
	return New(c.db, c.q, opt)
}

// Now returns the current time from the configured clock.
func (c *Core) Now() time.Time { return c.now() }

// SetPayments swaps the payment gateway at runtime.
func (c *Core) SetPayments(g PaymentGateway) {
	c.mu.Lock()
	c.opt.Payments = g
	c.mu.Unlock()
}

func (c *Core) paymentGateway() PaymentGateway {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.opt.Payments
}

// SetMedia swaps the recordings store at runtime.
func (c *Core) SetMedia(m MediaStore) {
	c.mu.Lock()
	c.opt.Media = m
	c.mu.Unlock()
}

func (c *Core) mediaStore() MediaStore {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.opt.Media
}

// SetUploads swaps the studio upload store at runtime.
func (c *Core) SetUploads(u UploadStore) {
	c.mu.Lock()
	c.opt.Uploads = u
	c.mu.Unlock()
}

func (c *Core) uploadStore() UploadStore {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.opt.Uploads
}

// Limiter exposes the shared rate limiter.
func (c *Core) Limiter() *cache.Limiter { return c.limit }

// PruneMemory drops expired cache entries and rate-limit windows that are
// over, so neither grows without end.
func (c *Core) PruneMemory() (cached, windows int) {
	return c.cache.Prune(), c.limit.Prune()
}

// RootURL returns the configured public base URL.
func (c *Core) RootURL() string { return c.opt.RootURL }

// Error is a domain error carrying the HTTP status it maps to. Message is
// safe to show to the user.
type Error struct {
	Code    int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Errorf builds an Error with a formatted message.
func Errorf(code int, format string, args ...any) *Error {
	return &Error{Code: code, Message: fmt.Sprintf(format, args...)}
}

// Invalid is a 400 for bad input.
func Invalid(format string, args ...any) *Error {
	return Errorf(http.StatusBadRequest, format, args...)
}

// NotFound is a 404.
func NotFound(what string) *Error { return Errorf(http.StatusNotFound, "%s not found", what) }

// Forbidden is a 403.
func Forbidden(format string, args ...any) *Error {
	if format == "" {
		format = "You do not have permission to do this"
	}
	return Errorf(http.StatusForbidden, format, args...)
}

// Conflict is a 409.
func Conflict(format string, args ...any) *Error {
	return Errorf(http.StatusConflict, format, args...)
}

// Unavailable is a 503: the server cannot do this as set up.
func Unavailable(format string, args ...any) *Error {
	return Errorf(http.StatusServiceUnavailable, format, args...)
}

// TooMany is a 429.
func TooMany() *Error {
	return Errorf(http.StatusTooManyRequests, "Too many requests. Please wait and try again")
}

// ErrCode returns the HTTP status for err: the Error's code, or 500.
func ErrCode(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return http.StatusInternalServerError
}

const idAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

// NewID returns a random lowercase alphanumeric identifier of length n.
func NewID(n int) string {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic("core: reading random bytes: " + err.Error())
	}
	for i := range b {
		// 36 does not divide 256; the bias is irrelevant for identifiers
		// that are not secrets. Secrets use NewToken.
		b[i] = idAlphabet[int(b[i])%len(idAlphabet)]
	}
	return string(b)
}

// NewShortUUID returns the 8-character public code used in share links.
func NewShortUUID() string { return NewID(8) }
