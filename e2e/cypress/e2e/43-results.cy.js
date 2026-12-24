// The result page (/exam/:submission): the score card, each of the exam's
// show-result policies, pending evaluation, terminated and unattempted
// exams, who may open a result, and the share buttons.
import { seedSitting, newCandidate, sit, submissionId, seedChoiceExam } from "../support/exam";

// finished sets up a candidate who has taken an exam of four one-mark
// choice questions, `right` of them answered correctly. Yields what
// seedSitting yields; the candidate is signed in.
function finished(right, over, kinds) {
  return seedSitting(kinds || ["choice", "choice", "choice", "choice"], over).then((s) =>
    sit(s.who, s.schedule.name, right).then(() => s)
  );
}

// "19 Dec 2026", as the server writes dates.
function dayMonthYear(d) {
  const months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];
  return `${String(d.getDate()).padStart(2, "0")} ${months[d.getMonth()]} ${d.getFullYear()}`;
}

describe("result: score card", () => {
  it("shows a pass with the score, right after submission", () => {
    finished(3, { pass_percentage: 50 }).then(({ sub, exam, who }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.contains(".result-card-subtitle", exam.title);
      cy.get(".score-value").should("have.text", "3");
      cy.get(".score-ring").should("have.class", "ring-passed");
      cy.get(".result-hero .status-pill").should("have.class", "status-passed").invoke("text").invoke("trim").should("eq", "Passed");
      const row = (label) => cy.contains(".result-meta .meta-row", label).find(".meta-value");
      row("Exam").should("have.text", exam.title);
      row("Candidate").should("have.text", who);
      row("Total Marks").should("have.text", "4");
      row("Completed")
        .invoke("text")
        .should("match", /^\d\d [A-Z][a-z]{2} \d{4}, \d\d:\d\d [AP]M$/);
      // No certificate was issued for this exam.
      cy.contains(".result-meta .meta-row", "Certificate").should("not.exist");
      cy.contains(".result-actions a", "My exams").should("have.attr", "href", "/my-exams#exams");
      cy.contains(".result-actions a", "Open exams").should("have.attr", "href", "/open-exams");
    });
  });

  it("shows a fail below the pass mark", () => {
    finished(1, { pass_percentage: 50 }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.get(".score-value").should("have.text", "1");
      cy.get(".score-ring").should("have.class", "ring-failed");
      cy.get(".result-hero .status-pill").should("have.class", "status-failed").invoke("text").invoke("trim").should("eq", "Failed");
    });
  });

  it("passes a candidate exactly on the pass mark, and fails one mark under", () => {
    finished(3, { pass_percentage: 75 }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.get(".score-value").should("have.text", "3");
      cy.contains(".result-hero .status-pill", "Passed");
    });
    finished(2, { pass_percentage: 75 }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.get(".score-value").should("have.text", "2");
      cy.contains(".result-hero .status-pill", "Failed");
    });
  });

  it("scores questions by their marks", () => {
    // 5 + 3 + 1 marks; the 5 and the 1 answered correctly.
    seedSitting([{ kind: "choice", mark: 5 }, { kind: "choice", mark: 1 }, { kind: "choice", mark: 3 }], { pass_percentage: 60 }).then(
      ({ who, schedule, sub }) => {
        sit(who, schedule.name, 2);
        cy.visit("/exam/" + sub);
        cy.get(".score-value").should("have.text", "6");
        cy.contains(".result-meta .meta-row", "Total Marks").find(".meta-value").should("have.text", "9");
        cy.contains(".result-hero .status-pill", "Passed");
      }
    );
  });
});

