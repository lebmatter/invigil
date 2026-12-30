// Exam teams: the admin page that defines them, and what a team's managers
// then see in the studio.
import { email, uid, choice } from "../support/commands";

// The list of teams, the row of one (searched for: the list is paged) and
// the page a row opens. A cell of a row is found by its column heading.
const table = () => cy.get('[data-table="teams"]');
const page = () => cy.get("#team-page");
const teamTab = (name) => page().contains(".studio-tabs a", name).click();
const backToList = () => page().contains(".page-head .crumb", "Teams").click();
const newTeam = () => cy.get("#adminNewTeamModal[open]");
const pageOf = (name, view) => `/admin/teams/${encodeURIComponent(name)}${view ? "/" + view : ""}`;

function teamRow(name) {
  cy.get('[data-table="teams"] input[type=search]').then(($in) => {
    if ($in.val() !== name) cy.wrap($in).clear({ force: true }).type(name, { force: true });
  });
  return table().contains("tbody tr", name);
}

function cell(name, heading) {
  return table()
    .contains("th", heading)
    .then(($th) => $th.parent().children("th").index($th))
    .then((i) => teamRow(name).find("td").eq(i));
}

function saveTeam() {
  page().recordSave();
}

describe("admin: teams", () => {
  beforeEach(() => {
    cy.loginAdmin();
    cy.visit("/admin/teams");
    cy.contains("h1", "Teams");
  });

  it("creates a team in a dialog, opens its page, and refuses a second one of the same name", () => {
    const name = uid("Team");
    cy.contains("button", "+ New team").click();
    newTeam().contains("h3", "New team");
    newTeam().contains("button", "Create team").should("be.disabled");
    cy.get("#team-name").type(name);
    cy.get("#new-team-desc").type("Made by a test");
    newTeam().contains("button", "Create team").click();
    cy.toast("Team created");

    // The new team's page, with every tab.
    cy.get("#adminNewTeamModal").should("not.have.attr", "open");
    cy.location("pathname").should("eq", pageOf(name));
    page().contains("h1", name);
    page().contains(".page-head p", "Made by a test");
    page().contains('[role="status"]', "Loading").should("not.be.visible");
    cy.get("#team-desc").should("have.value", "Made by a test");
    page().find(".studio-tabs a").should("have.length", 4);
    backToList();

    teamRow(name).should("contain", "Made by a test");
    cell(name, "Managers").should("have.text", "0");
    cell(name, "Exams").should("have.text", "0");
    cell(name, "Question categories").should("have.text", "0");
    cell(name, "Questions shared with").should("have.text", "This team only");
    cell(name, "Results shared with").should("have.text", "This team only");

    cy.contains("button", "+ New team").click();
    cy.get("#team-name").type(name);
    newTeam().contains("button", "Create team").click();
    cy.uiDialog().should("contain", `A team named ${name} already exists`);
  });

  it("adds and removes managers, who get the manager role", () => {
    const name = uid("Team");
    const who = email("teammgr");
    cy.ensureUser({ email: who, first_name: "Mona", last_name: "Manager" });
    cy.api("admin.save_team", { team_name: name });
    cy.reload();

    teamRow(name).click();
    cy.location("pathname").should("eq", pageOf(name));
    cy.get("#team-desc").type("Not saved yet");
    teamTab("Managers");
    cy.location("pathname").should("eq", pageOf(name, "managers"));
    page().contains("No managers.").should("be.visible");
    cy.get('input[aria-label="Manager email"]').type(who);
    page().contains(".line button", "Add").click();
    page().contains(".item.static", "Mona Manager").should("contain", who);
    page().contains(".studio-tabs a", "Managers").find(".count").should("have.text", "1");
    cy.sql("SELECT role FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = $1 ORDER BY role", [who]).then((rows) => {
      expect(rows.map((r) => r.role)).to.include("manager");
    });

    // Twice is refused; so is someone who does not exist.
    cy.get('input[aria-label="Manager email"]').type(who + "{enter}");
    cy.uiDialog().should("contain", "This user already manages the team").find('button[aria-label="Close"]').click();
    cy.get('input[aria-label="Manager email"]').clear().type(email("nobody") + "{enter}");
    cy.uiDialog().should("contain", "not found").find('button[aria-label="Close"]').click();

    page().contains(".item.static", who).contains("button", "Remove").click();
    page().contains("No managers.").should("be.visible");
    // Changing the managers leaves the other tabs as edited.
    teamTab("Details");
    cy.get("#team-desc").should("have.value", "Not saved yet");

    // The list counts the managers.
    backToList();
    cell(name, "Managers").should("have.text", "0");

    // A tab's address opens the page on it.
    cy.visit(pageOf(name, "managers"));
    page().contains(".studio-tabs a[aria-current=page]", "Managers");
    page().contains("No managers.").should("be.visible");
  });

  it("sets who else sees a team's questions and results", () => {
    const a = uid("Team");
    const b = uid("Team");
    cy.api("admin.save_team", { team_name: a });
    cy.api("admin.save_team", { team_name: b });
    cy.visit(pageOf(a)); // Sharing is a card of the Details tab.

    cy.get("#team-vis-questions").select("All teams");
    saveTeam();
    cy.toast("Team saved");

    // "Selected teams" needs at least one team.
    cy.get("#team-vis-results").select("Selected teams");
    saveTeam();
    cy.uiDialog().should("contain", "Choose the teams to share with").find('button[aria-label="Close"]').click();
    cy.get("#team-vis-results").closest("[data-field]").contains(".checks label", b).find("input").check();
    // A team cannot be shared with itself: it is not offered.
    page().find(".checks.col:visible").should("not.contain", a);
    saveTeam();
    cy.toast("Team saved");

    cy.api("admin.get_teams").then((teams) => {
      const t = teams.find((x) => x.name === a);
      expect(t.questions_visibility).to.eq("all");
      expect(t.results_visibility).to.eq("selected");
      expect(t.results_teams).to.deep.eq([b]);
    });

    // The list shows it and narrows to the teams that share in a given way.
    backToList();
    cell(a, "Questions shared with").should("have.text", "All teams");
    cell(a, "Results shared with").should("have.text", b);
    cy.get('[data-table="teams"] input[type=search]').clear();
    cy.dtFilter('[data-table="teams"]', "questions", "All teams");
    table().contains("tbody td:first-of-type", a);
    table().contains("tbody td:first-of-type", b).should("not.exist");
  });

  it("says so when the team does not exist", () => {
    cy.visit(pageOf(uid("Nobody")));
    page().find('[role="alert"]').should("be.visible").and("contain", "This team cannot be shown").and("contain", "There is no team called");
  });

  it("deletes an empty team but not one that owns content", () => {
    const empty = uid("Team");
    const full = uid("Team");
    cy.api("admin.save_team", { team_name: empty });
    cy.api("admin.save_team", { team_name: full });
    cy.seedCategory(uid("Cat"), full);
    cy.reload();

    cell(full, "Question categories").should("have.text", "1");
    teamRow(full).click();
    page().recordAction("Delete");
    // A team that owns content cannot go: the dialog says why and offers
    // only to archive it.
    cy.deleteDialog().should("contain", "still owns exams or question categories")
      .find(".dlg-foot").should("contain", "Archive instead").and("not.contain", "Delete");
    cy.answerDelete("Cancel");
    page().contains("h1", full);
    backToList();
    teamRow(full).should("exist");

    teamRow(empty).click();
    page().recordAction("Delete");
    cy.answerDelete("Cancel");
    page().contains("h1", empty);
    page().recordAction("Delete");
    cy.answerDelete("Delete");
    // Back on the list, with the team gone; Back does not return to it.
    cy.toast("Deleted team");
    cy.location("pathname").should("eq", "/admin/teams");
    page().should("not.be.visible");
    table().contains("td.none", "No teams match.");
  });
});

