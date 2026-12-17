// The demo exams and quick quizzes (Admin > Settings > Demo) and the practice page (/practice):
// an exam page over a demo paper whose run never leaves the browser.
import { fakeFullscreen, enterFullscreen, newCandidate } from "../support/exam";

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

describe("practice page", () => {
  it("runs a mixed paper with chat and camera on, without telling the server", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    // Any call of the exam API would show up here.
    cy.intercept("/api/submission/**").as("examApi");

    fakeFullscreen();
    cy.visit("/practice");
    cy.contains(".bold-heading", "Practice: World Capitals Quiz");
    cy.contains("#practiceNote", "Nothing here is recorded");
    cy.contains("#instruction", "This is a practice run.");
    cy.get("#preExamModal").should("be.visible");
    cy.contains("#preExamPermissionList li", "Camera & Microphone");
    cy.get("#preExamContinueBtn").click();
    cy.get("#webcam-stream").should(($v) => {
      expect($v[0].srcObject, "camera stream").to.not.eq(null);
    });

    cy.get("#quiz-btn").click();
    cy.location("search").should("eq", "?started=1");
    enterFullscreen();
    cy.get("#exam-timer").invoke("text").should("match", /^1[45]:[0-5]\d$/);
    cy.get("#webcam-stream").should(($v) => {
      expect($v[0].srcObject, "camera stream").to.not.eq(null);
    });
    // Five questions: two with choices, three to type.
    cy.get("#button-grid button").should("have.length", 5);
    cy.window().then((win) => {
      const types = win.practicePaper.questions.map((q) => q.type).sort();
      expect(types).to.deep.eq(["Choices", "Choices", "User Input", "User Input", "User Input"]);
    });

    // Chat: a stand-in proctor greets and replies.
    cy.contains("#chat-messages .chat-left", "Welcome to the practice run");
    cy.get("#chat-input").type("Can you hear me?{enter}");
    cy.contains("#chat-messages .chat-right", "Can you hear me?");
    cy.contains("#chat-messages .chat-left", "nobody is reading along");

    // An answer, given the way the page gives it.
    cy.window().then((win) =>
      win.examCall({ method: "submission.submit_question_response", args: { qs_no: 2, qs_name: "practice-2", answer: "1", markdflater: 0 } })
    );

    // The run survives a reload: same paper, same chat, same answer.
    cy.window()
      .then((win) => win.examCall({ method: "submission.get_question", args: { qsno: 1 } }))
      .then((before) => {
        cy.reload();
        enterFullscreen();
        cy.contains("#chat-messages .chat-right", "Can you hear me?");
        cy.window()
          .then((win) => win.examCall({ method: "submission.get_question", args: { qsno: 1 } }))
          .then((after) => {
            expect(after.message.question).to.eq(before.message.question);
            expect(after.message).to.not.have.property("correct");
          });
      });

    cy.contains("#timerdiv button", "Submit").click();
    cy.get("#exam-summary").should("be.visible");
    cy.contains("#exam-summary li", "Total Questions").should("contain", "5");
    cy.contains("#exam-summary li", "Total Answered").should("contain", "1");
    cy.get("#quizSubmit").click();
    cy.location("search").should("eq", "?done=1");
    cy.contains(".alert-status", "Practice complete");
    cy.contains(".alert-actions a", "Practise again").should("have.attr", "href", "/practice");

    // Nothing reached the server.
    cy.get("@examApi.all").should("have.length", 0);
    cy.sql("SELECT COUNT(*) AS n FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE u.email = $1", [who])
      .its("0.n")
      .should("be.oneOf", [0, "0"]);
  });
});
