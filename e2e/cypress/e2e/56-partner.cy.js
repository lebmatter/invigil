// A partner's side of the site, all of it in the studio: the limited
// studio, writing questions by hand, picking an exam's questions in its
// Questions dialog, running a schedule, and the wall around each partner.
import { uid, email, choice } from "../support/commands";
import { person, people, sitExam, csv, pageStatus, sentAway } from "../support/ops";
import {
  openStudio, findExam, examRow, examMenu, selectExam, scheduleRow, selectSchedule, openScheduleMenu, closeScheduleMenu,
  scheduleMenu, candidateRow, candidateDialog, panel,
} from "../support/studio";

// tenant seeds a partner with one member, and an exam of that partner whose
// questions the partner manages (it certifies with the default template),
// with a running schedule. Leaves the admin signed in.
function tenant() {
  const t = { partner: uid("Partner") };
  cy.loginAdmin();
  cy.api("admin.save_partner", { partner_name: t.partner });
  return person("partner")
    .then((member) => {
      t.member = member;
      cy.api("admin.add_partner_user", { partner: t.partner, email: member.email });
      return cy.seedExam({
        title: uid("Partner exam"),
        partner: t.partner,
        partner_manages_questions: 1,
        enable_certification: 1,
        certificate_template: "Default Certificate",
      });
    })
    .then((exam) => {
      t.exam = exam;
      return cy.seedSchedule(exam.name);
    })
    .then((schedule) => {
      t.schedule = schedule.name;
      return t;
    });
}

// bank signs the partner's member in and gives the partner a category with
// `count` one-mark choice questions. Leaves the member signed in.
function bank(t, count) {
  t.category = uid("Partner cat");
  t.questions = [];
  for (let i = 1; i <= count; i += 1) t.questions.push(`${t.category} question ${i}`);
  cy.login(t.member.email);
  cy.seedCategory(t.category);
  return cy.seedQuestions(t.questions.map((q) => choice(t.category, q, 1)));
}

// questionId yields the id of a question by its text.
const questionId = (text) => cy.sql("SELECT id FROM questions WHERE question LIKE '%' || $1 || '%'", [text]).its("0.id");

// The Questions dialog of an exam whose partner manages its questions.
const poolDialog = () => cy.get("#examQuestionsModal");

// openQuestions opens an exam's Questions dialog from the studio.
function openQuestions(title) {
  openStudio("exams");
  findExam(title);
  examMenu(title, "Questions").click();
  poolDialog().should("have.attr", "open");
  poolDialog().find('[aria-busy="true"]').should("not.be.visible");
}

// The "+ New" button of the studio's list of approved questions.
const newQuestion = () => cy.contains("section.view article.panel h2", /^Approved/).closest(".panel-head").contains("button", "+ New");

