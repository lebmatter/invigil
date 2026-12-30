// Admin > Submissions: the list of every attempt with its search and
// filters, and the page of one attempt with its tabs (extra time,
// examiners, termination, messages, recordings and gaze metrics).
import { person, people, choiceExam, sitExam, startExam, submissionOf, warn } from "../support/ops";

// attempts seeds a running schedule with two examiners and three
// candidates: a has submitted, b is in the exam (and has sent a message and
// a warning), c has not started. Leaves the admin signed in.
function attempts() {
  const s = {};
  cy.loginAdmin();
  return choiceExam(2, { enable_chat: 1 })
    .then((made) => {
      s.exam = made.exam;
      return cy.seedSchedule(made.exam.name);
    })
    .then((schedule) => {
      s.schedule = schedule.name;
      return people("examiner", 2, ["proctor", "evaluator"]);
    })
    .then((examiners) => {
      [s.one, s.two] = examiners;
      return people("cand", 3);
    })
    .then((cands) => {
      [s.a, s.b, s.c] = cands;
      cy.setExaminers(s.schedule, [
        { examiner: s.one.email, can_proctor: 1, can_evaluate: 1 },
        { examiner: s.two.email, can_proctor: 1, can_evaluate: 0 },
      ]);
      cy.addCandidates(s.schedule, cands.map((c) => c.email));
      cands.forEach((c) => {
        submissionOf(s.schedule, c.email).then((id) => {
          c.submission = id;
          cy.api("admin.reassign_submission", { submission: id, proctor: s.one.email, evaluator: s.one.email });
        });
      });
      sitExam(s.schedule, s.a.email);
      startExam(s.schedule, s.b.email).then((id) => {
        cy.api("submission.post_exam_message", { exam_submission: id, message: "May I use a calculator?", type_of_message: "General" });
        warn(id, "tabchange", "Candidate switched tabs");
      });
      cy.loginAdmin();
    })
    .then(() => s);
}

const SUBMISSIONS = '[data-table="submissions"]';
const panel = () => cy.get(SUBMISSIONS);
const rows = () => panel().find("tbody tr");
const dialog = () => cy.get("#submission-page");
const fact = (label) => dialog().contains(".badge.outline", new RegExp(`^${label}: `)).find("strong");
const tab = (label) => dialog().contains(".studio-tabs a", label);
// view is one of the two views of the Recordings tab.
const view = (label) => dialog().contains(".seg a", label);

// open opens an attempt's page from its address, on one of its tabs.
function open(id, view) {
  cy.visit(`/admin/submissions/${id}${view ? "/" + view : ""}`);
  dialog().find("h1").should("be.visible");
}

