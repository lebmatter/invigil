// Taking an exam on /exam: the notices when there is nothing to take, the
// start screen, answering every kind of question, moving around the paper,
// "review later", the submit confirmation and resuming after a reload.
import { iso } from "../support/commands";
import {
  seedSitting,
  seedChoiceExam,
  newCandidate,
  submissionId,
  openExam,
  startExam,
  enterFullscreen,
  onQuestion,
  option,
  savedAnswer,
} from "../support/exam";

describe("exam page: nothing to take", () => {
  it("says so when the candidate has no exam", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    cy.visit("/exam");
    cy.contains(".alert-status", "No exams scheduled.");
    cy.contains(".alert-message-box", "You do not have any live or upcoming exams.");
    cy.contains(".alert-actions a", "My exams").should("have.attr", "href", "/my-exams");
    cy.contains(".alert-actions a", "Open exams").should("have.attr", "href", "/open-exams");
    // No exam, so no exam form either.
    cy.get("#quiz-form").should("not.exist");
  });

  it("names the upcoming exam instead of opening it early", () => {
    seedSitting(["choice"], {}, { start_date_time: iso(90) }).then(({ exam, sub }) => {
      cy.visit("/exam");
      cy.contains(".alert-status", "You have an upcoming exam.");
      cy.contains(".alert-message-box", exam.title + " starts at ");
      cy.get("#quiz-btn").should("not.exist");
      // The server refuses to start it too, whatever the page shows.
      cy.api("submission.start_exam", { exam_submission: sub }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.contain("can be started only after");
      });
    });
  });
});

describe("exam page: start screen", () => {
  it("shows the instructions, then starts the exam and its timer", () => {
    seedSitting(["choice", "choice"], { instructions: "<p>Keep calm and answer all of them.</p>" }).then(({ exam, sub }) => {
      openExam();
      cy.contains(".exam-bar h1", exam.title);
      cy.contains("#instruction", "Keep calm and answer all of them.");
      // Not started: no question, no timer, no palette.
      cy.get("#quiz-form").should("not.be.visible");
      cy.get("#exam-timer").should("not.exist");
      cy.get("#navigation-card").should("not.exist");
      cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Registered");

      startExam();
      onQuestion(1);
      // The schedule opened a minute ago and runs for 30: about 29 left.
      cy.get("#exam-timer").invoke("text").should("match", /^2[89]:[0-5]\d$/);
      cy.get("[data-topnav]").should("not.be.visible");
      cy.sql("SELECT status, exam_started_time FROM submissions WHERE id = $1", [sub]).then((rows) => {
        expect(rows[0].status).to.eq("Started");
        expect(rows[0].exam_started_time).to.be.a("string");
      });
    });
  });

  it("counts the timer down and lets the candidate hide it", () => {
    seedSitting(["choice"]).then(() => {
      openExam();
      startExam();
      onQuestion(1);
      const seconds = (t) => {
        const [m, s] = t.split(":").map(Number);
        return m * 60 + s;
      };
      cy.get("#exam-timer")
        .invoke("text")
        .should("match", /^\d\d:\d\d$/)
        .then((first) => {
          // The same element, later: strictly less time left.
          cy.get("#exam-timer").should(($t) => {
            expect(seconds($t.text())).to.be.lessThan(seconds(first));
          });
        });
      cy.get("#timerdiv button.timer-toggle").click();
      cy.get("#exam-timer").should("not.be.visible");
      cy.contains("#timerdiv button.timer-toggle", "Show Timer").click();
      cy.get("#exam-timer").should("be.visible");
    });
  });

  it("falls back to the general instructions when the exam has none", () => {
    seedSitting(["choice"], { instructions: "" }).then(() => {
      openExam();
      cy.contains("#instruction", "Please read the following general instructions carefully");
      cy.contains("#instruction li", "Make sure you have a stable internet connection");
    });
  });
});

