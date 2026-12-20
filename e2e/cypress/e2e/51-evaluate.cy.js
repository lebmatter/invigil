// The evaluator's page at /evaluate: papers with typed answers wait there
// for a mark, are marked blind, and only then give the candidate a result.
import { uid, choice, typed } from "../support/commands";
import { person, people, typedExam, sitExam, submissionOf, sentAway } from "../support/ops";

// papers seeds a running schedule of a typed-answer exam (two questions of
// five marks, pass at 50%) with two evaluators and two candidates: a's
// paper goes to evaluator one, b's to evaluator two. Leaves the admin
// signed in.
function papers(examOver) {
  const s = {};
  cy.loginAdmin();
  return typedExam(2, 5, examOver)
    .then((made) => {
      s.exam = made.exam;
      s.questions = made.questions;
      return cy.seedSchedule(made.exam.name);
    })
    .then((schedule) => {
      s.schedule = schedule.name;
      return people("evaluator", 2, ["evaluator"]);
    })
    .then((evaluators) => {
      [s.one, s.two] = evaluators;
      return people("cand", 2);
    })
    .then((cands) => {
      [s.a, s.b] = cands;
      cy.setExaminers(s.schedule, [
        { examiner: s.one.email, can_proctor: 0, can_evaluate: 1 },
        { examiner: s.two.email, can_proctor: 0, can_evaluate: 1 },
      ]);
      cy.addCandidates(s.schedule, cands.map((c) => c.email));
      [
        [s.a, s.one],
        [s.b, s.two],
      ].forEach(([cand, evaluator]) => {
        submissionOf(s.schedule, cand.email).then((id) => {
          cand.submission = id;
          cy.api("admin.reassign_submission", { submission: id, evaluator: evaluator.email });
        });
      });
    })
    .then(() => s);
}

// written answers every question with a sentence that names it.
const written = (who) => (q) => `${who} answers: ${q.question.replace(/<[^>]+>/g, "")}`;

// openPaper opens the one paper in the evaluator's list.
function openPaper() {
  cy.get(".eval-sidebar-list .eval-exam-item").should("have.length", 1).click();
  cy.get("#question-nav-buttons .question-nav-btn").should("have.length.at.least", 1);
}

// mark gives the question on screen a mark and feedback and saves it.
function mark(value, feedback) {
  cy.get(".eval-card select.mark-select").select(value);
  if (feedback) cy.get(".eval-card textarea.feedback-input").clear().type(feedback);
  cy.get(".eval-card .eval-save-btn").click();
  cy.toast("Mark saved successfully");
}

