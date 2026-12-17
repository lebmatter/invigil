// Helpers for the studio specs (2x-studio-*.cy.js): test data for the exam
// side of the studio and the page pieces those specs keep reaching for.
import { uid, email, choice } from "./commands";

// A 1x1 PNG, for image uploads.
export const PNG =
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==";

// slug is the id the server gives an exam with this title.
export function slug(title) {
  return title
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "");
}

function escapeRe(s) {
  return s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

// exactly matches an element whose whole text is `text`.
export function exactly(text) {
  return new RegExp("^\\s*" + escapeRe(text) + "\\s*$");
}

const pad = (n) => String(n).padStart(2, "0");

// localInput formats a Date the way a datetime-local input takes it.
export function localInput(d) {
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

// localStamp formats a Date as the wall-clock time the studio sends and the
// server writes back ("2006-01-02 15:04:05"). The server reads it in its own
// zone and the page shows it as it is, so a schedule seeded with this shows
// in the studio at the same hour whatever zone either side is in.
export function localStamp(d) {
  return localInput(d).replace("T", " ") + ":" + pad(d.getSeconds());
}

// farSlot picks a minute years from now that no other test is likely to
// have a schedule on, so the overlap check has a known answer.
export function farSlot() {
  const r = (n) => Math.floor(Math.random() * n);
  return new Date(2031 + r(8), r(12), 1 + r(28), 8 + r(12), r(60), 0, 0);
}

// minutesFrom gives the time `minutes` after a Date.
export function minutesFrom(d, minutes) {
  return new Date(d.getTime() + minutes * 60000);
}

// ---- test data (signed in as staff) -----------------------------------------

// seedBank makes a category holding `count` choice questions and returns
// its name.
export function seedBank(count, mark, team) {
  const category = uid("Cat");
  cy.seedCategory(category, team);
  cy.seedQuestions(
    Array.from({ length: count || 3 }, (_, i) => choice(category, `${category} question ${i + 1}`, mark || 1))
  );
  return category;
}

// seedStudioExam makes an exam (with no questions unless `over` says so)
// and returns {title, name}.
export function seedStudioExam(over) {
  const title = (over && over.title) || uid("Exam");
  cy.seedExam(Object.assign({}, over, { title }));
  return { title, name: slug(title) };
}

// seedCandidate makes a candidate with a name of its own and returns
// {email, first, full}.
export function seedCandidate(prefix) {
  const first = uid(prefix || "Cand").replace(/-/g, "");
  const who = { email: email("cand"), first, full: `${first} Tester` };
  cy.ensureUser({ email: who.email, first_name: first, last_name: "Tester" });
  return who;
}

// seedBatch makes a batch holding the given users and returns its name.
export function seedBatch(emails, description) {
  const name = uid("Batch");
  cy.api("studio.create_batch", { batch_name: name, description: description || "" });
  if (emails && emails.length) {
    cy.api("studio.add_users_to_batch", { batch_name: name, emails: emails.join(",") });
  }
  return name;
}

// seedTeam makes an exam team, optionally with a manager, and returns its
// name.
export function seedTeam(manager) {
  const team = uid("Team");
  cy.api("admin.save_team", { team_name: team });
  if (manager) cy.api("admin.add_team_manager", { team, email: manager });
  return team;
}

// ---- the page -----------------------------------------------------------------

// openStudio opens a section of the studio and waits for it to be drawn.
export function openStudio(section) {
  cy.visit("/studio/" + (section || "exams"));
  cy.get("section.view:visible .page-head h2").should("be.visible");
}

// panel yields one of the visible section's panels by its heading.
export function panel(title) {
  return cy.contains("section.view:visible article.panel h2", new RegExp("^\\s*" + escapeRe(title))).closest("article.panel");
}

// findExam searches for an exam by its title and yields its row.
export function findExam(title) {
  cy.intercept("POST", "/api/studio/search_exams").as("examSearch");
  cy.get('input[aria-label="Search exams"]').clear();
  cy.get('input[aria-label="Search exams"]').type(title, { delay: 0 });
  cy.wait("@examSearch");
  return examRow(title);
}

// examRow yields a listed exam's row.
export function examRow(title) {
  return panel("Exams").contains(".item .item-title", exactly(title)).closest(".item");
}

// selectExam picks an exam, so its schedules show.
export function selectExam(title) {
  findExam(title).click();
  examRow(title).should("have.class", "active");
}

// examMenu opens an exam's menu and yields the entry.
export function examMenu(title, entry) {
  examRow(title).find('button[aria-label="Exam actions"]').click();
  return examRow(title).find(".menu").contains("button, a", exactly(entry));
}

// scheduleRow yields a row of the selected exam's schedules.
export function scheduleRow(name) {
  return panel("Schedules").contains(".item .item-title", exactly(name)).closest(".item");
}

// selectSchedule picks a schedule, so its candidates show.
export function selectSchedule(name) {
  scheduleRow(name).click();
  scheduleRow(name).should("have.class", "active");
}

// openScheduleMenu opens a schedule's menu and yields it.
export function openScheduleMenu(name) {
  scheduleRow(name).find('button[aria-label="Schedule actions"]').click();
  return scheduleRow(name).find(".menu").should("be.visible");
}

// closeScheduleMenu closes an open menu, which otherwise covers the rows
// under it.
export function closeScheduleMenu(name) {
  scheduleRow(name).find('button[aria-label="Schedule actions"]').click();
  scheduleRow(name).find(".menu").should("not.be.visible");
}

// scheduleMenu opens a schedule's menu and yields the entry.
export function scheduleMenu(name, entry) {
  return openScheduleMenu(name).contains("button, a", exactly(entry));
}

// newSchedule opens the "New schedule" dialog of the selected exam.
export function newSchedule() {
  panel("Schedules").contains("button", "+ New").click();
  scheduleDialog().should("have.attr", "open");
}

// candidateRow yields a row of the selected schedule's candidates.
export function candidateRow(name) {
  return panel("Candidates").contains(".item .item-title", exactly(name)).closest(".item");
}

export const examDialog = () => cy.get("#examEditorModal");
export const scheduleDialog = () => cy.get("#scheduleEditorModal");
export const candidateDialog = () => cy.get("#candidateAddModal");

// examTab opens a tab of the exam dialog.
export function examTab(name) {
  examDialog().contains('[role="tab"]', name).click();
  examDialog().contains('[role="tab"]', name).should("have.attr", "aria-selected", "true");
}

// setNumber replaces the value of a number input.
export function setNumber(selector, value) {
  cy.get(selector).clear();
  cy.get(selector).type(String(value));
}

// startExam opens the "New exam" dialog and fills what the Create
// button asks for.
export function startExam(title, description) {
  cy.contains("button", "+ New exam").click();
  examDialog().should("have.attr", "open");
  cy.get("#exam-title").type(title, { delay: 0 });
  examDialog().find(".rich-editor").eq(0).type(description || "What this exam covers.", { delay: 0 });
}

// addCategoryRow adds a row to the exam dialog's question table.
export function addCategoryRow(category, count, mark) {
  examDialog().contains("button", "+ Add category").click();
  examDialog().find('select[aria-label="Category"]').last().select(category);
  examDialog().find('input[aria-label="Number of questions"]').last().clear();
  examDialog().find('input[aria-label="Number of questions"]').last().type(String(count));
  if (mark) {
    examDialog().find('input[aria-label="Marks per question"]').last().clear();
    examDialog().find('input[aria-label="Marks per question"]').last().type(String(mark));
  }
}

// setScheduleStart types a start time into the schedule dialog.
export function setScheduleStart(d) {
  cy.get("#schedule-datetime-picker").type(localInput(d));
  cy.get("#schedule-datetime-picker").blur();
  cy.get("#schedule-datetime-picker").should("have.value", localInput(d));
}

// expectError reads the error dialog a refused call raises, then closes it.
export function expectError(text) {
  cy.uiDialog().should("contain", text);
  cy.uiDialog().find('button[aria-label="Close"]').click();
  cy.get("dialog[open]:has(.msgprint)").should("not.exist");
}

// pngFile and textFile are files for cy.selectFile.
export function pngFile(name) {
  return { contents: Cypress.Buffer.from(PNG, "base64"), fileName: name || "pixel.png", mimeType: "image/png" };
}

export function textFile(text, name, mime) {
  return { contents: Cypress.Buffer.from(text), fileName: name, mimeType: mime || "text/plain" };
}