describe("partner: studio", () => {
  it("shows a partner only their own exams, with nothing to create or schedule", () => {
    tenant().then((mine) => {
      tenant().then((theirs) => {
        cy.seedExam({ title: uid("House exam") }).then((house) => {
          cy.login(mine.member.email);
          cy.visit("/studio/exams");
          cy.contains("h2", "Exams").contains(".badge", mine.partner).should("be.visible");
          cy.contains("section.view .item", mine.exam.title).should("be.visible");
          cy.get("section.view").should("not.contain", theirs.exam.title).and("not.contain", house.title);
          cy.contains("button", "+ New exam").should("not.be.visible");
          cy.contains("button", "Import").should("not.be.visible");

          // The exam's menu holds what a partner may do with it: pick its
          // questions and read its analytics, not change or copy it.
          examRow(mine.exam.title).find('button[aria-label="Exam actions"]').click();
          examRow(mine.exam.title).find(".menu").within(() => {
            cy.contains("button", "Questions").should("be.visible");
            cy.contains("a", "Analyse exam").should("be.visible");
            cy.contains("button", "Edit").should("not.be.visible");
            cy.contains("button", "Duplicate").should("not.be.visible");
            cy.contains("a", "Export JSON").should("not.be.visible");
          });
          examRow(mine.exam.title).find('button[aria-label="Exam actions"]').click();

          // The exam's schedule is listed; its menu has no Edit or invite link.
          selectExam(mine.exam.title);
          scheduleRow(mine.schedule).should("be.visible");
          panel("Schedules").contains("button", "+ New").should("not.be.visible");
          openScheduleMenu(mine.schedule).within(() => {
            cy.contains("button", "Export results (CSV)").should("exist");
            cy.contains("button", "Send certificates").should("be.visible");
            cy.contains("button", "Edit").should("not.be.visible");
            cy.contains("button", "Copy invite link").should("not.be.visible");
          });
          closeScheduleMenu(mine.schedule);

          // The admin pages are not theirs.
          cy.get('aside a[data-nav="admin"]').should("not.exist");
          sentAway("/admin/schedules");
          cy.api("admin.get_schedules", {}, { raw: true }).its("status").should("eq", 403);
          // The old partner pages are gone.
          pageStatus("/partner", 404);
          pageStatus(`/partner/schedule/${encodeURIComponent(mine.schedule)}`, 404);
        });
      });
    });
  });

  it("lets a partner create a question category", () => {
    tenant().then((t) => {
      const category = uid("Handmade");
      cy.login(t.member.email);
      cy.visit("/studio/questions");
      cy.contains("button", "+ New category").click();
      cy.get("#newCategoryModal[open]").within(() => {
        cy.get("#new-category-name").type(category);
        cy.contains("button", "Create category").click();
      });
      cy.toast("Category created");
      cy.get("#newCategoryModal").should("not.have.attr", "open");
      cy.contains("section.view .item", category).should("have.class", "active").and("contain", "0 questions");
      cy.get("section.view .item").filter(`:contains("${category}")`).should("have.length", 1);
      newQuestion().should("be.visible");
      cy.sql("SELECT partner_id FROM question_categories WHERE id = $1", [category]).should("deep.equal", [{ partner_id: t.partner }]);
    });
  });

  it("lets a partner write a question by hand and save it to their bank", () => {
    tenant().then((t) => {
      const category = uid("Handmade");
      const text = `Which planet is known as the red planet? ${uid("q")}`;
      cy.login(t.member.email);
      // The category is made through the API: making it on the page is
      // broken (see the skipped test above).
      cy.seedCategory(category);
      cy.visit("/studio/questions");
      cy.contains("h2", "Questions");
      cy.contains("p", "The question bank of your exams, by category.").should("be.visible");
      // Partners write questions themselves: no AI generation for them.
      cy.contains("button", "+ Generate").should("not.be.visible");
      // Nothing to add a question to until a category is chosen.
      newQuestion().should("not.be.visible");
      cy.contains("section.view .item", category).should("contain", "0 questions").click();
      cy.contains("section.view .item", category).should("have.class", "active");

      // "+ New" opens an empty choice question.
      newQuestion().should("be.visible").click();
      cy.get("#questionEditorModal[open]").within(() => {
        cy.contains("h3", "Question").contains(".badge", "Not saved");
        cy.get("#q-type").should("have.value", "Choices");
        cy.get(".rich-editor").first().click().type(text);
        ["Venus", "Mars", "Jupiter", "Saturn"].forEach((planet, i) => {
          cy.get(`input[aria-label="Option ${i + 1}"]`).type(planet);
        });
        cy.get('input[aria-label="Explanation for option 2"]').type("Iron oxide makes it red.");
        cy.get('input[aria-label="Option 2 is correct"]').check();
        cy.get(".option.correct").should("have.length", 1).find('input[aria-label="Option 2"]').should("have.value", "Mars");
        cy.contains('[role="group"][aria-label="Difficulty"] button', "Simple").click();
        cy.get("#q-mark").clear().type("2");
        cy.contains("button", "Save changes").click();
      });
      cy.toast("Changes saved locally");
      cy.get("#questionEditorModal[open]").contains("button", "Close").click();
      cy.get("#questionEditorModal").should("not.have.attr", "open");

      // It waits in the list as a draft until "Save all".
      cy.contains("section.view .item", "Which planet is known as the red planet?").contains(".badge", "Not saved");
      cy.sql("SELECT id FROM questions WHERE category_id = $1", [category]).should("have.length", 0);
      cy.contains("section.view button", "Save all (1)").click();
      cy.toast("1 question(s) saved successfully");
      cy.contains("section.view .item", "Which planet is known as the red planet?").contains(".badge", "Saved");
      // (The category's own count is only brought up to date by a reload.)
      cy.reload();
      cy.contains("section.view .item", category).should("contain", "1 questions");

      cy.sql(
        `SELECT q.type, q.option_1, q.option_2, q.option_3, q.option_4, q.is_correct_1, q.is_correct_2, q.is_correct_3, q.is_correct_4,
                q.explanation_2, q.difficulty, q.mark, c.partner_id, u.email AS created_by
         FROM questions q JOIN question_categories c ON c.id = q.category_id LEFT JOIN users u ON u.id = q.created_by
         WHERE q.category_id = $1 AND q.question LIKE '%' || $2 || '%'`,
        [category, text]
      ).should("deep.equal", [
        {
          type: "Choices",
          option_1: "Venus", option_2: "Mars", option_3: "Jupiter", option_4: "Saturn",
          is_correct_1: false, is_correct_2: true, is_correct_3: false, is_correct_4: false,
          explanation_2: "Iron oxide makes it red.",
          difficulty: "Simple",
          mark: 2,
          partner_id: t.partner,
          created_by: t.member.email,
        },
      ]);

      // And it can be put on the partner's exam.
      openQuestions(t.exam.title);
      cy.get("#pool-category").select(category);
      cy.get("#pool-question option").should("have.length", 2).last().should("contain", "Which planet is known as the red planet?").and("contain", "(2 marks)");
    });
  });
});

