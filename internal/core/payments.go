package core

import (
	"context"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Paying for a place on a public exam.
//
// The candidate pays in the gateway's own checkout. This side only opens
// the order and, afterwards, checks the gateway's signature before giving
// the place. No card or bank detail is ever seen or stored here.

// PaymentGateway is the payment provider.
type PaymentGateway interface {
	Enabled() bool
	// KeyID is the public key the checkout page is opened with.
	KeyID() string
	// CreateOrder opens an order for amount in the currency's smallest
	// unit and returns the gateway's order id.
	CreateOrder(ctx context.Context, amount int64, currency, receipt string) (string, error)
	// VerifySignature checks the signature the checkout returned.
	VerifySignature(orderID, paymentID, signature string) bool
}

// Payment statuses.
const (
	PayCreated = "Created"
	PayPaid    = "Paid"
	PayFailed  = "Failed"
)

const (
	payCurrency     = "INR"
	ordersPerMinute = 5
)

// PaymentsEnabled reports whether paid registration works on this site.
func (c *Core) PaymentsEnabled() bool {
	return c.paymentGateway() != nil && c.paymentGateway().Enabled()
}

// Payment is one order and what became of it.
type Payment struct {
	ID            string    `db:"id" json:"name"`
	CandidateID   int64     `db:"candidate_id" json:"candidate_id"`
	ScheduleID    string    `db:"schedule_id" json:"exam_schedule"`
	ExamID        string    `db:"exam_id" json:"exam"`
	SubmissionID  *string   `db:"submission_id" json:"exam_submission"`
	OrderID       string    `db:"razorpay_order_id" json:"razorpay_order_id"`
	PaymentID     string    `db:"razorpay_payment_id" json:"razorpay_payment_id"`
	Amount        float64   `db:"amount" json:"amount"`
	Currency      string    `db:"currency" json:"currency"`
	Status        string    `db:"status" json:"status"`
	CreatedAt     time.Time `db:"created_at" json:"created_at"`
	UpdatedAt     time.Time `db:"updated_at" json:"updated_at"`
	Candidate     string    `db:"candidate" json:"candidate"`
	CandidateName string    `db:"candidate_name" json:"candidate_name"`
	ExamTitle     string    `db:"exam_title" json:"exam_title"`
	Total         int       `db:"total" json:"-"`
}

// Order is what the checkout page needs to take a payment.
type Order struct {
	OrderID   string `json:"order_id"`
	Amount    int64  `json:"amount"`
	Currency  string `json:"currency"`
	KeyID     string `json:"key_id"`
	ExamTitle string `json:"exam_title"`
}

// minorUnits converts a price to the currency's smallest unit.
func minorUnits(price float64) int64 { return int64(math.Round(price * 100)) }

// CreatePaymentOrder opens a payment order for a place on a paid public
// exam's schedule, named by its registration code.
func (c *Core) CreatePaymentOrder(ctx context.Context, u *models.User, code string) (*Order, error) {
	if u == nil {
		return nil, Forbidden("")
	}
	o, err := c.Registration(u, code)
	if err != nil {
		return nil, err
	}
	if !o.Valid {
		return nil, Invalid("%s", o.Message)
	}
	if !o.Exam.EnablePayment || o.Exam.Price <= 0 {
		return nil, Invalid("Payment is not enabled for this exam.")
	}
	if o.Registered {
		return nil, Conflict("You are already registered for this exam schedule.")
	}
	if !c.PaymentsEnabled() {
		return nil, Invalid("Payment gateway is not configured. Please contact the administrator.")
	}
	if !c.limit.Allow("order:"+strconv.FormatInt(u.ID, 10), ordersPerMinute, time.Minute) {
		return nil, TooMany()
	}
	amount := minorUnits(o.Exam.Price)
	id := "PAY-" + strings.ToUpper(NewID(12))
	orderID, err := c.paymentGateway().CreateOrder(ctx, amount, payCurrency, id)
	if err != nil {
		return nil, Errorf(502, "Failed to create payment order. Please try again.")
	}
	if _, err := c.q.InsertPayment.Exec(id, u.ID, o.Schedule.ID, o.Exam.ID, orderID, o.Exam.Price, payCurrency, c.now()); err != nil {
		return nil, err
	}
	return &Order{OrderID: orderID, Amount: amount, Currency: payCurrency, KeyID: c.paymentGateway().KeyID(), ExamTitle: o.Exam.Title}, nil
}

// VerifyPayment checks the checkout's answer for an order and, when the
// signature is the gateway's, gives the payer their place. The schedule is
// the one the order was opened for; nothing the browser says picks it.
// Verifying an order twice is harmless.
func (c *Core) VerifyPayment(u *models.User, orderID, paymentID, signature string) (string, error) {
	if u == nil {
		return "", Forbidden("")
	}
	orderID, paymentID = strings.TrimSpace(orderID), strings.TrimSpace(paymentID)
	if orderID == "" || paymentID == "" || signature == "" {
		return "", Invalid("Payment verification failed: missing details.")
	}
	var p Payment
	if err := c.q.GetPaymentByOrder.Get(&p, orderID); err != nil {
		return "", notFoundOr(err, "Payment")
	}
	if p.CandidateID != u.ID {
		// Someone else's order looks like no order at all.
		return "", NotFound("Payment")
	}
	if p.Status == PayPaid && p.SubmissionID != nil {
		return *p.SubmissionID, nil
	}
	if p.Status == PayFailed {
		return "", Invalid("Payment verification failed.")
	}
	if !c.PaymentsEnabled() {
		return "", Invalid("Payment gateway is not configured. Please contact the administrator.")
	}
	if !c.paymentGateway().VerifySignature(orderID, paymentID, signature) {
		if _, err := c.q.MarkPaymentFailed.Exec(p.ID, c.now()); err != nil {
			return "", err
		}
		return "", Invalid("Payment verification failed: invalid signature.")
	}

	s, err := c.getSchedule(p.ScheduleID)
	if err != nil {
		return "", err
	}
	// The place first, then the mark: if the second step is lost, asking
	// again finds the place taken and only records the payment.
	if _, err := c.register(s, u.ID, nil); err != nil {
		return "", err
	}
	var regs []struct {
		ID     string `db:"id"`
		Status string `db:"status"`
	}
	if err := c.q.GetCandidateRegistrations.Select(&regs, s.ID, u.ID); err != nil {
		return "", err
	}
	submission := ""
	for _, r := range regs {
		if r.Status != models.SubCancelled {
			submission = r.ID
		}
	}
	if submission == "" {
		return "", Conflict("Registration could not be completed. Please contact the organiser.")
	}
	if _, err := c.q.MarkPaymentPaid.Exec(p.ID, paymentID, signature, submission, c.now()); err != nil {
		return "", err
	}
	return submission, nil
}

// PaymentFilter narrows the payment ledger: by a search, a status, one
// payment, a schedule or a candidate (their user id).
type PaymentFilter struct {
	Search    string
	Status    string
	ID        string
	Schedule  string
	Candidate int64
	Sort      Sort
}

// GetPayment returns one payment order, for staff.
func (c *Core) GetPayment(u *models.User, id string) (*Payment, error) {
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, NotFound("Payment")
	}
	list, _, err := c.QueryPayments(u, PaymentFilter{ID: id}, 0, 1)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, NotFound("Payment")
	}
	return &list[0], nil
}

// QueryPayments lists payments for staff, newest first.
func (c *Core) QueryPayments(u *models.User, f PaymentFilter, offset, limit int) ([]Payment, int, error) {
	if err := staffOnly(u); err != nil {
		return nil, 0, err
	}
	status, sort := f.Status, f.Sort
	if status != "" && status != PayCreated && status != PayPaid && status != PayFailed {
		return nil, 0, Invalid("Unknown status: %s", status)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	out := []Payment{}
	by, dir := sort.args("date", "candidate", "exam", "amount", "status", "order")
	if err := c.q.QueryPayments.Select(&out, strings.TrimSpace(f.Search), status, max(offset, 0), limit, by, dir,
		f.ID, strings.TrimSpace(f.Schedule), f.Candidate); err != nil {
		return nil, 0, err
	}
	total := 0
	if len(out) > 0 {
		total = out[0].Total
	}
	return out, total, nil
}
