// Answer review (/exam/:submission/review): the result page's "Review
// answers" button, the two-column review page, and the exam setting with
// its per-schedule override.
import { seedSitting, sit } from "../support/exam";

// finished: a candidate who has taken four one-mark choice questions, the
// first `right` answered correctly and the rest wrong; signed in.
function finished(right, over, scheduleOver) {
  return seedSitting(["choice", "choice", "choice", "choice"], over, scheduleOver).then((s) =>
    sit(s.who, s.schedule.name, right).then(() => s)
  );
}

describe("answer review", () => {
  it("is off by default: no button, and the page sends the candidate back", () => {
    finished(4, { pass_percentage: 50 }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.contains(".result-actions a", "Review answers").should("not.exist");
      cy.visit("/exam/" + sub + "/review");
      cy.location("pathname").should("eq", "/exam/" + sub);
    });
  });

  it("lists the questions and shows each with the candidate's answer and the correct one", () => {
    finished(2, { pass_percentage: 50, allow_answer_review: true }).then(({ sub, exam }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".result-actions a", "Review answers").should("have.attr", "href", "/exam/" + sub + "/review").click();
      cy.location("pathname").should("eq", "/exam/" + sub + "/review");

      cy.contains(".page-head h1", "Review answers");
      cy.contains(".page-head p", exam.title);
      cy.get(".rv-stat-score dd").invoke("text").should("match", /^2\/4$/);
      cy.contains(".rv-stats > div", "Correct").find("dd").should("have.text", "2");
      cy.contains(".rv-stats > div", "Wrong").find("dd").should("have.text", "2");
      cy.contains(".rv-stats > div", "Not answered").find("dd").should("have.text", "0");

      // The first question is open: answered correctly.
      cy.get(".rv-item").should("have.length", 4);
      cy.get(".rv-item").first().should("have.class", "active").and("have.class", "rv-right");
      cy.get(".rv-card:visible").should("have.length", 1).within(() => {
        cy.contains("h2", "Question 1");
        cy.contains(".badge", "Correct");
        cy.get(".rv-opt.is-correct").should("have.length", 1).contains(".badge", "Your answer");
        cy.get(".rv-opt.is-wrong").should("not.exist");
      });

      // The third: answered wrong, the correct option marked.
      cy.get(".rv-item").eq(2).click().should("have.class", "active");
      cy.get(".rv-card:visible").within(() => {
        cy.contains("h2", "Question 3");
        cy.contains(".panel-head .badge", "Wrong");
        cy.get(".rv-opt.is-wrong").contains(".badge", "Your answer");
        cy.get(".rv-opt.is-correct").contains(".badge", "Correct answer");
        cy.contains(".rv-nav", "3 of 4");
      });

      // The filter keeps to the wrong answers; Next steps through them.
      cy.get(".rv-filter").select("wrong");
      cy.get(".rv-item:visible").should("have.length", 2);
      cy.get(".rv-card:visible").contains("button", "Next").click();
      cy.get(".rv-card:visible").within(() => {
        cy.contains("h2", "Question 4");
        cy.contains("button", "Next").should("be.disabled");
      });

      cy.contains(".back-link", "Score card").click();
      cy.location("pathname").should("eq", "/exam/" + sub);
    });
  });

  it("follows the schedule's override", () => {
    // The exam has it off; the schedule turns it on.
    finished(1, { pass_percentage: 50 }, { answer_review: "Allow" }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".result-actions a", "Review answers");
      cy.visit("/exam/" + sub + "/review");
      cy.contains(".page-head h1", "Review answers");
    });
    // The exam has it on; the schedule turns it off.
    finished(1, { pass_percentage: 50, allow_answer_review: true }, { answer_review: "Do Not Allow" }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.contains(".result-actions a", "Review answers").should("not.exist");
    });
  });
});