describe("partner: an exam's questions", () => {
  it("adds questions to the exam from the partner's categories and removes them", () => {
    tenant().then((t) => {
      tenant().then((other) => {
        bank(other, 1);
        bank(t, 2);

        openQuestions(t.exam.title);
        poolDialog().within(() => {
          cy.contains("h3", t.exam.title);
          cy.contains("p", "0 questions in this exam.");
          cy.contains(".empty", "No questions yet");
        });

        // Only the partner's own categories are offered.
        cy.get("#pool-category option").then(($o) => {
          const names = [...$o].map((o) => o.value);
          expect(names).to.include(t.category);
          expect(names).not.to.include(other.category);
        });

        // Nothing can be added before a question is chosen.
        cy.get("#pool-question").should("be.disabled");
        cy.get("#pool-add").should("be.disabled");
        cy.get("#pool-category").select(t.category);
        cy.get("#pool-question").should("be.enabled").find("option").should("have.length", 3);
        cy.get("#pool-add").should("be.disabled");

        cy.get("#pool-question").select(`${t.questions[0]} (1 mark)`);
        cy.get("#pool-add").should("be.enabled").click();
        cy.toast("Question added.");
        cy.get("#pool-questions tbody tr").should("have.length", 1).within(() => {
          cy.contains("td", t.questions[0]);
          cy.contains("td", t.category);
        });
        poolDialog().contains("p", "1 question in this exam.");

        // A question already on the exam is not offered again.
        cy.get("#pool-question option").should("have.length", 2).last().should("have.text", `${t.questions[1]} (1 mark)`);
        cy.get("#pool-question").select(`${t.questions[1]} (1 mark)`);
        cy.get("#pool-add").click();
        cy.toast("Question added.");
        cy.get("#pool-questions tbody tr").should("have.length", 2);
        poolDialog().contains("p", "2 questions in this exam.");
        cy.contains("#pool-question option", "No questions to add");
        cy.sql("SELECT total_questions, total_marks FROM exams WHERE id = $1", [t.exam.name]).should("deep.equal", [
          { total_questions: 2, total_marks: 2 },
        ]);

        // Remove the first: asked first, then gone from the table and the total.
        let answer = false;
        const asked = cy.stub().as("asked");
        cy.on("window:confirm", (q) => {
          asked(q);
          return answer;
        });
        cy.contains("#pool-questions tbody tr", t.questions[0]).find('button[aria-label="Remove question"]').click();
        cy.get("@asked").should("have.been.calledWith", "Remove this question from the exam?");
        cy.contains("#pool-questions tbody tr", t.questions[0]).should("be.visible");
        cy.then(() => {
          answer = true;
        });
        cy.contains("#pool-questions tbody tr", t.questions[0]).find('button[aria-label="Remove question"]').click();
        cy.toast("Question removed.");
        cy.get("#pool-questions tbody tr").should("have.length", 1).and("contain", t.questions[1]);
        poolDialog().contains("p", "1 question in this exam.");
        cy.sql(
          "SELECT q.question FROM exam_questions eq JOIN questions q ON q.id = eq.question_id WHERE eq.exam_id = $1",
          [t.exam.name]
        ).then((rows) => {
          expect(rows).to.have.length(1);
          expect(rows[0].question).to.include(t.questions[1]);
        });

        // Another partner's question cannot be slipped in through the API.
        questionId(other.questions[0]).then((id) => {
          cy.api("studio.add_exam_question", { exam: t.exam.name, question: id }, { raw: true })
            .its("status")
            .should("eq", 403);
        });
        cy.sql("SELECT COUNT(*)::int AS n FROM exam_questions WHERE exam_id = $1", [t.exam.name]).its("0.n").should("eq", 1);
      });
    });
  });

  it("keeps the questions of an exam the administrator manages out of the partner's hands", () => {
    tenant().then((t) => {
      cy.seedExam({ title: uid("Managed for partner"), partner: t.partner, partner_manages_questions: 0 }).then((managed) => {
        bank(t, 1);
        // No Questions entry in its menu, and the calls are refused.
        openStudio("exams");
        findExam(managed.title);
        examRow(managed.title).find('button[aria-label="Exam actions"]').click();
        examRow(managed.title).find(".menu").contains("button", "Questions").should("not.be.visible");
        cy.api("studio.get_exam_questions", { exam: managed.name }, { raw: true }).then((res) => {
          expect(res.status).to.eq(403);
          expect(res.body.message).to.include("Question management for this exam is handled by the exam administrator.");
        });
        questionId(t.questions[0]).then((id) => {
          cy.api("studio.add_exam_question", { exam: managed.name, question: id }, { raw: true }).its("status").should("eq", 403);
        });
        cy.sql("SELECT COUNT(*)::int AS n FROM exam_questions WHERE exam_id = $1", [managed.name]).its("0.n").should("eq", 0);
      });
    });
  });
});

