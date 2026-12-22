// Exam analytics at /exam-analytics?exam=...: question statistics, the
// summary, the comparison of schedules, proctoring incidents and their CSV,
// for the whole exam and narrowed to one schedule.
import { uid } from "../support/commands";
import { people, person, choiceExam, startExam, answerPaper, warn, csv, sentAway } from "../support/ops";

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
      s.category = made.category;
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

const tab = (name) => cy.contains(".studio-tabs [role=tab]", name);
// drawn waits until a chart has painted something on its canvas.
const drawn = (id) =>
  cy.get(`#${id}`).should(($c) => {
    const { width, height } = $c[0];
    expect(width, `${id} width`).to.be.greaterThan(0);
    const px = $c[0].getContext("2d").getImageData(0, 0, width, height).data;
    expect(px.some((v) => v > 0), `${id} is painted`).to.equal(true);
  });
const metric = (pane, label) => cy.contains(`${pane} .ea-metric-card`, label).find(".ea-metric-value");
// The text a reader sees in each cell of a row.
const cells = ($tr) => [...$tr[0].querySelectorAll("td")].map((td) => td.innerText.replace(/\s+/g, " ").trim());
const analytics = (schedule) =>
  `/exam-analytics?exam=${encodeURIComponent(s.exam.name)}` + (schedule ? `&schedule=${encodeURIComponent(schedule)}` : "");

