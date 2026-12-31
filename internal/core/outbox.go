package core

import (
	"regexp"
	"strings"
	"time"
)

// The outbox of the admin page: every message the site queued, whether and
// when it went out, and what it said. Messages are only read here; a worker
// of each type sends them (the mailer, through ClaimOutbox and
// FinishOutbox, sends the emails).

// Outbox message types. Only email is sent today; another channel adds its
// type here, to the outbox table's check, and a worker that claims its own.
const (
	OutboxEmail = "email"
)

// OutboxTypes are the types a message may have.
var OutboxTypes = []string{OutboxEmail}

// Outbox states.
const (
	OutboxPending = "Pending"
	OutboxSent    = "Sent"
	OutboxFailed  = "Failed"
)

// OutboxMessage is one queued message as the admin page shows it. Body is
// only filled in for one message's page, with its single-use links hidden.
type OutboxMessage struct {
	ID        int64      `db:"id" json:"id"`
	Type      string     `db:"type" json:"type"`
	Priority  int        `db:"priority" json:"priority"`
	Recipient string     `db:"recipient" json:"recipient"`
	Subject   string     `db:"subject" json:"subject"`
	Status    string     `db:"status" json:"status"`
	Attempts  int        `db:"attempts" json:"attempts"`
	LastError string     `db:"last_error" json:"last_error"`
	QueuedAt  time.Time  `db:"created_at" json:"queued_at"`
	SentAt    *time.Time `db:"sent_at" json:"sent_at"`
	// NextAttemptAt is when a pending message is tried next; it means
	// nothing once it is sent or given up on.
	NextAttemptAt time.Time `db:"next_attempt_at" json:"next_attempt_at"`
	CertificateID *string   `db:"certificate_id" json:"certificate_id"`
	// UserID and UserName are the recipient's account, if they have one.
	UserID   *int64 `db:"user_id" json:"user_id"`
	UserName string `db:"user_name" json:"user_name"`
	Body     string `db:"-" json:"body,omitempty"`
	Total    int    `db:"total" json:"-"`
}

// OutboxFilter narrows the outbox: by a search of recipients and subjects,
// a type, a status, one recipient (exactly), or one message.
type OutboxFilter struct {
	Search    string
	Type      string
	Status    string
	Recipient string
	ID        int64
	Sort      Sort
}

// QueryOutbox lists queued messages, newest first, without the bodies.
func (c *Core) QueryOutbox(f OutboxFilter, offset, limit int) ([]OutboxMessage, int, error) {
	if !oneOf(f.Status, "", OutboxPending, OutboxSent, OutboxFailed) {
		return nil, 0, Invalid("Unknown status: %s", f.Status)
	}
	if f.Type != "" && !oneOf(f.Type, OutboxTypes...) {
		return nil, 0, Invalid("Unknown type: %s", f.Type)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	by, dir := f.Sort.args("queued", "sent", "type", "priority", "recipient", "subject", "status", "attempts")
	out := []OutboxMessage{}
	if err := c.q.QueryOutbox.Select(&out, strings.TrimSpace(f.Search), f.Status, max(offset, 0), limit, by, dir,
		f.ID, strings.TrimSpace(f.Recipient), f.Type); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}

// GetOutboxMessage returns one queued message with its body, for its page.
func (c *Core) GetOutboxMessage(id int64) (*OutboxMessage, error) {
	if id <= 0 {
		return nil, NotFound("Message")
	}
	list, _, err := c.QueryOutbox(OutboxFilter{ID: id}, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, NotFound("Message")
	}
	m := &list[0]
	var body string
	if err := c.q.GetOutboxBody.Get(&body, id); err != nil {
		return nil, notFoundOr(err, "Message")
	}
	m.Body = HideOutboxTokens(body)
	return m, nil
}

// outboxToken matches the single-use token of a link in a message (a
// set-password link's), up to where the link's address ends.
var outboxToken = regexp.MustCompile(`([?&](?:amp;)?token=)[^"'&<>\s]+`)

// HideOutboxTokens blanks the tokens of the links in a message's body.
// Whoever holds one can set the recipient's password while it is valid, so
// the copy kept for the record must not hand it to the admin reading it.
func HideOutboxTokens(body string) string {
	return outboxToken.ReplaceAllString(body, "${1}hidden")
}

// PurgeOutbox deletes up to limit messages, oldest first, that were sent or
// given up on and were queued longer ago than the outbox retention
// setting, and returns how many it deleted. Pending messages are kept.
func (c *Core) PurgeOutbox(limit int) (int, error) {
	settings, err := c.GetSettings()
	if err != nil {
		return 0, err
	}
	cutoff := c.now().AddDate(0, 0, -settings.OutboxRetention())
	res, err := c.q.PurgeOutbox.Exec(cutoff, limit)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

// OutboxRetention is how many days finished messages are kept.
func (c *Core) OutboxRetention() (int, error) {
	settings, err := c.GetSettings()
	if err != nil {
		return 0, err
	}
	return settings.OutboxRetention(), nil
}
