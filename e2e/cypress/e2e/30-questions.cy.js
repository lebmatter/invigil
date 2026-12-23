// The studio's Questions section: categories, generating drafts with AI,
// approving them and saving them to the bank. The AI provider is the
// runner's fake (e2e/runner/fakeai.go).
import { uid, choice, typed } from "../support/commands";
import {
  newStaff,
  clearDraft,
  panel,
  pickCategory,
  openQuestions,
  generate,
  editor,
  closeEditor,
  expectError,
  questionRows,
} from "../support/questions";

// searchForNothing leaves the category list showing the (empty) result of a
// search, and waits for the search to have answered.
function searchForNothing() {
  cy.intercept("POST", "/api/studio/search_categories").as("search");
  cy.get('input[aria-label="Search categories"]').type(uid("no-such"));
  cy.wait("@search").its("response.body.message").should("deep.equal", []);
  panel("Categories").contains("No categories found");
}

describe("question categories", () => {
  let manager;
  before(() => {
    newStaff("catmgr").then((who) => (manager = who));
  });

  describe("as an admin", () => {
    beforeEach(() => {
      cy.loginAdmin();
      clearDraft();
    });
    afterEach(() => {
      // The admin is shared with other specs: leave no draft behind. The
      // page saves its draft half a second late, so leave the page first.
      cy.window().then((w) => w.location.replace("about:blank"));
      clearDraft();
    });

    it("creates a category from the dialog and selects it", () => {
      const cat = uid("Cat");
      openQuestions();
      cy.contains("section.view:visible button", "+ New category").click();
      cy.get("#newCategoryModal[open] #new-category-name").type(cat);
      cy.get("#newCategoryModal[open]").contains("button", "Create category").click();
      cy.toast("Category created");
      panel("Categories").find(`.item:contains("${cat}")`).should("have.length", 1).and("have.class", "active");
      cy.sql("SELECT id FROM question_categories WHERE id = $1", [cat]).should("have.length", 1);
    });

    // With a search showing, the list on screen is the search's result.
    it("creates a category from the dialog and selects it (while a search is showing)", () => {
      const cat = uid("Cat");
      openQuestions();
      // Nothing to generate into until a category is selected.
      panel("Generated").contains("button", "+ Generate").should("be.disabled");
      searchForNothing();

      cy.contains("section.view:visible button", "+ New category").click();
      cy.get("#newCategoryModal[open]").within(() => {
        cy.contains("button", "Create category").should("be.disabled");
        cy.get("#new-category-name").type(cat);
        cy.contains("button", "Create category").should("be.enabled").click();
      });
      cy.toast("Category created");
      cy.get("#newCategoryModal").should("not.have.attr", "open");

      panel("Categories").find(`.item:contains("${cat}")`).should("have.length", 1).and("have.class", "active").and("contain", "0 questions");
      panel("Approved").contains("No questions");
      panel("Generated").contains("button", "+ Generate").should("be.enabled");
      cy.sql("SELECT id, team_id FROM question_categories WHERE id = $1", [cat]).should("deep.equal", [{ id: cat, team_id: null }]);
    });
  });

  describe("as a manager", () => {
    beforeEach(() => {
      cy.login(manager);
      clearDraft();
    });

    it("creates a category with the Enter key", () => {
      const cat = uid("Cat");
      openQuestions();
      // Under a search, for the reason given in the skipped test above.
      searchForNothing();
      cy.contains("section.view:visible button", "+ New category").click();
      cy.get("#newCategoryModal[open] #new-category-name").type(cat + "{enter}");
      cy.toast("Category created");
      panel("Categories").contains(".item.active", cat);
      cy.sql("SELECT id FROM question_categories WHERE id = $1", [cat]).should("have.length", 1);
    });

    it("refuses a second category of the same name", () => {
      const cat = uid("Cat");
      cy.seedCategory(cat);
      openQuestions();
      cy.contains("section.view:visible button", "+ New category").click();
      cy.get("#newCategoryModal[open]").within(() => {
        cy.get("#new-category-name").type(cat);
        cy.contains("button", "Create category").click();
      });
      expectError(`A category named ${cat} already exists`);
      cy.sql("SELECT id FROM question_categories WHERE id = $1", [cat]).should("have.length", 1);
    });

    it("searches categories by name", () => {
      const token = uid("Find");
      const one = `${token} Equity`;
      const two = `${token} Options`;
      const other = uid("Elsewhere");
      cy.seedCategory(one);
      cy.seedCategory(two);
      cy.seedCategory(other);
      openQuestions();

      cy.get('input[aria-label="Search categories"]').type(token);
      panel("Categories")
        .find(".item .item-title")
        .should(($t) => {
          expect($t.toArray().map((e) => e.textContent).sort()).to.deep.equal([one, two]);
        });

      // Narrower: one of the two. The match is not case sensitive.
      cy.get('input[aria-label="Search categories"]').clear().type(`${token} options`.toLowerCase());
      panel("Categories").find(".item .item-title").should("have.length", 1).and("have.text", two);

      cy.get('input[aria-label="Search categories"]').clear().type(uid("nothing-like-this"));
      panel("Categories").find(".item").should("not.exist");
      panel("Categories").contains("No categories found");

      // An empty search brings the list back.
      cy.get('input[aria-label="Search categories"]').clear();
      panel("Categories").contains(".item .item-title", other);
    });

    it("shows how many questions each category holds, and the questions of the selected one", () => {
      const full = uid("Cat");
      const empty = uid("Cat");
      cy.seedCategory(full);
      cy.seedCategory(empty);
      cy.seedQuestions([choice(full, "First seeded question"), choice(full, "Second seeded question"), typed(full, "Third seeded question", "42")]);

      openQuestions();
      cy.get('input[aria-label="Search categories"]').type(empty);
      panel("Categories").contains(".item", empty).should("contain", "0 questions");

      pickCategory(full);
      panel("Categories").contains(".item", full).should("contain", "3 questions");
      panel("Approved")
        .find(".item")
        .should("have.length", 3)
        .and(($items) => {
          const text = $items.text();
          expect(text).to.contain("First seeded question");
          expect(text).to.contain("Second seeded question");
          expect(text).to.contain("Third seeded question");
          expect(text).not.to.contain("Not saved");
        });
      panel("Approved").contains(".item", "Third seeded question").should("contain", "User Input");
      panel("Approved").contains("button", "Save all (3)");

      // Another category: its own (empty) list replaces the first.
      pickCategory(empty);
      panel("Approved").find(".item").should("not.exist");
      panel("Approved").contains("No questions");
    });

    it("deletes a category with its questions through the API (the studio has no button for it)", () => {
      const cat = uid("Cat");
      cy.seedCategory(cat);
      cy.seedQuestions([choice(cat, "Doomed question")]);
      cy.api("studio.delete_category", { name: cat }).should("deep.equal", { ok: true });
      cy.sql("SELECT id FROM question_categories WHERE id = $1", [cat]).should("have.length", 0);
      cy.sql("SELECT id FROM questions WHERE category_id = $1", [cat]).should("have.length", 0);
      cy.api("studio.delete_category", { name: cat }, { raw: true }).its("status").should("eq", 404);
    });
  });
});

