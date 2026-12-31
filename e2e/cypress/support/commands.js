// Commands shared by every spec.
//
// Signing in:      cy.login(email), cy.loginAdmin(), cy.logout()
// The site's API:  cy.api("studio.save_exam", {data}) -> the reply's message
// Control API:     cy.sql(query, args), cy.mail(to), cy.mailLink(to, /set-password/)
// Test data:       cy.ensureUser({...}) and the seed* commands (as an admin)
// Page helpers:    cy.toast(text), cy.confirmDialog("Yes"), cy.dialog("#id")

// Every test user gets this password.
export const PASSWORD = "e2e-password-1";

// uid makes names that do not collide between tests or between runs
// against a server that was kept running.
let seq = 0;
export function uid(prefix) {
  seq += 1;
  return `${prefix || "e2e"}-${Date.now().toString(36)}${seq}`;
}

// email builds an address for a test user.
export function email(prefix) {
  return `${uid(prefix || "user")}@e2e.test`;
}

const control = () => Cypress.expose("controlUrl");

// ---- session ---------------------------------------------------------------

// csrf yields the CSRF token, fetching a page first when there is none yet.
Cypress.Commands.add("csrf", () => {
  return cy.getCookie("invigil_csrf").then((c) => {
    if (c) return c.value;
    return cy
      .request("/login")
      .then(() => cy.getCookie("invigil_csrf"))
      .then((c2) => c2.value);
  });
});

// api calls POST /api/<group>/<function> as whoever is signed in and yields
// the reply's `message`. With {raw: true} it yields the whole response and
// does not fail on an error status.
Cypress.Commands.add("api", (method, args, opts) => {
  opts = opts || {};
  return cy.csrf().then((token) =>
    cy
      .request({
        method: "POST",
        url: "/api/" + method.replace(/\./g, "/"),
        body: args || {},
        headers: { "X-CSRF-Token": token },
        failOnStatusCode: !opts.raw,
      })
      .then((res) => (opts.raw ? res : res.body.message))
  );
});

// login signs in through the API and keeps the session for later tests.
Cypress.Commands.add("login", (userEmail, password) => {
  password = password || PASSWORD;
  cy.session(
    [userEmail, password],
    () => {
      cy.api("auth.login", { email: userEmail, password }).then((m) => {
        expect(m.redirect, "login redirect").to.be.a("string");
      });
    },
    { cacheAcrossSpecs: true }
  );
});

Cypress.Commands.add("loginAdmin", () => {
  cy.login(Cypress.expose("adminEmail"), Cypress.expose("adminPassword"));
});

// logout ends whatever session the browser has, without touching the
// sessions cy.login keeps for other tests.
Cypress.Commands.add("logout", () => {
  // Leave the page first: one that is still polling or reloading a list
  // would otherwise run into the missing session and raise an error.
  cy.window({ log: false }).then((win) => {
    win.location.href = "about:blank";
  });
  cy.clearAllCookies();
});

// ---- control API -----------------------------------------------------------

// sql runs a statement on the test database and yields its rows.
Cypress.Commands.add("sql", (query, args) => {
  return cy.request("POST", control() + "/sql", { query, args: args || [] }).then((res) => res.body.rows);
});

// setPassword gives a user a password without the emailed link.
Cypress.Commands.add("setPassword", (userEmail, password) => {
  return cy.request("POST", control() + "/password", { email: userEmail, password: password || PASSWORD });
});

// mail yields the emails queued for an address, newest first:
// [{subject, body, links: [...]}].
Cypress.Commands.add("mail", (to) => {
  return cy.request(control() + "/mail?to=" + encodeURIComponent(to)).then((res) => res.body.mails);
});

// certMail yields only the certificate emails queued for an address: a
// candidate also gets one when they are registered.
Cypress.Commands.add("certMail", (to) => {
  return cy.mail(to).then((mails) => mails.filter((m) => m.links.some((l) => l.includes("/certificate/"))));
});

// mailLink yields the first link matching `pattern` in the newest mail to
// an address that has one, waiting for the mail to be queued.
Cypress.Commands.add("mailLink", (to, pattern) => {
  const find = (tries) =>
    cy.mail(to).then((mails) => {
      for (const m of mails) {
        const hit = (m.links || []).find((l) => pattern.test(l));
        if (hit) return hit.replace(/&amp;/g, "&");
      }
      if (tries <= 0) throw new Error(`no mail to ${to} with a link matching ${pattern}`);
      return cy.wait(300).then(() => find(tries - 1));
    });
  return find(15);
});

// ---- test data (call these signed in as an admin) -----------------------------

// ensureUser creates a user with the standard password and yields the
// account. Roles default to ["candidate"].
Cypress.Commands.add("ensureUser", (u) => {
  const body = {
    email: u.email,
    first_name: u.first_name || "Test",
    last_name: u.last_name || "User",
    roles: u.roles || ["candidate"],
    send_invite: 0,
  };
  return cy.api("admin.create_user", body).then((created) => {
    return cy.setPassword(u.email, u.password).then(() => created);
  });
});

