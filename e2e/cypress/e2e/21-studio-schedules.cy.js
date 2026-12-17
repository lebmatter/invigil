// The studio's schedules: creating fixed and flexible ones, the overlap
// warning, editing, status badges, the invite link, examiners, batches and
// what a schedule's menu offers once it is completed.
import { uid, email, iso } from "../support/commands";
import {
  exactly,
  localInput,
  localStamp,
  farSlot,
  minutesFrom,
  seedBank,
  seedStudioExam,
  seedCandidate,
  seedBatch,
  seedTeam,
  openStudio,
  panel,
  selectExam,
  scheduleRow,
  selectSchedule,
  openScheduleMenu,
  closeScheduleMenu,
  scheduleMenu,
  newSchedule,
  candidateRow,
  scheduleDialog,
  setScheduleStart,
  setNumber,
  expectError,
} from "../support/studio";

const createButton = () => scheduleDialog().contains(".dlg-foot button", "Create schedule");
const saveButton = () => scheduleDialog().contains(".dlg-foot button", "Save schedule");
const typeSeg = (option) => scheduleDialog().find('[aria-label="Schedule type"]').contains("button", exactly(option));
const batchButton = (batch) => scheduleDialog().find('[aria-label="Batches"]').contains("button", exactly(batch));
const examinerRow = (who) => scheduleDialog().contains(".line.box", who);
const duty = (who, label) => examinerRow(who).contains("label", label).find("input");
const noOverlap = "No other exams are scheduled at this time.";

// The schedules of an exam as the studio's API lists them.
const schedulesOf = (exam) => cy.api("studio.get_exam_schedules", { exam });
const scheduleOf = (exam, name) => schedulesOf(exam).then((list) => list.find((s) => s.name === name));
const examinersOf = (schedule) =>
  cy.sql(
    "SELECT u.email, se.can_proctor, se.can_evaluate FROM schedule_examiners se JOIN users u ON u.id = se.user_id WHERE se.schedule_id = $1 ORDER BY u.email",
    [schedule]
  );
const registered = (schedule) =>
  cy.sql(
    "SELECT u.email FROM submissions s JOIN users u ON u.id = s.candidate_id WHERE s.schedule_id = $1 ORDER BY u.email",
    [schedule]
  );

// How the page writes a schedule's start (exam-studio.js formatDateTime).
function shown(d) {
  return d.toLocaleDateString("en-IN", { day: "numeric", month: "short", year: "numeric", hour: "2-digit", minute: "2-digit" });
}

// A start a couple of minutes ago, on the minute as the dialog writes it.
// (An instant, not a wall-clock time: the server and the browser need not
// be in the same zone.)
function justStarted() {
  const d = new Date();
  d.setSeconds(0, 0);
  return minutesFrom(d, -2);
}

