// The studio's Overview (/studio): what is live, a section per role held,
// and activity over a period chosen in the page. Every number is cut to
// what the user may see, so the exact counts are checked as a partner (who
// sees only their own) and a proctor (who sees only their candidates).
import { uid } from "../support/commands";
import { person, people, choiceExam, sitExam, startExam, submissionOf, warn } from "../support/ops";

// partnerSitting makes a partner with a member and an exam of its own: a
// schedule open now with two candidates (one has sat and passed, one is
// sitting with a warning) and one ten days old with one finished attempt.
// Leaves the admin signed in.
function partnerSitting() {
  const t = { partner: uid("Partner") };
  cy.loginAdmin();
  cy.api("admin.save_partner", { partner_name: t.partner });
  return person("partner")
    .then((member) => {
      t.member = member;
      cy.api("admin.add_partner_user", { partner: t.partner, email: member.email });
      return choiceExam(2, { title: uid("Partner exam"), partner: t.partner });
    })
    .then((made) => {
      t.exam = made.exam;
      return cy.seedSchedule(made.exam.name, { schedule_name: uid("Now") });
    })
    .then((s) => {
      t.now = s.name;
      return cy.seedSchedule(t.exam.name, { schedule_name: uid("Old") });
    })
    .then((s) => {
      t.old = s.name;
      return people("cand", 3);
    })
    .then((cands) => {
      t.cands = cands;
      cy.loginAdmin();
      return person("proctor", ["proctor"]);
    })
    .then((proctor) => {
      t.proctor = proctor;
      cy.loginAdmin();
      cy.setExaminers(t.now, [{ examiner: proctor.email, can_proctor: 1, can_evaluate: 0 }]);
      cy.addCandidates(t.now, [t.cands[0].email, t.cands[1].email]);
      cy.addCandidates(t.old, [t.cands[2].email]);
      // Candidate two is the other proctor's (nobody's): only one is the proctor's.
      submissionOf(t.now, t.cands[1].email).then((id) => cy.sql("UPDATE submissions SET assigned_proctor_id = NULL WHERE id = $1 RETURNING id", [id]));
      sitExam(t.now, t.cands[0].email);
      startExam(t.now, t.cands[1].email).then((id) => warn(id, "tabchange", "Candidate left the exam tab"));
      sitExam(t.old, t.cands[2].email);
      // Ten days back: the old schedule and its attempt.
      cy.sql(
        `UPDATE submissions SET exam_started_time = exam_started_time - interval '10 days',
           exam_submitted_time = exam_submitted_time - interval '10 days', updated_at = updated_at - interval '10 days'
         WHERE schedule_id = $1 RETURNING id`,
        [t.old]
      );
      cy.shiftSchedule(t.old, -10 * 24 * 60);
      cy.loginAdmin();
    })
    .then(() => t);
}

const stat = (name) => cy.get(`[data-stat="${name}"]`);