describe("result: when the score is shown", () => {
  it("After Schedule Completion: pending until the schedule is over", () => {
    finished(4, { show_result: "After Schedule Completion" }).then(({ sub, schedule, exam }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.contains(".alert-status", "Hang tight, your result isn't ready yet.");
      cy.get(".alert-message-box")
        .invoke("text")
        .invoke("trim")
        .should("match", /^Result will be published after \d\d [A-Z][a-z]{2} \d{4}, \d\d:\d\d:\d\d\.$/);
      cy.get(".score-value").should("not.exist");
      // My exams does not give the result away either.
      cy.visit("/my-exams");
      cy.contains("#exams tbody tr", exam.title).within(() => {
        cy.contains(".badge", "Result pending");
        cy.get('td[data-l="Marks"]').should("have.text", "—");
      });

      // Three hours on, the schedule is long over.
      cy.shiftSchedule(schedule.name, -180);
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.get(".score-value").should("have.text", "4");
      cy.visit("/my-exams");
      cy.contains("#exams tbody tr", exam.title).within(() => {
        cy.contains(".badge", "Passed");
        cy.get('td[data-l="Marks"] a').should("have.attr", "href", "/exam/" + sub).invoke("text").should("match", /^4 \/ \d+$/);
      });
    });
  });

  it("After Specific Date: pending until that date", () => {
    const date = new Date(Date.now() + 2 * 24 * 3600 * 1000);
    finished(4, { show_result: "After Specific Date", show_result_after_date: date.toISOString() }).then(({ sub, exam, schedule }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.get(".alert-message-box")
        .invoke("text")
        .invoke("trim")
        .should("eq", `Result will be published after ${dayMonthYear(date)}.`);
      // The schedule being over changes nothing: the date decides.
      cy.shiftSchedule(schedule.name, -180);
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");

      cy.sql("UPDATE exams SET show_result_after_date = now() - interval '1 minute' WHERE id = $1", [exam.name]);
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.get(".score-value").should("have.text", "4");
    });
  });

  it("Do Not Show Score: never, not even after the schedule", () => {
    finished(4, { show_result: "Do Not Show Score" }).then(({ sub, schedule, exam }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.contains(".alert-message-box", "The score will not be displayed for this exam.");
      cy.shiftSchedule(schedule.name, -180);
      cy.visit("/exam/" + sub);
      cy.contains(".alert-message-box", "The score will not be displayed for this exam.");
      cy.get(".score-value").should("not.exist");
      cy.visit("/my-exams");
      cy.contains("#exams tbody tr", exam.title).within(() => {
        cy.get('td[data-l="Marks"] a').should("not.exist");
        cy.contains(".badge", "Passed").should("not.exist");
      });
    });
  });

  it("waits for evaluation when the exam has typed answers", () => {
    finished(1, {}, ["choice", "typed"]).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.contains(".alert-message-box", "Evaluation pending in your exam. Please check back later for your score!");
      cy.get(".score-value").should("not.exist");
      cy.sql("SELECT status, evaluation_status FROM submissions WHERE id = $1", [sub])
        .its("0")
        .should("deep.include", { status: "Submitted", evaluation_status: "Pending" });
    });
  });

  it("says an exam still under way has no result yet", () => {
    seedSitting(["choice", "choice"]).then(({ who, schedule, sub }) => {
      sit(who, schedule.name, 1, { end: false });
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.contains(".alert-message-box", "This exam submission is currently in progress or incomplete.");
    });
  });

  it("says so when the candidate never took the exam", () => {
    seedSitting(["choice"]).then(({ schedule, sub }) => {
      cy.shiftSchedule(schedule.name, -180);
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.contains(".alert-message-box", "You did not attempt this exam.");
      cy.sql("SELECT status, result_status FROM submissions WHERE id = $1", [sub])
        .its("0")
        .should("deep.eq", { status: "Not Attempted", result_status: "Failed" });
    });
  });

  it("shows why an exam was terminated instead of a score", () => {
    seedSitting(["choice", "choice"]).then(({ who, schedule, sub }) => {
      sit(who, schedule.name, 2, { end: false });
      cy.loginAdmin();
      cy.api("submission.terminate_exam", { exam_submission: sub }).its("status").should("eq", "Terminated");
      cy.login(who);
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Exam Terminated");
      cy.get(".result-card").should("have.class", "result-terminated");
      cy.contains(".result-hero .status-pill", "Terminated");
      cy.contains(".result-message", "Reason").and("contain", "Exam is terminated.");
      cy.get(".score-value").should("not.exist");
      cy.get(".share-section").should("not.exist");
    });
  });
});

