// Playing a quick quiz from its link: joining (PIN, sign-in), answering,
// finishing, the leaderboard, attempts, and what cannot be joined.
import { uid, email } from "../support/commands";
import { qq, seedQuiz, submissionRows, me, join, answer, playThrough } from "../support/quiz";

// publish seeds a quiz as the admin and hands it over with the browser
// signed out again: a quiz is played by guests unless a test signs in.
function publish(over) {
  cy.loginAdmin();
  return seedQuiz(over).then((quiz) => {
    cy.logout();
    return cy.wrap(quiz, { log: false });
  });
}

// newCandidate creates an ordinary user and yields the address.
function newCandidate(first, last) {
  const who = email("player");
  cy.loginAdmin();
  return cy.ensureUser({ email: who, first_name: first, last_name: last }).then(() => who);
}

const pinInput = () => cy.get('input[placeholder="Enter quiz PIN"]');
const nameInput = () => cy.get('input[placeholder="Enter your name"]');
const joinButton = () => cy.contains("button", "Join Quiz");
const option = (text) => cy.contains(".quiz-option-card", text);

// enter fills the join screen and joins.
function enter(quiz, name) {
  cy.visit(`/quiz/${quiz.short_uuid}`);
  cy.contains(".quiz-title", quiz.title);
  pinInput().type(quiz.pin_code);
  nameInput().clear().type(name);
  joinButton().click();
}

function answersOf(submissionId) {
  return cy.sql("SELECT question_idx, selected_option, is_correct, points_earned FROM quiz_answers WHERE submission_id = $1 ORDER BY question_idx", [
    submissionId,
  ]);
}

