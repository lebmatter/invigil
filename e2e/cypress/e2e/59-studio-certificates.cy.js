// Studio > Certificates, for managers: the gallery of templates drawn with
// sample values, the viewer, and the editor with its live preview.
import { email, uid } from "../support/commands";

const manager = email("certmgr");
const STOCK = ["Default Certificate", "Modern Landscape", "Elegant Portrait"];
const SOURCE = "#cert-tpl-source-studio";
const NAME = "#cert-tpl-name-studio";

const tab = () => cy.get("section.view:visible");
const card = (name) => tab().contains(".cert-card", name);
const viewer = () => cy.get("dialog.cert-viewer[open]");
// editCard opens a template in the editor from its card.
const editCard = (name) => card(name).find(".cert-card-actions").contains("button", "Edit").click();

describe("studio certificates", () => {
  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Cert", last_name: "Manager", roles: ["manager"] });
  });

  beforeEach(() => {
    cy.login(manager);
  });

  it("shows the stock templates drawn, and steps through them in the viewer", () => {
    cy.visit("/studio/exams");
    cy.contains(".studio-tabs a", "Certificates").click();
    cy.location("pathname").should("eq", "/studio/certificates");

    // Each stock template is a card whose drawing loaded.
    STOCK.forEach((n) => {
      card(n).should("contain", "Stock");
      card(n)
        .find(".cert-thumb img")
        .should("be.visible")
        .and(($img) => expect($img[0].naturalWidth).to.be.greaterThan(0));
    });

    // One click opens it full size; the arrows step to the next.
    card("Modern Landscape").find(".cert-thumb").click();
    viewer().contains("h3", "Modern Landscape");
    viewer().find(".dlg-body img").should(($img) => expect($img[0].naturalWidth).to.be.greaterThan(0));
    viewer().find('button[aria-label="Next template"]').click();
    viewer().find("h3").invoke("text").should("not.eq", "Modern Landscape");
    viewer().find('button[aria-label="Previous template"]').click();
    viewer().contains("h3", "Modern Landscape");
    viewer().contains("button", "Edit").click();

    // The editor: source and its live drawing.
    cy.get("dialog.cert-viewer").should("not.have.attr", "open");
    tab().contains("h2", "Modern Landscape");
    tab().find(SOURCE).invoke("val").should("include", 'json("data.json")');
    tab().find(".cert-preview img").should("be.visible").invoke("attr", "src").should("match", /^data:image\/svg\+xml;base64,/);
    tab().contains("button", "Delete").should("not.be.visible");
    tab().contains("button", "All templates").click();
    card("Elegant Portrait").should("be.visible");
  });

  it("makes a copy, edits it live, saves it and deletes it", () => {
    const name = uid("Studio cert");
    cy.visit("/studio/certificates");
    editCard("Elegant Portrait");
    tab().contains("button", "Make a copy").click();
    tab().find(NAME).should("be.visible").clear().type(name);

    // A broken edit shows Typst's error by its line, live.
    cy.intercept("POST", "/api/studio/preview_certificate_template").as("preview");
    tab().find(SOURCE).type("{moveToEnd}\n#d.nonsense", { delay: 0 });
    cy.wait("@preview");
    tab().find(".cert-diagnostics").should("be.visible").contains("li.error", "nonsense");
    tab()
      .find(SOURCE)
      .invoke("val")
      .then((v) => {
        const fixed = v.replace("\n#d.nonsense", "\n#text(8pt)[" + name + "]");
        tab().find(SOURCE).clear().type(fixed, { parseSpecialCharSequences: false, delay: 0 });
      });
    tab().find(".cert-diagnostics").should("not.be.visible");
    tab().find(".cert-preview img").should("be.visible");

    tab().contains("button", "Save template").click();
    cy.toast("Template saved");
    tab().contains("h2", name);
    cy.sql("SELECT source FROM certificate_templates WHERE id = $1", [name]).its("0.source").should("include", name);

    // It is in the gallery, drawn; then it goes.
    tab().contains("button", "All templates").click();
    card(name)
      .find(".cert-thumb img")
      .should(($img) => expect($img[0].naturalWidth).to.be.greaterThan(0));
    editCard(name);
    tab().contains("button", "Delete").click();
    cy.confirmDialog("Yes");
    cy.toast("Template deleted");
    card("Elegant Portrait").should("be.visible");
    tab().contains(".cert-card", name).should("not.exist");
    cy.sql("SELECT id FROM certificate_templates WHERE id = $1", [name]).should("have.length", 0);
  });

  it("asks before leaving unsaved changes", () => {
    cy.visit("/studio/certificates");
    editCard("Default Certificate");
    tab().find(SOURCE).type("{moveToEnd}\n// a note", { delay: 0 });
    tab().contains("button", "All templates").click();
    cy.confirmDialog("No");
    tab().contains("h2", "Default Certificate");
    tab().contains("button", "All templates").click();
    cy.confirmDialog("Yes");
    card("Default Certificate").should("be.visible");
    cy.sql("SELECT source FROM certificate_templates WHERE id = $1", ["Default Certificate"])
      .its("0.source")
      .should("not.include", "// a note");
  });
});