describe("exam page: answering", () => {
  it("saves a single-choice answer, a multi-choice answer and a typed answer", () => {
    seedSitting(["choice", "multi", "typed"]).then(({ sub, questions }) => {
      openExam();
      startExam();

      // Question 1: one answer, radio buttons.
      onQuestion(1);
      cy.contains("#question-number", "Choose one answer");
      cy.contains("#question-text", questions[0].text);
      cy.get("#choices input.option").should("have.length", 4).and("have.attr", "type", "radio");
      option("- right").check();
      cy.get("#nextQs").click();

      // Question 2: several answers, checkboxes.
      onQuestion(2);
      cy.contains("#question-number", "Choose all answers that apply");
      cy.contains("#question-text", questions[1].text);
      cy.get("#choices input.option").should("have.attr", "type", "checkbox");
      option("- right 1").check();
      option("- right 2").check();
      cy.get("#nextQs").click();

      // Question 3: a typed answer, and it is the last one.
      onQuestion(3);
      cy.contains("#question-number", "Enter the correct answer");
      cy.get("#choices").should("not.be.visible");
      cy.get("#examTextInput textarea").should("be.visible").type("forty-two, typed in the browser");
      cy.get("#nextQs").should("not.be.visible");
      cy.get("#finish").click();
      cy.get("#exam-summary").should("be.visible");

      savedAnswer(sub, 1).should("deep.include", { answer: "1", is_correct: true, evaluation_status: "Auto" });
      savedAnswer(sub, 2).should("deep.include", { answer: "1,2", is_correct: true, evaluation_status: "Auto" });
      savedAnswer(sub, 3).should("deep.include", { answer: "forty-two, typed in the browser", evaluation_status: "Pending" });
    });
  });

  it("grades a wrong choice and a half-right multi-choice as wrong", () => {
    seedSitting(["choice", "multi", "choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- wrong B").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      option("- right 1").check();
      option("- wrong A").check();
      cy.get("#nextQs").click();
      onQuestion(3);

      savedAnswer(sub, 1).should("deep.include", { answer: "3", is_correct: false });
      savedAnswer(sub, 2).should("deep.include", { answer: "1,3", is_correct: false });
    });
  });

  it("lets the candidate change an answer, and un-tick a multi-choice option", () => {
    seedSitting(["choice", "multi", "choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- wrong A").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      option("- right 1").check();
      option("- wrong B").check();
      cy.get("#nextQs").click();
      onQuestion(3);
      savedAnswer(sub, 1).its("answer").should("eq", "2");
      savedAnswer(sub, 2).its("answer").should("eq", "1,4");

      // Back to question 1: the earlier pick is shown, then replaced.
      cy.get("#prevQs").click();
      onQuestion(2);
      cy.get("#prevQs").click();
      onQuestion(1);
      option("- wrong A").should("be.checked");
      option("- right").check();
      option("- wrong A").should("not.be.checked");
      cy.get("#nextQs").click();

      // Question 2: both earlier ticks are shown; swap the wrong one out.
      onQuestion(2);
      option("- right 1").should("be.checked");
      option("- wrong B").should("be.checked");
      option("- right 2").should("not.be.checked");
      option("- wrong B").uncheck();
      option("- right 2").check();
      cy.get("#nextQs").click();
      onQuestion(3);

      savedAnswer(sub, 1).should("deep.include", { answer: "1", is_correct: true });
      savedAnswer(sub, 2).should("deep.include", { answer: "1,2", is_correct: true });
    });
  });

  it("keeps a typed answer when the candidate leaves the question and returns", () => {
    seedSitting(["typed", "choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.get("#examTextInput textarea").type("first draft");
      cy.get("#button-2").click();
      onQuestion(2);
      savedAnswer(sub, 1).its("answer").should("eq", "first draft");

      cy.get("#prevQs").click();
      onQuestion(1);
      cy.get("#examTextInput textarea").should("have.value", "first draft").type(" and a second thought");
      cy.get("#nextQs").click();
      onQuestion(2);
      savedAnswer(sub, 1).its("answer").should("eq", "first draft and a second thought");
    });
  });
});

