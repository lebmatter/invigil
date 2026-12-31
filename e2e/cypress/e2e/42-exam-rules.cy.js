// The rules around an exam under way: the calculator and the chat when the
// exam has them, copy and paste, fullscreen, tab-change warnings and the
// termination they lead to, running out of time, training mode with its help
// texts, and video proctoring.
import { email, PASSWORD } from "../support/commands";
import {
  seedSitting,
  seedPaper,
  newCandidate,
  submissionId,
  sit,
  openExam,
  startExam,
  enterFullscreen,
  onQuestion,
  option,
  until,
} from "../support/exam";

// begin opens the exam, starts it and moves to question 2. The page reports
// proctoring events only once the candidate is past the first question.
function beginOnSecond() {
  openExam();
  startExam();
  onQuestion(1);
  cy.get("#nextQs").click();
  onQuestion(2);
}

// leaveTab is the candidate looking at another tab or window for `seconds`
// and coming back. The page learns of it from blur/focus and from how long
// it was away, so that is what is played here; the three-minute settling-in
// period at the start of an exam is declared over first.
function leaveTab(seconds) {
  cy.window().then((win) => {
    let focused = false;
    win.detectorActivatedAt = 0;
    win.document.hasFocus = () => focused;
    Object.defineProperty(win.document, "hidden", { configurable: true, get: () => !focused });
    win.dispatchEvent(new win.Event("blur"));
    expect(win.localStorage.getItem("inactivityDetectorHiddenTime"), "time the tab was left").to.be.a("string");
    win.localStorage.setItem("inactivityDetectorHiddenTime", new Date(Date.now() - seconds * 1000).toISOString());
    focused = true;
    win.dispatchEvent(new win.Event("focus"));
  });
}

const messagesOf = (sub) =>
  cy.sql("SELECT sender, message, type_of_message, warning_type FROM messages WHERE submission_id = $1 ORDER BY id", [sub]);
const submission = (sub) =>
  cy.sql("SELECT status, warning_count, total_marks, result_status FROM submissions WHERE id = $1", [sub]).its("0");

describe("exam tools", () => {
  it("changes the text size and the contrast, and remembers both", () => {
    seedSitting(["choice"]).then(() => {
      openExam();
      startExam();
      onQuestion(1);
      const size = () => cy.get("#question-text").then(($q) => parseFloat(getComputedStyle($q[0]).fontSize));
      size().then((before) => {
        cy.get("[aria-label='Increase font size']").click().click();
        cy.get("#fontSizeLabel").should("have.text", "120%");
        size().should("be.closeTo", before * 1.2, 0.2);
      });

      cy.get("#hcToggleBtn").click().should("have.attr", "aria-pressed", "true");
      cy.get("body").should("have.css", "background-color", "rgb(0, 0, 0)").and("have.css", "color", "rgb(255, 255, 255)");

      cy.reload();
      enterFullscreen();
      cy.get("#fontSizeLabel").should("have.text", "120%");
      cy.get("body").should("have.css", "background-color", "rgb(0, 0, 0)");
    });
  });

  it("fits a phone: Next beside Previous, and buttons a finger can hit", () => {
    cy.viewport(390, 844);
    seedSitting(["choice", "choice", "choice"]).then(() => {
      openExam();
      startExam();
      onQuestion(1);
      cy.get("#nextQs").click();
      onQuestion(2);
      cy.get("#prevQs").should("be.visible");
      cy.document().then((d) => {
        const top = (id) => Math.round(d.getElementById(id).getBoundingClientRect().top);
        expect(top("nextQs"), "Next is on Previous's line").to.equal(top("prevQs"));
        expect(d.documentElement.scrollWidth, "nothing wider than the screen").to.be.at.most(390);
        const small = [...d.querySelectorAll(".exam-page button")]
          .map((b) => [b.getAttribute("aria-label") || b.textContent.trim(), b.getBoundingClientRect()])
          .filter(([, r]) => r.width && Math.min(r.width, r.height) < 24)
          .map(([name]) => name);
        expect(small, "buttons under 24px").to.deep.equal([]);
      });
    });
  });

  it("offers a working calculator when the exam enables it", () => {
    seedSitting(["choice"], { enable_calculator: 1 }).then(() => {
      openExam();
      startExam();
      onQuestion(1);
      cy.contains("[role=tab]", "Calculator").click();
      cy.get("#exam-calculator").should("be.visible");
      const press = (key) => cy.contains("#exam-calculator button.calc-btn", new RegExp("^\\s*" + key + "\\s*$")).click();
      press("7");
      press("×");
      press("6");
      cy.get("#exam-calculator .calc-display").should("have.value", "7*6");
      press("=");
      cy.get("#exam-calculator .calc-display").should("have.value", "42");
      press("\\+");
      press("8");
      press("=");
      cy.get("#exam-calculator .calc-display").should("have.value", "50");
      press("C");
      cy.get("#exam-calculator .calc-display").should("have.value", "0");
    });
  });

  it("says the calculator, chat and video are off when the exam has none", () => {
    seedSitting(["choice"]).then(() => {
      openExam();
      startExam();
      onQuestion(1);
      cy.contains("#messages", "Chat disabled.");
      cy.get("#chat-input").should("not.exist");
      cy.contains("#video-content", "Video proctoring disabled.");
      cy.contains("[role=tab]", "Calculator").click();
      cy.contains("#calculator", "Calculator disabled.").should("be.visible");
      cy.get("#exam-calculator").should("not.exist");
    });
  });
});