describe("partner: a schedule", () => {
  it("adds candidates by email and reports the outcome", () => {
    tenant().then((t) => {
      const unknown = email("nobody");
      people("cand", 3).then(([a, b, c]) => {
        cy.login(t.member.email);
        openStudio("exams");
        selectExam(t.exam.title);
        scheduleRow(t.schedule).contains(".badge", "Ongoing");
        selectSchedule(t.schedule);
        panel("Candidates").contains(".empty", "No candidates");

        // Two accounts and one address nobody has: the two are added, the
        // third is named.
        panel("Candidates").contains("button", "+ Add").click();
        candidateDialog().within(() => {
          cy.contains("button", "By email").click();
          cy.get("#candidate-emails").type(`${a.email}, ${b.email}\n${unknown}`);
          cy.contains("button", "Add candidates").click();
        });
        cy.toast(`2 candidate(s) added, not added: ${unknown}`);
        cy.sql("SELECT COUNT(*)::int AS n FROM submissions WHERE schedule_id = $1", [t.schedule]).its("0.n").should("eq", 2);

        // One already there and one new.
        panel("Candidates").contains("button", "+ Add").click();
        candidateDialog().within(() => {
          cy.contains("button", "By email").click();
          cy.get("#candidate-emails").type(`${a.email}\n${c.email}`);
          cy.contains("button", "Add candidates").click();
        });
        cy.toast("1 candidate(s) added, 1 already registered");
        panel("Candidates").find(".item").should("have.length", 3);
        [a, b, c].forEach((who) => candidateRow(who.name).contains(".badge", "Registered"));
      });
    });
  });

  it("shows results, exports them and sends certificates once the schedule is over", () => {
    tenant().then((t) => {
      people("cand", 3).then(([a, b, c]) => {
        // The partner fills the exam and registers three candidates; a
        // passes, b fails, c stays away.
        bank(t, 2);
        t.questions.forEach((q) => {
          questionId(q).then((id) => cy.api("studio.add_exam_question", { exam: t.exam.name, question: id }));
        });
        cy.api("studio.add_candidates_to_schedule", { schedule_name: t.schedule, emails: [a.email, b.email, c.email].join(",") });
        sitExam(t.schedule, a.email, () => "1").then((id) => (a.submission = id));
        sitExam(t.schedule, b.email, () => "2");

        cy.login(t.member.email);
        openStudio("exams");
        selectExam(t.exam.title);
        selectSchedule(t.schedule);
        candidateRow(a.name).within(() => {
          cy.contains(".badge", "Submitted");
          cy.contains(".badge", "Passed").should("have.attr", "data-variant", "success");
          cy.contains("strong.num", "2/2");
        });
        candidateRow(b.name).within(() => {
          cy.contains(".badge", "Failed").should("have.attr", "data-variant", "danger");
          cy.contains("strong.num", "0/2");
        });
        candidateRow(c.name).contains(".badge", "Registered");
        // No submission links: those are the admin's.
        panel("Candidates").contains("a", "Open submission").should("not.exist");
        // Certificates and the download wait for the end of the schedule.
        openScheduleMenu(t.schedule).within(() => {
          cy.contains("button", "Send certificates").should("be.disabled");
          cy.contains("button", "Export results (CSV)").should("be.disabled");
        });
        closeScheduleMenu(t.schedule);

        // Time passes: the schedule is over.
        cy.shiftSchedule(t.schedule, -180);
        cy.reload();
        selectExam(t.exam.title);
        scheduleRow(t.schedule).contains(".badge", "Completed");
        selectSchedule(t.schedule);
        panel("Candidates").contains("button", "+ Add").should("not.be.visible");

        // The results as a download: candidates and results, no proctoring.
        openScheduleMenu(t.schedule).contains("button", "Export results (CSV)").should("be.enabled");
        closeScheduleMenu(t.schedule);
        csv(`/api/studio/export_results?schedule=${encodeURIComponent(t.schedule)}`).then((rows) => {
          expect(rows[0]).to.deep.equal(["Candidate", "Email", "Status", "Result", "Marks", "Out of", "Certificate"]);
          expect(rows).to.have.length(4);
          const of = (who) => rows.find((r) => r[1] === who.email);
          expect(of(a)).to.deep.equal([a.name, a.email, "Submitted", "Passed", "2", "2", ""]);
          expect(of(b)).to.deep.equal([b.name, b.email, "Submitted", "Failed", "0", "2", ""]);
          // c never sat the exam: no marks.
          expect(of(c)[0]).to.eq(c.name);
          expect(of(c)[4]).to.eq("");
        });

        // Send the certificates: one, to the candidate who passed.
        scheduleMenu(t.schedule, "Send certificates").click();
        cy.confirmDialog("Yes");
        cy.toast("1 certificate(s) issued, 1 emailed.");
        cy.sql("SELECT c.id FROM certificates c WHERE c.schedule_id = $1", [t.schedule]).then((rows) => {
          expect(rows).to.have.length(1);
          const cert = rows[0].id;
          cy.mail(a.email).then((mails) => {
            expect(mails).to.have.length(1);
            expect(mails[0].links.some((l) => l.endsWith(`/certificate/${cert}`))).to.eq(true);
          });
          cy.mail(b.email).should("have.length", 0);

          selectSchedule(t.schedule);
          candidateRow(a.name).contains("a", "Certificate").should("be.visible");
          candidateRow(b.name).contains("a", "Certificate").should("not.be.visible");

          // The partner may open the certificate of their own exam.
          cy.request(`/certificate/${cert}`).its("body").should("include", a.name).and("include", t.exam.title);
          csv(`/api/studio/export_results?schedule=${encodeURIComponent(t.schedule)}`).then((rows) => {
            expect(rows.find((r) => r[1] === a.email)[6]).to.eq(cert);
          });
        });

        // Sending again issues nothing.
        scheduleMenu(t.schedule, "Send certificates").click();
        cy.confirmDialog("Yes");
        cy.toast("0 certificate(s) issued, 0 emailed.");
      });
    });
  });

  it("follows a running schedule in the live monitor, without proctoring figures", () => {
    tenant().then((t) => {
      cy.login(t.member.email);
      cy.visit("/studio");
      cy.get("#live .live-card").contains("a.live-link", t.exam.title).click();
      cy.location("pathname").should("eq", `/monitor/${encodeURIComponent(t.schedule)}`);
      cy.contains("h1", t.exam.title);
      cy.get("#mon-results").should("be.visible");
      cy.get("#mon-proctoring").should("not.exist");
      cy.get("#mon-candidates th").should("not.contain", "Warnings").and("not.contain", "Attention");
      cy.contains("a", "Proctor view").should("not.exist");
    });
  });
});