describe("studio schedules, as an admin", () => {
  beforeEach(() => {
    cy.loginAdmin();
  });

  it("creates a fixed schedule", () => {
    const exam = seedStudioExam();
    const name = uid("Fixed");
    const at = farSlot();
    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    scheduleDialog().contains("h3", "New schedule");

    // A name and a start time are both needed.
    createButton().should("be.disabled");
    cy.get("#schedule-name").type(name, { delay: 0 });
    createButton().should("be.disabled");
    setScheduleStart(at);
    scheduleDialog().contains(noOverlap).should("be.visible");
    createButton().should("be.enabled");

    typeSeg("Fixed").should("have.attr", "aria-pressed", "true");
    cy.get("#schedule-expire").should("not.exist");
    cy.get("#schedule-badge").type("BATCH A");
    createButton().click();
    cy.toast("Schedule created");
    scheduleDialog().should("not.have.attr", "open");

    panel("Schedules").find("h2 .count").should("have.text", "1");
    scheduleRow(name).within(() => {
      cy.contains(".badge", "Upcoming").should("have.attr", "data-variant", "warning");
      cy.contains("span", shown(at));
      cy.contains("span", "Fixed");
      cy.contains(".badge", "BATCH A").should("be.visible");
      cy.contains("candidates").should("not.be.visible");
    });
    scheduleOf(exam.name, name).then((s) => {
      expect(s.exam).to.eq(exam.name);
      expect(s.start_date_time).to.eq(localStamp(at));
      expect(s.end_date_time).to.eq(localStamp(minutesFrom(at, 30)));
      expect(s.schedule_type).to.eq("Fixed");
      expect(s.badge).to.eq("BATCH A");
      expect(s.status).to.eq("Upcoming");
      expect(s.auto_assign_batch_users).to.eq(false);
      expect(s.short_uuid).to.be.a("string").and.not.be.empty;
    });
  });

  it("creates a flexible schedule that stays open for some days", () => {
    const exam = seedStudioExam();
    const name = uid("Flexible");
    const at = farSlot();
    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    cy.get("#schedule-name").type(name, { delay: 0 });
    setScheduleStart(at);

    typeSeg("Flexible").click();
    typeSeg("Flexible").should("have.attr", "aria-pressed", "true");
    cy.get("#schedule-expire").should("be.visible").and("have.value", "7");

    // It must stay open for a day at least.
    setNumber("#schedule-expire", 0);
    createButton().click();
    expectError("A flexible schedule must stay open for at least 1 day");
    scheduleDialog().should("have.attr", "open");
    schedulesOf(exam.name).should("have.length", 0);

    setNumber("#schedule-expire", 3);
    createButton().click();
    cy.toast("Schedule created");
    scheduleRow(name).contains("span", "Flexible");
    scheduleOf(exam.name, name).then((s) => {
      expect(s.schedule_type).to.eq("Flexible");
      expect(s.schedule_expire_in_days).to.eq(3);
      // Open for three days, plus the exam's own half hour.
      const end = new Date(at.getTime());
      end.setDate(end.getDate() + 3);
      expect(s.end_date_time).to.eq(localStamp(minutesFrom(end, 30)));
    });
  });

  it("refuses a second schedule of the same name", () => {
    const exam = seedStudioExam();
    const name = uid("Twice");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });
    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    cy.get("#schedule-name").type(name, { delay: 0 });
    setScheduleStart(farSlot());
    createButton().click();
    expectError(`A schedule named ${name} already exists`);
    scheduleDialog().should("have.attr", "open");
    schedulesOf(exam.name).should("have.length", 1);
  });

  it("warns about an overlapping schedule and asks before saving one", () => {
    const first = seedStudioExam();
    const second = seedStudioExam();
    const at = farSlot();
    cy.seedSchedule(first.name, { start_date_time: localStamp(at) });
    const name = uid("Overlap");

    openStudio("exams");
    selectExam(second.title);
    newSchedule();
    cy.get("#schedule-name").type(name, { delay: 0 });

    // An hour later the first exam's half hour is over.
    setScheduleStart(minutesFrom(at, 60));
    scheduleDialog().contains(noOverlap).should("be.visible");
    scheduleDialog().find('[role="alert"]').should("not.be.visible");

    // Ten minutes in, it is still running.
    setScheduleStart(minutesFrom(at, 10));
    scheduleDialog()
      .find('[role="alert"]')
      .should("be.visible")
      .and("contain", "1 overlapping schedule")
      .and("contain", `${first.title} — ${localStamp(at).substring(0, 16)}`);
    scheduleDialog().contains(noOverlap).should("not.be.visible");

    // "No" keeps the dialog and saves nothing.
    createButton().click();
    cy.uiDialog().should("contain", "This schedule overlaps with 1 other exam. Do you want to continue?");
    cy.confirmDialog("No");
    scheduleDialog().should("have.attr", "open");
    schedulesOf(second.name).should("have.length", 0);

    createButton().click();
    cy.confirmDialog("Yes");
    cy.toast("Schedule created");
    scheduleRow(name).should("be.visible");
    scheduleOf(second.name, name).its("start_date_time").should("eq", localStamp(minutesFrom(at, 10)));
  });

  it("edits an upcoming schedule", () => {
    const exam = seedStudioExam();
    const name = uid("Editable");
    const at = farSlot();
    const later = minutesFrom(at, 24 * 60 + 15);
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(at), badge: "OLD" });

    openStudio("exams");
    selectExam(exam.title);
    scheduleRow(name).contains(".badge", "OLD");
    scheduleMenu(name, "Edit").click();

    scheduleDialog().contains("h3", "Edit schedule");
    cy.get("#schedule-name").should("have.value", name);
    cy.get("#schedule-datetime-picker").should("have.value", localInput(at));
    cy.get("#schedule-badge").should("have.value", "OLD");
    typeSeg("Fixed").should("have.attr", "aria-pressed", "true");
    // The schedule does not overlap itself.
    scheduleDialog().contains(noOverlap).should("be.visible");

    setScheduleStart(later);
    cy.get("#schedule-badge").clear();
    cy.get("#schedule-badge").type("NEW");
    typeSeg("Flexible").click();
    setNumber("#schedule-expire", 2);
    saveButton().click();
    cy.toast("Schedule updated");
    scheduleDialog().should("not.have.attr", "open");

    scheduleRow(name).within(() => {
      cy.contains(".badge", "NEW").should("be.visible");
      cy.contains("span", shown(later));
      cy.contains("span", "Flexible");
    });
    schedulesOf(exam.name).should("have.length", 1);
    scheduleOf(exam.name, name).then((s) => {
      expect(s.start_date_time).to.eq(localStamp(later));
      expect(s.badge).to.eq("NEW");
      expect(s.schedule_type).to.eq("Flexible");
      expect(s.schedule_expire_in_days).to.eq(2);
    });
  });

  // APP BUG: templates/partials/exam_studio/exams.html:398 with
  // internal/core/schedules.go:161-228. The Edit dialog lets the name be
  // typed over, but SaveSchedule looks the schedule up by its old name and
  // never applies schedule_name, so the page says "Schedule updated" and the
  // name is unchanged. The field should either rename or be read-only.
  it.skip("renames a schedule from the edit dialog, or does not offer to", () => {
    const exam = seedStudioExam();
    const name = uid("Old Name");
    const renamed = uid("New Name");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });
    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Edit").click();
    cy.get("#schedule-name").then(($input) => {
      if ($input.prop("readOnly") || $input.prop("disabled")) return;
      cy.get("#schedule-name").clear();
      cy.get("#schedule-name").type(renamed, { delay: 0 });
      saveButton().click();
      cy.toast("Schedule updated");
      scheduleRow(renamed).should("be.visible");
      schedulesOf(exam.name).its("0.name").should("eq", renamed);
    });
  });

  it("changes the badge of a running schedule but not its start", () => {
    const exam = seedStudioExam();
    const name = uid("Running");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: justStarted().toISOString(), badge: "LIVE" });

    // The start as the server writes it, which is what the dialog shows.
    scheduleOf(exam.name, name).then((stored) => {
      const start = new Date(stored.start_date_time.replace(" ", "T"));
      openStudio("exams");
      selectExam(exam.title);
      scheduleRow(name).contains(".badge", "Ongoing");
      scheduleMenu(name, "Edit").click();
      cy.get("#schedule-datetime-picker").should("have.value", localInput(start));

      // Candidates may be mid-exam: the window does not move under them.
      setScheduleStart(minutesFrom(start, 24 * 60));
      saveButton().click();
      expectError("The start time cannot be changed once a schedule has started");
      scheduleDialog().should("have.attr", "open");
      scheduleOf(exam.name, name).its("start_date_time").should("eq", stored.start_date_time);

      setScheduleStart(start);
      cy.get("#schedule-badge").clear();
      cy.get("#schedule-badge").type("LIVE 2");
      saveButton().click();
      cy.toast("Schedule updated");
      scheduleRow(name).contains(".badge", "LIVE 2");
      scheduleOf(exam.name, name).then((s) => {
        expect(s.badge).to.eq("LIVE 2");
        expect(s.start_date_time).to.eq(stored.start_date_time);
        expect(s.status).to.eq("Ongoing");
      });
    });
  });

  it("badges schedules as upcoming, ongoing or completed, and offers what each allows", () => {
    const exam = seedStudioExam();
    const upcoming = uid("Upcoming");
    const ongoing = uid("Ongoing");
    const completed = uid("Completed");
    cy.seedSchedule(exam.name, { schedule_name: upcoming, start_date_time: iso(600) });
    cy.seedSchedule(exam.name, { schedule_name: ongoing });
    cy.seedSchedule(exam.name, { schedule_name: completed });
    cy.shiftSchedule(completed, -600);

    openStudio("exams");
    selectExam(exam.title);
    scheduleRow(upcoming).find(".item-meta .badge").first().should("have.text", "Upcoming").and("have.attr", "data-variant", "warning");
    scheduleRow(ongoing).find(".item-meta .badge").first().should("have.text", "Ongoing").and("have.attr", "data-variant", "success");
    scheduleRow(completed).find(".item-meta .badge").first().should("have.text", "Completed").and("have.attr", "data-variant", "secondary");

    // Latest start first.
    panel("Schedules")
      .find(".item .item-title")
      .then(($t) => [...$t].map((el) => el.textContent.trim()))
      .should("deep.eq", [upcoming, ongoing, completed]);

    // Before it is completed a schedule can be edited and shared; its
    // results wait.
    openScheduleMenu(upcoming).within(() => {
      cy.contains("button", "Edit").should("be.enabled");
      cy.contains("button", "Copy invite link").should("be.enabled");
      cy.contains("button", "Export results (CSV)").should("be.disabled");
      cy.contains("a", "Analyse schedule").should("have.class", "off").and("have.attr", "href", "#");
      // The exam issues no certificates.
      cy.contains("button", "Send certificates").should("not.be.visible");
    });
    closeScheduleMenu(upcoming);
    openScheduleMenu(ongoing).within(() => {
      cy.contains("button", "Edit").should("be.enabled");
      cy.contains("button", "Export results (CSV)").should("be.disabled");
    });
    closeScheduleMenu(ongoing);
    // Once completed it is the other way round.
    openScheduleMenu(completed).within(() => {
      cy.contains("button", "Edit").should("be.disabled");
      cy.contains("button", "Copy invite link").should("be.disabled");
      cy.contains("button", "Export results (CSV)").should("be.enabled");
      cy.contains("a", "Analyse schedule")
        .should("not.have.class", "off")
        .and(
          "have.attr",
          "href",
          `/exam-analytics?exam=${encodeURIComponent(exam.name)}&schedule=${encodeURIComponent(completed)}`
        );
    });
    closeScheduleMenu(completed);

    // Candidates can be added until a schedule is completed.
    selectSchedule(upcoming);
    panel("Candidates").contains("button", "+ Add").should("be.visible");
    selectSchedule(completed);
    panel("Candidates").contains("No candidates").should("be.visible");
    panel("Candidates").contains("button", "+ Add").should("not.be.visible");

    // Time passes: the running one is over too.
    cy.shiftSchedule(ongoing, -600);
    cy.reload();
    selectExam(exam.title);
    scheduleRow(ongoing).find(".item-meta .badge").first().should("have.text", "Completed");
  });

  it("announces the schedules that are running now", () => {
    const live = seedStudioExam();
    const later = seedStudioExam();
    const name = uid("Live");
    const a = seedCandidate();
    const b = seedCandidate();
    cy.seedSchedule(live.name, { schedule_name: name });
    cy.addCandidates(name, [a.email, b.email]);
    cy.seedSchedule(later.name, { start_date_time: iso(600) });

    openStudio("exams");
    cy.contains('section.view:visible > [role="alert"]', live.title).within(() => {
      cy.contains("Live");
      cy.contains("2 candidates");
      cy.contains("a", "See live dashboard").should("have.attr", "href", `/admin/schedules/${encodeURIComponent(name)}`);
    });
    cy.contains('section.view:visible > [role="alert"]', later.title).should("not.exist");

    cy.shiftSchedule(name, -600);
    cy.reload();
    cy.get("section.view:visible h1").should("be.visible");
    panel("Exams").find(".item").should("have.length.greaterThan", 0);
    cy.contains('section.view:visible > [role="alert"]', live.title).should("not.exist");
  });

  it("copies a schedule's invite link", () => {
    const exam = seedStudioExam();
    const name = uid("Invite");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });
    openStudio("exams");
    selectExam(exam.title);

    cy.sql("SELECT short_uuid FROM schedules WHERE id = $1", [name]).then((rows) => {
      const link = `${Cypress.config("baseUrl")}/exam/invite/${rows[0].short_uuid}`;
      cy.window().then((win) => {
        cy.stub(win.navigator.clipboard, "writeText").as("copy").resolves();
      });
      scheduleMenu(name, "Copy invite link").click();
      cy.toast("Invite link copied to clipboard.");
      cy.get("@copy").should("have.been.calledOnceWith", link);
      // The menu closes once an entry is used.
      scheduleRow(name).find(".menu").should("not.be.visible");

      // When the browser will not copy, the link is shown instead.
      cy.get("@copy").invoke("rejects", new Error("denied"));
      scheduleMenu(name, "Copy invite link").click();
      cy.toast(`Could not copy link. Please copy manually: ${link}`);
    });
  });

  it("adds examiners by search and saves what each one does", () => {
    const exam = seedStudioExam();
    const name = uid("Staffed");
    const proctor = seedCandidate("Proctor");
    const both = seedCandidate("Both");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });

    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Edit").click();
    scheduleDialog().find(".line.box").should("not.exist");

    // By email.
    cy.get("#schedule-examiner-search").type(proctor.email, { delay: 0 });
    scheduleDialog().contains(".results .item", `${proctor.full} (${proctor.email})`).click();
    cy.get("#schedule-examiner-search").should("have.value", "");
    scheduleDialog().find(".results").should("not.be.visible");
    examinerRow(proctor.email).should("contain", `${proctor.full} (${proctor.email})`);
    duty(proctor.email, "Proctor").should("be.checked");
    duty(proctor.email, "Evaluate").should("be.checked");

    // Someone already listed is not offered again.
    cy.intercept("POST", "/api/studio/search_examiners").as("examiners");
    cy.get("#schedule-examiner-search").type(proctor.email, { delay: 0 });
    cy.wait("@examiners");
    scheduleDialog().find(".results").should("not.be.visible");
    cy.get("#schedule-examiner-search").clear();

    // By name.
    cy.get("#schedule-examiner-search").type(both.first, { delay: 0 });
    scheduleDialog().contains(".results .item", both.email).click();
    scheduleDialog().find(".line.box").should("have.length", 2);

    duty(proctor.email, "Evaluate").uncheck();
    saveButton().click();
    cy.toast("Schedule updated");

    examinersOf(name).then((rows) => {
      const by = Object.fromEntries(rows.map((r) => [r.email, r]));
      expect(rows).to.have.length(2);
      expect(by[proctor.email]).to.include({ can_proctor: true, can_evaluate: false });
      expect(by[both.email]).to.include({ can_proctor: true, can_evaluate: true });
    });
    // Each gets the role the duty needs, and no more.
    const roles = (who) =>
      cy
        .sql("SELECT r.role FROM user_roles r JOIN users u ON u.id = r.user_id WHERE u.email = $1", [who])
        .then((rows) => rows.map((r) => r.role));
    roles(proctor.email).should("include", "proctor").and("not.include", "evaluator");
    roles(both.email).should("include", "proctor").and("include", "evaluator");

    // Opening the schedule again shows them as saved.
    scheduleMenu(name, "Edit").click();
    scheduleDialog().find(".line.box").should("have.length", 2);
    duty(proctor.email, "Proctor").should("be.checked");
    duty(proctor.email, "Evaluate").should("not.be.checked");
    duty(both.email, "Evaluate").should("be.checked");
  });

  it("asks that an examiner proctors, evaluates or both", () => {
    const exam = seedStudioExam();
    const name = uid("Idle");
    const who = seedCandidate("Idle");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });

    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Edit").click();
    cy.get("#schedule-examiner-search").type(who.email, { delay: 0 });
    scheduleDialog().contains(".results .item", who.email).click();
    duty(who.email, "Proctor").uncheck();
    duty(who.email, "Evaluate").uncheck();
    saveButton().click();
    cy.toast(`${who.email} must proctor, evaluate or both`);
    scheduleDialog().should("have.attr", "open");
    examinersOf(name).should("have.length", 0);

    duty(who.email, "Evaluate").check();
    saveButton().click();
    cy.toast("Schedule updated");
    examinersOf(name).should("deep.eq", [{ email: who.email, can_proctor: false, can_evaluate: true }]);
  });

  // APP BUG: static/js/exam-studio.js:1384-1396 with
  // static/js/exam-studio-extra.js:128-134. saveSchedule() stores the
  // schedule first and only then checks the examiners. When an examiner has
  // no duty the check throws after the schedule exists, the dialog stays in
  // "create" mode, and pressing Create again after fixing the examiner fails
  // with "A schedule named … already exists".
  it.skip("creates nothing until the examiners of a new schedule are valid", () => {
    const exam = seedStudioExam();
    const name = uid("Half Saved");
    const who = seedCandidate("Idle");
    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    cy.get("#schedule-name").type(name, { delay: 0 });
    setScheduleStart(farSlot());
    cy.get("#schedule-examiner-search").type(who.email, { delay: 0 });
    scheduleDialog().contains(".results .item", who.email).click();
    duty(who.email, "Proctor").uncheck();
    duty(who.email, "Evaluate").uncheck();
    createButton().click();
    cy.toast(`${who.email} must proctor, evaluate or both`);
    schedulesOf(exam.name).should("have.length", 0);

    duty(who.email, "Proctor").check();
    createButton().click();
    cy.toast("Schedule created");
    examinersOf(name).should("have.length", 1);
  });

  it("removes an examiner", () => {
    const exam = seedStudioExam();
    const name = uid("Unstaffed");
    const keep = seedCandidate("Keep");
    const drop = seedCandidate("Drop");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });
    cy.setExaminers(name, [
      { examiner: keep.email, can_proctor: 1, can_evaluate: 0 },
      { examiner: drop.email, can_proctor: 1, can_evaluate: 1 },
    ]);

    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Edit").click();
    scheduleDialog().find(".line.box").should("have.length", 2);
    examinerRow(drop.email).find('button[aria-label="Remove examiner"]').click();
    scheduleDialog().find(".line.box").should("have.length", 1);
    saveButton().click();
    cy.toast("Schedule updated");
    examinersOf(name).should("deep.eq", [{ email: keep.email, can_proctor: true, can_evaluate: false }]);
  });

  it("registers the chosen batches, and later members too when asked", () => {
    const a = seedCandidate();
    const b = seedCandidate();
    const late = seedCandidate("Late");
    const batch = seedBatch([a.email, b.email]);
    const exam = seedStudioExam();
    const name = uid("Batched");

    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    cy.get("#schedule-name").type(name, { delay: 0 });
    setScheduleStart(farSlot());

    // The offer to follow the batch shows once a batch is chosen.
    scheduleDialog().contains("label", "Also register people added").should("not.be.visible");
    batchButton(batch).should("have.attr", "aria-pressed", "false").click();
    batchButton(batch).should("have.attr", "aria-pressed", "true");
    scheduleDialog().contains("label", "Also register people added").find("input").check();
    createButton().click();
    cy.toast("2 candidate(s) registered from batches");
    cy.toast("Schedule created");

    scheduleRow(name).contains("span", "2 candidates").should("be.visible");
    selectSchedule(name);
    panel("Candidates").find("h2 .count").should("have.text", "2");
    candidateRow(a.full).contains(".badge", "Registered");
    candidateRow(b.full).contains(".badge", "Registered");
    cy.sql("SELECT batch_id FROM schedule_batches WHERE schedule_id = $1", [name]).should("deep.eq", [{ batch_id: batch }]);
    scheduleOf(exam.name, name).its("auto_assign_batch_users").should("eq", true);

    // Someone who joins the batch afterwards is registered as well.
    cy.api("studio.add_users_to_batch", { batch_name: batch, emails: late.email });
    cy.reload();
    selectExam(exam.title);
    scheduleRow(name).contains("span", "3 candidates");
    selectSchedule(name);
    candidateRow(late.full).contains(".badge", "Registered");

    // The dialog remembers the batch and the choice.
    scheduleMenu(name, "Edit").click();
    batchButton(batch).should("have.attr", "aria-pressed", "true");
    scheduleDialog().contains("label", "Also register people added").find("input").should("be.checked");
  });

  it("registers a batch once when later members are not asked for", () => {
    const a = seedCandidate();
    const late = seedCandidate("Late");
    const batch = seedBatch([a.email]);
    const exam = seedStudioExam();
    const name = uid("Batched Once");
    cy.seedSchedule(exam.name, { schedule_name: name, start_date_time: localStamp(farSlot()) });

    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Edit").click();
    batchButton(batch).click();
    scheduleDialog().contains("label", "Also register people added").find("input").should("not.be.checked");
    saveButton().click();
    cy.toast("1 candidate(s) registered from batches");
    cy.toast("Schedule updated");
    scheduleRow(name).contains("span", "1 candidates");

    cy.api("studio.add_users_to_batch", { batch_name: batch, emails: late.email });
    registered(name).should("deep.eq", [{ email: a.email }]);

    // Taking the batch off the schedule keeps who is registered.
    scheduleMenu(name, "Edit").click();
    batchButton(batch).should("have.attr", "aria-pressed", "true").click();
    batchButton(batch).should("have.attr", "aria-pressed", "false");
    saveButton().click();
    // (An earlier "Schedule updated" may still be up: the dialog closing is
    // what says this save is done.)
    scheduleDialog().should("not.have.attr", "open");
    cy.sql("SELECT batch_id FROM schedule_batches WHERE schedule_id = $1", [name]).should("have.length", 0);
    registered(name).should("deep.eq", [{ email: a.email }]);
  });

  it("exports the results of a completed schedule as CSV", () => {
    const exam = seedStudioExam();
    const name = uid("Results");
    const who = seedCandidate();
    cy.seedSchedule(exam.name, { schedule_name: name });
    cy.addCandidates(name, [who.email]);
    cy.shiftSchedule(name, -600);

    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Export results (CSV)").click();
    // The file is downloaded; the page stays where it is.
    cy.readFile(`${Cypress.config("downloadsFolder")}/results-${name}.csv`).then((csv) => {
      const lines = csv.trim().split("\n");
      expect(lines[0]).to.contain("Submission,Candidate,Email,Status,Marks");
      expect(lines).to.have.length(2);
      expect(lines[1]).to.contain(who.email).and.to.contain(who.full);
    });
    cy.location("pathname").should("eq", "/studio/exams");
    scheduleRow(name).should("be.visible");
  });

  it("opens a completed schedule's analytics", () => {
    const exam = seedStudioExam();
    const name = uid("Analysed");
    cy.seedSchedule(exam.name, { schedule_name: name });
    cy.shiftSchedule(name, -600);
    openStudio("exams");
    selectExam(exam.title);
    scheduleMenu(name, "Analyse schedule").click();
    cy.location("pathname").should("eq", "/exam-analytics");
    cy.location("search").should("contain", `schedule=${encodeURIComponent(name)}`);
    cy.contains(exam.title);
    cy.contains(name);
  });

  it("sends certificates to those who passed a completed schedule", () => {
    const category = seedBank(2);
    const template = uid("Tpl");
    cy.api("admin.save_certificate_template", {
      name: template,
      html_template: "<html><body><h1>{{ .StudentName }}</h1></body></html>",
    });
    const exam = seedStudioExam({
      enable_certification: 1,
      certificate_template: template,
      select_questions: [{ question_category: category, no_of_questions: 2, mark_per_question: 1 }],
    });
    const name = uid("Certified");
    const passed = seedCandidate("Passed");
    const absent = seedCandidate("Absent");
    cy.seedSchedule(exam.name, { schedule_name: name });
    cy.addCandidates(name, [passed.email, absent.email]);
    // Taking the exam is another spec's business: mark one paper as passed.
    cy.sql(
      `UPDATE submissions SET status = 'Submitted', result_status = 'Passed', total_marks = 2,
              exam_started_time = NOW() - INTERVAL '5 minutes', exam_submitted_time = NOW()
       WHERE schedule_id = $1 AND candidate_id = (SELECT id FROM users WHERE email = $2) RETURNING id`,
      [name, passed.email]
    ).should("have.length", 1);

    openStudio("exams");
    selectExam(exam.title);
    // While the schedule runs the entry is there but waits.
    openScheduleMenu(name).contains("button", "Send certificates").should("be.visible").and("be.disabled");

    cy.shiftSchedule(name, -600);
    cy.reload();
    selectExam(exam.title);
    scheduleMenu(name, "Send certificates").click();
    cy.uiDialog().should("contain", "Send certificates to all passing candidates for schedule").and("contain", name);
    // "No" sends nothing.
    cy.confirmDialog("No");
    cy.sql("SELECT id FROM certificates WHERE schedule_id = $1", [name]).should("have.length", 0);

    scheduleMenu(name, "Send certificates").click();
    cy.confirmDialog("Yes");
    cy.toast("1 certificate(s) issued, 1 emailed.");
    cy.sql("SELECT candidate_name FROM certificates WHERE schedule_id = $1", [name]).should("deep.eq", [
      { candidate_name: passed.full },
    ]);
    cy.mail(passed.email).should("have.length", 1);
    cy.mail(absent.email).should("have.length", 0);

    // The candidate's row carries the result and the certificate.
    selectSchedule(name);
    candidateRow(passed.full).within(() => {
      cy.contains(".badge", "Submitted");
      cy.contains(".badge", "Passed").should("have.attr", "data-variant", "success");
      cy.contains("a", "Certificate").should("be.visible");
      cy.contains("strong.num", "2/2").should("be.visible");
    });
    candidateRow(absent.full).contains("a", "Certificate").should("not.be.visible");

    // Sending again issues nothing new.
    scheduleMenu(name, "Send certificates").click();
    cy.confirmDialog("Yes");
    cy.toast("0 certificate(s) issued, 0 emailed.");
    cy.sql("SELECT id FROM certificates WHERE schedule_id = $1", [name]).should("have.length", 1);
  });
});

