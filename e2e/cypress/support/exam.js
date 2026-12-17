// Helpers for the candidate specs (4x-*.cy.js): papers with a known
// question order, candidates, attempts made through the submission API, and
// the handful of things the exam page needs from a real browser window that
// a test runner cannot give it (fullscreen).
import { uid, email, choice, typed } from "./commands";

// ---- questions and papers ----------------------------------------------------

// multi builds a choice question with two correct options (the first two).
export function multi(category, text, mark) {
  const q = choice(category, text, mark);
  q.options = [
    { text: `${text} - right 1`, is_correct: true, explanation: "" },
    { text: `${text} - right 2`, is_correct: true, explanation: "" },
    { text: `${text} - wrong A`, is_correct: false, explanation: "" },
    { text: `${text} - wrong B`, is_correct: false, explanation: "" },
  ];
  return q;
}

// seedPaper creates an exam whose questions come in the order given. Each
// entry is "choice", "multi" or "typed", or {kind, mark, extra} where
// `extra` is merged into the question (help text and so on). Every question
// gets a category of its own: the exam draws its questions category by
// category, so that fixes the order. Yields {exam, questions: [{text, kind,
// category}]}. Call it signed in as an admin.
export function seedPaper(kinds, over) {
  const tag = uid("Q");
  const qs = kinds.map((k, i) => {
    const spec = typeof k === "string" ? { kind: k } : k;
    return Object.assign({ mark: 1 }, spec, { text: `${tag} question ${i + 1}`, category: `${tag}-cat-${i + 1}` });
  });
  qs.forEach((q) => cy.seedCategory(q.category));
  cy.seedQuestions(
    qs.map((q) => {
      let built;
      if (q.kind === "typed") built = typed(q.category, q.text, "forty-two", q.mark);
      else if (q.kind === "multi") built = multi(q.category, q.text, q.mark);
      else built = choice(q.category, q.text, q.mark);
      return Object.assign(built, q.extra || {});
    })
  );
  const allChoices = qs.every((q) => q.kind !== "typed");
  const allTyped = qs.every((q) => q.kind === "typed");
  return cy
    .seedExam(
      Object.assign(
        {
          question_type: allChoices ? "Choices" : allTyped ? "User Input" : "Mixed",
          select_questions: qs.map((q) => ({ question_category: q.category, no_of_questions: 1, mark_per_question: q.mark })),
        },
        over || {}
      )
    )
    .then((exam) => ({ exam, questions: qs }));
}

// seedChoiceExam creates an exam of `n` one-mark choice questions drawn from
// one category (so their order is not fixed). Yields the exam.
export function seedChoiceExam(n, over) {
  const category = uid("Cat");
  cy.seedCategory(category);
  const questions = [];
  for (let i = 1; i <= n; i++) questions.push(choice(category, `${category} question ${i}`));
  cy.seedQuestions(questions);
  return cy.seedExam(
    Object.assign({ select_questions: [{ question_category: category, no_of_questions: n, mark_per_question: 1 }] }, over || {})
  );
}

// ---- candidates and attempts ---------------------------------------------------

// newCandidate creates a candidate and returns the email at once (the
// creation is queued like any other command). Call it signed in as an admin.
export function newCandidate(first, last) {
  const who = email("cand");
  cy.ensureUser({ email: who, first_name: first || "Casey", last_name: last || "Candidate" });
  return who;
}

// submissionId yields the id of a candidate's registration on a schedule.
export function submissionId(candidate, schedule) {
  return cy
    .sql("SELECT s.id FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE u.email = $1 AND s.schedule_id = $2", [
      candidate,
      schedule,
    ])
    .then((rows) => {
      expect(rows, `registration of ${candidate} on ${schedule}`).to.have.length(1);
      return rows[0].id;
    });
}

// answerByApi answers question `n` of a paper as the signed-in candidate:
// correctly or not for a choice question, with `text` for a typed one.
export function answerByApi(submission, n, correct, text) {
  return cy.api("submission.get_question", { exam_submission: submission, qsno: n }).then((q) => {
    let answer = text || "an answer typed by the candidate";
    if (q.type === "Choices") {
      const right = [];
      const wrong = [];
      [1, 2, 3, 4].forEach((i) => {
        const opt = q["option_" + i];
        if (!opt) return;
        (/ - right/.test(opt) ? right : wrong).push(String(i));
      });
      answer = correct ? right.join(",") : wrong[0];
    }
    return cy.api("submission.submit_question_response", {
      exam_submission: submission,
      qs_name: q.name,
      qs_no: n,
      answer,
      markdflater: 0,
    });
  });
}