describe("evaluate: the list", () => {
  it("tells an evaluator with nothing assigned that nothing is pending", () => {
    cy.loginAdmin();
    person("evaluator", ["evaluator"]).then((e) => {
      cy.login(e.email);
      cy.visit("/evaluate");
      cy.contains(".alert-status", "No evaluations pending");
      cy.contains(".alert-message-box", "no exam submissions assigned to you for evaluation");
      cy.get(".eval-sidebar").should("not.exist");

      cy.visit("/studio");
      cy.get(".tile.kind-evaluate").should("not.exist");
      cy.contains("#evaluation", "No papers waiting for you.");
    });
  });

  it("is closed to candidates", () => {
    cy.loginAdmin();
    person("cand").then((c) => {
      cy.login(c.email);
      sentAway("/evaluate");
      cy.api("evaluate.get_submission_details", { submission_id: "x" }, { raw: true }).its("status").should("eq", 403);
    });
  });

  it("lists only the submitted papers assigned to the evaluator, without naming the candidate", () => {
    papers().then((s) => {
      sitExam(s.schedule, s.a.email, written("a"));
      sitExam(s.schedule, s.b.email, written("b"));

      cy.login(s.one.email);
      cy.visit("/evaluate");
      cy.contains("h4", "Evaluate Exams");
      cy.get(".eval-sidebar-list .eval-exam-item").should("have.length", 1).within(() => {
        cy.contains(".exam-title", s.exam.title);
        cy.contains(".exam-candidate", /^Candidate 1$/);
        cy.contains(".eval-status-pill", "Submitted");
      });

      // Blind marking: neither the list nor an opened paper says whose it is.
      openPaper();
      cy.contains(".eval-answer-block", "a answers:");
      cy.get("body").should("not.contain", s.a.name).and("not.contain", s.a.email).and("not.contain", s.a.last);
      cy.get("body").should("not.contain", "b answers:");
      cy.api("evaluate.get_submission_details", { submission_id: s.a.submission }).then((m) => {
        expect(JSON.stringify(m)).not.to.include(s.a.email).and.not.to.include(s.a.last);
      });

      // The overview counts the paper.
      cy.visit("/studio");
      cy.contains("#evaluation .action-card", "Open evaluator").find(".count").should("have.text", "1");
      cy.contains(".tile.kind-evaluate", s.exam.title).within(() => {
        cy.contains(".badge", "Evaluation");
        cy.contains("1 submission pending evaluation.");
        cy.contains("a", "Open Evaluator").should("have.attr", "href", "/evaluate");
      });

      // Evaluator two has b's paper and cannot reach a's through the API.
      cy.login(s.two.email);
      cy.visit("/evaluate");
      openPaper();
      cy.contains(".eval-answer-block", "b answers:");
      cy.get("body").should("not.contain", "a answers:");
      cy.api("evaluate.get_submission_details", { submission_id: s.a.submission }, { raw: true }).its("status").should("eq", 403);
      cy.api("evaluate.finish_evaluation", { submission_id: s.a.submission }, { raw: true }).its("status").should("eq", 403);
    });
  });

  it("does not list a paper that is still being written", () => {
    papers().then((s) => {
      submissionOf(s.schedule, s.a.email).then((id) => {
        cy.login(s.a.email);
        cy.api("submission.start_exam", { exam_submission: id });
      });
      cy.login(s.one.email);
      cy.visit("/evaluate");
      cy.contains(".alert-status", "No evaluations pending");
      cy.api("evaluate.get_submission_details", { submission_id: s.a.submission }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.include("has not been submitted");
      });
    });
  });
});