describe("chat with the proctor", () => {
  // put places text in the chat box the way a paste does: no key presses.
  // (Typing is broken, see the skipped test below.)
  const put = (text) => cy.get("#chat-input").invoke("val", text).trigger("input");

  it("sends the candidate's message and shows the proctor's reply as it arrives", () => {
    cy.loginAdmin();
    const who = newCandidate();
    const proctor = email("proctor");
    cy.ensureUser({ email: proctor, first_name: "Priya", last_name: "Proctor", roles: ["proctor"] });
    seedPaper(["choice", "choice"], { enable_chat: 1 }).then(({ exam }) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.setExaminers(schedule.name, [{ examiner: proctor, can_proctor: 1, can_evaluate: 0 }]);
        cy.addCandidates(schedule.name, [who]);

        // The proctor's own session, kept aside so the proctor can answer
        // while the candidate's page is open in the browser.
        const other = {};
        cy.clearAllCookies();
        cy.api("auth.login", { email: proctor, password: PASSWORD });
        cy.getCookies().then((cookies) => {
          other.cookie = cookies.map((c) => `${c.name}=${c.value}`).join("; ");
          other.csrf = cookies.find((c) => c.name === "invigil_csrf").value;
        });
        cy.clearAllCookies();

        cy.login(who);
        submissionId(who, schedule.name).then((sub) => {
          openExam();
          startExam();
          onQuestion(1);
          cy.get("#chat-messages .chat-bubble").should("not.exist");

          put("Is question 2 about last year?");
          cy.get("#send-message").click();
          cy.contains("#chat-messages .chat-bubble.chat-right", "Is question 2 about last year?");
          cy.get("#chat-input").should("have.value", "");
          cy.get("#msgCount").should("have.text", "1");

          // The proctor answers from their own session.
          cy.request({
            method: "POST",
            url: "/api/submission/post_exam_message",
            headers: { Cookie: other.cookie, "X-CSRF-Token": other.csrf },
            body: { exam_submission: sub, message: "Yes. Carry on.", type_of_message: "General" },
          });
          messagesOf(sub).then((rows) => {
            expect(rows.map((r) => r.sender)).to.deep.eq(["Candidate", "Proctor"]);
          });
          // Pushed to the page; the slow poll is only the fallback.
          cy.contains("#chat-messages .chat-bubble.chat-left", "Yes. Carry on.", { timeout: 35000 });
          cy.get("#msgCount").should("have.text", "2");
          cy.get("#chat-messages .chat-bubble").should("have.length", 2);
          cy.get("#chat-messages .chat-time").first().should("have.text", "Just now");
        });
      });
    });
  });

  it("shows a message as text, never as markup", () => {
    seedSitting(["choice"], { enable_chat: 1 }).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      put("<b id='injected'>bold?</b>");
      cy.get("#send-message").click();
      cy.contains("#chat-messages .chat-bubble", "<b id='injected'>bold?</b>");
      cy.get("#injected").should("not.exist");
      messagesOf(sub).its("0.message").should("eq", "<b id='injected'>bold?</b>");
    });
  });

  it("sends nothing for an empty message", () => {
    seedSitting(["choice"], { enable_chat: 1 }).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      put("   ");
      cy.get("#send-message").click();
      // A real message after it is the first and only one stored.
      put("hello");
      cy.get("#send-message").click();
      cy.contains("#chat-messages .chat-bubble.chat-right", "hello");
      cy.get("#chat-messages .chat-bubble").should("have.length", 1);
      messagesOf(sub).should("have.length", 1);
    });
  });

  it("lets the candidate type a message and send it with Enter", () => {
    seedSitting(["choice"], { enable_chat: 1 }).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.get("#chat-input").type("Can I use a pencil?");
      cy.get("#chat-input").should("have.value", "Can I use a pencil?");
      cy.get("#send-message").click();
      cy.contains("#chat-messages .chat-bubble.chat-right", "Can I use a pencil?");

      cy.get("#chat-input").type("Never mind.{enter}");
      cy.contains("#chat-messages .chat-bubble.chat-right", "Never mind.");
      cy.get("#chat-input").should("have.value", "");
      messagesOf(sub).then((rows) => {
        expect(rows.map((r) => r.message)).to.deep.eq(["Can I use a pencil?", "Never mind."]);
      });
    });
  });
});

describe("copy and paste", () => {
  // allowed dispatches `type` on the answer box and yields whether the page
  // let it through.
  const allowed = (type) =>
    cy.get("#examTextInput textarea").then(($t) => {
      const win = $t[0].ownerDocument.defaultView;
      return $t[0].dispatchEvent(new win.Event(type, { bubbles: true, cancelable: true }));
    });
  const sit = (training) => {
    openExam();
    startExam(training ? { fullscreen: false } : undefined);
    onQuestion(1);
  };

  it("refuses paste, cut and dropped text on a real exam, whatever the stored setting", () => {
    // An Exam-mode row that still says 0 from before the rule.
    seedSitting(["typed"]).then(({ exam }) => {
      cy.sql("UPDATE exams SET disable_copy_paste = false WHERE id = $1", [exam.name]);
      sit();
      ["paste", "cut", "drop"].forEach((type) => allowed(type).should("eq", false));
      // Typing still works.
      cy.get("#examTextInput textarea").type("typed by hand").should("have.value", "typed by hand");
      // Copying, selecting and the context menu are off on every exam.
      cy.get("#question-text").then(($q) => {
        const win = $q[0].ownerDocument.defaultView;
        ["copy", "selectstart", "contextmenu"].forEach((type) => {
          const ok = $q[0].dispatchEvent(new win.Event(type, { bubbles: true, cancelable: true }));
          expect(ok, type + " allowed").to.eq(false);
        });
      });
    });
  });

  it("refuses paste on a training exam that blocks it", () => {
    seedSitting(["typed"], { exam_mode: "Training", disable_copy_paste: 1 }).then(() => {
      sit(true);
      ["paste", "cut", "drop"].forEach((type) => allowed(type).should("eq", false));
    });
  });

  it("allows paste on a training exam that turns the block off", () => {
    seedSitting(["typed"], { exam_mode: "Training", disable_copy_paste: 0 }).then(() => {
      sit(true);
      allowed("paste").should("eq", true);
    });
  });
});

describe("fullscreen", () => {
  it("covers the paper until the candidate is in fullscreen, and reports leaving it", () => {
    seedSitting(["choice", "choice"]).then(({ sub }) => {
      openExam();
      cy.get("#quiz-btn").click();
      // The started exam reloads behind a "Fullscreen Required" cover.
      cy.get("#fullscreenOverlay").should("be.visible").and("contain", "Fullscreen Required");
      cy.get("#fullscreenEnterBtn").click();
      cy.get("#fullscreenOverlay").should("not.be.visible");
      onQuestion(1);
      cy.get("#nextQs").click();
      onQuestion(2);

      // Escape: the cover is back and the proctor is told.
      cy.window().then((win) => win.__setFullscreen(false));
      cy.get("#fullscreenOverlay").should("be.visible");
      until(
        () => messagesOf(sub),
        (rows) => rows.length > 0,
        20,
        "the fullscreen warning"
      ).then((rows) => {
        expect(rows).to.have.length(1);
        expect(rows[0]).to.deep.eq({
          sender: "Candidate",
          message: "Candidate exited fullscreen mode",
          type_of_message: "Warning",
          warning_type: "fullscreenexit",
        });
      });
      submission(sub).should("deep.include", { status: "Started", warning_count: 1 });

      enterFullscreen();
      onQuestion(2);
    });
  });
  it("reports leaving fullscreen on the first question too", () => {
    seedSitting(["choice", "choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.window().then((win) => win.__setFullscreen(false));
      cy.get("#fullscreenOverlay").should("be.visible");
      until(
        () => messagesOf(sub),
        (rows) => rows.length > 0,
        10,
        "the fullscreen warning"
      )
        .its("0.warning_type")
        .should("eq", "fullscreenexit");
      submission(sub).its("warning_count").should("eq", 1);
    });
  });
});

