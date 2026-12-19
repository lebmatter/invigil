// Joining an exam on one's own: invite links (/exam/invite/:code), the
// public list of open exams (/open-exams) and registering for one
// (/exams/register/:code), free and paid.
import { iso, PASSWORD } from "../support/commands";
import { newCandidate, seedChoiceExam, submissionId } from "../support/exam";

// signIn fills in the login form the guest was sent to.
function signIn(who) {
  cy.location("pathname").should("eq", "/login");
  cy.get("#email").type(who);
  cy.get("#password").type(PASSWORD);
  cy.get("#loginForm button[type=submit]").click();
}

// offer seeds an exam and one schedule of it, an hour from now unless
// `scheduleOver` says otherwise. Yields {exam, schedule}; schedule.short_uuid
// is the code in its links.
function offer(examOver, scheduleOver) {
  cy.loginAdmin();
  return seedChoiceExam(2, examOver).then((exam) =>
    cy.seedSchedule(exam.name, Object.assign({ start_date_time: iso(60) }, scheduleOver || {})).then((schedule) => {
      expect(schedule.short_uuid, "schedule code").to.be.a("string").and.not.be.empty;
      return { exam, schedule };
    })
  );
}

const registrations = (who, schedule) =>
  cy.sql(
    "SELECT s.status FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE u.email = $1 AND s.schedule_id = $2",
    [who, schedule]
  );
const meta = (label) => cy.contains(".result-meta .meta-row", label).find(".meta-value");
const tile = (title) => cy.contains("article.tile", title);

describe("invite link", () => {
  it("shows the exam and registers the candidate who accepts", () => {
    offer({ duration: 40 }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/exam/invite/" + schedule.short_uuid);
      cy.contains(".result-card-title", "Exam Invitation");
      meta("Exam").should("have.text", exam.title);
      meta("Duration").should("have.text", "40 min");
      meta("Start Time")
        .invoke("text")
        .should("match", /^\d\d [A-Z][a-z]{2} \d{4}, \d\d:\d\d [AP]M$/);
      meta("Schedule Status").find(".status-pill").should("have.text", "Upcoming");
      registrations(who, schedule.name).should("have.length", 0);

      cy.contains("#accept-invite", "Accept Invitation").click();
      cy.toast("Invitation accepted successfully.");
      // Then on to My exams, where the exam now waits.
      cy.location().should((loc) => expect(loc.pathname + loc.hash).to.eq("/my-exams#upcoming"));
      cy.contains("#upcoming article.tile", exam.title).should("be.visible");
      registrations(who, schedule.name).should("deep.eq", [{ status: "Registered" }]);
    });
  });

  it("says so when the invitation was accepted already, and registers nobody twice", () => {
    offer().then(({ schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.api("schedule.accept_invitation", { invite_code: schedule.short_uuid })
        .its("message")
        .should("eq", "Invitation accepted successfully.");

      cy.visit("/exam/invite/" + schedule.short_uuid);
      cy.contains(".result-message", "You have already accepted this invitation.");
      cy.get("#accept-invite").should("not.exist");
      cy.contains(".result-actions a", "My exams").should("have.attr", "href", "/my-exams#upcoming");

      cy.api("schedule.accept_invitation", { invite_code: schedule.short_uuid })
        .its("message")
        .should("eq", "You have already accepted this invitation.");
      registrations(who, schedule.name).should("have.length", 1);
    });
  });

  it("lets the candidate straight into an exam that is already running", () => {
    offer({}, { start_date_time: iso(-1) }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/exam/invite/" + schedule.short_uuid);
      meta("Schedule Status").find(".status-pill").should("have.text", "Ongoing").and("have.class", "status-passed");
      cy.get("#accept-invite").click();
      cy.toast("Invitation accepted successfully.");
      cy.location("pathname").should("eq", "/my-exams");
      cy.get("#live .count").should("have.text", "1");
      cy.visit("/exam");
      cy.contains(".bold-heading", exam.title);
      cy.get("#quiz-btn").should("be.visible");
    });
  });

  it("shows a flexible schedule's window", () => {
    offer({}, { start_date_time: iso(-1), schedule_type: "Flexible", schedule_expire_in_days: 5 }).then(({ schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/exam/invite/" + schedule.short_uuid);
      meta("Available For").should("have.text", "5 days");
      cy.contains(".result-meta .meta-row", "Available From");
      cy.contains(".result-meta .meta-row", "Start Time").should("not.exist");
    });
  });

  it("rejects a code that is not an invitation", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    cy.visit("/exam/invite/not-a-real-code");
    cy.contains(".result-card-title", "Invalid Invitation");
    cy.contains(".result-message", "Invalid invitation link. The invitation code could not be found.");
    cy.get("#accept-invite").should("not.exist");
    cy.api("schedule.accept_invitation", { invite_code: "not-a-real-code" }, { raw: true }).its("status").should("eq", 400);
  });

  it("rejects an invitation to a schedule that is over", () => {
    offer({}, { start_date_time: iso(-1) }).then(({ schedule }) => {
      cy.shiftSchedule(schedule.name, -180);
      const who = newCandidate();
      cy.login(who);
      cy.visit("/exam/invite/" + schedule.short_uuid);
      cy.contains(".result-card-title", "Invalid Invitation");
      cy.contains(".result-message", "This exam schedule has already been completed.");
      cy.api("schedule.accept_invitation", { invite_code: schedule.short_uuid }, { raw: true }).its("status").should("eq", 400);
      registrations(who, schedule.name).should("have.length", 0);
    });
  });

  it("sends a guest to log in and brings them back to the invitation", () => {
    offer().then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.logout();
      cy.visit("/exam/invite/" + schedule.short_uuid);
      cy.location("search").should("eq", "?redirect-to=" + encodeURIComponent("/exam/invite/" + schedule.short_uuid));
      signIn(who);
      cy.location("pathname").should("eq", "/exam/invite/" + schedule.short_uuid);
      meta("Exam").should("have.text", exam.title);
      cy.get("#accept-invite").click();
      cy.toast("Invitation accepted successfully.");
      registrations(who, schedule.name).should("have.length", 1);
    });
  });

  it("does not hand out a paid exam through its invite link", () => {
    offer({ enable_payment: 1, price: 250 }).then(({ schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/exam/invite/" + schedule.short_uuid);
      cy.contains(".result-message", "This exam requires payment to register.");
      cy.get("#accept-invite").should("not.exist");
      // The exam is not public, so there is nowhere to pay either.
      cy.contains(".result-actions a", "Register").should("not.exist");
      cy.api("schedule.accept_invitation", { invite_code: schedule.short_uuid }, { raw: true }).then((res) => {
        expect(res.status).to.eq(403);
        expect(res.body.message).to.contain("This exam requires payment to register.");
      });
      registrations(who, schedule.name).should("have.length", 0);
    });
  });
});

