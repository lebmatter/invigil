// Admin > Question categories and Admin > Questions: every category and
// question of the site, in the header's Admin menu; a category's page moves
// it to another team and lists its questions; a question's page shows it as
// written, and archives it.
import { uid, choice } from "../support/commands";
import { choiceExam } from "../support/ops";

const CATS = '[data-table="categories"]';
const QS = '[data-table="questions"]';
const CAT_QS = '[data-table="catQuestions"]';
const search = (table, text) => cy.get(table).find("input[type=search]").clear().type(text);
const rowOf = (table, text) => cy.get(table).contains("tbody tr", text);

describe("admin question bank", () => {
  it("lists categories and questions, and opens each as a page", () => {
    const team = uid("Team");
    cy.loginAdmin();
    cy.api("admin.save_team", { team_name: team });
    choiceExam(2).then((made) => {
      const cat = made.category;
      const [first, second] = made.questions;

      // The Admin menu leads to both lists.
      cy.visit("/admin/exams");
      cy.get("#site-more").should("contain", "Question categories").and("contain", "Questions");
      cy.visit("/admin/categories");
      cy.contains("h1", "Question categories");
      cy.get('#site-more a[data-nav="admin"][data-section="categories"]').should("have.attr", "aria-current", "page");
      search(CATS, cat);
      cy.get(CATS).find("tbody tr.dt-row").should("have.length", 1);
      rowOf(CATS, cat).should("contain", "1 exam");

      // A category's page: its facts, and a move to another team.
      rowOf(CATS, cat).click();
      cy.location("pathname").should("eq", `/admin/categories/${encodeURIComponent(cat)}`);
      cy.get("#category-page h1").should("contain", cat);
      cy.get("#category-page .facts").should("contain", "No team").and("contain", "2");
      cy.get("#ac-team").select(team);
      cy.get("#category-page [data-record-save]").click();
      cy.toast(`Category moved to ${team}`);
      cy.get("#category-page h1 .badge").should("have.text", team);

      // Its questions, each leading to its own page.
      cy.get("#category-page").contains(".studio-tabs a", "Questions").click();
      cy.location("pathname").should("match", /\/questions$/);
      cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 2);
      rowOf(CAT_QS, first).click();
      cy.location("pathname").should("match", /^\/admin\/questions\//);
      cy.get("#question-page h1").should("contain", first);
      cy.get("#question-page .question-options li.correct").should("have.length", 1).and("contain", `${first} - right`);
      cy.get("#question-page .facts").should("contain", cat).and("contain", team);

      // Archive it from its page: it leaves the list of questions.
      cy.get("#question-page").recordAction("Archive");
      cy.toast("Archived question");
      cy.get("#question-page .record-archived").should("be.visible");
      cy.get("#question-page").contains(".page-head .crumb", "Questions").click();
      cy.location("pathname").should("eq", "/admin/questions");
      search(QS, cat);
      cy.get(QS).find("tbody tr.dt-row").should("have.length", 1);
      rowOf(QS, second).should("contain", cat);
      cy.get(QS).find(".dt-archived").should("contain", "Archived");

      // The Studio opens on the category the admin page linked to.
      cy.visit(`/studio/questions?category=${encodeURIComponent(cat)}`);
      cy.location("search").should("eq", "");
      cy.contains(".item.active", cat);
    });
  });

  it("filters questions by category and type", () => {
    const cat = uid("Cat");
    cy.loginAdmin();
    cy.seedCategory(cat);
    cy.seedQuestions([
      choice(cat, `${cat} pick one`, 2),
      { question: `${cat} write one`, category: cat, type: "User Input", mark: 1, possible_answers: ["x"] },
    ]);
    cy.visit("/admin/questions");
    search(QS, cat);
    cy.get(QS).find("tbody tr.dt-row").should("have.length", 2);
    cy.dtFilter(QS, "type", "User Input");
    cy.get(QS).find("tbody tr.dt-row").should("have.length", 1).and("contain", `${cat} write one`);
    cy.dtReset(QS);
    cy.dtFilter(QS, "category", cat);
    cy.get(QS).find("tbody tr.dt-row").should("have.length", 2);
  });
});