describe("generating questions with AI", () => {
  let manager;
  before(() => {
    newStaff("genmgr").then((who) => (manager = who));
  });
  beforeEach(() => {
    cy.login(manager);
    clearDraft();
  });

  it("generates choice drafts with the count, mark and difficulty asked for", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    cy.intercept("POST", "/api/studio/generate_questions").as("generate");

    panel("Generated").contains("Nothing generated yet");
    panel("Generated").contains("button", "+ Generate").click();
    cy.get("#generateQuestionsModal[open]").within(() => {
      cy.get("#gen-category").should("have.value", cat).and("be.disabled");
      // Without a topic or a file there is nothing to ask for.
      cy.contains("button", "Generate questions").should("be.disabled");
      cy.get("#gen-count").type("{selectall}3");
      cy.get("#gen-mark").type("{selectall}2");
      cy.contains('[aria-label="Difficulty"] button', "Hard").click().should("have.attr", "aria-pressed", "true");
      cy.contains('[aria-label="Question type"] button', "Choices").should("have.attr", "aria-pressed", "true");
      cy.get("#gen-prompt").type("Order types on an exchange");
      cy.contains("button", "Generate questions").should("be.enabled").click();
    });

    cy.wait("@generate").then(({ request }) => {
      expect(request.body).to.include({ category: cat, count: 3, mark: 2, difficulty: "Hard", question_type: "Choices" });
      expect(request.body.prompt).to.eq("Order types on an exchange");
    });
    cy.get("#generateQuestionsModal").should("not.have.attr", "open");

    panel("Generated").find("h2 .count").should("have.text", "3");
    panel("Generated")
      .find(".item")
      .should("have.length", 3)
      .each(($item, i) => {
        expect($item.find(".item-title").text()).to.eq(`E2E generated question ${i + 1}`);
        expect($item.find(".badge").text()).to.eq("Hard");
        expect($item.text()).to.contain("Choices");
      });

    // The draft opens in the editor with what the provider wrote.
    panel("Generated").contains(".item", "E2E generated question 2").click();
    editor().within(() => {
      cy.contains("h3", "Question").should("contain", "Not saved");
      cy.get('[x-ref="questionEditor"]').should("have.text", "E2E generated question 2");
      cy.contains('[aria-label="Difficulty"] button', "Hard").should("have.attr", "aria-pressed", "true");
      cy.get("#q-mark").should("have.value", "2");
      cy.get("#q-type").should("have.value", "Choices").and("be.disabled");
      cy.get('input[aria-label="Option 1"]').should("have.value", "Right answer 2");
      cy.get('input[aria-label="Option 1 is correct"]').should("be.checked");
      cy.get('input[aria-label="Option 2"]').should("have.value", "Wrong answer 2-a");
      cy.get('input[aria-label="Option 2 is correct"]').should("not.be.checked");
      cy.get('input[aria-label="Explanation for option 1"]').should("have.value", "Because it is right.");
      cy.get('input[aria-label="Option 4"]').should("have.value", "Wrong answer 2-c");
    });
    closeEditor();

    // Nothing reaches the bank until a draft is approved and saved.
    questionRows(cat).should("have.length", 0);
  });

  it("generates typed-answer drafts", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 2, type: "User Input", difficulty: "Simple", prompt: "Settlement cycles" });

    panel("Generated")
      .find(".item")
      .should("have.length", 2)
      .each(($item) => {
        expect($item.text()).to.contain("User Input");
        expect($item.find(".badge").text()).to.eq("Simple");
      });

    panel("Generated").contains(".item", "E2E generated question 1").click();
    editor().within(() => {
      cy.get("#q-type").should("have.value", "User Input");
      cy.get('input[aria-label="Answer 1"]').should("have.value", "answer 1");
      cy.get('[x-ref="explanationEditor"]').should("have.text", "The accepted answer.");
      // A typed question has no options to tick.
      cy.get('input[aria-label="Option 1"]').should("not.exist");
    });
    closeEditor();
  });

  it("generates from an uploaded source file alone, and refuses other file types", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    cy.intercept("POST", "/api/studio/generate_questions").as("generate");

    panel("Generated").contains("button", "+ Generate").click();
    cy.get("#generateQuestionsModal[open]").within(() => {
      cy.get('input[type="file"]').selectFile(
        { contents: Cypress.Buffer.from("%PDF-1.4 not a text file"), fileName: "notes.pdf", mimeType: "application/pdf" },
        { force: true }
      );
      cy.contains("Only .txt and .csv files are supported.");
      cy.contains("button", "Generate questions").should("be.disabled");

      cy.get('input[type="file"]').selectFile(
        { contents: Cypress.Buffer.from("A circuit breaker halts trading."), fileName: "notes.txt", mimeType: "text/plain" },
        { force: true }
      );
      cy.contains(".drop strong", "notes.txt");
      cy.contains(".drop", "32 B");
      cy.contains("Only .txt and .csv files are supported.").should("not.exist");

      // Removing the file takes the source away again.
      cy.get('button[aria-label="Remove file"]').click();
      cy.contains(".drop", "Drop a .txt or .csv file, or click to browse");
      cy.contains("button", "Generate questions").should("be.disabled");

      cy.get('input[type="file"]').selectFile(
        { contents: Cypress.Buffer.from("topic,detail\nmargin,initial and maintenance"), fileName: "topics.csv", mimeType: "text/csv" },
        { force: true }
      );
      cy.contains(".drop strong", "topics.csv");
      cy.get("#gen-count").type("{selectall}1");
      // The file is enough: no topic was typed.
      cy.get("#gen-prompt").should("have.value", "");
      cy.contains("button", "Generate questions").should("be.enabled").click();
    });

    cy.wait("@generate").then(({ request, response }) => {
      expect(request.body.file_content).to.eq("topic,detail\nmargin,initial and maintenance");
      expect(request.body.prompt).to.eq("");
      expect(response.statusCode).to.eq(200);
    });
    panel("Generated").find(".item").should("have.length", 1).and("contain", "E2E generated question 1");
  });

  it("shows the provider's failure as an error and generates nothing", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 2, prompt: "E2E-FAIL please" });
    expectError("The AI provider returned an error (HTTP 500). Please try again.");
    panel("Generated").find(".item").should("not.exist");
    panel("Generated").contains("Nothing generated yet");

    // The page recovers: the next request works.
    generate({ count: 1, prompt: "Something that works" });
    panel("Generated").find(".item").should("have.length", 1);
  });

  it("refuses a count the server does not allow", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 21, prompt: "Too many" });
    expectError("Number of questions must be between 1 and 20");
    panel("Generated").find(".item").should("not.exist");
  });

  it("regenerates one draft from the editor and leaves the others alone", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 3, mark: 4, difficulty: "Medium", prompt: "Corporate actions" });
    panel("Generated").find(".item").should("have.length", 3);
    cy.intercept("POST", "/api/studio/generate_questions").as("regenerate");

    panel("Generated").contains(".item", "E2E generated question 3").click();
    editor().find('input[aria-label="Option 1"]').should("have.value", "Right answer 3");
    editor().contains("button", "Regenerate").click();
    cy.wait("@regenerate").then(({ request }) => {
      // One question, with the draft's own settings.
      expect(request.body).to.include({ category: cat, count: 1, mark: 4, difficulty: "Medium", question_type: "Choices" });
    });

    // The provider's single answer is "question 1": the third draft became it.
    editor().find('input[aria-label="Option 1"]').should("have.value", "Right answer 1");
    editor().find("#q-mark").should("have.value", "4");
    closeEditor();
    panel("Generated")
      .find(".item .item-title")
      .should(($t) => {
        expect($t.toArray().map((e) => e.textContent)).to.deep.equal([
          "E2E generated question 1",
          "E2E generated question 2",
          "E2E generated question 1",
        ]);
      });
  });

  it("shows the regenerated question's text in the open editor", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 2, prompt: "Corporate actions" });
    panel("Generated").contains(".item", "E2E generated question 2").click();
    editor().find('[x-ref="questionEditor"]').should("have.text", "E2E generated question 2");
    editor().contains("button", "Regenerate").click();
    editor().find('input[aria-label="Option 1"]').should("have.value", "Right answer 1");
    editor().find('[x-ref="questionEditor"]').should("have.text", "E2E generated question 1");
  });
});

