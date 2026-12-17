// Helpers for the specs of the studio's Questions section (3x-*.cy.js).
import { email } from "./commands";

// A one-pixel PNG, for image uploads.
export const PIXEL_PNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==";

// pngFile is the upload for cy.selectFile.
export function pngFile(name) {
  return { contents: Cypress.Buffer.from(PIXEL_PNG, "base64"), fileName: name || "pixel.png", mimeType: "image/png" };
}

// newStaff creates a user with the given roles (as the admin) and yields
// the address. AI calls are rationed per user, so each spec brings its own.
export function newStaff(prefix, roles) {
  const who = email(prefix || "mgr");
  cy.loginAdmin();
  return cy.ensureUser({ email: who, first_name: "Mara", last_name: "Manager", roles: roles || ["manager"] }).then(() => who);
}

// clearDraft forgets the signed-in user's studio draft (the selected
// category and the generated and approved lists survive a reload).
export function clearDraft() {
  return cy.api("studio.clear_cached_state");
}

// panel yields one of the three panels of the visible studio section, by
// its heading ("Categories", "Generated", "Approved"; "Quizzes", ...).
export function panel(name) {
  return cy.contains("section.view:visible article.panel h2", name).closest("article.panel");
}

// pickCategory finds a category with the search box and selects it.
export function pickCategory(title) {
  cy.get('input[aria-label="Search categories"]').clear().type(title);
  panel("Categories").contains(".item .item-title", title).click();
  panel("Categories").contains(".item.active", title);
}

// openQuestions opens the Questions section, optionally on a category.
export function openQuestions(category) {
  cy.visit("/studio/questions");
  cy.contains("section.view:visible .page-head h2", "Questions");
  if (category) pickCategory(category);
}

// generate fills the "Generate questions" dialog and submits it. Fields
// left out keep what the dialog shows.
export function generate(opts) {
  opts = opts || {};
  panel("Generated").contains("button", "+ Generate").click();
  cy.get("#generateQuestionsModal[open]").within(() => {
    if (opts.count !== undefined) cy.get("#gen-count").type("{selectall}" + opts.count);
    if (opts.mark !== undefined) cy.get("#gen-mark").type("{selectall}" + opts.mark);
    if (opts.difficulty) cy.contains('[aria-label="Difficulty"] button', opts.difficulty).click();
    if (opts.type) cy.contains('[aria-label="Question type"] button', opts.type).click();
    if (opts.prompt !== undefined) {
      cy.get("#gen-prompt").clear();
      if (opts.prompt) cy.get("#gen-prompt").type(opts.prompt);
    }
    cy.contains("button", "Generate questions").click();
  });
}

// editor yields the open question editor.
export function editor() {
  return cy.get("#questionEditorModal[open]");
}

// editorTab switches the editor to "Question", "Help text" or "Images".
export function editorTab(name) {
  editor().contains('[role="tab"]', name).click();
  editor().contains('[role="tab"]', name).should("have.attr", "aria-selected", "true");
}

// closeEditor closes the question editor with its Close button.
export function closeEditor() {
  editor().find(".dlg-foot").contains("button", "Close").click();
  cy.get("#questionEditorModal").should("not.have.attr", "open");
}

// expectError waits for the error dialog a failed call raises, checks its
// text and closes it.
export function expectError(text) {
  cy.uiDialog().should("contain", text);
  cy.uiDialog().find('button[aria-label="Close"]').click();
  cy.get("dialog[open]:has(.msgprint)").should("not.exist");
}

// questionRows reads the saved questions of a category, by their text.
export function questionRows(category) {
  return cy.sql("SELECT * FROM questions WHERE category_id = $1 ORDER BY question", [category]);
}
