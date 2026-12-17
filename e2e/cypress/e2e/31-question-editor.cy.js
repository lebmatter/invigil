// The question editor on questions already in the bank: updating a
// question, the server's validation, the Help text tab and the Images tab.
import { uid, choice, typed } from "../support/commands";
import { newStaff, clearDraft, panel, pickCategory, openQuestions, editor, editorTab, closeEditor, expectError, pngFile } from "../support/questions";

// seedOne makes a category holding one question and yields the category.
function seedOne(build) {
  const cat = uid("Cat");
  cy.seedCategory(cat);
  cy.seedQuestions([build(cat)]);
  return cat;
}

// openSaved opens the Questions section on a category and a saved question
// of it in the editor.
function openSaved(cat, text) {
  openQuestions(cat);
  panel("Approved").contains(".item", text).click();
  editor().contains("h3", "Question").find(".badge").should("have.text", "Saved");
}

// update presses Update and yields the server's reply.
function update() {
  cy.intercept("POST", "/api/studio/update_question").as("update");
  editor().contains(".dlg-foot button", "Update").click();
  return cy.wait("@update");
}

function theQuestion(cat) {
  return cy.sql("SELECT * FROM questions WHERE category_id = $1", [cat]).then((rows) => {
    expect(rows, "questions in the category").to.have.length(1);
    return rows[0];
  });
}