describe("admin submissions: list", () => {
  it("searches and filters the attempts", () => {
    attempts().then((s) => {
      // The schedule filter offers the schedules, loaded with the page.
      cy.intercept("POST", "/api/admin/get_schedules").as("schedules");
      cy.visit("/admin/submissions");
      cy.contains("h1", "Submissions");
      cy.wait("@schedules");

      // By schedule: its three attempts, each with exam, status and marks.
      cy.dtFilter(SUBMISSIONS, "schedule", s.schedule);
      rows().should("have.length", 3);
      panel().contains("tbody tr", s.a.email).within(() => {
        cy.contains("td", s.a.name);
        cy.contains("td", s.exam.title);
        cy.contains("td", s.schedule);
        cy.contains(".badge", "Submitted");
        cy.contains("td", "2 / 2");
        cy.contains("td", "Passed");
      });

      // And by status within it.
      cy.dtFilter(SUBMISSIONS, "status", "Started");
      rows().should("have.length", 1).and("contain", s.b.email);
      cy.dtFilter(SUBMISSIONS, "status", "Registered");
      rows().should("have.length", 1).and("contain", s.c.email);
      cy.dtFilter(SUBMISSIONS, "status", "Terminated");
      rows().should("have.length", 1).and("contain", "No submissions match.");
      // The filters are in the address: a reload keeps them.
      cy.reload();
      rows().should("have.length", 1).and("contain", "No submissions match.");
      panel().find(".dt-bar").should("contain", "Terminated").and("contain", s.schedule);

      // Search by email, by name and by submission id, across schedules.
      cy.dtUnfilter(SUBMISSIONS, "status");
      cy.dtUnfilter(SUBMISSIONS, "schedule");
      const search = (text) => panel().find("input[type=search]").clear().type(text);
      search(s.b.email);
      rows().should("have.length", 1).and("contain", s.b.name);
      search(s.c.last);
      rows().should("have.length", 1).and("contain", s.c.email);
      search(s.a.submission);
      rows().should("have.length", 1).and("contain", s.a.email);
      search("no-such-candidate-anywhere");
      rows().should("have.length", 1).and("contain", "No submissions match.");

      // The schedule's attempts by marks, highest first.
      panel().find("input[type=search]").clear();
      cy.dtFilter(SUBMISSIONS, "schedule", s.schedule);
      const marks = () => panel().contains("th", "Marks");
      cy.dtSort(SUBMISSIONS, "Marks", "desc");
      marks().should("have.attr", "aria-sort", "descending");
      rows().should("have.length", 3).first().should("contain", s.a.email);

      // A row opens the attempt's page; Back returns to the list as it was.
      panel().contains("tbody tr", s.a.email).click();
      cy.location("pathname").should("eq", `/admin/submissions/${s.a.submission}`);
      dialog().contains("h1", s.a.name);
      panel().should("not.be.visible");
      cy.go("back");
      cy.location("pathname").should("eq", "/admin/submissions");
      rows().should("have.length", 3).first().should("contain", s.a.email);
      panel().find(".dt-bar").should("contain", s.schedule);
    });
  });
});

