// The bulk import page (/imports): the sidebar link, the history of
// imports, its menu opening the same dialogs as the admin page and the
// studio, an import's details, and who sees what.
import { uid, email } from "../support/commands";
import { person } from "../support/ops";

const IMPORTS = "[data-imports-table]";
const table = () => cy.get(IMPORTS);
const csvFile = (text, name) => ({ contents: Cypress.Buffer.from(text), fileName: name, mimeType: "text/csv" });

// openImports opens the page from the sidebar and waits for its rows.
function openImports() {
  cy.visit("/calendar");
  cy.get("aside[data-sidebar]").contains("a", "Bulk imports").click();
  cy.location("pathname").should("eq", "/imports");
  cy.contains("h1", "Bulk imports");
  table().find(".dt-foot [role=status]").should("contain", "row");
}

// menu opens the Import menu and yields its entries.
function menu() {
  cy.get("[data-import-menu]").click();
  return cy.get("#import-menu [role=menuitem]");
}

const row = (file) => table().contains("tbody tr", file);

describe("bulk imports page", () => {
  const manager = email("impmgr");
  const category = uid("Import cat");
  const batch = uid("Import batch");
  let partnerMember;

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Ima", last_name: "Porter", roles: ["manager"] });
    const partner = uid("ImportPartner");
    cy.api("admin.save_partner", { partner_name: partner });
    person("imppartner").then((p) => {
      partnerMember = p;
      cy.api("admin.add_partner_user", { partner, email: p.email });
    });
    cy.login(manager);
    cy.api("studio.create_category", { title: category });
    cy.api("studio.create_batch", { batch_name: batch });
  });

  it("imports questions from the menu and lists the import, with its failures", () => {
    cy.login(manager);
    openImports();
    menu().then(($items) => {
      expect([...$items].map((i) => i.textContent)).to.deep.eq([
        "Users into a batch",
        "Questions into a category",
        "An exam (JSON export)",
      ]);
    });
    cy.get("#import-menu").contains("[role=menuitem]", "Questions into a category").click();
    const good = uid("bank") + ".csv";

    // The studio's dialog, with a category to choose here.
    cy.get("#questionImportModal[open]").within(() => {
      cy.contains("h3", "Import questions into a category");
      cy.contains("a", "Download the template");
      cy.contains("button", "Import questions").should("be.disabled");
      cy.get("#question-import-target").select(category);
      cy.get("input[type=file]").selectFile(csvFile("question,option_1,option_2,correct\nOne,a,b,1\nTwo,a,b,2\n", good), { force: true });
      cy.contains("button", "Import questions").click();
      cy.contains(".import-summary", "2 questions imported");
    });
    cy.toast("2 questions imported");
    cy.get("#questionImportModal").find(".dlg-foot").contains("button", "Close").click();

    // The history shows it at once.
    row(good).within(() => {
      cy.contains("td", "Questions");
      cy.contains("td", category);
      cy.contains(".badge", "Done");
      cy.get("td.num").then(($n) => expect([...$n].map((n) => n.textContent)).to.deep.eq(["2", "2", "—", "0"]));
    });

    // A file with a bad row is recorded as failed, with the row to fix.
    menu();
    cy.get("#import-menu").contains("[role=menuitem]", "Questions into a category").click();
    const bad = uid("broken") + ".csv";
    cy.get("#questionImportModal[open]").within(() => {
      cy.get("#question-import-target").select(category);
      cy.get("input[type=file]").selectFile(csvFile("question,option_1,option_2,correct\nFine,a,b,1\nNo answer,a,b,\n", bad), { force: true });
      cy.contains("button", "Import questions").click();
      cy.contains(".import-error", "Nothing was imported");
      cy.contains("button", "Close").click();
    });
    // Its row opens its page: what happened, and the rows to fix.
    cy.location("pathname").then((list) => {
      row(bad).find(".badge").should("have.text", "Failed").click();
      cy.location("pathname").should("match", /^\/imports\/\d+$/);
      cy.get("#import-page").within(() => {
        cy.contains("h1", "Questions").contains(".badge", "Failed");
        cy.contains('[role="status"]', "Loading").should("not.be.visible");
        cy.contains(".import-summary", "Nothing was imported: 1 of 2 rows needed fixing.");
        cy.contains(".facts dd", category);
        cy.contains(".studio-tabs a", "Failed rows").should("contain", "1").click();
      });
      cy.location("pathname").should("match", /^\/imports\/\d+\/failures$/);
      cy.get("#import-page").contains("tr", "No answer").should("contain", "3").and("contain", "At least one option must be correct");
      // The address opens it again, on the same tab.
      cy.reload();
      cy.get("#import-page").contains(".studio-tabs a", "Failed rows").should("have.attr", "aria-current", "page");
      cy.get("#import-page").contains("tr", "No answer");
      cy.get("#import-page").contains(".page-head .crumb", "Bulk imports").click();
      cy.location("pathname").should("eq", list);
      row(bad).should("be.visible");
    });
    cy.sql("SELECT id FROM questions WHERE category_id = $1", [category]).should("have.length", 2);

    // An import that is not there, or not the caller's, says so.
    cy.visit("/imports/999999999");
    cy.get("#import-page [role=alert]").should("be.visible").and("contain", "This import cannot be shown");
  });

  it("imports users into a batch, following the import in the table", () => {
    cy.login(manager);
    openImports();
    menu();
    cy.get("#import-menu").contains("[role=menuitem]", "Users into a batch").click();
    const file = uid("people") + ".csv";
    const who = email("impbatch");
    cy.get("#batchImportModal[open]").within(() => {
      cy.get("#batch-import-target").select(batch);
      cy.get("input[type=file]").selectFile(csvFile(`email,first_name\n${who},Bea\n`, file), { force: true });
      cy.contains("button", "Import 1 users").click();
      cy.contains(".import-summary", "Last import: 1 created");
      cy.contains("button", "Close").click();
    });
    cy.toast("1 created");
    row(file).within(() => {
      cy.contains("td", "Users into a batch");
      cy.contains("td", batch);
      cy.contains(".badge", "Done");
    });
    cy.sql("SELECT user_id FROM batch_users WHERE batch_id = $1", [batch]).should("have.length", 1);
  });

  it("shows an admin every import, with who ran it, and the users import", () => {
    cy.loginAdmin();
    openImports();
    menu().should("have.length", 4).first().should("have.text", "Users");
    cy.get("#import-menu").contains("[role=menuitem]", /^Users$/).click();
    const file = uid("admin-users") + ".csv";
    cy.get("#adminImportModal[open]").within(() => {
      cy.get("#import-file").selectFile(csvFile(`email,first_name\n${email("impadm")},Al\n`, file));
      cy.contains("p.import-summary", "1 created");
      cy.contains("button", "Close").click();
    });
    row(file).within(() => {
      cy.contains("td", "Users");
      cy.contains(".badge", "Done");
    });
    // The manager's imports are here too, by name.
    table().find("thead").contains("th", "Who");
    table().contains("tbody tr", category).should("contain", "Ima Porter");

    // Narrowed to one kind.
    cy.dtFilter(IMPORTS, "kind", "Questions");
    table().find("tbody tr").should(($trs) => {
      expect($trs.length).to.be.greaterThan(0);
      [...$trs].forEach((tr) => expect(tr.textContent).to.contain("Questions"));
    });
  });

  it("keeps each person to their own imports and the dialogs they may use", () => {
    cy.login(partnerMember.email);
    openImports();
    table().contains("No imports yet.");
    table().find("thead th").should("not.contain", "Who");
    // Batches and categories of their partner; no users or exams.
    menu().then(($items) => {
      expect([...$items].map((i) => i.textContent)).to.deep.eq(["Users into a batch", "Questions into a category"]);
    });
  });
});