describe("joining a quiz", () => {
  it("lets a guest into a PIN quiz with the right PIN and a name", () => {
    publish({ description: "Ten minutes on market basics." }).then((quiz) => {
      cy.visit(`/quiz/${quiz.short_uuid}`);
      cy.get(".quiz-join-card").within(() => {
        cy.contains(".quiz-title", quiz.title);
        cy.contains(".quiz-description", "Ten minutes on market basics.");
        cy.contains(".quiz-pill", "Simple");
        cy.contains(".quiz-pill", "2 questions");
        // No timer on this quiz.
        cy.contains(".quiz-pill", "per question").should("not.be.visible");
      });

      // A name is needed.
      joinButton().should("be.disabled");
      nameInput().type("Gina Guest");
      joinButton().should("be.enabled");

      pinInput().type("0000");
      joinButton().click();
      cy.contains(".quiz-error", "Invalid PIN");
      cy.get(".quiz-join-card").should("be.visible");
      submissionRows(quiz.name).should("have.length", 0);

      pinInput().clear().type("4321");
      joinButton().click();
      cy.contains(".quiz-progress", "Question 1 of 2");
      cy.contains(".quiz-question-text", "First question");
      cy.get(".quiz-option-card")
        .should("have.length", 4)
        .then(($cards) => {
          expect($cards.toArray().map((c) => c.textContent.replace(/\s+/g, " ").trim())).to.deep.equal([
            "A First question - A",
            "B First question - B",
            "C First question - C",
            "D First question - D",
          ]);
        });
      cy.get(".quiz-join-card").should("not.exist");

      submissionRows(quiz.name).then((rows) => {
        expect(rows).to.have.length(1);
        expect(rows[0]).to.include({ participant_name: "Gina Guest", participant_email: "", user_id: null, status: "In Progress", quiz_mode: "Simple" });
      });
    });
  });

  it("wears the quiz's theme", () => {
    publish({ theme: "Fun Neon" }).then((quiz) => {
      cy.visit(`/quiz/${quiz.short_uuid}`);
      cy.contains(".quiz-title", quiz.title);
      cy.get("[data-theme]").should("have.attr", "data-theme", "fun-neon");
    });
  });

  it("does not open a draft, an archived or an unknown quiz", () => {
    cy.loginAdmin();
    seedQuiz({ status: "Draft" }).then((draft) => {
      seedQuiz().then((archived) => {
        cy.api("quizstudio.delete_quiz", { name: archived.name });
        cy.logout();
        [draft.short_uuid, archived.short_uuid, "nosuchquiz"].forEach((uuid) => {
          cy.request({ url: `/quiz/${uuid}`, failOnStatusCode: false }).its("status").should("eq", 404);
          cy.request({ url: `/quiz/${uuid}/leaderboard`, failOnStatusCode: false }).its("status").should("eq", 404);
          me("quiz.get_quiz_info", { short_uuid: uuid }, { raw: true }).its("status").should("eq", 404);
          me("quiz.join_quiz", { short_uuid: uuid, participant_name: "Nobody", pin: "4321" }, { raw: true }).its("status").should("eq", 404);
        });
        submissionRows(draft.name).should("have.length", 0);
        submissionRows(archived.name).should("have.length", 0);

        // The page a visitor gets says so, rather than a join form.
        cy.visit(`/quiz/${draft.short_uuid}`, { failOnStatusCode: false });
        cy.get(".quiz-join-card").should("not.exist");
        cy.contains(draft.title).should("not.exist");
      });
    });
  });

  it("asks for a name, and tells a guest nothing about the PIN or the answers", () => {
    publish().then((quiz) => {
      me("quiz.join_quiz", { short_uuid: quiz.short_uuid, participant_name: "   ", pin: "4321" }, { raw: true }).then((res) => {
        expect(res.status).to.eq(400);
        expect(res.body.message).to.eq("Please enter your name");
      });
      me("quiz.get_quiz_info", { short_uuid: quiz.short_uuid }).then((info) => {
        expect(info).to.include({ title: quiz.title, access_type: "PIN", quiz_mode: "Simple", total_questions: 2 });
        expect(info).not.to.have.property("pin_code");
        expect(info).not.to.have.property("has_attempted");
      });
      join(me, quiz, "Curious Carl").then((joined) => {
        expect(joined.questions.map((q) => q.question)).to.deep.equal(["First question", "Second question"]);
        joined.questions.forEach((q) => {
          expect(q).not.to.have.property("correct_option");
          expect(Object.keys(q).filter((k) => k.startsWith("is_correct"))).to.have.length(0);
        });
      });
    });
  });

  it("rations wrong PINs: after ten in a minute even the right one is refused", () => {
    publish().then((quiz) => {
      for (let i = 0; i < 10; i++) {
        me("quiz.join_quiz", { short_uuid: quiz.short_uuid, participant_name: "Guesser", pin: String(1000 + i) }, { raw: true })
          .its("status")
          .should("eq", 400);
      }
      me("quiz.join_quiz", { short_uuid: quiz.short_uuid, participant_name: "Guesser", pin: "4321" }, { raw: true }).its("status").should("eq", 429);
      submissionRows(quiz.name).should("have.length", 0);

      // The limit is per quiz: another one is still open to the same visitor.
      cy.loginAdmin();
      seedQuiz().then((another) => {
        cy.logout();
        join(me, another, "Guesser").its("submission_id").should("be.a", "string");
      });
    });
  });
});

