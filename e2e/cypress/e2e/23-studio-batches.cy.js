// The studio's Batches section: making a batch, filling it with existing
// users and with new ones (one at a time or from a CSV file), taking people
// out, and what joining a batch does for a schedule that follows it.
import { uid, email } from "../support/commands";
import {
  exactly,
  localStamp,
  farSlot,
  seedStudioExam,
  seedCandidate,
  seedBatch,
  openStudio,
  panel,
  selectExam,
  newSchedule,
  scheduleDialog,
  candidateDialog,
  selectSchedule,
  expectError,
  textFile,
} from "../support/studio";

const batchDialog = () => cy.get("#batchCreateModal");
const existingDialog = () => cy.get("#addExistingUsersModal");
const batchRow = (name) => panel("Batches").contains(".item .item-title", exactly(name)).closest(".item");
const userRow = (who) => panel("Users in batch").contains(".item .item-sub", exactly(who)).closest(".item");
const members = (batch) =>
  cy
    .sql("SELECT u.email FROM batch_users bu JOIN users u ON u.id = bu.user_id WHERE bu.batch_id = $1", [batch])
    .then((rows) => rows.map((r) => r.email).sort());
const newUsers = () => panel("Add new users");
// importDialog is the open CSV import of the selected batch.
const importDialog = () => cy.get("#batchImportModal[open]");
// openImport opens it from the "Add new users" panel.
const openImport = () => {
  newUsers().contains("button", "Import CSV").click();
  importDialog().should("be.visible");
};

// openBatch opens the section and picks a batch that was seeded.
function openBatch(name) {
  openStudio("batches");
  cy.get('input[aria-label="Search batches"]').type(name, { delay: 0 });
  batchRow(name).click();
  batchRow(name).should("have.class", "active");
  panel("Users in batch").contains("Loading users").should("not.be.visible");
}

