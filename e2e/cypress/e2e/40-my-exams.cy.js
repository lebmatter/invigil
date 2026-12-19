// The candidate's dashboard: the live, upcoming and completed tabs with
// their cards and empty states, the live-exam banner, flexible schedules,
// the completed list's pages and the /my-exams shortcut.
import { iso, uid } from "../support/commands";
import { newCandidate, seedChoiceExam, sit, submissionId } from "../support/exam";

// A flexible schedule is open for days and does not pull the candidate
// into the exam, which keeps a test on the dashboard.
const flexible = { schedule_type: "Flexible", schedule_expire_in_days: 2 };

const tabCount = (tab) => cy.get(`#${tab}-tab .count`);
const card = (panel, title) => cy.contains(`#${panel} article.tile`, title);

describe("dashboard: a new candidate", () => {
  it("shows three empty tabs", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    cy.visit("/dashboard");
    cy.contains("h1", "Dashboard");
    cy.contains(".page-head p", "Your live and upcoming exams.");
    cy.contains("h2", "Your exams");
    tabCount("live").should("have.text", "0");
    tabCount("upcoming").should("have.text", "0");
    tabCount("completed").should("have.text", "0");

    // Live is the tab shown first.
    cy.get("#live-tab").should("have.attr", "aria-selected", "true");
    cy.get("#live").should("be.visible").and("contain", "Nothing live right now").and("contain", "No exam is open for you at the moment.");
    cy.get("#upcoming").should("not.be.visible");
    cy.get("#liveExamBanner").should("not.exist");

    cy.get("#upcoming-tab").click();
    cy.get("#upcoming-tab").should("have.attr", "aria-selected", "true");
    cy.get("#live").should("not.be.visible");
    cy.get("#upcoming").should("be.visible").and("contain", "No upcoming sessions");

    cy.get("#completed-tab").click();
    cy.get("#upcoming").should("not.be.visible");
    cy.get("#completed").should("be.visible").and("contain", "No completed exams yet").and("contain", "Finished exams will appear here.");

    // Candidates are offered the open exams; the operations blocks are not theirs.
    cy.contains("h2", "Open exams");
    cy.contains("h2", "Running now").should("not.exist");
    cy.contains("h2", "Your work").should("not.exist");
  });

  it("sends a guest to the login page", () => {
    cy.logout();
    cy.request({ url: "/dashboard", followRedirect: false }).then((res) => {
      expect(res.status).to.eq(302);
      expect(res.headers.location).to.eq("/login?redirect-to=%2Fdashboard");
    });
  });
});

describe("dashboard: a live exam", () => {
  it("shows the card and a banner the candidate can dismiss", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(2, { duration: 45, description: "<p>All about <b>tides</b> and currents.</p>" }).then((exam) => {
      cy.seedSchedule(exam.name, { badge: "Finals" }).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        cy.login(who);
        cy.visit("/dashboard");
        tabCount("live").should("have.text", "1");
        tabCount("upcoming").should("have.text", "0");
        card("live", exam.title).within(() => {
          cy.contains(".tile-tags .badge", "Finals");
          // The description is shown as plain text.
          cy.get(".tile-desc").should("have.text", "All about tides and currents.");
          cy.contains(".tile-meta", "45 min");
          cy.get(".tile-meta span")
            .first()
            .invoke("text")
            .should("match", /^\d\d [A-Z][a-z]{2} \d{4}, \d\d:\d\d$/);
          cy.contains(".tile-foot a", "Start Exam").should("have.attr", "href", "/exam");
          cy.contains(".badge", "Flexible").should("not.exist");
        });

        // A fixed sitting is waiting: the page counts down to it.
        cy.get("#liveExamBanner").should("be.visible").and("contain", "A live exam is in progress.");
        cy.contains("#liveExamBanner button", "Stay here").click();
        cy.get("#liveExamBanner").should("not.be.visible");
        cy.location("pathname").should("eq", "/dashboard");

        card("live", exam.title).contains("a", "Start Exam").click();
        cy.location("pathname").should("eq", "/exam");
        cy.contains(".bold-heading", exam.title);
      });
    });
  });

  it("takes the candidate to the exam when the banner's countdown ends", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((exam) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        cy.login(who);
        cy.clock();
        cy.visit("/dashboard");
        cy.contains("#liveExamBanner strong", "10");
        cy.tick(4000);
        cy.contains("#liveExamBanner strong", "6");
        cy.location("pathname").should("eq", "/dashboard");
        cy.tick(6000);
        cy.location("pathname").should("eq", "/exam");
      });
    });
  });

  it("offers Continue once the exam is started", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(2).then((exam) => {
      cy.seedSchedule(exam.name).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        sit(who, schedule.name, 1, { end: false });
        cy.visit("/dashboard");
        tabCount("live").should("have.text", "1");
        card("live", exam.title).contains(".tile-foot a", "Continue Exam").should("have.attr", "href", "/exam");
        card("live", exam.title).contains("a", "Start Exam").should("not.exist");
      });
    });
  });

  it("shows a flexible schedule with its deadline and no countdown", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(2).then((exam) => {
      cy.seedSchedule(exam.name, flexible).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        cy.login(who);
        cy.visit("/dashboard");
        card("live", exam.title).within(() => {
          cy.contains(".tile-tags .badge", "Flexible");
          // No badge was given to the schedule: the default label.
          cy.contains(".tile-tags .badge", "Exam");
          cy.contains(".tile-meta", /Finish before \d\d [A-Z][a-z]{2}, \d\d:\d\d/);
          cy.contains(".tile-foot a", "Start Exam");
        });
        cy.get("#liveExamBanner").should("not.exist");
      });
    });
  });

  it("holds the other live exams back while a fixed sitting is waiting", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((fixedExam) => {
      seedChoiceExam(1).then((flexExam) => {
        cy.seedSchedule(fixedExam.name).then((s) => cy.addCandidates(s.name, [who]));
        cy.seedSchedule(flexExam.name, flexible).then((s) => cy.addCandidates(s.name, [who]));
        cy.login(who);
        cy.visit("/dashboard");
        cy.contains("#liveExamBanner button", "Stay here").click();
        tabCount("live").should("have.text", "2");
        // The fixed sitting comes first and is the one that can be started.
        cy.get("#live article.tile h3").then(($h) => {
          expect([...$h].map((h) => h.textContent)).to.deep.eq([fixedExam.title, flexExam.title]);
        });
        card("live", fixedExam.title).contains("a", "Start Exam");
        card("live", flexExam.title).within(() => {
          cy.contains("button", "Start Exam").should("be.disabled");
          cy.contains("Finish your active exam first");
          cy.get("a").should("not.exist");
        });
      });
    });
  });
});

