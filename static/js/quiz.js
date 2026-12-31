// How many times a participant's page sends one answer that cannot reach
// the server before it gives up (see sendAnswer).
const ANSWER_ATTEMPTS = 8;

function quizApp() {
  return {
    // Config from page
    shortUuid: '',
    isHost: false,

    // State
    screen: 'join', // join|waiting|question|feedback|leaderboard|complete|host-lobby|host-question|host-leaderboard
    quizInfo: {},
    questions: [],
    currentQuestionIdx: 0,
    participantName: '',
    pinInput: '',
    submissionId: null,
    joining: false,
    joinError: '',

    // Answer state
    answered: false,
    selectedOption: null,
    // Set while a chosen answer could not reach the server and is being
    // sent again; answerSeq tells a retry its question is gone.
    answerPending: false,
    answerSeq: 0,
    // Set when the retries gave up: the question is open again to tap.
    answerFailed: false,
    correctOption: null,
    lastAnswerCorrect: false,
    lastPointsEarned: 0,
    totalScore: 0,

    // Timer
    timerPercent: 100,
    timerDisplay: '',
    timerInterval: null,
    questionStartTime: null,

    // Host state
    hostAnswerCount: 0,
    participants: [],
    participantPollInterval: null,
    quizEnded: false,

    // Results
    results: {},
    leaderboard: [],

    // Theme
    theme: 'default',
    joinUrl: '',

    isLeaderboard: false,

    init() {
      const pageData = window.quizPageData || {};
      this.shortUuid = pageData.shortUuid || '';
      this.isHost = pageData.isHost || false;
      this.isLeaderboard = pageData.isLeaderboard || false;
      if (this.isHost) {
        this.screen = 'host-lobby';
      }

      this.loadQuizInfo();
      if (!this.isLeaderboard) {
        this.setupRealtime();
      }
    },

    loadQuizInfo() {
      invigil.call({
        method: 'quiz.get_quiz_info',
        args: { short_uuid: this.shortUuid },
        silent: true,
        callback: (r) => {
          this.quizInfo = r.message;
          this.theme = (this.quizInfo.theme || 'default').toLowerCase().replace(/ /g, '-');
          this.joinUrl = window.location.origin + '/quiz/' + this.shortUuid;

          // Auth mode: redirect guests to login, then back to this quiz
          // (the leaderboard is public: the server serves it to anyone)
          if (!this.isLeaderboard && this.quizInfo.access_type === 'Auth' && (!invigil.session.user || invigil.session.user === 'Guest')) {
            window.location.href = '/login?redirect-to=' + encodeURIComponent(window.location.pathname);
            return;
          }

          // If logged in user, pre-fill name
          if (invigil.session.user && invigil.session.user !== 'Guest') {
            this.participantName = invigil.session.user_fullname || invigil.session.user;
          }

          // Leaderboard mode — load and show public leaderboard
          if (this.isLeaderboard) {
            this.viewLeaderboard();
            return;
          }

          // Host mode goes to lobby
          if (this.isHost) {
            this.screen = 'host-lobby';
            this.startParticipantPolling();
          }

        },
        error: () => {
          this.joinError = 'Quiz not found or not available.';
        }
      });
    },

    setupRealtime() {
      // invigil.realtime is initialised in a invigil.ready callback, which may
      // run after Alpine's init, so attach from invigil.ready as well.
      invigil.ready(() => this._attachRealtime());
    },

    realtimeConnected() {
      return !!(invigil.realtime && invigil.realtime.socket && invigil.realtime.socket.connected);
    },

    _attachRealtime() {
      if (!invigil.realtime || !invigil.realtime.socket) return;
      // init() can run more than once (Alpine auto-init plus x-init)
      if (this._realtimeAttached) return;
      this._realtimeAttached = true;

      // Quiz events arrive on the quiz's own stream, which guests may open
      // too. The browser reconnects it by itself.
      invigil.realtime.socket.emit('task_subscribe', 'quiz:' + this.shortUuid);
      invigil.realtime.socket.on('connect', () => {
        if (this.isHost && this.screen === 'host-lobby') this.pollParticipants();
      });

      // A participant only reacts once they have joined (have a submission).
      const joined = () => !this.isHost && !!this.submissionId;

      invigil.realtime.on('quiz_question', (data) => {
        if (joined()) {
          this.showQuestion(data);
        }
      });

      invigil.realtime.on('quiz_answer_count', (data) => {
        if (this.isHost && data.question_idx === this.currentQuestionIdx) {
          this.hostAnswerCount = data.count;
        }
      });

      invigil.realtime.on('quiz_leaderboard', (data) => {
        if (!joined()) return;
        this.leaderboard = data.leaderboard || [];
        this.screen = 'leaderboard';
      });

      invigil.realtime.on('quiz_ended', () => {
        if (joined() && this.screen !== 'complete') {
          this.finishQuiz();
        }
      });

      invigil.realtime.on('quiz_participant_joined', () => {
        if (this.isHost) this.pollParticipants();
      });
    },

    joinQuiz() {
      this.joining = true;
      this.joinError = '';

      const args = {
        short_uuid: this.shortUuid,
        participant_name: this.participantName.trim(),
      };
      if (this.quizInfo.access_type === 'PIN') {
        args.pin = this.pinInput;
      }

      invigil.call({
        method: 'quiz.join_quiz',
        args: args,
        silent: true,
        callback: (r) => {
          this.joining = false;
          const data = r.message;
          this.submissionId = data.submission_id;
          this.questions = data.questions;

          if (this.quizInfo.quiz_mode === 'Kahoot') {
            this.screen = 'waiting';
            // Joined after the start: the question on screen comes along.
            if (data.live_question) this.showQuestion(data.live_question);
            this.startStatePolling();
          } else {
            // Simple mode: start immediately
            this.currentQuestionIdx = 0;
            this.startQuestion();
          }
        },
        error: (xhr) => {
          this.joining = false;
          this.joinError = (xhr && xhr.responseJSON && xhr.responseJSON.message) || 'Failed to join quiz.';
        }
      });
    },

    // A hosted quiz is driven by pushed events. This poll is the fallback
    // for a participant whose stream is down or who missed an event: every
    // 3s while the stream is down, every 15s while it is up.
    startStatePolling() {
      if (this.statePollInterval) clearInterval(this.statePollInterval);
      let lastPoll = Date.now();
      this.statePollInterval = setInterval(() => {
        if (!this.submissionId || this.screen === 'complete') {
          clearInterval(this.statePollInterval);
          return;
        }
        const interval = this.realtimeConnected() ? 15000 : 3000;
        if (Date.now() - lastPoll < interval - 200) return;
        lastPoll = Date.now();
        invigil.call({
          method: 'quiz.get_live_state',
          args: { submission_id: this.submissionId },
          silent: true,
          callback: (r) => {
            const state = r.message || {};
            if (state.status === 'Completed') {
              if (this.screen !== 'complete') this.finishQuiz();
              return;
            }
            const q = state.question;
            const fresh = q && (q.question_idx !== this.currentQuestionIdx || this.screen === 'waiting');
            if (fresh && !state.answered) this.showQuestion(q);
          }
        });
      }, 3000);
    },

    _normalizeOptions(q) {
      if (q.options) return q;
      q.options = [q.option_1, q.option_2, q.option_3, q.option_4].filter(Boolean);
      return q;
    },

    get correctAnswerText() {
      if (!this.correctOption || !this.questions.length) return '';
      var q = this._normalizeOptions(this.questions[this.currentQuestionIdx] || {});
      return (q.options || [])[this.correctOption - 1] || '';
    },

    get currentQuestion() {
      if (!this.questions.length) return { question: '', options: [] };
      var q = this.questions[this.currentQuestionIdx] || { question: '', options: [] };
      return this._normalizeOptions(q);
    },

    startQuestion() {
      this.screen = 'question';
      this.answerSeq++;
      this.answerPending = false;
      this.answerFailed = false;
      this.answered = false;
      this.selectedOption = null;
      this.correctOption = null;
      this.questionStartTime = Date.now();
      this.timerPercent = 100;

      if (this.quizInfo.timer_enabled) {
        this.startTimer();
      }

    },

    showQuestion(data) {
      this.currentQuestionIdx = data.question_idx;
      if (data.question) {
        var q = {
          question: data.question,
          question_image: data.question_image || '',
          option_1: data.option_1,
          option_2: data.option_2,
          option_3: data.option_3,
          option_4: data.option_4,
          points: data.points || 100,
        };
        this.questions[data.question_idx] = q;
      }
      this.startQuestion();
    },

    startTimer() {
      this.clearTimer();
      const totalMs = this.quizInfo.timer_seconds * 1000;
      const startTime = Date.now();

      this.timerInterval = setInterval(() => {
        const elapsed = Date.now() - startTime;
        const remaining = Math.max(0, totalMs - elapsed);
        this.timerPercent = (remaining / totalMs) * 100;
        this.timerDisplay = Math.ceil(remaining / 1000) + 's';

        if (remaining <= 0) {
          this.clearTimer();
          if (!this.answered) {
            this.selectOption(0); // timeout - no selection
          }
        }
      }, 50);
    },

    clearTimer() {
      if (this.timerInterval) {
        clearInterval(this.timerInterval);
        this.timerInterval = null;
      }
    },

    selectOption(optionNum) {
      if (this.answered) return;
      this.answered = true;
      this.answerFailed = false;
      this.selectedOption = optionNum;
      this.clearTimer();

      const timeTaken = Date.now() - (this.questionStartTime || Date.now());
      this.sendAnswer({
        submission_id: this.submissionId,
        // With shuffled questions the place in the list is not the
        // question's own number.
        question_idx: this.currentQuestion.index !== undefined ? this.currentQuestion.index : this.currentQuestionIdx,
        selected_option: optionNum,
        time_taken_ms: timeTaken,
      }, this.answerSeq, 0);
    },

    // sendAnswer sends a chosen answer. When the request does not reach the
    // server (no response at all) it is sent again, after 1s, 2s, 4s and then
    // every 5s, at most ANSWER_ATTEMPTS times in all (about 30s), and only
    // while the page is still on that question: the server keeps the first
    // answer it records, so a repeat counts once. A retry starts only after
    // the request before it failed, so they never pile up. Any answer from
    // the server, error or not, ends the retries; running out of them opens
    // the question again for the participant to tap.
    sendAnswer(args, seq, attempt) {
      invigil.call({
        method: 'quiz.submit_answer',
        args: args,
        silent: true,
        error: (err) => {
          if (seq !== this.answerSeq || this.screen !== 'question') return;
          if (err && err.status === 0 && attempt + 1 < ANSWER_ATTEMPTS) {
            this.answerPending = true;
            const wait = Math.min(1000 * Math.pow(2, attempt), 5000);
            setTimeout(() => {
              if (seq === this.answerSeq && this.screen === 'question') this.sendAnswer(args, seq, attempt + 1);
            }, wait);
            return;
          }
          this.answerPending = false;
          if (err && err.status === 0) {
            // Out of retries: nothing reached the server. Open the question
            // again (past a timed question's time, the server scores a tap as no answer).
            this.answered = false;
            this.selectedOption = null;
            this.answerFailed = true;
            return;
          }
          // Nothing was recorded (the question closed, say). Played alone,
          // move on; in a hosted quiz the host moves everyone on.
          if (this.quizInfo.quiz_mode === 'Simple') this.advanceQuestion();
        },
        callback: (r) => {
          const data = r.message;
          // Recorded while the page moved on: it counts, nothing to show.
          if (seq !== this.answerSeq) {
            this.totalScore += data.points_earned || 0;
            return;
          }
          this.answerPending = false;
          this.lastAnswerCorrect = data.is_correct || false;
          this.lastPointsEarned = data.points_earned || 0;
          this.correctOption = data.correct_option || null;
          this.totalScore += this.lastPointsEarned;

          // Show feedback briefly
          if (this.quizInfo.show_correct_after_answer) {
            setTimeout(() => {
              this.screen = 'feedback';

              // For simple mode, auto-advance after feedback
              if (this.quizInfo.quiz_mode === 'Simple') {
                setTimeout(() => this.advanceQuestion(), 2000);
              }
              // Kahoot: host controls advancement
            }, 500);
          } else if (this.quizInfo.quiz_mode === 'Simple') {
            // No feedback, just advance
            setTimeout(() => this.advanceQuestion(), 500);
          }
          // Hosted: the participant waits on the answered question until the
          // host puts up the next one.
        }
      });
    },

    optionClass(idx) {
      const num = idx + 1;
      let cls = 'quiz-option-color-' + num;
      if (this.answered) {
        if (num === this.selectedOption) {
          cls += this.lastAnswerCorrect ? ' quiz-option-correct' : ' quiz-option-wrong';
        }
      }
      return cls;
    },

    advanceQuestion() {
      if (this.currentQuestionIdx < this.questions.length - 1) {
        this.currentQuestionIdx++;
        this.startQuestion();
      } else {
        this.finishQuiz();
      }
    },

    finishQuiz() {
      this.clearTimer();

      invigil.call({
        method: 'quiz.finish_quiz',
        args: { submission_id: this.submissionId },
        callback: () => {
          invigil.call({
            method: 'quiz.get_quiz_results',
            args: { submission_id: this.submissionId },
            callback: (r) => {
              this.results = r.message;
              this.screen = 'complete';
            }
          });
        }
      });
    },

    copyToClipboard(text) {
      navigator.clipboard.writeText(text).then(() => {
        invigil.show_alert({ message: 'Copied!', indicator: 'green' }, 2);
      });
    },

    viewLeaderboard() {
      invigil.call({
        method: 'quiz.get_leaderboard',
        args: { short_uuid: this.shortUuid },
        silent: true,
        callback: (r) => {
          this.leaderboard = (r.message && r.message.leaderboard) || [];
          this.screen = 'public-leaderboard';
        },
        error: () => {
          this.joinError = 'Leaderboard is not available for this quiz.';
        }
      });
    },

    // ---- Host functions ----

    startParticipantPolling() {
      // New participants are announced by the `quiz_participant_joined`
      // push. This poll is the fallback: every 15s while the socket is up,
      // every 3s (the original rate) while it is down.
      if (this.participantPollInterval) clearInterval(this.participantPollInterval);
      let lastPoll = Date.now();
      this.pollParticipants();
      this.participantPollInterval = setInterval(() => {
        const interval = this.realtimeConnected() ? 15000 : 3000;
        if (Date.now() - lastPoll >= interval - 200) {
          lastPoll = Date.now();
          this.pollParticipants();
        }
      }, 3000);
    },

    pollParticipants() {
      invigil.call({
        method: 'quiz.get_live_participants',
        args: { short_uuid: this.shortUuid },
        callback: (r) => {
          this.participants = (r.message && r.message.participants) || [];
        }
      });
    },

    hostStartQuiz() {
      invigil.call({
        method: 'quiz.host_start_quiz',
        args: { short_uuid: this.shortUuid },
        callback: (r) => {
          const data = r.message;
          this.questions = data.questions || [];
          this.currentQuestionIdx = 0;
          this.hostAnswerCount = 0;
          this.screen = 'host-question';
          if (this.quizInfo.timer_enabled) this.startTimer();
        }
      });
    },

    hostNextQuestion() {
      if (this.currentQuestionIdx >= this.questions.length - 1) {
        this.hostEndQuiz();
        return;
      }
      this.currentQuestionIdx++;
      this.hostAnswerCount = 0;

      invigil.call({
        method: 'quiz.host_next_question',
        args: { short_uuid: this.shortUuid, question_idx: this.currentQuestionIdx },
        callback: () => {
          this.screen = 'host-question';
          if (this.quizInfo.timer_enabled) this.startTimer();
        }
      });
    },

    hostShowLeaderboard() {
      invigil.call({
        method: 'quiz.host_show_leaderboard',
        args: { short_uuid: this.shortUuid },
        callback: (r) => {
          this.leaderboard = (r.message && r.message.leaderboard) || [];
          this.screen = 'host-leaderboard';
        }
      });
    },

    hostEndQuiz() {
      this.clearTimer();
      if (this.participantPollInterval) {
        clearInterval(this.participantPollInterval);
      }

      invigil.call({
        method: 'quiz.host_end_quiz',
        args: { short_uuid: this.shortUuid },
        callback: (r) => {
          this.leaderboard = (r.message && r.message.leaderboard) || [];
          this.quizEnded = true;
          this.screen = 'host-leaderboard';
        }
      });
    },

    hostRestartQuiz() {
      invigil.call({
        method: 'quiz.host_restart_quiz',
        args: { short_uuid: this.shortUuid },
        callback: () => {
          this.quizEnded = false;
          this.participants = [];
          this.leaderboard = [];
          this.questions = [];
          this.currentQuestionIdx = 0;
          this.hostAnswerCount = 0;
          this.screen = 'host-lobby';
          this.startParticipantPolling();
        }
      });
    },
  };
}