describe("exam page: moving around the paper", () => {
  it("moves with Next and Previous and shows the right buttons at each end", () => {
    seedSitting(["choice", "choice", "choice"]).then(({ questions }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.contains("#question-text", questions[0].text);
      cy.get("#prevQs").should("not.be.visible");
      cy.get("#nextQs").should("be.visible");
      cy.get("#finish").should("not.be.visible");

      cy.get("#nextQs").click();
      onQuestion(2);
      cy.contains("#question-text", questions[1].text);
      cy.get("#prevQs").should("be.visible");
      cy.get("#nextQs").should("be.visible");

      cy.get("#nextQs").click();
      onQuestion(3);
      cy.contains("#question-text", questions[2].text);
      cy.get("#nextQs").should("not.be.visible");
      cy.get("#finish").should("be.visible");

      cy.get("#prevQs").click();
      onQuestion(2);
      cy.get("#prevQs").click();
      onQuestion(1);
      cy.contains("#question-text", questions[0].text);
    });
  });

  it("jumps to any question from the palette and marks the current one", () => {
    seedSitting(["choice", "choice", "choice", "choice"]).then(({ questions }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.get("#button-grid button").should("have.length", 4);
      cy.get("#button-1").should("have.attr", "aria-current", "true").and("have.class", "current-question-btn");

      cy.get("#button-4").click();
      onQuestion(4);
      cy.contains("#question-text", questions[3].text);
      cy.get("#button-4").should("have.attr", "aria-current", "true");
      cy.get("#button-1").should("not.have.attr", "aria-current");

      cy.get("#button-2").click();
      onQuestion(2);
      cy.contains("#question-text", questions[1].text);
      cy.get("#button-2").should("have.class", "current-question-btn");
      cy.get("#button-4").should("not.have.class", "current-question-btn");
    });
  });

  it("counts answered and review-later questions in the palette", () => {
    seedSitting(["choice", "choice", "choice", "choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.get("#answeredCount").should("have.text", "00");
      cy.get("#markedForLaterCount").should("have.text", "00");

      // Answer 1, mark 2 for review without answering, answer 3 and mark it too.
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      cy.get("#answeredCount").should("have.text", "01");
      cy.get("#markedForLater").check();
      cy.get("#nextQs").click();
      onQuestion(3);
      cy.get("#markedForLaterCount").should("have.text", "01");
      option("- wrong A").check();
      cy.get("#markedForLater").check();
      cy.get("#nextQs").click();
      onQuestion(4);

      // A question marked for review counts as marked, not as answered.
      cy.get("#answeredCount").should("have.text", "01");
      cy.get("#markedForLaterCount").should("have.text", "02");
      cy.get("#button-1").should("have.attr", "aria-label", "Question 1 - answered");
      cy.get("#button-2").should("have.attr", "aria-label", "Question 2 - marked for review");
      cy.get("#button-3").should("have.attr", "aria-label", "Question 3 - marked for review");
      cy.get("#button-4").should("have.attr", "aria-label", "Question 4 - not answered");
      savedAnswer(sub, 2).should("deep.include", { answer: "", marked_for_later: true });
      savedAnswer(sub, 3).should("deep.include", { answer: "2", marked_for_later: true });

      // Coming back, the switch is still on; turning it off counts the answer.
      cy.get("#button-3").click();
      onQuestion(3);
      cy.get("#markedForLater").should("be.checked").uncheck();
      cy.get("#button-4").click();
      onQuestion(4);
      cy.get("#answeredCount").should("have.text", "02");
      cy.get("#markedForLaterCount").should("have.text", "01");
      cy.get("#button-3").should("have.attr", "aria-label", "Question 3 - answered");
      savedAnswer(sub, 3).should("deep.include", { answer: "2", marked_for_later: false });
    });
  });
});