describe("updating a saved question", () => {
  let manager;
  before(() => {
    newStaff("edmgr").then((who) => (manager = who));
  });
  beforeEach(() => {
    cy.login(manager);
    clearDraft();
  });

  it("updates the text, options, correct flags, explanations, difficulty and mark", () => {
    const cat = seedOne((c) => choice(c, "What is a rights issue?", 1));
    openSaved(cat, "What is a rights issue?");

    editor().within(() => {
      cy.get('[x-ref="questionEditor"]').should("have.text", "What is a rights issue?").clear().type("What is a bonus issue?");
      cy.contains('[aria-label="Difficulty"] button', "Simple").should("have.attr", "aria-pressed", "true");
      cy.contains('[aria-label="Difficulty"] button', "Hard").click();
      cy.get("#q-mark").should("have.value", "1").type("{selectall}3");
      cy.get('input[aria-label="Option 1"]').should("have.value", "What is a rights issue? - right").clear().type("Free shares to holders");
      cy.get('input[aria-label="Explanation for option 1"]').clear().type("Issued out of reserves.");
      cy.get('input[aria-label="Option 2"]').clear().type("A loan to the company");
      // Two correct options make it a multiple-answer question.
      cy.get('input[aria-label="Option 4"]').clear().type("Shares issued without payment");
      cy.get('input[aria-label="Option 4 is correct"]').check();
      cy.get(".option.correct").should("have.length", 2);
    });
    update().its("response.statusCode").should("eq", 200);
    cy.toast("Question updated");

    theQuestion(cat).then((q) => {
      expect(q).to.include({
        question: "What is a bonus issue?",
        difficulty: "Hard",
        mark: 3,
        option_1: "Free shares to holders",
        explanation_1: "Issued out of reserves.",
        option_2: "A loan to the company",
        option_4: "Shares issued without payment",
        is_correct_1: true,
        is_correct_2: false,
        is_correct_4: true,
        multiple: true,
      });
    });

    // The list behind the editor follows, and so does a fresh page.
    closeEditor();
    panel("Approved").find(".item").should("have.length", 1).and("contain", "What is a bonus issue?").and("contain", "Hard");
    cy.reload();
    pickCategory(cat);
    panel("Approved").contains(".item", "What is a bonus issue?").click();
    editor().within(() => {
      cy.get('[x-ref="questionEditor"]').should("have.text", "What is a bonus issue?");
      cy.get("#q-mark").should("have.value", "3");
      cy.contains('[aria-label="Difficulty"] button', "Hard").should("have.attr", "aria-pressed", "true");
      cy.get('input[aria-label="Option 4 is correct"]').should("be.checked");
      cy.get('input[aria-label="Option 2 is correct"]').should("not.be.checked");
    });
  });

  it("keeps formatting typed with the toolbar and strips scripts", () => {
    const cat = seedOne((c) => choice(c, "Plain question"));
    openSaved(cat, "Plain question");
    // The editor's content is HTML; what is stored is cleaned by the server.
    editor()
      .find('[x-ref="questionEditor"]')
      .should("have.text", "Plain question")
      .then(($el) => {
        $el[0].innerHTML = 'A <b>bold</b> claim<script>window.pwned = 1</script><img src="x" onerror="window.pwned = 1">';
        $el[0].dispatchEvent(new Event("input", { bubbles: true }));
      });
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.question).to.contain("A <b>bold</b> claim");
      expect(q.question).not.to.contain("script");
      expect(q.question).not.to.contain("onerror");
    });
  });

  it("refuses a choice question with no correct option", () => {
    const cat = seedOne((c) => choice(c, "Needs a right answer"));
    openSaved(cat, "Needs a right answer");
    editor().find('input[aria-label="Option 1 is correct"]').should("be.checked").uncheck();
    update().its("response.statusCode").should("eq", 400);
    expectError("At least one option must be correct for this question");
    theQuestion(cat).its("is_correct_1").should("eq", true);
  });

  it("refuses duplicate options, an empty correct option, fewer than two options and a mark of zero", () => {
    const cat = seedOne((c) => choice(c, "Strict question"));
    openSaved(cat, "Strict question");

    editor().find('input[aria-label="Option 2"]').clear().type("Strict question - right");
    update().its("response.statusCode").should("eq", 400);
    expectError("Duplicate options found for this question");

    editor().find('input[aria-label="Option 2"]').clear().type("Strict question - wrong A");
    editor().find('input[aria-label="Option 4"]').clear();
    editor().find('input[aria-label="Option 4 is correct"]').check();
    update().its("response.statusCode").should("eq", 400);
    expectError("An empty option cannot be marked correct");

    editor().find('input[aria-label="Option 4 is correct"]').uncheck();
    editor().find('input[aria-label="Option 1"]').clear();
    update().its("response.statusCode").should("eq", 400);
    expectError("A choice question needs at least two options");

    editor().find('input[aria-label="Option 1"]').type("Strict question - right");
    editor().find("#q-mark").type("{selectall}0");
    update().its("response.statusCode").should("eq", 400);
    expectError("Mark must be at least 1");

    // Nothing of the refused attempts was stored.
    theQuestion(cat).then((q) => {
      expect(q).to.include({ mark: 1, option_1: "Strict question - right", option_2: "Strict question - wrong A", option_4: "Strict question - wrong C" });
    });

    // Put right, the same editor saves.
    editor().find("#q-mark").type("{selectall}2");
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      // The emptied fourth option is gone.
      expect(q).to.include({ mark: 2, option_4: "", is_correct_4: false });
    });
  });

  it("updates the accepted answer of a typed-answer question", () => {
    const cat = seedOne((c) => typed(c, "How many days is T+1?", "1"));
    openSaved(cat, "How many days is T+1?");
    editor().within(() => {
      cy.get("#q-type").should("have.value", "User Input");
      cy.get('input[aria-label="Option 1"]').should("not.exist");
      cy.get('input[aria-label="Answer 1"]').should("have.value", "1").clear().type("one");
    });
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q).to.include({ type: "User Input", possibility_1: "one", possibility_2: "" });
    });
  });

  // BUG (static/js/exam-studio.js:731, removeFromModal): "Remove" on a saved
  // question only takes it out of the list on screen. studio.delete_question
  // is never called (no page script calls it), so the question stays in the
  // bank and is back when the category is opened again. Staff have no way
  // to delete a saved question from the studio.
  it.skip("removes a saved question from the bank", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    cy.seedQuestions([choice(cat, "Stays in the bank"), choice(cat, "Goes away")]);
    openSaved(cat, "Goes away");
    editor().contains("button", "Remove").click();
    panel("Approved").find(".item").should("have.length", 1).and("contain", "Stays in the bank");
    cy.reload();
    pickCategory(cat);
    panel("Approved").find(".item").should("have.length", 1).and("contain", "Stays in the bank");
    cy.sql("SELECT question FROM questions WHERE category_id = $1", [cat]).should("deep.equal", [{ question: "Stays in the bank" }]);
  });

  it("deletes a saved question through the API, which the studio's Remove button does not call", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    cy.seedQuestions([choice(cat, "Stays in the bank"), choice(cat, "Goes away")]);
    cy.sql("SELECT id FROM questions WHERE category_id = $1 AND question = $2", [cat, "Goes away"]).then(([row]) => {
      cy.api("studio.delete_question", { name: row.id }).should("deep.equal", { ok: true });
      cy.api("studio.delete_question", { name: row.id }, { raw: true }).its("status").should("eq", 404);
    });
    openQuestions(cat);
    panel("Approved").find(".item").should("have.length", 1).and("contain", "Stays in the bank");
    panel("Categories").contains(".item", cat).should("contain", "1 questions");
  });
});

