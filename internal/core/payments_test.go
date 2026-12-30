package core_test

import (
	"context"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

var bg = context.Background()

func TestCreatePaymentOrder(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Paid", paid)
	s := mkSchedule(t, c, "paid", e.ID, 1)
	free := paper(t, c, "Free", public)
	fs := mkSchedule(t, c, "free", free.ID, 1)
	private := paper(t, c, "Private", func(in *core.ExamInput) { in.EnablePayment, in.Price = fb(true), ff(100) })
	ps := mkSchedule(t, c, "private", private.ID, 1)
	u := mkUser(t, c, "buyer@example.com")

	_, err := c.CreatePaymentOrder(bg, nil, s.ShortUUID)
	wantCode(t, err, 403)
	for name, code := range map[string]string{"unknown": "nope1234", "free exam": fs.ShortUUID, "not public": ps.ShortUUID} {
		if _, err := c.CreatePaymentOrder(bg, u, code); core.ErrCode(err) != 400 {
			t.Errorf("order for %s: %v", name, err)
		}
	}
	if len(gateway.Orders) != 0 {
		t.Fatalf("the gateway was asked for %d orders", len(gateway.Orders))
	}

	// No gateway: a plain refusal, nothing recorded.
	gateway.Off = true
	if c.PaymentsEnabled() {
		t.Fatal("payments enabled without a gateway")
	}
	_, err = c.CreatePaymentOrder(bg, u, s.ShortUUID)
	wantCode(t, err, 400)
	gateway.Off = false

	// The gateway is down: the candidate is told to try again.
	gateway.Fail = true
	_, err = c.CreatePaymentOrder(bg, u, s.ShortUUID)
	wantCode(t, err, 502)
	gateway.Fail = false

	o, err := c.CreatePaymentOrder(bg, u, s.ShortUUID)
	noErr(t, err)
	if o.OrderID != "order_1" || o.Amount != 49900 || o.Currency != "INR" || o.KeyID == "" || o.ExamTitle != "Paid" {
		t.Fatalf("order: %+v", o)
	}
	// The gateway got the amount and our reference, and nothing about the buyer.
	g := gateway.Orders[0]
	if g.Amount != 49900 || g.Currency != "INR" || len(g.Receipt) != 16 || g.Receipt[:4] != "PAY-" {
		t.Fatalf("sent to the gateway: %+v", g)
	}
	list, total, err := c.QueryPayments(boss(t, c), core.PaymentFilter{}, 0, 0)
	noErr(t, err)
	if total != 1 || list[0].Status != core.PayCreated || list[0].Amount != 499 || list[0].OrderID != "order_1" ||
		list[0].Candidate != "buyer@example.com" || list[0].SubmissionID != nil || list[0].ID != g.Receipt {
		t.Fatalf("ledger: %+v", list)
	}
	// An order is not a place.
	if st := statuses(t, c, s.ID); len(st) != 0 {
		t.Fatalf("registered by ordering: %v", st)
	}

	// Orders are rationed.
	var last error
	for i := 0; i < 6; i++ {
		_, last = c.CreatePaymentOrder(bg, u, s.ShortUUID)
	}
	wantCode(t, last, 429)

	// A completed schedule sells no places.
	clock.Advance(3 * time.Hour)
	_, err = c.CreatePaymentOrder(bg, mkUser(t, c, "late@example.com"), s.ShortUUID)
	wantCode(t, err, 400)
}

func TestVerifyPayment(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Paid", paid)
	s := mkSchedule(t, c, "paid", e.ID, 1)
	u := mkUser(t, c, "buyer@example.com")
	thief := mkUser(t, c, "thief@example.com")
	o, err := c.CreatePaymentOrder(bg, u, s.ShortUUID)
	noErr(t, err)
	good := gateway.Sign(o.OrderID, "pay_1")

	_, err = c.VerifyPayment(nil, o.OrderID, "pay_1", good)
	wantCode(t, err, 403)
	for name, args := range map[string][3]string{
		"no order":     {"", "pay_1", good},
		"no payment":   {o.OrderID, "", good},
		"no signature": {o.OrderID, "pay_1", ""},
	} {
		if _, err := c.VerifyPayment(u, args[0], args[1], args[2]); core.ErrCode(err) != 400 {
			t.Errorf("verify with %s: %v", name, err)
		}
	}
	_, err = c.VerifyPayment(u, "order_999", "pay_1", good)
	wantCode(t, err, 404)
	// Someone else cannot claim the order, even with a good signature.
	_, err = c.VerifyPayment(thief, o.OrderID, "pay_1", good)
	wantCode(t, err, 404)
	if st := statuses(t, c, s.ID); len(st) != 0 {
		t.Fatalf("registered without paying: %v", st)
	}

	sub1, err := c.VerifyPayment(u, o.OrderID, "pay_1", good)
	noErr(t, err)
	if st := statuses(t, c, s.ID); st["buyer@example.com"] != models.SubRegistered || len(st) != 1 {
		t.Fatalf("after paying: %v", st)
	}
	list, _, err := c.QueryPayments(boss(t, c), core.PaymentFilter{Search: "buyer", Status: core.PayPaid}, 0, 0)
	noErr(t, err)
	if len(list) != 1 || list[0].PaymentID != "pay_1" || list[0].SubmissionID == nil || *list[0].SubmissionID != sub1 {
		t.Fatalf("ledger: %+v", list)
	}
	// Asking again changes nothing and gives the same place.
	again, err := c.VerifyPayment(u, o.OrderID, "pay_1", good)
	noErr(t, err)
	if again != sub1 || len(statuses(t, c, s.ID)) != 1 {
		t.Fatalf("second verification: %s", again)
	}
	// Registered now: no second order.
	_, err = c.CreatePaymentOrder(bg, u, s.ShortUUID)
	wantCode(t, err, 409)
}

func TestVerifyPaymentBadSignature(t *testing.T) {
	c := setup(t)
	e := paper(t, c, "Paid", paid)
	s := mkSchedule(t, c, "paid", e.ID, 1)
	u := mkUser(t, c, "buyer@example.com")
	o, err := c.CreatePaymentOrder(bg, u, s.ShortUUID)
	noErr(t, err)

	_, err = c.VerifyPayment(u, o.OrderID, "pay_1", "forged")
	wantCode(t, err, 400)
	if st := statuses(t, c, s.ID); len(st) != 0 {
		t.Fatalf("a forged signature bought a place: %v", st)
	}
	list, _, err := c.QueryPayments(boss(t, c), core.PaymentFilter{Search: o.OrderID}, 0, 0)
	noErr(t, err)
	if len(list) != 1 || list[0].Status != core.PayFailed {
		t.Fatalf("ledger: %+v", list)
	}
	// A failed order stays failed, even if a good signature turns up later.
	_, err = c.VerifyPayment(u, o.OrderID, "pay_1", gateway.Sign(o.OrderID, "pay_1"))
	wantCode(t, err, 400)
	if st := statuses(t, c, s.ID); len(st) != 0 {
		t.Fatalf("a failed order bought a place: %v", st)
	}

	// The schedule comes from the order: a signature for one order does
	// not verify another.
	o2, err := c.CreatePaymentOrder(bg, u, s.ShortUUID)
	noErr(t, err)
	_, err = c.VerifyPayment(u, o2.OrderID, "pay_1", gateway.Sign(o.OrderID, "pay_1"))
	wantCode(t, err, 400)

	// One order, by its id, and the orders of a schedule or a candidate.
	one, err := c.GetPayment(boss(t, c), list[0].ID)
	noErr(t, err)
	if one.OrderID != o.OrderID || one.CandidateID != u.ID {
		t.Fatalf("one payment: %+v", one)
	}
	_, err = c.GetPayment(boss(t, c), "no-such-payment")
	wantCode(t, err, 404)
	mine, total, err := c.QueryPayments(boss(t, c), core.PaymentFilter{Schedule: s.ID, Candidate: u.ID}, 0, 0)
	noErr(t, err)
	if total != 2 || len(mine) != 2 {
		t.Fatalf("their orders for the schedule: %d %+v", total, mine)
	}
	none, _, err := c.QueryPayments(boss(t, c), core.PaymentFilter{Schedule: s.ID, Candidate: u.ID + 1000}, 0, 0)
	noErr(t, err)
	if len(none) != 0 {
		t.Fatalf("someone else's orders: %+v", none)
	}

	// The ledger is for staff.
	_, err = c.GetPayment(u, one.ID)
	wantCode(t, err, 403)
	_, _, err = c.QueryPayments(u, core.PaymentFilter{}, 0, 0)
	wantCode(t, err, 403)
	_, _, err = c.QueryPayments(boss(t, c), core.PaymentFilter{Status: "Refunded"}, 0, 0)
	wantCode(t, err, 400)
}
