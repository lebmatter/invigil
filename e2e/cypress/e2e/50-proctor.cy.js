// The proctor's pages: the live board at /proctor, the archive of a
// completed schedule at /proctor-archive, and the proctor's overview cards.
// The exams here record no video, so the pages are also checked to cope
// with attempts that have no recordings.
import { email } from "../support/commands";
import { person, people, choiceExam, startExam, submissionOf, warn, pageStatus, sentAway } from "../support/ops";

// session seeds a running schedule with two proctors and three candidates:
// a and b are proctor one's, c is proctor two's. Yields everything by name.
// Leaves the admin signed in.
function session(examOver, scheduleOver) {
  const s = {};
  cy.loginAdmin();
  return choiceExam(2, Object.assign({ enable_chat: 1 }, examOver || {}))
    .then((made) => {
      s.exam = made.exam;
      return cy.seedSchedule(made.exam.name, scheduleOver);
    })
    .then((schedule) => {
      s.schedule = schedule.name;
      return people("proctor", 2, ["proctor"]);
    })
    .then((proctors) => {
      [s.one, s.two] = proctors;
      return people("cand", 3);
    })
    .then((cands) => {
      [s.a, s.b, s.c] = cands;
      cy.setExaminers(s.schedule, [
        { examiner: s.one.email, can_proctor: 1, can_evaluate: 0 },
        { examiner: s.two.email, can_proctor: 1, can_evaluate: 0 },
      ]);
      cy.addCandidates(s.schedule, cands.map((c) => c.email));
      // Who proctors whom is balanced by the server; pin it down.
      [
        [s.a, s.one],
        [s.b, s.one],
        [s.c, s.two],
      ].forEach(([cand, proctor]) => {
        submissionOf(s.schedule, cand.email).then((id) => {
          cand.submission = id;
          cy.api("admin.reassign_submission", { submission: id, proctor: proctor.email });
        });
      });
    })
    .then(() => s);
}

// openChat opens the chat of the one live candidate and waits until the
// dialog is open.
function openChat() {
  cy.get('#tab-live .video-card button[title="Chat"]').click();
  cy.get("#chatModal[open]").should("be.visible");
}

describe("proctor: nothing to watch", () => {
  it("shows an empty state to a proctor with no candidates", () => {
    cy.loginAdmin();
    person("proctor", ["proctor"]).then((p) => {
      cy.login(p.email);
      cy.visit("/proctor");
      cy.contains("h1", "Proctor Dashboard");
      cy.contains(".proctor-empty-state", "No Exams to Proctor");
      cy.get(".proctor-tabs").should("not.exist");

      // The studio's overview has nothing for them either.
      cy.visit("/studio");
      cy.contains("#proctoring", "No sessions to proctor in the next seven days.");
      cy.get(".tile.kind-proctor").should("not.exist");
      cy.get("#live").should("not.exist");
    });
  });

  it("announces a session that starts within a day", () => {
    session({}, { start_date_time: new Date(Date.now() + 2 * 3600 * 1000).toISOString() }).then((s) => {
      cy.login(s.one.email);
      cy.visit("/proctor");
      // One schedule, two candidates of this proctor (the third is the
      // other proctor's).
      cy.contains(".alert-status", /^Upcoming Proctoring Session$/);
      cy.contains(".alert-message-box", "You have 1 proctoring session scheduled in the next 24 hours with 2 assigned candidates.");
      cy.get(".proctor-tabs").should("not.exist");

      // The overview lists it as an upcoming card.
      cy.visit("/studio");
      cy.contains(".tile.kind-proctor", s.exam.title).within(() => {
        cy.contains(".badge", "Proctoring");
        cy.contains("2 candidates assigned.");
        cy.contains("a", "View Schedule").should("have.attr", "href", "/proctor");
      });

      cy.login(s.two.email);
      cy.visit("/proctor");
      cy.contains(".alert-message-box", "with 1 assigned candidate.");
    });
  });

  it("is closed to candidates", () => {
    cy.loginAdmin();
    person("cand").then((c) => {
      cy.login(c.email);
      sentAway("/proctor");
      sentAway("/proctor-archive?exam_schedule=anything");
      cy.api("proctor.get_proctor_candidates", {}, { raw: true }).its("status").should("eq", 403);
    });
  });
});

