// The leaderboard (/leaderboard/:submission): exam-level and schedule-level
// rankings built from several candidates' attempts, the viewer's own row and
// rank, the summary figures, and when there is no leaderboard to show.
import { newCandidate, seedChoiceExam, sit, submissionId } from "../support/exam";

// field seeds an exam of four questions with two schedules and four
// attempts, taken in this order:
//   schedule A: Asha 4/4, Bala 3/4, Chitra 1/4 (fails);  schedule B: Devi 2/4
// Yields {exam, a, b, people: {asha, bala, chitra, devi}} with emails.
function field(over) {
  cy.loginAdmin();
  const people = {
    asha: newCandidate("Asha", "Rao"),
    bala: newCandidate("Bala", "Iyer"),
    chitra: newCandidate("Chitra", "Nair"),
    devi: newCandidate("Devi", "Menon"),
  };
  return seedChoiceExam(4, Object.assign({ pass_percentage: 50, leaderboard: "Exam Level" }, over || {})).then((exam) =>
    cy.seedSchedule(exam.name).then((a) =>
      cy.seedSchedule(exam.name).then((b) => {
        cy.addCandidates(a.name, [people.asha, people.bala, people.chitra]);
        cy.addCandidates(b.name, [people.devi]);
        sit(people.asha, a.name, 4);
        sit(people.bala, a.name, 3);
        sit(people.chitra, a.name, 1);
        sit(people.devi, b.name, 2);
        return cy.wrap({ exam, a, b, people }, { log: false });
      })
    )
  );
}

// open signs in as a candidate and opens the leaderboard of their attempt.
function open(candidate, schedule) {
  cy.login(candidate);
  return submissionId(candidate, schedule.name).then((sub) => {
    cy.visit("/leaderboard/" + sub);
    return cy.wrap(sub, { log: false });
  });
}

const rows = () => cy.get(".leaderboard-table tbody tr");
const names = () => rows().then(($r) => [...$r].map((tr) => tr.querySelector(".candidate-name").textContent.trim()));
const stat = (label) => cy.contains(".user-stats .stat-cell", label);
const kpi = (label) => cy.contains(".kpi-card", label).find(".kpi-value");

describe("leaderboard: exam level", () => {
  it("ranks the passed papers of every schedule and marks the viewer", () => {
    field().then(({ exam, a, people }) => {
      open(people.bala, a);
      cy.contains("h1", "Leaderboard");
      cy.contains(".open-head p", exam.title);

      // Chitra failed and is not ranked; Devi sat another schedule and is.
      names().should("deep.eq", ["Asha Rao", "Bala Iyer", "Devi Menon"]);
      rows().eq(0).find(".rank-medal").should("have.class", "rank-gold").and("have.text", "1");
      rows().eq(1).find(".rank-medal").should("have.class", "rank-silver").and("have.text", "2");
      rows().eq(2).find(".rank-medal").should("have.class", "rank-bronze").and("have.text", "3");
      rows().eq(0).find("td").eq(2).should("have.text", "4/4");
      rows().eq(1).find("td").eq(2).should("have.text", "3/4");
      rows().eq(2).find("td").eq(2).should("have.text", "2/4");
      rows().eq(0).find(".status-pill").should("have.text", "100.0%").and("have.class", "status-passed");
      rows().eq(1).find(".status-pill").should("have.text", "75.0%").and("have.class", "status-passed");
      rows().eq(2).find(".status-pill").should("have.text", "50.0%").and("have.class", "status-failed");
      rows()
        .eq(1)
        .find("td")
        .eq(4)
        .invoke("text")
        .should("match", /^\d+m \d+s$/);

      // Only the viewer's row is highlighted.
      rows().eq(1).should("have.class", "user-rank-highlight");
      cy.get(".leaderboard-table tr.user-rank-highlight").should("have.length", 1);

      // The viewer's own figures.
      stat("Score").find(".stat-value").should("have.text", "3/4");
      stat("Percentage").find(".stat-value").should("have.text", "75.0%");
      stat("Result").find(".status-pill").should("have.class", "status-passed").invoke("text").invoke("trim").should("eq", "Passed");
      stat("Your Rank").find(".stat-value").should("have.text", "#2");

      // The summary covers every submitted paper, passed or not:
      // (4 + 3 + 1 + 2) / 4 = 2.5 of 4.
      kpi("Participants").should("have.text", "4");
      kpi("Average").should("have.text", "62.5%");
      kpi("Highest").should("have.text", "100.0%");
      kpi("Pass Rate").should("have.text", "75.0%");

      // Names only: nobody's email address is on the page.
      cy.get("body").should("not.contain", people.asha).and("not.contain", people.devi);
    });
  });

  it("shows a candidate who failed their figures, but no rank", () => {
    field().then(({ a, people }) => {
      open(people.chitra, a);
      names().should("deep.eq", ["Asha Rao", "Bala Iyer", "Devi Menon"]);
      cy.get(".leaderboard-table tr.user-rank-highlight").should("not.exist");
      stat("Score").find(".stat-value").should("have.text", "1/4");
      stat("Percentage").find(".stat-value").should("have.text", "25.0%");
      stat("Result").find(".status-pill").should("have.class", "status-failed").invoke("text").invoke("trim").should("eq", "Failed");
      stat("Your Rank").find(".stat-value").should("have.text", "—");
    });
  });

  it("lists only as many rows as the exam asks for", () => {
    field({ leaderboard_rows: 2 }).then(({ b, people }) => {
      // Devi is third: off the two-row board, though the figures still count her.
      open(people.devi, b);
      names().should("deep.eq", ["Asha Rao", "Bala Iyer"]);
      stat("Your Rank").find(".stat-value").should("have.text", "—");
      stat("Score").find(".stat-value").should("have.text", "2/4");
      kpi("Participants").should("have.text", "4");
    });
  });

  it("puts the earlier submission first when marks are equal", () => {
    cy.loginAdmin();
    const first = newCandidate("Early", "Bird");
    const second = newCandidate("Late", "Riser");
    seedChoiceExam(4, { leaderboard: "Exam Level" }).then((exam) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [first, second]);
        sit(first, schedule.name, 3);
        sit(second, schedule.name, 3);
        open(second, schedule);
        names().should("deep.eq", ["Early Bird", "Late Riser"]);
        stat("Your Rank").find(".stat-value").should("have.text", "#2");
        open(first, schedule);
        stat("Your Rank").find(".stat-value").should("have.text", "#1");
        rows().eq(0).should("have.class", "user-rank-highlight");
      });
    });
  });
});

