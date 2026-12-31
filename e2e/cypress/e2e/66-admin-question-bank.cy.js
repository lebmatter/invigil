// Admin > Question categories and Admin > Questions: every category and
// question of the site, in the header's Admin menu; a category's page edits
// its name, team and help reading time and lists its questions; a
// question's page edits all of it, and archives it.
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
      cy.get("#category-page [data-record-save]").should("be.disabled");
      cy.get("#ac-team").select(team);
      cy.get("#ac-reading").clear().type("45");
      cy.get("#category-page [data-record-save]").click();
      cy.toast("Category saved");
      cy.get("#category-page h1 .badge").should("have.text", team);
      cy.get("#category-page .facts").should("contain", "45 seconds");
      cy.get("#category-page [data-record-save]").should("be.disabled");

      // Its questions, each leading to its own page.
      cy.get("#category-page").contains(".studio-tabs a", "Questions").click();
      cy.location("pathname").should("match", /\/questions$/);
      cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 2);
      rowOf(CAT_QS, first).click();
      cy.location("pathname").should("match", /^\/admin\/questions\//);
      cy.get("#question-page h1").should("contain", first);
      cy.get("#question-page .option.correct").should("have.length", 1).find("input[type=text]").first().should("have.value", `${first} - right`);
      cy.get("#question-page .facts").should("contain", cat).and("contain", team);

      // Archive it from its page: it leaves the list of questions.
      cy.get("#question-page").recordAction("Archive");
      cy.answerArchive("Archive");
      cy.toast("Archived question");
      cy.get("#question-page .record-archived").should("be.visible");
      cy.get("#question-page").contains(".page-head .crumb", "Questions").click();
      cy.location("pathname").should("eq", "/admin/questions");
      search(QS, cat);
      cy.get(QS).find("tbody tr.dt-row").should("have.length", 1);
      rowOf(QS, second).should("contain", cat);
      cy.get(QS).find(".dt-archived").should("contain", "Archived");

      // The question's page edits it: its text, marks, answers and help.
      rowOf(QS, second).click();
      cy.get("#question-page [data-record-save]").should("be.disabled");
      cy.get('#question-page [data-editor="question"]').clear().type(`${second} rewritten`);
      cy.get("#aq-mark").clear().type("3");
      cy.get("#aq-difficulty").select("Hard");
      cy.get("#question-page .option").eq(0).find("input[type=checkbox]").uncheck();
      cy.get("#question-page [data-record-save]").should("be.disabled");
      cy.get("#question-page .record-actions").should("contain", "Tick a correct option");
      cy.get("#question-page .option").eq(3).find("input[type=text]").first().clear().type("A new fourth");
      cy.get("#question-page .option").eq(3).find("input[type=checkbox]").check();
      cy.get("#question-page").contains(".studio-tabs a", "Help").click();
      cy.location("pathname").should("match", /\/help$/);
      cy.get("#aq-help-show").select("Before question");
      cy.get('#question-page [data-editor="help"]').type("Read this first.");
      cy.get("#question-page [data-record-save]").click();
      cy.toast("Question saved");
      cy.get("#question-page h1").should("contain", `${second} rewritten`).and("contain", "Hard");
      cy.reload();
      cy.get('#question-page [data-editor="help"]').should("contain", "Read this first.");
      cy.get("#question-page").contains(".studio-tabs a", "Question").click();
      cy.get("#aq-mark").should("have.value", "3");
      cy.get("#question-page .option.correct").should("have.length", 1).find("input[type=text]").first().should("have.value", "A new fourth");

      // The Studio opens on the category the admin page linked to.
      cy.visit(`/studio/questions?category=${encodeURIComponent(cat)}`);
      cy.location("search").should("eq", "");
      cy.contains(".item.active", cat);
    });
  });

  it("renames a category, and moves a question to another", () => {
    const cat = uid("Cat");
    const other = uid("Other");
    const renamed = uid("Renamed");
    cy.loginAdmin();
    cy.seedCategory(cat);
    cy.seedCategory(other);
    cy.seedQuestions([choice(cat, `${cat} moving`, 1)]);

    cy.visit(`/admin/categories/${encodeURIComponent(cat)}`);
    cy.get("#ac-title").clear().type(renamed);
    cy.get("#category-page [data-record-save]").click();
    cy.toast("Category saved");
    cy.location("pathname").should("eq", `/admin/categories/${encodeURIComponent(renamed)}`);
    cy.get("#category-page h1").should("contain", renamed);
    // A name already taken is refused, and nothing changes.
    cy.get("#ac-title").clear().type(other);
    cy.get("#category-page [data-record-save]").click();
    cy.uiDialog().should("contain", "already exists").find('button[aria-label="Close"]').click();
    cy.get("#category-page h1").should("contain", renamed);

    cy.get("#category-page").contains(".studio-tabs a", "Questions").click();
    rowOf(CAT_QS, `${cat} moving`).click();
    cy.get("#aq-category").select(other);
    cy.get("#question-page [data-record-save]").click();
    cy.toast("Question saved");
    cy.get("#question-page .page-head p a").should("have.text", other);
  });

  it("adds a category, and questions to it from its page and from the list", () => {
    const cat = uid("New");
    cy.loginAdmin();
    cy.visit("/admin/categories");
    cy.contains("button", "+ New category").click();
    cy.get("#new-cat-name").type(cat);
    cy.get("#adminNewCategoryModal").contains("button", "Create category").click();
    cy.toast("Category created");
    cy.location("pathname").should("eq", `/admin/categories/${encodeURIComponent(cat)}`);
    cy.get("#category-page h1").should("contain", cat);

    // From the category's Questions tab: a choice question, in the category.
    cy.get("#category-page").contains(".studio-tabs a", "Questions").click();
    cy.get("#category-page").contains("button", "+ New question").click();
    cy.location("pathname").should("eq", "/admin/questions/new");
    cy.get("#question-page h1").should("contain", "New question");
    cy.get("#aq-category").should("have.value", cat);
    cy.get("#question-page [data-record-save]").should("be.disabled").and("have.text", "Create question");
    cy.get('#question-page [data-editor="question"]').type(`${cat} first`);
    cy.get("#question-page .option").eq(0).find("input[type=text]").first().type("Yes");
    cy.get("#question-page .option").eq(1).find("input[type=text]").first().type("No");
    cy.get("#question-page .record-actions").should("contain", "Tick a correct option");
    cy.get("#question-page .option").eq(0).find("input[type=checkbox]").check();
    cy.get("#question-page [data-record-save]").click();
    cy.toast("Question created");
    cy.location("pathname").should("match", /^\/admin\/questions\/(?!new)[^/]+$/);
    cy.get("#question-page h1").should("contain", `${cat} first`).and("contain", "Choices");
    cy.get("#aq-type").should("be.disabled");

    // From the list: a typed-answer question, its category chosen.
    cy.visit("/admin/questions");
    cy.contains("button", "+ New question").click();
    cy.get("#aq-type").select("User Input");
    cy.get('#question-page [data-editor="question"]').type(`${cat} second`);
    cy.get("#question-page .record-actions").should("contain", "Choose a category");
    cy.get("#aq-category").select(cat);
    cy.get('#question-page input[aria-label="Answer 1"]').type("forty-two");
    cy.get("#question-page [data-record-save]").click();
    cy.toast("Question created");
    cy.get("#question-page h1").should("contain", `${cat} second`).and("contain", "User Input");

    cy.visit(`/admin/categories/${encodeURIComponent(cat)}/questions`);
    cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 2);
  });

  it("imports questions from a CSV file, from the list and from a category's page", () => {
    const cat = uid("Imp");
    const csvFile = (text) => ({ contents: Cypress.Buffer.from(text), fileName: "questions.csv", mimeType: "text/csv" });
    cy.loginAdmin();
    cy.seedCategory(cat);

    // From the list: the category is chosen in the dialog.
    cy.visit("/admin/questions");
    search(QS, cat);
    cy.get(QS).find("tbody tr.dt-row").should("have.length", 0);
    cy.contains("button", "Import CSV").click();
    cy.get("#questionImportModal[open]").within(() => {
      cy.contains("h3", "Import questions into a category");
      cy.contains("a", "Download the template").should("have.attr", "href").and("match", /^\/static\/templates\/questions\.csv/);
      cy.contains("button", "Import questions").should("be.disabled");
      cy.get("#question-import-target").select(cat);
      cy.get("input[type=file]").selectFile(csvFile(`question,option_1,option_2,correct\n${cat} one,a,b,1\n${cat} two,a,b,2\n`), { force: true });
      cy.contains("button", "Import questions").click();
      cy.contains(".import-summary", "2 questions imported");
      cy.contains(".dlg-foot button", "Close").click();
    });
    cy.get(QS).find("tbody tr.dt-row").should("have.length", 2);

    // From the category's page: into that category, no choice offered.
    cy.visit(`/admin/categories/${encodeURIComponent(cat)}/questions`);
    cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 2);
    cy.get("#category-page").contains("button", "Import CSV").click();
    cy.get("#questionImportModal[open]").within(() => {
      cy.contains("h3", `Import questions into ${cat}`);
      cy.get("#question-import-target").should("not.be.visible");
      cy.get("input[type=file]").selectFile(csvFile(`question,type,answer_1\n${cat} typed,User Input,yes\n`), { force: true });
      cy.contains("button", "Import questions").click();
      cy.contains(".import-summary", "1 question");
      cy.contains(".dlg-foot button", "Close").click();
    });
    cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 3);
    cy.get("#category-page h1").should("not.contain", "Loading");
    cy.get("#category-page .studio-tabs .count").should("have.text", "3");

    // Export: the category's questions, in the template's columns, and the
    // list as narrowed by its search.
    const downloads = Cypress.config("downloadsFolder");
    cy.get("#category-page").contains("button", "Export CSV").click();
    cy.readFile(`${downloads}/questions-${cat}.csv`).then((text) => {
      const lines = text.trim().split("\n");
      expect(lines[0]).to.match(/^question,type,mark,difficulty,option_1,.*,help_link,category$/);
      expect(lines).to.have.length(4);
      expect(text).to.contain(`${cat} one`).and.contain(`${cat} typed,User Input`);
    });
    cy.visit("/admin/questions");
    search(QS, `${cat} t`);
    cy.get(QS).find("tbody tr.dt-row").should("have.length", 2);
    cy.contains("button", "Export CSV").click();
    cy.readFile(`${downloads}/questions.csv`).then((text) => {
      expect(text.trim().split("\n")).to.have.length(3);
      expect(text).to.contain(`${cat} two`).and.contain(`${cat} typed`).and.not.contain(`${cat} one`);
    });
  });

  it("archives, brings back and deletes many questions at a time", () => {
    const cat = uid("Bulk");
    cy.loginAdmin();
    cy.seedCategory(cat);
    cy.seedQuestions([1, 2, 3, 4].map((i) => choice(cat, `${cat} q${i}`, 1)));
    const rows = () => cy.get(QS).find("tbody tr.dt-row");
    const tick = (text) => rowOf(QS, text).find("td.dt-sel input").check();
    const selbar = () => cy.get(QS).find(".dt-selbar");

    cy.visit("/admin/questions");
    search(QS, cat);
    rows().should("have.length", 4);
    selbar().should("not.be.visible");

    // Tick two: the bar counts them; ticking does not open the row.
    tick(`${cat} q1`);
    tick(`${cat} q2`);
    cy.location("pathname").should("eq", "/admin/questions");
    selbar().should("contain", "2 selected");
    cy.get(QS).find("thead [data-a=pickall]").should("have.prop", "indeterminate", true);
    selbar().contains("button", "Archive").click();
    cy.archiveDialog().should("contain", "Archive 2 questions").and("contain", "Nothing is deleted");
    cy.answerArchive("Archive");
    cy.toast("Archived 2 questions");
    rows().should("have.length", 2);
    selbar().should("not.be.visible");

    // In the Archived view: tick every row of the page, and bring them back.
    cy.get(QS).find(".dt-archived").click();
    rows().should("have.length", 2);
    cy.get(QS).find("thead [data-a=pickall]").check();
    selbar().should("contain", "2 selected").contains("button", "Unarchive").click();
    cy.answerArchive("Unarchive");
    cy.toast("Unarchived 2 questions");
    cy.get(QS).find(".dt-archived").click();
    rows().should("have.length", 4);

    // Delete asks first, and can archive instead.
    tick(`${cat} q3`);
    tick(`${cat} q4`);
    selbar().contains("button", "Delete").click();
    cy.deleteDialog().should("contain", "Delete 2 questions").and("contain", "removes them for good");
    cy.answerDelete("Archive instead");
    cy.toast("Archived 2 questions");
    rows().should("have.length", 2);
    cy.get(QS).find("thead [data-a=pickall]").check();
    selbar().contains("button", "Delete").click();
    cy.answerDelete("Delete");
    cy.toast("Deleted 2 questions");
    rows().should("have.length", 0);

    // On a category's page: its archived questions are among the rows.
    cy.visit(`/admin/categories/${encodeURIComponent(cat)}/questions`);
    cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 2);
    cy.get(CAT_QS).find("thead [data-a=pickall]").check();
    cy.get(CAT_QS).find(".dt-selbar").should("contain", "2 selected").contains("button", "Delete").click();
    cy.deleteDialog().should("not.contain", "Archive instead");
    cy.answerDelete("Delete");
    cy.toast("Deleted 2 questions");
    cy.get(CAT_QS).find("tbody tr.dt-row").should("have.length", 0);
    cy.get("#category-page .studio-tabs .count").should("not.be.visible");
  });

  it("archives, brings back and deletes many categories at a time, with their questions", () => {
    const stem = uid("Bulk cat"), one = `${stem} A`, two = `${stem} B`;
    cy.loginAdmin();
    [one, two].forEach((c, i) => {
      cy.seedCategory(c);
      cy.seedQuestions([...Array(i + 1)].map((_, j) => choice(c, `${c} q${j}`, 1)));
    });
    const rows = () => cy.get(CATS).find("tbody tr.dt-row");
    cy.visit("/admin/categories");
    search(CATS, stem);
    rowOf(CATS, one).find("td.dt-sel input").check();
    rowOf(CATS, two).find("td.dt-sel input").check();
    cy.get(CATS).find(".dt-selbar").should("contain", "2 selected").contains("button", "Archive").click();
    // It says how many, and the questions archived with them.
    cy.archiveDialog().should("contain", "Archive 2 question categories").and("contain", "3 questions");
    cy.answerArchive("Archive");
    cy.toast("Archived 2 question categories");
    cy.get(CATS).find("tbody").should("not.contain", one).and("not.contain", two);

    cy.get(CATS).find(".dt-archived").click();
    rowOf(CATS, one).find("td.dt-sel input").check();
    rowOf(CATS, two).find("td.dt-sel input").check();
    cy.get(CATS).find(".dt-selbar").contains("button", "Delete").click();
    cy.deleteDialog().should("contain", "Delete 2 question categories").and("contain", "3 questions")
      .find(".dlg-foot").should("not.contain", "Archive instead");
    cy.answerDelete("Delete");
    cy.toast("Deleted 2 question categories");
    cy.sql("SELECT COUNT(*)::int AS n FROM questions WHERE category_id = ANY($1)", [[one, two]]).its("0.n").should("eq", 0);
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