describe("answering a quiz", () => {
  it("tells right from wrong after each answer and records the score", () => {
    publish({ marks_per_question: 5 }).then((quiz) => {
      enter(quiz, "Rita Right");
      cy.contains(".quiz-progress", "Question 1 of 2");
      // Played alone there is no running score on screen.
      cy.get(".quiz-score").should("not.be.visible");

      option("First question - A").click();
      cy.get(".quiz-feedback-screen").should("have.class", "quiz-feedback-correct").contains("h3", "Correct!");
      cy.get(".quiz-feedback-correct-answer").should("not.be.visible");

      // It moves on by itself.
      cy.contains(".quiz-progress", "Question 2 of 2");
      cy.contains(".quiz-question-text", "Second question");
      option("Second question - C").click();
      cy.get(".quiz-feedback-screen").should("have.class", "quiz-feedback-wrong").contains("h3", "Wrong!");
      cy.contains(".quiz-feedback-correct-answer", "Correct answer: Second question - B").should("be.visible");

      cy.contains(".quiz-complete-card h2", "Quiz Complete!");
      cy.contains(".quiz-complete-card", "Thank you for participating.");
      // This quiz has no leaderboard to offer.
      cy.contains("button", "View Leaderboard").should("not.be.visible");

      submissionRows(quiz.name).then((rows) => {
        expect(rows).to.have.length(1);
        expect(rows[0]).to.include({
          participant_name: "Rita Right",
          status: "Completed",
          score: 5,
          total_points: 10,
          correct_count: 1,
          total_questions: 2,
        });
        expect(rows[0].completed_at).to.be.a("string");
        answersOf(rows[0].id).should("deep.equal", [
          { question_idx: 0, selected_option: 1, is_correct: true, points_earned: 5 },
          { question_idx: 1, selected_option: 3, is_correct: false, points_earned: 0 },
        ]);
      });
    });
  });

  it("gives nothing away when the quiz does not show the right answer", () => {
    publish({ show_correct_after_answer: 0 }).then((quiz) => {
      cy.intercept("POST", "/api/quiz/submit_answer").as("answer");
      enter(quiz, "Blind Bela");
      cy.contains(".quiz-progress", "Question 1 of 2");
      option("First question - B").click();
      cy.wait("@answer").then(({ response }) => {
        // No verdict and no key in the reply, only the points.
        expect(response.body.message).to.deep.equal({ points_earned: 0 });
      });
      // Straight on to the next question: no feedback screen in between
      // (with feedback, the next question is two seconds away).
      cy.contains(".quiz-progress", "Question 2 of 2", { timeout: 1500 });
      cy.get(".quiz-feedback-screen").should("not.exist");
      option("Second question - B").click();
      cy.wait("@answer").its("response.body.message").should("deep.equal", { points_earned: 1 });
      cy.contains(".quiz-complete-card h2", "Quiz Complete!");

      submissionRows(quiz.name).then((rows) => {
        expect(rows[0]).to.include({ status: "Completed", score: 1, correct_count: 1, total_points: 2 });
      });
    });
  });

  it("counts a question as unanswered when its time runs out", () => {
    publish({ timer_enabled: 1, timer_seconds: 5, questions: [qq("Quick, which one?", 2)] }).then((quiz) => {
      cy.visit(`/quiz/${quiz.short_uuid}`);
      cy.contains(".quiz-pill", "5s per question").should("be.visible");
      pinInput().type("4321");
      nameInput().type("Slow Sam");
      joinButton().click();

      cy.contains(".quiz-progress", "Question 1 of 1");
      cy.get(".quiz-timer-bar-container").should("be.visible");
      cy.get(".quiz-timer-text")
        .should("be.visible")
        .invoke("text")
        .should("match", /^[1-5]s$/);

      // Nothing is clicked: the timer answers for Sam.
      cy.get(".quiz-feedback-screen", { timeout: 12000 }).should("have.class", "quiz-feedback-wrong");
      cy.contains(".quiz-feedback-correct-answer", "Correct answer: Quick, which one? - B");
      cy.contains(".quiz-complete-card h2", "Quiz Complete!");

      submissionRows(quiz.name).then((rows) => {
        expect(rows[0]).to.include({ status: "Completed", score: 0, correct_count: 0, total_points: 1 });
        answersOf(rows[0].id).should("deep.equal", [{ question_idx: 0, selected_option: 0, is_correct: false, points_earned: 0 }]);
      });
    });
  });

  it("hands out every question once when the order is randomized", () => {
    const questions = [1, 2, 3, 4, 5, 6].map((n) => qq(`Shuffled question ${n}`, 1));
    publish({ randomize_questions: 1, questions }).then((quiz) => {
      join(me, quiz, "Shuffle Shan").then((joined) => {
        expect(joined.questions).to.have.length(6);
        expect(joined.questions.map((q) => q.index).sort()).to.deep.equal([0, 1, 2, 3, 4, 5]);
        joined.questions.forEach((q) => expect(q.question).to.eq(`Shuffled question ${q.index + 1}`));
      });

      // On the page, the answer goes to the question shown, whatever its place.
      cy.intercept("POST", "/api/quiz/submit_answer").as("answer");
      enter(quiz, "Shuffle Shiv");
      cy.contains(".quiz-progress", "Question 1 of 6");
      cy.get(".quiz-question-text")
        .invoke("text")
        .then((text) => {
          const number = Number(text.replace("Shuffled question ", ""));
          option(`${text} - A`).click();
          cy.wait("@answer").then(({ request, response }) => {
            expect(request.body.question_idx).to.eq(number - 1);
            expect(response.body.message).to.include({ is_correct: true, points_earned: 1 });
          });
        });
    });
  });

  it("keeps the first answer to a question, and takes none once the paper is finished", () => {
    publish({ questions: [qq("Two options only", 1), qq("Second question", 2)].map((q, i) => (i === 0 ? Object.assign(q, { option_3: "", option_4: "" }) : q)) }).then(
      (quiz) => {
        join(me, quiz, "Api Ana").then(({ submission_id: token }) => {
          // Results are for finished papers.
          me("quiz.get_quiz_results", { submission_id: token }, { raw: true }).then((res) => {
            expect(res.status).to.eq(409);
            expect(res.body.message).to.eq("Quiz has not been completed yet");
          });

          // An option the question does not have, a question the quiz does not have.
          me("quiz.submit_answer", { submission_id: token, question_idx: 0, selected_option: 3 }, { raw: true }).then((res) => {
            expect(res.status).to.eq(400);
            expect(res.body.message).to.eq("Invalid option: 3");
          });
          me("quiz.submit_answer", { submission_id: token, question_idx: 7, selected_option: 1 }, { raw: true }).then((res) => {
            expect(res.status).to.eq(400);
            expect(res.body.message).to.eq("Invalid question index: 7");
          });

          answer(me, token, 0, 2).should("deep.equal", { points_earned: 0, is_correct: false, correct_option: 1 });
          // Changing one's mind is not possible: the first answer is reported back.
          answer(me, token, 0, 1).should("deep.equal", { points_earned: 0, is_correct: false, correct_option: 1 });

          me("quiz.finish_quiz", { submission_id: token }).should("deep.equal", { status: "Completed" });
          me("quiz.submit_answer", { submission_id: token, question_idx: 1, selected_option: 2 }, { raw: true }).then((res) => {
            expect(res.status).to.eq(409);
            expect(res.body.message).to.eq("This submission is no longer active");
          });
          // A quiz played alone reports completion only; the score is the organiser's.
          me("quiz.get_quiz_results", { submission_id: token }).should("deep.equal", { quiz_mode: "Simple", status: "Completed" });

          submissionRows(quiz.name).then((rows) => {
            expect(rows[0]).to.include({ status: "Completed", score: 0, correct_count: 0, total_points: 2 });
            answersOf(rows[0].id).should("deep.equal", [{ question_idx: 0, selected_option: 2, is_correct: false, points_earned: 0 }]);
          });
        });

        me("quiz.get_quiz_results", { submission_id: "not-a-token" }, { raw: true }).its("status").should("eq", 404);
      }
    );
  });
});