describe("the editor's Help text tab", () => {
  let manager;
  before(() => {
    newStaff("helpmgr").then((who) => (manager = who));
  });
  beforeEach(() => {
    cy.login(manager);
    clearDraft();
  });

  it("offers the show-help modes that fit the question type", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    cy.seedQuestions([choice(cat, "A choice question"), typed(cat, "A typed question", "yes")]);

    openSaved(cat, "A choice question");
    editorTab("Help text");
    editor()
      .find("#q-help-show option")
      .should(($o) => {
        expect($o.toArray().map((o) => o.value)).to.deep.equal(["Do not show", "Before question", "After wrong answer", "After any answer"]);
      });
    editor().find("#q-help-show").should("have.value", "Do not show");
    // With help off there is nothing else to fill in.
    editor().find('[aria-label="Help type"]').should("not.exist");
    closeEditor();

    panel("Approved").contains(".item", "A typed question").click();
    editorTab("Help text");
    editor()
      .find("#q-help-show option")
      .should(($o) => {
        // A typed answer is not simply right or wrong on the spot.
        expect($o.toArray().map((o) => o.value)).to.deep.equal(["Do not show", "Before question", "After any answer"]);
      });
  });

  it("requires help text when help is shown as text, then saves it", () => {
    const cat = seedOne((c) => choice(c, "Explain margin"));
    openSaved(cat, "Explain margin");
    editorTab("Help text");
    editor().find("#q-help-show").select("After wrong answer");
    editor().contains('[aria-label="Help type"] button', "Text").should("have.attr", "aria-pressed", "true");
    // A text help has no link field.
    editor().find("#q-help-link").should("not.be.visible");

    update().its("response.statusCode").should("eq", 400);
    expectError("Help text is required when help type is 'Text'");
    theQuestion(cat).its("help_show").should("eq", "Do not show");

    editor().find('[x-ref="helpTextEditor"]').type("Margin is the collateral a broker holds.");
    update().its("response.statusCode").should("eq", 200);
    cy.toast("Question updated");
    theQuestion(cat).then((q) => {
      expect(q).to.include({ help_show: "After wrong answer", help_type: "Text", help_link: "" });
      expect(q.help_text).to.contain("Margin is the collateral a broker holds.");
    });

    // It is there when the question is opened again.
    cy.reload();
    pickCategory(cat);
    panel("Approved").contains(".item", "Explain margin").click();
    editorTab("Help text");
    editor().find('[x-ref="helpTextEditor"]').should("contain", "Margin is the collateral a broker holds.");
  });

  // BUG (templates/partials/exam_studio/questions.html:232-241): the "After
  // wrong answer" <option> is drawn by an x-if template, after x-model has
  // set the select's value. A question saved with that mode therefore opens
  // with the select reading "Do not show" (the help fields below it are
  // shown all the same).
  it.skip("shows 'After wrong answer' as the selected mode when the question is opened again", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    cy.seedQuestions([Object.assign(choice(cat, "Help after a miss"), { help_show: "After wrong answer", help_type: "Text", help_text: "<p>Read this.</p>" })]);
    openSaved(cat, "Help after a miss");
    editorTab("Help text");
    editor().find('[x-ref="helpTextEditor"]').should("have.text", "Read this.");
    editor().find("#q-help-show").should("have.value", "After wrong answer");
  });

  it("shows the saved help mode when the question is opened again", () => {
    const cat = uid("Cat");
    cy.seedCategory(cat);
    cy.seedQuestions([Object.assign(choice(cat, "Help before"), { help_show: "Before question", help_type: "Text", help_text: "<p>Read this.</p>" })]);
    openSaved(cat, "Help before");
    editorTab("Help text");
    editor().find("#q-help-show").should("have.value", "Before question");
    editor().contains('[aria-label="Help type"] button', "Text").should("have.attr", "aria-pressed", "true");
    editor().find('[x-ref="helpTextEditor"]').should("have.text", "Read this.");

    // Switching help off again is saved; the text is kept for later.
    editor().find("#q-help-show").select("Do not show");
    editor().find('[aria-label="Help type"]').should("not.exist");
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.help_show).to.eq("Do not show");
      expect(q.help_text).to.eq("<p>Read this.</p>");
    });
  });

  it("validates a YouTube help link", () => {
    const cat = seedOne((c) => choice(c, "Watch and learn"));
    openSaved(cat, "Watch and learn");
    editorTab("Help text");
    editor().find("#q-help-show").select("Before question");
    editor().contains('[aria-label="Help type"] button', "YouTube Video").click();
    editor().find("#q-help-link").should("be.visible").and("have.attr", "placeholder", "https://www.youtube.com/watch?v=...");
    editor().contains("A YouTube watch, youtu.be or embed link.");
    // The text editor gives way to the link.
    editor().find('[x-ref="helpTextEditor"]').should("not.be.visible");

    update().its("response.statusCode").should("eq", 400);
    expectError("Help URL is required for YouTube Video type");

    editor().find("#q-help-link").type("https://example.com/watch?v=dQw4w9WgXcQ");
    update().its("response.statusCode").should("eq", 400);
    expectError("Invalid YouTube URL. Use youtube.com/watch?v=ID, youtu.be/ID, or youtube.com/embed/ID");
    theQuestion(cat).its("help_show").should("eq", "Do not show");

    editor().find("#q-help-link").clear().type("https://youtu.be/dQw4w9WgXcQ");
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q).to.include({ help_show: "Before question", help_type: "YouTube Video", help_link: "https://youtu.be/dQw4w9WgXcQ" });
    });

    editor().find("#q-help-link").clear().type("https://www.youtube.com/watch?v=dQw4w9WgXcQ");
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).its("help_link").should("eq", "https://www.youtube.com/watch?v=dQw4w9WgXcQ");
  });

  it("validates a Google Slides help link", () => {
    const cat = seedOne((c) => typed(c, "Read the deck", "done"));
    openSaved(cat, "Read the deck");
    editorTab("Help text");
    editor().find("#q-help-show").select("After any answer");
    editor().contains('[aria-label="Help type"] button', "Google Slides").click();
    editor().contains("A Google Slides URL or embed link.");

    update().its("response.statusCode").should("eq", 400);
    expectError("Help URL is required for Google Slides type");

    editor().find("#q-help-link").type("https://slides.example.com/deck/1");
    update().its("response.statusCode").should("eq", 400);
    expectError("Invalid Google Slides URL. Use a URL like docs.google.com/presentation/d/ID/embed");

    const link = "https://docs.google.com/presentation/d/1AbCdEf/embed";
    editor().find("#q-help-link").clear().type(link);
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q).to.include({ help_show: "After any answer", help_type: "Google Slides", help_link: link });
    });
  });

  it("writes help text with AI in the length asked for", () => {
    const cat = seedOne((c) => choice(c, "What is a demat account?"));
    openSaved(cat, "What is a demat account?");
    editorTab("Help text");
    editor().find("#q-help-show").select("Before question");
    cy.intercept("POST", "/api/studio/generate_help_text").as("help");

    editor().contains('[aria-label="Length"] button', "medium").should("have.attr", "aria-pressed", "true");
    editor().contains('[aria-label="Length"] button', "compact").click();
    editor().contains('[aria-label="Length"]', "compact").parent().contains("button", "Generate").click();
    cy.wait("@help").then(({ request, response }) => {
      expect(request.body).to.include({ question: "What is a demat account?", question_type: "Choices", category: cat, text_size: "compact" });
      expect(JSON.parse(request.body.options)).to.have.length(4);
      expect(response.statusCode).to.eq(200);
    });
    cy.toast("Help text generated");
    editor().find('[x-ref="helpTextEditor"]').should("have.text", "E2E generated help text.");

    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.help_show).to.eq("Before question");
      expect(q.help_text).to.eq("<p>E2E generated help text.</p>");
    });
  });

  it("saves up to three quick-quiz rows and validates them", () => {
    const cat = seedOne((c) => choice(c, "Quiz me after"));
    openSaved(cat, "Quiz me after");
    editorTab("Help text");
    editor().find("#q-help-show").select("After any answer");
    editor().find('[x-ref="helpTextEditor"]').type("Read this first.");
    editor().contains("No quiz questions added.");

    const add = () => editor().contains("label", "Quick quiz").parent().contains("button", "+ Add");
    add().click();
    add().click();
    add().click();
    editor().find('input[aria-label^="Quiz question"]').should("have.length", 3);
    // Three is the limit.
    add().should("not.be.visible");

    // Drop the middle one again.
    editor().find('button[aria-label="Remove quiz question"]').eq(1).click();
    editor().find('input[aria-label^="Quiz question"]').should("have.length", 2);
    add().should("be.visible");

    const row = (n) => editor().find(`input[aria-label="Quiz question ${n}"]`).closest(".box");
    row(1).find('input[aria-label="Quiz question 1"]').type("Is margin collateral?");
    row(1).find('input[aria-label="Choice 1"]').type("Yes");
    // The second choice is left empty for now.
    update().its("response.statusCode").should("eq", 400);
    expectError("Quick quiz row 1: choices 1 and 2 are required");
    cy.sql("SELECT COUNT(*)::int AS n FROM question_help_quiz q JOIN questions x ON x.id = q.question_id WHERE x.category_id = $1", [cat])
      .its("0.n")
      .should("eq", 0);

    row(1).find('input[aria-label="Choice 2"]').type("No");
    row(2).find('input[aria-label="Quiz question 2"]').type("Who holds it?");
    row(2).find('input[aria-label="Choice 1"]').type("The exchange");
    row(2).find('input[aria-label="Choice 2"]').type("The broker");
    row(2).find('input[aria-label="Choice 3"]').type("The registrar");
    row(2).find('select[aria-label="Correct choice"]').select("2 is correct");
    update().its("response.statusCode").should("eq", 200);

    cy.sql(
      `SELECT q.idx, q.quiz_question, q.choice_1, q.choice_2, q.choice_3, q.correct_choice
       FROM question_help_quiz q JOIN questions x ON x.id = q.question_id WHERE x.category_id = $1 ORDER BY q.idx`,
      [cat]
    ).should("deep.equal", [
      { idx: 0, quiz_question: "Is margin collateral?", choice_1: "Yes", choice_2: "No", choice_3: "", correct_choice: 1 },
      { idx: 1, quiz_question: "Who holds it?", choice_1: "The exchange", choice_2: "The broker", choice_3: "The registrar", correct_choice: 2 },
    ]);

    // Opened again, the rows are back; removing one and updating deletes it.
    cy.reload();
    pickCategory(cat);
    panel("Approved").contains(".item", "Quiz me after").click();
    editorTab("Help text");
    editor().find('input[aria-label="Quiz question 1"]').should("have.value", "Is margin collateral?");
    editor().find('input[aria-label="Quiz question 2"]').should("have.value", "Who holds it?");
    editor().find('button[aria-label="Remove quiz question"]').first().click();
    update().its("response.statusCode").should("eq", 200);
    cy.sql("SELECT q.quiz_question FROM question_help_quiz q JOIN questions x ON x.id = q.question_id WHERE x.category_id = $1", [cat]).should(
      "deep.equal",
      [{ quiz_question: "Who holds it?" }]
    );
  });
});

