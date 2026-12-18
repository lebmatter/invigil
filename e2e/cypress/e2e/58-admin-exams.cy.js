// Admin > Exams: the list of every exam of the site (search, filters,
// sorting, pages) and the dialog a row opens, where all of an exam's
// settings are edited.
import { uid, choice } from "../support/commands";
import { choiceExam } from "../support/ops";

const table = () => cy.get('[data-table="exams"]');
const rows = () => table().find("tbody tr.row-link");
const search = (text) => table().find('input[aria-label="Search exams"]').clear().type(text);
const modal = () => cy.get("#adminExamModal[open]");
const tab = (name) => modal().contains("[role=tab]", name).click();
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

    cy.visit("/admin/exams");
    cy.contains("h1", "Exams");
    cy.get('aside a[data-nav="admin"][data-section="exams"]').should("have.attr", "aria-current", "page");
    search(tag);
    rows().should("have.length", 3);
    table().contains("th", "Marks").should("not.be.visible");
    table().contains("button", "All columns").click();
    table().contains("th", "Marks").should("be.visible");
    table().find(".panel-foot").should("contain", "1–3 of 3").and("contain", "Page 1 of 1");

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

      // Sorting: a header sorts up, then down, then not at all.
      const titles = (...want) =>
        rows().should(($r) => {
          expect($r.toArray().map((r) => r.cells[0].querySelector("span").innerText.trim())).to.deep.eq(want.map((w) => `${tag} ${w}`));
        });
      const head = (label) => table().contains("th", label);
      head("Exam").find("button").click();
      head("Exam").should("have.attr", "aria-sort", "ascending");
      titles("Alpha", "Bravo", "Charlie");
      head("Exam").find("button").click();
      head("Exam").should("have.attr", "aria-sort", "descending");
      titles("Charlie", "Bravo", "Alpha");
      head("Duration").find("button").click();
      head("Exam").should("not.have.attr", "aria-sort");
      titles("Alpha", "Bravo", "Charlie");
      head("Schedules").find("button").click();
      head("Schedules").find("button").click();
      rows().first().should("contain", `${tag} Bravo`);

      // Filters, each on its own and together with the search.
      const pick = (label, value) => table().find(`select[aria-label="${label}"]`).select(value);
      pick("Filter by team", s.team);
      rows().should("have.length", 1).and("contain", `${tag} Bravo`);
      pick("Filter by team", "No team");
      rows().should("have.length", 2).and("not.contain", `${tag} Bravo`);
      pick("Filter by team", "All teams");
      pick("Filter by partner", s.partner);
      rows().should("have.length", 1).and("contain", `${tag} Alpha`);
      pick("Filter by partner", "All partners");
      pick("Filter by listing", "Public");
      rows().should("have.length", 1).and("contain", `${tag} Alpha`);
      pick("Filter by listing", "Private");
      rows().should("have.length", 2);
      pick("Filter by question type", "User Input");
      table().contains("td.empty-row", "No exams found.");

      // "Clear" drops the search and every filter.
      table().contains(".panel-tools button", "Clear").click();
      table().find('input[aria-label="Search exams"]').should("have.value", "");
      table().find("select[aria-label^='Filter by']").each(($s) => expect($s.val()).to.eq(""));
      table().contains(".panel-tools button", "Clear").should("not.be.visible");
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
      modal().within(() => {
        cy.contains("h3", "Edit exam");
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

      // The questions are shown as the exam has them.
      tab("Questions");
      modal().find('select[aria-label="Category"]').should("have.length", 1).and("have.value", s.category);
      modal().find('input[aria-label="Number of questions"]').should("have.value", "2");
      modal().contains("p", "2 questions · 2 marks");

      tab("Proctoring");
      modal().contains("label", "Video proctoring").find("input").check();
      cy.get("#ax-warnings").clear().type("7");
      tab("Results");
      cy.get("#ax-show-result").select("Do not show the score");
      cy.get("#ax-leaderboard").select("Per schedule");
      cy.get("#ax-leaderboard-rows").clear().type("25");
      tab("Payment");
      modal().contains("label", "Public exam").find("input").check();

      modal().contains("button", "Save exam").click();
      cy.toast("Exam saved");
      cy.get("#adminExamModal").should("not.have.attr", "open");

      // The list shows the change; the exam keeps its id and its questions.
      table().contains("tbody tr", title).should("contain", s.exam.name);
      cell(title, "Duration").should("have.text", "75 min");
      cell(title, "Team").should("have.text", s.team);
      cell(title, "Listing").should("have.text", "Public");
      cy.api("studio.get_exam_detail", { name: s.exam.name }).then((e) => {
        expect(e).to.include({
          title, duration: 75, pass_percentage: 60, team: s.team, enable_video_proctoring: true, max_warning_count: 7,
          show_result: "Do Not Show Score", leaderboard: "Schedule Level", leaderboard_rows: 25, is_public: true,
          total_questions: 2,
        });
        expect(e.description).to.include("An end-to-end test exam.");
      });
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
    modal().contains("h3", "New exam");
    // Nothing to create until there is a title and a description.
    modal().contains("button", "Create exam").should("be.disabled");
    modal().contains("a", "Open the Studio").should("not.be.visible");
    modal().find(".dlg-foot").contains("button", "Delete").should("not.be.visible");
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
    modal().should("exist");

    modal().find('input[aria-label="Number of questions"]').clear().type("2");
    modal().contains("button", "Create exam").click();
    cy.toast("Exam created");
    cy.get("#adminExamModal").should("not.have.attr", "open");

    search(title);
    rows().should("have.length", 1);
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
      modal().find(".dlg-foot").contains("button", "Delete").click();
      cy.uiDialog().should("contain", "Delete this exam?");
      cy.confirmDialog("No");
      modal().contains("h3", "Edit exam");
      cy.sql("SELECT id FROM exams WHERE id = $1", [s.exam.name]).should("have.length", 1);

      modal().find(".dlg-foot").contains("button", "Delete").click();
      cy.confirmDialog("Yes");
      cy.toast("Exam deleted");
      cy.get("#adminExamModal").should("not.have.attr", "open");
      table().contains("td.empty-row", "No exams found.");
      cy.sql("SELECT id FROM exams WHERE id = $1", [s.exam.name]).should("have.length", 0);
    });
  });
});
