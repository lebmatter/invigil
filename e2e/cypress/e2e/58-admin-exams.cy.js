// Admin > Exams: the list of every exam of the site (search, filters,
// sorting, pages) and the page a row opens, where all of an exam's
// settings are edited, a tab for each part.
import { uid, choice } from "../support/commands";
import { choiceExam } from "../support/ops";

const EXAMS = '[data-table="exams"]';
const table = () => cy.get(EXAMS);
const rows = () => table().find("tbody tr.dt-row");
const ADDED = '[data-table="examQuestions"]';
const added = () => cy.get(ADDED).find("tbody tr.dt-row");
const search = (text) => table().find("input[type=search]").clear().type(text);
const modal = () => cy.get("#exam-page");
const tab = (name) => modal().contains(".studio-tabs a", name).click();
const backToList = () => modal().contains(".page-head .crumb", "Exams").click();
// The cell of an exam's row under a column heading.
const cell = (title, heading) =>
  table()
    .contains("th", new RegExp(`^\\s*${heading}\\s*$`))
    .then(($th) => $th.parent().children("th").index($th))
    .then((i) => table().contains("tbody tr", title).find("td").eq(i));

describe("admin exams: list", () => {
  it("lists exams, and narrows and sorts them", () => {
    const tag = uid("Lst");
    const s = { team: uid("Team"), partner: uid("Partner") };
    cy.loginAdmin();
    cy.api("admin.save_team", { team_name: s.team });
    cy.api("admin.save_partner", { partner_name: s.partner });
    choiceExam(3, { title: `${tag} Bravo`, team: s.team, duration: 45 }).then((made) => {
      s.bravo = made.exam;
      cy.seedSchedule(made.exam.name);
    });
    choiceExam(1, { title: `${tag} Alpha`, partner: s.partner, is_public: 1 }).then((made) => (s.alpha = made.exam));
    choiceExam(2, { title: `${tag} Charlie`, duration: 90 }).then((made) => (s.charlie = made.exam));

    // The team and partner filters offer the site's teams and partners.
    cy.intercept("POST", "/api/admin/get_exam_options").as("options");
    cy.visit("/admin/exams");
    cy.contains("h1", "Exams");
    cy.wait("@options");
    cy.get('#site-more a[data-nav="admin"][data-section="exams"]').should("have.attr", "aria-current", "page");
    search(tag);
    rows().should("have.length", 3);
    table().contains("th", "Marks").should("not.exist");
    cy.dtShow(EXAMS, "marks", "team", "partner");
    table().contains("th", "Marks").should("be.visible");
    table().find(".dt-foot").should("contain", "3 rows").and("contain", "Page 1 of 1");

    cy.then(() => {
      table().contains("tbody tr", `${tag} Bravo`).should("contain", s.bravo.name);
      cell(`${tag} Bravo`, "Questions").should("have.text", "3");
      cell(`${tag} Bravo`, "Marks").should("have.text", "3");
      cell(`${tag} Bravo`, "Duration").should("have.text", "45 min");
      cell(`${tag} Bravo`, "Schedules").should("have.text", "1");
      cell(`${tag} Bravo`, "Team").should("have.text", s.team);
      cell(`${tag} Bravo`, "Listing").should("have.text", "Private");
      cell(`${tag} Alpha`, "Partner").should("have.text", s.partner);
      cell(`${tag} Alpha`, "Listing").should("have.text", "Public");
      cell(`${tag} Charlie`, "Team").should("have.text", "—");

      // Sorting: a header's menu sorts up or down.
      const titles = (...want) =>
        rows().should(($r) => {
          expect($r.toArray().map((r) => r.cells[0].querySelector("span").innerText.trim())).to.deep.eq(want.map((w) => `${tag} ${w}`));
        });
      const head = (label) => table().contains("th", label);
      cy.dtSort(EXAMS, "Exam", "asc");
      head("Exam").should("have.attr", "aria-sort", "ascending");
      titles("Alpha", "Bravo", "Charlie");
      cy.dtSort(EXAMS, "Exam", "desc");
      head("Exam").should("have.attr", "aria-sort", "descending");
      titles("Charlie", "Bravo", "Alpha");
      cy.dtSort(EXAMS, "Duration", "asc");
      head("Exam").should("not.have.attr", "aria-sort");
      titles("Alpha", "Bravo", "Charlie");
      cy.dtSort(EXAMS, "Schedules", "desc");
      rows().first().should("contain", `${tag} Bravo`);

      // Filters, each on its own and together with the search.
      cy.dtFilter(EXAMS, "team", s.team);
      rows().should("have.length", 1).and("contain", `${tag} Bravo`);
      cy.dtFilter(EXAMS, "team", "No team");
      rows().should("have.length", 2).and("not.contain", `${tag} Bravo`);
      cy.dtUnfilter(EXAMS, "team");
      cy.dtFilter(EXAMS, "partner", s.partner);
      rows().should("have.length", 1).and("contain", `${tag} Alpha`);
      cy.dtUnfilter(EXAMS, "partner");
      cy.dtFilter(EXAMS, "public", "Public");
      rows().should("have.length", 1).and("contain", `${tag} Alpha`);
      cy.dtFilter(EXAMS, "public", "Private");
      rows().should("have.length", 2);
      cy.dtFilter(EXAMS, "type", "User Input");
      table().contains("td.none", "No exams match.");

      // "Reset" drops the search and every filter.
      cy.dtReset(EXAMS);
      table().find("input[type=search]").should("have.value", "");
      table().find(".dt-bar [data-a=edit]").should("not.exist");
      table().find(".dt-bar [data-a=reset]").should("not.exist");
    });
  });

  it("is for admins only", () => {
    cy.loginAdmin();
    const who = `${uid("mgr")}@e2e.test`;
    cy.ensureUser({ email: who, roles: ["manager"] });
    cy.login(who);
    cy.api("admin.get_exams", {}, { raw: true }).its("status").should("eq", 403);
    cy.api("admin.get_exam_options", {}, { raw: true }).its("status").should("eq", 403);
    cy.request({ url: "/admin/exams", followRedirect: false }).its("status").should("eq", 302);
  });
});

