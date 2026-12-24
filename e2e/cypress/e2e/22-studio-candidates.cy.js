// The candidates of a schedule: adding them from the search, from a list of
// emails and from a batch, and what the page reports about duplicates and
// addresses it does not know.
import { uid, email, iso } from "../support/commands";
import {
  exactly,
  localStamp,
  farSlot,
  seedStudioExam,
  seedCandidate,
  seedBatch,
  seedTeam,
  openStudio,
  panel,
  selectExam,
  scheduleRow,
  selectSchedule,
  candidateRow,
  candidateDialog,
  expectError,
} from "../support/studio";

const addButton = () => candidateDialog().contains(".dlg-foot button", "Add candidates");
const mode = (label) => candidateDialog().find('[aria-label="How to add"]').contains("button", exactly(label));
const result = (who) => candidateDialog().contains(".results .item", who);
const registered = (schedule) =>
  cy.sql(
    "SELECT u.email, s.status, s.batch_id FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE s.schedule_id = $1 ORDER BY u.email",
    [schedule]
  );

// An exam with one upcoming schedule; returns {exam, schedule}.
function seedScheduled(over) {
  const exam = seedStudioExam(over);
  const schedule = uid("Schedule");
  cy.seedSchedule(exam.name, { schedule_name: schedule, start_date_time: localStamp(farSlot()) });
  return { exam, schedule };
}

// Opens the studio on the schedule and its "Add candidates" dialog.
function openAddDialog(exam, schedule) {
  openStudio("exams");
  selectExam(exam.title);
  selectSchedule(schedule);
  panel("Candidates").contains("No candidates").should("be.visible");
  panel("Candidates").contains("button", "+ Add").click();
  candidateDialog().should("have.attr", "open");
}

function search(text) {
  cy.intercept("POST", "/api/studio/search_users").as("userSearch");
  cy.get("#candidate-search").clear();
  cy.get("#candidate-search").type(text, { delay: 0 });
  cy.wait("@userSearch");
}

