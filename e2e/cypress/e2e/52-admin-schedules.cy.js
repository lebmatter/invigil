// Admin > Schedules: following a schedule while it runs and closing it
// out: the list and its status filter, the live board, adding candidates in
// bulk, recomputing results, force-terminating, the CSV exports and the
// invite link.
import { email, iso } from "../support/commands";
import { person, people, choiceExam, sitExam, startExam, submissionOf, csv } from "../support/ops";

// running seeds a two-question exam with a running schedule and three
// candidates: a has passed (2/2), b is in the middle of the exam, c has
// not started. Leaves the admin signed in.
function running() {
  const s = {};
  cy.loginAdmin();
  return choiceExam(2)
    .then((made) => {
      s.exam = made.exam;
      s.questions = made.questions;
      return cy.seedSchedule(made.exam.name);
    })
    .then((schedule) => {
      s.schedule = schedule.name;
      return people("cand", 3);
    })
    .then((cands) => {
      [s.a, s.b, s.c] = cands;
      cy.addCandidates(s.schedule, cands.map((c) => c.email));
      sitExam(s.schedule, s.a.email).then((id) => {
        s.a.submission = id;
      });
      startExam(s.schedule, s.b.email).then((id) => {
        s.b.submission = id;
      });
      submissionOf(s.schedule, s.c.email).then((id) => {
        s.c.submission = id;
      });
      cy.loginAdmin();
    })
    .then(() => s);
}

// The list of schedules, and the board of one: the dialog its row opens.
const list = () => cy.get('[data-table="schedules"]');
const board = () => cy.get("#adminScheduleModal[open]");
const row = (who) => board().contains("tbody tr", who.email);
const count = (status) => board().contains(".badge.outline", new RegExp(`^${status}: `)).find("strong");

describe("admin schedules: list", () => {
  it("lists schedules with their status and filters by it", () => {
    const s = {};
    cy.loginAdmin();
    choiceExam(1).then((made) => {
      s.exam = made.exam;
      cy.seedSchedule(made.exam.name).then((x) => (s.ongoing = x.name));
      cy.seedSchedule(made.exam.name, { start_date_time: iso(24 * 60) }).then((x) => (s.upcoming = x.name));
      cy.seedSchedule(made.exam.name).then((x) => {
        s.completed = x.name;
        cy.shiftSchedule(x.name, -180);
      });
      person("cand").then((c) => cy.addCandidates(s.ongoing, [c.email]));
    });

    cy.visit("/admin/schedules");
    cy.contains("h1", "Schedules");
    cy.then(() => {
      // The list is paged and other specs leave schedules behind: this
      // test looks at the schedules of its own exam.
      list().find('input[aria-label="Search schedules"]').type(s.exam.title);
      const rows = () => list().find("tbody tr.row-link");
      const item = (name) => list().contains("tbody tr", name);
      rows().should("have.length", 3);
      item(s.ongoing).within(() => {
        cy.contains(".badge", "Ongoing");
        cy.contains("td", s.exam.title);
        cy.get("td").last().should("have.text", "1");
      });
      item(s.upcoming).contains(".badge", "Upcoming");
      item(s.completed).contains(".badge", "Completed");
      item(s.completed).find("td").last().should("have.text", "0");
      // What runs now comes first, then what is coming, then the past.
      rows().eq(0).should("contain", s.ongoing);
      rows().eq(1).should("contain", s.upcoming);
      rows().eq(2).should("contain", s.completed);
      cy.get("#adminScheduleModal").should("not.have.attr", "open");

      // Each status shows its own schedules only.
      const only = (status, shown) => {
        list().find('select[aria-label="Filter by status"]').select(status);
        rows().should("have.length", 1).and("contain", shown);
        list().find("tbody .badge").each(($b) => expect($b.text()).to.eq(status));
        list().find(".panel-foot").should("contain", "1–1 of 1");
      };
      only("Upcoming", s.upcoming);
      only("Completed", s.completed);
      only("Ongoing", s.ongoing);

      list().find('select[aria-label="Filter by status"]').select("All statuses");
      rows().should("have.length", 3);

      // A column header sorts the list: by candidates, most first.
      const head = () => list().contains("th", "Candidates");
      head().find("button").click();
      head().find("button").click();
      head().should("have.attr", "aria-sort", "descending");
      rows().eq(0).should("contain", s.ongoing);

      // The exam filter offers the exams that have schedules.
      list().find('input[aria-label="Search schedules"]').clear();
      list().find('select[aria-label="Filter by exam"]').select(s.exam.title);
      rows().should("have.length", 3);
    });
  });
});