describe("fullscreen exits that end the exam", () => {
  it("ends the exam at the exam's limit when its rule is on", () => {
    seedSitting(["choice", "choice"], { fullscreen_exit_terminate: 1, max_fullscreen_exits: 2 }).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.window().then((win) => win.__setFullscreen(false));
      until(() => messagesOf(sub), (rows) => rows.length === 1, 20, "the first fullscreen warning");
      submission(sub).its("status").should("eq", "Started");
      enterFullscreen();
      cy.window().then((win) => win.__setFullscreen(false));
      until(() => submission(sub), (row) => row.status === "Terminated", 20, "the termination");
      cy.get("#examAlert").should("be.visible").and("contain", "fullscreen was left twice");
    });
  });
});

describe("tab-change warnings", () => {
  it("warns the candidate, and terminates the exam at the limit", () => {
    seedSitting(["choice", "choice"], { max_warning_count: 2 }).then(({ sub }) => {
      beginOnSecond();

      leaveTab(5);
      cy.get("#examAlert").should("be.visible");
      cy.get("#alertTitle").should("have.text", "Tab changed detected for 5 seconds.");
      cy.get("#alertText").should("have.text", "Return to the window immediately!");
      until(
        () => submission(sub),
        (s) => s.warning_count === 1,
        20,
        "the first warning"
      ).its("status").should("eq", "Started");
      messagesOf(sub).its("0").should("deep.include", {
        message: "Tab changed detected for 5 seconds.",
        type_of_message: "Warning",
        warning_type: "tabchange",
      });
      cy.get("#alertCloseButton").click();
      cy.get("#examAlert").should("not.be.visible");

      // The second one reaches the exam's limit.
      leaveTab(7);
      until(
        () => submission(sub),
        (s) => s.status === "Terminated",
        20,
        "the termination"
      );
      // The page is told, and holds the notice up until it is acknowledged.
      cy.get("#alertTitle", { timeout: 35000 }).should("have.text", "Exam Ended");
      cy.get("#alertText").should("have.text", "Exam terminated due to excessive tab changes.");
      cy.get("#examAlert [aria-label='Close']").should("not.be.visible");
      cy.contains("#alertCloseButton", "OK").click();

      // Acknowledged: the exam is gone from /exam and the result says why.
      cy.contains(".alert-status", "No exams scheduled.");
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Exam Terminated");
      cy.contains(".status-pill", "Terminated");
      cy.contains(".result-message", "Exam terminated due to excessive tab changes.");
      cy.get(".score-value").should("not.exist");
    });
  });

  it("does not count a glance away shorter than a second", () => {
    seedSitting(["choice", "choice"]).then(({ sub }) => {
      beginOnSecond();
      leaveTab(0.2);
      // The same page then reports a real one, so the first would have been
      // posted by now had it counted.
      leaveTab(3);
      cy.get("#alertTitle").should("have.text", "Tab changed detected for 3 seconds.");
      until(
        () => messagesOf(sub),
        (rows) => rows.length > 0,
        20,
        "the warning"
      ).then((rows) => {
        expect(rows.map((r) => r.message)).to.deep.eq(["Tab changed detected for 3 seconds."]);
      });
      submission(sub).should("deep.include", { status: "Started", warning_count: 1 });
    });
  });

  it("terminates through the API exactly at max_warning_count, and then takes no more", () => {
    seedSitting(["choice"], { max_warning_count: 3 }).then(({ sub }) => {
      cy.api("submission.start_exam", { exam_submission: sub });
      const warn = () =>
        cy.api(
          "submission.post_exam_message",
          { exam_submission: sub, message: "Tab changed detected for 4 seconds.", type_of_message: "Warning", warning_type: "tabchange" },
          { raw: true }
        );
      warn().its("status").should("eq", 200);
      warn().its("status").should("eq", 200);
      submission(sub).should("deep.include", { status: "Started", warning_count: 2 });
      // Other kinds of warning count, but only tab changes terminate.
      cy.api("submission.post_exam_message", {
        exam_submission: sub,
        message: "Candidate exited fullscreen mode",
        type_of_message: "Warning",
        warning_type: "fullscreenexit",
      });
      submission(sub).should("deep.include", { status: "Started", warning_count: 3 });

      warn().its("status").should("eq", 200);
      submission(sub).should("deep.include", { status: "Terminated", result_status: "NA" });
      warn().then((res) => {
        expect(res.status).to.eq(409);
        expect(res.body.message).to.contain("This exam is closed");
      });

      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Exam Terminated");
      cy.contains(".result-message", "Exam terminated due to excessive tab changes.");
    });
  });
});