describe("admin exams: one exam", () => {
  it("opens an exam from its row and saves a change to each kind of setting", () => {
    const s = { team: uid("Team") };
    cy.loginAdmin();
    cy.api("admin.save_team", { team_name: s.team });
    choiceExam(2).then((made) => {
      s.exam = made.exam;
      s.category = made.category;
    });

    cy.visit("/admin/exams");
    cy.then(() => {
      search(s.exam.title);
      rows().should("have.length", 1).click();
      cy.location("pathname").should("eq", `/admin/exams/${s.exam.name}`);
      modal().within(() => {
        cy.contains("h1", s.exam.title);
        cy.contains(".page-head code", s.exam.name);
        cy.contains('[role="status"]', "Loading").should("not.be.visible");
        cy.get("#ax-title").should("have.value", s.exam.title);
        cy.get("#ax-duration").should("have.value", "30");
        cy.get('[aria-label="Description"]').should("contain", "An end-to-end test exam.");
        cy.get('[aria-label="Instructions"]').should("contain", "Answer every question.");
      });

      const title = `${s.exam.title} renamed`;
      cy.get("#ax-title").clear().type(title);
      cy.get("#ax-duration").clear().type("75");
      cy.get("#ax-pass").clear().type("60");
      cy.get("#ax-team").select(s.team);
      // Public is a setting of the Details tab, not a switch in the head.
      modal().contains("label", "Public exam").find("input").check();

      // The questions are shown as the exam has them.
      tab("Questions");
      cy.location("pathname").should("eq", `/admin/exams/${s.exam.name}/questions`);
      modal().contains(".studio-tabs a", "Questions").find(".count").should("have.text", "1");
      modal().find('select[aria-label="Category"]').should("have.length", 1).and("have.value", s.category);
      modal().find('input[aria-label="Number of questions"]').should("have.value", "2");
      modal().contains("p", "2 questions · 2 marks");
      // Below the categories, the questions drawn into the exam.
      modal().contains(".panel h2", "Added questions").find(".count").should("have.text", "2");
      // The table of a category's questions, to look at: no buttons, no row
      // menus, no ticks.
      added().should("have.length", 2).first().should("contain", s.category);
      modal().contains(".panel", "Added questions").within(() => {
        cy.get(".panel-head button").should("not.exist");
        cy.get('tbody button, tbody input[type="checkbox"]').should("not.exist");
      });

      // Proctoring, results, certificate, payment and partner are cards of
      // the Details tab, not tabs of their own.
      tab("Details");
      ["Proctoring", "Results", "Certificate", "Payment", "Partner"].forEach((t) => {
        modal().contains(".studio-tabs a", t).should("not.exist");
        modal().contains(".record-cards .panel h2", t).should("be.visible");
      });
      modal().contains("label", "Video proctoring").find("input").check();
      cy.get("#ax-warnings").clear().type("7");
      cy.get("#ax-rule-fullscreen").check();
      cy.get("#ax-max-fullscreen").clear().type("2");
      cy.get("#ax-rule-face").uncheck();
      // Answer review goes with the score: never where it is not shown.
      cy.get("#ax-answer-review").should("be.enabled").check();
      cy.get("#ax-show-result").select("Do not show the score");
      cy.get("#ax-answer-review").should("be.disabled");
      cy.get("#ax-leaderboard").select("Per schedule");
      cy.get("#ax-leaderboard-rows").clear().type("25");

      modal().recordSave();
      cy.toast("Exam saved");
      // The page stays, its heading now the new title.
      modal().contains("h1", title);
      cy.location("pathname").should("eq", `/admin/exams/${s.exam.name}`);

      // The list shows the change; the exam keeps its id and its questions.
      backToList();
      table().contains("tbody tr", title).should("contain", s.exam.name);
      cy.dtShow(EXAMS, "team");
      cell(title, "Duration").should("have.text", "75 min");
      cell(title, "Team").should("have.text", s.team);
      cell(title, "Listing").should("have.text", "Public");
      cy.api("studio.get_exam_detail", { name: s.exam.name }).then((e) => {
        expect(e).to.include({
          title, duration: 75, pass_percentage: 60, team: s.team, enable_video_proctoring: true, max_warning_count: 7,
          show_result: "Do Not Show Score", leaderboard: "Schedule Level", leaderboard_rows: 25, is_public: true,
          total_questions: 2, fullscreen_exit_terminate: true, max_fullscreen_exits: 2, no_face_terminate: false,
          no_webcam_terminate: true, allow_answer_review: false,
        });
        expect(e.description).to.include("An end-to-end test exam.");
      });
    });
  });

  it("gives each candidate a random part of the questions, set on the Questions tab", () => {
    const s = {};
    cy.loginAdmin();
    choiceExam(4).then((made) => {
      s.exam = made.exam;
    });
    cy.then(() => {
      cy.visit(`/admin/exams/${s.exam.name}/questions`);
      // The order is set here, not on the Details tab.
      tab("Details");
      modal().contains("label", "Randomize question order").should("not.be.visible");
      tab("Questions");
      added().should("have.length", 4);
      cy.get("#ax-subset").should("not.be.visible");
      cy.get("#ax-randomize").should("have.attr", "role", "switch").check();
      cy.get("#ax-subset").should("have.value", "4");
      modal().contains("Every candidate gets all the questions").should("be.visible");
      // More than there are is all of them.
      cy.get("#ax-subset").clear().type("9").blur();
      cy.get("#ax-subset").should("have.value", "4");
      cy.get("#ax-subset").clear().type("3").blur();
      modal().contains("p", /Each candidate:\s*3\s*questions\s*·\s*3\s*marks\s*of the 4 added/).should("be.visible");
      modal().contains("never a question twice").should("be.visible");
      modal().recordSave();
      cy.toast("Exam saved");
      cy.api("studio.get_exam_detail", { name: s.exam.name }).then((e) => {
        expect(e).to.include({ randomize_questions: true, question_subset: 3, added_questions: 4, total_questions: 3, total_marks: 3 });
      });
      // Every added question stays in the exam.
      added().should("have.length", 4);

      // Reopened, the page shows the same; switched off, all again.
      cy.reload();
      cy.get("#ax-subset").should("have.value", "3");
      cy.get("#ax-randomize").uncheck();
      modal().recordSave();
      cy.toast("Exam saved");
      cy.api("studio.get_exam_detail", { name: s.exam.name }).then((e) => {
        expect(e).to.include({ randomize_questions: false, question_subset: 0, total_questions: 4 });
      });
      // The added questions search like a category's, and open their page.
      cy.get(ADDED).find('input[type="search"]').type("question 2");
      added().should("have.length", 1).click();
      cy.location("pathname").should("match", /^\/admin\/questions\/[^/]+$/);
    });
  });

  it("creates an exam with its questions, and refuses one the server will not take", () => {
    const title = uid("Admin made");
    const category = uid("Cat");
    cy.loginAdmin();
    cy.seedCategory(category);
    cy.seedQuestions([1, 2, 3].map((i) => choice(category, `${category} question ${i}`, 1)));

    cy.visit("/admin/exams");
    cy.contains("button", "+ New exam").click();
    cy.location("pathname").should("eq", "/admin/exams/new");
    modal().contains("h1", "New exam");
    // Nothing to create until there is a title and a description; the
    // bar beside the tabs says what is missing. A new exam has no "..." menu.
    modal().contains("button", "Create exam").should("be.disabled");
    modal().contains(".record-actions button", "Enter a title").should("be.visible");
    modal().find(".record-more").should("not.exist");
    cy.get("#ax-title").type(title);
    modal().find('[aria-label="Description"]').type("Made on the admin page.");
    modal().contains("button", "Create exam").should("be.enabled");

    tab("Questions");
    modal().contains(".empty", "No categories added");
    modal().contains("button", "+ Add category").click();
    modal().find('select[aria-label="Category"]').select(category);
    // More questions than the category holds.
    modal().find('input[aria-label="Number of questions"]').clear().type("9");
    modal().contains("button", "Create exam").click();
    cy.uiDialog().should("contain", `Category ${category} has only 3 question(s)`).find('button[aria-label="Close"]').click();
    cy.location("pathname").should("eq", "/admin/exams/new/questions");

    modal().find('input[aria-label="Number of questions"]').clear().type("2");
    modal().contains("button", "Create exam").click();
    cy.toast("Exam created");
    // The new exam moves to its own address, on the same tab.
    cy.location("pathname").should("match", /^\/admin\/exams\/(?!new)[^/]+\/questions$/);
    modal().contains("h1", title);
    modal().contains("[data-record-save]", /^Save$/);
    modal().find(".record-more").should("be.visible");
    // Saving draws the questions, and they show at once.
    added().should("have.length", 2);

    backToList();
    search(title);
    rows().should("have.length", 1);
    cy.dtShow(EXAMS, "marks");
    cell(title, "Questions").should("have.text", "2");
    cell(title, "Marks").should("have.text", "2");
    cell(title, "Duration").should("have.text", "60 min");
    cy.api("admin.get_exams", { search: title }).then((r) => {
      cy.api("studio.get_exam_detail", { name: r.exams[0].name }).then((e) => {
        expect(e.description).to.include("Made on the admin page.");
        expect(e.select_questions).to.deep.eq([{ question_category: category, no_of_questions: 2, mark_per_question: 1 }]);
      });
    });
  });

  it("deletes an exam after asking", () => {
    const s = {};
    cy.loginAdmin();
    choiceExam(1).then((made) => (s.exam = made.exam));
    cy.visit("/admin/exams");
    cy.then(() => {
      search(s.exam.title);
      rows().should("have.length", 1).click();
      modal().recordAction("Delete");
      cy.deleteDialog().should("contain", "Delete this exam: " + s.exam.title).and("contain", "cannot be undone");
      cy.answerDelete("Cancel");
      modal().contains("h1", s.exam.title);
      cy.sql("SELECT id FROM exams WHERE id = $1", [s.exam.name]).should("have.length", 1);

      modal().recordAction("Delete");
      cy.answerDelete("Delete");
      cy.toast("Deleted exam");
      // Back on the list as it was left (searched), the exam gone.
      cy.location("pathname").should("eq", "/admin/exams");
      modal().should("not.be.visible");
      table().find("input[type=search]").should("have.value", s.exam.title);
      table().contains("td.none", "No exams match.");
      cy.sql("SELECT id FROM exams WHERE id = $1", [s.exam.name]).should("have.length", 0);
    });
  });
});
