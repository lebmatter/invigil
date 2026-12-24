// My exams, the candidate's dashboard: the live cards and the table of
// upcoming and past exams, the empty states, the live-exam banner, flexible
// schedules, the table's pages and the old dashboard links.
import { iso, uid } from "../support/commands";
import { newCandidate, seedChoiceExam, sit, submissionId } from "../support/exam";

// A flexible schedule is open for days and does not pull the candidate
// into the exam, which keeps a test on the page.
const flexible = { schedule_type: "Flexible", schedule_expire_in_days: 2 };

const tabCount = (section) => cy.get(`#${section} h2 .count`);
const card = (panel, title) => cy.contains(`#${panel} article.tile`, title);
// A row of the upcoming and past exams table.
const examRow = (title) => cy.contains("#exams tbody tr", title);

describe("my exams: a new candidate", () => {
  it("says there are no exams yet and points to the open ones", () => {
    cy.loginAdmin();
    const who = newCandidate();
    cy.login(who);
    // The dashboard is My exams for a candidate.
    cy.visit("/my-exams");
    cy.location("pathname").should("eq", "/my-exams");
    cy.contains("h1", "My exams");
    cy.contains(".open-head p", "Your live, upcoming and finished exams.");
    cy.contains(".open-none h2", "No exams yet");
    cy.contains(".open-none a", "Browse open exams").should("have.attr", "href", "/open-exams");
    cy.get("#live, #exams").should("not.exist");
    cy.get("#liveExamBanner").should("not.exist");

    // The public layout: no sidebar, no operations blocks, and with no exam
    // open, nothing in the header but the account menu.
    cy.get("aside").should("not.exist");
    cy.get("header .live-exam").should("not.exist");
    cy.contains("h2", "Running now").should("not.exist");
    cy.contains("h2", "Your work").should("not.exist");
  });

  it("sends a guest to the login page", () => {
    cy.logout();
    cy.request({ url: "/my-exams", followRedirect: false }).then((res) => {
      expect(res.status).to.eq(302);
      expect(res.headers.location).to.eq("/login?redirect-to=%2Fmy-exams");
    });
  });
});