describe("running out of time", () => {
  // endsIn moves a schedule so that its 30 minutes are up in `seconds`.
  const endsIn = (schedule, seconds) =>
    cy.sql("UPDATE schedules SET start_date_time = now() - interval '30 minutes' + make_interval(secs => $2) WHERE id = $1", [
      schedule,
      seconds,
    ]);

  it("submits the exam from the page when the timer reaches zero", () => {
    seedSitting(["choice", "choice"]).then(({ sub, schedule, exam }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);

      endsIn(schedule.name, 8);
      cy.reload();
      // Seconds left, counting down.
      cy.get("#exam-timer").invoke("text").should("match", /^00:0\d$/);

      cy.location("search", { timeout: 20000 }).should("eq", "?auto_submitted=1&submission=" + sub);
      cy.contains(".alert-status", "Exam Auto-Submitted");
      cy.contains(".alert-message-box", "Your exam time has expired and your exam has been automatically submitted.");
      submission(sub).should("deep.include", { status: "Submitted", total_marks: 1, result_status: "Passed" });

      cy.contains(".alert-actions a", "View Result").click();
      cy.location("pathname").should("eq", "/exam/" + sub);
      cy.contains(".result-card-subtitle", exam.title);
      cy.get(".score-value").should("have.text", "1");
    });
  });

  it("does not show the auto-submitted notice for someone else's submission", () => {
    seedSitting(["choice"]).then(({ sub }) => {
      cy.loginAdmin();
      const other = newCandidate();
      cy.login(other);
      cy.visit("/exam?auto_submitted=1&submission=" + sub);
      // Sent to the dashboard, which for a candidate is My exams.
      cy.location("pathname").should("eq", "/my-exams");
    });
  });

  it("closes a paper left open, without the candidate coming back (the sweeper)", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedPaper(["choice", "choice", "choice"]).then(({ exam }) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        // Two right answers, then the candidate walks away.
        sit(who, schedule.name, 2, { end: false }).then((sub) => {
          submission(sub).its("status").should("eq", "Started");
          cy.shiftSchedule(schedule.name, -45);
          // The sweeper runs every 30 seconds; nobody opens any page.
          until(
            () => submission(sub),
            (s) => s.status === "Submitted",
            80,
            "the sweeper to submit the paper"
          ).should("deep.include", { total_marks: 2, result_status: "Passed" });

          cy.visit("/exam/" + sub);
          cy.contains(".result-card-title", "Score Card");
          cy.get(".score-value").should("have.text", "2");
        });
      });
    });
  });

  it("closes the paper at once when the candidate comes back late", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedPaper(["choice", "choice"]).then(({ exam }) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        sit(who, schedule.name, 0, { end: false }).then((sub) => {
          cy.shiftSchedule(schedule.name, -45);
          cy.visit("/exam");
          cy.contains(".alert-status", "No exams scheduled.");
          submission(sub).should("deep.include", { status: "Submitted", total_marks: 0, result_status: "Failed" });
          cy.api("submission.submit_question_response", { exam_submission: sub, qs_name: "x", qs_no: 1, answer: "1" }, { raw: true })
            .its("status")
            .should("eq", 400);
        });
      });
    });
  });
});