describe("open exams", () => {
  it("lists public exams to a guest, who logs in to register", () => {
    offer({ is_public: 1, duration: 25, description: "<p>Open to <i>everyone</i>.</p>" }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.logout();
      cy.visit("/open-exams");
      cy.contains("h1", "Open exams");
      tile(exam.title).within(() => {
        cy.contains(".badge", "Free");
        cy.contains(".badge", "Choices");
        cy.get(".tile-desc").should("have.text", "Open to everyone.");
        cy.contains(".tile-meta", "25 min");
        cy.contains(".tile-meta", "1 schedule");
        // Nothing to do until a date is chosen.
        cy.contains("button", "Login to Register").should("be.disabled");
        cy.get("select option").should("have.length", 2);
        cy.get("select").select(schedule.short_uuid);
        cy.contains("button", "Login to Register").should("not.be.disabled").click();
      });

      cy.location("search").should("eq", "?redirect-to=" + encodeURIComponent("/exams/register/" + schedule.short_uuid));
      signIn(who);
      cy.location("pathname").should("eq", "/exams/register/" + schedule.short_uuid);
      cy.contains(".result-card-title", "Exam Registration");
      meta("Exam").should("have.text", exam.title);
      meta("Duration").should("have.text", "25 min");
      meta("Status").find(".status-pill").should("have.text", "Upcoming");
      meta("Price").find(".price-display").should("have.text", "Free");

      cy.contains("#register-btn", "Register").click();
      cy.uiDialog().should("contain", "Success").and("contain", "Registration complete! Redirecting to My exams");
      cy.location().should((loc) => expect(loc.pathname + loc.hash).to.eq("/my-exams#upcoming"));
      cy.contains("#upcoming article.tile", exam.title).should("be.visible");
      registrations(who, schedule.name).should("deep.eq", [{ status: "Registered" }]);
    });
  });

  it("lets a signed-in candidate register, once", () => {
    offer({ is_public: 1 }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/open-exams");
      tile(exam.title).within(() => {
        cy.contains("button", "Login to Register").should("not.exist");
        cy.contains("button", "Register").should("be.disabled");
        cy.get("select").select(schedule.short_uuid);
        cy.contains("button", "Register").click();
      });
      cy.location("pathname").should("eq", "/exams/register/" + schedule.short_uuid);
      cy.get("#register-btn").click();
      cy.uiDialog().should("contain", "Registration complete!");
      cy.location("pathname").should("eq", "/my-exams");

      // Back on the registration page: registered already, nothing to press.
      cy.visit("/exams/register/" + schedule.short_uuid);
      cy.contains(".result-message", "You are already registered for this exam.");
      cy.get("#register-btn").should("not.exist");
      cy.contains(".result-actions a", "Browse Exams").should("have.attr", "href", "/open-exams");
      cy.api("payment.register_for_free", { schedule_id: schedule.short_uuid })
        .its("message")
        .should("eq", "You are already registered for this exam.");
      registrations(who, schedule.name).should("have.length", 1);
      // The registered candidate can open the exam when it starts.
      submissionId(who, schedule.name).should("be.a", "string");
    });
  });

  it("leads a candidate from My exams to the open exams", () => {
    offer({ is_public: 1 }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/my-exams");
      cy.contains(".open-head a", "open for registration").click();
      cy.location("pathname").should("eq", "/open-exams");
      cy.contains(".site-nav a", "Open exams").should("have.attr", "aria-current", "page");
      tile(exam.title).within(() => {
        cy.get("select").select(schedule.short_uuid);
        cy.contains("button", "Register").click();
      });
      cy.location("pathname").should("eq", "/exams/register/" + schedule.short_uuid);
      meta("Exam").should("have.text", exam.title);
    });
  });

  it("offers every date still open, and none that has started", () => {
    cy.loginAdmin();
    seedChoiceExam(1, { is_public: 1 }).then((exam) => {
      cy.seedSchedule(exam.name, { start_date_time: iso(120) }).then((soon) => {
        cy.seedSchedule(exam.name, { start_date_time: iso(-1), schedule_type: "Flexible", schedule_expire_in_days: 3 }).then((flex) => {
          // A fixed sitting already under way cannot be joined from here.
          cy.seedSchedule(exam.name, { start_date_time: iso(-1) }).then((running) => {
            cy.logout();
            cy.visit("/open-exams");
            tile(exam.title).within(() => {
              cy.contains(".tile-meta", "2 schedules");
              cy.get("select option").then(($o) => {
                const values = [...$o].map((o) => o.value);
                expect(values).to.have.members(["", soon.short_uuid, flex.short_uuid]);
                expect(values).to.not.include(running.short_uuid);
              });
              cy.get(`select option[value="${flex.short_uuid}"]`).should("contain", "(Flexible)");
              cy.get(`select option[value="${soon.short_uuid}"]`).should("not.contain", "(Flexible)");
            });
          });
        });
      });
    });
  });

  it("does not list an exam that is not public, nor register for it", () => {
    offer({ is_public: 0 }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/open-exams");
      cy.contains("h1", "Open exams");
      cy.contains("article.tile", exam.title).should("not.exist");

      cy.visit("/exams/register/" + schedule.short_uuid);
      cy.contains(".result-card-title", "Registration Unavailable");
      cy.contains(".result-message", "This exam is not available for public registration.");
      cy.get("#register-btn").should("not.exist");
      cy.api("payment.register_for_free", { schedule_id: schedule.short_uuid }, { raw: true }).its("status").should("eq", 400);
      registrations(who, schedule.name).should("have.length", 0);
    });
  });

  it("rejects a registration link with an unknown code", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    cy.visit("/exams/register/no-such-code");
    cy.contains(".result-card-title", "Registration Unavailable");
    cy.contains(".result-message", "Invalid schedule link.");
    cy.contains(".result-actions a", "Browse Exams").should("have.attr", "href", "/open-exams");
  });

  it("redirects /exams to the list", () => {
    cy.request({ url: "/exams", followRedirect: false }).then((res) => {
      expect(res.status).to.eq(302);
      expect(res.headers.location).to.eq("/open-exams");
    });
  });
});