describe("exam analytics: the whole exam", () => {
  beforeEach(() => {
    cy.loginAdmin();
    cy.visit(analytics());
  });

  it("names the exam and covers every schedule", () => {
    cy.contains("h1", s.exam.title);
    cy.contains(".page-head p", "All Schedules");
    cy.title().should("include", s.exam.title);
    tab("Schedules").should("be.visible");
  });

  it("gives attempts and success rate for each question", () => {
    tab("Questions").should("have.attr", "aria-selected", "true").find(".count").should("have.text", "3");
    cy.get("#ea-tab-questions tbody tr").should("have.length", 3);
    const row = (i) => cy.contains("#ea-tab-questions tbody tr", s.questions[i]);

    // d attempted nothing, so three attempts each. Question 1: a, b and c
    // right. Questions 2 and 3: b wrong, two of three right.
    row(0).then(($tr) => expect(cells($tr).slice(1, 5)).to.deep.equal([s.category, "Simple", "3", "100%"]));
    row(1).then(($tr) => expect(cells($tr).slice(3, 5)).to.deep.equal(["3", "66.7%"]));
    row(2).then(($tr) => expect(cells($tr).slice(3, 5)).to.deep.equal(["3", "66.7%"]));

    // Sorting by success rate puts question 1 last, then first.
    cy.contains("#ea-tab-questions th", "Success Rate").click();
    cy.contains("#ea-tab-questions th", "Success Rate").should("contain", "▲");
    cy.get("#ea-tab-questions tbody tr").last().should("contain", s.questions[0]);
    cy.contains("#ea-tab-questions th", "Success Rate").click();
    cy.contains("#ea-tab-questions th", "Success Rate").should("contain", "▼");
    cy.get("#ea-tab-questions tbody tr").first().should("contain", s.questions[0]);
  });

  it("summarises the submitted papers", () => {
    tab("Summary").click();
    metric("#ea-tab-summary", "Total Submitted").should("have.text", "4");
    metric("#ea-tab-summary", "Pass Rate").should("have.text", "50%");
    // (3 + 1 + 3 + 0) / 4
    metric("#ea-tab-summary", "Avg Score").should("have.text", "1.75");
    metric("#ea-tab-summary", "Avg Time").invoke("text").should("match", /^\d+(\.\d)? min$/);
    cy.contains("#ea-tab-summary .ea-metric-card", "Pending Eval").should("not.be.visible");

    // Both charts are drawn.
    drawn("ea-score-dist-chart");
    drawn("ea-pass-fail-chart");

    // They follow the theme, without a second chart on the same canvas.
    cy.window().then((win) => win.Alpine.store("theme").toggle());
    drawn("ea-score-dist-chart");
    cy.window().then((win) => win.Alpine.store("theme").toggle());

    // The numbers behind them: 0 and 1 of 3 fall in the lowest two bands,
    // the two full scores in the highest.
    cy.api("analytics.get_exam_summary", { exam_name: s.exam.name }).then((m) => {
      expect(m).to.include({ total_submissions: 4, passed: 2, failed: 2, pending_eval: 0, max_score: 3, min_score: 0 });
      expect(m.score_distribution).to.deep.equal([1, 1, 0, 0, 2]);
    });
  });

  it("compares the schedules", () => {
    tab("Schedules").click();
    cy.get("#ea-tab-schedules tbody tr").should("have.length", 2);
    drawn("ea-schedule-trend-chart");

    // Oldest first: two candidates each, one of them passed.
    cy.get("#ea-tab-schedules tbody tr")
      .eq(0)
      .then(($tr) => {
        const c = cells($tr);
        expect([c[0], c[2], c[3], c[4]]).to.deep.equal([s.first, "2", "50%", "2"]);
        expect(c[1]).to.match(/^\d{4}-\d\d-\d\d$/);
      });
    cy.get("#ea-tab-schedules tbody tr")
      .eq(1)
      .then(($tr) => {
        const c = cells($tr);
        expect([c[0], c[2], c[3], c[4]]).to.deep.equal([s.second, "2", "50%", "1.5"]);
      });

    cy.contains("#ea-tab-schedules th", "Avg Score").click();
    cy.get("#ea-tab-schedules tbody tr").first().should("contain", s.second);
  });

  it("counts proctoring incidents per candidate and exports them", () => {
    tab("Incidents").click();
    tab("Incidents").find(".count").should("have.text", "2");
    metric("#ea-tab-incidents", "Total Incidents").should("have.text", "4");
    metric("#ea-tab-incidents", "Candidates Affected").should("have.text", "2");
    metric("#ea-tab-incidents", "Most Common").should("have.text", "Tab Switch");
    drawn("ea-incident-type-chart");

    // Candidate, schedule, attention, tab, monitor, webcam, face, fullscreen, other, total.
    cy.get("#ea-tab-incidents tbody tr").should("have.length", 2);
    cy.contains("#ea-tab-incidents tbody tr", s.b.email).then(($tr) => {
      const c = cells($tr);
      expect(c[0]).to.include(s.b.name);
      expect(c[1]).to.eq(s.first);
      expect(c.slice(3)).to.deep.equal(["2", "0", "0", "0", "1", "0", "3"]);
    });
    cy.contains("#ea-tab-incidents tbody tr", s.d.email).then(($tr) => {
      const c = cells($tr);
      expect(c[1]).to.eq(s.second);
      expect(c.slice(3)).to.deep.equal(["0", "0", "1", "0", "0", "0", "1"]);
    });
    cy.get("#ea-tab-incidents tbody").should("not.contain", s.a.email).and("not.contain", s.c.email);

    // The export has the same counts, one column per kind of incident.
    cy.contains("#ea-tab-incidents button", "Export CSV").should("be.visible");
    csv(`/api/analytics/export_incidents_csv?exam_name=${encodeURIComponent(s.exam.name)}`).then((rows) => {
      expect(rows[0]).to.deep.equal([
        "Candidate Name", "Email", "Schedule", "Attention Score", "Warning Count",
        "Tab Changes", "Monitor Changes", "No Webcam", "No Face", "No Face Timeout", "No Webcam Timeout", "Fullscreen Exit", "Other",
        "Total Incidents",
      ]);
      expect(rows).to.have.length(3);
      const of = (who) => rows.find((r) => r[1] === who.email);
      expect(of(s.b).slice(0, 3)).to.deep.equal([s.b.name, s.b.email, s.first]);
      expect(of(s.b).slice(4)).to.deep.equal(["3", "2", "0", "0", "0", "0", "0", "1", "0", "3"]);
      expect(of(s.d).slice(4)).to.deep.equal(["1", "0", "0", "1", "0", "0", "0", "0", "0", "1"]);
    });
  });

  it("downloads the incident export from the button", () => {
    tab("Incidents").click();
    cy.intercept("GET", "/api/analytics/export_incidents_csv*").as("export");
    cy.contains("#ea-tab-incidents button", "Export CSV").should("be.visible").click();
    cy.wait("@export").then(({ request, response }) => {
      const url = new URL(request.url);
      expect(url.searchParams.get("exam_name")).to.eq(s.exam.name);
      expect(url.searchParams.has("schedule_name")).to.eq(false);
      expect(response.statusCode).to.eq(200);
      expect(response.headers["content-disposition"]).to.eq('attachment; filename="incidents.csv"');
      expect(response.body).to.include(s.b.email).and.to.include(s.d.email);
    });
    // The page stays where it was.
    cy.location("pathname").should("eq", "/exam-analytics");
    cy.get("#ea-tab-incidents tbody tr").should("have.length", 2);
  });
});