describe("exam page: submitting", () => {
  it("asks for confirmation with the counts, and Go back returns to the paper", () => {
    seedSitting(["choice", "choice", "choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      cy.get("#markedForLater").check();

      cy.contains("#timerdiv button", "Submit").click();
      cy.get("#exam-summary").should("be.visible");
      cy.get("#quiz-form").should("not.be.visible");
      cy.get("#navigation-card").should("not.be.visible");
      const row = (label) => cy.contains("#exam-summary li", label).find("span").last();
      row("Total Questions").should("have.text", "3");
      row("Total Answered").should("have.text", "1");
      row("Marked for Review").should("have.text", "1");
      cy.contains("#exam-summary", "Time Remaining:");
      cy.get("#exam-summary .timer").invoke("text").should("match", /^\d\d:\d\d$/);

      cy.get("#quizGoBack").click();
      cy.get("#exam-summary").should("not.be.visible");
      cy.get("#navigation-card").should("be.visible");
      onQuestion(2);
      // Nothing was submitted by looking at the summary.
      cy.sql("SELECT status FROM submissions WHERE id = $1", [sub]).its("0.status").should("eq", "Started");
    });
  });

  it("submits from the last question and lands on the result", () => {
    seedSitting(["choice", "choice", "choice"], { pass_percentage: 60 }).then(({ sub, exam, who }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(3);
      option("- wrong C").check();
      cy.get("#finish").click();

      cy.get("#exam-summary").should("be.visible");
      cy.contains("#exam-summary li", "Total Answered").find("span").last().should("have.text", "3");
      cy.get("#quizSubmit").click();

      cy.location("pathname").should("eq", "/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.contains(".result-card-subtitle", exam.title);
      cy.get(".score-value").should("have.text", "2");
      cy.contains(".status-pill", "Passed");
      cy.contains(".meta-row", "Candidate").should("contain", who);
      cy.sql("SELECT status, total_marks, result_status FROM submissions WHERE id = $1", [sub]).then((rows) => {
        expect(rows[0]).to.deep.include({ status: "Submitted", total_marks: 2, result_status: "Passed" });
      });

      // The exam is over: /exam has nothing more for this candidate.
      cy.visit("/exam");
      cy.contains(".alert-status", "No exams scheduled.");
    });
  });

  it("refuses answers once the exam is submitted", () => {
    seedSitting(["choice"]).then(({ sub }) => {
      openExam();
      startExam();
      onQuestion(1);
      cy.get("#finish").click();
      cy.get("#quizSubmit").click();
      cy.location("pathname").should("eq", "/exam/" + sub);
      cy.api("submission.get_question", { exam_submission: sub, qsno: 1 }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.contain("Exam submitted!");
      });
    });
  });
});

describe("exam page: resuming", () => {
  it("keeps answers and position across a reload", () => {
    seedSitting(["choice", "multi", "typed", "choice"]).then(({ sub, questions }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- wrong A").check();
      cy.get("#nextQs").click();
      onQuestion(2);
      option("- right 1").check();
      option("- right 2").check();
      cy.get("#nextQs").click();
      onQuestion(3);
      cy.get("#examTextInput textarea").type("typed before the reload");
      cy.get("#markedForLater").check();
      // Leaving the question is what saves a typed answer.
      cy.get("#nextQs").click();
      onQuestion(4);
      savedAnswer(sub, 3).its("answer").should("eq", "typed before the reload");

      cy.reload();
      enterFullscreen();

      // Back on the last question worked on (4 was only looked at), with
      // what was typed.
      onQuestion(3);
      cy.contains("#question-text", questions[2].text);
      cy.get("#examTextInput textarea").should("have.value", "typed before the reload");
      cy.get("#markedForLater").should("be.checked");
      cy.get("#answeredCount").should("have.text", "02");
      cy.get("#markedForLaterCount").should("have.text", "01");
      cy.get("#exam-timer").invoke("text").should("match", /^2[89]:[0-5]\d$/);

      cy.get("#button-2").click();
      onQuestion(2);
      option("- right 1").should("be.checked");
      option("- right 2").should("be.checked");
      option("- wrong A").should("not.be.checked");
      cy.get("#button-1").click();
      onQuestion(1);
      option("- wrong A").should("be.checked");
      option("- right").should("not.be.checked");
    });
  });

  it("opens a started exam again from a fresh visit to /exam", () => {
    seedSitting(["choice", "choice"]).then(({ exam }) => {
      openExam();
      startExam();
      onQuestion(1);
      option("- right").check();
      cy.get("#nextQs").click();
      onQuestion(2);

      cy.visit("/my-exams");
      cy.contains("article.tile", exam.title).contains("a", "Continue Exam").click();
      cy.location("pathname").should("eq", "/exam");
      // No start screen the second time.
      cy.get("#quiz-btn").should("not.exist");
      enterFullscreen();
      cy.get("#button-1").should("have.attr", "aria-label", "Question 1 - answered");
    });
  });
});

