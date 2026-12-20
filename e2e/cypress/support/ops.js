// Helpers for the specs about running and closing out exams (5x-*.cy.js):
// people, papers and finished attempts, made through the API so the browser
// is kept for the page under test.
//
// Every helper that signs in as someone else leaves that person signed in;
// call cy.loginAdmin() (or cy.login) again before the next step.
import { uid, email, choice, typed } from "./commands";

// person creates a user and yields {email, name}. Names are unique, so a
// test can find the person on a page by name.
export function person(prefix, roles) {
  const who = { email: email(prefix), first: prefix.charAt(0).toUpperCase() + prefix.slice(1), last: uid("P") };
  who.name = `${who.first} ${who.last}`;
  return cy
    .ensureUser({ email: who.email, first_name: who.first, last_name: who.last, roles: roles || ["candidate"] })
    .then(() => who);
}

// people creates several users of one kind and yields them in order.
export function people(prefix, count, roles) {
  const out = [];
  let chain = cy.wrap(null, { log: false });
  for (let i = 0; i < count; i += 1) {
    chain = chain.then(() => person(prefix, roles)).then((p) => {
      out.push(p);
    });
  }
  return chain.then(() => out);
}

// choiceExam seeds a category with `count` one-mark choice questions and
// an exam that uses all of them. Yields {exam, category, questions: [text]}.
export function choiceExam(count, over) {
  const category = uid("Cat");
  const questions = [];
  for (let i = 1; i <= count; i += 1) questions.push(`${category} question ${i}`);
  return cy
    .seedCategory(category)
    .then(() => cy.seedQuestions(questions.map((q) => choice(category, q, 1))))
    .then(() =>
      cy.seedExam(
        Object.assign(
          { select_questions: [{ question_category: category, no_of_questions: count, mark_per_question: 1 }] },
          over || {}
        )
      )
    )
    .then((exam) => ({ exam, category, questions }));
}

// typedExam seeds an exam of typed-answer questions, each worth `mark`.
export function typedExam(count, mark, over) {
  const category = uid("Cat");
  const questions = [];
  for (let i = 1; i <= count; i += 1) questions.push(`${category} essay ${i}`);
  return cy
    .seedCategory(category)
    .then(() => cy.seedQuestions(questions.map((q) => typed(category, q, "accepted answer", mark))))
    .then(() =>
      cy.seedExam(
        Object.assign(
          {
            question_type: "User Input",
            select_questions: [{ question_category: category, no_of_questions: count, mark_per_question: mark }],
          },
          over || {}
        )
      )
    )
    .then((exam) => ({ exam, category, questions }));
}

// submissionOf yields the id of a candidate's submission in a schedule.
export function submissionOf(schedule, candidateEmail) {
  return cy
    .sql(
      `SELECT sub.id FROM submissions sub JOIN users u ON u.id = sub.candidate_id
       WHERE sub.schedule_id = $1 AND u.email = $2`,
      [schedule, candidateEmail]
    )
    .then((rows) => {
      expect(rows, `submission of ${candidateEmail} in ${schedule}`).to.have.length(1);
      return rows[0].id;
    });
}

// startExam signs in as the candidate and starts their paper. Yields the
// submission id.
export function startExam(schedule, candidateEmail) {
  return submissionOf(schedule, candidateEmail).then((id) => {
    cy.login(candidateEmail);
    return cy.api("submission.start_exam", { exam_submission: id }).then(() => id);
  });
}

// answerPaper answers the questions of a started paper, signed in as the
// candidate. `answer(question)` gets {name, type, question, qs_no} and
// returns the answer ("1" is the right option of a seeded choice question)
// or null to leave the question alone.
export function answerPaper(id, answer) {
  const step = (n) =>
    cy.api("submission.get_question", { exam_submission: id, qsno: n }, { raw: true }).then((res) => {
      if (res.status !== 200) return; // past the last question
      const q = res.body.message;
      const a = answer(q);
      const next = () => step(n + 1);
      if (a === null || a === undefined) return next();
      return cy
        .api("submission.submit_question_response", { exam_submission: id, qs_name: q.name, qs_no: q.qs_no, answer: a })
        .then(next);
    });
  return step(1);
}

// sitExam takes a candidate through a whole paper: start, answer, submit.
// Yields the submission id.
export function sitExam(schedule, candidateEmail, answer) {
  return startExam(schedule, candidateEmail).then((id) =>
    answerPaper(id, answer || (() => "1"))
      .then(() => cy.api("submission.end_exam", { exam_submission: id }))
      .then(() => id)
  );
}

// warn posts a warning from the candidate's own browser, as the exam page
// does (signed in as the candidate).
export function warn(id, warningType, message) {
  return cy.api("submission.post_exam_message", {
    exam_submission: id,
    message: message || `warning: ${warningType}`,
    type_of_message: "Warning",
    warning_type: warningType,
  });
}

// csv fetches a CSV download as whoever is signed in and yields its rows
// (the exports here have no quoted commas or line breaks in the cells the
// tests read; quotes around a cell are removed).
export function csv(url) {
  return cy.request(url).then((res) => {
    expect(res.headers["content-type"]).to.include("text/csv");
    return res.body
      .trim()
      .split(/\r?\n/)
      .map((line) => line.split(",").map((cell) => cell.replace(/^"|"$/g, "")));
  });
}

// pageStatus asserts that a page answers `status` to whoever is signed in.
export function pageStatus(url, status) {
  return cy.request({ url, failOnStatusCode: false, followRedirect: false }).its("status").should("eq", status);
}

// sentAway asserts that a page is not for whoever is signed in: pages
// guarded by a role send everyone else to /dashboard (which sends them on
// to My exams or the studio).
export function sentAway(url) {
  return cy.request({ url, failOnStatusCode: false, followRedirect: false }).then((res) => {
    expect(res.status, `${url} status`).to.eq(302);
    expect(res.headers.location, `${url} redirect`).to.eq("/dashboard");
  });
}
