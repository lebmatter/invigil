// The demo exams and quick quizzes (Admin > Settings > Demo).

const demoExams = () => cy.sql("SELECT id, title, demo_key FROM exams WHERE demo_key IS NOT NULL ORDER BY demo_key");

describe("admin: demo exams", () => {
  it("imports a demo exam with one click, and only once", () => {
    cy.loginAdmin();
    cy.sql("DELETE FROM exams WHERE demo_key IS NOT NULL");
    cy.visit("/admin/settings");
    cy.get('[data-setting="demo"]').click();
    cy.contains("h3", "Demo exams").should("be.visible");
    // Nothing to save in this section.
    cy.contains("button", "Save settings").should("not.be.visible");

    cy.get('[data-demo="world_capitals_quiz"]').within(() => {
      cy.contains(".item-title", "World Capitals Quiz");
      cy.contains(".item-meta", "5 questions from a bank of 14");
      cy.contains("button", "Import").click();
    });
    cy.toast("Imported World Capitals Quiz");
    cy.get('[data-demo="world_capitals_quiz"]').within(() => {
      cy.contains(".setting-state", "Imported").should("be.visible");
      cy.contains("button", "Import").should("not.be.visible");
    });
    // The other one is still on offer.
    cy.get('[data-demo="earth_and_space_quiz"]').contains("button", "Import").should("be.visible");

    demoExams().then((rows) => {
      expect(rows).to.have.length(1);
      expect(rows[0].title).to.eq("World Capitals Quiz");
      // Asking again, whatever the page shows, adds nothing.
      cy.api("admin.import_demo_exam", { key: "world_capitals_quiz" }).then((r) => {
        expect(r.created).to.eq(false);
        expect(r.name).to.eq(rows[0].id);
      });
    });
    demoExams().should("have.length", 1);

    // Still imported after a reload.
    cy.reload();
    cy.get('[data-setting="demo"]').click();
    cy.get('[data-demo="world_capitals_quiz"]').contains(".setting-state", "Imported").should("be.visible");
    // The studio lists the latest exams; other specs leave many behind.
    cy.visit("/studio/exams");
    cy.get('input[aria-label="Search exams"]').type("World Capitals");
    cy.contains("World Capitals Quiz");
  });
});

describe("admin: demo quick quizzes", () => {
  it("imports the simple and the live quiz, each once, as drafts", () => {
    cy.loginAdmin();
    cy.sql("DELETE FROM quizzes WHERE demo_key IS NOT NULL");
    cy.visit("/admin/settings");
    cy.get('[data-setting="demo"]').click();
    cy.contains("h3", "Demo quick quizzes").should("be.visible");

    [
      ["quiz_simple", "Earth and Space Quick Quiz", "Simple, self-paced"],
      ["quiz_kahoot", "World Capitals Live Quiz", "Kahoot style"],
    ].forEach(([key, title, kind]) => {
      cy.get(`[data-demo="${key}"]`).within(() => {
        cy.contains(".item-title", title);
        cy.contains(".item-meta", kind);
        cy.contains("button", "Import").click();
      });
      cy.toast(`Imported ${title} as a draft`);
      cy.get(`[data-demo="${key}"]`).within(() => {
        cy.contains(".setting-state", "Imported").should("be.visible");
        cy.contains("button", "Import").should("not.be.visible");
      });
      cy.api("admin.import_demo_quiz", { key }).its("created").should("eq", false);
    });

    cy.sql("SELECT title, quiz_mode, status, pin_code FROM quizzes WHERE demo_key IS NOT NULL ORDER BY demo_key").then((rows) => {
      expect(rows.map((r) => r.quiz_mode)).to.deep.eq(["Kahoot", "Simple"]);
      rows.forEach((r) => {
        expect(r.status).to.eq("Draft");
        expect(r.pin_code).to.match(/^\d{6}$/);
      });
    });
    cy.visit("/studio/quiz");
    cy.contains("Earth and Space Quick Quiz");
    cy.contains("World Capitals Live Quiz");
  });
});

describe("admin: demo trainings", () => {
  it("imports the information security training, once, as a draft that publishes and plays", () => {
    const title = "Information security essentials";
    cy.loginAdmin();
    cy.sql("DELETE FROM trainings WHERE demo_key IS NOT NULL");
    cy.visit("/admin/settings");
    cy.get('[data-setting="demo"]').click();
    cy.contains("h3", "Demo trainings").should("be.visible");

    cy.get('[data-demo="training_infosec"]').within(() => {
      cy.contains(".item-title", title);
      cy.contains(".item-meta", "7 slides · 7 questions · about 15 min");
      cy.contains("button", "Import").click();
    });
    cy.toast(`Imported ${title} as a draft`);
    cy.get('[data-demo="training_infosec"]').within(() => {
      cy.contains(".setting-state", "Imported").should("be.visible");
      cy.contains("button", "Import").should("not.be.visible");
    });
    cy.api("admin.import_demo_training", { key: "training_infosec" }).its("created").should("eq", false);

    cy.sql("SELECT id, status, team_id, total_slides FROM trainings WHERE demo_key = 'training_infosec'").then((rows) => {
      expect(rows).to.have.length(1);
      expect(rows[0].status).to.eq("Draft");
      expect(rows[0].team_id).to.eq(null);
      expect(rows[0].total_slides).to.eq(7);
      // Every slide is complete: it publishes as it is.
      cy.api("trainingstudio.save_training", { data: { name: rows[0].id, status: "Published" } }).its("status").should("eq", "Published");
    });
    cy.visit("/studio/trainings");
    cy.contains(".item-title", title);
  });
});