describe("candidates of a schedule, as an admin", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("adds existing users found by name or email", () => {
    const { exam, schedule } = seedScheduled();
    const byName = seedCandidate("Byname");
    const byEmail = seedCandidate("Byemail");
    const other = seedCandidate("Unpicked");
    openAddDialog(exam, schedule);

    mode("Existing users").should("have.attr", "aria-pressed", "true");
    addButton().should("be.disabled");

    // One letter is not searched for.
    cy.get("#candidate-search").type("B");
    candidateDialog().contains("No users found.").should("be.visible");
    candidateDialog().find(".results").should("not.be.visible");

    search(byName.first);
    result(byName.full).should("contain", byName.email).click();
    result(byName.full).find("input[type=checkbox]").should("be.checked");
    candidateDialog().contains("1 user(s) selected").should("be.visible");
    addButton().should("be.enabled");

    // A second search keeps the first pick.
    search(byEmail.email);
    result(byEmail.full).find("input[type=checkbox]").check();
    candidateDialog().contains("2 user(s) selected").should("be.visible");

    // Picking and un-picking a third.
    search(other.first);
    result(other.full).click();
    candidateDialog().contains("3 user(s) selected");
    result(other.full).click();
    candidateDialog().contains("2 user(s) selected");

    addButton().click();
    cy.toast("2 candidate(s) added");
    candidateDialog().should("not.have.attr", "open");

    panel("Candidates").find("h2 .count").should("have.text", "2");
    candidateRow(byName.full).contains(".badge", "Registered").should("have.attr", "data-variant", "info");
    candidateRow(byEmail.full).contains(".badge", "Registered");
    panel("Candidates").contains(other.full).should("not.exist");
    scheduleRow(schedule).contains("span", "2 candidates").should("be.visible");
    registered(schedule).then((rows) => {
      expect(rows.map((r) => r.email).sort()).to.deep.eq([byName.email, byEmail.email].sort());
      rows.forEach((r) => expect(r.status).to.eq("Registered"));
    });

    // An admin can open each paper.
    cy.sql("SELECT s.id FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE s.schedule_id = $1 AND u.email = $2", [
      schedule,
      byName.email,
    ]).then((rows) => {
      candidateRow(byName.full)
        .contains("a", "Open submission")
        .should("have.attr", "href", `/admin/submissions/${encodeURIComponent(rows[0].id)}`);
    });
  });

  it("finds candidates only: staff without the candidate role and disabled users are left out", () => {
    const { exam, schedule } = seedScheduled();
    const token = uid("Findme").replace(/-/g, "");
    const staff = email("staff");
    const off = email("off");
    const cand = email("cand");
    cy.ensureUser({ email: staff, first_name: token, last_name: "Staff", roles: ["manager"] });
    cy.ensureUser({ email: off, first_name: token, last_name: "Disabled" });
    cy.ensureUser({ email: cand, first_name: token, last_name: "Candidate" });
    cy.sql("UPDATE users SET enabled = FALSE WHERE email = $1 RETURNING id", [off]).should("have.length", 1);

    openAddDialog(exam, schedule);
    search(token);
    candidateDialog().find(".results .item").should("have.length", 1);
    result(`${token} Candidate`).should("contain", cand);

    search(`${token}-nobody`);
    candidateDialog().contains("No users found.").should("be.visible");
    candidateDialog().find(".results").should("not.be.visible");
  });

  it("adds candidates from a list of emails and reports duplicates and unknown addresses", () => {
    const { exam, schedule } = seedScheduled();
    const already = seedCandidate("Already");
    const fresh = seedCandidate("Fresh");
    const second = seedCandidate("Second");
    const unknown = email("nobody");
    cy.addCandidates(schedule, [already.email]);

    openStudio("exams");
    selectExam(exam.title);
    selectSchedule(schedule);
    candidateRow(already.full).should("be.visible");
    panel("Candidates").contains("button", "+ Add").click();
    mode("By email").click();
    candidateDialog().contains("Only existing users are added.").should("be.visible");
    addButton().should("be.disabled");

    // Commas, new lines and upper case are all taken.
    cy.get("#candidate-emails").type(`${fresh.email.toUpperCase()}, ${already.email}\n${unknown}; ${second.email}`, { delay: 0 });
    addButton().should("be.enabled").click();
    cy.toast(`2 candidate(s) added, 1 already registered, not added: ${unknown}`).should("have.attr", "data-variant", "success");

    panel("Candidates").find("h2 .count").should("have.text", "3");
    candidateRow(fresh.full).should("be.visible");
    candidateRow(second.full).should("be.visible");
    scheduleRow(schedule).contains("span", "3 candidates");
    registered(schedule).then((rows) => {
      expect(rows.map((r) => r.email).sort()).to.deep.eq([already.email, fresh.email, second.email].sort());
    });
    cy.sql("SELECT id FROM users WHERE email = $1", [unknown]).should("have.length", 0);
  });

  it("adds no one when every address is unknown, disabled or already registered", () => {
    const { exam, schedule } = seedScheduled();
    const already = seedCandidate("Already");
    const off = seedCandidate("Off");
    cy.addCandidates(schedule, [already.email]);
    cy.sql("UPDATE users SET enabled = FALSE WHERE email = $1 RETURNING id", [off.email]).should("have.length", 1);

    openStudio("exams");
    selectExam(exam.title);
    selectSchedule(schedule);
    panel("Candidates").contains("button", "+ Add").click();
    mode("By email").click();
    cy.get("#candidate-emails").type(`${already.email}, ${off.email}, not-an-email`, { delay: 0 });
    addButton().click();
    cy.toast(`0 candidate(s) added, 1 already registered, not added: ${off.email}, not-an-email`).should("have.attr", "data-variant", "warning");
    candidateDialog().should("not.have.attr", "open");
    panel("Candidates").find("h2 .count").should("have.text", "1");
    registered(schedule).should("have.length", 1);
  });

  it("adds everyone in a batch, once", () => {
    const { exam, schedule } = seedScheduled();
    const a = seedCandidate();
    const b = seedCandidate();
    const batch = seedBatch([a.email, b.email]);
    const empty = seedBatch([]);

    openAddDialog(exam, schedule);
    mode("By batch").click();
    candidateDialog().contains("Everyone in the batch is added as a candidate.").should("be.visible");
    addButton().should("be.disabled");
    cy.get("#candidate-batch").find(`option[value="${empty}"]`).should("exist");
    cy.get("#candidate-batch").select(batch);
    addButton().should("be.enabled").click();
    cy.toast("2 candidate(s) added");

    panel("Candidates").find("h2 .count").should("have.text", "2");
    candidateRow(a.full).should("be.visible");
    candidateRow(b.full).should("be.visible");
    registered(schedule).then((rows) => {
      expect(rows).to.have.length(2);
      rows.forEach((r) => expect(r.batch_id).to.eq(batch));
    });

    // The same batch again adds nobody.
    panel("Candidates").contains("button", "+ Add").click();
    mode("By batch").click();
    cy.get("#candidate-batch").should("have.value", "");
    cy.get("#candidate-batch").select(batch);
    addButton().click();
    cy.toast("0 candidate(s) added, 2 already registered");
    registered(schedule).should("have.length", 2);
  });

  it("starts each visit to the dialog empty", () => {
    const { exam, schedule } = seedScheduled();
    const who = seedCandidate("Forgotten");
    openAddDialog(exam, schedule);
    search(who.first);
    result(who.full).click();
    mode("By email").click();
    cy.get("#candidate-emails").type(who.email, { delay: 0 });
    candidateDialog().contains(".dlg-foot button", "Close").click();
    candidateDialog().should("not.have.attr", "open");
    registered(schedule).should("have.length", 0);

    panel("Candidates").contains("button", "+ Add").click();
    mode("Existing users").should("have.attr", "aria-pressed", "true");
    cy.get("#candidate-search").should("have.value", "");
    candidateDialog().contains("user(s) selected").should("not.be.visible");
    addButton().should("be.disabled");
    mode("By email").click();
    cy.get("#candidate-emails").should("have.value", "");
  });

  it("takes candidates while a schedule runs, and none once it is over", () => {
    const exam = seedStudioExam();
    const schedule = uid("Running");
    const who = seedCandidate("Latecomer");
    cy.seedSchedule(exam.name, { schedule_name: schedule, start_date_time: iso(-1) });

    openStudio("exams");
    selectExam(exam.title);
    selectSchedule(schedule);
    panel("Candidates").contains("button", "+ Add").click();
    mode("By email").click();
    cy.get("#candidate-emails").type(who.email, { delay: 0 });

    // The schedule ends while the dialog is open.
    cy.shiftSchedule(schedule, -600);
    addButton().click();
    expectError("This schedule is over; candidates can no longer be added");
    registered(schedule).should("have.length", 0);

    cy.reload();
    selectExam(exam.title);
    selectSchedule(schedule);
    panel("Candidates").contains("No candidates").should("be.visible");
    panel("Candidates").contains("button", "+ Add").should("not.be.visible");
  });

  it("shows each schedule's own candidates", () => {
    const exam = seedStudioExam();
    const first = uid("First");
    const second = uid("Second");
    const a = seedCandidate("Alpha");
    const b = seedCandidate("Beta");
    cy.seedSchedule(exam.name, { schedule_name: first, start_date_time: localStamp(farSlot()) });
    cy.seedSchedule(exam.name, { schedule_name: second, start_date_time: localStamp(farSlot()) });
    cy.addCandidates(first, [a.email]);
    cy.addCandidates(second, [a.email, b.email]);

    openStudio("exams");
    selectExam(exam.title);
    selectSchedule(first);
    panel("Candidates").find(".item").should("have.length", 1);
    candidateRow(a.full).should("be.visible");
    selectSchedule(second);
    panel("Candidates").find(".item").should("have.length", 2);
    candidateRow(b.full).should("be.visible");
    scheduleRow(first).should("not.have.class", "active");
  });
});