describe("open exams: a paid exam", () => {
  // Payments are not configured on the test server.
  it("shows the price and that online payment is not available", () => {
    offer({ is_public: 1, enable_payment: 1, price: 499 }).then(({ exam, schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/open-exams");
      tile(exam.title).within(() => {
        cy.contains(".badge", "₹499");
        cy.contains(".badge", "Free").should("not.exist");
        cy.get("select").select(schedule.short_uuid);
        cy.contains("button", "Register").click();
      });

      cy.location("pathname").should("eq", "/exams/register/" + schedule.short_uuid);
      meta("Price").find(".price-display").should("have.text", "₹499");
      cy.contains(".result-message", "Online payment is not available on this site yet. Please contact the organiser to register.");
      cy.get("#register-btn").should("not.exist");
      cy.get("#pay-btn").should("not.exist");
      cy.contains(".result-actions a", "Back").should("have.attr", "href", "/open-exams");

      // Asking for a free place, or for an order, gets nowhere.
      cy.api("payment.register_for_free", { schedule_id: schedule.short_uuid }, { raw: true }).then((res) => {
        expect(res.status).to.eq(403);
        expect(res.body.message).to.contain("This exam requires payment to register.");
      });
      cy.api("payment.create_razorpay_order", { schedule_id: schedule.short_uuid }, { raw: true })
        .its("status")
        .should("be.within", 400, 599);
      registrations(who, schedule.name).should("have.length", 0);
    });
  });

  it("points a paid public exam's invite link at registration", () => {
    offer({ is_public: 1, enable_payment: 1, price: 120 }).then(({ schedule }) => {
      const who = newCandidate();
      cy.login(who);
      cy.visit("/exam/invite/" + schedule.short_uuid);
      cy.contains(".result-message", "This exam requires payment to register.");
      cy.get("#accept-invite").should("not.exist");
      cy.contains(".result-actions a", "Register").should("have.attr", "href", "/exams/register/" + schedule.short_uuid);
    });
  });
});