describe("training mode", () => {
  const help = (show, more) => ({
    kind: "choice",
    extra: Object.assign({ help_show: show, help_type: "Text", help_text: `<p>Study note (${show}).</p>` }, more || {}),
  });
  // readingTime sets how long the help of a question must stay on screen.
  const readingTime = (questions, seconds) =>
    cy.sql("UPDATE question_categories SET help_minimum_reading_time = $2 WHERE id = ANY($1)", [
      "{" + questions.map((q) => q.category).join(",") + "}",
      seconds,
    ]);

  it("shows help before the question, holds the candidate for the reading time, then quizzes them", () => {
    const quiz = [{ quiz_question: "Which word was in the note?", choice_1: "Alpha", choice_2: "Study", choice_3: "Gamma", correct_choice: 2 }];
    seedSitting([help("Before question", { help_quiz: quiz }), "choice"], { exam_mode: "Training" }).then(({ questions, exam, sub }) => {
      readingTime(questions, 3);
      openExam();
      // Training has no proctoring column and no fullscreen.
      cy.get("#messages").should("not.exist");
      startExam({ fullscreen: false });
      cy.get("#fullscreenOverlay").should("not.exist");
      cy.contains(".exam-bar h1", exam.title);

      cy.get("#help-panel").should("be.visible");
      cy.get("#help-panel-title").should("have.text", "Read before next question");
      cy.get("#help-panel-step").should("have.text", "1/2");
      cy.get("#help-text-content").should("have.text", "Study note (Before question).");
      cy.get("#quiz-form").should("not.be.visible");
      cy.get("#navigation-card").should("have.class", "help-locked");
      // Held for the reading time, then released.
      cy.get("#helpContinueBtn").should("be.disabled");
      cy.get("#help-timer-text").invoke("text").should("match", /^Please read for [123]s before continuing$/);
      cy.get("#helpContinueBtn").should("not.be.disabled").click();

      cy.get("#help-quiz-panel").should("be.visible");
      cy.get("#help-quiz-panel-step").should("have.text", "2/2");
      cy.contains(".help-quiz-question", "Which word was in the note?");
      cy.get("#help-quiz-content label").should("have.length", 3);
      cy.get("#helpQuizSubmitBtn").click();
      cy.get(".help-quiz-feedback").should("have.text", "No answer selected.").and("have.class", "incorrect");
      cy.contains("#help-quiz-content label", "Alpha").find("input").check();
      cy.get("#helpQuizSubmitBtn").click();
      cy.get(".help-quiz-feedback").should("have.text", "Incorrect. Correct answer: 2.");
      cy.get("#helpQuizSubmitBtn").should("not.be.visible");
      cy.get("#helpQuizContinueBtn").click();

      // Only now the question itself.
      cy.get("#help-quiz-panel").should("not.be.visible");
      cy.get("#quiz-form").should("be.visible");
      onQuestion(1);
      cy.contains("#question-text", questions[0].text);
      cy.get("#navigation-card").should("not.have.class", "help-locked");
      option("- right").check();
      cy.get("#nextQs").click();
      // The second question has no help: straight to it.
      onQuestion(2);
      cy.get("#help-panel").should("not.be.visible");
      cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Started");
    });
  });

  it("Go back from the summary returns to the help on screen, not the question under it", () => {
    const quiz = [{ quiz_question: "Which word was in the note?", choice_1: "Alpha", choice_2: "Study", choice_3: "", correct_choice: 2 }];
    seedSitting([help("Before question", { help_quiz: quiz })], { exam_mode: "Training" }).then(({ questions }) => {
      readingTime(questions, 0);
      openExam();
      startExam({ fullscreen: false });

      // From the reading step.
      cy.get("#help-panel").should("be.visible");
      cy.contains("#timerdiv button", "Submit").click();
      cy.get("#exam-summary").should("be.visible");
      cy.get("#help-panel").should("not.be.visible");
      cy.get("#quizGoBack").click();
      cy.get("#help-panel").should("be.visible");
      cy.get("#quiz-form").should("not.be.visible");
      cy.get("#help-quiz-panel").should("not.be.visible");

      // And from the comprehension quiz.
      cy.get("#helpContinueBtn").should("not.be.disabled").click();
      cy.get("#help-quiz-panel").should("be.visible");
      cy.contains("#timerdiv button", "Submit").click();
      cy.get("#exam-summary").should("be.visible");
      cy.get("#quizGoBack").click();
      cy.get("#help-quiz-panel").should("be.visible");
      cy.get("#quiz-form").should("not.be.visible");
      cy.get("#help-panel").should("not.be.visible");
    });
  });

  it("answers the comprehension quiz correctly", () => {
    const quiz = [
      { quiz_question: "First check?", choice_1: "Yes", choice_2: "No", choice_3: "", correct_choice: 1 },
      { quiz_question: "Second check?", choice_1: "Red", choice_2: "Green", choice_3: "Blue", correct_choice: 3 },
    ];
    seedSitting([help("Before question", { help_quiz: quiz })], { exam_mode: "Training" }).then(({ questions }) => {
      readingTime(questions, 0);
      openExam();
      startExam({ fullscreen: false });
      cy.get("#help-panel-step").should("have.text", "1/3");
      cy.get("#helpContinueBtn").should("not.be.disabled").click();

      cy.get("#help-quiz-panel-step").should("have.text", "2/3");
      cy.contains(".help-quiz-question", "First check?");
      cy.get("#help-quiz-content label").should("have.length", 2);
      cy.contains("#help-quiz-content label", "Yes").find("input").check();
      cy.get("#helpQuizSubmitBtn").click();
      cy.get(".help-quiz-feedback").should("have.text", "Correct.").and("have.class", "correct");
      cy.get("#helpQuizContinueBtn").click();

      cy.get("#help-quiz-panel-step").should("have.text", "3/3");
      cy.contains(".help-quiz-question", "Second check?");
      cy.contains("#help-quiz-content label", "Blue").find("input").check();
      cy.get("#helpQuizSubmitBtn").click();
      cy.get(".help-quiz-feedback").should("have.text", "Correct.");
      cy.get("#helpQuizContinueBtn").click();
      onQuestion(1);
      cy.get("#quiz-form").should("be.visible");
    });
  });

  it("shows help after a wrong answer only", () => {
    seedSitting([help("After wrong answer"), help("After wrong answer")], { exam_mode: "Training" }).then(({ questions }) => {
      readingTime(questions, 0);
      openExam();
      startExam({ fullscreen: false });
      onQuestion(1);
      cy.get("#help-panel").should("not.be.visible");
      option("- right").check();
      cy.get("#nextQs").click();
      // Right: no help, on to the next question.
      onQuestion(2);
      cy.get("#help-panel").should("not.be.visible");

      option("- wrong A").check();
      cy.get("#finish").click();
      // Wrong: the note comes up before anything else.
      cy.get("#help-panel").should("be.visible");
      cy.get("#help-panel-title").should("have.text", "Learn more about previous question");
      cy.get("#help-text-content").should("have.text", "Study note (After wrong answer).");
      cy.get("#help-panel-step").should("have.text", "1/1");
      cy.get("#exam-summary").should("not.be.visible");
      cy.get("#helpContinueBtn").click();
      cy.get("#exam-summary").should("be.visible");
    });
  });

  it("shows help after any answer, then submits a training exam like any other", () => {
    seedSitting([help("After any answer")], { exam_mode: "Training" }).then(({ questions, sub }) => {
      readingTime(questions, 0);
      openExam();
      startExam({ fullscreen: false });
      onQuestion(1);
      option("- right").check();
      cy.get("#finish").click();
      cy.get("#help-panel").should("be.visible");
      cy.get("#help-text-content").should("have.text", "Study note (After any answer).");
      cy.get("#helpContinueBtn").click();
      cy.get("#exam-summary").should("be.visible");
      cy.get("#quizSubmit").click();
      cy.location("pathname").should("eq", "/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.contains(".status-pill", "Passed");
    });
  });

  it("never tells the page whether an answer was right in an ordinary exam", () => {
    seedSitting(["choice"]).then(({ sub }) => {
      cy.api("submission.start_exam", { exam_submission: sub });
      cy.api("submission.get_question", { exam_submission: sub, qsno: 1 }).then((q) => {
        expect(q).to.not.have.any.keys("is_correct_1", "explanation_1", "possibility_1");
        cy.api("submission.submit_question_response", { exam_submission: sub, qs_name: q.name, qs_no: 1, answer: "1" }).then((res) => {
          expect(res).to.not.have.property("is_correct");
        });
      });
    });
  });
});

// queueHas waits, up to a minute, until the page's recording queue holds
// a number of files that pass the check.
const queueHas = (check, tries = 120) =>
  cy
    .window()
    .then((win) => win.recordingQueue.pending())
    .then((n) => {
      if (check(n)) return;
      if (tries <= 0) throw new Error(`recording queue holds ${n}`);
      cy.wait(500);
      queueHas(check, tries - 1);
    });

describe("video proctoring", () => {
  // The runner gives the browser a fake camera, and the test server keeps
  // recordings on its disk (the filesystem provider).
  const start = () => {
    openExam();
    cy.get("#preExamModal").should("be.visible").and("contain", "Before you begin");
    cy.contains("#preExamPermissionList li", "Camera & Microphone");
    cy.contains("#preExamPermissionList li", "Fullscreen Mode");
    cy.contains("#preExamPermissionList li", "Screen Sharing").should("not.exist");
    cy.get("#preExamContinueBtn").click();
    cy.get("#preExamModal").should("not.be.visible");
    // The camera is on: its stream is in the preview.
    cy.get("#webcam-stream").should(($v) => {
      expect($v[0].srcObject, "camera stream").to.not.eq(null);
      expect($v[0].srcObject.getVideoTracks()[0].readyState).to.eq("live");
    });
    startExam();
    onQuestion(1);
  };

  it("asks for the camera before the exam and starts with it on", () => {
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      start();
      cy.get("#webcam-stream").should(($v) => {
        expect($v[0].srcObject, "camera stream").to.not.eq(null);
        expect($v[0].srcObject.getVideoTracks()[0].readyState).to.eq("live");
      });
      cy.get("#webcamBanner").should("not.be.visible");
      cy.contains("#video-content", "Video proctoring disabled.").should("not.exist");
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Started");
      cy.sql("SELECT answer FROM answers WHERE submission_id = $1 AND seq_no = 1", [sub]).its("0.answer").should("eq", "1");
    });
  });

  // Face tracking runs MediaPipe, whose WebAssembly comes from jsDelivr and
  // needs WebGL. The test browser has none, so these cover what happens when
  // it cannot run: the exam goes on, with no alerts and no download loop.
  const mediapipeWasm = /^https:\/\/cdn\.jsdelivr\.net\/npm\/@mediapipe\/face_detection@[\d.]+\/face_detection_solution(_simd)?_wasm_bin\.wasm$/;

  it("does not load face tracking in a browser without WebGL, and the exam goes on", () => {
    cy.on("window:before:load", (win) => {
      const getContext = win.HTMLCanvasElement.prototype.getContext;
      win.HTMLCanvasElement.prototype.getContext = function (kind, ...rest) {
        return /webgl/.test(kind) ? null : getContext.call(this, kind, ...rest);
      };
    });
    const alerts = [];
    cy.on("window:alert", (text) => alerts.push(text));
    cy.intercept("GET", mediapipeWasm, { statusCode: 404, body: "" }).as("wasm");
    seedSitting(["choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      start();
      cy.wait(4000);
      cy.get("@wasm.all").should("have.length", 0);
      cy.wrap(alerts).should("have.length", 0);
      option("- right").check();
      cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Started");
    });
  });

  it("stops face tracking after it fails a few frames in a row", () => {
    const alerts = [];
    cy.on("window:alert", (text) => alerts.push(text));
    // Let the page believe it has WebGL, and make MediaPipe fail to start.
    cy.on("window:load", (win) => {
      if (win.Gazer) win.Gazer.hasWebGL = () => true;
    });
    cy.intercept("GET", mediapipeWasm, { statusCode: 404, body: "" }).as("wasm");
    seedSitting(["choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      start();
      cy.wait("@wasm");
      cy.wait(5000);
      // Each failed start may fetch the file more than once (MediaPipe
      // falls back from a streaming compile); three starts at most, then none.
      cy.get("@wasm.all").then((first) => {
        expect(first.length).to.be.within(1, 9);
        cy.wait(4000);
        cy.get("@wasm.all").its("length").should("eq", first.length);
      });
      cy.wrap(alerts).its("length").should("be.lte", 3);
      option("- right").check();
      cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Started");
    });
  });

  it("does not ask for screen sharing or the camera on an exam without them", () => {
    seedSitting(["choice"]).then(() => {
      openExam();
      cy.get("#quiz-btn").should("be.visible");
      cy.get("#preExamModal").should("not.be.visible");
      cy.get("#webcam-stream").should("not.exist");
    });
  });

  it("keeps a chunk the server cannot take yet, across a reload, and sends it later", () => {
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      // The server is busy until `up`; then it hands out tickets and takes
      // the files. Both are stubbed, to control when.
      let up = false;
      const tickets = [];
      cy.intercept("POST", "/api/submission/get_video_upload_url", (req) => {
        tickets.push(req.body);
        if (!up) return req.reply({ statusCode: 503, body: { message: "busy" } });
        req.reply({ message: { url: "/api/media/upload/e2e-ticket", method: "PUT", expires_in: 60 } });
      }).as("ticket");
      cy.intercept("PUT", "/api/media/upload/*", (req) => {
        req.reply({ statusCode: up ? 204 : 503, body: "" });
      }).as("put");
      start();
      // The first chunk (2 to 10 seconds) waits in the browser.
      cy.wait("@ticket", { timeout: 30000 }).its("response.statusCode").should("eq", 503);
      queueHas((n) => n >= 1);
      cy.get("dialog[open] .msgprint").should("not.exist");

      // A reload (a crash, a closed tab reopened) keeps what was waiting.
      cy.reload();
      onQuestion(1);
      queueHas((n) => n >= 1);

      // Once the server takes files, the queue empties itself.
      cy.then(() => {
        up = true;
      });
      cy.wait("@put", { timeout: 60000 }).its("response.statusCode").should("eq", 204);
      queueHas((n) => n === 0);
      cy.then(() => {
        expect(tickets[0].exam_submission).to.eq(sub);
        expect(tickets[0].chunk_size).to.be.greaterThan(0);
      });
    });
  });

  it("sends the webcam's chunks to the server, which keeps them for the proctor", () => {
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      cy.intercept("PUT", "/api/media/upload/*").as("put");
      start();
      // The first chunk (2 to 10 seconds) is stored for real.
      cy.wait("@put", { timeout: 30000 }).its("response.statusCode").should("eq", 204);
      queueHas((n) => n === 0);
      cy.sql("SELECT media_bytes FROM submissions WHERE id = $1", [sub]).its("0.media_bytes").should("be.gt", 0);
      cy.get("dialog[open] .msgprint").should("not.exist");

      // Staff see it in the list and can play it: a WebM, whole or in part.
      cy.loginAdmin();
      cy.api("submission.exam_video_list", { exam_submission: sub }).then((r) => {
        const urls = Object.values(r.videos);
        expect(urls.length).to.be.gte(1);
        cy.request(urls[0]).then((res) => {
          expect(res.status).to.eq(200);
          expect(res.headers["content-type"]).to.eq("video/webm");
          expect(Number(res.headers["content-length"])).to.be.gt(100);
        });
        cy.request({ url: urls[0], headers: { Range: "bytes=0-3" }, encoding: "binary" }).then((res) => {
          expect(res.status).to.eq(206);
          // A WebM file starts with the EBML header.
          expect(res.body).to.eq("\x1a\x45\xdf\xa3");
        });
      });
    });
  });

  it("records a small computer at a lower level, steps down further under strain, and tells the proctor only", () => {
    // The browser says the computer has two cores; CPU pressure is left to
    // the test to report.
    cy.on("window:before:load", (win) => {
      Object.defineProperty(win.navigator, "hardwareConcurrency", { configurable: true, get: () => 2 });
      delete win.PressureObserver;
    });
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      cy.intercept("PUT", "/api/media/upload/*").as("put");
      start();
      // The fake camera is 640 x 480: the reduced level draws it 360 wide.
      cy.get("#watermark-canvas").should(($c) => {
        expect($c[0].width).to.eq(360);
        expect($c[0].height).to.eq(270);
      });
      until(
        () => messagesOf(sub),
        (rows) =>
          rows.some(
            (m) =>
              m.message === "Recording quality lowered to 360 pixels wide, 6 frames a second: the computer is small." &&
              m.sender === "System" &&
              m.warning_type === "recordingquality",
          ),
        40,
        "the note on the starting level",
      );

      // The browser reports critical CPU pressure after a strained chunk:
      // the next cut steps down to minimal.
      cy.window().then((win) => {
        const q = win.eval("recordingQuality");
        q.strained = 1;
        q.pressure = "critical";
      });
      cy.get("#watermark-canvas", { timeout: 20000 }).should(($c) => {
        expect($c[0].width).to.eq(320);
      });
      until(
        () => messagesOf(sub),
        (rows) =>
          rows.some(
            (m) =>
              m.message === "Recording quality lowered to 320 pixels wide, 4 frames a second: the computer reports heavy CPU load." &&
              m.sender === "System" &&
              m.type_of_message === "General" &&
              m.warning_type === "recordingquality",
          ),
        40,
        "the note on stepping down",
      );
      // A note is not a warning, and the candidate does not see it: not
      // in what the server gives their page, not in their chat.
      submission(sub).its("warning_count").should("eq", 0);
      cy.api("submission.exam_messages", { exam_submission: sub })
        .its("messages")
        .then((msgs) => {
          expect(msgs.filter((m) => /Recording quality/.test(m.message))).to.have.length(0);
        });
      cy.get("body").should("not.contain", "Recording quality");

      // The chunks recorded after the change are stored too.
      cy.window().then((win) => {
        win.eval("recordingQuality").pressure = null;
      });
      cy.get("@put.all").then((before) => {
        const n = before.length;
        cy.wait(12000);
        cy.get("@put.all").its("length").should("be.gt", n);
      });
      cy.get("@put.all").then((puts) => {
        expect(puts[puts.length - 1].response.statusCode).to.eq(204);
      });
    });
  });

  it("records MP4 in a browser that cannot record WebM (Safari before 18.4), and the server keeps it", () => {
    // The browser says it cannot record WebM, as Safari before 18.4 does.
    cy.on("window:before:load", (win) => {
      const real = win.MediaRecorder.isTypeSupported.bind(win.MediaRecorder);
      win.MediaRecorder.isTypeSupported = (t) => !/webm/i.test(t) && real(t);
    });
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      cy.intercept("POST", "/api/submission/get_video_upload_url").as("ticket");
      cy.intercept("PUT", "/api/media/upload/*").as("put");
      start();
      cy.window().then((win) => expect(win.eval("RECORDING_TYPE")).to.match(/^video\/mp4/));
      cy.wait("@ticket", { timeout: 30000 }).its("request.body.format").should("eq", "mp4");
      cy.wait("@put", { timeout: 30000 }).then((put) => {
        expect(put.request.headers["content-type"]).to.eq("video/mp4");
        expect(put.response.statusCode).to.eq(204);
      });
      queueHas((n) => n === 0);

      // Staff play it back as MP4: an ftyp box first.
      cy.loginAdmin();
      cy.api("submission.exam_video_list", { exam_submission: sub }).then((r) => {
        const urls = Object.values(r.videos);
        expect(urls.length).to.be.gte(1);
        expect(urls[0]).to.match(/\.mp4$/);
        cy.request({ url: urls[0], headers: { Range: "bytes=4-7" }, encoding: "binary" }).then((res) => {
          expect(res.status).to.eq(206);
          expect(res.headers["content-type"]).to.eq("video/mp4");
          expect(res.body).to.eq("ftyp");
        });
      });
    });
  });

  it("carries on quietly when a recording chunk cannot be uploaded", () => {
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      cy.intercept("POST", "/api/submission/get_video_upload_url", { statusCode: 500, body: { message: "storage is down" } }).as("ticket");
      start();
      // The first chunk is offered after ten seconds and refused.
      cy.wait("@ticket", { timeout: 30000 }).its("response.statusCode").should("be.gte", 400);
      cy.get("dialog[open] .msgprint").should("not.exist");
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      cy.sql("SELECT answer FROM answers WHERE submission_id = $1 AND seq_no = 1", [sub]).its("0.answer").should("eq", "1");
    });
  });
});