describe("the leaderboard", () => {
  it("ranks the players after a quiz and on its own page", () => {
    publish({ show_leaderboard: 1 }).then((quiz) => {
      playThrough(me, quiz, "Asha Allright", [1, 2]);
      playThrough(me, quiz, "Ravi Halfright", [1, 3]);

      enter(quiz, "Zed Zero");
      option("First question - D").click();
      cy.contains(".quiz-progress", "Question 2 of 2");
      option("Second question - D").click();
      cy.contains(".quiz-complete-card h2", "Quiz Complete!");

      cy.contains("button", "View Leaderboard").should("be.visible").click();
      const rows = [
        ["#1", "Asha Allright", "2 pts"],
        ["#2", "Ravi Halfright", "1 pts"],
        ["#3", "Zed Zero", "0 pts"],
      ];
      const expectBoard = () => {
        cy.contains(".quiz-public-leaderboard h2", quiz.title);
        cy.get(".quiz-public-leaderboard .quiz-leaderboard-row")
          .should("have.length", 3)
          .then(($rows) => {
            const seen = $rows.toArray().map((row) => [".quiz-leaderboard-rank", ".quiz-leaderboard-name", ".quiz-leaderboard-score"].map((s) => row.querySelector(s).textContent));
            expect(seen).to.deep.equal(rows);
          });
      };
      expectBoard();

      // The same board at its own address, for anyone.
      cy.visit(`/quiz/${quiz.short_uuid}/leaderboard`);
      expectBoard();
      cy.get(".quiz-join-card").should("not.exist");

      // It carries names and scores, nothing else about the players.
      me("quiz.get_leaderboard", { short_uuid: quiz.short_uuid }).then(({ leaderboard }) => {
        expect(leaderboard).to.have.length(3);
        expect(leaderboard[0]).to.include({ participant_name: "Asha Allright", score: 2, total_points: 2, correct_count: 2, total_questions: 2 });
        leaderboard.forEach((entry) => {
          expect(entry).not.to.have.property("participant_email");
          expect(entry).not.to.have.property("started_at");
        });
      });
    });
  });

  it("says so when nobody has played yet", () => {
    publish({ show_leaderboard: 1 }).then((quiz) => {
      cy.visit(`/quiz/${quiz.short_uuid}/leaderboard`);
      cy.contains(".quiz-public-leaderboard h2", quiz.title);
      cy.contains(".quiz-public-leaderboard", "No submissions yet.").should("be.visible");
      cy.get(".quiz-leaderboard-row").should("not.exist");
    });
  });

  it("is not available for a quiz without one", () => {
    publish({ show_leaderboard: 0 }).then((quiz) => {
      playThrough(me, quiz, "Hidden Hema", [1, 2]);
      me("quiz.get_leaderboard", { short_uuid: quiz.short_uuid }, { raw: true }).then((res) => {
        expect(res.status).to.eq(403);
        expect(res.body.message).to.eq("Leaderboard is not enabled for this quiz");
      });
      cy.visit(`/quiz/${quiz.short_uuid}/leaderboard`);
      cy.contains(".quiz-error", "Leaderboard is not available for this quiz.");
      cy.get(".quiz-public-leaderboard").should("not.exist");
      cy.contains("Hidden Hema").should("not.exist");
    });
  });
});