describe("approving and saving drafts", () => {
  let manager;
  before(() => {
    newStaff("savemgr").then((who) => (manager = who));
  });
  beforeEach(() => {
    cy.login(manager);
    clearDraft();
  });

  it("approves one draft, then the rest, and saves them all to the bank", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 3, mark: 2, difficulty: "Hard", prompt: "Derivatives" });
    panel("Generated").find(".item").should("have.length", 3);

    panel("Generated").contains(".item", "E2E generated question 2").click();
    editor().contains("button", "Approve").click();
    cy.get("#questionEditorModal").should("not.have.attr", "open");

    panel("Generated").find(".item").should("have.length", 2).and("not.contain", "E2E generated question 2");
    panel("Approved").find(".item").should("have.length", 1).and("contain", "E2E generated question 2").and("contain", "Not saved");
    panel("Approved").contains("button", "Save all (1)");

    panel("Generated").contains("button", "Approve all").click();
    panel("Generated").find(".item").should("not.exist");
    panel("Generated").contains("button", "Approve all").should("not.be.visible");
    panel("Approved").find(".item").should("have.length", 3);
    questionRows(cat).should("have.length", 0);

    panel("Approved").contains("button", "Save all (3)").click();
    cy.toast("3 question(s) saved successfully");
    panel("Approved")
      .find(".item")
      .should(($items) => {
        expect($items).to.have.length(3);
        expect($items.text()).not.to.contain("Not saved");
        expect($items.find('.badge:contains("Saved")')).to.have.length(3);
      });

    cy.sql("SELECT id FROM users WHERE email = $1", [manager]).then(([user]) => {
      questionRows(cat).then((rows) => {
        expect(rows.map((r) => r.question)).to.deep.equal(["E2E generated question 1", "E2E generated question 2", "E2E generated question 3"]);
        rows.forEach((r, i) => {
          expect(r).to.include({ type: "Choices", mark: 2, difficulty: "Hard", multiple: false, created_by: user.id });
          expect(r.option_1).to.eq(`Right answer ${i + 1}`);
          expect(r.is_correct_1).to.eq(true);
          expect([r.is_correct_2, r.is_correct_3, r.is_correct_4]).to.deep.equal([false, false, false]);
          expect(r.explanation_1).to.eq("Because it is right.");
        });
      });
    });

    // Saving again has nothing new to send.
    panel("Approved").contains("button", "Save all (3)").click();
    cy.toast("No new questions to save");
    questionRows(cat).should("have.length", 3);

    // After a reload the category lists them, with its count.
    cy.reload();
    pickCategory(cat);
    panel("Categories").contains(".item", cat).should("contain", "3 questions");
    panel("Approved").find(".item").should("have.length", 3);
  });

  it("saves a draft as edited in the review: text, options, the correct one, explanations, difficulty and mark", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 1, mark: 1, difficulty: "Simple", prompt: "Stop-loss orders" });

    panel("Generated").contains(".item", "E2E generated question 1").click();
    editor().within(() => {
      cy.get('[x-ref="questionEditor"]').should("have.text", "E2E generated question 1").clear().type("What does a stop-loss order do?");
      cy.contains('[aria-label="Difficulty"] button', "Medium").click();
      cy.get("#q-mark").type("{selectall}5");
      cy.get('input[aria-label="Option 1"]').clear().type("Guarantees a profit");
      cy.get('input[aria-label="Explanation for option 1"]').clear().type("Nothing guarantees a profit.");
      cy.get('input[aria-label="Option 1 is correct"]').uncheck();
      cy.get('input[aria-label="Option 3"]').clear().type("Limits a loss");
      cy.get('input[aria-label="Explanation for option 3"]').clear().type("It exits the position at a set price.");
      cy.get('input[aria-label="Option 3 is correct"]').check();
      cy.get(".option.correct").should("have.length", 1).find('input[aria-label="Option 3"]');
      cy.contains("button", "Approve").click();
    });

    panel("Approved").find(".item").should("have.length", 1).and("contain", "What does a stop-loss order do?").and("contain", "Medium");
    panel("Approved").contains("button", "Save all (1)").click();
    cy.toast("1 question(s) saved successfully");

    questionRows(cat).then((rows) => {
      expect(rows).to.have.length(1);
      expect(rows[0]).to.include({
        question: "What does a stop-loss order do?",
        difficulty: "Medium",
        mark: 5,
        option_1: "Guarantees a profit",
        explanation_1: "Nothing guarantees a profit.",
        is_correct_1: false,
        option_3: "Limits a loss",
        explanation_3: "It exits the position at a set price.",
        is_correct_3: true,
        multiple: false,
      });
    });
  });

  it("edits an approved draft before it is saved, and removes one so it is never saved", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 3, prompt: "Indices" });
    panel("Generated").contains("button", "Approve all").click();
    panel("Approved").find(".item").should("have.length", 3);

    // An unsaved question's button says so: the change stays in the draft.
    panel("Approved").contains(".item", "E2E generated question 1").click();
    editor().within(() => {
      cy.contains("h3", "Question").should("contain", "Not saved");
      cy.get('input[aria-label="Option 2"]').clear().type("An edited wrong answer");
      cy.contains("button", "Save changes").click();
    });
    cy.toast("Changes saved locally");
    closeEditor();
    questionRows(cat).should("have.length", 0);

    panel("Approved").contains(".item", "E2E generated question 2").click();
    editor().contains("button", "Remove").click();
    cy.get("#questionEditorModal").should("not.have.attr", "open");
    panel("Approved").find(".item").should("have.length", 2).and("not.contain", "E2E generated question 2");

    panel("Approved").contains("button", "Save all (2)").click();
    cy.toast("2 question(s) saved successfully");
    questionRows(cat).then((rows) => {
      expect(rows.map((r) => r.question)).to.deep.equal(["E2E generated question 1", "E2E generated question 3"]);
      expect(rows[0].option_2).to.eq("An edited wrong answer");
    });
  });

  it("keeps the drafts, the approved list and the category across a reload", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 3, difficulty: "Medium", prompt: "A topic to remember" });
    panel("Generated").find(".item").should("have.length", 3);

    cy.intercept("POST", "/api/studio/set_cached_state").as("persist");
    panel("Generated").contains(".item", "E2E generated question 3").click();
    editor().contains("button", "Approve").click();
    cy.wait("@persist").its("response.statusCode").should("eq", 200);

    cy.reload();
    panel("Generated")
      .find(".item .item-title")
      .should(($t) => {
        expect($t.toArray().map((e) => e.textContent)).to.deep.equal(["E2E generated question 1", "E2E generated question 2"]);
      });
    panel("Approved").find(".item").should("have.length", 1).and("contain", "E2E generated question 3").and("contain", "Not saved");
    panel("Categories").contains(".item.active", cat);
    // The dialog remembers what was asked for, too.
    panel("Generated").contains("button", "+ Generate").should("be.enabled").click();
    cy.get("#generateQuestionsModal[open]").within(() => {
      cy.get("#gen-category").should("have.value", cat);
      cy.get("#gen-count").should("have.value", "3");
      cy.get("#gen-prompt").should("have.value", "A topic to remember");
      cy.contains('[aria-label="Difficulty"] button', "Medium").should("have.attr", "aria-pressed", "true");
    });

    // The draft is the user's own: nothing was saved to the bank.
    questionRows(cat).should("have.length", 0);
    cy.api("studio.get_cached_state").then((state) => {
      expect(state.category).to.eq(cat);
      expect(state.generatedQuestions).to.have.length(2);
      expect(state.approvedQuestions).to.have.length(1);
    });
  });

  it("does not save a choice question with no correct option, and saves the valid ones beside it", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 2, prompt: "Validation" });

    panel("Generated").contains(".item", "E2E generated question 1").click();
    editor().find('input[aria-label="Option 1 is correct"]').uncheck();
    editor().find(".option.correct").should("not.exist");
    editor().contains("button", "Approve").click();
    panel("Generated").contains("button", "Approve all").click();
    cy.intercept("POST", "/api/studio/save_questions").as("save");

    panel("Approved").contains("button", "Save all (2)").click();
    cy.wait("@save").then(({ response }) => {
      expect(response.body.message.created).to.eq(1);
      expect(response.body.message.failed).to.have.length(1);
      expect(response.body.message.failed[0].error).to.eq("At least one option must be correct for this question");
    });
    cy.toast("1 question(s) saved successfully. 1 failed.");
    questionRows(cat).then((rows) => {
      expect(rows.map((r) => r.question)).to.deep.equal(["E2E generated question 2"]);
    });
  });

  it("does not save a question with duplicate options or a mark of zero", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 2, prompt: "Validation" });

    panel("Generated").contains(".item", "E2E generated question 1").click();
    editor().find('input[aria-label="Option 2"]').clear().type("Right answer 1");
    editor().contains("button", "Approve").click();
    panel("Generated").contains(".item", "E2E generated question 2").click();
    editor().find("#q-mark").type("{selectall}0");
    editor().contains("button", "Approve").click();
    cy.intercept("POST", "/api/studio/save_questions").as("save");

    panel("Approved").contains("button", "Save all (2)").click();
    cy.wait("@save").then(({ response }) => {
      expect(response.body.message.created).to.eq(0);
      expect(response.body.message.failed.map((f) => f.error)).to.deep.equal([
        "Duplicate options found for this question",
        "Mark must be at least 1",
      ]);
    });
    cy.toast("0 question(s) saved successfully. 2 failed.");
    panel("Approved")
      .find(".item")
      .should(($items) => {
        expect($items).to.have.length(2);
        expect($items.find('.badge:contains("Not saved")')).to.have.length(2);
      });
    questionRows(cat).should("have.length", 0);
  });

  it("updates the category's question count when questions are saved", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 2, prompt: "Counting" });
    panel("Generated").contains("button", "Approve all").click();
    panel("Approved").contains("button", "Save all (2)").click();
    cy.toast("2 question(s) saved successfully");
    panel("Categories").contains(".item", cat).should("contain", "2 questions");
  });

  it("an admin generates, approves and saves as well", () => {
    const cat = uid("Cat");
    cy.loginAdmin();
    clearDraft();
    cy.seedCategory(cat);
    openQuestions(cat);
    generate({ count: 1, type: "User Input", prompt: "Admin's topic" });
    panel("Generated").contains("button", "Approve all").click();
    panel("Approved").contains("button", "Save all (1)").click();
    cy.toast("1 question(s) saved successfully");
    questionRows(cat).then((rows) => {
      expect(rows).to.have.length(1);
      expect(rows[0]).to.include({ type: "User Input", question: "E2E generated question 1", possibility_1: "answer 1" });
    });
    // Leave the shared admin without a draft (see "as an admin" above).
    cy.window().then((w) => w.location.replace("about:blank"));
    clearDraft();
  });
});

