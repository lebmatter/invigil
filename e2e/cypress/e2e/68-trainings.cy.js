// Trainings: the studio's Trainings tab (creating a training, its slides and
// mini quizzes, preview, publishing), and the learner's side.
import { uid } from "../support/commands";
import { newStaff, panel } from "../support/questions";

function openTrainings() {
  cy.visit("/studio/trainings");
  cy.contains("section.view:visible .page-head h2", "Trainings");
}

function trainingItem(title) {
  return panel("Trainings").contains(".item .item-title", title).closest(".item");
}

function settings() {
  return cy.get("#trSettings[open]");
}

describe("Trainings in the studio", () => {
  let mgr;
  before(() => {
    newStaff("trmgr").then((e) => (mgr = e));
  });
  beforeEach(() => {
    cy.login(mgr);
  });

  it("creates a training with a text slide and a quiz, previews and publishes it", () => {
    const title = uid("Security basics");
    openTrainings();
    cy.contains("button", "+ New training").click();
    settings().find("#tr-title").type(title);
    settings().find("#tr-minutes").clear().type("15");
    cy.intercept("POST", "/api/trainingstudio/save_training").as("save");
    settings().contains("button", "Create training").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    trainingItem(title).should("have.class", "active").and("contain", "Draft");

    // A text slide with a two-question quiz.
    panel("Slides").contains("button", "+ Add").click();
    panel("Slides").find('.tr-add button[data-kind="Text"]').click();
    cy.get("#tr-slide-title").type("Passwords");
    cy.get('[x-ref="slideBody"]').type("Use a password manager.");
    cy.contains("button", "+ Question").click();
    cy.get("[data-quiz-question]").eq(0).within(() => {
      cy.get('textarea[aria-label="Question 1"]').type("Where do passwords go?");
      cy.get('input[aria-label="Option 1"]').type("A sticky note");
      cy.get('input[aria-label="Option 2"]').type("A password manager");
      cy.get('input[type="radio"]').eq(1).check();
      cy.get('input[aria-label="Explanation"]').type("Managers keep them safe.");
    });

    // A video slide, shown in the preview.
    panel("Slides").contains("button", "+ Add").click();
    panel("Slides").find('.tr-add button[data-kind="YouTube"]').click();
    cy.get("#tr-slide-yt").type("https://youtu.be/dQw4w9WgXcQ");
    cy.contains("button", "Preview").click();
    cy.get('.tr-video iframe[src*="youtube-nocookie.com/embed/dQw4w9WgXcQ"]').should("exist");
    cy.contains(".seg button", "Edit").click();

    panel("Slides").contains("Unsaved changes");
    panel("Slides").contains("button", "Save").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    cy.toast("Training saved");
    panel("Slides").find("[data-slide]").should("have.length", 2);

    // Saved: it comes back after a reload.
    openTrainings();
    trainingItem(title).find(".item-main").click();
    panel("Slides").find("[data-slide]").first().should("contain", "Passwords").and("contain", "1 question");
    cy.get('[x-ref="slideBody"]').should("contain", "Use a password manager.");
    cy.get("[data-quiz-question]").eq(0).find('input[type="radio"]').eq(1).should("be.checked");

    // Publish from the menu.
    trainingItem(title).find('button[aria-label="Training actions"]').click();
    trainingItem(title).find(".menu").contains("button", "Publish").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    trainingItem(title).should("contain", "Published");
  });

  it("makes a PDF slide of the pages of an uploaded PDF", () => {
    const title = uid("Handbook");
    cy.api("trainingstudio.save_training", { data: { title } });
    openTrainings();
    trainingItem(title).find(".item-main").click();
    panel("Slides").contains("button", "+ Add").click();
    panel("Slides").find('.tr-add button[data-kind="PDF"]').click();
    panel("Slides").find("[data-slide]").first().should("contain", "No PDF");
    cy.intercept("POST", "/api/trainingstudio/upload_pdf").as("upload");
    cy.get('input[type="file"][accept="application/pdf"]').selectFile("cypress/fixtures/training-deck.pdf", { force: true });
    cy.wait("@upload").its("response.statusCode").should("eq", 200);
    cy.contains("3 pages");
    cy.contains(".seg button", "Preview").click();
    cy.get(".tr-pages img").should("have.length", 3).first().should(($img) => {
      expect($img[0].naturalWidth, "page drawn").to.eq(1400);
    });
    cy.intercept("POST", "/api/trainingstudio/save_training").as("save");
    panel("Slides").contains("button", "Save").click();
    cy.wait("@save").its("response.statusCode").should("eq", 200);
    panel("Slides").find("[data-slide]").first().should("not.contain", "No PDF");
  });

  it("refuses to publish a training whose slide is incomplete", () => {
    const title = uid("Half done");
    cy.api("trainingstudio.save_training", { data: { title, slides: [{ kind: "YouTube" }] } });
    openTrainings();
    trainingItem(title).find(".item-main").click();
    panel("Slides").find("[data-slide]").first().should("contain", "No video");
    trainingItem(title).find('button[aria-label="Training actions"]').click();
    trainingItem(title).find(".menu").contains("button", "Publish").click();
    cy.contains("dialog", "Slide 1 has no video");
  });
});