// seedCategory makes a question category, optionally in a team.
Cypress.Commands.add("seedCategory", (title, team) => {
  const args = { title };
  if (team !== undefined) args.team = team;
  return cy.api("studio.create_category", args);
});

// choice builds a multiple-choice question whose first option is correct.
export function choice(category, text, mark) {
  return {
    question: text,
    category,
    type: "Choices",
    mark: mark || 1,
    difficulty: "Simple",
    options: [
      { text: `${text} - right`, is_correct: true, explanation: "This is the right one." },
      { text: `${text} - wrong A`, is_correct: false, explanation: "Not this." },
      { text: `${text} - wrong B`, is_correct: false, explanation: "Not this." },
      { text: `${text} - wrong C`, is_correct: false, explanation: "Not this." },
    ],
  };
}

// typed builds a typed-answer question; `answer` is the accepted answer.
export function typed(category, text, answer, mark) {
  return { question: text, category, type: "User Input", mark: mark || 1, difficulty: "Simple", possible_answers: [answer] };
}

// seedQuestions saves questions to the bank and fails if any is refused.
Cypress.Commands.add("seedQuestions", (questions) => {
  return cy.api("studio.save_questions", { questions }).then((res) => {
    expect(res.failed || [], "questions refused").to.have.length(0);
    return res;
  });
});

// seedExam creates an exam and yields it ({name, title, ...}). `over`
// overrides any field; select_questions is [{question_category,
// no_of_questions, mark_per_question}].
Cypress.Commands.add("seedExam", (over) => {
  const data = Object.assign(
    {
      title: uid("Exam"),
      exam_mode: "Exam",
      duration: 30,
      pass_percentage: 50,
      question_type: "Choices",
      description: "<p>An end-to-end test exam.</p>",
      instructions: "<p>Answer every question.</p>",
      randomize_questions: 0,
      show_result: "After Exam Submission",
      enable_video_proctoring: 0,
      enable_screen_recording: 0,
      enable_chat: 0,
      enable_calculator: 0,
      disable_copy_paste: 0,
      max_warning_count: 5,
      select_questions: [],
    },
    over || {}
  );
  return cy.api("studio.save_exam", { data });
});

// iso gives the time `minutes` from now (negative for the past) in the
// form the API takes.
export function iso(minutes) {
  return new Date(Date.now() + minutes * 60000).toISOString();
}

// seedSchedule creates a schedule and yields it ({name, ...}). By default
// it started a minute ago, so it is open now.
Cypress.Commands.add("seedSchedule", (exam, over) => {
  const data = Object.assign(
    { exam, schedule_name: uid("Schedule"), start_date_time: iso(-1), schedule_type: "Fixed", badge: "" },
    over || {}
  );
  return cy.api("studio.save_schedule", { data });
});

// addCandidates registers existing users for a schedule.
Cypress.Commands.add("addCandidates", (schedule, emails) => {
  return cy.api("studio.add_candidates_to_schedule", { schedule_name: schedule, emails });
});

// setExaminers names a schedule's examiners:
// [{examiner: email, can_proctor: 1, can_evaluate: 1}].
Cypress.Commands.add("setExaminers", (schedule, examiners) => {
  return cy.api("studio.set_schedule_examiners", { schedule, examiners });
});

// shiftSchedule moves a schedule in time, e.g. -180 minutes to make one
// that is open now a completed one. The server works every status out from
// the clock, so this is how a test lets time pass.
Cypress.Commands.add("shiftSchedule", (schedule, minutes) => {
  return cy.sql(`UPDATE schedules SET start_date_time = start_date_time + ($2 || ' minutes')::interval WHERE id = $1 RETURNING id`, [
    schedule,
    String(minutes),
  ]);
});

// ---- page helpers ------------------------------------------------------------

// toast waits for a toast that contains the text.
Cypress.Commands.add("toast", (text) => {
  return cy.contains("output.toast", text, { timeout: 10000 });
});

// uiDialog yields the open message or confirm dialog raised by a script
// (invigil.msgprint / invigil.confirm).
Cypress.Commands.add("uiDialog", () => {
  return cy.get("dialog[open]:has(.msgprint)", { timeout: 10000 });
});

// confirmDialog answers a confirm dialog ("Yes" or "No").
Cypress.Commands.add("confirmDialog", (answer) => {
  return cy.uiDialog().contains("button", answer || "Yes").click();
});

// deleteDialog yields the open delete dialog (static/js/archive.js), and
// answerDelete leaves it by one of its buttons: "Cancel", "Archive
// instead" or "Delete".
Cypress.Commands.add("deleteDialog", () => {
  return cy.get("dialog.rec-delete[open]", { timeout: 10000 });
});
Cypress.Commands.add("answerDelete", (label) => {
  cy.deleteDialog().contains(".dlg-foot button", label).click();
  return cy.get("dialog.rec-delete").should("not.exist");
});

