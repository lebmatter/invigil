// The studio's Exams section: the "New exam" dialog and its tabs, what the
// server refuses, editing, duplicating, searching, export and import, and
// the exam image. First as an admin, then as a manager.
import { uid, email } from "../support/commands";
import {
  slug,
  exactly,
  seedBank,
  seedStudioExam,
  seedTeam,
  openStudio,
  panel,
  findExam,
  examRow,
  selectExam,
  examMenu,
  examDialog,
  examTab,
  setNumber,
  startExam,
  addCategoryRow,
  expectError,
  pngFile,
  textFile,
} from "../support/studio";

const createButton = () => examDialog().contains(".dlg-foot button", "Create exam");
const saveButton = () => examDialog().contains(".dlg-foot button", "Save exam");
const check = (label) => examDialog().contains("label", label).find("input[type=checkbox]");
const field = (label) => examDialog().find({ Mode: "#exam-mode", "Question type": "#exam-question-type" }[label]);
const detail = (name) => cy.api("studio.get_exam_detail", { name });
const examCount = (title) => cy.sql("SELECT id FROM exams WHERE title = $1", [title]).its("length");

describe("studio exams, as an admin", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("gives the exam and its menu separate focus targets and returns focus on Escape", () => {
    const exam = seedStudioExam();
    openStudio("exams");
    findExam(exam.title).find("button.item-main").focus().should("have.focus").click();
    examRow(exam.title).find("button.item-main").should("have.attr", "aria-pressed", "true");
    const menu = () => examRow(exam.title).find('button[aria-label="Exam actions"]');
    menu().focus().should("have.focus").click();
    examRow(exam.title).find(".menu").should("be.visible").find("button").first().focus()
      .trigger("keydown", { key: "Escape", bubbles: true });
    menu().should("have.focus").and("have.attr", "aria-expanded", "false");
  });

  it("shows what to do before an exam and a schedule are picked", () => {
    const exam = seedStudioExam();
    openStudio("exams");
    cy.contains("h1", "Studio");
    cy.contains("h2", "Exams");
    panel("Schedules").contains("Select an exam").should("be.visible");
    panel("Schedules").contains("button", "+ New").should("not.be.visible");
    panel("Candidates").contains("Select a schedule").should("be.visible");

    selectExam(exam.title);
    panel("Schedules").contains("No schedules").should("be.visible");
    panel("Schedules").contains("button", "+ New").should("be.visible");
    panel("Candidates").contains("Select a schedule").should("be.visible");
  });

  it("creates an exam through every tab of the dialog", () => {
    const category = seedBank(4, 2);
    const template = uid("Tpl");
    cy.api("admin.save_certificate_template", {
      name: template,
      template: '#let d = json("data.json")\n= #d.student_name',
    });
    const partner = uid("Partner");
    cy.api("admin.save_partner", { partner_name: partner });
    const title = uid("Full Exam");

    openStudio("exams");
    startExam(title, "Covers every tab.");

    // Details
    examDialog().contains("h3", "New exam");
    field("Mode").should("have.value", "Exam");
    field("Question type").should("have.value", "Choices");
    cy.get("#exam-duration").should("have.value", "60");
    setNumber("#exam-duration", 45);
    setNumber("#exam-pass", 60);
    examDialog().find(".rich-editor").eq(1).type("Read each question twice.", { delay: 0 });
    // The order is a setting of the Questions tab.
    check("Randomize question order").should("not.be.visible");

    // Questions
    examTab("Questions");
    examDialog().contains("No categories added").should("be.visible");
    addCategoryRow(category, 3, 2);
    examDialog().contains("p", /3\s*questions\s*·\s*6\s*marks/).should("be.visible");
    examDialog().contains('[role="tab"]', "Questions").find(".count").should("have.text", "1");
    // Randomized, each candidate gets 2 of the 3.
    cy.get("#exam-subset").should("not.be.visible");
    check("Randomize question order").check();
    cy.get("#exam-subset").should("have.value", "3");
    cy.get("#exam-subset").clear().type("2").blur();
    examDialog().contains("p", /Each candidate:\s*2\s*questions\s*·\s*4\s*marks\s*of the 3 added/).should("be.visible");

    // Proctoring
    examTab("Proctoring");
    check("Video proctoring").check();
    check("Screen recording").check();
    check("Chat with the proctor").check();
    check("Calculator").check();
    setNumber("#exam-warnings", 4);
    // Which other warnings end the exam: the defaults, then changed.
    cy.get("#exam-rule-monitor").should("not.be.checked");
    cy.get("#exam-max-monitor").should("be.disabled").and("have.value", "3");
    cy.get("#exam-rule-webcam").should("be.checked");
    cy.get("#exam-face-seconds").should("have.value", "60");
    cy.get("#exam-rule-monitor").check();
    setNumber("#exam-max-monitor", 2);
    cy.get("#exam-rule-webcam").uncheck();
    cy.get("#exam-webcam-seconds").should("be.disabled");
    setNumber("#exam-face-seconds", 45);
    // The webcam and face rules need video proctoring.
    check("Video proctoring").uncheck();
    cy.get("#exam-rule-face").should("not.exist");
    examDialog().contains("Turn on video proctoring").should("be.visible");
    check("Video proctoring").check();
    cy.get("#exam-face-seconds").should("have.value", "45");
    // Paste is always blocked on a real exam: the switch is for Training only.
    examDialog().contains("label", "Block paste into written answers").should("not.be.visible");

    // Results: the date and the row count show only when they apply.
    examTab("Results");
    cy.get("#exam-result-date").should("not.be.visible");
    cy.get("#exam-show-result").select("After Specific Date");
    cy.get("#exam-result-date").should("be.visible");
    cy.get("#exam-result-date").type("2031-03-04T09:30");
    cy.get("#exam-eval-days").should("not.be.visible");
    cy.get("#exam-leaderboard-rows").should("not.be.visible");
    cy.get("#exam-leaderboard").select("Schedule Level");
    setNumber("#exam-leaderboard-rows", 5);

    // Certificate
    examTab("Certificate");
    cy.get("#exam-cert-template").should("not.be.visible");
    examDialog().find(".exam-cert-preview").should("not.be.visible");
    cy.intercept("POST", "/api/studio/preview_certificate_template").as("certPreview");
    check("Issue a certificate").check();
    cy.get("#exam-cert-template").select(template);
    setNumber("#exam-cert-expiry", 2);
    // The chosen template is drawn with this exam's details.
    examDialog().find(".exam-cert-preview img").should("be.visible").invoke("attr", "src").should("match", /^data:image\/svg\+xml;base64,/);
    cy.get("@certPreview.all").should((calls) => {
      const last = calls[calls.length - 1].request.body;
      expect(last.template).to.include("#d.student_name");
      expect(last.data).to.include({ exam_title: title, exam_duration: "45 minutes", pass_percentage: "60" });
      expect(last.partner).to.eq("");
      expect(last.data.expiry_date).to.match(/^\d{2} [A-Z][a-z]{2} \d{4}$/);
    });
    examDialog().contains("a", "Design certificate templates").should("have.attr", "href", "/studio/certificates");

    // Payment: the price needs "public" (the header switch) and "payment" both.
    examTab("Payment");
    examDialog().contains("p", "Only a public exam takes payment").should("be.visible");
    check("Require payment").should("not.be.visible");
    cy.get("#exam-price").should("not.be.visible");
    check("Public exam").check();
    check("Require payment").check();
    setNumber("#exam-price", 499);

    // Partner
    examTab("Partner");
    check("Partner manages the questions").should("not.be.visible");
    cy.get("#exam-partner").select(partner);
    check("Partner manages the questions").check();
    examDialog().contains("a", "Manage partners").should("have.attr", "href", "/admin/partners");
    // The certificate preview is drawn for the partner now: its name and logo.
    examTab("Certificate");
    cy.get("@certPreview.all").should((calls) => {
      expect(calls[calls.length - 1].request.body.partner).to.eq(partner);
      expect(calls[calls.length - 1].response.body.message.errors).to.have.length(0);
    });
    examDialog().find(".exam-cert-preview img").should("be.visible");

    createButton().click();
    cy.toast("Exam created");
    examDialog().should("not.have.attr", "open");

    // The new exam heads the list, with what it is at a glance.
    examRow(title).within(() => {
      cy.contains("span", "Choices");
      cy.contains("span", "45 min");
      cy.contains("span", "Certificate").should("be.visible");
      cy.contains("span", "₹499").should("be.visible");
    });

    detail(slug(title)).then((e) => {
      expect(e.title).to.eq(title);
      expect(e.exam_mode).to.eq("Exam");
      expect(e.duration).to.eq(45);
      expect(e.pass_percentage).to.eq(60);
      expect(e.question_type).to.eq("Choices");
      expect(e.description).to.contain("Covers every tab.");
      expect(e.instructions).to.contain("Read each question twice.");
      expect(e.randomize_questions).to.eq(true);
      expect(e.select_questions).to.deep.eq([{ question_category: category, no_of_questions: 3, mark_per_question: 2 }]);
      // One paper: 2 of the 3 questions.
      expect(e.question_subset).to.eq(2);
      expect(e.added_questions).to.eq(3);
      expect(e.total_questions).to.eq(2);
      expect(e.total_marks).to.eq(4);
      expect(e.enable_video_proctoring).to.eq(true);
      expect(e.enable_screen_recording).to.eq(true);
      expect(e.enable_chat).to.eq(true);
      expect(e.enable_calculator).to.eq(true);
      expect(e.max_warning_count).to.eq(4);
      expect(e).to.include({
        monitor_change_terminate: true, max_monitor_changes: 2, fullscreen_exit_terminate: false, max_fullscreen_exits: 5,
        no_webcam_terminate: false, no_webcam_seconds: 60, no_face_terminate: true, no_face_seconds: 45,
      });
      expect(e.disable_copy_paste).to.eq(true);
      expect(e.show_result).to.eq("After Specific Date");
      expect(e.show_result_after_date).to.eq("2031-03-04 09:30:00");
      expect(e.leaderboard).to.eq("Schedule Level");
      expect(e.leaderboard_rows).to.eq(5);
      expect(e.enable_certification).to.eq(true);
      expect(e.certificate_template).to.eq(template);
      expect(e.expiry).to.eq(2);
      expect(e.is_public).to.eq(true);
      expect(e.enable_payment).to.eq(true);
      expect(e.price).to.eq(499);
      expect(e.partner).to.eq(partner);
      expect(e.partner_manages_questions).to.eq(true);
    });
    // Three questions of the category were drawn for it.
    cy.sql("SELECT question_id FROM exam_questions WHERE exam_id = $1", [slug(title)]).should("have.length", 3);
  });

  it("keeps Create disabled until there is a title, a duration and a description", () => {
    const title = uid("Never Saved");
    openStudio("exams");
    cy.contains("button", "+ New exam").click();
    createButton().should("be.disabled");
    examDialog().contains('[role="tab"]', "Results").click();
    examDialog().contains("button", "Enter a title").click();
    cy.get("#exam-title").should("have.focus");

    cy.get("#exam-title").type(title, { delay: 0 });
    createButton().should("be.disabled");
    examDialog().find(".rich-editor").eq(0).type("A description.", { delay: 0 });
    createButton().should("be.enabled");

    cy.get("#exam-duration").clear();
    createButton().should("be.disabled");
    cy.get("#exam-duration").type("30");
    createButton().should("be.enabled");

    cy.get("#exam-title").clear();
    createButton().should("be.disabled");
    cy.get("#exam-title").type(title, { delay: 0 });
    createButton().should("be.enabled");

    // Closing the dialog saves nothing.
    examDialog().contains(".dlg-foot button", "Close").click();
    examDialog().should("not.have.attr", "open");
    examCount(title).should("eq", 0);
  });

  it("refuses an exam that asks a category for more questions than it has", () => {
    const category = seedBank(2);
    const title = uid("Too Many");
    openStudio("exams");
    startExam(title);
    examTab("Questions");
    addCategoryRow(category, 5);
    createButton().click();
    expectError(`Category ${category} has only 2 question(s) with mark 1 and type Choices; 5 needed`);

    // The dialog stays open with what was typed, and nothing was saved.
    examDialog().should("have.attr", "open");
    cy.get("#exam-title").should("have.value", title);
    examCount(title).should("eq", 0);

    // Asking for what the category has goes through.
    examDialog().find('input[aria-label="Number of questions"]').clear();
    examDialog().find('input[aria-label="Number of questions"]').type("2");
    createButton().click();
    cy.toast("Exam created");
    detail(slug(title)).its("total_questions").should("eq", 2);
  });

  it("refuses questions of a mark the category does not hold", () => {
    const category = seedBank(3, 1);
    const title = uid("Wrong Mark");
    openStudio("exams");
    startExam(title);
    examTab("Questions");
    addCategoryRow(category, 2, 5);
    createButton().click();
    expectError(`Category ${category} has only 0 question(s) with mark 5 and type Choices; 2 needed`);
    examCount(title).should("eq", 0);
  });

  it("shows the server's reason for each setting it refuses", () => {
    const category = seedBank(3);
    const title = uid("Refused");
    openStudio("exams");
    startExam(title);

    // A result date is needed for "after a specific date".
    examTab("Results");
    cy.get("#exam-show-result").select("After Specific Date");
    createButton().click();
    expectError("Set the date after which results are shown");
    cy.get("#exam-show-result").select("After Schedule Completion");

    // A paid exam needs a price.
    examTab("Payment");
    check("Public exam").check();
    check("Require payment").check();
    createButton().click();
    expectError("Set a price for a paid exam");
    check("Require payment").uncheck();

    // A day is the longest an exam runs.
    examTab("Details");
    setNumber("#exam-duration", 2000);
    createButton().click();
    expectError("Duration cannot be more than 24 hours");
    setNumber("#exam-duration", 30);

    setNumber("#exam-pass", 150);
    createButton().click();
    expectError("Pass percentage should be between 0 and 100");
    setNumber("#exam-pass", 50);

    // A category is listed once per mark.
    examTab("Questions");
    addCategoryRow(category, 1);
    addCategoryRow(category, 1);
    createButton().click();
    expectError(`Row 2: category ${category} with mark 1 is listed twice`);

    examDialog().should("have.attr", "open");
    examCount(title).should("eq", 0);

    // With the second row removed the exam is saved.
    examDialog().find('button[aria-label="Remove category"]').last().click();
    examDialog().find('select[aria-label="Category"]').should("have.length", 1);
    createButton().click();
    cy.toast("Exam created");
    examCount(title).should("eq", 1);
  });

  it("leaves a category row without a category out of the exam", () => {
    const title = uid("Blank Row");
    openStudio("exams");
    startExam(title);
    examTab("Questions");
    examDialog().contains("button", "+ Add category").click();
    examDialog().find('select[aria-label="Category"]').should("have.value", "");
    createButton().click();
    cy.toast("Exam created");
    detail(slug(title)).then((e) => {
      expect(e.select_questions).to.deep.eq([]);
      expect(e.total_questions).to.eq(0);
    });
  });

  it("creates a training exam, which runs without proctoring", () => {
    const title = uid("Training");
    openStudio("exams");
    startExam(title);
    examTab("Proctoring");
    check("Video proctoring").check();
    check("Calculator").check();

    examTab("Details");
    field("Mode").select("Training").should("have.value", "Training");
    field("Question type").select("Mixed");

    examTab("Proctoring");
    examDialog().contains("Proctoring settings apply to Exam mode only.").should("be.visible");
    check("Video proctoring").should("not.be.visible");
    // Training alone may allow paste into written answers; blocked to start.
    check("Block paste into written answers").should("be.visible").and("be.checked");
    check("Block paste into written answers").uncheck();

    // A typed-answer exam is evaluated by hand, so the window shows.
    examTab("Results");
    cy.get("#exam-eval-days").should("be.visible");
    setNumber("#exam-eval-days", 6);

    createButton().click();
    cy.toast("Exam created");
    examRow(title).find(".badge").contains("Training").should("be.visible");
    examRow(title).contains("span", "Mixed");
    detail(slug(title)).then((e) => {
      expect(e.exam_mode).to.eq("Training");
      expect(e.question_type).to.eq("Mixed");
      expect(e.evaluation_required).to.eq(true);
      expect(e.evaluation_ends_in_days).to.eq(6);
      expect(e.enable_video_proctoring).to.eq(false);
      expect(e.enable_calculator).to.eq(false);
      expect(e.disable_copy_paste).to.eq(false);
    });
  });

  it("edits an exam without redrawing its questions", () => {
    const category = seedBank(4);
    const exam = seedStudioExam({
      description: "<p>The original description.</p>",
      instructions: "<p>The original instructions.</p>",
      select_questions: [{ question_category: category, no_of_questions: 2, mark_per_question: 1 }],
    });
    const renamed = uid("Renamed Exam");
    const picked = () => cy.sql("SELECT question_id FROM exam_questions WHERE exam_id = $1 ORDER BY question_id", [exam.name]);

    picked().then((before) => {
      expect(before).to.have.length(2);
      openStudio("exams");
      findExam(exam.title);
      examMenu(exam.title, "Edit").click();

      // The dialog opens with what is stored.
      examDialog().contains("h3", "Edit exam");
      cy.get("#exam-title").should("have.value", exam.title);
      cy.get("#exam-duration").should("have.value", "30");
      examDialog().find(".rich-editor").eq(0).should("contain", "The original description.");
      examDialog().find(".rich-editor").eq(1).should("contain", "The original instructions.");
      examTab("Results");
      cy.get("#exam-show-result").should("have.value", "After Exam Submission");
      examTab("Questions");
      examDialog().find('select[aria-label="Category"]').should("have.length", 1);
      examDialog().find('input[aria-label="Number of questions"]').should("have.value", "2");
      examDialog().find('input[aria-label="Marks per question"]').should("have.value", "1");

      examTab("Details");
      cy.get("#exam-title").clear();
      cy.get("#exam-title").type(renamed, { delay: 0 });
      setNumber("#exam-duration", 50);
      examDialog().find(".rich-editor").eq(0).type(" Now longer.", { delay: 0 });
      examTab("Results");
      cy.get("#exam-leaderboard").select("Exam Level");
      // Right after submission, answer review warns that others may still
      // be sitting the exam.
      cy.get("#exam-answer-review").should("not.be.checked").check();
      examDialog().contains('[role="alert"]', "still be sitting it").should("be.visible");
      examTab("Proctoring");
      check("Calculator").check();

      saveButton().click();
      cy.toast("Exam updated");
      examDialog().should("not.have.attr", "open");

      // The row shows the new title and duration; the id stays.
      examRow(renamed).contains("span", "50 min");
      panel("Exams").contains(".item-title", exactly(exam.title)).should("not.exist");
      detail(exam.name).then((e) => {
        expect(e.title).to.eq(renamed);
        expect(e.duration).to.eq(50);
        expect(e.description).to.contain("The original description.").and.to.contain("Now longer.");
        expect(e.instructions).to.contain("The original instructions.");
        expect(e.leaderboard).to.eq("Exam Level");
        expect(e.enable_calculator).to.eq(true);
        expect(e.show_result).to.eq("After Exam Submission");
        expect(e.allow_answer_review).to.eq(true);
        expect(e.select_questions).to.deep.eq([{ question_category: category, no_of_questions: 2, mark_per_question: 1 }]);
      });
      picked().should("deep.eq", before);
    });
  });

  it("redraws the questions when the edit changes the category table", () => {
    const category = seedBank(4);
    const exam = seedStudioExam({
      select_questions: [{ question_category: category, no_of_questions: 1, mark_per_question: 1 }],
    });
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Edit").click();
    examTab("Questions");
    examDialog().find('input[aria-label="Number of questions"]').should("have.value", "1");
    examDialog().find('input[aria-label="Number of questions"]').clear();
    examDialog().find('input[aria-label="Number of questions"]').type("4");
    examDialog().contains("p", /4\s*questions\s*·\s*4\s*marks/);
    saveButton().click();
    cy.toast("Exam updated");
    detail(exam.name).then((e) => {
      expect(e.total_questions).to.eq(4);
      expect(e.total_marks).to.eq(4);
    });
    cy.sql("SELECT question_id FROM exam_questions WHERE exam_id = $1", [exam.name]).should("have.length", 4);
  });

  it("shows the category of each row when an exam is edited", () => {
    const category = seedBank(2);
    const exam = seedStudioExam({
      select_questions: [{ question_category: category, no_of_questions: 1, mark_per_question: 1 }],
    });
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Edit").click();
    examTab("Questions");
    examDialog().find('input[aria-label="Number of questions"]').should("have.value", "1");
    examDialog().find('select[aria-label="Category"]').should("have.value", category);
  });

  it("keeps a pass percentage of zero when the exam is edited", () => {
    const exam = seedStudioExam({ pass_percentage: 0 });
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Edit").click();
    examDialog().find(".rich-editor").eq(0).should("contain", "An end-to-end test exam.");
    cy.get("#exam-pass").should("have.value", "0");
    saveButton().click();
    cy.toast("Exam updated");
    detail(exam.name).its("pass_percentage").should("eq", 0);
  });

  it("keeps a certificate without expiry when the exam is edited", () => {
    const exam = seedStudioExam({ enable_certification: 1, expiry: 0 });
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Edit").click();
    examDialog().find(".rich-editor").eq(0).should("contain", "An end-to-end test exam.");
    examTab("Certificate");
    check("Issue a certificate").should("be.checked");
    cy.get("#exam-cert-expiry").should("have.value", "0");
    saveButton().click();
    cy.toast("Exam updated");
    detail(exam.name).its("expiry").should("eq", 0);
  });

  it("duplicates an exam, with its settings and a question set of its own", () => {
    const category = seedBank(3);
    const exam = seedStudioExam({
      duration: 40,
      select_questions: [{ question_category: category, no_of_questions: 2, mark_per_question: 1 }],
    });
    const copy = `${exam.title} (Copy)`;
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Duplicate").click();
    cy.toast("Exam duplicated");
    examRow(copy).contains("span", "40 min");
    examRow(exam.title).should("exist");

    detail(`${exam.name}-copy`).then((e) => {
      expect(e.title).to.eq(copy);
      expect(e.duration).to.eq(40);
      expect(e.select_questions).to.deep.eq([{ question_category: category, no_of_questions: 2, mark_per_question: 1 }]);
      expect(e.total_questions).to.eq(2);
    });
    cy.sql("SELECT question_id FROM exam_questions WHERE exam_id = $1", [`${exam.name}-copy`]).should("have.length", 2);

    // A second copy has the same title and an id of its own.
    examMenu(exam.title, "Duplicate").click();
    panel("Exams").find(".item-title").filter((_, el) => el.textContent.trim() === copy).should("have.length", 2);
    detail(`${exam.name}-copy-2`).its("title").should("eq", copy);
  });

  it("searches exams by title", () => {
    const token = uid("Zeta").replace(/-/g, "");
    const alpha = `${token} Alpha`;
    const beta = `${token} Beta`;
    seedStudioExam({ title: alpha });
    seedStudioExam({ title: beta });
    openStudio("exams");
    cy.intercept("POST", "/api/studio/search_exams").as("search");
    const search = () => cy.get('input[aria-label="Search exams"]');

    // The initial list is capped and can omit either seeded exam.
    const titles = () => panel("Exams").find(".item-title");
    let initial;
    titles().then(($items) => { initial = [...$items].map((item) => item.textContent); });
    search().type(token, { delay: 0 });
    cy.wait("@search");
    examRow(alpha).should("be.visible");
    examRow(beta).should("be.visible");
    panel("Exams").find(".item").should("have.length", 2);
    panel("Exams").find("h2 .count").should("have.text", "2");

    // Any part of the title matches, in any case.
    search().clear();
    search().type(`${token.toLowerCase()} be`, { delay: 0 });
    cy.wait("@search");
    examRow(beta).should("be.visible");
    panel("Exams").find(".item").should("have.length", 1);

    search().clear();
    search().type(`${token} nothing here`, { delay: 0 });
    cy.wait("@search");
    panel("Exams").contains("No exams found").should("be.visible");
    panel("Exams").find(".item").should("have.length", 0);

    // Clearing the box brings the list back.
    search().clear();
    panel("Exams").contains("No exams found").should("not.be.visible");
    titles().should(($items) => {
      expect([...$items].map((item) => item.textContent)).to.deep.equal(initial);
    });
  });

  it("exports an exam as JSON, with its whole question bank", () => {
    const category = seedBank(3);
    const exam = seedStudioExam({
      duration: 25,
      is_public: 1,
      select_questions: [{ question_category: category, no_of_questions: 2, mark_per_question: 1 }],
    });
    openStudio("exams");
    findExam(exam.title);
    const url = `/api/studio/export_exam?name=${encodeURIComponent(exam.name)}`;
    examMenu(exam.title, "Export JSON").should("have.attr", "href", url);

    cy.request(url).then((res) => {
      expect(res.headers["content-disposition"]).to.contain(`${exam.name}.json`);
      const doc = res.body;
      expect(doc.format_version).to.eq("1.0");
      expect(doc.exam.title).to.eq(exam.title);
      expect(doc.exam.duration).to.eq(25);
      // What belongs to this installation does not travel.
      expect(doc.exam.is_public).to.eq(null);
      expect(doc.exam.partner).to.eq(null);
      expect(doc.select_questions).to.deep.eq([{ question_category: category, no_of_questions: 2, mark_per_question: 1 }]);
      expect(doc.categories).to.deep.eq([{ name: category, title: category }]);
      // The category's three questions, not only the two that were drawn.
      expect(doc.questions).to.have.length(3);
      const q = doc.questions.find((x) => x.question === `${category} question 1`);
      expect(q.category).to.eq(category);
      expect(q.option_1).to.eq(`${category} question 1 - right`);
      expect(q.is_correct_1).to.eq(true);
      expect(q.is_correct_2).to.eq(false);
    });
  });

  it("imports an exported exam as a new exam with categories of its own", () => {
    const category = seedBank(3);
    const exam = seedStudioExam({
      duration: 35,
      select_questions: [{ question_category: category, no_of_questions: 2, mark_per_question: 1 }],
    });
    const imported = `${exam.title} (Imported)`;
    openStudio("exams");

    cy.get("section.view:visible .page-head").contains("button", "Import").click();
    cy.get("#examImportModal[open]").within(() => {
      cy.contains("a", "Download the template").should("have.attr", "href").and("match", /^\/static\/templates\/exam\.json\?v=/);
      cy.contains("button", "Import exam").should("be.disabled");
    });
    cy.request(`/api/studio/export_exam?name=${encodeURIComponent(exam.name)}`).then((res) => {
      cy.get("#examImportModal input[type=file]").selectFile(
        textFile(JSON.stringify(res.body), "exam.json", "application/json"),
        { force: true }
      );
    });
    cy.get("#examImportModal").contains("strong", "exam.json");
    cy.get("#examImportModal").contains("button", "Import exam").click();
    cy.toast(`Imported ${imported}`);
    cy.get("#examImportModal").should("not.have.attr", "open");
    // The list is read again, with the import on it.
    examRow(imported).contains("span", "35 min");

    detail(`${exam.name}-imported`).then((e) => {
      expect(e.title).to.eq(imported);
      expect(e.duration).to.eq(35);
      expect(e.select_questions).to.deep.eq([
        { question_category: `${category} (Imported)`, no_of_questions: 2, mark_per_question: 1 },
      ]);
      expect(e.total_questions).to.eq(2);
    });
    // The questions came along, in the new category; the old one is untouched.
    cy.sql("SELECT id FROM questions WHERE category_id = $1", [`${category} (Imported)`]).should("have.length", 3);
    cy.sql("SELECT id FROM questions WHERE category_id = $1", [category]).should("have.length", 3);
  });

  it("refuses a file that is not an exam export", () => {
    const title = uid("Bad Import");
    openStudio("exams");
    cy.get("section.view:visible .page-head").contains("button", "Import").click();
    // Each file is refused in the dialog, which stays open for the next.
    const pick = (text) => {
      cy.get("#examImportModal input[type=file]").selectFile(textFile(text, "exam.json", "application/json"), { force: true });
      cy.get("#examImportModal").contains("button", "Import exam").click();
    };
    const expectError = (text) => cy.get("#examImportModal[open] [role=alert]").should("be.visible").and("contain", text);

    pick("this is not json");
    expectError("The file is not a valid exam export");

    pick(JSON.stringify({ format_version: "9.9", exam: { title } }));
    expectError("Unsupported format_version: 9.9");

    pick(JSON.stringify({ format_version: "1.0", exam: {} }));
    expectError("Exam title is required");

    pick(
      JSON.stringify({
        format_version: "1.0",
        exam: { title, duration: 30 },
        select_questions: [{ question_category: "Nowhere", no_of_questions: 1, mark_per_question: 1 }],
        questions: [],
        categories: [],
      })
    );
    expectError("The exam draws from category Nowhere, which is not in the file");

    // The button is usable again and nothing was created.
    cy.get("#examImportModal").contains("button", "Import exam").should("be.enabled");
    cy.sql("SELECT id FROM exams WHERE title LIKE $1", [`${title}%`]).should("have.length", 0);
  });

  it("uploads, shows and removes the exam image", () => {
    const title = uid("Pictured");
    openStudio("exams");
    startExam(title);
    examTab("Results");
    examDialog().find("img.thumb").should("not.be.visible");

    // Only images are taken.
    cy.get("#exam-image").selectFile(textFile("just text", "notes.txt"));
    cy.toast("Only PNG, JPEG, GIF and WebP images can be uploaded");
    examDialog().find("img.thumb").should("not.be.visible");

    cy.get("#exam-image").selectFile(pngFile());
    cy.toast("Image uploaded");
    examDialog()
      .find("img.thumb")
      .should("be.visible")
      .and("have.attr", "src")
      .and("match", /^\/uploads\/.+\.png$/);

    createButton().click();
    cy.toast("Exam created");
    detail(slug(title)).then((e) => {
      expect(e.image).to.match(/^\/uploads\/.+\.png$/);
      cy.request(e.image).then((res) => {
        expect(res.status).to.eq(200);
        expect(res.headers["content-type"]).to.contain("image/png");
      });
    });

    // Editing shows the stored image; Remove takes it off the exam.
    examMenu(title, "Edit").click();
    examTab("Results");
    examDialog().find("img.thumb").should("be.visible");
    examDialog().contains("button", "Remove").click();
    examDialog().find("img.thumb").should("not.be.visible");
    saveButton().click();
    cy.toast("Exam updated");
    detail(slug(title)).its("image").should("eq", "");
  });

  it("offers every category in the question table, not only the newest ten", () => {
    const old = uid("Old Cat");
    cy.seedCategory(old);
    for (let i = 0; i < 10; i += 1) cy.seedCategory(uid("Newer Cat"));
    openStudio("exams");
    startExam(uid("Any"));
    examTab("Questions");
    examDialog().contains("button", "+ Add category").click();
    examDialog().find('select[aria-label="Category"] option').should("have.length.greaterThan", 1);
    examDialog().find(`select[aria-label="Category"] option[value="${old}"]`).should("exist");
  });

  it("opens the exam's analytics from its menu", () => {
    const exam = seedStudioExam();
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Analyse exam")
      .should("have.attr", "href", `/analyse?exam=${encodeURIComponent(exam.name)}`)
      .click();
    cy.location("pathname").should("eq", "/analyse");
    cy.location("search").should("contain", `exam=${encodeURIComponent(exam.name)}`);
    cy.contains(exam.title);
  });

  it("files an exam under a team the admin picks", () => {
    const team = seedTeam();
    const title = uid("Team Exam");
    openStudio("exams");
    startExam(title);
    // An admin starts with no team and may choose any.
    cy.get("#exam-team").should("be.visible").and("have.value", "");
    cy.get("#exam-team").find('option[value=""]').should("have.text", "No team");
    cy.get("#exam-team").select(team);
    createButton().click();
    cy.toast("Exam created");
    examRow(title).find('.badge[title="Exam team"]').should("be.visible").and("have.text", team);
    detail(slug(title)).its("team").should("eq", team);
  });
});