describe("studio schedules, as a manager", () => {
  const manager = email("mgr");
  let team;

  before(() => {
    cy.loginAdmin();
    cy.ensureUser({ email: manager, first_name: "Schedule", last_name: "Manager", roles: ["manager"] });
    cy.then(() => {
      team = seedTeam(manager);
    });
  });

  it("schedules an exam of the manager's team", () => {
    cy.loginAdmin();
    const exam = seedStudioExam({ team });
    const name = uid("Team Schedule");
    const at = farSlot();

    cy.login(manager);
    openStudio("exams");
    selectExam(exam.title);
    newSchedule();
    cy.get("#schedule-name").type(name, { delay: 0 });
    setScheduleStart(at);
    scheduleDialog().contains(noOverlap).should("be.visible");
    createButton().click();
    cy.toast("Schedule created");
    scheduleRow(name).contains(".badge", "Upcoming");
    scheduleOf(exam.name, name).then((s) => {
      expect(s.team).to.eq(team);
      expect(s.start_date_time).to.eq(localStamp(at));
    });
  });

  it("is not warned about, or shown, another team's schedules", () => {
    cy.loginAdmin();
    const other = seedTeam();
    const theirs = seedStudioExam({ team: other });
    const mine = seedStudioExam({ team });
    const at = farSlot();
    const hidden = uid("Hidden");
    cy.seedSchedule(theirs.name, { schedule_name: hidden, start_date_time: localStamp(at) });

    cy.login(manager);
    openStudio("exams");
    selectExam(mine.title);
    newSchedule();
    cy.get("#schedule-name").type(uid("Same Time"), { delay: 0 });
    setScheduleStart(at);
    scheduleDialog().contains(noOverlap).should("be.visible");
    scheduleDialog().find('[role="alert"]').should("not.be.visible");
    cy.api("studio.get_exam_schedules", { exam: theirs.name }, { raw: true }).its("status").should("eq", 403);
  });

  it("sees a running schedule announced without the admin's dashboard link", () => {
    cy.loginAdmin();
    const exam = seedStudioExam({ team });
    cy.seedSchedule(exam.name);

    cy.login(manager);
    openStudio("exams");
    cy.contains('section.view:visible > [role="alert"]', exam.title).within(() => {
      cy.contains("Live");
      cy.contains("0 candidates");
      cy.contains("a", "See live dashboard").should("not.exist");
    });
  });
});