describe("admin submissions: one attempt", () => {
  it("opens from /admin/submissions/<id> with the attempt's facts, messages and warnings", () => {
    attempts().then((s) => {
      open(s.b.submission);
      dialog().within(() => {
        cy.contains("h1", s.b.name);
        cy.contains("h1 .badge", "Started");
        cy.contains("p", s.b.email).should("contain", s.exam.title).and("contain", s.schedule);
        cy.contains(".studio-tabs a[aria-current=page]", "Overview");
        cy.contains("p", "Submitted: not yet");
        cy.contains("a", "Result page").should("have.attr", "href", `/exam/${s.b.submission}`);
      });
      fact("Marks").should("have.text", "0 / 2");
      fact("Result").should("have.text", "NA");
      fact("Warnings").should("have.text", "1");

      // The chat and the warning, oldest first, each with its kind and
      // sender, on the Messages tab, whose count is on the tab.
      tab("Messages").find(".count").should("have.text", "2");
      tab("Messages").click();
      cy.location("pathname").should("eq", `/admin/submissions/${s.b.submission}/messages`);
      dialog().find("#sub-extra").should("not.be.visible");
      dialog().find(".log > div").should("have.length", 2);
      dialog().find(".log > div").eq(0).should("contain", "General").and("contain", "Candidate").and("contain", "May I use a calculator?");
      dialog().find(".log > div").eq(1).should("contain", "Warning").and("contain", "Candidate switched tabs");

      // The schedule in the heading leads to its page.
      dialog().contains(".page-head p a", s.schedule).click();
      cy.location("pathname").should("eq", `/admin/schedules/${encodeURIComponent(s.schedule)}`);
      cy.get("#schedule-page").contains("h1", s.schedule);

      // An attempt nobody wrote to says so.
      open(s.c.submission);
      dialog().contains("h1", s.c.name);
      dialog().contains("p", "Started: not yet");
      tab("Messages").click();
      dialog().contains("h2", "Messages and warnings").parents(".panel").contains("p", "None.").should("be.visible");
    });
  });

  it("says so when the attempt does not exist", () => {
    cy.loginAdmin();
    cy.visit("/admin/submissions/no-such-attempt/gaze");
    dialog().find('[role="alert"]').should("be.visible").and("contain", "This submission cannot be shown");
    cy.get("dialog[open]").should("not.exist");
  });

  it("copes without gaze data and without a recordings bucket", () => {
    attempts().then((s) => {
      // Recordings and gaze load when their view is first opened.
      cy.intercept("POST", "/api/proctor/get_submission_gaze_data").as("gaze");
      cy.intercept("POST", "/api/submission/exam_video_list").as("videos");
      open(s.a.submission);
      dialog().contains("h1", s.a.name);
      dialog().contains(".studio-tabs a", "Gaze").should("not.exist");

      // No bucket is configured: a note, not an error dialog, and no player.
      tab("Recordings").click();
      cy.wait("@videos");
      view("Video and screenshots").should("have.attr", "aria-current", "page");
      dialog().contains("p", "No recordings or screenshots.").should("be.visible");
      dialog().find("video").should("not.be.visible");
      cy.get("dialog[open]").should("not.exist");

      // Gaze is the tab's other view.
      view("Gaze").click();
      cy.wait("@gaze");
      cy.location("pathname").should("match", /\/gaze$/);
      tab("Recordings").should("have.attr", "aria-current", "page");
      dialog().contains("p", "No gaze data was recorded.").should("be.visible");
      dialog().contains("p", "No recordings or screenshots.").should("not.be.visible");
      dialog().find("#admin-gaze-timeline").should("not.be.visible");

      // The view's address opens the page on it.
      open(s.a.submission, "gaze");
      tab("Recordings").should("have.attr", "aria-current", "page");
      view("Gaze").should("have.attr", "aria-current", "page");
      dialog().contains("p", "No gaze data was recorded.").should("be.visible");
    });
  });

  it("plays the recordings' chunks in one player, oldest first", () => {
    attempts().then((s) => {
      // Keyed "<unix ms>-<suffix>" as the server names them, out of order;
      // the shorter first key would sort last as text.
      const videos = { "1700000020000-c3": "/chunks/c.webm", "999990000000-z9": "/chunks/a.webm", "1700000010000-b2": "/chunks/b.webm" };
      cy.intercept("POST", "/api/submission/exam_video_list", { body: { message: { videos } } }).as("videos");
      cy.intercept("GET", "/chunks/*", { statusCode: 404 });
      open(s.a.submission, "recordings");
      cy.wait("@videos");

      // One player, cued on the first chunk, not a button per chunk.
      dialog().find("#admin-player-video").should("be.visible").and("have.attr", "src", "/chunks/a.webm");
      dialog().find("#admin-player-index").should("have.text", "1/3");
      dialog().contains("button", /^Part /).should("not.exist");

      dialog().find('[aria-label="Next chunk"]').click();
      dialog().find("#admin-player-index").should("have.text", "2/3");
      dialog().find("#admin-player-video").should("have.attr", "src", "/chunks/b.webm");
      dialog().find('[aria-label="Next chunk"]').click();
      dialog().find('[aria-label="Next chunk"]').click();
      dialog().find("#admin-player-index").should("have.text", "3/3");
      dialog().find('[aria-label="Previous chunk"]').click();
      dialog().find("#admin-player-index").should("have.text", "2/3");
    });
  });

  it("gives extra time to an open attempt only", () => {
    attempts().then((s) => {
      open(s.b.submission);
      dialog().find("#sub-extra").should("have.value", "0").clear().type("15");
      dialog().find("#sub-extra").parent().contains("button", "Set").click();
      cy.toast("Extra time set to 15 minutes");
      cy.sql("SELECT additional_time_given FROM submissions WHERE id = $1", [s.b.submission]).its("0.additional_time_given").should("eq", 15);

      // The candidate's clock runs 15 minutes longer than the exam's 30.
      cy.sql("SELECT exam_started_time FROM submissions WHERE id = $1", [s.b.submission]).then((r) => {
        const started = new Date(r[0].exam_started_time).getTime();
        cy.login(s.b.email);
        cy.api("submission.start_exam", { exam_submission: s.b.submission }).then((m) => {
          expect(new Date(m.end_time).getTime()).to.be.greaterThan(started + 30 * 60000);
        });
        cy.loginAdmin();
      });

      // More than ten hours is refused.
      open(s.b.submission);
      dialog().find("#sub-extra").should("have.value", "15").clear().type("601");
      dialog().find("#sub-extra").parent().contains("button", "Set").click();
      cy.uiDialog().should("contain", "Extra time must be between 0 and 600 minutes");
      cy.sql("SELECT additional_time_given FROM submissions WHERE id = $1", [s.b.submission]).its("0.additional_time_given").should("eq", 15);

      // A paper already handed in takes none.
      open(s.a.submission);
      dialog().contains(".badge", "Submitted");
      dialog().find("#sub-extra").should("be.disabled");
      dialog().find("#sub-extra").parent().contains("button", "Set").should("be.disabled");
      dialog().contains("button", "Terminate exam").should("not.be.visible");
    });
  });

  it("reassigns the proctor and the evaluator among the schedule's examiners", () => {
    attempts().then((s) => {
      open(s.b.submission);
      // Both examiners proctor; only the first evaluates.
      dialog().find("#sub-proctor").should("have.value", s.one.email);
      dialog().find("#sub-proctor option:not([disabled])").should("have.length", 2);
      dialog().find("#sub-evaluator option:not([disabled])").should("have.length", 1).and("have.value", s.one.email);

      dialog().find("#sub-proctor").select(s.two.name);
      cy.toast("Examiners updated");
      cy.sql(
        `SELECT p.email AS proctor, e.email AS evaluator FROM submissions sub
         JOIN users p ON p.id = sub.assigned_proctor_id JOIN users e ON e.id = sub.assigned_evaluator_id WHERE sub.id = $1`,
        [s.b.submission]
      ).should("deep.equal", [{ proctor: s.two.email, evaluator: s.one.email }]);

      // The new proctor has the candidate on their board; the old one has not.
      cy.login(s.two.email);
      cy.visit("/proctor");
      cy.get("#tab-live .video-card .candidate-name").should("have.length", 1).and("have.text", s.b.name);
      cy.login(s.one.email);
      cy.visit("/proctor");
      cy.contains(".proctor-tabs [role=tab]", "Live").find(".count").should("have.text", "0");
      cy.get("body").should("not.contain", s.b.name);

      // Someone who is not an examiner of the schedule is refused.
      cy.loginAdmin();
      person("proctor", ["proctor"]).then((stranger) => {
        cy.api("admin.reassign_submission", { submission: s.b.submission, proctor: stranger.email }, { raw: true }).then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.include("is not a proctor of this schedule");
        });
      });
    });
  });

  it("terminates an attempt after a confirmation", () => {
    attempts().then((s) => {
      open(s.b.submission);
      dialog().recordAction("Terminate exam");

      // "No" leaves the exam running.
      cy.uiDialog().should("contain", "Terminate this candidate's exam? This cannot be undone.");
      cy.confirmDialog("No");
      cy.uiDialog().should("not.exist");
      cy.sql("SELECT status FROM submissions WHERE id = $1", [s.b.submission]).its("0.status").should("eq", "Started");

      dialog().recordAction("Terminate exam");
      cy.confirmDialog("Yes");
      dialog().contains(".badge", "Terminated");
      dialog().contains("button", "Terminate exam").should("not.be.visible");
      dialog().find("#sub-extra").should("be.disabled");
      cy.sql("SELECT status FROM submissions WHERE id = $1", [s.b.submission]).its("0.status").should("eq", "Terminated");

      // Opened again, the log ends with the system's notice.
      open(s.b.submission, "messages");
      dialog().find(".log > div").should("have.length", 3).last().should("contain", "Critical").and("contain", "System").and("contain", "Exam is terminated.");
    });
  });
});