describe("importing questions from a CSV file", () => {
  let manager;
  before(() => {
    newStaff("impmgr").then((who) => (manager = who));
  });
  beforeEach(() => {
    cy.login(manager);
    clearDraft();
  });

  const csvFile = (text) => ({ contents: Cypress.Buffer.from(text), fileName: "questions.csv", mimeType: "text/csv" });
  const dialog = () => cy.get("#questionImportModal[open]");
  const pick = (text) => dialog().find("input[type=file]").selectFile(csvFile(text), { force: true });

  it("imports the downloadable template into the selected category", () => {
    const cat = uid("Imp");
    cy.api("studio.create_category", { title: cat });
    openQuestions(cat);
    panel("Approved").contains("button", "Import CSV").click();
    dialog().contains("h3", cat);
    dialog().contains("button", "Import questions").should("be.disabled");
    dialog()
      .contains("a", "Download the template")
      .should("have.attr", "href").and("match", /^\/static\/templates\/questions\.csv\?v=/)
      .then((href) => cy.request(href).its("body"))
      .then((template) => {
        pick(template);
        dialog().contains("strong", "questions.csv");
        dialog().contains("button", "Import questions").click();
      });
    cy.toast("3 questions imported");
    dialog().contains(".import-summary", "3 questions imported");
    dialog().find(".dlg-foot").contains("button", "Close").click();

    panel("Approved").find("h2 .count").should("have.text", "3");
    questionRows(cat).then((rows) => {
      expect(rows.map((r) => r.question)).to.deep.eq([
        "What is the capital of France?",
        "What is the chemical symbol for water?",
        "Which of these are prime numbers?",
      ]);
      expect(rows[2].multiple).to.eq(true);
      expect(rows[1].type).to.eq("User Input");
    });
  });

  it("lists the rows to fix and imports nothing when any row is wrong", () => {
    const cat = uid("Imp");
    cy.api("studio.create_category", { title: cat });
    openQuestions(cat);
    panel("Approved").contains("button", "Import CSV").click();

    pick("question,option_1,option_2,correct\nFine,a,b,1\nNo answer,a,b,\nSame,x,x,1\n");
    dialog().contains("button", "Import questions").click();
    dialog().contains(".import-error", "Nothing was imported").should(($p) => {
      expect($p.text().replace(/\s+/g, " ")).to.contain("2 of 3 rows need fixing");
    });
    dialog().find("tbody tr").should("have.length", 2);
    dialog().find("tbody tr").eq(0).find("td").first().should("have.text", "3");
    dialog().find("tbody tr").eq(1).find("td").last().should("have.text", "Duplicate options found for this question");
    questionRows(cat).should("have.length", 0);

    // A file the server cannot read says why.
    pick("prompt,answer\nQ,A\n");
    dialog().contains("button", "Import questions").click();
    dialog().find("[role=alert]").should("be.visible").and("contain", "one must be \"question\"");

    // A file that is not CSV is not sent.
    dialog().find("input[type=file]").selectFile({ contents: Cypress.Buffer.from("x"), fileName: "q.txt" }, { force: true });
    dialog().find("[role=alert]").should("have.text", "Choose a .csv file");
    dialog().contains("button", "Import questions").should("be.disabled");
  });
});