describe("studio overview", () => {
  it("shows a partner their own live exam and activity, by period", () => {
    partnerSitting().then((t) => {
      cy.login(t.member.email);
      cy.visit("/studio");
      cy.contains(".page-head p", `For ${t.partner}`);
      cy.get(".studio-tabs a").first().should("have.attr", "aria-current", "page").and("contain", "Overview");

      // Live: only this partner's schedule, with its counts and warnings.
      cy.get("#live .live-card").should("have.length", 1);
      cy.contains("#live .live-pill", "1 running");
      cy.get("#live .live-card").within(() => {
        cy.contains("h3", t.exam.title);
        cy.contains(".live-figs div", "Sitting").find("strong").should("have.text", "1");
        cy.contains(".live-figs div", "Submitted").find("strong").should("have.text", "1");
        cy.contains(".live-legend", "1 of 2 submitted");
        cy.contains(".live-warn.has", "1 warning");
        cy.contains("a", "Open schedule").should("have.attr", "href", `/partner/schedule/${encodeURIComponent(t.now)}`);
      });

      // Sections: authoring only, and no New exam button (staff make exams).
      cy.get("#authoring").should("exist");
      cy.get("#admin, #proctoring, #evaluation").should("not.exist");
      cy.get("#authoring").should("not.contain", "New exam");
      // A partner has no Certificates card: templates are the site's.
      cy.get("#authoring .feature-card").should("have.length", 4);
      cy.contains("#authoring .feature-card", "Exams").find(".feature-count").should("have.text", "1 exam");

      // Activity: the week (the default), then 24 hours, then all time.
      cy.get("#activityPeriod").should("have.value", "7d");
      stat("held").should("have.text", "1");
      stat("candidates").should("have.text", "2");
      stat("done").should("have.text", "1");
      stat("pass").should("have.text", "100%");
      cy.get("#activityPeriod").select("24h");
      stat("held").should("have.text", "1");
      stat("candidates").should("have.text", "2");
      cy.contains(".ov-chart h3", "by hour");
      cy.get(".ov-chart .bar-slot").should("have.length", 24);
      cy.get("#activityPeriod").select("30d");
      stat("held").should("have.text", "2");
      stat("candidates").should("have.text", "3");
      stat("done").should("have.text", "2");
      cy.get(".ov-chart .bar-slot").should("have.length", 30);
      cy.get("#activityPeriod").select("all");
      stat("held").should("have.text", "2");
      cy.get(".ov-chart .bar-slot").should("have.length", 12);

      // The authoring charts: their exam is the busiest, and opens its
      // analytics; nothing site-wide (load, partners and teams).
      cy.get("#topExams .rank a.name").should("have.length", 1).first()
        .should("contain", t.exam.title).and("have.attr", "href").and("include", "/exam-analytics?exam=");
      cy.get("#funnel svg.chart").should("exist");
      cy.get("#ahead svg.chart .bar-slot").should("have.length", 14);
      cy.get("#backlog .ov-big strong").invoke("text").should("match", /^\d+$/);
      cy.get("#load, #groups").should("not.exist");
    });
  });

  it("shows a proctor only their own candidates", () => {
    partnerSitting().then((t) => {
      cy.login(t.proctor.email);
      cy.visit("/studio");
      cy.contains(".page-head p", "Your assigned candidates");
      cy.get(".studio-tabs a").should("have.length", 1);
      cy.get("#proctoring").should("exist");
      cy.get("#analysis #alertTypes, #analysis #noisySessions").should("have.length", 2);
      cy.get("#topExams, #funnel, #ahead, #backlog, #load").should("not.exist");
      cy.get("#admin, #authoring, #evaluation").should("not.exist");

      // The live card counts the proctor's one candidate (who has submitted),
      // not the other one sitting with a warning.
      cy.get("#live .live-card").should("have.length", 1).within(() => {
        cy.contains(".live-legend", "1 of 1 submitted");
        cy.contains(".live-warn", "0 warnings").should("not.have.class", "has");
        cy.contains("a", "Open proctor view").should("have.attr", "href", "/proctor");
      });
      stat("candidates").should("have.text", "1");
      cy.get("#activityPeriod").select("all");
      stat("held").should("have.text", "1");
      stat("candidates").should("have.text", "1");
    });
  });

  it("gives an admin counters in the sidebar and the New exam shortcut", () => {
    cy.loginAdmin();
    cy.visit("/studio");
    cy.get(".page-head h1").should("have.text", "Studio");
    cy.get(".page-head p").should("not.exist");
    // Site-wide charts are the admin's.
    cy.get("#load svg.chart, #groups").should("exist");
    // No admin section: the site-wide counts sit beside the sidebar's links.
    cy.get("#admin").should("not.exist");
    cy.contains("aside a", "Users").find(".nav-count").invoke("text").should("match", /^\d+$/);
    cy.contains("aside a", "Exams").find(".nav-count").invoke("text").should("match", /^\d+$/);
    cy.contains("aside a", "Settings").find(".nav-count").should("not.exist");
    cy.get("#authoring").should("exist");

    cy.contains("#authoring .feature-card", "Question bank").should("have.attr", "href", "/studio/questions");
    // Staff design the certificates: a fifth card, with the templates' count.
    cy.get("#authoring .feature-card").should("have.length", 5);
    cy.contains("#authoring .feature-card", "Certificates")
      .should("have.attr", "href", "/studio/certificates")
      .find(".feature-count")
      .invoke("text")
      .should("match", /^\d+ templates$/);
    cy.contains("#authoring a", "New exam").click();
    cy.location("pathname").should("eq", "/studio/exams");
    cy.location("search").should("eq", "");
    cy.get("#examEditorModal-title").should("be.visible").and("have.text", "New exam");
  });
});