describe("studio batches, as an admin", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("creates a batch and opens it", () => {
    const name = uid("Batch");
    openStudio("batches");
    cy.contains("h2", "Batches");
    panel("Users in batch").contains("Select a batch").should("be.visible");
    panel("Users in batch").contains("button", "+ Add existing").should("not.be.visible");
    newUsers().contains("Select a batch").should("be.visible");

    cy.contains("button", "+ New batch").click();
    batchDialog().should("have.attr", "open");
    batchDialog().contains("button", "Create batch").should("be.disabled");
    // Blanks are not a name.
    cy.get("#batch-name").type("   ");
    batchDialog().contains("button", "Create batch").should("be.disabled");
    cy.get("#batch-name").clear();
    cy.get("#batch-name").type(`  ${name}  `, { delay: 0 });
    cy.get("#batch-description").type("Evening cohort", { delay: 0 });
    batchDialog().contains("button", "Create batch").should("be.enabled").click();
    cy.toast("Batch created");
    batchDialog().should("not.have.attr", "open");

    // The new batch is listed, selected and empty.
    batchRow(name).should("have.class", "active").find(".item-sub").should("have.text", "0 users · Evening cohort");
    panel("Users in batch").contains("No users in this batch").should("be.visible");
    panel("Users in batch").contains("button", "+ Add existing").should("be.visible");
    cy.get("#batch-user-email").should("be.visible");
    cy.sql("SELECT id, description FROM batches WHERE id = $1", [name]).should("deep.eq", [
      { id: name, description: "Evening cohort" },
    ]);
  });

  it("refuses a second batch of the same name", () => {
    const name = seedBatch([]);
    openStudio("batches");
    cy.contains("button", "+ New batch").click();
    cy.get("#batch-name").type(name, { delay: 0 });
    batchDialog().contains("button", "Create batch").click();
    expectError(`A batch named ${name} already exists`);
    batchDialog().should("have.attr", "open");
    batchDialog().contains("button", "Create batch").should("be.enabled");
    cy.sql("SELECT id FROM batches WHERE id = $1", [name]).should("have.length", 1);
  });

  it("filters the batches by name and description", () => {
    const token = uid("Morning").replace(/-/g, "");
    const a = seedBatch([], `${token} group`);
    const b = seedBatch([]);
    openStudio("batches");
    batchRow(a).should("exist");
    batchRow(b).should("exist");

    const search = () => cy.get('input[aria-label="Search batches"]');
    search().type(a.toLowerCase(), { delay: 0 });
    panel("Batches").find(".item").should("have.length", 1);
    batchRow(a).should("be.visible");

    search().clear();
    search().type(token, { delay: 0 });
    panel("Batches").find(".item").should("have.length", 1);
    batchRow(a).find(".item-sub").should("contain", `${token} group`);

    search().clear();
    search().type(`${token} nothing`, { delay: 0 });
    panel("Batches").contains("No batches found").should("be.visible");
    panel("Batches").find(".item").should("have.length", 0);

    search().clear();
    batchRow(b).should("exist");
  });

  it("adds existing users found by search", () => {
    const batch = seedBatch([]);
    const one = seedCandidate("Searchone");
    const two = seedCandidate("Searchtwo");
    openBatch(batch);

    panel("Users in batch").contains("button", "+ Add existing").click();
    existingDialog().should("have.attr", "open");
    existingDialog().contains("button", "Add to batch").should("be.disabled");

    cy.get("#batch-existing-search").type(one.first, { delay: 0 });
    existingDialog().contains(".results .item", one.full).should("contain", one.email).click();
    existingDialog().contains("1 user(s) selected").should("be.visible");
    cy.get("#batch-existing-search").clear();
    cy.get("#batch-existing-search").type(two.email, { delay: 0 });
    existingDialog().contains(".results .item", two.full).find("input[type=checkbox]").check();
    existingDialog().contains("2 user(s) selected").should("be.visible");

    existingDialog().contains("button", "Add to batch").click();
    cy.toast("2 added");
    existingDialog().should("not.have.attr", "open");

    panel("Users in batch").find("h2 .count").should("have.text", "2");
    userRow(one.email).find(".item-title").should("have.text", one.full);
    userRow(two.email).find(".item-title").should("have.text", two.full);
    batchRow(batch).find(".item-sub").should("have.text", "2 users");
    members(batch).should("deep.eq", [one.email, two.email].sort());
  });

  it("adds a pasted list of emails and reports who was there already or is unknown", () => {
    const already = seedCandidate("Already");
    const fresh = seedCandidate("Fresh");
    const second = seedCandidate("Second");
    const unknown = email("nobody");
    const batch = seedBatch([already.email]);
    openBatch(batch);
    userRow(already.email).should("be.visible");

    panel("Users in batch").contains("button", "+ Add existing").click();
    existingDialog().contains("button", "Paste emails").click();
    existingDialog().contains("button", "Add to batch").should("be.disabled");
    cy.get("#batch-existing-emails").type(`${fresh.email}; ${already.email}\n${unknown}, ${second.email.toUpperCase()}`, {
      delay: 0,
    });
    existingDialog().contains("button", "Add to batch").click();
    cy.toast("2 added, 1 already in batch, 1 not found").should("have.attr", "data-variant", "success");

    panel("Users in batch").find("h2 .count").should("have.text", "3");
    batchRow(batch).find(".item-sub").should("have.text", "3 users");
    members(batch).should("deep.eq", [already.email, fresh.email, second.email].sort());

    // Nothing new: a warning, and the batch is as it was.
    panel("Users in batch").contains("button", "+ Add existing").click();
    existingDialog().contains("button", "Paste emails").click();
    cy.get("#batch-existing-emails").should("have.value", "");
    cy.get("#batch-existing-emails").type(`${already.email}, ${unknown}`, { delay: 0 });
    existingDialog().contains("button", "Add to batch").click();
    // (Matched whole: the first toast, still up, ends with the same words.)
    cy.get("output.toast")
      .filter((_, el) => el.textContent.trim() === "1 already in batch, 1 not found")
      .should("have.length", 1)
      .and("have.attr", "data-variant", "warning");
    members(batch).should("have.length", 3);
  });

  it("creates a user straight into the batch and sends them a link to set a password", () => {
    const batch = seedBatch([]);
    const who = email("new");
    const first = uid("Newbie").replace(/-/g, "");
    openBatch(batch);

    const create = () => newUsers().contains("button", "Create and add");
    create().should("be.disabled");
    cy.get("#batch-user-email").type(who, { delay: 0 });
    create().should("be.disabled");
    cy.get("#batch-user-first").type(first, { delay: 0 });
    create().should("be.enabled");
    cy.get("#batch-user-last").type("Person", { delay: 0 });
    create().click();
    cy.toast("User created and added to batch");

    // The form is ready for the next one.
    cy.get("#batch-user-email").should("have.value", "");
    cy.get("#batch-user-first").should("have.value", "");
    userRow(who).find(".item-title").should("have.text", `${first} Person`);
    batchRow(batch).find(".item-sub").should("have.text", "1 users");
    members(batch).should("deep.eq", [who]);

    cy.sql(
      "SELECT u.full_name, u.enabled, ARRAY_TO_STRING(ARRAY(SELECT role FROM user_roles r WHERE r.user_id = u.id ORDER BY role), ',') AS roles FROM users u WHERE u.email = $1",
      [who]
    ).should("deep.eq", [{ full_name: `${first} Person`, enabled: true, roles: "candidate" }]);
    cy.mail(who).then((mails) => {
      expect(mails).to.have.length(1);
      expect(mails[0].links.join(" ")).to.contain("/set-password");
    });
  });

  it("adds someone who already has an account without creating them again", () => {
    const batch = seedBatch([]);
    const known = seedCandidate("Known");
    openBatch(batch);
    cy.get("#batch-user-email").type(known.email, { delay: 0 });
    cy.get("#batch-user-first").type("Someone", { delay: 0 });
    newUsers().contains("button", "Create and add").click();
    cy.toast("User already exists").should("have.attr", "data-variant", "warning");

    // They join the batch under the name they already have.
    userRow(known.email).find(".item-title").should("have.text", known.full);
    members(batch).should("deep.eq", [known.email]);
    cy.sql("SELECT full_name FROM users WHERE email = $1", [known.email]).should("deep.eq", [{ full_name: known.full }]);
    cy.mail(known.email).should("have.length", 0);
  });

  it("refuses a new user whose email is not an address", () => {
    const batch = seedBatch([]);
    openBatch(batch);
    cy.get("#batch-user-email").type("not-an-address", { delay: 0 });
    cy.get("#batch-user-first").type("Nobody", { delay: 0 });
    newUsers().contains("button", "Create and add").click();
    cy.toast("Invalid email format").should("have.attr", "data-variant", "danger");
    // What was typed is kept, to be corrected.
    cy.get("#batch-user-email").should("have.value", "not-an-address");
    panel("Users in batch").contains("No users in this batch").should("be.visible");
    members(batch).should("have.length", 0);
  });

  it("imports users from a CSV file", () => {
    const batch = seedBatch([]);
    const known = seedCandidate("Csvknown");
    const one = email("csv");
    const two = email("csv");
    const csv = [
      "Email, First_Name ,last_name",
      `${one},Ada,Lovelace`,
      `"${two}","Grace",`,
      `${known.email},Known,Person`,
      "broken-address,Bad,Row",
      `${email("csv")},,NoFirstName`,
      "",
    ].join("\r\n");

    openBatch(batch);
    openImport();
    importDialog().contains("Drop a CSV file here, or click to browse").should("be.visible");
    importDialog()
      .contains("a", "Download the template")
      .should("have.attr", "href").and("match", /^\/static\/templates\/batch_users\.csv\?v=/)
      .then((href) => cy.request(href).its("body").should("match", /^email,first_name,last_name\n/));
    importDialog().find('input[type=file][accept=".csv"]').selectFile(textFile(csv, "people.csv", "text/csv"), { force: true });

    // The file is read and shown before anything is created.
    importDialog().contains("strong", "people.csv").should("be.visible");
    importDialog().find("tbody tr").should("have.length", 5);
    importDialog().find("tbody tr").eq(0).find("td").then(($td) => {
      expect([...$td].map((td) => td.textContent)).to.deep.eq(["2", one, "Ada", "Lovelace", ""]);
    });
    importDialog().find("tbody tr").eq(1).find("td").then(($td) => {
      expect([...$td].map((td) => td.textContent)).to.deep.eq(["3", two, "Grace", "", ""]);
    });
    importDialog().find("tbody tr").eq(4).within(() => {
      cy.get("td").first().should("have.text", "6");
      cy.get("td").last().should("have.text", "Missing first name");
    });
    importDialog().contains("5 row(s) read").should("be.visible");
    cy.sql("SELECT id FROM users WHERE email = ANY($1::TEXT[])", [`{${one},${two}}`]).should("have.length", 0);

    importDialog().contains("button", "Import 5 users").click();
    cy.toast("2 created, 1 existing skipped, 2 errors").should("have.attr", "data-variant", "success");

    // The drop zone is back, the rows that failed are listed with their
    // line in the file, and the batch has the three good rows.
    importDialog().contains("Drop a CSV file here, or click to browse").should("be.visible");
    importDialog().contains("Last import: 2 created, 1 already had an account, 2 not imported.").should("be.visible");
    importDialog().find(".import-result tbody tr").should("have.length", 2);
    importDialog().find(".import-result tbody tr").eq(1).find("td").then(($td) => {
      expect([...$td].map((td) => td.textContent).slice(0, 1)).to.deep.eq(["6"]);
      expect($td[2].textContent).to.eq("First name is required");
    });
    cy.sql("SELECT status, total, csv FROM user_imports WHERE batch_id = $1", [batch]).should("deep.eq", [
      { status: "Done", total: 5, csv: "" },
    ]);
    importDialog().find(".dlg-foot").contains("button", "Close").click();
    cy.get("#batchImportModal").should("not.have.attr", "open");
    panel("Users in batch").find("h2 .count").should("have.text", "3");
    userRow(one).find(".item-title").should("have.text", "Ada Lovelace");
    userRow(two).find(".item-title").should("have.text", "Grace");
    userRow(known.email).should("be.visible");
    members(batch).should("deep.eq", [one, two, known.email].sort());
    cy.mail(one).should("have.length", 1);
    cy.mail(two).should("have.length", 1);
    cy.sql("SELECT id FROM users WHERE email = 'broken-address'").should("have.length", 0);
  });

  it("explains what is wrong with a CSV file it cannot use", () => {
    const batch = seedBatch([]);
    openBatch(batch);
    openImport();
    const pick = (text) =>
      importDialog().find('input[type=file][accept=".csv"]').selectFile(textFile(text, "people.csv", "text/csv"), { force: true });
    const reset = () => {
      importDialog().find('button[aria-label="Remove file"]').click();
      importDialog().contains("Drop a CSV file here, or click to browse").should("be.visible");
    };

    pick("email,first_name\n");
    importDialog().find('[role="alert"]').should("be.visible").and("have.text", "CSV must have a header row and at least one data row");
    importDialog().contains("button", /^Import/).should("not.exist");
    reset();

    pick("name,first_name\nsomeone,Some\n");
    importDialog().find('[role="alert"]').should("have.text", "CSV must have an 'email' column");
    reset();

    pick("email,name\nsomeone@e2e.test,Some\n");
    importDialog().find('[role="alert"]').should("have.text", "CSV must have a 'first_name' column");
    reset();

    // A good file after the bad ones is read cleanly.
    pick(`email,first_name\n${email("csv")},Fine\n`);
    importDialog().find('[role="alert"]').should("not.be.visible");
    importDialog().contains("button", "Import 1 users").should("be.enabled");
    members(batch).should("have.length", 0);
  });

  it("says so when the file is not a CSV file", () => {
    const batch = seedBatch([]);
    openBatch(batch);
    openImport();
    importDialog().find('input[type=file][accept=".csv"]').selectFile(textFile("email,first_name\na@e2e.test,A\n", "people.txt"), {
      force: true,
    });
    importDialog().contains("Please upload a .csv file").should("be.visible");
  });

  it("filters the users of a batch and removes one", () => {
    const stay = seedCandidate("Stays");
    const leave = seedCandidate("Leaves");
    const batch = seedBatch([stay.email, leave.email]);
    openBatch(batch);
    panel("Users in batch").find(".item").should("have.length", 2);

    const filter = () => cy.get('input[aria-label="Filter users"]');
    filter().type(leave.first.toLowerCase(), { delay: 0 });
    panel("Users in batch").find(".item").should("have.length", 1);
    userRow(leave.email).should("be.visible");
    filter().clear();
    filter().type(stay.email, { delay: 0 });
    panel("Users in batch").find(".item").should("have.length", 1);
    userRow(stay.email).should("be.visible");
    filter().clear();
    filter().type("no such person", { delay: 0 });
    panel("Users in batch").contains("No matching users").should("be.visible");
    filter().clear();
    panel("Users in batch").find(".item").should("have.length", 2);

    userRow(leave.email).find('button[aria-label="Remove from batch"]').click();
    cy.toast("User removed");
    panel("Users in batch").find(".item").should("have.length", 1);
    panel("Users in batch").contains(leave.email).should("not.exist");
    panel("Users in batch").find("h2 .count").should("have.text", "1");
    batchRow(batch).find(".item-sub").should("have.text", "1 users");
    members(batch).should("deep.eq", [stay.email]);
    // Leaving a batch does not remove the account.
    cy.sql("SELECT enabled FROM users WHERE email = $1", [leave.email]).should("deep.eq", [{ enabled: true }]);
  });

  it("shows each batch's own users", () => {
    const a = seedCandidate("Inalpha");
    const b = seedCandidate("Inbeta");
    const alpha = seedBatch([a.email]);
    const beta = seedBatch([b.email]);
    openStudio("batches");
    batchRow(alpha).find(".item-sub").should("have.text", "1 users");
    batchRow(alpha).click();
    userRow(a.email).should("be.visible");
    panel("Users in batch").contains(b.email).should("not.exist");
    batchRow(beta).click();
    batchRow(beta).should("have.class", "active");
    batchRow(alpha).should("not.have.class", "active");
    userRow(b.email).should("be.visible");
    panel("Users in batch").contains(a.email).should("not.exist");
  });

  it("registers whoever joins a batch for the schedules that follow it", () => {
    const first = seedCandidate("Founder");
    const joiner = seedCandidate("Joiner");
    const created = email("new");
    const batch = seedBatch([first.email]);
    const exam = seedStudioExam();
    const follows = uid("Follows");
    const ignores = uid("Ignores");
    cy.seedSchedule(exam.name, { schedule_name: follows, start_date_time: localStamp(farSlot()), auto_assign_batch_users: 1 });
    cy.seedSchedule(exam.name, { schedule_name: ignores, start_date_time: localStamp(farSlot()) });
    cy.api("studio.set_schedule_batches", { schedule: follows, batches: [batch] });
    cy.api("studio.set_schedule_batches", { schedule: ignores, batches: [batch] });
    const registered = (schedule) =>
      cy
        .sql("SELECT u.email FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE s.schedule_id = $1", [schedule])
        .then((rows) => rows.map((r) => r.email).sort());
    registered(follows).should("deep.eq", [first.email]);

    openBatch(batch);
    // An existing user, added from the dialog.
    panel("Users in batch").contains("button", "+ Add existing").click();
    existingDialog().contains("button", "Paste emails").click();
    cy.get("#batch-existing-emails").type(joiner.email, { delay: 0 });
    existingDialog().contains("button", "Add to batch").click();
    cy.toast("1 added");
    // And one created on the spot.
    cy.get("#batch-user-email").type(created, { delay: 0 });
    cy.get("#batch-user-first").type("Created", { delay: 0 });
    newUsers().contains("button", "Create and add").click();
    cy.toast("User created and added to batch");

    registered(follows).should("deep.eq", [first.email, joiner.email, created].sort());
    registered(ignores).should("deep.eq", [first.email]);
  });

  it("offers a new batch to schedules and to the candidates dialog", () => {
    const name = uid("Offered");
    const exam = seedStudioExam();
    const schedule = uid("Schedule");
    cy.seedSchedule(exam.name, { schedule_name: schedule, start_date_time: localStamp(farSlot()) });
    openStudio("batches");
    cy.contains("button", "+ New batch").click();
    cy.get("#batch-name").type(name, { delay: 0 });
    batchDialog().contains("button", "Create batch").click();
    cy.toast("Batch created");

    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    scheduleDialog().find('[aria-label="Batches"]').contains("button", exactly(name)).should("be.visible");
    scheduleDialog().contains(".dlg-foot button", "Close").click();
    selectSchedule(schedule);
    panel("Candidates").contains("button", "+ Add").click();
    candidateDialog().find('[aria-label="How to add"]').contains("button", "By batch").click();
    cy.get("#candidate-batch").find(`option[value="${name}"]`).should("exist");
  });

  it("drops a deleted batch from the list (the page itself has no delete)", () => {
    const who = seedCandidate("Orphan");
    const batch = seedBatch([who.email]);
    openStudio("batches");
    batchRow(batch).should("exist");
    // Nothing on the page deletes a batch; the API does.
    cy.get("section.view:visible").contains("button", /delete/i).should("not.exist");
    cy.api("studio.delete_batch", { batch_name: batch }).should("deep.eq", { ok: true });
    cy.reload();
    cy.get("section.view:visible .page-head h2").should("be.visible");
    panel("Batches").find(".item").should("have.length.greaterThan", 0);
    panel("Batches").contains(".item-title", exactly(batch)).should("not.exist");
    cy.sql("SELECT id FROM batches WHERE id = $1", [batch]).should("have.length", 0);
    // Its members keep their accounts.
    cy.sql("SELECT id FROM users WHERE email = $1", [who.email]).should("have.length", 1);
  });
});

describe("studio batches, as a manager", () => {
  const manager = email("mgr");

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Batch", last_name: "Manager", roles: ["manager"] });
  });

  it("makes a batch and fills it", () => {
    const name = uid("Managed Batch");
    cy.loginAdmin();
    const who = seedCandidate("Managed");

    cy.login(manager);
    openStudio("batches");
    cy.contains("button", "+ New batch").click();
    cy.get("#batch-name").type(name, { delay: 0 });
    batchDialog().contains("button", "Create batch").click();
    cy.toast("Batch created");

    panel("Users in batch").contains("button", "+ Add existing").click();
    cy.get("#batch-existing-search").type(who.email, { delay: 0 });
    existingDialog().contains(".results .item", who.full).click();
    existingDialog().contains("button", "Add to batch").click();
    cy.toast("1 added");
    userRow(who.email).should("be.visible");
    members(name).should("deep.eq", [who.email]);
  });
});