describe("admin schedules: board", () => {
  it("shows the candidates of a schedule and a count per status", () => {
    running().then((s) => {
      cy.visit("/admin/schedules");
      list().find('input[aria-label="Search schedules"]').type(s.schedule);
      list().contains("tbody tr", s.schedule).click();

      board().within(() => {
        cy.contains("h3", s.schedule);
        cy.contains(".dlg-body > div > .actions .badge", "Ongoing");
        cy.contains("Refreshes every 30 seconds").should("be.visible");
        cy.contains("p", s.exam.title);
      });
      count("Submitted").should("have.text", "1");
      count("Started").should("have.text", "1");
      count("Registered").should("have.text", "1");

      row(s.a).within(() => {
        cy.contains("td", s.a.name);
        cy.contains(".badge", "Submitted");
        cy.contains("td", "2 / 2");
        cy.contains("td", "Passed");
      });
      row(s.b).within(() => {
        cy.contains(".badge", "Started");
        cy.contains("td", "0 / 2");
      });
      row(s.c).contains(".badge", "Registered");
      board().find("tbody tr").should("have.length", 3);

      // A running schedule has no archive and, with no certificate
      // template on the exam, nothing to certify.
      board().contains("a", "Proctor archive").should("not.be.visible");
      board().contains("button", "Send certificates").should("not.be.visible");

      // A row opens that attempt, over the board.
      row(s.a).click();
      cy.get("#adminSubmissionModal[open]").within(() => {
        cy.contains("h3", s.a.name);
        cy.contains(s.a.email);
      });
    });
  });

  it("opens straight on a schedule from /admin/schedules/<name>", () => {
    running().then((s) => {
      cy.shiftSchedule(s.schedule, -180);
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      board().contains("h3", s.schedule);
      board().contains(".dlg-body > div > .actions .badge", "Completed");
      board().find("tbody tr").should("have.length", 3);
      // Time ran out: the paper under way was handed in, the unused
      // registration closed.
      row(s.b).contains(".badge", "Submitted");
      row(s.c).contains(".badge", "Not Attempted");
      count("Submitted").should("have.text", "2");
      board().contains("Refreshes every 30 seconds").should("not.be.visible");
      board()
        .contains("a", "Proctor archive")
        .should("be.visible")
        .and("have.attr", "href", `/proctor-archive?exam_schedule=${encodeURIComponent(s.schedule)}`);
    });
  });

  it("adds candidates in bulk and reports who was added, already there or unknown", () => {
    running().then((s) => {
      const unknown = email("nobody");
      people("cand", 2).then(([d, e]) => {
        cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
        board().find("tbody tr").should("have.length", 3);
        board().contains("button", /^Add$/).should("be.disabled");

        // Two new people, one already registered, one with no account;
        // commas, spaces and new lines all separate addresses.
        board().find("#bulk-emails").type(`${d.email}, ${s.a.email}\n${unknown} ${e.email}`);
        board().contains("button", /^Add$/).click();
        cy.toast("2 added, 1 already registered, 1 not accepted");

        // The refused address stays in the box to be corrected.
        board().find("#bulk-emails").should("have.value", unknown);
        board().find("tbody tr").should("have.length", 5);
        row(d).contains(".badge", "Registered");
        row(e).contains(".badge", "Registered");
        count("Registered").should("have.text", "3");
        board().find("tbody").should("not.contain", unknown);

        cy.sql("SELECT COUNT(*)::int AS n FROM submissions WHERE schedule_id = $1", [s.schedule]).its("0.n").should("eq", 5);
      });
    });
  });

  it("refuses new candidates once the schedule is over", () => {
    running().then((s) => {
      person("cand").then((d) => {
        cy.shiftSchedule(s.schedule, -180);
        cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
        board().find("#bulk-emails").type(d.email);
        board().contains("button", /^Add$/).click();
        cy.uiDialog().should("contain", "This schedule is over; candidates can no longer be added");
        cy.sql("SELECT COUNT(*)::int AS n FROM submissions WHERE schedule_id = $1", [s.schedule]).its("0.n").should("eq", 3);
      });
    });
  });

  it("recomputes results from the answers", () => {
    running().then((s) => {
      // A result that no longer matches the answers, as after a corrected
      // answer key.
      cy.sql("UPDATE submissions SET total_marks = 0, result_status = 'Failed' WHERE id = $1 RETURNING id", [s.a.submission]);
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      row(s.a).should("contain", "0 / 2").and("contain", "Failed");

      board().contains("button", "Recompute results").click();
      cy.toast("1 result(s) updated");
      row(s.a).should("contain", "2 / 2").and("contain", "Passed");
      cy.sql("SELECT total_marks, result_status FROM submissions WHERE id = $1", [s.a.submission]).should("deep.equal", [
        { total_marks: 2, result_status: "Passed" },
      ]);

      // Nothing is left to correct.
      board().contains("button", "Recompute results").click();
      cy.toast("0 result(s) updated");
    });
  });

  it("force-terminates the open exams only after the schedule name is typed", () => {
    running().then((s) => {
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      board().find('[role="alert"][data-variant="danger"]').should("not.be.visible");
      board().contains("button", "Force terminate").click();
      board()
        .find('[role="alert"][data-variant="danger"]')
        .should("be.visible")
        .and("contain", "It cannot be undone")
        .and("contain", s.schedule);

      // Nothing happens until the name matches.
      board().contains("button", "Terminate all").should("be.disabled");
      board().find('input[aria-label="Schedule name to confirm"]').type("something else");
      board().contains("button", "Terminate all").should("be.disabled");
      board().find('input[aria-label="Schedule name to confirm"]').clear().type(s.schedule);
      board().contains("button", "Terminate all").should("be.enabled").click();

      // The started and the registered exam end; the submitted paper stays.
      cy.toast("2 exam(s) terminated");
      row(s.b).contains(".badge", "Terminated");
      row(s.c).contains(".badge", "Terminated");
      row(s.a).contains(".badge", "Submitted");
      count("Terminated").should("have.text", "2");
      board().find('[role="alert"][data-variant="danger"]').should("not.be.visible");

      cy.sql("SELECT status FROM submissions WHERE schedule_id = $1 ORDER BY status", [s.schedule]).should("deep.equal", [
        { status: "Submitted" },
        { status: "Terminated" },
        { status: "Terminated" },
      ]);
      // The server wants the name too, whatever the page sends.
      cy.api("admin.terminate_schedule", { schedule: s.schedule, confirm: "yes" }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.include("Type the schedule name to confirm");
      });
    });
  });

  it("exports results and answers as CSV", () => {
    running().then((s) => {
      // b answers the first question wrongly and stays in the exam.
      cy.login(s.b.email);
      cy.api("submission.get_question", { exam_submission: s.b.submission, qsno: 1 }).then((q) =>
        cy.api("submission.submit_question_response", { exam_submission: s.b.submission, qs_name: q.name, qs_no: 1, answer: "2" })
      );
      cy.loginAdmin();

      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      const q = encodeURIComponent(s.schedule);
      board().contains("a", "Export results (CSV)").should("have.attr", "href", `/admin/export/results?schedule=${q}`);
      board().contains("a", "Export answers (CSV)").should("have.attr", "href", `/admin/export/answers?schedule=${q}`);

      // Results: one row per candidate.
      cy.request(`/admin/export/results?schedule=${q}`).then((res) => {
        expect(res.headers["content-disposition"]).to.match(/^attachment; filename="results-.+\.csv"$/);
      });
      csv(`/admin/export/results?schedule=${q}`).then((rows) => {
        expect(rows[0]).to.deep.equal([
          "Submission", "Candidate", "Email", "Status", "Marks", "Out of", "Result", "Evaluation",
          "Warnings", "Attention score", "Extra minutes", "Started", "Submitted", "Proctor", "Evaluator",
        ]);
        expect(rows).to.have.length(4);
        const of = (who) => rows.find((r) => r[2] === who.email);
        expect(of(s.a).slice(0, 7)).to.deep.equal([s.a.submission, s.a.name, s.a.email, "Submitted", "2", "2", "Passed"]);
        expect(of(s.a)[12], "a's submitted time").to.match(/^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/);
        expect(of(s.b).slice(3, 7)).to.deep.equal(["Started", "0", "2", "NA"]);
        expect(of(s.b)[12], "b has not submitted").to.eq("");
        expect(of(s.c).slice(3, 5)).to.deep.equal(["Registered", "0"]);
        expect(of(s.c)[11], "c has not started").to.eq("");
      });

      // Answers: one row per candidate per question of a started paper.
      csv(`/admin/export/answers?schedule=${q}`).then((rows) => {
        expect(rows[0]).to.deep.equal([
          "Submission", "Candidate", "Email", "Status", "No.", "Question ID", "Question", "Type",
          "Answer", "Correct", "Evaluation", "Mark", "Out of", "Evaluator response",
        ]);
        const of = (who) => rows.filter((r) => r[2] === who.email);
        expect(rows).to.have.length(5);
        expect(of(s.c), "c has no paper yet").to.have.length(0);

        expect(of(s.a).map((r) => r[4])).to.deep.equal(["1", "2"]);
        of(s.a).forEach((r) => {
          expect(s.questions).to.include(r[6]);
          expect(r.slice(7, 13)).to.deep.equal(["Choices", "1", "Yes", "Auto", "1", "1"]);
        });
        // b: a wrong answer, and a question not reached.
        expect(of(s.b)[0].slice(8, 12)).to.deep.equal(["2", "No", "Auto", "0"]);
        expect(of(s.b)[1].slice(8, 12)).to.deep.equal(["", "", "Not Attempted", "0"]);
      });

      // The exports are for staff.
      cy.login(s.a.email);
      cy.request({ url: `/admin/export/results?schedule=${q}`, failOnStatusCode: false, followRedirect: false })
        .its("status")
        .should("eq", 302);
      cy.request({ url: `/admin/export/answers?schedule=${q}`, failOnStatusCode: false, followRedirect: false })
        .its("status")
        .should("eq", 302);
    });
  });

  it("copies the schedule's invite link", () => {
    running().then((s) => {
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      board().contains("h3", s.schedule);
      // The clipboard itself is the browser's; the test stands in for it.
      cy.window().then((win) => {
        cy.stub(win.navigator.clipboard, "writeText").resolves().as("copied");
      });
      board().contains("button", "Copy invite link").click();
      cy.toast("Invite link copied");

      cy.get("@copied").should("have.been.calledOnce");
      cy.get("@copied").then((stub) => {
        const link = stub.firstCall.args[0];
        expect(link).to.match(/\/exam\/invite\/[\w-]+$/);
        // The link is this schedule's invitation: a signed-in user who
        // opens it is offered this exam.
        person("cand").then((d) => {
          cy.login(d.email);
          cy.visit(new URL(link).pathname);
          cy.contains(s.exam.title);
        });
      });
    });
  });
});