describe("evaluate: marking", () => {
  it("marks each answer, finishes the evaluation and gives the candidate a pass", () => {
    papers().then((s) => {
      sitExam(s.schedule, s.a.email, written("a"));

      // Until it is marked the candidate has no score.
      cy.visit(`/exam/${s.a.submission}`);
      cy.contains("Evaluation pending in your exam");
      cy.get(".score-ring").should("not.exist");

      cy.login(s.one.email);
      cy.visit("/evaluate");
      openPaper();

      // Two questions wait; the paper cannot be finished yet.
      cy.get("#question-nav-buttons .question-nav-btn").should("have.length", 2).and("have.class", "q-pending");
      cy.get("#finish-evaluation-btn").should("not.be.visible");

      // Question 1: the answer is shown as written, with the mark out of five.
      cy.contains(".eval-card-header", "Question 1");
      cy.get(".eval-card .eval-score-display").invoke("text").should("match", /^0\s*\/\s*5$/);
      cy.get(".eval-card .eval-question-text").invoke("text").should("be.oneOf", s.questions);
      cy.contains(".eval-card .eval-answer-block", "a answers:");
      cy.contains(".eval-card .eval-save-btn", "Save Score");
      mark("3.5", "Mostly right, misses the second part.");
      cy.get("#question-nav-buttons .question-nav-btn").eq(0).should("have.class", "q-done");
      cy.contains(".eval-card .info-done", "This answer has been evaluated").should("be.visible");
      cy.contains(".eval-card .eval-save-btn", "Update Score");
      cy.get("#finish-evaluation-btn").should("not.be.visible");

      // Question 2.
      cy.get("#question-nav-buttons .question-nav-btn").eq(1).click();
      cy.contains(".eval-card-header", "Question 2");
      cy.get(".eval-card textarea.feedback-input").should("have.value", "");
      mark("4.0", "Good.");
      cy.get("#question-nav-buttons .question-nav-btn.q-done").should("have.length", 2);

      // Going back shows what was saved.
      cy.get("#question-nav-buttons .question-nav-btn").eq(0).click();
      cy.get(".eval-card select.mark-select").should("have.value", "3.5");
      cy.get(".eval-card textarea.feedback-input").should("have.value", "Mostly right, misses the second part.");

      // Finish: the paper leaves the list.
      cy.get("#finish-evaluation-btn").should("be.visible").click();
      cy.toast("Evaluation marked as finished");
      cy.contains(".alert-status", "No evaluations pending");

      cy.sql("SELECT total_marks, result_status, evaluation_status FROM submissions WHERE id = $1", [s.a.submission]).should("deep.equal", [
        { total_marks: 7.5, result_status: "Passed", evaluation_status: "Finished" },
      ]);
      cy.sql(
        `SELECT a.mark, a.evaluator_response, a.evaluation_status, u.email AS evaluator
         FROM answers a JOIN users u ON u.id = a.evaluator_id WHERE a.submission_id = $1 ORDER BY a.seq_no`,
        [s.a.submission]
      ).should("deep.equal", [
        { mark: 3.5, evaluator_response: "Mostly right, misses the second part.", evaluation_status: "Done", evaluator: s.one.email },
        { mark: 4, evaluator_response: "Good.", evaluation_status: "Done", evaluator: s.one.email },
      ]);

      // The candidate now sees the score and that they passed.
      cy.login(s.a.email);
      cy.visit(`/exam/${s.a.submission}`);
      cy.get(".score-ring.ring-passed .score-value").should("have.text", "7.5");
      cy.contains(".status-pill.status-passed", "Passed");
    });
  });

  it("fails a candidate whose marks stay under the pass mark", () => {
    papers().then((s) => {
      sitExam(s.schedule, s.a.email, written("a"));
      cy.login(s.one.email);
      cy.visit("/evaluate");
      openPaper();
      mark("2.0", "Too thin.");
      cy.get("#question-nav-buttons .question-nav-btn").eq(1).click();
      cy.contains(".eval-card-header", "Question 2");
      mark("0.5");
      cy.get("#finish-evaluation-btn").should("be.visible").click();
      cy.toast("Evaluation marked as finished");

      cy.login(s.a.email);
      cy.visit(`/exam/${s.a.submission}`);
      cy.get(".score-ring.ring-failed .score-value").should("have.text", "2.5");
      cy.contains(".status-pill.status-failed", "Failed");
    });
  });

  it("offers marks up to the question's mark and refuses anything else", () => {
    papers().then((s) => {
      sitExam(s.schedule, s.a.email, written("a"));
      cy.login(s.one.email);
      cy.visit("/evaluate");
      openPaper();

      // The page offers 0 to 5 in halves and nothing above.
      cy.contains(".eval-card .eval-form-label", "Mark (max: 5)");
      cy.get(".eval-card select.mark-select option").then(($o) => {
        expect([...$o].map((o) => o.value)).to.deep.equal(["0.0", "0.5", "1.0", "1.5", "2.0", "2.5", "3.0", "3.5", "4.0", "4.5", "5.0"]);
      });

      // The server holds the same line whatever a script sends.
      cy.api("evaluate.get_submission_details", { submission_id: s.a.submission }).then((m) => {
        const q = m.answers[0].exam_question;
        const save = (marks) => cy.api("evaluate.save_marks", { submission_id: s.a.submission, question_id: q, marks, feedback: "" }, { raw: true });
        save("5.5").then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.include("Marks must be between 0 and 5");
        });
        save("-1").its("status").should("eq", 400);
        save("lots").then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.include("Marks must be a valid number");
        });
        save("").then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.include("Marks are required");
        });
        cy.api(
          "evaluate.save_marks",
          { submission_id: s.a.submission, question_id: "no-such-question", marks: "1", feedback: "" },
          { raw: true }
        )
          .its("status")
          .should("eq", 400);
      });

      // A paper with answers still to mark cannot be finished.
      cy.api("evaluate.finish_evaluation", { submission_id: s.a.submission }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.include("All questions must be evaluated");
      });
      cy.sql("SELECT COUNT(*)::int AS n FROM answers WHERE submission_id = $1 AND evaluation_status = 'Pending' AND mark = 0", [
        s.a.submission,
      ])
        .its("0.n")
        .should("eq", 2);
      cy.sql("SELECT evaluation_status FROM submissions WHERE id = $1", [s.a.submission]).its("0.evaluation_status").should("eq", "Pending");
    });
  });

  it("asks before throwing away an unsaved mark", () => {
    papers().then((s) => {
      sitExam(s.schedule, s.a.email, written("a"));
      cy.login(s.one.email);
      cy.visit("/evaluate");
      openPaper();
      cy.contains(".eval-card-header", "Question 1");
      cy.get(".eval-card select.mark-select").select("2.0");

      // "Cancel" keeps the evaluator on the question with the mark chosen.
      let answer = false;
      const asked = cy.stub().as("asked");
      cy.on("window:confirm", (text) => {
        asked(text);
        return answer;
      });
      cy.get("#question-nav-buttons .question-nav-btn").eq(1).click();
      cy.get("@asked").should("have.been.calledWith", "You have unsaved changes. Do you want to continue without saving?");
      cy.contains(".eval-card-header", "Question 1");
      cy.get(".eval-card select.mark-select").should("have.value", "2.0");

      // "OK" moves on; nothing was saved.
      cy.then(() => {
        answer = true;
      });
      cy.get("#question-nav-buttons .question-nav-btn").eq(1).click();
      cy.contains(".eval-card-header", "Question 2");
      cy.sql("SELECT COUNT(*)::int AS n FROM answers WHERE submission_id = $1 AND evaluation_status = 'Done'", [s.a.submission])
        .its("0.n")
        .should("eq", 0);
    });
  });

  it("leaves the choice questions of a mixed exam to the system", () => {
    const s = {};
    const category = uid("Cat");
    cy.loginAdmin();
    cy.seedCategory(category);
    cy.seedQuestions([choice(category, `${category} pick one`, 2), typed(category, `${category} explain`, "because", 2)]);
    cy.seedExam({
      question_type: "Mixed",
      select_questions: [{ question_category: category, no_of_questions: 2, mark_per_question: 2 }],
    })
      .then((exam) => {
        s.exam = exam;
        return cy.seedSchedule(exam.name);
      })
      .then((schedule) => {
        s.schedule = schedule.name;
        return person("evaluator", ["evaluator"]);
      })
      .then((e) => {
        s.one = e;
        return person("cand");
      })
      .then((c) => {
        s.a = c;
        cy.setExaminers(s.schedule, [{ examiner: s.one.email, can_proctor: 0, can_evaluate: 1 }]);
        cy.addCandidates(s.schedule, [c.email]);
        // The right option, and an essay.
        sitExam(s.schedule, c.email, (q) => (q.type === "Choices" ? "1" : "Because of gravity.")).then((id) => {
          s.a.submission = id;
        });
      });

    cy.then(() => {
      // The choice question is already worth its two marks; the result waits.
      cy.sql("SELECT total_marks, result_status, evaluation_status FROM submissions WHERE id = $1", [s.a.submission]).should("deep.equal", [
        { total_marks: 2, result_status: "Passed", evaluation_status: "Pending" },
      ]);

      cy.login(s.one.email);
      cy.visit("/evaluate");
      openPaper();
      // One button is the choice question: marked by the system, not openable.
      cy.get("#question-nav-buttons .question-nav-btn").should("have.length", 2);
      cy.get("#question-nav-buttons .question-nav-btn.q-choices").should("have.length", 1).and("be.disabled").and("have.class", "q-auto");
      cy.get("#question-nav-buttons .question-nav-btn.q-pending").should("have.length", 1).click();

      cy.contains(".eval-card .eval-question-text", `${category} explain`);
      cy.contains(".eval-card .eval-answer-block", "Because of gravity.");
      mark("1.5", "Say why.");
      cy.get("#finish-evaluation-btn").should("be.visible").click();
      cy.toast("Evaluation marked as finished");

      cy.sql("SELECT total_marks, result_status, evaluation_status FROM submissions WHERE id = $1", [s.a.submission]).should("deep.equal", [
        { total_marks: 3.5, result_status: "Passed", evaluation_status: "Finished" },
      ]);
      // An evaluator cannot overrule the system's mark on a choice question.
      cy.sql(
        "SELECT a.question_id FROM answers a JOIN questions q ON q.id = a.question_id WHERE a.submission_id = $1 AND q.type = 'Choices'",
        [s.a.submission]
      ).then((rows) => {
        cy.api("evaluate.save_marks", { submission_id: s.a.submission, question_id: rows[0].question_id, marks: "0", feedback: "" }, { raw: true }).then(
          (res) => {
            expect(res.status).to.eq(400);
            expect(res.body.message).to.include("not open for evaluation");
          }
        );
      });
    });
  });
});