describe("dashboard: upcoming exams", () => {
  it("lists them in the upcoming tab, earliest first, with nothing to start", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((later) => {
      seedChoiceExam(1).then((sooner) => {
        cy.seedSchedule(later.name, { start_date_time: iso(3 * 24 * 60) }).then((s) => cy.addCandidates(s.name, [who]));
        cy.seedSchedule(sooner.name, { start_date_time: iso(90) }).then((s) => cy.addCandidates(s.name, [who]));
        cy.login(who);
        cy.visit("/dashboard");
        tabCount("live").should("have.text", "0");
        tabCount("upcoming").should("have.text", "2");
        cy.get("#live").should("contain", "Nothing live right now");
        cy.get("#liveExamBanner").should("not.exist");

        cy.get("#upcoming-tab").click();
        cy.get("#upcoming article.tile h3").then(($h) => {
          expect([...$h].map((h) => h.textContent)).to.deep.eq([sooner.title, later.title]);
        });
        card("upcoming", sooner.title).within(() => {
          cy.contains(".tile-meta", "30 min");
          cy.get(".tile-foot").should("not.exist");
          cy.get("a").should("not.exist");
        });
      });
    });
  });

  it("opens on the tab named in the address", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((exam) => {
      cy.seedSchedule(exam.name, { start_date_time: iso(120) }).then((s) => cy.addCandidates(s.name, [who]));
      cy.login(who);
      cy.visit("/dashboard?tab=upcoming");
      cy.get("#upcoming-tab").should("have.attr", "aria-selected", "true");
      cy.get("#upcoming").should("be.visible");
      card("upcoming", exam.title).should("be.visible");
      cy.get("#live").should("not.be.visible");
      // An unknown tab falls back to live.
      cy.visit("/dashboard?tab=nonsense");
      cy.get("#live-tab").should("have.attr", "aria-selected", "true");
      cy.get("#live").should("be.visible");
    });
  });
});