describe("result: who may open it", () => {
  it("refuses another candidate, and lets an admin in", () => {
    finished(3).then(({ sub }) => {
      cy.loginAdmin();
      const other = newCandidate("Nosy", "Neighbour");
      cy.login(other);
      cy.request({ url: "/exam/" + sub, failOnStatusCode: false }).its("status").should("eq", 403);
      cy.visit("/exam/" + sub, { failOnStatusCode: false });
      cy.contains(".result-message", "You are not authorized to view this exam result.");
      cy.get(".score-value").should("not.exist");
      // Nor the paper itself.
      cy.api("submission.exam_overview", { exam_submission: sub }, { raw: true }).its("status").should("eq", 403);

      cy.loginAdmin();
      cy.visit("/exam/" + sub);
      cy.contains(".result-card-title", "Score Card");
      cy.get(".score-value").should("have.text", "3");
    });
  });

  it("answers 404 for a submission that does not exist", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    cy.request({ url: "/exam/no-such-submission", failOnStatusCode: false }).its("status").should("eq", 404);
  });

  it("sends a guest to the login page and back", () => {
    finished(4).then(({ sub }) => {
      cy.logout();
      cy.request({ url: "/exam/" + sub, followRedirect: false }).then((res) => {
        expect(res.status).to.eq(302);
        expect(res.headers.location).to.eq("/login?redirect-to=" + encodeURIComponent("/exam/" + sub));
      });
    });
  });
});

describe("result: sharing", () => {
  let original;

  // The share texts are site settings: set them for the test and put the
  // site's own back afterwards.
  beforeEach(() => {
    cy.loginAdmin();
    cy.api("admin.get_settings").then((res) => {
      original = res.settings;
      cy.api(
        "admin.save_settings",
        Object.assign({}, original, {
          linkedin_share_text: "{candidate_name} scored {score}/{max_score} in {exam_name} ({status})",
          x_share_text: "{status}: {score} of {max_score} in {exam_name}",
        })
      );
    });
  });

  afterEach(() => {
    cy.loginAdmin();
    cy.api("admin.save_settings", original);
  });

  it("opens LinkedIn and X with the result filled into the site's share text", () => {
    finished(3).then(({ sub, exam }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".share-label", "Share your result");
      cy.window().then((win) => cy.stub(win, "open").as("open"));
      const page = Cypress.config("baseUrl") + "/exam/" + sub;

      cy.contains("button.share-btn", "LinkedIn").click();
      cy.get("@open").should("have.been.calledOnce");
      cy.get("@open").then((open) => {
        const url = new URL(open.firstCall.args[0]);
        expect(url.origin + url.pathname).to.eq("https://www.linkedin.com/shareArticle");
        expect(url.searchParams.get("url")).to.eq(page);
        expect(url.searchParams.get("summary")).to.eq(`Casey Candidate scored 3/4 in ${exam.title} (Passed)`);
        expect(open.firstCall.args[1]).to.eq("_blank");
      });

      cy.contains("button.share-btn", "X (Twitter)").click();
      cy.get("@open").should("have.been.calledTwice");
      cy.get("@open").then((open) => {
        const url = new URL(open.secondCall.args[0]);
        expect(url.origin + url.pathname).to.eq("https://twitter.com/intent/tweet");
        expect(url.searchParams.get("url")).to.eq(page);
        expect(url.searchParams.get("text")).to.eq(`Passed: 3 of 4 in ${exam.title}`);
      });
    });
  });

  it("offers no sharing while the result is pending", () => {
    finished(4, { show_result: "Do Not Show Score" }).then(({ sub }) => {
      cy.visit("/exam/" + sub);
      cy.contains(".alert-card-header", "Result Pending");
      cy.get(".share-section").should("not.exist");
    });
  });
});

describe("result: a second schedule of the same exam", () => {
  it("keeps the two attempts' results apart", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(4).then((exam) => {
      cy.seedSchedule(exam.name).then((first) => {
        cy.addCandidates(first.name, [who]);
        sit(who, first.name, 4).then((subA) => {
          cy.loginAdmin();
          cy.shiftSchedule(first.name, -180);
          cy.seedSchedule(exam.name).then((second) => {
            cy.addCandidates(second.name, [who]);
            sit(who, second.name, 1).then((subB) => {
              expect(subB).to.not.eq(subA);
              cy.visit("/exam/" + subA);
              cy.get(".score-value").should("have.text", "4");
              cy.contains(".result-hero .status-pill", "Passed");
              cy.visit("/exam/" + subB);
              cy.get(".score-value").should("have.text", "1");
              cy.contains(".result-hero .status-pill", "Failed");
              submissionId(who, second.name).should("eq", subB);
            });
          });
        });
      });
    });
  });
});