describe("my exams: a live exam", () => {
  it("shows the card and a banner the candidate can dismiss", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(2, { duration: 45, description: "<p>All about <b>tides</b> and currents.</p>" }).then((exam) => {
      cy.seedSchedule(exam.name, { badge: "Finals" }).then((schedule) => {
        cy.addCandidates(schedule.name, [who]);
        cy.login(who);
        cy.visit("/my-exams");
        tabCount("live").should("have.text", "1");
        tabCount("exams").should("have.text", "0");
        cy.get("#exams").should("contain", "No upcoming or finished exams yet.");
        card("live", exam.title).within(() => {
          cy.contains(".tile-tags .badge", "Finals");
          // The description is shown as plain text.
          cy.get(".tile-desc").should("have.text", "All about tides and currents.");
          cy.contains(".tile-meta", "45 min");
          cy.get(".tile-meta span")
            .first()
            .invoke("text")
            .should("match", /^\d\d [A-Z][a-z]{2} \d{4}, \d\d:\d\d$/);
          cy.contains(".tile-foot a", "Start Exam").should("have.attr", "href", "/exam").and("have.attr", "data-variant", "success");
          cy.contains(".badge", "Flexible").should("not.exist");
        });

        // A fixed sitting is waiting: the page counts down to it.
        cy.get("#liveExamBanner").should("be.visible").and("contain", "A live exam is in progress.");
        cy.contains("#liveExamBanner button", "Stay here").click();
        cy.get("#liveExamBanner").should("not.be.visible");
        cy.location("pathname").should("eq", "/my-exams");

        // The header has a green way in, on every page but the exam's own.
        cy.get("header a.live-exam").should("have.text", "Start exam").and("have.attr", "href", "/exam")
          .and("have.css", "background-color").and("not.eq", "rgba(0, 0, 0, 0)");
        cy.visit("/profile");
        cy.get("header a.live-exam").should("have.attr", "data-variant", "success");
        cy.visit("/my-exams");
        cy.get("#liveExamBanner button").contains("Stay here").click();

        card("live", exam.title).contains("a", "Start Exam").click();
        cy.location("pathname").should("eq", "/exam");
        cy.contains(".exam-bar h1", exam.title);
        cy.get("header a.live-exam").should("not.exist");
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
        cy.visit("/my-exams");
        cy.contains("#liveExamBanner strong", "10");
        cy.tick(4000);
        cy.contains("#liveExamBanner strong", "6");
        cy.location("pathname").should("eq", "/my-exams");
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
        cy.visit("/my-exams");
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
        cy.visit("/my-exams");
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
        cy.visit("/my-exams");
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

describe("my exams: upcoming exams", () => {
  it("lists them under Upcoming, earliest first, with nothing to start", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((later) => {
      seedChoiceExam(1).then((sooner) => {
        cy.seedSchedule(later.name, { start_date_time: iso(3 * 24 * 60) }).then((s) => cy.addCandidates(s.name, [who]));
        cy.seedSchedule(sooner.name, { start_date_time: iso(90) }).then((s) => cy.addCandidates(s.name, [who]));
        cy.login(who);
        cy.visit("/my-exams");
        // Nothing live: no live section at all.
        cy.get("#live").should("not.exist");
        tabCount("exams").should("have.text", "2");
        cy.get("#liveExamBanner").should("not.exist");

        // Soonest first; nothing to open yet. No search, filters or View.
        cy.get('#exams tbody td[data-l="Exam"]').should(($td) => {
          expect([...$td].map((x) => x.textContent)).to.deep.eq([sooner.title, later.title]);
        });
        examRow(sooner.title).within(() => {
          cy.contains(".badge", "Upcoming");
          cy.get("a").should("not.exist");
        });
        cy.get("#exams").within(() => {
          cy.get(".dt-tools").should("not.be.visible");
          cy.contains("button", "Add filter").should("not.exist");
          cy.contains("button", "View").should("not.exist");
          cy.get("thead button").first().click();
        });
        cy.get(".dt-pop:visible").should("contain", "Sort ascending").and("not.contain", "Hide column").and("not.contain", "Filter");
      });
    });
  });

  it("takes the old dashboard tabs to their section", () => {
    cy.loginAdmin();
    const who = newCandidate();
    seedChoiceExam(1).then((exam) => {
      cy.seedSchedule(exam.name, { start_date_time: iso(120) }).then((s) => cy.addCandidates(s.name, [who]));
      cy.login(who);
      cy.request({ url: "/dashboard?tab=upcoming", followRedirect: false }).then((res) => {
        expect(res.status).to.eq(302);
        expect(res.headers.location).to.eq("/my-exams#exams");
      });
      cy.visit("/dashboard?tab=upcoming");
      cy.location().should((loc) => expect(loc.pathname + loc.hash).to.eq("/my-exams#exams"));
      examRow(exam.title).should("be.visible");
      // An unknown tab is dropped.
      cy.request({ url: "/dashboard?tab=nonsense", followRedirect: false }).its("headers.location").should("eq", "/my-exams");
    });
  });
});

describe("my exams: completed exams", () => {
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
      cy.visit("/my-exams");
      tabCount("exams").should("have.text", "4");
      cy.get("#live").should("not.exist");
      cy.get("#exams").should("be.visible");
      const row = examRow;

      row(titles.passed).within(() => {
        cy.contains(".sub", "Flexible");
        cy.get(".badge[data-variant='success']").should("have.text", "Passed");
        // The marks open the scorecard; no leaderboard or certificate here.
        cy.get('td[data-l="Marks"] a').should("have.text", "2 / 2").and("have.attr", "href").and("match", /^\/exam\//);
        cy.get('td[data-l="Leaderboard"]').should("have.text", "—");
        cy.get('td[data-l="Certificate"] a').should("not.exist");
      });
      row(titles.failed).find(".badge[data-variant='danger']").should("have.text", "Failed");
      row(titles.terminated).within(() => {
        cy.get(".badge[data-variant='danger']").should("have.text", "Terminated");
        // No published score, but the scorecard opens.
        cy.get('td[data-l="Marks"] a').should("have.text", "View");
      });
      row(titles.missed).within(() => {
        cy.get(".badge[data-variant='secondary']").should("have.text", "Not Attempted");
        cy.get('td[data-l="Marks"]').should("have.text", "—");
        cy.get('td[data-l="When"]')
          .invoke("text")
          .should("match", /^\d{1,2} [A-Z][a-z]{2} \d{4}, \d\d:\d\d$/);
      });

      // The link goes to that attempt's result.
      submissionId(who, titles.missedSchedule).then((missed) => {
        cy.sql("SELECT status FROM submissions WHERE id = $1", [missed]).its("0.status").should("eq", "Not Attempted");
      });
      row(titles.failed).find('td[data-l="Marks"] a').should("have.text", "0 / 2").click();
      cy.location("pathname").should("match", /^\/exam\/[^/]+$/);
      cy.contains(".result-card-subtitle", titles.failed);
      cy.contains(".result-hero .status-pill", "Failed");
    });
  });

  it("pages the list ten at a time, with the page in the address", () => {
    cy.loginAdmin();
    const who = newCandidate();
    // Twenty-one schedules of one exam, all missed; the oldest is a day
    // older than the rest so it is the one on the last page.
    seedChoiceExam(1).then((exam) => {
      const names = [];
      for (let i = 0; i < 21; i++) names.push(uid("Sched"));
      names.forEach((name) => {
        cy.seedSchedule(exam.name, { schedule_name: name }).then((s) => cy.addCandidates(s.name, [who]));
      });
      cy.sql("UPDATE schedules SET start_date_time = start_date_time - interval '2 days' WHERE exam_id = $1", [exam.name]);
      cy.shiftSchedule(names[0], -24 * 60);

      cy.login(who);
      cy.visit("/my-exams");
      tabCount("exams").should("have.text", "21");
      cy.get("#exams tbody tr").should("have.length", 10);
      cy.get("#exams .dt-foot").should("contain", "21 rows").and("contain", "Page 1 of 3");
      cy.get('#exams .dt-foot [aria-label="Next page"]').click();
      cy.location("search").should("contain", "page=2");
      cy.get("#exams .dt-foot").should("contain", "Page 2 of 3");
      cy.get('#exams .dt-foot [aria-label="Next page"]').click();
      cy.get("#exams tbody tr").should("have.length", 1);

      // A reload keeps the page; Back returns to the one before.
      cy.reload();
      cy.get("#exams .dt-foot").should("contain", "Page 3 of 3");
      cy.go("back");
      cy.get("#exams .dt-foot").should("contain", "Page 2 of 3");
    });
  });
});