describe("dashboard: completed exams", () => {
  it("lists each finished exam with its outcome and a link to the result", () => {
    cy.loginAdmin();
    const who = newCandidate();
    const titles = {};
    // Passed, failed, terminated and never attempted.
    seedChoiceExam(2).then((exam) => {
      titles.passed = exam.title;
      cy.seedSchedule(exam.name, flexible).then((s) => {
        cy.addCandidates(s.name, [who]);
        sit(who, s.name, 2);
        cy.loginAdmin();
      });
    });
    seedChoiceExam(2).then((exam) => {
      titles.failed = exam.title;
      cy.seedSchedule(exam.name, flexible).then((s) => {
        cy.addCandidates(s.name, [who]);
        sit(who, s.name, 0);
        cy.loginAdmin();
      });
    });
    seedChoiceExam(2).then((exam) => {
      titles.terminated = exam.title;
      cy.seedSchedule(exam.name, flexible).then((s) => {
        cy.addCandidates(s.name, [who]);
        sit(who, s.name, 1, { end: false }).then((sub) => {
          cy.loginAdmin();
          cy.api("submission.terminate_exam", { exam_submission: sub });
        });
      });
    });
    seedChoiceExam(2).then((exam) => {
      titles.missed = exam.title;
      cy.seedSchedule(exam.name).then((s) => {
        cy.addCandidates(s.name, [who]);
        cy.shiftSchedule(s.name, -24 * 60);
        titles.missedSchedule = s.name;
      });
    });

    cy.login(who).then(() => {
      cy.visit("/dashboard?tab=completed");
      tabCount("completed").should("have.text", "4");
      tabCount("live").should("have.text", "0");
      cy.get("#completed").should("be.visible");
      cy.get("#completed thead th").then(($th) => {
        expect([...$th].map((th) => th.textContent)).to.deep.eq(["Exam", "Date", "Result", ""]);
      });
      const row = (title) => cy.contains("#completed tbody tr", title);

      row(titles.passed).within(() => {
        cy.contains(".badge", "Flexible");
        cy.get(".badge[data-variant='success']").should("have.text", "Passed");
        cy.contains("a", "Result");
        cy.contains("a", "Leaderboard").should("not.exist");
        cy.contains("a", "Certificate").should("not.exist");
      });
      row(titles.failed).find(".badge[data-variant='danger']").should("have.text", "Failed");
      row(titles.terminated).within(() => {
        cy.get(".badge[data-variant='danger']").should("have.text", "Terminated");
        cy.contains("a", "Result");
      });
      row(titles.missed).within(() => {
        cy.get(".badge[data-variant='secondary']").should("have.text", "Not Attempted");
        cy.contains("a", "Result").should("not.exist");
        cy.get("td.nowrap")
          .invoke("text")
          .should("match", /^\d\d [A-Z][a-z]{2} \d{4}, \d\d:\d\d$/);
      });

      // The link goes to that attempt's result.
      submissionId(who, titles.missedSchedule).then((missed) => {
        cy.sql("SELECT status FROM submissions WHERE id = $1", [missed]).its("0.status").should("eq", "Not Attempted");
      });
      row(titles.failed).contains("a", "Result").click();
      cy.location("pathname").should("match", /^\/exam\/[^/]+$/);
      cy.contains(".result-card-subtitle", titles.failed);
      cy.contains(".result-hero .status-pill", "Failed");
    });
  });

  it("redirects /my-exams to the completed tab", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((exam) => {
      cy.seedSchedule(exam.name, flexible).then((s) => {
        cy.addCandidates(s.name, [who]);
        sit(who, s.name, 1);
        cy.request({ url: "/my-exams", followRedirect: false }).then((res) => {
          expect(res.status).to.eq(302);
          expect(res.headers.location).to.eq("/dashboard?tab=completed");
        });
        cy.visit("/my-exams");
        cy.location().should((loc) => expect(loc.pathname + loc.search).to.eq("/dashboard?tab=completed"));
        cy.get("#completed-tab").should("have.attr", "aria-selected", "true");
        cy.contains("#completed tbody tr", exam.title).should("be.visible");
      });
    });
  });

  it("pages the completed list twenty at a time", () => {
    cy.loginAdmin();
    const who = newCandidate();
    // Twenty-one schedules of one exam, all missed; the oldest is a day
    // older than the rest so it is the one on the second page.
    seedChoiceExam(1).then((exam) => {
      const names = [];
      for (let i = 0; i < 21; i++) names.push(uid("Sched"));
      names.forEach((name) => {
        cy.seedSchedule(exam.name, { schedule_name: name }).then((s) => cy.addCandidates(s.name, [who]));
      });
      cy.sql("UPDATE schedules SET start_date_time = start_date_time - interval '2 days' WHERE exam_id = $1", [exam.name]);
      cy.shiftSchedule(names[0], -24 * 60);

      cy.login(who);
      cy.visit("/dashboard?tab=completed");
      tabCount("completed").should("have.text", "21");
      cy.get("#completed tbody tr").should("have.length", 20);
      cy.get("#completed nav.panel-foot").within(() => {
        cy.contains("1–20 of 21");
        cy.contains("Page 1 of 2");
        cy.contains("a", "Previous").should("not.exist");
        cy.contains("a", "Next").click();
      });

      cy.location("search").should("eq", "?tab=completed&completed_page=2");
      cy.get("#completed").should("be.visible");
      cy.get("#completed tbody tr").should("have.length", 1);
      cy.get("#completed nav.panel-foot").within(() => {
        cy.contains("21–21 of 21");
        cy.contains("Page 2 of 2");
        cy.contains("a", "Next").should("not.exist");
        cy.contains("a", "Previous").click();
      });
      cy.location("search").should("eq", "?tab=completed&completed_page=1");
      cy.get("#completed tbody tr").should("have.length", 20);

      // A page past the end shows the last one.
      cy.visit("/dashboard?tab=completed&completed_page=99");
      cy.get("#completed tbody tr").should("have.length", 1);
      cy.contains("#completed nav.panel-foot", "Page 2 of 2");
    });
  });
});