describe("the editor's Images tab", () => {
  let manager;
  before(() => {
    newStaff("imgmgr").then((who) => (manager = who));
  });
  beforeEach(() => {
    cy.login(manager);
    clearDraft();
  });

  // imageRow yields the row of the Images tab with the given label.
  const imageRow = (label) => editor().contains(".image-row .item-title", new RegExp(`^${label}$`)).closest(".image-row");

  it("uploads an image for the question and one for an option, and saves them", () => {
    const cat = seedOne((c) => choice(c, "Which chart is this?"));
    openSaved(cat, "Which chart is this?");
    editorTab("Images");
    imageRow("Question").find(".image-thumb").should("contain", "None");
    imageRow("Question").find(".item-sub").should("have.text", "Which chart is this?");
    imageRow("Option 2").find(".item-sub").should("have.text", "Which chart is this? - wrong A");

    editor().find('[x-ref="descImageInput"]').selectFile(pngFile("chart.png"), { force: true });
    cy.toast("Image uploaded");
    imageRow("Question")
      .find(".image-thumb img")
      .should("have.attr", "src")
      .and("match", /^\/uploads\/[\w.-]+\.png$/);

    // The options share one file input; the row's Upload button says which.
    imageRow("Option 2").contains("button", "Upload").click();
    editor().find('[x-ref="optionImageInput"]').selectFile(pngFile("option.png"), { force: true });
    imageRow("Option 2").find(".image-thumb img").should("have.attr", "src").and("match", /^\/uploads\//);
    imageRow("Option 1").find(".image-thumb img").should("not.exist");

    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.description_image).to.match(/^\/uploads\/[\w.-]+\.png$/);
      expect(q.option_2_image).to.match(/^\/uploads\/[\w.-]+\.png$/);
      expect(q.option_1_image).to.eq("");
      expect(q.helper_text_image).to.eq("");
      // The stored address serves the image, to anyone.
      cy.request(q.description_image).then((res) => {
        expect(res.status).to.eq(200);
        expect(res.headers["content-type"]).to.eq("image/png");
      });
    });

    // Removing the image and updating clears it.
    imageRow("Question").find('button[aria-label="Remove image"]').click();
    imageRow("Question").find(".image-thumb").should("contain", "None");
    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.description_image).to.eq("");
      expect(q.option_2_image).to.match(/^\/uploads\//);
    });
  });

  it("does not take a file that is not an image", () => {
    const cat = seedOne((c) => choice(c, "No scripts here"));
    openSaved(cat, "No scripts here");
    editorTab("Images");
    cy.intercept("POST", "/api/upload").as("upload");
    editor()
      .find('[x-ref="descImageInput"]')
      .selectFile({ contents: Cypress.Buffer.from("<svg onload=alert(1)>"), fileName: "evil.png", mimeType: "image/png" }, { force: true });
    cy.wait("@upload").its("response.statusCode").should("eq", 400);
    imageRow("Question").find(".image-thumb").should("contain", "None");
  });

  it("generates one image with AI in the chosen style", () => {
    const cat = seedOne((c) => choice(c, "Draw a candlestick"));
    openSaved(cat, "Draw a candlestick");
    editorTab("Images");
    cy.intercept("POST", "/api/studio/generate_image").as("image");

    editor().find('[aria-label="Image style"] button').should("have.length.at.least", 2);
    editor().find('[aria-label="Image style"] button').eq(1).click().should("have.attr", "aria-pressed", "true");
    imageRow("Option 1").contains("button", "Generate").click();
    cy.wait("@image").then(({ request, response }) => {
      expect(request.body).to.include({ prompt: "Draw a candlestick - right", field_context: "option_1_image" });
      expect(request.body.style).to.be.a("string").and.not.eq("realistic");
      expect(response.statusCode).to.eq(200);
    });
    cy.toast("Image generated");
    imageRow("Option 1").find(".image-thumb img").should("have.attr", "src").and("match", /^\/uploads\//);
    imageRow("Question").find(".image-thumb img").should("not.exist");

    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.option_1_image).to.match(/^\/uploads\//);
      expect(q.description_image).to.eq("");
      cy.request(q.option_1_image).its("headers.content-type").should("eq", "image/png");
    });
  });

  it("generates every missing image with Generate all, and nothing when all are set", () => {
    const cat = seedOne((c) => typed(c, "Name this pattern", "doji"));
    openSaved(cat, "Name this pattern");
    editorTab("Images");
    // A typed question has two image slots: the question and the help text.
    editor().find(".image-row").should("have.length", 2);
    cy.intercept("POST", "/api/studio/generate_image").as("image");

    editor().contains("button", "Generate all").click();
    cy.toast("All images generated");
    cy.get("@image.all").should("have.length", 2);
    imageRow("Question").find(".image-thumb img").should("have.attr", "src").and("match", /^\/uploads\//);
    imageRow("Help text").find(".image-thumb img").should("have.attr", "src").and("match", /^\/uploads\//);

    editor().contains("button", "Generate all").click();
    cy.toast("All images already set");
    cy.get("@image.all").should("have.length", 2);

    update().its("response.statusCode").should("eq", 200);
    theQuestion(cat).then((q) => {
      expect(q.description_image).to.match(/^\/uploads\//);
      expect(q.helper_text_image).to.match(/^\/uploads\//);
    });
  });

  it("refuses an image address that is not an upload", () => {
    // The image fields end up in src attributes: only uploads are allowed.
    const cat = seedOne((c) => choice(c, "External image"));
    cy.sql("SELECT id FROM questions WHERE category_id = $1", [cat]).then(([row]) => {
      cy.api("studio.update_question", { name: row.id, data: { description_image: "https://example.com/x.png" } }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.eq("Images must be uploaded files");
      });
    });
  });
});
