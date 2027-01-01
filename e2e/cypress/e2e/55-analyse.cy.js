// The analysis page at /analyse: every exam, one exam, one schedule and one
// candidate, picked from the row of lists or by clicking a card's row. Every
// card is the same width, and the cards follow the level and the role.
import { uid } from "../support/commands";
import { people, person, choiceExam, startExam, answerPaper, warn, csv, pageStatus } from "../support/ops";

// Four finished attempts at a three-question exam (pass at 50%), in two
// schedules:
//
//   first:  a answers everything right (3/3, passed)
//           b gets question 1 right, 2 and 3 wrong (1/3, failed), after
//             two tab changes and leaving full screen once
//   second: c answers everything right (3/3, passed)
//           d loses the camera once and hands in a blank paper (0/3, failed)
//
// The data is made once; the tests only read it.
const s = {};

before(() => {
  cy.loginAdmin();
  choiceExam(3)
    .then((made) => {
      s.exam = made.exam;
      s.questions = made.questions;
      cy.seedSchedule(made.exam.name, { schedule_name: uid("First") }).then((x) => (s.first = x.name));
      cy.seedSchedule(made.exam.name, { schedule_name: uid("Second") }).then((x) => (s.second = x.name));
      return people("cand", 4);
    })
    .then((cands) => {
      [s.a, s.b, s.c, s.d] = cands;
      cy.addCandidates(s.first, [s.a.email, s.b.email]);
      cy.addCandidates(s.second, [s.c.email, s.d.email]);

      const right = () => "1";
      const firstOnly = (q) => (q.question.includes(s.questions[0]) ? "1" : "2");
      const sit = (schedule, who, answer, incidents) =>
        startExam(schedule, who.email).then((id) => {
          (incidents || []).forEach((type) => warn(id, type));
          answerPaper(id, answer);
          cy.api("submission.end_exam", { exam_submission: id });
        });
      sit(s.first, s.a, right);
      sit(s.first, s.b, firstOnly, ["tabchange", "tabchange", "fullscreenexit"]);
      sit(s.second, s.c, right);
      sit(s.second, s.d, () => null, ["nowebcam"]);

      // The first schedule was held a day before the second.
      cy.shiftSchedule(s.first, -(24 * 60 + 180));
      cy.shiftSchedule(s.second, -180);
    });
});

const card = (title) => cy.contains(".an-card h3", new RegExp(`^${title}$`)).parent();
const kinds = () => cy.get(".an-card:visible").then(($c) => [...$c].map((el) => el.dataset.kind));
// Every card of the page is exactly as wide as the others.
const sameWidths = () =>
  cy.get(".an-card:visible").should(($c) => {
    expect($c.length, "cards").to.be.greaterThan(1);
    const widths = [...$c].map((el) => Math.round(el.getBoundingClientRect().width));
    expect(new Set(widths).size, `card widths ${widths.join(", ")}`).to.eq(1);
    expect($c.text(), "every card drawn").not.to.contain("could not be drawn");
  });
const at = (q) => {
  const v = new URLSearchParams(q);
  return "/analyse" + (v.toString() ? "?" + v.toString() : "");
};
const rows = (title) => card(title).find("tbody tr");

describe("analysis: every exam", () => {
  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/analyse?period=all");
  });

  it("is in the header and shows the site's cards, all one width", () => {
    cy.get(".site-nav [href='/analyse']").should("have.attr", "aria-current", "page");
    cy.contains("h1", "Analyse");
    kinds().should("include.members", ["stats", "outcome", "funnel", "busiest", "rates", "ahead", "backlog", "alerts", "noisy", "load", "groups"]);
    sameWidths();
    cy.get("#anExam option").should("contain", s.exam.title);
    cy.get("#anSchedule").should("be.disabled");
    cy.get("#anCandidate").should("be.disabled");
  });

  it("switches the period", () => {
    cy.get("#anPeriod").should("have.value", "all").select("24h");
    cy.location("search").should("eq", "?period=24h");
    card("At a glance").should("contain", "the last 24 hours");
  });

  // The first row, not this spec's exam: in a full run, exams other specs
  // made are busier and push it off the card.
  it("opens an exam from the busiest exams", () => {
    rows("Busiest exams").first().then(($tr) => {
      const name = $tr.attr("data-exam");
      const title = $tr.find("td").first().text().trim();
      expect(name, "the row's exam").to.be.a("string").and.not.be.empty;
      cy.wrap($tr).click();
      cy.location("search").should("eq", `?exam=${encodeURIComponent(name)}`);
      cy.get("#anExam").should("have.value", name);
      cy.contains(".an-trail", title);
    });
  });
});