// One computer, several candidates in turn (an exam hall, a library): the
// recordings a page keeps until the server has them (recordingQueue.js)
// must not be left for, or sent by, the next person.
describe("recordings on a shared computer", () => {
  // openStore opens the page's recording store as the page makes it.
  const openStore = (win) =>
    new Cypress.Promise((resolve, reject) => {
      const req = win.indexedDB.open("invigil-recordings", 1);
      req.onupgradeneeded = () => {
        req.result.createObjectStore("files", { keyPath: "id", autoIncrement: true }).createIndex("lane", ["submission", "kind"]);
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error);
    });
  // waiting yields the files kept in this browser, of anyone.
  const waiting = () =>
    cy.window().then((win) =>
      openStore(win).then(
        (db) =>
          new Cypress.Promise((resolve, reject) => {
            const r = db.transaction("files").objectStore("files").getAll();
            r.onsuccess = () => {
              db.close();
              resolve(r.result.map(({ submission, owner }) => ({ submission, owner })));
            };
            r.onerror = () => reject(r.error);
          }),
      ),
    );
  // leave puts files in the store as an earlier page would have.
  const leave = (files) =>
    cy.window().then((win) =>
      openStore(win).then(
        (db) =>
          new Cypress.Promise((resolve, reject) => {
            const t = db.transaction("files", "readwrite");
            files.forEach((f) =>
              t.objectStore("files").add({ kind: "video", blob: new win.Blob(["x"], { type: "video/webm" }), size: 1, at: Date.now(), ...f }),
            );
            t.oncomplete = () => {
              db.close();
              resolve();
            };
            t.onerror = () => reject(t.error);
          }),
      ),
    );
  const start = () => {
    openExam();
    cy.get("#preExamContinueBtn").click();
    startExam();
    onQuestion(1);
  };

  it("deletes other people's recordings when the exam page opens, and keeps the candidate's own", () => {
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ who, sub }) => {
      // Nothing is sent in this test.
      cy.intercept("POST", "/api/submission/get_video_upload_url", { statusCode: 503, body: { message: "busy" } });
      start();
      leave([
        { submission: "someone-elses-attempt", owner: "someone.else@example.com" },
        { submission: "kept-before-files-had-owners" },
        { submission: "my-earlier-attempt", owner: who },
      ]);
      cy.reload();
      onQuestion(1);
      until(
        () => waiting(),
        (files) => !files.some((f) => f.submission === "someone-elses-attempt" || f.submission === "kept-before-files-had-owners"),
        40,
        "other people's files to go",
      ).then((files) => {
        expect(files.filter((f) => f.submission === "my-earlier-attempt")).to.have.length(1);
        // What this page records is the candidate's.
        files.filter((f) => f.submission === sub).forEach((f) => expect(f.owner).to.eq(who));
      });
    });
  });

  it("deletes what an ended attempt could not send", () => {
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      // The server takes nothing: the chunks wait in the browser.
      cy.intercept("POST", "/api/submission/get_video_upload_url", { statusCode: 503, body: { message: "busy" } });
      start();
      until(
        () => waiting(),
        (files) => files.some((f) => f.submission === sub),
        60,
        "a chunk waiting",
      );
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      cy.get("#finish").click();
      cy.get("#quizSubmit").click();
      // The page tries for 20 seconds, then leaves without them.
      cy.location("pathname", { timeout: 40000 }).should("eq", "/exam/" + sub);
      waiting().then((files) => expect(files.filter((f) => f.submission === sub)).to.have.length(0));
    });
  });

  it("deletes every recording in the browser when the candidate logs out", () => {
    seedSitting(["choice"], { enable_video_proctoring: 1 }).then(({ who }) => {
      cy.visit("/my-exams");
      leave([
        { submission: "an-attempt", owner: who },
        { submission: "another-attempt", owner: "someone.else@example.com" },
      ]);
      waiting().its("length").should("eq", 2);
      cy.get(".user-button").click();
      cy.get("#user-menu").contains("Log out").click();
      cy.location("pathname").should("eq", "/login");
      cy.window()
        .then((win) => win.indexedDB.databases())
        .then((dbs) => expect(dbs.map((d) => d.name)).not.to.include("invigil-recordings"));
    });
  });
});