describe("partner: the wall between partners", () => {
  it("refuses a partner another partner's and the site's own exams, schedules and results", () => {
    tenant().then((mine) => {
      tenant().then((theirs) => {
        cy.seedExam({ title: uid("House exam") })
          .then((house) => cy.seedSchedule(house.name).then((schedule) => ({ exam: house, schedule: schedule.name })))
          .then((house) => {
            people("cand", 1).then(([a]) => {
              bank(theirs, 1);
              cy.login(mine.member.email);

              const refused = (method, args) => cy.api(method, args, { raw: true }).its("status").should("eq", 403);
              [theirs, house].forEach((x) => {
                refused("studio.get_exam_questions", { exam: x.exam.name });
                refused("studio.get_exam_question_options", { exam: x.exam.name, category: theirs.category });
                refused("studio.get_schedule_candidates", { schedule: x.schedule });
                refused("studio.add_candidates_to_schedule", { schedule_name: x.schedule, emails: a.email });
                refused("studio.send_certificates", { schedule: x.schedule });
                refused("analyse.get", { exam: x.exam.name });
                pageStatus(`/api/studio/export_results?schedule=${encodeURIComponent(x.schedule)}`, 403);
                cy.sql("SELECT COUNT(*)::int AS n FROM submissions WHERE schedule_id = $1", [x.schedule]).its("0.n").should("eq", 0);
              });

              // Their own exam cannot draw on the other partner's category.
              refused("studio.get_exam_question_options", { exam: mine.exam.name, category: theirs.category });

              // The analysis of another exam is refused: the page drops it.
              cy.visit(`/analyse?exam=${encodeURIComponent(theirs.exam.name)}`);
              cy.contains("[role=alert]", "not one you can analyse");
              cy.get("body").should("not.contain", theirs.exam.title);
              cy.visit(`/analyse?exam=${encodeURIComponent(mine.exam.name)}`);
              cy.contains(".an-trail", mine.exam.title);
              // No proctoring cards for a partner.
              cy.get(".an-card[data-kind=summary]").should("exist");
              cy.get(".an-card[data-kind=alerts], .an-card[data-kind=flagged], .an-card[data-kind=attention]").should("not.exist");

              // Their own exam and schedule open.
              cy.api("studio.get_exam_questions", { exam: mine.exam.name }).its("total").should("eq", 0);
              pageStatus(`/api/studio/export_results?schedule=${encodeURIComponent(mine.schedule)}`, 200);

              // Someone who is no partner at all gets none of it.
              cy.login(a.email);
              sentAway("/studio/exams");
              refused("studio.get_exam_questions", { exam: mine.exam.name });
              refused("studio.get_schedule_candidates", { schedule: mine.schedule });
              pageStatus(`/api/studio/export_results?schedule=${encodeURIComponent(mine.schedule)}`, 403);
            });
          });
      });
    });
  });

  it("lets staff pick the questions of a partner's exam in the studio", () => {
    tenant().then((t) => {
      openQuestions(t.exam.title);
      poolDialog().contains("h3", t.exam.title);
      poolDialog().contains("p", "0 questions in this exam.");
    });
  });
});