describe("proctor: live board", () => {
  it("lists the proctor's own candidates by state, and nobody else's", () => {
    session().then((s) => {
      startExam(s.schedule, s.a.email);
      startExam(s.schedule, s.c.email);

      cy.login(s.one.email);
      cy.visit("/proctor");

      // a is live, b has not started, nobody is terminated.
      cy.contains(".proctor-tabs [role=tab]", "Live").find(".count").should("have.text", "1");
      cy.contains(".proctor-tabs [role=tab]", "Pending").find(".count").should("have.text", "1");
      cy.contains(".proctor-tabs [role=tab]", "Terminated").find(".count").should("have.text", "0");

      cy.get("#tab-live .video-card").should("have.length", 1);
      cy.get("#tab-live .video-card .candidate-name").should("have.text", s.a.name);
      cy.get("#tab-live .messages-sidebar .message-card").should("have.length", 1).within(() => {
        cy.contains(".message-name", s.a.name);
        cy.contains(".status-pill", "Started");
        cy.contains(".message-text", "Exam started");
      });

      // The exam has no video proctoring: the tile says so and its player
      // buttons are off, but chat is on.
      cy.get("#tab-live .video-card").within(() => {
        cy.contains(".video-disabled-overlay", "Video proctoring disabled").should("be.visible");
        cy.get('button[title="Play / Pause"]').should("be.disabled");
        cy.get('button[title="Chat"]').should("be.enabled");
      });

      cy.contains(".proctor-tabs [role=tab]", "Pending").click();
      cy.get("#tab-pending .message-card").should("have.length", 1);
      cy.contains("#tab-pending .message-card", s.b.name).contains(".status-pill", "Registered");

      cy.contains(".proctor-tabs [role=tab]", "Terminated").click();
      cy.contains("#tab-terminated", "No Terminated Candidates").should("be.visible");

      // The other proctor's candidate is nowhere on the page.
      cy.get("body").should("not.contain", s.c.name);

      // The overview's card counts both of this proctor's candidates, and
      // the live section counts only theirs.
      cy.visit("/studio");
      cy.contains("#live .live-card", s.exam.title).within(() => {
        cy.contains(".live-legend", "of 2 submitted");
        cy.contains("a", "Open proctor view").should("have.attr", "href", "/proctor");
      });
      cy.contains(".tile.kind-proctor", s.exam.title).within(() => {
        cy.contains("2 candidates to proctor.");
        cy.contains("a", "Open Proctor View").should("have.attr", "href", "/proctor");
      });

      // Proctor two sees their one candidate and none of proctor one's.
      cy.login(s.two.email);
      cy.visit("/proctor");
      cy.get("#tab-live .video-card .candidate-name").should("have.length", 1).and("have.text", s.c.name);
      cy.contains(".proctor-tabs [role=tab]", "Pending").find(".count").should("have.text", "0");
      cy.get("body").should("not.contain", s.a.name).and("not.contain", s.b.name);

      // And the API refuses them a submission that is not theirs.
      cy.api("submission.exam_messages", { exam_submission: s.a.submission }, { raw: true }).its("status").should("eq", 403);
      cy.api("submission.terminate_exam", { exam_submission: s.a.submission }, { raw: true }).its("status").should("eq", 403);
      cy.api("proctor.get_submission_gaze_data", { exam_submission: s.a.submission }, { raw: true })
        .its("status")
        .should("eq", 403);
      cy.sql("SELECT status FROM submissions WHERE id = $1", [s.a.submission]).its("0.status").should("eq", "Started");
    });
  });

  it("shows a candidate's messages and warnings, and new ones as they arrive", () => {
    session().then((s) => {
      startExam(s.schedule, s.a.email).then((id) => {
        warn(id, "tabchange", "Candidate left the exam tab");
        // The exam page says its recording stepped down; the server writes
        // the note, as the system.
        cy.api("submission.post_recording_quality", { exam_submission: id, level: 1, from: 0, reasons: "cpu,frames" });
        cy.api("submission.post_exam_message", { exam_submission: id, message: "My screen froze for a moment", type_of_message: "General" });
      });

      cy.login(s.one.email);
      cy.visit("/proctor");

      // The sidebar shows the latest message and the number of warnings.
      cy.get(`#tab-live .message-card[data-submission="${s.a.submission}"]`).within(() => {
        cy.contains(".message-text", "My screen froze for a moment");
        cy.get(".warning-count-badge").should("be.visible").and("contain", "1");
      });
      cy.get("#tab-live .video-card .warning-count-badge").should("be.visible").and("contain", "1");

      // Opening the chat shows the whole exchange, the candidate's side on the left.
      cy.get(`#tab-live .message-card[data-submission="${s.a.submission}"]`).click();
      cy.get("#chatModal[open]").within(() => {
        cy.contains(".dlg-head", s.a.name);
        cy.contains(".chat-bubble.chat-left", "Candidate left the exam tab");
        cy.contains(".chat-bubble.chat-left", "My screen froze for a moment");
        // The system's note sits in the middle, on neither side.
        cy.contains(
          ".chat-message.system .chat-bubble.chat-system",
          "Recording quality lowered to 360 pixels wide, 6 frames a second: the computer reports heavy CPU load, camera frames are being missed.",
        );
      });

      // A message that arrives while the chat is open appears without a
      // reload (the page polls; the row is written as the server would).
      cy.sql(
        `INSERT INTO messages (submission_id, sender, from_user_id, message, type_of_message, warning_type)
         SELECT id, 'Candidate', candidate_id, 'Is the timer still running?', 'General', 'other' FROM submissions WHERE id = $1`,
        [s.a.submission]
      );
      cy.contains("#chatModal .chat-bubble.chat-left", "Is the timer still running?", { timeout: 20000 });
    });
  });

  it("sends the proctor's message to the candidate", () => {
    session().then((s) => {
      startExam(s.schedule, s.a.email);
      cy.login(s.one.email);
      cy.visit("/proctor");

      openChat();
      cy.get("#chat-input").type("Please keep your eyes on the screen");
      cy.contains("#chatModal button", "Send").click();

      // It shows on the proctor's side of the chat, and the box is cleared.
      cy.contains("#chatModal .chat-bubble.chat-right", "Please keep your eyes on the screen");
      cy.get("#chat-input").should("have.value", "");

      // Enter sends too.
      cy.get("#chat-input").type("This is a warning{enter}");
      cy.contains("#chatModal .chat-bubble.chat-right", "This is a warning");

      // An empty message is not sent.
      cy.get("#chat-input").type("   {enter}");
      cy.sql("SELECT sender, message FROM messages WHERE submission_id = $1 ORDER BY id", [s.a.submission]).should("deep.equal", [
        { sender: "Proctor", message: "Please keep your eyes on the screen" },
        { sender: "Proctor", message: "This is a warning" },
      ]);

      // The candidate reads both.
      cy.login(s.a.email);
      cy.api("submission.exam_messages", { exam_submission: s.a.submission }).then((m) => {
        expect(m.messages.map((x) => [x.from, x.message])).to.deep.equal([
          ["Proctor", "Please keep your eyes on the screen"],
          ["Proctor", "This is a warning"],
        ]);
      });
    });
  });

  it("copes without recordings: no video, no screenshots, no gaze data", () => {
    session().then((s) => {
      startExam(s.schedule, s.a.email);
      cy.login(s.one.email);
      cy.visit("/proctor");
      openChat();
      cy.get("#chatModal[open]").within(() => {
        cy.get("#modal-player-index").should("have.text", "0/0");
        cy.contains("[role=tab]", "Screenshots").click();
        cy.contains("#modal-screenshot-empty", "No screenshots available").should("be.visible");
        cy.get("#modal-ss-index").should("have.text", "0/0");
        cy.contains("[role=tab]", "Gaze Metrics").click();
        cy.get("#modal-tab-gaze").should("be.visible");
      });
      // Nothing above raised an error alert.
      cy.get("output.toast").should("not.exist");
    });
  });

  it("says there is no gaze data when none was recorded", () => {
    session().then((s) => {
      startExam(s.schedule, s.a.email);
      cy.login(s.one.email);
      cy.visit("/proctor");
      openChat();
      cy.get("#chatModal[open]").contains("[role=tab]", "Gaze Metrics").click();
      cy.contains("#modal-gaze-empty", "No gaze data available").should("be.visible");
    });
  });

  it("terminates a candidate only after the typed confirmation", () => {
    session().then((s) => {
      startExam(s.schedule, s.a.email);
      cy.login(s.one.email);
      cy.visit("/proctor");
      openChat();

      // The wrong words change nothing.
      const alerts = cy.stub().as("alerts");
      cy.on("window:alert", alerts);
      cy.window().then((win) => {
        cy.stub(win, "prompt").returns("terminate").as("prompt");
      });
      cy.contains("#chatModal button", "Terminate Exam").click();
      cy.get("@alerts").should("have.been.calledWith", "Invalid input given.");
      cy.sql("SELECT status FROM submissions WHERE id = $1", [s.a.submission]).its("0.status").should("eq", "Started");

      // The right words end the exam; the board reloads with the candidate
      // under Terminated.
      cy.get("@prompt").then((prompt) => prompt.returns("Terminate Exam"));
      cy.contains("#chatModal button", "Terminate Exam").click();
      cy.contains(".proctor-tabs [role=tab]", "Terminated").find(".count").should("have.text", "1");
      cy.contains(".proctor-tabs [role=tab]", "Live").find(".count").should("have.text", "0");
      cy.contains(".proctor-tabs [role=tab]", "Terminated").click();
      cy.contains("#tab-terminated .message-card", s.a.name).contains(".status-pill", "Terminated");

      cy.sql("SELECT status FROM submissions WHERE id = $1", [s.a.submission]).its("0.status").should("eq", "Terminated");
      cy.sql("SELECT sender, message, type_of_message FROM messages WHERE submission_id = $1", [s.a.submission]).should("deep.equal", [
        { sender: "System", message: "Exam is terminated.", type_of_message: "Critical" },
      ]);

      // The candidate is told on their result page.
      cy.login(s.a.email);
      cy.visit(`/exam/${s.a.submission}`);
      cy.contains(".status-pill", "Terminated");
      cy.contains("Exam is terminated.");
    });
  });
});

