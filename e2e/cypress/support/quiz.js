// Helpers for the quick-quiz specs (35-, 36-, 37-*.cy.js).
import { uid, PASSWORD } from "./commands";

// qq builds a quiz question with four options, "<text> - A" to "- D";
// `correct` is the number of the right one (1 by default).
export function qq(text, correct) {
  correct = correct || 1;
  const q = { question: text, question_image: "" };
  ["A", "B", "C", "D"].forEach((letter, i) => {
    q["option_" + (i + 1)] = `${text} - ${letter}`;
    q["is_correct_" + (i + 1)] = i + 1 === correct ? 1 : 0;
  });
  return q;
}

// seedQuiz creates a quiz as whoever is signed in (staff) and yields its
// data with `name` and `short_uuid`. By default: a published Simple quiz of
// two questions behind the PIN 4321 that tells the right answer after each
// question. `over` overrides any field.
export function seedQuiz(over) {
  const data = Object.assign(
    {
      title: uid("Quiz"),
      quiz_mode: "Simple",
      status: "Published",
      access_type: "PIN",
      pin_code: "4321",
      theme: "Default",
      marks_per_question: 1,
      timer_enabled: 0,
      timer_seconds: 30,
      randomize_questions: 0,
      show_correct_after_answer: 1,
      allow_multiple_attempts: 0,
      show_leaderboard: 0,
      description: "",
      questions: [qq("First question", 1), qq("Second question", 2)],
    },
    over || {}
  );
  return cy.api("quizstudio.save_quiz", { data }).then((r) => Object.assign({}, data, { name: r.name, short_uuid: r.short_uuid }));
}

// quizRow reads a quiz from the database by its title.
export function quizRow(title) {
  return cy.sql("SELECT * FROM quizzes WHERE title = $1", [title]).then((rows) => {
    expect(rows, `quizzes titled ${title}`).to.have.length(1);
    return rows[0];
  });
}

// submissionRows reads a quiz's papers, oldest first.
export function submissionRows(quizName) {
  return cy.sql("SELECT * FROM quiz_submissions WHERE quiz_id = $1 ORDER BY id", [quizName]);
}

// ---- a second visitor --------------------------------------------------------
//
// A hosted quiz needs two people at once and a test has one browser. The
// second one talks to the API directly, as cy.request, under the site's
// other name on this machine ("localhost" for 127.0.0.1): cookies belong to
// a host name, so this visitor has a session of its own, or none (a guest),
// whatever the browser is signed in as.

function otherBase() {
  return Cypress.config("baseUrl").replace("127.0.0.1", "localhost");
}

function otherCsrf() {
  return cy.getCookie("invigil_csrf", { domain: "localhost" }).then((c) => {
    if (c) return c.value;
    return cy
      .request(otherBase() + "/login")
      .then(() => cy.getCookie("invigil_csrf", { domain: "localhost" }))
      .then((c2) => c2.value);
  });
}

// other is cy.api for the second visitor: a guest until otherLogin.
export function other(method, args, opts) {
  opts = opts || {};
  return otherCsrf().then((token) =>
    cy
      .request({
        method: "POST",
        url: otherBase() + "/api/" + method.replace(/\./g, "/"),
        body: args || {},
        headers: { "X-CSRF-Token": token },
        failOnStatusCode: !opts.raw,
      })
      .then((res) => (opts.raw ? res : res.body.message))
  );
}

// otherLogin signs the second visitor in. Call it after cy.login: restoring
// the browser's session clears every cookie, the second visitor's too.
export function otherLogin(userEmail, password) {
  return other("auth.login", { email: userEmail, password: password || PASSWORD }).then((m) => {
    expect(m.redirect, "login redirect").to.be.a("string");
  });
}

// me is cy.api under a name that reads well beside `other`.
export function me(method, args, opts) {
  return cy.api(method, args, opts);
}

// ---- playing through the API ---------------------------------------------------
// `api` is `me` (the browser's visitor) or `other`.

// join takes a place in a quiz and yields the reply ({submission_id, ...}).
export function join(api, quiz, name, pin) {
  return api("quiz.join_quiz", { short_uuid: quiz.short_uuid, participant_name: name, pin: pin === undefined ? quiz.pin_code : pin });
}

// answer gives one answer and yields the reply.
export function answer(api, token, idx, option) {
  return api("quiz.submit_answer", { submission_id: token, question_idx: idx, selected_option: option, time_taken_ms: 700 });
}

// playThrough joins a Simple quiz, answers each question with the option
// given for it and finishes. Yields the participant's token.
export function playThrough(api, quiz, name, options) {
  return join(api, quiz, name).then((joined) => {
    options.forEach((option, idx) => answer(api, joined.submission_id, idx, option));
    return api("quiz.finish_quiz", { submission_id: joined.submission_id }).then(() => joined.submission_id);
  });
}
