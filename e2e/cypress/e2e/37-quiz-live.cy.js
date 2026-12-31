// A hosted ("Kahoot") quiz: the host's screen and a participant's screen,
// each driven through the page while the other side acts through the API
// as a second visitor (see support/quiz.js).
import { email } from "../support/commands";
import { newStaff } from "../support/questions";
import { seedQuiz, submissionRows, me, other, otherLogin, join, answer } from "../support/quiz";

// The page follows the quiz by pushed events, with a slow poll behind them.
const LIVE = { timeout: 20000 };

const hosted = (over) => seedQuiz(Object.assign({ quiz_mode: "Kahoot", marks_per_question: 10 }, over || {}));

const host = (api, method, quiz, more) => api("quiz." + method, Object.assign({ short_uuid: quiz.short_uuid }, more || {}));

const boardRows = (within) =>
  cy
    .get(`${within} .quiz-leaderboard-row`)
    .then(($rows) => $rows.toArray().map((row) => [".quiz-leaderboard-rank", ".quiz-leaderboard-name", ".quiz-leaderboard-score"].map((s) => row.querySelector(s).textContent)));

describe("hosted quiz", () => {
  let manager;
  before(() => {
    newStaff("hostmgr").then((who) => (manager = who));
  });

  describe("the host's screen", () => {
    beforeEach(() => {
      cy.login(manager);
    });

    it("runs a quiz from the lobby to the final leaderboard", () => {
      hosted().then((quiz) => {
        cy.visit(`/quiz/${quiz.short_uuid}/host`);
        cy.get(".quiz-host-card").within(() => {
          cy.contains("h2", quiz.title);
          cy.location("origin").then((origin) => {
            cy.contains(".quiz-host-url", `${origin}/quiz/${quiz.short_uuid}`);
          });
          cy.contains(".quiz-host-pin", "PIN: 4321").should("be.visible");
          cy.contains("h4", "0 participants joined");
          // Nobody to play with yet.
          cy.contains("button", "Start Quiz").should("be.disabled");
        });

        join(other, quiz, "Gita Guest").then(({ submission_id: gita }) => {
          cy.contains(".quiz-host-card h4", "1 participants joined", LIVE);
          join(other, quiz, "Hari Guest").then(({ submission_id: hari }) => {
            cy.contains(".quiz-host-card h4", "2 participants joined", LIVE);
            cy.get(".quiz-participant-badge").then(($b) => {
              expect($b.toArray().map((b) => b.textContent)).to.deep.equal(["Gita Guest", "Hari Guest"]);
            });

            // Until the host starts, a participant waits and nothing can be answered.
            other("quiz.get_live_state", { submission_id: gita }).should("deep.equal", { status: "Waiting", answered: false });
            other("quiz.submit_answer", { submission_id: gita, question_idx: 0, selected_option: 1 }, { raw: true }).then((res) => {
              expect(res.status).to.eq(409);
              expect(res.body.message).to.eq("This question is not open");
            });

            cy.contains("button", "Start Quiz").should("be.enabled").click();
            cy.get(".quiz-host-question-screen").within(() => {
              cy.contains(".quiz-progress", "Question 1 of 2");
              cy.contains(".quiz-question-text", "First question");
              cy.get(".quiz-option-card").should("have.length", 4).first().should("contain", "First question - A");
              cy.contains(".quiz-answer-count", "0 answers");
              cy.contains("button", "Next Question");
            });
            other("quiz.get_live_state", { submission_id: gita }).then((state) => {
              expect(state.status).to.eq("In Progress");
              expect(state.answered).to.eq(false);
              expect(state.question).to.include({ question_idx: 0, question: "First question", total_questions: 2, points: 10 });
              expect(state.question).not.to.have.property("correct_option");
            });

            // The answer count follows the participants.
            answer(other, gita, 0, 1).should("deep.equal", { points_earned: 10, is_correct: true, correct_option: 1 });
            cy.contains(".quiz-answer-count", "1 answers", LIVE);
            answer(other, hari, 0, 2).should("deep.equal", { points_earned: 0, is_correct: false, correct_option: 1 });
            cy.contains(".quiz-answer-count", "2 answers", LIVE);
            // The question that is not on screen cannot be answered.
            other("quiz.submit_answer", { submission_id: hari, question_idx: 1, selected_option: 2 }, { raw: true }).its("status").should("eq", 409);

            cy.contains("button", "Show Leaderboard").click();
            boardRows(".quiz-leaderboard-screen").should("deep.equal", [
              ["#1", "Gita Guest", "10 pts"],
              ["#2", "Hari Guest", "0 pts"],
            ]);
            cy.contains(".quiz-host-controls p", "Quiz ended").should("not.be.visible");

            cy.contains(".quiz-leaderboard-screen button", "Next Question").click();
            cy.get(".quiz-host-question-screen").within(() => {
              cy.contains(".quiz-progress", "Question 2 of 2");
              cy.contains(".quiz-question-text", "Second question");
              cy.contains(".quiz-answer-count", "0 answers");
            });
            cy.sql("SELECT live_question_idx FROM quizzes WHERE id = $1", [quiz.name]).its("0.live_question_idx").should("eq", 1);

            // Only Hari answers the last question; Gita lets it pass.
            answer(other, hari, 1, 2).its("points_earned").should("eq", 10);
            cy.contains(".quiz-answer-count", "1 answers", LIVE);

            // On the last question the button ends the quiz.
            cy.get(".quiz-host-controls").contains("button", "Next Question").should("not.exist");
            cy.get(".quiz-host-controls").contains("button", "End Quiz").click();
            cy.contains(".quiz-host-controls p", "Quiz ended").should("be.visible");
            cy.contains("button", "Restart Quiz").should("be.visible");
            boardRows(".quiz-leaderboard-screen").then((rows) => {
              expect(rows.map((r) => r.slice(1)).sort()).to.deep.equal([
                ["Gita Guest", "10 pts"],
                ["Hari Guest", "10 pts"],
              ]);
            });

            // Ending closes every paper and takes the question down.
            submissionRows(quiz.name).then((rows) => {
              expect(rows.map((r) => [r.participant_name, r.status, r.score, r.correct_count, r.total_points, r.archived])).to.deep.equal([
                ["Gita Guest", "Completed", 10, 1, 20, false],
                ["Hari Guest", "Completed", 10, 1, 20, false],
              ]);
            });
            cy.sql("SELECT live_question_idx, live_question_at FROM quizzes WHERE id = $1", [quiz.name]).should("deep.equal", [
              { live_question_idx: -1, live_question_at: null },
            ]);
            other("quiz.get_quiz_results", { submission_id: gita }).then((results) => {
              expect(results).to.include({ quiz_mode: "Kahoot", score: 10, total_points: 20, correct_count: 1, total_questions: 2 });
              expect(results.rank).to.be.oneOf([1, 2]);
              expect(results.leaderboard).to.have.length(2);
            });

            // "Close" goes back to the studio.
            cy.contains("button", "Close").click();
            cy.location("pathname").should("eq", "/studio/quiz");
          });
        });
      });
    });

    it("restarts an ended quiz with an empty room, keeping the old round out of play", () => {
      hosted({ show_leaderboard: 1 }).then((quiz) => {
        join(other, quiz, "Round One Rhea").then(({ submission_id: rhea }) => {
          cy.visit(`/quiz/${quiz.short_uuid}/host`);
          cy.contains(".quiz-host-card h4", "1 participants joined", LIVE);
          cy.contains("button", "Start Quiz").click();
          cy.contains(".quiz-progress", "Question 1 of 2");
          answer(other, rhea, 0, 1);
          cy.contains(".quiz-answer-count", "1 answers", LIVE);

          // The host may end early, from the leaderboard or by going through
          // the questions; here: through the questions.
          cy.contains("button", "Next Question").click();
          cy.contains(".quiz-progress", "Question 2 of 2");
          cy.contains(".quiz-host-controls button", "End Quiz").click();
          cy.contains(".quiz-host-controls p", "Quiz ended").should("be.visible");
          boardRows(".quiz-leaderboard-screen").should("deep.equal", [["#1", "Round One Rhea", "10 pts"]]);

          cy.contains("button", "Restart Quiz").click();
          cy.get(".quiz-host-card").within(() => {
            cy.contains("h4", "0 participants joined");
            cy.get(".quiz-participant-badge").should("not.exist");
            cy.contains("button", "Start Quiz").should("be.disabled");
          });

          // The first round's paper is kept, but it is out of play: off the
          // leaderboard, and its holder's place is gone.
          submissionRows(quiz.name).then((rows) => {
            expect(rows).to.have.length(1);
            expect(rows[0]).to.include({ participant_name: "Round One Rhea", status: "Completed", archived: true, score: 10 });
          });
          other("quiz.get_leaderboard", { short_uuid: quiz.short_uuid }).its("leaderboard").should("deep.equal", []);
          other("quiz.get_live_state", { submission_id: rhea }, { raw: true }).its("status").should("eq", 404);

          // A new round fills the room again.
          join(other, quiz, "Round Two Tara");
          cy.contains(".quiz-host-card h4", "1 participants joined", LIVE);
          cy.get(".quiz-participant-badge").should("have.length", 1).and("have.text", "Round Two Tara");
          cy.contains("button", "Start Quiz").should("be.enabled").click();
          cy.contains(".quiz-host-question-screen .quiz-progress", "Question 1 of 2");
          cy.contains(".quiz-answer-count", "0 answers");
        });
      });
    });

    it("shows the timer to the host, and scores a quick right answer above half marks", () => {
      hosted({ timer_enabled: 1, timer_seconds: 30 }).then((quiz) => {
        join(other, quiz, "Speedy Sita").then(({ submission_id: sita }) => {
          cy.visit(`/quiz/${quiz.short_uuid}/host`);
          cy.contains(".quiz-host-card h4", "1 participants joined", LIVE);
          cy.contains("button", "Start Quiz").click();
          cy.get(".quiz-host-question-screen .quiz-timer-bar-container").should("be.visible");
          other("quiz.get_live_state", { submission_id: sita }).its("question.timer_seconds").should("eq", 30);

          // Half the marks for being right, the rest for speed: an answer
          // within seconds of a 30 second timer earns nearly all ten.
          answer(other, sita, 0, 1).then((res) => {
            expect(res.is_correct).to.eq(true);
            expect(res.points_earned).to.be.within(8, 10);
          });
          cy.contains(".quiz-answer-count", "1 answers", LIVE);
        });
      });
    });
  });

  describe("a participant's screen", () => {
    // The browser is a guest; the second visitor is the host.
    function asGuestWithHost(over) {
      cy.login(manager);
      return hosted(over).then((quiz) => {
        cy.logout();
        otherLogin(manager);
        return cy.wrap(quiz, { log: false });
      });
    }

    function enter(quiz, name) {
      cy.visit(`/quiz/${quiz.short_uuid}`);
      cy.contains(".quiz-title", quiz.title);
      cy.contains(".quiz-pill", "Kahoot");
      cy.get('input[placeholder="Enter quiz PIN"]').type(quiz.pin_code);
      cy.get('input[placeholder="Enter your name"]').type(name);
      cy.contains("button", "Join Quiz").click();
    }

    it("waits for the host, answers as the host moves on, and ends on the final results", () => {
      asGuestWithHost().then((quiz) => {
        enter(quiz, "Pia Player");
        cy.get(".quiz-waiting-card").within(() => {
          cy.contains("h3", "Waiting for host to start...");
          cy.contains(".quiz-participant-name", "Pia Player");
        });
        host(other, "get_live_participants", quiz).then((room) => {
          expect(room.participant_count).to.eq(1);
          expect(room.participants).to.deep.equal([{ participant_name: "Pia Player", status: "Waiting", score: 0 }]);
        });

        host(other, "host_start_quiz", quiz).then((start) => {
          expect(start).to.include({ started: true, participant_count: 1 });
          // The host gets the key; see the participant tests for who does not.
          expect(start.questions.map((q) => q.correct_option)).to.deep.equal([1, 2]);
        });
        cy.contains(".quiz-progress", "Question 1 of 2", LIVE);
        cy.contains(".quiz-question-text", "First question");
        cy.contains(".quiz-score", "Score: 0").should("be.visible");
        cy.get(".quiz-option-card").should("have.length", 4);

        cy.contains(".quiz-option-card", "First question - A").click();
        cy.get(".quiz-feedback-screen").should("have.class", "quiz-feedback-correct");
        cy.contains(".quiz-feedback-screen h3", "Correct!");
        cy.contains(".quiz-feedback-points", "+10 points").should("be.visible");

        // The host puts the standings up for everyone.
        host(other, "host_show_leaderboard", quiz);
        cy.contains(".quiz-leaderboard-screen h2", "Leaderboard", LIVE);
        cy.get(".quiz-leaderboard-screen .quiz-leaderboard-row")
          .should("have.length", 1)
          .and("have.class", "quiz-leaderboard-self")
          .and("contain", "#1")
          .and("contain", "Pia Player")
          .and("contain", "10 pts");

        host(other, "host_next_question", quiz, { question_idx: 1 });
        cy.contains(".quiz-progress", "Question 2 of 2", LIVE);
        cy.contains(".quiz-question-text", "Second question");
        cy.contains(".quiz-score", "Score: 10");
        cy.contains(".quiz-option-card", "Second question - D").click();
        cy.contains(".quiz-feedback-screen h3", "Wrong!");
        cy.contains(".quiz-feedback-correct-answer", "Correct answer: Second question - B").should("be.visible");
        cy.contains(".quiz-feedback-points", "+0 points");

        host(other, "host_end_quiz", quiz)
          .its("leaderboard")
          .should("have.length", 1);
        cy.get(".quiz-results-card", LIVE).within(() => {
          cy.contains("h2", "Final Results");
          cy.get(".quiz-final-score-value").should("have.text", "10");
          cy.contains(".quiz-final-stats", "1 / 2 correct");
          cy.contains(".quiz-final-stats", "Rank: #1");
          cy.get(".quiz-leaderboard-row").should("have.length", 1).and("contain", "Pia Player").and("contain", "10 pts");
          // No public leaderboard on this quiz.
          cy.contains("button", "Full Leaderboard").should("not.be.visible");
        });

        submissionRows(quiz.name).then((rows) => {
          expect(rows).to.have.length(1);
          expect(rows[0]).to.include({ participant_name: "Pia Player", status: "Completed", score: 10, correct_count: 1, total_points: 20, user_id: null });
        });
      });
    });

    it("is not handed the questions ahead of the host, and a late joiner lands on the open question", () => {
      asGuestWithHost().then((quiz) => {
        join(me, quiz, "Early Eve").then((joined) => {
          // Places to fill in, not questions to read.
          expect(joined.quiz_mode).to.eq("Kahoot");
          expect(joined.questions).to.deep.equal([
            { index: 0, question: "", question_image: "", option_1: "", option_2: "", option_3: "", option_4: "", points: 10 },
            { index: 1, question: "", question_image: "", option_1: "", option_2: "", option_3: "", option_4: "", points: 10 },
          ]);
          expect(joined).not.to.have.property("live_question");
        });
        host(other, "host_start_quiz", quiz);
        host(other, "host_next_question", quiz, { question_idx: 1 });

        // Arriving now, the page opens on the question the room is on.
        enter(quiz, "Late Lata");
        cy.contains(".quiz-progress", "Question 2 of 2");
        cy.contains(".quiz-question-text", "Second question");
        cy.get(".quiz-waiting-card").should("not.exist");
        cy.contains(".quiz-option-card", "Second question - B").click();
        cy.contains(".quiz-feedback-screen h3", "Correct!");

        submissionRows(quiz.name).then((rows) => {
          expect(rows.map((r) => [r.participant_name, r.status, r.score])).to.deep.equal([
            ["Early Eve", "In Progress", 0],
            ["Late Lata", "In Progress", 10],
          ]);
        });
      });
    });

    it("stays on the answered question until the host moves on when answers are not shown", () => {
      asGuestWithHost({ show_correct_after_answer: 0 }).then((quiz) => {
        cy.intercept("POST", "/api/quiz/submit_answer").as("answer");
        enter(quiz, "Patient Pat");
        cy.get(".quiz-waiting-card");
        host(other, "host_start_quiz", quiz);
        cy.contains(".quiz-progress", "Question 1 of 2", LIVE);
        cy.contains(".quiz-option-card", "First question - A").click();
        cy.wait("@answer").its("response.body.message").should("deep.equal", { points_earned: 10 });
        // The page's own move happens 500ms after the reply; give it time to
        // happen before looking.
        cy.wait(1200);
        cy.contains(".quiz-progress", "Question 1 of 2");
        cy.contains(".quiz-question-text", "First question");

        host(other, "host_next_question", quiz, { question_idx: 1 });
        cy.contains(".quiz-question-text", "Second question", LIVE);
        cy.contains(".quiz-option-card", "Second question - B").click();
        cy.wait("@answer");
        cy.wait(1200);
        // Still playing: the host has not ended the quiz.
        cy.get(".quiz-results-card").should("not.exist");
        submissionRows(quiz.name).its("0.status").should("eq", "In Progress");
      });
    });
    // A dropped connection: the page sends the answer again while the
    // question is open, and stops after a fixed number of tries.
    function dropAnswers() {
      const net = { down: true, sent: 0 };
      cy.intercept("POST", "/api/quiz/submit_answer", (req) => {
        net.sent++;
        if (net.down) req.destroy();
      }).as("answer");
      return cy.wrap(net, { log: false });
    }

    it("sends an answer again when the connection drops, counting it once", () => {
      asGuestWithHost().then((quiz) => {
        dropAnswers().then((net) => {
          enter(quiz, "Wobbly Wanda");
          cy.get(".quiz-waiting-card");
          host(other, "host_start_quiz", quiz);
          cy.contains(".quiz-progress", "Question 1 of 2", LIVE);
          cy.contains(".quiz-option-card", "First question - A").click();
          cy.contains(".quiz-answer-status", "Sending your answer again").should("be.visible");
          cy.get(".quiz-option-card").first().should("be.disabled");
          // Two tries fail (the first send and the retry after 1s); the one
          // after 2s more gets through.
          cy.wait("@answer");
          cy.wait("@answer").then(() => (net.down = false));
          cy.wait("@answer").its("response.body.message").should("include", { points_earned: 10, is_correct: true });
          cy.contains(".quiz-feedback-screen h3", "Correct!");
          cy.wait(2500).then(() => expect(net.sent).to.eq(3));
          submissionRows(quiz.name).then((rows) => {
            expect(rows.map((r) => [r.score, r.correct_count])).to.deep.equal([[10, 1]]);
          });
        });
      });
    });

    it("gives up after eight tries and opens the question to tap again", () => {
      asGuestWithHost().then((quiz) => {
        dropAnswers().then((net) => {
          enter(quiz, "Offline Omar");
          cy.get(".quiz-waiting-card");
          host(other, "host_start_quiz", quiz);
          cy.contains(".quiz-progress", "Question 1 of 2", LIVE);
          // Count the page's own sends (the browser may repeat a request
          // on a dropped connection by itself).
          cy.window().then((win) => cy.spy(win.invigil, "call").withArgs(Cypress.sinon.match({ method: "quiz.submit_answer" })).as("send"));
          cy.clock();
          cy.contains(".quiz-option-card", "First question - A").click();
          // The waits between tries: 1s, 2s, 4s, then 5s.
          [1000, 2000, 4000, 5000, 5000, 5000, 5000].forEach((ms, i) => {
            cy.get("@send").should("have.callCount", i + 1);
            cy.wait(300);
            cy.tick(ms);
          });
          cy.get("@send").should("have.callCount", 8);
          // Nothing more is sent on its own, however long it waits.
          cy.wait(300);
          cy.tick(60000);
          cy.wait(300);
          cy.get("@send").should("have.callCount", 8);
          // The page draws on timers: let the clock run again to look at it.
          cy.clock().then((clock) => clock.restore());
          cy.contains(".quiz-answer-status", "could not be sent").should("be.visible");
          cy.contains(".quiz-answer-status", "Sending your answer again").should("not.be.visible");
          cy.get(".quiz-option-card").first().should("be.enabled");
          cy.wait(1000);
          cy.get("@send").should("have.callCount", 8);

          // Back online, a tap goes through.
          cy.then(() => (net.down = false));
          cy.contains(".quiz-option-card", "First question - A").click();
          cy.contains(".quiz-feedback-screen h3", "Correct!");
          submissionRows(quiz.name).its("0.score").should("eq", 10);
        });
      });
    });
  });

  describe("who may host", () => {
    it("keeps everyone but staff off the host's page and controls", () => {
      const who = email("nohost");
      cy.loginAdmin();
      cy.ensureUser({ email: who, first_name: "Carl", last_name: "Candidate" });
      hosted().then((quiz) => {
        join(me, quiz, "Waiting Wim");

        // A guest is asked to sign in; the API simply refuses.
        cy.logout();
        cy.request({ url: `/quiz/${quiz.short_uuid}/host`, followRedirect: false }).then((res) => {
          expect(res.status).to.eq(302);
          expect(res.headers.location).to.eq("/login?redirect-to=" + encodeURIComponent(`/quiz/${quiz.short_uuid}/host`));
        });
        me("quiz.host_start_quiz", { short_uuid: quiz.short_uuid }, { raw: true }).its("status").should("eq", 401);

        // A signed-in candidate is not a host.
        cy.login(who);
        cy.request({ url: `/quiz/${quiz.short_uuid}/host`, failOnStatusCode: false }).its("status").should("eq", 403);
        ["host_start_quiz", "host_next_question", "host_show_leaderboard", "host_end_quiz", "host_restart_quiz", "get_live_participants"].forEach((method) => {
          me("quiz." + method, { short_uuid: quiz.short_uuid, question_idx: 0 }, { raw: true }).then((res) => {
            expect(res.status, method).to.eq(403);
          });
        });
        cy.visit(`/quiz/${quiz.short_uuid}/host`, { failOnStatusCode: false });
        cy.get(".quiz-host-card").should("not.exist");
        cy.contains("button", "Start Quiz").should("not.exist");
        // They can see the quiz as a player, and never its PIN.
        me("quiz.get_quiz_info", { short_uuid: quiz.short_uuid }).then((info) => {
          expect(info.title).to.eq(quiz.title);
          expect(info).not.to.have.property("pin_code");
        });

        // None of it started the quiz.
        cy.sql("SELECT live_question_idx FROM quizzes WHERE id = $1", [quiz.name]).its("0.live_question_idx").should("eq", -1);
        submissionRows(quiz.name).its("0.status").should("eq", "Waiting");
      });
    });

    it("holds the host to the order of things", () => {
      cy.login(manager);
      hosted().then((quiz) => {
        // No question can be put up before the quiz is started.
        me("quiz.host_next_question", { short_uuid: quiz.short_uuid, question_idx: 1 }, { raw: true }).then((res) => {
          expect(res.status).to.eq(409);
          expect(res.body.message).to.eq("The quiz has not been started");
        });
        host(me, "host_start_quiz", quiz).its("participant_count").should("eq", 0);
        me("quiz.host_next_question", { short_uuid: quiz.short_uuid, question_idx: 2 }, { raw: true }).then((res) => {
          expect(res.status).to.eq(400);
          expect(res.body.message).to.eq("Invalid question index: 2");
        });
        cy.sql("SELECT live_question_idx FROM quizzes WHERE id = $1", [quiz.name]).its("0.live_question_idx").should("eq", 0);
      });

      // A draft has no host page; a quiz without questions cannot be published at all.
      seedQuiz({ quiz_mode: "Kahoot", status: "Draft" }).then((draft) => {
        cy.request({ url: `/quiz/${draft.short_uuid}/host`, failOnStatusCode: false }).its("status").should("eq", 404);
        me("quiz.host_start_quiz", { short_uuid: draft.short_uuid }, { raw: true }).its("status").should("eq", 404);
      });
    });
  });
});