describe("proctor: archive", () => {
  it("replays a completed schedule to its proctors, each their own candidates", () => {
    session().then((s) => {
      // a sits the exam and is warned, c just submits, b never turns up.
      startExam(s.schedule, s.a.email).then((id) => {
        warn(id, "fullscreenexit", "Candidate left full screen");
        cy.api("submission.end_exam", { exam_submission: id });
      });
      startExam(s.schedule, s.c.email).then((id) => cy.api("submission.end_exam", { exam_submission: id }));

      // While the schedule runs there is no archive.
      cy.login(s.one.email);
      pageStatus(`/proctor-archive?exam_schedule=${encodeURIComponent(s.schedule)}`, 400);

      cy.shiftSchedule(s.schedule, -180);
      cy.visit(`/proctor-archive?exam_schedule=${encodeURIComponent(s.schedule)}`);
      cy.contains("h1", "Proctor Archive");
      cy.contains(".proctor-page .page-head p", s.exam.title);

      // Proctor one: a (submitted, one warning) and b (never started).
      cy.get(".messages-sidebar .message-card").should("have.length", 2);
      cy.get(`.message-card[data-submission="${s.a.submission}"]`).within(() => {
        cy.contains(".message-name", s.a.name);
        cy.contains(".status-pill", "Submitted");
        cy.contains(".message-text", "Candidate left full screen");
        cy.get(".warning-count-badge").should("be.visible").and("contain", "1");
      });
      cy.get(`.message-card[data-submission="${s.b.submission}"]`).within(() => {
        cy.contains(".message-name", s.b.name);
        cy.contains(".status-pill", "Not Attempted");
        cy.contains(".message-text", "No messages");
      });
      cy.get(".video-card").should("have.length", 2);
      cy.get("body").should("not.contain", s.c.name);

      // The chat history of a finished exam opens read-only; with no
      // recordings there is nothing to play.
      cy.get(`.message-card[data-submission="${s.a.submission}"]`).click();
      cy.get("#archiveModal[open]").within(() => {
        cy.contains(".dlg-head", s.a.name);
        cy.contains(".dlg-head", "Submitted");
        cy.contains(".chat-bubble.chat-left", "Candidate left full screen");
        cy.get("#archive-player-index").should("have.text", "0/0");
        cy.get("input, textarea").should("not.exist");
        cy.contains("[role=tab]", "Screenshots").click();
        cy.contains("#archive-screenshot-empty", "No screenshots available").should("be.visible");
      });

      // The live board has moved on.
      cy.visit("/proctor");
      cy.contains(".proctor-empty-state", "No Exams to Proctor");

      // Proctor two gets only c; an admin gets everyone.
      cy.login(s.two.email);
      cy.visit(`/proctor-archive?exam_schedule=${encodeURIComponent(s.schedule)}`);
      cy.get(".messages-sidebar .message-card").should("have.length", 1).and("contain", s.c.name);
      cy.get("body").should("not.contain", s.a.name);

      cy.loginAdmin();
      cy.visit(`/proctor-archive?exam_schedule=${encodeURIComponent(s.schedule)}`);
      cy.get(".messages-sidebar .message-card").should("have.length", 3);
      [s.a, s.b, s.c].forEach((c) => cy.contains(".messages-sidebar .message-name", c.name));
    });
  });

  it("answers plainly for a schedule that does not exist or is not named", () => {
    cy.loginAdmin();
    pageStatus("/proctor-archive", 400);
    pageStatus(`/proctor-archive?exam_schedule=${encodeURIComponent(email("nothing"))}`, 404);
  });
});