// A lost face or webcam: warned, timed, and ending the exam by the exam's
// rules. The test browser cannot run face tracking (no WebGL), so a stand-in
// takes the tracker's place and the test says what it sees.
describe("face and webcam rules", () => {
  // fakeFaceTracker replaces the tracker's start, which would load
  // MediaPipe, with one that reports `faces` at once (none if null).
  function fakeFaceTracker(faces) {
    cy.on("window:before:load", (win) => {
      let cls;
      Object.defineProperty(win, "Gazer", {
        configurable: true,
        get: () => cls,
        set(v) {
          cls = v;
          v.prototype.startWithStream = function () {
            win.__faceTracker = this;
            if (faces !== null) this.config.onFaceDetected(Array(faces).fill({}));
            return Promise.resolve();
          };
          v.prototype.stop = () => Promise.resolve();
        },
      });
    });
  }
  const sees = (n) => cy.window().then((win) => win.__faceTracker.config.onFaceDetected(Array(n).fill({})));
  const begin = () => {
    openExam();
    cy.get("#preExamContinueBtn").click();
    cy.get("#preExamModal").should("not.be.visible");
    cy.window().its("__faceTracker").should("exist");
  };
  const warnings = (sub, type) =>
    cy.sql("SELECT message, type_of_message FROM messages WHERE submission_id = $1 AND warning_type = $2 ORDER BY id", [sub, type]);

  it("waits for a face before the exam starts", () => {
    fakeFaceTracker(0);
    seedSitting(["choice"], { enable_video_proctoring: 1 }).then(({ sub }) => {
      begin();
      cy.get("#quiz-btn").click();
      cy.contains(".exam-toast", "Your face is not visible to the camera").should("be.visible");
      submission(sub).its("status").should("eq", "Registered");
      sees(1);
      startExam();
      onQuestion(1);
    });
  });

  it("warns when the face is out of view, and ends the exam when it stays away", () => {
    fakeFaceTracker(1);
    seedSitting(["choice", "choice"], { enable_video_proctoring: 1, no_face_seconds: 10 }).then(({ sub }) => {
      begin();
      startExam();
      onQuestion(1);
      cy.get("#faceBanner").should("not.be.visible");

      // A covered camera: no face. A moment away is not reported.
      sees(0);
      cy.wait(2000);
      cy.get("#faceBanner").should("not.be.visible");
      // After a few seconds: the banner, its countdown, and the proctor told.
      cy.get("#faceBanner", { timeout: 6000 }).should("be.visible").and("contain", "will be terminated in");
      until(() => warnings(sub, "noface"), (rows) => rows.length === 1, 10, "the no-face warning")
        .its("0")
        .should("deep.eq", { message: "No face visible to the camera", type_of_message: "Warning" });
      // Back in view: the countdown stops.
      sees(1);
      cy.get("#faceBanner").should("not.be.visible");
      cy.wait(6000);
      submission(sub).its("status").should("eq", "Started");

      // Away again, for longer than the exam allows.
      sees(0);
      until(() => submission(sub), (row) => row.status === "Terminated", 40, "the termination");
      cy.sql("SELECT message FROM messages WHERE submission_id = $1 AND sender = 'System'", [sub])
        .its("0.message")
        .should("eq", "Exam terminated because no face was visible to the camera for 10 seconds.");
      cy.location("pathname", { timeout: 30000 }).should("eq", `/exam/${sub}`);
    });
  });

  it("only warns when the exam does not end on a lost face", () => {
    fakeFaceTracker(1);
    seedSitting(["choice"], { enable_video_proctoring: 1, no_face_terminate: 0, no_face_seconds: 10 }).then(({ sub }) => {
      begin();
      startExam();
      onQuestion(1);
      sees(0);
      cy.get("#faceBanner", { timeout: 10000 }).should("be.visible").and("not.contain", "will be terminated");
      cy.wait(10000);
      submission(sub).its("status").should("eq", "Started");
      warnings(sub, "noface").should("have.length", 1);
      warnings(sub, "nofacetimeout").should("have.length", 0);
    });
  });

  it("counts down when the webcam is lost, and ends the exam when it does not come back", () => {
    fakeFaceTracker(1);
    seedSitting(["choice"], { enable_video_proctoring: 1, no_webcam_seconds: 10 }).then(({ sub }) => {
      begin();
      startExam();
      onQuestion(1);
      // The camera is unplugged: its track ends.
      cy.get("#webcam-stream").then(($v) => {
        $v[0].srcObject.getVideoTracks()[0].dispatchEvent(new Event("ended"));
      });
      cy.get("#webcamBanner").should("be.visible").and("contain", "will be terminated in");
      cy.get("#faceBanner").should("not.be.visible");
      until(() => warnings(sub, "nowebcam"), (rows) => rows.length === 1, 10, "the webcam warning");
      until(() => submission(sub), (row) => row.status === "Terminated", 40, "the termination");
      cy.sql("SELECT message FROM messages WHERE submission_id = $1 AND sender = 'System'", [sub])
        .its("0.message")
        .should("eq", "Exam terminated because the webcam was disconnected for 10 seconds.");
    });
  });
});