describe("analysis: one exam", () => {
  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/analyse");
    cy.get("#anExam").select(s.exam.name);
    cy.location("search").should("eq", `?exam=${encodeURIComponent(s.exam.name)}`);
  });

  it("shows the exam's cards, all one width", () => {
    kinds().should("deep.eq", ["summary", "results", "funnel", "scores", "schedules", "durations", "hardest", "review",
      "questions", "categories", "difficulty", "alerts", "flagged", "attention"]);
    sameWidths();
    card("At a glance").should("contain", "Submitted").and("contain", "50%");
    card("Score distribution").should("contain", "4 marked papers");
    rows("All questions").should("have.length", 3);
    rows("Schedules compared").should("have.length", 2);
  });

  it("sorts the questions", () => {
    card("All questions").find("button[data-sort='questions:success_rate']").click();
    card("All questions").find("th[aria-sort='ascending']").should("contain", "Right");
    card("All questions").find("button[data-sort='questions:success_rate']").click();
    card("All questions").find("th[aria-sort='descending']").should("contain", "Right");
  });

  it("counts the warnings and links the incidents CSV", () => {
    rows("Most flagged candidates").first().should("contain", s.b.name).and("contain", "3");
    card("Warnings by type").find("a").should("have.attr", "href").and("include", "/api/analytics/export_incidents_csv?exam_name=");
    csv(`/api/analytics/export_incidents_csv?exam_name=${encodeURIComponent(s.exam.name)}`).then((r) => {
      expect(r.length).to.eq(3);
    });
  });

  it("opens a schedule from the comparison, and a candidate from the ranking", () => {
    rows("Schedules compared").first().click();
    cy.location("search").should("include", `schedule=${encodeURIComponent(s.first)}`);
    cy.get("#anSchedule").should("have.value", s.first);
    kinds().should("deep.eq", ["summary", "results", "funnel", "scores", "ranking", "spread", "hardest", "review",
      "questions", "timeline", "alerts", "proctors", "evaluators", "attention"]);
    sameWidths();
    rows("Candidates").should("have.length", 2).first().should("contain", s.a.name);
    rows("Candidates").contains(s.b.name).click();
    cy.get("#anCandidate").find("option:selected").should("contain", s.b.email);
    kinds().should("deep.eq", ["result", "scores", "answers", "cohort", "timing", "timeline", "attention1", "gaze", "log"]);
    sameWidths();
    card("Result").should("contain", "1 / 3").and("contain", "Failed").and("contain", "2nd");
    card("Answers").find(".an-cell").should("have.length", 3);
    card("Answers").find(".an-cell.right").should("have.length", 1);
    card("Proctor log").find("a").should("have.attr", "href", `/proctor-archive?exam_schedule=${encodeURIComponent(s.first)}`);

    // Back up the trail.
    cy.contains(".an-trail button", s.exam.title).click();
    cy.location("search").should("eq", `?exam=${encodeURIComponent(s.exam.name)}`);
    cy.contains(".an-trail button", "All exams").click();
    cy.location("search").should("eq", "");
  });
});

describe("analysis: addresses and access", () => {
  it("opens the level its address asks for and drops what it cannot open", () => {
    cy.loginAdmin();
    cy.visit(at({ exam: s.exam.name, schedule: s.second }));
    cy.get("#anSchedule").should("have.value", s.second);
    rows("Candidates").should("have.length", 2);
    cy.visit(at({ exam: s.exam.name, schedule: uid("nope") }));
    cy.contains("[role=alert]", "not one of this exam");
    cy.get("#anExam").should("have.value", s.exam.name);
    cy.visit(at({ exam: uid("nope") }));
    cy.contains("[role=alert]", "not one you can analyse");
  });

  it("sends the old analytics address on", () => {
    cy.loginAdmin();
    cy.visit(`/exam-analytics?exam=${encodeURIComponent(s.exam.name)}&schedule=${encodeURIComponent(s.first)}`);
    cy.location("pathname").should("eq", "/analyse");
    cy.get("#anSchedule").should("have.value", s.first);
  });

  it("gives managers no site-wide cards", () => {
    cy.loginAdmin();
    person("mgr", ["manager"]).then((m) => {
      cy.login(m.email);
      cy.visit("/analyse");
    });
    kinds().should("include", "alerts").and("not.include", "load").and("not.include", "groups");
  });

  it("is closed to candidates and proctors", () => {
    cy.login(s.a.email);
    pageStatus("/analyse", 302);
    cy.api("analyse.get", {}, { raw: true }).its("status").should("eq", 403);
  });
});