// archiveDialog yields the open dialog that asks before an archive or an
// unarchive (static/js/archive.js), and answerArchive leaves it by one of
// its buttons: "Cancel", "Archive" or "Unarchive".
Cypress.Commands.add("archiveDialog", () => {
  return cy.get("dialog.rec-archive[open]", { timeout: 10000 });
});
Cypress.Commands.add("answerArchive", (label) => {
  cy.archiveDialog().contains(".dlg-foot button", label).click();
  return cy.get("dialog.rec-archive").should("not.exist");
});

// headerMenu opens the header's menu of the rest (Admin for an admin, More
// for a manager or partner) and yields it.
Cypress.Commands.add("headerMenu", () => {
  cy.get("header button[popovertarget=site-more]").click();
  return cy.get("#site-more").should("be.visible");
});

// section opens a section of the admin page (from the header's Admin menu)
// or of the studio (from its tabs).
Cypress.Commands.add("section", (app, name) => {
  if (app === "admin") cy.headerMenu();
  return cy.get(`a[data-nav="${app}"][data-section="${name}"]`).click();
});

// ---- data tables (static/js/datatable.js) ------------------------------------
//
// table is a selector of the table's element, e.g. '[data-table="users"]'.
//
//   cy.dtFilter(table, "status", "Disabled")    a filter on a column: the
//                                              choice(s) to tick, by label
//   cy.dtFilter(table, "start", null, {op: "between", values: ["2026-01-01", ""]})
//   cy.dtReset(table)                          drops the search and filters
//   cy.dtSort(table, "Marks", "desc")          "asc", "desc" or "" (clear)
//   cy.dtSize(table, 50)                       rows per page

const dtPop = () => cy.get(".dt-pop:visible");
const dtClose = () => dtPop().then(($p) => $p[0].hidePopover());

Cypress.Commands.add("dtFilter", (table, column, choices, opts) => {
  opts = opts || {};
  cy.get(table).then(($t) => {
    // A filter already on the column opens again; else a quick button, else
    // "Add filter" and the column.
    const had = $t.find(`.dt-bar [data-a=edit][data-col="${column}"]`);
    const quick = $t.find(`.dt-bar [data-a=new][data-col="${column}"]`);
    if (had.length) {
      cy.wrap(had.first()).click();
    } else if (quick.length) {
      cy.wrap(quick).click();
    } else {
      cy.wrap($t).find("[data-a=add]").click();
      dtPop().find(`[role=menuitem][data-col="${column}"]`).click();
    }
  });
  if (opts.op) dtPop().find("select[data-a=op]").select(opts.op);
  // Exactly the choices given: any ticked before are unticked.
  if (choices) {
    dtPop().then(($p) => {
      $p.find("label.item input[type=checkbox]:checked").each((_, x) => x.click());
    });
  }
  [].concat(choices || []).forEach((label) => {
    dtPop().contains("label.item", new RegExp(`^${Cypress._.escapeRegExp(label)}\\d*$`)).find("input").check();
  });
  (opts.values || []).forEach((v, i) => {
    dtPop().find(`input[data-v="${i}"]`).clear();
    if (v !== "") dtPop().find(`input[data-v="${i}"]`).type(v);
  });
  return dtClose();
});

Cypress.Commands.add("dtReset", (table) => {
  return cy.get(table).find(".dt-bar [data-a=reset]").click();
});

Cypress.Commands.add("dtSort", (table, label, dir) => {
  cy.get(table).contains("thead th button", label).click();
  const name = { asc: "Sort ascending", desc: "Sort descending", "": "Clear sort" }[dir || ""];
  return dtPop().contains("[role=menuitem]", name).click();
});

Cypress.Commands.add("dtSize", (table, n) => {
  return cy.get(table).find(".dt-foot select[data-a=size]").select(String(n));
});

// dtUnfilter removes the filter on a column (its chip's ×).
Cypress.Commands.add("dtUnfilter", (table, column) => {
  return cy.get(table).find(`.dt-bar [data-a=edit][data-col="${column}"]`).closest("menu").find("[data-a=del]").click();
});

// dtShow shows hidden columns, by key, through the View menu.
Cypress.Commands.add("dtShow", (table, ...keys) => {
  cy.get(table).find("[data-a=view]").click();
  keys.forEach((k) => dtPop().find(`input[data-a=col][data-col="${k}"]`).check());
  return dtClose();
});

// recordAction picks an item of a record page's "..." menu, at the right of
// its tabs: cy.get("#exam-page").recordAction("Delete").
Cypress.Commands.add("recordAction", { prevSubject: "element" }, (page, label) => {
  cy.wrap(page).find(".record-actions .record-more:visible").click();
  cy.wrap(page).contains(".menu:visible [role=menuitem]", label).click();
});

// recordSave clicks a record page's Save button, at the right of its tabs.
Cypress.Commands.add("recordSave", { prevSubject: "element" }, (page) => {
  cy.wrap(page).find("[data-record-save]:visible").click();
});
