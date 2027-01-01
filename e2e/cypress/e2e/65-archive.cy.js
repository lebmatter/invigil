// Archive and delete on the admin page: a row's "..." menu archives an
// exam, which leaves the list for its "Archived N" view and takes its
// schedules and submissions with it; the record's page says so and brings
// it back; deleting a schedule with attempts asks for its name and takes
// the attempts with it, and archiving instead keeps everything.
import { uid, choice } from "../support/commands";
import { people, choiceExam, sitExam } from "../support/ops";
import { panel, pickCategory, openQuestions, clearDraft } from "../support/questions";

const EXAMS = '[data-table="exams"]';
const SCHEDULES = '[data-table="schedules"]';
const SUBMISSIONS = '[data-table="submissions"]';

const search = (table, text) => cy.get(table).find("input[type=search]").clear().type(text);
const rowOf = (table, text) => cy.get(table).contains("tbody tr", text);
const archivedButton = (table) => cy.get(table).find(".dt-archived");
const rowMenu = (table, text, label) => {
  rowOf(table, text).find('[data-a="rowmenu"]').click();
  cy.get(table).contains('.dt-pop [role="menuitem"]', label).click();
};

// seeded is an exam with a schedule that one candidate has sat. Leaves the
// admin signed in.
function seeded() {
  const s = {};
  cy.loginAdmin();
  return choiceExam(1)
    .then((made) => {
      s.exam = made.exam;
      return cy.seedSchedule(made.exam.name);
    })
    .then((schedule) => {
      s.schedule = schedule.name;
      return people("arch", 1);
    })
    .then(([cand]) => {
      s.cand = cand;
      cy.addCandidates(s.schedule, [cand.email]);
      sitExam(s.schedule, cand.email).then((id) => (s.sub = id));
      cy.loginAdmin();
    })
    .then(() => s);
}