describe("candidates of a schedule, as a manager", () => {
  const manager = email("mgr");
  let team;

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Candidate", last_name: "Manager", roles: ["manager"] });
    cy.then(() => {
      team = seedTeam(manager);
    });
  });

  it("adds candidates to a schedule of the team, without the admin's links", () => {
    cy.loginAdmin();
    const exam = seedStudioExam({ team });
    const schedule = uid("Team Schedule");
    const who = seedCandidate("Teamcand");
    cy.seedSchedule(exam.name, { schedule_name: schedule, start_date_time: localStamp(farSlot()) });

    cy.login(manager);
    openAddDialog(exam, schedule);
    search(who.first);
    result(who.full).click();
    addButton().click();
    cy.toast("1 candidate(s) added");
    candidateRow(who.full).contains(".badge", "Registered");
    candidateRow(who.full).contains("a", "Open submission").should("not.exist");
    registered(schedule).should("have.length", 1);
  });

  it("cannot add candidates to another team's schedule", () => {
    cy.loginAdmin();
    const other = seedTeam();
    const exam = seedStudioExam({ team: other });
    const schedule = uid("Their Schedule");
    const who = seedCandidate();
    cy.seedSchedule(exam.name, { schedule_name: schedule, start_date_time: localStamp(farSlot()) });

    cy.login(manager);
    cy.api("studio.add_candidates_to_schedule", { schedule_name: schedule, emails: who.email }, { raw: true })
      .its("status")
      .should("eq", 403);
    cy.api("studio.get_schedule_candidates", { schedule }, { raw: true }).its("status").should("eq", 403);
    registered(schedule).should("have.length", 0);
  });
});