describe("exam page: question order", () => {
  // The order each candidate got, as question ids by sequence number.
  const orderOf = (sub) =>
    cy
      .sql("SELECT question_id FROM answers WHERE submission_id = $1 ORDER BY seq_no", [sub])
      .then((rows) => rows.map((r) => r.question_id).join(" "));

  function sittings(randomize, over) {
    cy.loginAdmin();
    const people = [newCandidate(), newCandidate(), newCandidate(), newCandidate()];
    return seedChoiceExam(8, Object.assign({ randomize_questions: randomize }, over)).then((exam) =>
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, people);
        const orders = [];
        people.forEach((who) => {
          cy.login(who);
          submissionId(who, schedule.name).then((sub) => {
            cy.api("submission.start_exam", { exam_submission: sub });
            orderOf(sub).then((o) => orders.push(o));
          });
        });
        return cy.wrap(orders);
      })
    );
  }

  it("gives every candidate the same order when the exam is not randomized", () => {
    sittings(0).then((orders) => {
      expect(orders).to.have.length(4);
      expect(new Set(orders).size, "distinct orders").to.eq(1);
    });
  });

  it("shuffles the questions per candidate when the exam is randomized", () => {
    sittings(1).then((orders) => {
      expect(orders).to.have.length(4);
      // Eight questions: four candidates drawing the same order is a
      // one-in-many-billions accident.
      expect(new Set(orders).size, "distinct orders").to.be.greaterThan(1);
      // Everyone still gets the same eight questions.
      const sorted = orders.map((o) => o.split(" ").sort().join(" "));
      expect(new Set(sorted).size, "distinct question sets").to.eq(1);
    });
  });

  it("gives every candidate their own random part of the questions when the exam says so", () => {
    sittings(1, { question_subset: 3 }).then((orders) => {
      expect(orders).to.have.length(4);
      orders.forEach((o) => {
        const ids = o.split(" ");
        expect(ids, "questions in a paper").to.have.length(3);
        expect(new Set(ids).size, "distinct questions in a paper").to.eq(3);
      });
      // Three of eight: four candidates drawing the same set is a
      // one-in-a-hundred-thousand accident.
      const sorted = orders.map((o) => o.split(" ").sort().join(" "));
      expect(new Set(sorted).size, "distinct question sets").to.be.greaterThan(1);
    });
  });

  it("shows the candidate their own first question", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(8, { randomize_questions: 1 }).then((exam) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        cy.login(who);
        openExam();
        startExam();
        onQuestion(1);
        submissionId(who, schedule.name).then((sub) => {
          cy.sql(
            "SELECT q.question FROM answers a JOIN questions q ON q.id = a.question_id WHERE a.submission_id = $1 AND a.seq_no = 1",
            [sub]
          ).then((rows) => {
            cy.get("#question-text .question-text-content").should("have.text", rows[0].question);
          });
        });
      });
    });
  });
});