describe("exam analytics: one schedule", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("narrows every figure to the schedule in the address", () => {
    cy.visit(analytics(s.first));
    cy.contains("h1", s.exam.title);
    cy.contains(".page-head p", s.first).should("not.contain", "All Schedules");
    // Nothing to compare one schedule with.
    tab("Schedules").should("not.be.visible");

    // a and b only: question 1 both right, the others one of two.
    cy.contains("#ea-tab-questions tbody tr", s.questions[0]).then(($tr) => expect(cells($tr).slice(3, 5)).to.deep.equal(["2", "100%"]));
    cy.contains("#ea-tab-questions tbody tr", s.questions[1]).then(($tr) => expect(cells($tr).slice(3, 5)).to.deep.equal(["2", "50%"]));

    tab("Summary").click();
    metric("#ea-tab-summary", "Total Submitted").should("have.text", "2");
    metric("#ea-tab-summary", "Pass Rate").should("have.text", "50%");
    metric("#ea-tab-summary", "Avg Score").should("have.text", "2");

    // b's incidents only, and no schedule column.
    tab("Incidents").click();
    metric("#ea-tab-incidents", "Total Incidents").should("have.text", "3");
    metric("#ea-tab-incidents", "Candidates Affected").should("have.text", "1");
    cy.get("#ea-tab-incidents tbody tr").should("have.length", 1).and("contain", s.b.email);
    cy.contains("#ea-tab-incidents th", "Schedule").should("not.exist");

    csv(
      `/api/analytics/export_incidents_csv?exam_name=${encodeURIComponent(s.exam.name)}&schedule_name=${encodeURIComponent(s.first)}`
    ).then((rows) => {
      expect(rows).to.have.length(2);
      expect(rows[1][1]).to.eq(s.b.email);
    });
  });

  it("shows the other schedule's own figures", () => {
    cy.visit(analytics(s.second));
    cy.contains(".page-head p", s.second);
    // c right; d attempted nothing.
    cy.contains("#ea-tab-questions tbody tr", s.questions[1]).then(($tr) => expect(cells($tr).slice(3, 5)).to.deep.equal(["1", "100%"]));
    tab("Summary").click();
    metric("#ea-tab-summary", "Avg Score").should("have.text", "1.5");
    tab("Incidents").click();
    metric("#ea-tab-incidents", "Most Common").should("have.text", "No Webcam");
    cy.get("#ea-tab-incidents tbody tr").should("have.length", 1).and("contain", s.d.email);
  });

  it("ignores a schedule of another exam", () => {
    choiceExam(1).then(({ exam }) => {
      cy.seedSchedule(exam.name).then((other) => {
        cy.visit(analytics(other.name));
        cy.contains("h1", s.exam.title);
        cy.contains(".page-head p", "All Schedules");
        tab("Summary").click();
        metric("#ea-tab-summary", "Total Submitted").should("have.text", "4");
      });
    });
  });
});

describe("exam analytics: nothing to show", () => {
  it("says so for an exam nobody has sat", () => {
    cy.loginAdmin();
    choiceExam(1).then(({ exam }) => {
      cy.visit(`/exam-analytics?exam=${encodeURIComponent(exam.name)}`);
      cy.contains("#ea-tab-questions .empty-state", "No data yet");
      tab("Summary").click();
      cy.contains("#ea-tab-summary .empty-state", "No submissions yet");
      tab("Schedules").click();
      cy.contains("#ea-tab-schedules .empty-state", "Need more data");
      tab("Incidents").click();
      cy.contains("#ea-tab-incidents .empty-state", "No incidents");
    });
  });

  it("asks for an exam when none is named or the name is unknown", () => {
    cy.loginAdmin();
    cy.visit("/exam-analytics");
    cy.contains(".empty-state", "No exam selected");
    cy.visit(`/exam-analytics?exam=${uid("no-such-exam")}`);
    cy.contains(".empty-state", "No exam selected");
    cy.get(".studio-tabs").should("not.exist");
  });

  it("opens every tab without a script error", () => {
    cy.loginAdmin();
    cy.visit(analytics());
    tab("Summary").click();
    drawn("ea-score-dist-chart");
    drawn("ea-pass-fail-chart");
    tab("Schedules").click();
    drawn("ea-schedule-trend-chart");
    tab("Incidents").click();
    drawn("ea-incident-type-chart");
  });

  it("is closed to candidates and proctors", () => {
    cy.loginAdmin();
    person("proctor", ["proctor", "candidate"]).then((p) => {
      cy.login(p.email);
      sentAway(`/exam-analytics?exam=${encodeURIComponent(s.exam.name)}`);
      cy.api("analytics.get_exam_summary", { exam_name: s.exam.name }, { raw: true }).its("status").should("eq", 403);
      cy.request({
        url: `/api/analytics/export_incidents_csv?exam_name=${encodeURIComponent(s.exam.name)}`,
        failOnStatusCode: false,
        followRedirect: false,
      })
        .its("status")
        .should("eq", 403);
    });
  });
});
