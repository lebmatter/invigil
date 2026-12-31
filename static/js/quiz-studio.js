function quizStudioApp() {
  return {
    // State
    quizzes: [],
    selectedQuiz: null,
    editData: null,
    searchQuery: "",
    // The Archived view: the archived quizzes alone.
    showArchived: false,
    editingQuestionIdx: -1,
    saving: false,
    aiConfigured: false,

    // Modal
    modalData: null,

    // Add questions modal
    addQuestionTab: "generate",
    aiTopic: "",
    aiCount: 5,
    aiTone: "fun",
    aiGenerating: false,

    // Import
    importCategories: [],
    importCategory: "",
    importCount: 5,

    // Manual
    manualQuestion: "",
    manualOptions: ["", "", "", ""],
    manualCorrect: 1,

    // Dropdowns
    quizDropdownOpen: null,
    menuStyle: {},
    questionDropdownOpen: null,

    // Submissions
    submissions: [],
    submissionTab: "responses",
    analytics: null,
    analyticsLoading: false,

    get filteredQuizzes() {
      var want = this.showArchived;
      var list = this.quizzes.filter(function (quiz) {
        return (quiz.status === "Archived") === want;
      });
      if (!this.searchQuery) return want ? list : list.slice(0, 10);
      var q = this.searchQuery.toLowerCase();
      return list.filter(function (quiz) {
        return quiz.title.toLowerCase().includes(q);
      });
    },

    get archivedCount() {
      return this.quizzes.filter(function (quiz) { return quiz.status === "Archived"; }).length;
    },

    toggleArchived() {
      this.showArchived = !this.showArchived;
      this.searchQuery = "";
      this.leaveQuiz();
    },

    leaveQuiz() {
      this.selectedQuiz = null;
      this.editData = null;
      this.submissions = [];
    },

    init() {
      this.aiConfigured = (window.examStudioData && window.examStudioData.aiConfigured) || this.$el.dataset.aiConfigured === "true";
      this.loadQuizzes();
      this.loadCategories();
    },

    randomPin() {
      var chars = "0123456789";
      var pin = "";
      for (var i = 0; i < 4; i++) {
        pin += chars.charAt(Math.floor(Math.random() * chars.length));
      }
      return pin;
    },


    // --- Modal ---

    _showModal() {
      this.$refs.quizSettingsModal.showModal();
    },

    _hideModal() {
      this.$refs.quizSettingsModal.close();
    },

    openNewQuizModal() {
      this.modalData = {
        name: null,
        title: "",
        quiz_mode: "Simple",
        status: "Draft",
        access_type: "PIN",
        pin_code: this.randomPin(),
        timer_enabled: 0,
        timer_seconds: 30,
        theme: "Default",
        marks_per_question: 1,
        randomize_questions: 0,
        show_correct_after_answer: 0,
        allow_multiple_attempts: 0,
        show_leaderboard: 0,
        description: "",
        questions: [],
      };
      this._showModal();
    },

    _positionDropdown(btnEl) {
      var rect = btnEl.getBoundingClientRect();
      this.menuStyle = { top: (rect.bottom + 2) + "px", right: (window.innerWidth - rect.right) + "px", left: "auto" };
    },

    toggleQuizDropdown(quizName) {
      this.questionDropdownOpen = null;
      if (this.quizDropdownOpen === quizName) {
        this.quizDropdownOpen = null;
        return;
      }
      this.quizDropdownOpen = quizName;
      this._positionDropdown(this.$event.currentTarget);
    },

    toggleQuestionDropdown(idx) {
      this.quizDropdownOpen = null;
      if (this.questionDropdownOpen === idx) {
        this.questionDropdownOpen = null;
        return;
      }
      this.questionDropdownOpen = idx;
      this._positionDropdown(this.$event.currentTarget);
    },

    openSettingsModal() {
      if (!this.editData) return;
      this.modalData = JSON.parse(JSON.stringify(this.editData));
      this._showModal();
    },

    confirmModal() {
      var self = this;
      if (!this.modalData.title.trim()) return;

      if (this.modalData.name) {
        // Editing existing — copy settings back
        var keep = ["title", "quiz_mode", "status", "access_type", "pin_code",
          "timer_enabled", "timer_seconds", "theme", "marks_per_question",
          "randomize_questions", "show_correct_after_answer",
          "allow_multiple_attempts", "show_leaderboard", "description"];
        for (var i = 0; i < keep.length; i++) {
          self.editData[keep[i]] = self.modalData[keep[i]];
        }
        self._hideModal();
        self.saveQuiz();
      } else {
        // Creating new — set as active quiz and save
        self.selectedQuiz = { name: null };
        self.editData = self.modalData;
        self.editingQuestionIdx = -1;
        self.submissions = [];
        self._hideModal();
        self.saveQuiz();
      }
    },

    // --- Quiz CRUD ---

    loadQuizzes() {
      var self = this;
      invigil.call({
        method: "quizstudio.get_quiz_list",
        callback: function (r) {
          self.quizzes = (r.message && r.message.quizzes) || [];
        },
      });
    },

    selectQuiz(quiz) {
      var self = this;
      invigil.call({
        method: "quizstudio.get_quiz_detail",
        args: { name: quiz.name },
        callback: function (r) {
          self.selectedQuiz = quiz;
          self.editData = r.message;
          self.editData.questions = self.editData.questions || [];
          self.editingQuestionIdx = -1;
          self.submissions = [];
          self.analytics = null;
          self.submissionTab = "responses";
          self.loadSubmissions();
        },
      });
    },

    saveQuiz() {
      var self = this;
      self.saving = true;
      invigil.call({
        method: "quizstudio.save_quiz",
        args: { data: JSON.stringify(self.editData) },
        callback: function (r) {
          self.saving = false;
          self.editData.name = r.message.name;
          self.editData.short_uuid = r.message.short_uuid;
          if (self.selectedQuiz) self.selectedQuiz.name = r.message.name;
          self.loadQuizzes();
          invigil.show_alert({ message: "Quiz saved", indicator: "green" });
        },
        error: function () {
          self.saving = false;
        },
      });
    },

    // archiveQuiz archives the selected quiz (or, with false, brings it
    // back as a draft).
    archiveQuiz(archived) {
      var self = this;
      invigil.records.archive("studio", "quiz", self.editData.name, archived !== false).then(function (done) {
        if (!done) return;
        self.leaveQuiz();
        self.loadQuizzes();
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    deleteQuiz() {
      var self = this;
      invigil.records.remove("studio", "quiz", self.editData.name).then(function (done) {
        if (!done) return;
        self.leaveQuiz();
        self.loadQuizzes();
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    duplicateQuiz() {
      var self = this;
      invigil.call({
        method: "quizstudio.duplicate_quiz",
        args: { name: self.editData.name },
        callback: function () {
          self.loadQuizzes();
          invigil.show_alert({ message: "Quiz duplicated", indicator: "green" });
        },
      });
    },

    shareUrl() {
      return window.location.origin + "/quiz/" + (this.editData.short_uuid || "");
    },

    copyShareLink() {
      navigator.clipboard.writeText(this.shareUrl());
      invigil.show_alert({ message: "Link copied!", indicator: "green" });
    },

    togglePublish() {
      var newStatus =
        this.editData.status === "Published" ? "Draft" : "Published";
      if (newStatus === "Published" && (!this.editData.questions || this.editData.questions.length === 0)) {
        invigil.show_alert({ message: "Cannot publish a quiz with no questions", indicator: "orange" }, 5);
        return;
      }
      this.editData.status = newStatus;
      this.saveQuiz();
    },

    hostQuiz() {
      window.open(
        "/quiz/" + this.editData.short_uuid + "/host",
        "_blank"
      );
    },

    // --- Question management ---

    addQuestion() {
      this.editData.questions.push({
        question: "",
        question_image: "",
        option_1: "",
        option_2: "",
        option_3: "",
        option_4: "",
        is_correct_1: true,
        is_correct_2: false,
        is_correct_3: false,
        is_correct_4: false,
      });
      this.editingQuestionIdx = this.editData.questions.length - 1;
    },

    editQuestion(idx) {
      this.editingQuestionIdx =
        this.editingQuestionIdx === idx ? -1 : idx;
    },

    removeQuestion(idx) {
      this.editData.questions.splice(idx, 1);
      if (this.editingQuestionIdx === idx) this.editingQuestionIdx = -1;
    },

    setCorrectOption(qIdx, optNum) {
      for (var i = 1; i <= 4; i++) {
        this.editData.questions[qIdx]["is_correct_" + i] =
          i === optNum;
      }
    },

    // --- AI generation ---

    openQuizGenerateModal() {
      this.$refs.quizGenerateModal.showModal();
    },

    generateFromModal() {
      var self = this;
      self.generateQuestions();
      var checkDone = setInterval(function () {
        if (!self.aiGenerating) {
          clearInterval(checkDone);
          self.$refs.quizGenerateModal.close();
        }
      }, 200);
    },

    importFromModal() {
      var self = this;
      this.importQuestions();
      this.$refs.quizGenerateModal.close();
    },

    addManualFromModal() {
      if (!this.manualQuestion.trim()) return;
      this.editData.questions.push({
        question: this.manualQuestion,
        question_image: "",
        option_1: this.manualOptions[0],
        option_2: this.manualOptions[1],
        option_3: this.manualOptions[2],
        option_4: this.manualOptions[3],
        is_correct_1: this.manualCorrect === 1,
        is_correct_2: this.manualCorrect === 2,
        is_correct_3: this.manualCorrect === 3,
        is_correct_4: this.manualCorrect === 4,
      });
      this.manualQuestion = "";
      this.manualOptions = ["", "", "", ""];
      this.manualCorrect = 1;
      this.$refs.quizGenerateModal.close();
    },

    generateQuestions() {
      var self = this;
      self.aiGenerating = true;
      invigil.call({
        method:
          "quizstudio.generate_quiz_questions",
        args: {
          topic: self.aiTopic,
          count: self.aiCount,
          tone: self.aiTone,
        },
        callback: function (r) {
          self.aiGenerating = false;
          var newQs = (r.message && r.message.questions) || [];
          self.editData.questions.push.apply(
            self.editData.questions,
            newQs
          );
          invigil.show_alert({
            message: newQs.length + " questions generated",
            indicator: "green",
          });
        },
        error: function () {
          self.aiGenerating = false;
        },
      });
    },

    // --- Import from question bank ---

    loadCategories() {
      var self = this;
      invigil.call({
        method:
          "quizstudio.get_question_categories",
        callback: function (r) {
          self.importCategories =
            (r.message && r.message.categories) || [];
        },
      });
    },

    importQuestions() {
      var self = this;
      invigil.call({
        method:
          "quizstudio.import_from_question_bank",
        args: {
          category: self.importCategory,
          count: self.importCount,
        },
        callback: function (r) {
          var newQs = (r.message && r.message.questions) || [];
          self.editData.questions.push.apply(
            self.editData.questions,
            newQs
          );
          invigil.show_alert({
            message: newQs.length + " questions imported",
            indicator: "green",
          });
        },
      });
    },

    // --- Submissions ---

    loadSubmissions() {
      if (!this.editData || !this.editData.name) return;
      var self = this;
      invigil.call({
        method:
          "quizstudio.get_quiz_submissions",
        args: { quiz_name: self.editData.name },
        callback: function (r) {
          self.submissions =
            (r.message && r.message.submissions) || [];
        },
      });
    },

    loadAnalytics() {
      if (!this.editData || !this.editData.name) return;
      var self = this;
      self.analyticsLoading = true;
      invigil.call({
        method: "quizstudio.get_quiz_analytics",
        args: { quiz_name: self.editData.name },
        callback: function (r) {
          self.analyticsLoading = false;
          self.analytics = r.message || null;
        },
        error: function () {
          self.analyticsLoading = false;
        },
      });
    },

    switchSubmissionTab(tab) {
      this.submissionTab = tab;
      if (tab === "analytics" && !this.analytics) {
        this.loadAnalytics();
      }
    },
  };
}

window.quizStudioApp = quizStudioApp;