describe("archive and delete", () => {
  it("archives an exam from its row, with its schedules and submissions, and brings it back from its page", () => {
    seeded().then((s) => {
      cy.visit("/admin/exams");
      search(EXAMS, s.exam.title);
      rowOf(EXAMS, s.exam.title).should("exist");
      archivedButton(EXAMS).should("contain", "Archived");

      // It asks first, saying what goes with it; Cancel changes nothing.
      rowMenu(EXAMS, s.exam.title, "Archive");
      cy.archiveDialog().should("contain", `Archive this exam: ${s.exam.title}`)
        .and("contain", "1 schedule").and("contain", "1 submission").and("contain", "Nothing is deleted");
      cy.answerArchive("Cancel");
      cy.sql("SELECT archived_at FROM exams WHERE id = $1", [s.exam.name]).its("0.archived_at").should("eq", null);
      rowMenu(EXAMS, s.exam.title, "Archive");
      cy.answerArchive("Archive");
      cy.toast("Archived exam");
      cy.get(EXAMS).contains("td.none", "No exams match.");
      cy.sql("SELECT archived_at IS NOT NULL AS a FROM exams WHERE id = $1", [s.exam.name]).its("0.a").should("eq", true);

      // The archived view lists it, badged, and its address says so.
      archivedButton(EXAMS).should("not.be.disabled").click();
      archivedButton(EXAMS).should("have.attr", "aria-pressed", "true");
      cy.location("search").should("include", "archived=1");
      rowOf(EXAMS, s.exam.title).find(".dt-arch").should("have.text", "Archived");

      // Its schedule and submission count as archived through it.
      cy.visit("/admin/schedules");
      cy.get(SCHEDULES).find("tbody").should("not.contain", s.schedule);
      archivedButton(SCHEDULES).click();
      rowOf(SCHEDULES, s.schedule).find(".dt-arch").should("have.text", "Archived with exam");
      // One archived through its exam comes back with it: no Unarchive.
      rowOf(SCHEDULES, s.schedule).find('[data-a="rowmenu"]').click();
      cy.get(SCHEDULES).find('.dt-pop [role="menuitem"]').should("have.length", 1).and("contain", "Delete");
      cy.get("body").type("{esc}");

      cy.visit("/admin/submissions");
      search(SUBMISSIONS, s.cand.email);
      cy.get(SUBMISSIONS).contains("td.none", "No submissions match.");
      archivedButton(SUBMISSIONS).click();
      rowOf(SUBMISSIONS, s.cand.email).find(".dt-arch").should("have.text", "Archived with exam");

      // The exam's page says it is archived and brings it back.
      cy.visit(`/admin/exams/${encodeURIComponent(s.exam.name)}`);
      cy.get("#exam-page .record-archived").should("be.visible").and("contain", "Archived on");
      cy.get("#exam-page .record-archived").contains("button", "Unarchive").click();
      cy.archiveDialog().should("contain", "brings it back").and("contain", "1 schedule");
      cy.answerArchive("Unarchive");
      cy.toast("Unarchived exam");
      cy.get("#exam-page .record-archived").should("not.be.visible");
      cy.sql("SELECT archived_at FROM exams WHERE id = $1", [s.exam.name]).its("0.archived_at").should("eq", null);

      cy.visit("/admin/schedules");
      rowOf(SCHEDULES, s.schedule).find(".dt-arch").should("not.exist");
    });
  });

  it("deletes a schedule with attempts only once its name is typed, and archives it instead when asked", () => {
    seeded().then((s) => {
      cy.visit(`/admin/schedules/${encodeURIComponent(s.schedule)}`);
      cy.get("#schedule-page").recordAction("Delete");
      cy.deleteDialog().should("contain", "1 submission").and("contain", "cannot be undone");
      cy.deleteDialog().contains("button", "Delete").should("be.disabled");
      cy.deleteDialog().find("#rec-del-confirm").type("not the name");
      cy.deleteDialog().contains("button", "Delete").should("be.disabled");

      // Archive instead keeps everything.
      cy.answerDelete("Archive instead");
      cy.toast("Archived schedule");
      cy.get("#schedule-page .record-archived").should("be.visible");
      cy.sql("SELECT COUNT(*)::int AS n FROM submissions WHERE schedule_id = $1", [s.schedule]).its("0.n").should("eq", 1);

      // An archived schedule takes no more candidates.
      cy.api("studio.add_candidates_to_schedule", { schedule_name: s.schedule, emails: ["late@example.com"] }, { raw: true })
        .its("status").should("eq", 409);

      // Deleting it now: no "Archive instead", and the name typed.
      cy.get("#schedule-page").recordAction("Delete");
      cy.deleteDialog().find(".dlg-foot").should("not.contain", "Archive instead");
      cy.deleteDialog().find("#rec-del-confirm").type(s.schedule);
      cy.answerDelete("Delete");
      cy.toast("Deleted schedule");
      cy.location("pathname").should("eq", "/admin/schedules");
      cy.sql("SELECT COUNT(*)::int AS n FROM submissions WHERE id = $1", [s.sub]).its("0.n").should("eq", 0);
      cy.sql("SELECT COUNT(*)::int AS n FROM recording_deletions WHERE submission_id = $1", [s.sub]).its("0.n").should("eq", 0);
    });
  });

  it("refuses to delete an exam candidates have paid for", () => {
    seeded().then((s) => {
      cy.sql(
        `INSERT INTO payments (id, candidate_id, schedule_id, exam_id, razorpay_order_id, amount, status)
         SELECT 'pay-' || $1, candidate_id, schedule_id, exam_id, 'order-' || $1, 100, 'Paid' FROM submissions WHERE id = $1`,
        [s.sub]
      );
      cy.visit("/admin/exams");
      search(EXAMS, s.exam.title);
      rowMenu(EXAMS, s.exam.title, "Delete");
      cy.deleteDialog().should("contain", "Cannot delete this exam").and("contain", "has paid");
      cy.deleteDialog().find(".dlg-foot").should("not.contain", "Delete");
      cy.answerDelete("Cancel");
      cy.sql("SELECT COUNT(*)::int AS n FROM exams WHERE id = $1", [s.exam.name]).its("0.n").should("eq", 1);
    });
  });

  it("archives a question and a category in the studio, which leave it, keeps them out of new papers, and deletes the category from the admin page", () => {
    const cat = uid("Cat");
    cy.loginAdmin();
    clearDraft();
    cy.seedCategory(cat);
    cy.seedQuestions([choice(cat, "First of the pile"), choice(cat, "Second of the pile")]);
    openQuestions();
    pickCategory(cat);
    const itemMenu = (label) => {
      panel("Categories").contains(".item", cat).find(".item-menu > button").click();
      panel("Categories").contains(".item", cat).contains('.menu [role="menuitem"]', label).click();
    };

    // One of its questions alone first: it leaves the studio's list.
    panel("Approved").contains(".item", "First of the pile").find(".item-menu > button").click();
    panel("Approved").contains(".item", "First of the pile").contains('.menu [role="menuitem"]', "Archive").click();
    cy.answerArchive("Archive");
    cy.toast("Archived question");
    panel("Approved").should("not.contain", "First of the pile").and("contain", "Second of the pile");
    panel("Categories").contains(".item", cat).should("contain", "1 questions");
    cy.api("studio.get_question_breakdown").then((rows) => {
      const mine = (rows || []).filter((r) => r.category === cat);
      expect(mine.reduce((n, r) => n + r.count, 0)).to.eq(1);
    });

    // The category leaves the studio, which has no Archived view.
    itemMenu("Archive");
    cy.archiveDialog().should("contain", "2 questions");
    cy.answerArchive("Archive");
    cy.toast("Archived question category");
    cy.get('input[aria-label="Search categories"]').clear().type(cat);
    panel("Categories").should("not.contain", cat);
    panel("Categories").find(".archived-toggle").should("not.exist");

    // The admin's table has it, in its Archived view. Deleting it lists
    // its questions, and offers nothing to archive.
    const CATS = '[data-table="categories"]';
    cy.visit("/admin/categories");
    search(CATS, cat);
    archivedButton(CATS).click();
    rowOf(CATS, cat).find(".dt-arch").should("have.text", "Archived");
    rowMenu(CATS, cat, "Delete");
    cy.deleteDialog().should("contain", "2 questions").find(".dlg-foot").should("not.contain", "Archive instead");
    cy.answerDelete("Delete");
    cy.toast("Deleted question category");
    cy.sql("SELECT COUNT(*)::int AS n FROM questions WHERE category_id = $1", [cat]).its("0.n").should("eq", 0);
  });
});