describe("leaderboard: schedule level", () => {
  it("ranks each schedule on its own", () => {
    field({ leaderboard: "Schedule Level" }).then(({ a, b, people }) => {
      open(people.bala, a);
      names().should("deep.eq", ["Asha Rao", "Bala Iyer"]);
      stat("Your Rank").find(".stat-value").should("have.text", "#2");
      // Schedule A: 4, 3 and 1 of 4.
      kpi("Participants").should("have.text", "3");
      kpi("Average").should("have.text", "66.7%");
      kpi("Highest").should("have.text", "100.0%");
      kpi("Pass Rate").should("have.text", "66.7%");

      open(people.devi, b);
      names().should("deep.eq", ["Devi Menon"]);
      rows().eq(0).should("have.class", "user-rank-highlight");
      stat("Your Rank").find(".stat-value").should("have.text", "#1");
      kpi("Participants").should("have.text", "1");
      kpi("Average").should("have.text", "50.0%");
      kpi("Highest").should("have.text", "50.0%");
      kpi("Pass Rate").should("have.text", "100.0%");
    });
  });
});

describe("leaderboard: availability", () => {
  it("is linked from the completed exams in My exams", () => {
    field().then(({ exam, a, people }) => {
      cy.login(people.asha);
      submissionId(people.asha, a.name).then((sub) => {
        cy.visit("/my-exams");
        // The column shows the place, and opens the leaderboard.
        cy.contains("#exams tbody tr", exam.title).find('td[data-l="Leaderboard"] a').should("have.text", "#1").click();
        cy.location("pathname").should("eq", "/leaderboard/" + sub);
        stat("Your Rank").find(".stat-value").should("have.text", "#1");
      });
    });
  });

  it("says so when the exam has no leaderboard", () => {
    field({ leaderboard: "No Leaderboard" }).then(({ exam, a, people }) => {
      open(people.asha, a);
      cy.contains(".empty-state", "Not Available").and("contain", "Leaderboard is not enabled for this exam.");
      cy.get(".leaderboard-table").should("not.exist");
      cy.visit("/my-exams");
      cy.contains("#exams tbody tr", exam.title).find('td[data-l="Leaderboard"]').should("have.text", "—");
    });
  });

  it("waits until the candidate's own result is published", () => {
    field({ show_result: "After Schedule Completion" }).then(({ a, b, people }) => {
      open(people.asha, a);
      cy.contains(".empty-state", "Leaderboard is not available yet. Results will be published later.");
      cy.get(".leaderboard-table").should("not.exist");
      cy.get("body").should("not.contain", "Bala Iyer");

      cy.shiftSchedule(a.name, -180);
      cy.reload();
      // Schedule B is still running, but its submitted papers are ranked.
      names().should("deep.eq", ["Asha Rao", "Bala Iyer", "Devi Menon"]);
      // Devi's own result is not out yet, so neither is her leaderboard.
      open(people.devi, b);
      cy.contains(".empty-state", "Leaderboard is not available yet.");
    });
  });

  it("refuses the leaderboard of someone else's attempt", () => {
    field().then(({ a, people }) => {
      submissionId(people.asha, a.name).then((sub) => {
        cy.login(people.bala);
        cy.request({ url: "/leaderboard/" + sub, failOnStatusCode: false }).its("status").should("eq", 403);
        cy.visit("/leaderboard/" + sub, { failOnStatusCode: false });
        cy.contains(".result-message", "You don't have permission to view this leaderboard.");
        // An admin may look at any.
        cy.loginAdmin();
        cy.visit("/leaderboard/" + sub);
        names().should("deep.eq", ["Asha Rao", "Bala Iyer", "Devi Menon"]);
      });
    });
  });
});