describe("studio exams, as a manager", () => {
  const manager = email("mgr");
  const loose = email("mgr");
  let team;
  let otherTeam;

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Team", last_name: "Manager", roles: ["manager"] });
    cy.ensureUser({ email: loose, first_name: "Loose", last_name: "Manager", roles: ["manager"] });
    cy.then(() => {
      team = seedTeam(manager);
      otherTeam = seedTeam();
    });
  });

  it("creates an exam in the manager's own team", () => {
    cy.login(manager);
    // A category the manager makes lands in their team.
    const category = seedBank(2);
    const title = uid("Managed Exam");
    openStudio("exams");
    cy.get(".site-nav").contains("a", "Studio");
    cy.get("#user-menu").contains("a", "Calendar");
    // Overview, the four sections, Certificates and Trainings (for staff).
    cy.get(".studio-tabs a").should("have.length", 7);
    cy.get('#site-more a[data-nav="admin"]').should("not.exist");

    startExam(title);
    cy.get("#exam-team").should("be.visible").and("have.value", team);
    cy.get("#exam-team").find('option[value=""]').should("not.exist");
    examTab("Questions");
    addCategoryRow(category, 2);
    // Managers design certificates too; the links into the admin page are
    // for admins.
    examTab("Certificate");
    examDialog().contains("a", "Design certificate templates").should("have.attr", "href", "/studio/certificates");
    examTab("Partner");
    examDialog().contains("a", "Manage partners").should("not.exist");

    createButton().click();
    cy.toast("Exam created");
    examRow(title).find('.badge[title="Exam team"]').should("have.text", team);
    detail(slug(title)).then((e) => {
      expect(e.team).to.eq(team);
      expect(e.total_questions).to.eq(2);
    });
  });

  it("lists the team's exams and those of no team, not another team's", () => {
    cy.loginAdmin();
    const mine = seedStudioExam({ team });
    const open = seedStudioExam();
    const theirs = seedStudioExam({ team: otherTeam });

    cy.login(manager);
    openStudio("exams");
    findExam(mine.title).should("be.visible");
    findExam(open.title).should("be.visible");

    cy.get('input[aria-label="Search exams"]').clear();
    cy.get('input[aria-label="Search exams"]').type(theirs.title, { delay: 0 });
    cy.wait("@examSearch");
    panel("Exams").contains("No exams found").should("be.visible");
    cy.api("studio.get_exam_detail", { name: theirs.name }, { raw: true }).its("status").should("eq", 403);
  });

  it("edits and duplicates an exam of the team", () => {
    cy.loginAdmin();
    const exam = seedStudioExam({ team });
    cy.login(manager);
    openStudio("exams");
    findExam(exam.title);
    examMenu(exam.title, "Edit").click();
    examDialog().find(".rich-editor").eq(0).should("contain", "An end-to-end test exam.");
    cy.get("#exam-team").should("have.value", team);
    setNumber("#exam-duration", 75);
    saveButton().click();
    cy.toast("Exam updated");
    examRow(exam.title).contains("span", "75 min");

    examMenu(exam.title, "Duplicate").click();
    cy.toast("Exam duplicated");
    examRow(`${exam.title} (Copy)`).find('.badge[title="Exam team"]').should("have.text", team);
    detail(`${exam.name}-copy`).then((e) => {
      expect(e.team).to.eq(team);
      expect(e.duration).to.eq(75);
    });
  });

  it("has no team to choose for a manager of no team", () => {
    cy.login(loose);
    const title = uid("Open Exam");
    openStudio("exams");
    startExam(title);
    cy.get("#exam-team").should("not.be.visible");
    createButton().click();
    cy.toast("Exam created");
    examRow(title).find('.badge[title="Exam team"]').should("not.be.visible");
    detail(slug(title)).its("team").should("eq", null);
  });
});