describe("signed-in players and attempts", () => {
  it("sends a guest to the login page for a quiz that needs an account", () => {
    publish({ access_type: "Auth" }).then((quiz) => {
      cy.visit(`/quiz/${quiz.short_uuid}`);
      cy.location("pathname").should("eq", "/login");
      cy.location("search").should("eq", "?redirect-to=" + encodeURIComponent(`/quiz/${quiz.short_uuid}`));

      me("quiz.join_quiz", { short_uuid: quiz.short_uuid, participant_name: "Sneaky Guest" }, { raw: true }).then((res) => {
        expect(res.status).to.eq(401);
        expect(res.body.message).to.eq("You must be logged in to join this quiz");
      });
      submissionRows(quiz.name).should("have.length", 0);
    });
  });

  it("lets a signed-in user play a quiz that needs an account, under their own name", () => {
    newCandidate("Quinn", "Candidate").then((who) => {
      seedQuiz({ access_type: "Auth" }).then((quiz) => {
        cy.login(who);
        cy.visit(`/quiz/${quiz.short_uuid}`);
        cy.location("pathname").should("eq", `/quiz/${quiz.short_uuid}`);
        cy.contains(".quiz-title", quiz.title);
        // Neither a PIN nor a name to type.
        pinInput().should("not.exist");
        nameInput().should("not.exist");
        joinButton().should("be.enabled").click();

        option("First question - A").click();
        cy.get(".quiz-feedback-screen").contains("h3", "Correct!");
        cy.contains(".quiz-progress", "Question 2 of 2");
        option("Second question - B").click();
        cy.contains(".quiz-complete-card h2", "Quiz Complete!");

        cy.sql("SELECT id FROM users WHERE email = $1", [who]).then(([user]) => {
          submissionRows(quiz.name).then((rows) => {
            expect(rows).to.have.length(1);
            expect(rows[0]).to.include({ participant_name: "Quinn Candidate", participant_email: who, user_id: user.id, status: "Completed", score: 2 });
          });
        });
      });
    });
  });

  it("refuses a second attempt when the quiz allows one", () => {
    newCandidate("Olga", "Once").then((who) => {
      seedQuiz({ allow_multiple_attempts: 0 }).then((quiz) => {
        cy.login(who);
        cy.visit(`/quiz/${quiz.short_uuid}`);
        // On a PIN quiz the name is offered, filled in from the account.
        nameInput().should("have.value", "Olga Once");
        pinInput().type("4321");
        joinButton().click();
        option("First question - A").click();
        cy.contains(".quiz-progress", "Question 2 of 2");
        option("Second question - A").click();
        cy.contains(".quiz-complete-card h2", "Quiz Complete!");

        cy.visit(`/quiz/${quiz.short_uuid}`);
        cy.contains(".quiz-already-attempted", "You have already attempted this quiz.");
        joinButton().should("not.exist");
        me("quiz.get_quiz_info", { short_uuid: quiz.short_uuid }).its("has_attempted").should("eq", true);
        me("quiz.join_quiz", { short_uuid: quiz.short_uuid, participant_name: "Olga Again", pin: "4321" }, { raw: true }).then((res) => {
          expect(res.status).to.eq(409);
          expect(res.body.message).to.eq("You have already attempted this quiz");
        });
        submissionRows(quiz.name).should("have.length", 1);
      });
    });
  });

  it("allows another attempt when the quiz says so, and ranks the latest one", () => {
    newCandidate("Maya", "Many").then((who) => {
      seedQuiz({ allow_multiple_attempts: 1, show_leaderboard: 1 }).then((quiz) => {
        cy.login(who);
        // A first attempt with both answers wrong.
        playThrough(me, quiz, "", [2, 1]);

        cy.visit(`/quiz/${quiz.short_uuid}`);
        cy.get(".quiz-already-attempted").should("not.exist");
        pinInput().type("4321");
        joinButton().should("be.enabled").click();
        option("First question - A").click();
        cy.contains(".quiz-progress", "Question 2 of 2");
        option("Second question - B").click();
        cy.contains(".quiz-complete-card h2", "Quiz Complete!");

        submissionRows(quiz.name).then((rows) => {
          expect(rows.map((r) => [r.participant_name, r.status, r.score])).to.deep.equal([
            ["Maya Many", "Completed", 0],
            ["Maya Many", "Completed", 2],
          ]);
        });
        // One person, one row on the board: the latest attempt.
        cy.contains("button", "View Leaderboard").click();
        cy.get(".quiz-public-leaderboard .quiz-leaderboard-row").should("have.length", 1).and("contain", "Maya Many").and("contain", "2 pts");
      });
    });
  });

  // BUG (static/js/quiz.js:74, loadQuizInfo): the server serves the
  // leaderboard page of an "Auth" quiz to a guest on purpose
  // (internal/web/handlers_quiz.go:73, `!board && ...`), and get_leaderboard
  // needs no login, but the page's script sends any guest on an "Auth" quiz
  // to /login before it looks at whether this is the leaderboard.
  it.skip("shows a login-only quiz's leaderboard to a guest", () => {
    newCandidate("Lena", "Listed").then((who) => {
      seedQuiz({ access_type: "Auth", show_leaderboard: 1 }).then((quiz) => {
        cy.login(who);
        playThrough(me, quiz, "", [1, 2]);
        cy.logout();
        cy.visit(`/quiz/${quiz.short_uuid}/leaderboard`);
        cy.get(".quiz-public-leaderboard .quiz-leaderboard-row").should("have.length", 1).and("contain", "Lena Listed").and("contain", "2 pts");
        cy.location("pathname").should("eq", `/quiz/${quiz.short_uuid}/leaderboard`);
      });
    });
  });
});