describe("teams in the studio", () => {
  const tag = uid("ts");
  const teamA = `${tag} Alpha`;
  const teamB = `${tag} Beta`;
  const mgrA = `${tag}-a@e2e.test`;
  const mgrB = `${tag}-b@e2e.test`;
  const catA = `${tag} Alpha questions`;
  const catOpen = `${tag} Open questions`;
  const examTitle = `${tag} Alpha exam`;
  let examA;

  const searchCategories = (text) => {
    cy.visit("/studio/questions");
    cy.get('input[aria-label="Search categories"]').type(text);
  };
  const searchExams = (text) => {
    cy.visit("/studio/exams");
    cy.get('input[aria-label="Search exams"]').type(text);
  };
  const setVisibility = (args) => {
    cy.loginAdmin();
    cy.api("admin.save_team", Object.assign({ name: teamA, team_name: teamA, questions_visibility: "team", results_visibility: "team" }, args));
  };

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: mgrA, first_name: "Alma", last_name: "Alpha" });
    cy.ensureUser({ email: mgrB, first_name: "Bert", last_name: "Beta" });
    cy.api("admin.save_team", { team_name: teamA });
    cy.api("admin.save_team", { team_name: teamB });
    cy.api("admin.add_team_manager", { team: teamA, email: mgrA });
    cy.api("admin.add_team_manager", { team: teamB, email: mgrB });
    // Content of no team, made by the admin.
    cy.seedCategory(catOpen);

    // What the Alpha manager makes belongs to Alpha without their saying so.
    cy.login(mgrA);
    cy.seedCategory(catA).its("team").should("eq", teamA);
    cy.seedQuestions([choice(catA, `${tag} q1`), choice(catA, `${tag} q2`)]);
    cy.seedExam({ title: examTitle, select_questions: [{ question_category: catA, no_of_questions: 2, mark_per_question: 1 }] }).then((e) => {
      expect(e.team).to.eq(teamA);
      examA = e.name;
    });
  });

  beforeEach(() => {
    setVisibility({});
  });

  it("shows a manager their own team's content, labelled with the team", () => {
    cy.login(mgrA);
    searchExams(tag);
    cy.contains("section.view:visible .item", examTitle).contains(".badge", teamA);
    searchCategories(tag);
    cy.contains("section.view:visible .item", catA).should("contain", "2 questions").contains(".badge", teamA);
    cy.contains("section.view:visible .item", catOpen);
  });

  it("hides one team's exams and questions from another team's manager", () => {
    cy.login(mgrB);
    searchExams(tag);
    cy.contains("No exams found").should("be.visible");
    cy.contains("section.view:visible .item", examTitle).should("not.exist");

    searchCategories(tag);
    // Content of no team stays open to every manager.
    cy.contains("section.view:visible .item", catOpen);
    cy.contains("section.view:visible .item", catA).should("not.exist");

    cy.api("studio.get_exam_detail", { name: examA }, { raw: true }).its("status").should("eq", 403);
    cy.api("studio.get_category_questions", { category: catA }, { raw: true }).its("status").should("eq", 403);
    cy.api("studio.get_exam_schedules", { exam: examA }, { raw: true }).its("status").should("eq", 403);
  });

  it("lets the other team read and use shared questions, not change them", () => {
    setVisibility({ questions_visibility: "all" });
    cy.login(mgrB);
    searchCategories(tag);
    cy.contains("section.view:visible .item", catA).within(() => {
      cy.contains(".badge", "Shared, read only");
    }).click();
    cy.contains("section.view:visible .panel", "Approved").within(() => {
      cy.contains(".badge", "Read only").should("be.visible");
      cy.get(".item").should("have.length", 2);
      cy.contains("button", "Save all").should("be.disabled");
    });
    // A read-only category cannot be moved to another team.
    cy.get("#category-team").should("not.be.visible");

    cy.api("studio.get_category_questions", { category: catA }).then((r) => {
      cy.api("studio.update_question", { name: r.questions[0].name, data: { question: "defaced" } }, { raw: true }).its("status").should("eq", 403);
      cy.api("studio.delete_question", { name: r.questions[0].name }, { raw: true }).its("status").should("eq", 403);
    });
    cy.api("studio.delete_category", { name: catA }, { raw: true }).its("status").should("eq", 403);

    // Shared questions can go into the other team's own exam.
    cy.seedExam({ select_questions: [{ question_category: catA, no_of_questions: 1, mark_per_question: 1 }] }).then((e) => {
      expect(e.team).to.eq(teamB);
      expect(e.total_questions).to.eq(1);
    });
    // The exam itself is still Alpha's alone.
    cy.api("studio.get_exam_detail", { name: examA }, { raw: true }).its("status").should("eq", 403);
  });

  it("shows shared results to the chosen team as results only", () => {
    setVisibility({ results_visibility: "selected", results_teams: [teamB] });
    cy.login(mgrB);
    searchExams(tag);
    cy.contains("section.view:visible .item", examTitle).within(() => {
      cy.contains(".badge", "Results only");
      cy.get('button[aria-label="Exam actions"]').click();
      cy.contains(".menu a", "Analyse exam").should("be.visible");
      cy.contains(".menu button", "Edit").should("not.be.visible");
      cy.contains(".menu button", "Duplicate").should("not.be.visible");
    });
    cy.contains("section.view:visible .item", examTitle).click();
    cy.contains("section.view:visible .panel", "Schedules").contains("button", "+ New").should("not.be.visible");

    // Results, not the exam: it still cannot be read or changed, and the
    // questions stay hidden.
    cy.api("studio.save_exam", { data: { name: examA, title: "Taken over" } }, { raw: true }).its("status").should("eq", 403);
    cy.api("studio.get_category_questions", { category: catA }, { raw: true }).its("status").should("eq", 403);
    cy.api("analyse.get", { exam: examA }).its("exam_title").should("eq", examTitle);
    cy.api("analyse.get", { exam: examA }).then((p) => {
      expect(p.cards.map((c) => c.kind), "no question cards").not.to.include("questions");
    });
  });

  it("keeps a manager from moving content into a team they do not manage", () => {
    cy.login(mgrA);
    cy.api("studio.set_category_team", { name: catA, team: teamB }, { raw: true }).then((res) => {
      expect(res.status).to.eq(403);
      expect(res.body.message).to.eq(`You do not manage the team ${teamB}`);
    });
    cy.api("studio.save_exam", { data: { name: examA, team: teamB } }, { raw: true }).its("status").should("eq", 403);
    cy.api("studio.create_category", { title: uid("Cat"), team: teamB }, { raw: true }).its("status").should("eq", 403);
    // Nor out of any team: that takes an admin.
    cy.api("studio.set_category_team", { name: catA, team: "" }, { raw: true }).then((res) => {
      expect(res.status).to.eq(403);
      expect(res.body.message).to.eq("Only an admin can take this out of its team");
    });
  });

  it("lets an admin see everything and move a category between teams", () => {
    const moving = `${tag} Moving questions`;
    cy.loginAdmin();
    cy.seedCategory(moving, teamA);
    searchCategories(tag);
    cy.contains("section.view:visible .item", catA);
    cy.contains("section.view:visible .item", catOpen);
    cy.contains("section.view:visible .item", moving).click();

    cy.get("#category-team").should("be.visible").and("have.value", teamA).select(teamB);
    cy.contains("section.view:visible .item", moving).contains(".badge", teamB);
    cy.api("studio.search_categories", { query: moving }).its("0.team").should("eq", teamB);

    cy.get("#category-team").select("No team");
    cy.contains("section.view:visible .item", moving).find(".badge").should("not.be.visible");
    cy.api("studio.search_categories", { query: moving }).its("0.team").should("be.null");
  });

  it("offers the team picker in the exam editor to those with a choice", () => {
    cy.loginAdmin();
    cy.visit("/studio/exams");
    cy.contains("button", "+ New exam").click();
    cy.get("#exam-team").should("be.visible").find("option").then(($o) => {
      const names = [...$o].map((o) => o.textContent);
      expect(names).to.include.members(["No team", teamA, teamB]);
    });

    // A manager of one team has that team and nothing else to choose.
    cy.login(mgrA);
    cy.visit("/studio/exams");
    cy.contains("button", "+ New exam").click();
    cy.get("#exam-team option").then(($o) => {
      const names = [...$o].map((o) => o.textContent);
      expect(names).to.include(teamA);
      expect(names).not.to.include(teamB);
    });
  });
});
