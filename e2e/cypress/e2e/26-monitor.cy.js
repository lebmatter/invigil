// The live monitor (/monitor): the exams running now, and one of them as it
// runs, as staff see it. The partner's view is in 56-partner.cy.js.
import { uid } from "../support/commands";
import { people, choiceExam, sitExam, startExam, warn } from "../support/ops";

// running makes an exam of two questions with a schedule open now and four
// candidates: one passed, one failed, one sitting with two warnings, one not
// started. Leaves the admin signed in.
function running() {
  const t = {};
  cy.loginAdmin();
  return choiceExam(2, { title: uid("Monitored") })
    .then((made) => {
      t.exam = made.exam;
      return cy.seedSchedule(made.exam.name, { schedule_name: `${uid("Now")}, live` });
    })
    .then((s) => {
      t.schedule = s.name;
      return people("cand", 5);
    })
    .then(([pass, fail, sitting, waiting, late]) => {
      Object.assign(t, { pass, fail, sitting, waiting, late });
      cy.addCandidates(t.schedule, [pass.email, fail.email, sitting.email, waiting.email]);
      sitExam(t.schedule, pass.email, () => "1");
      sitExam(t.schedule, fail.email, () => "2");
      startExam(t.schedule, sitting.email).then((id) => {
        warn(id, "tabchange");
        warn(id, "noface");
      });
      cy.loginAdmin();
    })
    .then(() => t);
}

const fig = (label) => cy.contains(".mon-fig", label).find("strong");
const stat = (panel, label) => cy.get(panel).contains(".mon-stats > div", label).find("strong");

describe("live monitor", () => {
  it("lists the running exams in the sidebar's Live monitor, and follows one", () => {
    running().then((t) => {
      cy.visit("/studio");
      cy.get("aside").contains("a", "Live monitor").click();
      cy.location("pathname").should("eq", "/monitor");
      cy.contains("h1", "Live monitor").find(".live-pill").should("contain", "running");

      // The card opens the schedule.
      cy.contains(".live-card", t.exam.title).find("a.live-link").click();
      cy.location("pathname").should("eq", `/monitor/${encodeURIComponent(t.schedule)}`);
      cy.contains("h1", t.exam.title);
      cy.get(".mon-sub").should("contain", t.schedule);
      cy.get(".mon-state .live-pill").should("contain", "Live");
      cy.get(".mon-countdown").invoke("text").should("match", /^Ends in \d/);

      // Where the candidates are.
      fig("Sitting now").should("have.text", "1");
      fig("Submitted").should("have.text", "2");
      fig("Not started").should("have.text", "1");
      fig("Registered").should("have.text", "4");

      // Proctoring: two warnings, both on the one sitting, who is flagged.
      stat("#mon-proctoring", "Warnings").should("have.text", "2");
      stat("#mon-proctoring", "Flagged now").should("have.text", "1");
      cy.get("#mon-proctoring .mon-bar").should("have.length", 2);
      cy.contains("#mon-proctoring .mon-bar", "Tab changes").should("contain", "1");
      cy.contains("#mon-proctoring .mon-bar", "No face").should("contain", "1");

      // Results so far.
      stat("#mon-results", "Pass rate").should("have.text", "50%");
      stat("#mon-results", "Passed").should("have.text", "1");
      stat("#mon-results", "Failed").should("have.text", "1");
      stat("#mon-results", "Average").should("have.text", "1 / 2");
      cy.get("#mon-results .mon-hist-col").should("have.length", 5);

      // Candidates: the one sitting first, flagged, with time left.
      cy.get("#mon-candidates tbody tr").first().within(() => {
        cy.contains(t.sitting.email);
        cy.contains(".badge", "Sitting");
        cy.contains("td", /left$/);
        cy.get("td.warn").first().should("have.text", "2");
      });
      cy.get("#mon-candidates tbody tr.flagged").should("have.length", 1);
      cy.contains("#mon-candidates tr", t.pass.email).should("contain", "2 / 2").and("contain", "Passed");
      cy.contains("#mon-candidates tr", t.fail.email).should("contain", "0 / 2").and("contain", "Failed");

      // Filters and search.
      cy.contains("#mon-candidates .seg button", "Flagged (1)").click();
      cy.get("#mon-candidates tbody tr").should("have.length", 1).and("contain", t.sitting.email);
      cy.contains("#mon-candidates .seg button", "Not started (1)").click();
      cy.get("#mon-candidates tbody tr").should("have.length", 1).and("contain", t.waiting.email);
      cy.contains("#mon-candidates .seg button", "All (4)").click();
      cy.get("#mon-candidates .mon-search").type(t.fail.email);
      cy.get("#mon-candidates tbody tr").should("have.length", 1).and("contain", t.fail.email);

      // A refresh picks up what changed: one more candidate is added.
      cy.api("studio.add_candidates_to_schedule", { schedule_name: t.schedule, emails: t.late.email });
      cy.get("#mon-candidates .mon-search").clear();
      cy.contains(".mon-state button", "Refresh").click();
      fig("Registered").should("have.text", "5");
      fig("Not started").should("have.text", "2");
      cy.contains("#mon-candidates .seg button", "All (5)");

      // Admins also reach the admin board and the proctor view.
      cy.contains(".mon-links a", "Admin board").should("have.attr", "href", `/admin/schedules/${encodeURIComponent(t.schedule)}`);
      cy.contains(".mon-links a", "Proctor view").should("have.attr", "href", "/proctor");
    });
  });

  it("is reached from the studio's live banner and the schedule menu", () => {
    running().then((t) => {
      cy.visit("/studio/exams");
      cy.contains('section.view:visible > [role="alert"]', t.exam.title)
        .contains("a", "Live monitor")
        .should("have.attr", "href", `/monitor/${encodeURIComponent(t.schedule)}`);
      cy.visit(`/admin/schedules/${encodeURIComponent(t.schedule)}`);
      cy.get("#adminScheduleModal[open]")
        .contains("a", "Live monitor")
        .should("have.attr", "href", `/monitor/${encodeURIComponent(t.schedule)}`);
    });
  });
});
