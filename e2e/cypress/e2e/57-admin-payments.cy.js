// Admin > Payments: the read-only ledger of payment orders. No payment
// gateway is configured in tests, so the orders are written straight to the
// database, as the gateway callbacks would leave them.
import { uid } from "../support/commands";
import { person, choiceExam, submissionOf } from "../support/ops";

const PAYMENTS = '[data-table="payments"]';
const panel = () => cy.get(PAYMENTS);
const rows = () => panel().find("tbody tr");
// One order's page, which its row opens, and its parts.
const page = () => cy.get("#payment-page");
const fact = (label) => page().contains(".facts dt", label).next("dd");
const tab = (name) => page().contains(".studio-tabs a", name);
const backToList = () => page().contains(".record-back a", "Payments").click();
const search = (text) => panel().find("input[type=search]").clear().type(text);
const STATUS = { Paid: "Paid", Created: "Created (not completed)", Failed: "Failed" };
const status = (value) => (value ? cy.dtFilter(PAYMENTS, "status", STATUS[value]) : cy.dtUnfilter(PAYMENTS, "status"));

// order writes one payment order of a candidate for a schedule.
function order(o) {
  return cy.sql(
    `INSERT INTO payments (id, candidate_id, schedule_id, exam_id, submission_id, razorpay_order_id, razorpay_payment_id, amount, status)
     SELECT $1, u.id, s.id, s.exam_id, NULLIF($2, ''), $3, $4, $5::numeric, $6
     FROM users u, schedules s WHERE u.email = $7 AND s.id = $8 RETURNING id`,
    [uid("pay"), o.submission || "", o.order, o.payment || "", String(o.amount), o.status, o.candidate, o.schedule]
  );
}

describe("admin payments", () => {
  it("says so when no payment matches", () => {
    cy.loginAdmin();
    cy.visit("/admin/payments");
    cy.contains("h1", "Payments");
    cy.contains("An order left at “Created” was opened but never paid.");
    search(uid("nothing-paid-for"));
    rows().should("have.length", 1).and("contain", "No payments match.");
    status("Paid");
    rows().should("have.length", 1).and("contain", "No payments match.");
  });

  it("lists orders and narrows them by search and status", () => {
    const s = { paid: uid("order_paid"), open: uid("order_open"), failed: uid("order_failed"), payment: uid("pay_id") };
    cy.loginAdmin();
    choiceExam(1)
      .then((made) => {
        s.exam = made.exam;
        return cy.seedSchedule(made.exam.name);
      })
      .then((schedule) => {
        s.schedule = schedule.name;
        return person("payer");
      })
      .then((a) => {
        s.a = a;
        return person("payer");
      })
      .then((b) => {
        s.b = b;
        cy.addCandidates(s.schedule, [s.a.email]);
        submissionOf(s.schedule, s.a.email).then((id) => {
          s.a.submission = id;
          order({ candidate: s.a.email, schedule: s.schedule, submission: id, order: s.paid, payment: s.payment, amount: 499, status: "Paid" });
        });
        order({ candidate: s.b.email, schedule: s.schedule, order: s.open, amount: 499, status: "Created" });
        order({ candidate: s.b.email, schedule: s.schedule, order: s.failed, amount: 499.5, status: "Failed" });
      });

    cy.visit("/admin/payments");
    cy.then(() => {
      // Everything about this exam: three orders.
      search(s.exam.title);
      rows().should("have.length", 3);
      panel().contains("tbody tr", s.paid).within(() => {
        cy.contains("td", s.a.name).should("contain", s.a.email);
        cy.contains("td", s.exam.title);
        cy.contains("td", "INR 499.00");
        cy.contains(".badge", "Paid");
        cy.contains("td code", s.payment);
      });
      panel().contains("tbody tr", s.open).within(() => {
        cy.contains("td", s.b.email);
        cy.contains(".badge", "Created");
        // Never paid: no payment id, and no attempt to open.
        cy.get("td").eq(6).should("have.text", "—");
      });
      // An order opens as its page; one never paid has no attempt to go to.
      panel().contains("tbody tr", s.open).click();
      cy.location("pathname").should("match", /^\/admin\/payments\/pay-/);
      page().within(() => {
        cy.contains("h1", "INR 499.00").contains(".badge", "Created");
        cy.contains('[role="status"]', "Loading").should("not.be.visible");
        cy.contains("a", "Submission").should("not.be.visible");
      });
      fact("Order id").invoke("text").invoke("trim").should("eq", s.open);
      fact("Schedule").find("a").should("have.text", s.schedule);
      fact("Submission").invoke("text").invoke("trim").should("eq", "—");
      // The candidate's other orders for the schedule: the failed one too.
      tab("Their orders").click();
      cy.location("pathname").should("match", /\/orders$/);
      cy.get('[data-table="payOrders"] tbody tr.dt-row').should("have.length", 2).and("contain", s.open).and("contain", s.failed);
      cy.get('[data-table="payOrders"] tbody tr.dt-row').contains("tr", s.failed).click();
      page().contains("h1", "INR 499.50").contains(".badge", "Failed");
      tab("Details").should("have.attr", "aria-current", "page");
      backToList();
      cy.location("pathname").should("eq", "/admin/payments");
      panel().contains("tbody tr", s.failed).should("contain", "INR 499.50").contains(".badge", "Failed");

      // By status.
      status("Paid");
      rows().should("have.length", 1).and("contain", s.paid);
      status("Created");
      rows().should("have.length", 1).and("contain", s.open);
      status("Failed");
      rows().should("have.length", 1).and("contain", s.failed);
      status("");
      rows().should("have.length", 3);

      // By amount, highest first.
      const amount = () => panel().contains("th", "Amount");
      cy.dtSort(PAYMENTS, "Amount", "desc");
      amount().should("have.attr", "aria-sort", "descending");
      rows().first().should("contain", s.failed);

      // By candidate, by order id and by payment id.
      search(s.b.email);
      rows().should("have.length", 2).and("contain", s.open).and("contain", s.failed);
      search(s.failed);
      rows().should("have.length", 1).and("contain", "Failed");
      search(s.payment);
      rows().should("have.length", 1).and("contain", s.paid);

      // A paid order leads to the attempt it paid for.
      panel().contains("tbody tr", s.paid).click();
      fact("Payment id").invoke("text").invoke("trim").should("eq", s.payment);
      page().contains(".page-head a", "Submission").click();
      cy.get("#submission-page").within(() => {
        cy.contains("h1", s.a.name);
        cy.contains("p", s.schedule);
      });
      // The attempt's page, and Back returns to the order, then the payments.
      cy.location("pathname").should("match", /^\/admin\/submissions\/.+/);
      cy.go("back");
      page().contains("h1", "INR 499.00");
      cy.go("back");
      cy.location("pathname").should("eq", "/admin/payments");
      panel().should("be.visible");
    });
  });
});