// sit takes an exam through the submission API as `candidate`: starts it,
// answers the first `right` questions correctly and the rest wrongly, and
// submits it (unless {end: false}). Leaves the browser signed in as the
// candidate and yields the submission id.
export function sit(candidate, schedule, right, opts) {
  opts = opts || {};
  cy.login(candidate);
  return submissionId(candidate, schedule).then((id) => {
    cy.api("submission.start_exam", { exam_submission: id });
    cy.api("submission.exam_overview", { exam_submission: id }).then((o) => {
      for (let n = 1; n <= o.total_questions; n++) answerByApi(id, n, n <= right);
    });
    if (opts.end !== false) cy.api("submission.end_exam", { exam_submission: id });
    return cy.wrap(id, { log: false });
  });
}

// ---- the exam page -----------------------------------------------------------------

// fakeFullscreen stands in for the browser's fullscreen, for every page
// loaded in the rest of the test. The exam page insists on fullscreen and a
// test's click is not a user gesture, so a real request would be refused.
// win.__setFullscreen(false) is the candidate pressing Escape.
export function fakeFullscreen() {
  cy.on("window:before:load", (win) => {
    let el = null;
    const changed = () => win.document.dispatchEvent(new win.Event("fullscreenchange"));
    Object.defineProperty(win.document, "fullscreenElement", { configurable: true, get: () => el });
    win.Element.prototype.requestFullscreen = function () {
      el = this;
      changed();
      return win.Promise.resolve();
    };
    win.document.exitFullscreen = function () {
      el = null;
      changed();
      return win.Promise.resolve();
    };
    win.__setFullscreen = (on) => {
      el = on ? win.document.documentElement : null;
      changed();
    };
  });
}

// openExam opens /exam the way a candidate's browser would.
export function openExam() {
  fakeFullscreen();
  cy.visit("/exam");
}

// enterFullscreen answers the "Fullscreen Required" overlay that covers a
// started exam after every page load.
export function enterFullscreen() {
  cy.get("#fullscreenEnterBtn").click();
  cy.get("#fullscreenOverlay").should("not.be.visible");
}

// startExam presses Start on the instructions screen and waits for the
// first question. Training exams have no fullscreen: pass {fullscreen: false}.
export function startExam(opts) {
  cy.get("#quiz-btn").click();
  if (!opts || opts.fullscreen !== false) enterFullscreen();
}

// onQuestion waits for question `n` to be on screen.
export function onQuestion(n) {
  return cy.contains("#question-number .question-number-text", new RegExp(`^Question ${n}$`));
}

// option yields the input of the option whose text contains `text`.
export function option(text) {
  return cy.contains("#choices .option-item", text).find("input.option");
}

// answered asserts the saved answer of question `n` in the database.
export function savedAnswer(submission, n) {
  return cy
    .sql("SELECT answer, marked_for_later, is_correct, evaluation_status FROM answers WHERE submission_id = $1 AND seq_no = $2", [
      submission,
      n,
    ])
    .then((rows) => rows[0]);
}

// until polls `fn` (which yields a value) until `ok(value)` is true, for at
// most `tries` half-seconds. For waiting on something the server does on
// its own clock, where there is no page to assert on.
export function until(fn, ok, tries, what) {
  return fn().then((v) => {
    if (ok(v)) return v;
    if (tries <= 0) throw new Error("gave up waiting for " + (what || "a condition"));
    return cy.wait(500, { log: false }).then(() => until(fn, ok, tries - 1, what));
  });
}

// seedSitting sets up one candidate about to take an exam: a paper (see
// seedPaper), a schedule open now, the candidate registered and signed in.
// Yields {who, exam, questions, schedule, sub} where `sub` is the
// submission id.
export function seedSitting(kinds, over, scheduleOver) {
  cy.loginAdmin();
  const who = newCandidate();
  return seedPaper(kinds, over).then(({ exam, questions }) =>
    cy.seedSchedule(exam.name, scheduleOver).then((schedule) => {
      cy.addCandidates(schedule.name, [who]);
      cy.login(who);
      return submissionId(who, schedule.name).then((sub) => ({ who, exam, questions, schedule, sub }));
    })
  );
}
