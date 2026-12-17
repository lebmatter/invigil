package web_test

import (
	"regexp"
	"strings"
	"testing"
)

func TestPaidRegistration(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 2)
	sched, code := s.publicExam("Paid Finals", true, 499)
	_, freeCode := s.publicExam("Open Finals", true, 0)
	order := map[string]any{"schedule_id": code}

	r := s.cand.get("/exams/register/" + code)
	wantPage(t, "paid", r, "₹499", `id="pay-btn"`, `data-schedule-id="`+code+`"`, "https://checkout.razorpay.com/v1/checkout.js")
	wantNot(t, "paid", r, `id="register-btn"`, "Online payment is not available")

	if r := s.guest.post("/api/payment/create_razorpay_order", order); r.code != 401 {
		t.Fatalf("guest orders: %d", r.code)
	}
	if r := s.guest.post("/api/payment/verify_payment", map[string]any{}); r.code != 401 {
		t.Fatalf("guest verifies: %d", r.code)
	}
	if r := s.cand.post("/api/payment/create_razorpay_order", map[string]any{"schedule_id": freeCode}); r.code != 400 {
		t.Fatalf("order for a free exam: %d %s", r.code, r.body)
	}
	if r := s.cand.postWith("/api/payment/create_razorpay_order", order, ""); r.code == 200 {
		t.Fatal("an order without a CSRF token was accepted")
	}

	o := obj(t, must(t, s.cand.post("/api/payment/create_razorpay_order", order)))
	if o["order_id"] != "order_1" || o["amount"] != float64(49900) || o["currency"] != "INR" || o["exam_title"] != "Paid Finals" ||
		o["key_id"] != s.gateway.KeyID() || len(o) != 5 {
		t.Fatalf("order: %v", o)
	}
	if len(s.registered(sched)) != 0 {
		t.Fatalf("registered by ordering: %v", s.registered(sched))
	}
	paid := map[string]any{"razorpay_order_id": "order_1", "razorpay_payment_id": "pay_1",
		"razorpay_signature": s.gateway.Sign("order_1", "pay_1")}

	// Another user holding the checkout's answer cannot take the place.
	if r := s.acme.post("/api/payment/verify_payment", paid); r.code != 404 {
		t.Fatalf("someone else verifies the order: %d %s", r.code, r.body)
	}
	if r := s.cand.post("/api/payment/verify_payment", map[string]any{"razorpay_order_id": "order_1"}); r.code != 400 {
		t.Fatalf("verify without a payment: %d %s", r.code, r.body)
	}
	if len(s.registered(sched)) != 0 {
		t.Fatalf("registered without paying: %v", s.registered(sched))
	}

	// The schedule comes from the order; one named by the browser is ignored.
	paid["schedule_name"] = "something-else"
	m := obj(t, must(t, s.cand.post("/api/payment/verify_payment", paid)))
	if m["success"] != true || m["submission_id"] == "" || s.registered(sched)["cand@example.com"] != "Registered" {
		t.Fatalf("verify: %v %v", m, s.registered(sched))
	}
	again := obj(t, must(t, s.cand.post("/api/payment/verify_payment", paid)))
	if again["submission_id"] != m["submission_id"] || len(s.registered(sched)) != 1 {
		t.Fatalf("second verify: %v", again)
	}
	r = s.cand.get("/exams/register/" + code)
	wantPage(t, "registered", r, "You are already registered for this exam.")
	wantNot(t, "registered", r, `id="pay-btn"`, "checkout.razorpay.com")
	if r := s.cand.post("/api/payment/create_razorpay_order", order); r.code != 409 {
		t.Fatalf("second order: %d %s", r.code, r.body)
	}

	// A forged signature buys nothing and is recorded as failed.
	must(t, s.acme.post("/api/payment/create_razorpay_order", order))
	forged := map[string]any{"razorpay_order_id": "order_2", "razorpay_payment_id": "pay_2", "razorpay_signature": "forged"}
	if r := s.acme.post("/api/payment/verify_payment", forged); r.code != 400 {
		t.Fatalf("forged signature: %d %s", r.code, r.body)
	}
	if len(s.registered(sched)) != 1 {
		t.Fatalf("a forged signature bought a place: %v", s.registered(sched))
	}

	// The ledger: staff only, and it never carries the signature.
	for name, b := range map[string]*browser{"candidate": s.cand, "partner": s.acme} {
		if r := b.ad("get_payments", map[string]any{}); r.code != 403 {
			t.Errorf("%s reads the ledger: %d", name, r.code)
		}
	}
	r = s.adm().ad("get_payments", map[string]any{})
	led := obj(t, must(t, r))
	rows := arr(t, led["payments"])
	if led["total"] != float64(2) || len(rows) != 2 || strings.Contains(r.body, "signature") || strings.Contains(r.body, "sig:") {
		t.Fatalf("ledger: %s", r.body)
	}
	led = obj(t, must(t, s.adm().ad("get_payments", map[string]any{"status": "Paid", "search": "cand@"})))
	rows = arr(t, led["payments"])
	row := rows[0].(map[string]any)
	if len(rows) != 1 || row["razorpay_payment_id"] != "pay_1" || row["amount"] != float64(499) ||
		row["exam_submission"] != m["submission_id"] || row["exam_title"] != "Paid Finals" {
		t.Fatalf("paid rows: %v", rows)
	}
	if n := len(arr(t, obj(t, must(t, s.adm().ad("get_payments", map[string]any{"status": "Failed"})))["payments"])); n != 1 {
		t.Fatalf("failed rows: %d", n)
	}
	if r := s.adm().ad("get_payments", map[string]any{"status": "Refunded"}); r.code != 400 {
		t.Fatalf("unknown status: %d", r.code)
	}

	wantPage(t, "payments tab", s.adm().get("/admin/payments"), "Payments", `data-table="payments"`, "adminInfoModal")
	if r := s.cand.get("/admin/payments"); r.code == 200 {
		t.Fatal("a candidate opened the payments tab")
	}

	js := s.guest.get("/static/js/public-exams.js").body
	if !regexp.MustCompile(`payment\.create_razorpay_order`).MatchString(js) || strings.Contains(js, "exampro.") {
		t.Fatal("public-exams.js does not call the payment API")
	}
}
