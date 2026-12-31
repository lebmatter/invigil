function examStudioApp() {
  // Exam teams the user can file an exam or a category under. An admin may
  // also choose none; what a manager creates goes to a team of theirs.
  var teams = window.examStudioData?.teams || [];
  var isAdmin = !!window.examStudioData?.isAdmin;
  var defaultTeam = isAdmin ? "" : (teams[0] || "");

  return {
    ...window.examPaper,
    allTeams: teams,
    isAdmin: isAdmin,
    newCategoryTeam: defaultTeam,
    section: window.examStudioData?.section || "exams",
    currentPartner: window.examStudioData?.currentPartner || "",
    partnerName: window.examStudioData?.partnerName || "",
    aiConfigured: window.examStudioData?.aiConfigured || false,
    allCategories: window.examStudioData?.categories || [],
    categories: window.examStudioData?.categories || [],
    // Every category the user may draw from, for the exam dialog's picker.
    // The two above are only the first page of the Questions list.
    examCategories: window.examStudioData?.examCategories || window.examStudioData?.categories || [],

    category: "",
    count: 5,
    mark: 1,
    difficulty: "Medium",
    questionType: "Choices",
    prompt: "",

    showNewCategory: false,
    newCategoryName: "",

    uploadedFile: null,
    fileContent: "",
    fileError: "",
    fileDragOver: false,

    generating: false,
    regenerating: false,
    updating: false,
    generatingHelpText: false,
    helpTextSize: "medium",
    generatingImage: null,
    imageStyle: "realistic",
    imageStyles: [
      { key: "realistic", label: "Realistic" },
      { key: "cartoon", label: "Cartoon" },
      { key: "exampro_slider", label: "ExamPro Slider" },
    ],
    generatedQuestions: [],
    selectedIndex: null,
    editSource: "generated",
    modalTab: "question",

    approvedQuestions: [],
    saving: false,
    loadingExisting: false,

    categorySearchQuery: "",
    // The Questions section's Archived view: the archived categories.
    showArchivedCats: false,
    archivedCats: [],

    _cacheTimer: null,

    // --- Exams tab state ---
    optionImageIndex: 0,
    examDropdownOpen: null,
    menuStyle: {},
    scheduleDropdownOpen: null,
    exams: window.examStudioData?.exams || [],
    selectedExam: null,
    schedules: [],
    selectedSchedule: null,
    candidates: [],
    // The Questions dialog of an exam whose partner manages its questions.
    pool: { exam: null, questions: [], total: 0, loading: false, category: "", options: [], question: "", placeholder: "Select a question…", busy: false },
    batches: window.examStudioData?.batches || [],
    allCertificateTemplates: window.examStudioData?.certificateTemplates || [],
    allPartners: window.examStudioData?.partners || [],

    loadingSchedules: false,
    loadingCandidates: false,
    savingExam: false,
    savingSchedule: false,
    addingCandidates: false,

    examModalMode: "create",
    examModalTab: "details",
    // The Certificate tab's preview: the chosen template drawn with this
    // exam's own values (staff only, as are the templates).
    examCertPreview: { image: "", error: "", loading: false },
    examCertSources: null,
    examCertTimer: null,
    examCertRun: 0,
    examForm: {
      name: "",
      title: "",
      exam_mode: "Exam",
      duration: 60,
      pass_percentage: 50,
      question_type: "Choices",
      description: "",
      instructions: "",
      randomize_questions: false,
      select_questions: [],
      enable_certification: false,
      expiry: 0,
      certificate_template: "",
      partner: "",
      team: defaultTeam,
      partner_manages_questions: false,
      is_public: false,
      enable_payment: false,
      price: 0,
      enable_video_proctoring: false,
      enable_screen_recording: false,
      require_seb: false,
      allow_answer_review: false,
      enable_chat: false,
      enable_calculator: false,
      max_warning_count: 3,
      image: "",
      show_result: "After Schedule Completion",
      show_result_after_date: "",
      evaluation_ends_in_days: 3,
      disable_copy_paste: true,
      leaderboard: "No Leaderboard",
      leaderboard_rows: 10,
      ...examRules(),
    },

    scheduleForm: {
      schedule_name: "",
      start_date_time: "",
      schedule_type: "Fixed",
      schedule_expire_in_days: 7,
      badge: "",
      answer_review: "Exam Setting",
    },

    candidateAddMode: "search",
    candidateEmails: "",
    candidateSearchQuery: "",
    candidateSearchResults: [],
    selectedUsers: [],
    candidateBatch: "",

    examSearchQuery: "",
    scheduleModalMode: "create",
    conflictingSchedules: [],
    loadingConflicts: false,
    conflictsChecked: false,

    ongoingSchedules: [],

    init() {
      // /studio/questions?category=<name> opens that category (the admin
      // page's "Open in the Studio"), over the one the draft had.
      const pick = new URLSearchParams(location.search).get("category");
      this.restoreState().then(() => {
        if (!pick || this.section !== "questions") return;
        history.replaceState(null, "", "/studio/questions");
        this.selectCategory({ name: pick });
      });
      this.loadOngoingSchedules();
      this.loadArchivedCategories();
      this.show(this.section, true);
      // /studio/exams?new=1 opens the New exam dialog.
      if (new URLSearchParams(location.search).get("new") === "1" && this.section === "exams") {
        history.replaceState(null, "", "/studio/exams");
        this.$nextTick(() => this.openExamModal("create"));
      }
    },

    // examCertData is the data.json of a certificate of the exam being
    // edited, as far as the form tells: the rest is the sample's. The
    // partner's name and logo are put in by the server.
    examCertData() {
      const f = this.examForm;
      const data = {
        exam_title: (f.title || "").trim() || "Untitled exam",
        exam_duration: (f.duration || 0) + " minutes",
        pass_percentage: String(f.pass_percentage == null ? "" : f.pass_percentage),
      };
      const years = parseInt(f.expiry, 10) || 0;
      if (years > 0) {
        const d = new Date();
        d.setFullYear(d.getFullYear() + years);
        data.expiry_date = d.toLocaleDateString("en-GB", { day: "2-digit", month: "short", year: "numeric" });
      } else {
        data.expiry_date = "";
      }
      return data;
    },

    // watchExamCertPreview is run by the Certificate tab whenever what it
    // reads changes; it draws the preview again a moment later.
    watchExamCertPreview() {
      const on = this.examModalTab === "certificate" && this.examForm.enable_certification;
      const name = this.examForm.certificate_template;
      const data = this.examCertData();
      const partner = this.examForm.partner || "";
      clearTimeout(this.examCertTimer);
      if (!on || !name || !this.allCertificateTemplates.length) return;
      this.examCertTimer = setTimeout(() => this.drawExamCertPreview(name, data, partner), 400);
    },

    async drawExamCertPreview(name, data, partner) {
      const run = ++this.examCertRun;
      this.examCertPreview = { image: this.examCertPreview.image, error: "", loading: true };
      const call = (method, args) => apiCall({ method: "studio." + method, args: args || {} }).then((r) => r.message);
      try {
        if (!this.examCertSources) {
          const list = await call("get_certificate_templates");
          this.examCertSources = {};
          (list || []).forEach((t) => { this.examCertSources[t.name] = t.template; });
        }
        const source = this.examCertSources[name];
        if (source == null) throw new Error("This template is not there any more.");
        const r = await call("preview_certificate_template", { template: source, data, partner });
        if (run !== this.examCertRun) return;
        const errors = r.errors || [];
        this.examCertPreview = {
          image: r.image || "",
          error: errors.length ? "The template does not compile: " + errors[0].message : "",
          loading: false,
        };
      } catch (err) {
        if (run !== this.examCertRun) return;
        this.examCertPreview = { image: "", error: err.message, loading: false };
      }
    },

    // show opens one of the studio's sections (the tabs under its title).
    show(section, initial) {
      this.section = section;
      Alpine.store("nav").section = section;
      if (!initial) history.replaceState(null, "", "/studio/" + section);
    },


    loadOngoingSchedules() {
      invigil.call({
        method: "studio.get_ongoing_schedules",
        callback: (r) => {
          this.ongoingSchedules = r.message || [];
        },
      });
    },

    execFormat(command) {
      document.execCommand(command, false, null);
    },

    persistState() {
      clearTimeout(this._cacheTimer);
      this._cacheTimer = setTimeout(() => {
        invigil.call({
          method: "studio.set_cached_state",
          args: {
            state: JSON.stringify({
              generatedQuestions: this.generatedQuestions,
              approvedQuestions: this.approvedQuestions,
              category: this.category,
              count: this.count,
              mark: this.mark,
              difficulty: this.difficulty,
              questionType: this.questionType,
              prompt: this.prompt,
            }),
          },
          async: true,
        });
      }, 500);
    },

    async restoreState() {
      try {
        const r = await invigil.call({
          method: "studio.get_cached_state",
        });
        if (r.message && Object.keys(r.message).length > 0) {
          var s = r.message;
          if (s.generatedQuestions) this.generatedQuestions = s.generatedQuestions;
          if (s.approvedQuestions) this.approvedQuestions = s.approvedQuestions;
          if (s.category) this.category = s.category;
          if (s.count) this.count = s.count;
          if (s.mark) this.mark = s.mark;
          if (s.difficulty) this.difficulty = s.difficulty;
          if (s.questionType) this.questionType = s.questionType;
          if (s.prompt) this.prompt = s.prompt;
        }
      } catch (e) {
        // ignore cache restore errors
      }
    },

    selectCategory(cat) {
      this.category = cat.name;
      this.onCategoryChange();
    },

    // The selected category, as listed.
    currentCategory() {
      var self = this;
      return this.allCategories.concat(this.categories).find(function (c) { return c.name === self.category; }) || null;
    },

    // A category another team shares can be read and used, not changed.
    categoryReadOnly() {
      var cat = this.currentCategory();
      return !!cat && cat.access === "view";
    },

    // Whether this exam is only shared for its results.
    resultsOnly(exam) {
      return !!exam && exam.access === "view";
    },

    // Teams to offer for a row that is in team now: an admin's and a
    // manager's own, plus the current one.
    teamChoices(current) {
      var list = this.allTeams.slice();
      if (current && list.indexOf(current) < 0) list.push(current);
      return list;
    },

    async moveCategory(team) {
      var cat = this.currentCategory();
      if (!cat || (cat.team || "") === team) return;
      try {
        const r = await invigil.call({ method: "studio.set_category_team", args: { name: cat.name, team: team } });
        if (r.message) {
          var moved = r.message.team || "";
          this.allCategories.concat(this.categories).forEach(function (c) {
            if (c.name === cat.name) c.team = moved;
          });
          invigil.show_alert({ message: moved ? "Category moved to " + moved : "Category taken out of its team", indicator: "green" });
        }
      } catch (e) {
        // error shown by invigil
      }
    },

    async searchCategories() {
      var q = (this.categorySearchQuery || "").trim();
      if (this.showArchivedCats) {
        var low = q.toLowerCase();
        this.categories = this.archivedCats.filter(function (c) { return !low || c.name.toLowerCase().includes(low); });
        return;
      }
      if (!q) {
        this.categories = this.allCategories;
        return;
      }
      try {
        const r = await invigil.call({
          method: "studio.search_categories",
          args: { query: q },
        });
        this.categories = r.message || [];
      } catch (e) {
        this.categories = [];
      }
    },

    // ---- archive and delete: categories and questions -----------------------

    async loadArchivedCategories() {
      try {
        const r = await invigil.call({ method: "studio.get_archived_categories", silent: true });
        this.archivedCats = r.message || [];
      } catch (e) {
        this.archivedCats = [];
      }
      if (this.showArchivedCats) this.searchCategories();
    },

    // toggleArchivedCats shows the archived categories, or the others again.
    toggleArchivedCats() {
      this.showArchivedCats = !this.showArchivedCats;
      this.categorySearchQuery = "";
      this.categories = this.showArchivedCats ? this.archivedCats : this.allCategories;
      if (this.category && !this.categories.some((c) => c.name === this.category)) {
        this.category = "";
        this.onCategoryChange();
      }
    },

    // moveArchived files a category with the live ones or the archived ones.
    moveArchived(cat, archived) {
      var drop = function (list) { return list.filter(function (c) { return c.name !== cat.name; }); };
      this.allCategories = drop(this.allCategories);
      this.examCategories = drop(this.examCategories);
      this.archivedCats = drop(this.archivedCats);
      if (archived === true) this.archivedCats = [Object.assign({}, cat, { archived: true })].concat(this.archivedCats);
      if (archived === false) {
        var back = Object.assign({}, cat, { archived: false });
        this.allCategories = [back].concat(this.allCategories);
        this.examCategories = [back].concat(this.examCategories);
      }
      this.categories = this.showArchivedCats ? this.archivedCats : this.allCategories;
      if (this.category === cat.name && !this.categories.some((c) => c.name === cat.name)) {
        this.category = "";
        this.onCategoryChange();
      } else if (this.category === cat.name) {
        this.onCategoryChange();
      }
    },

    async archiveCategory(cat, archived) {
      try {
        if (!(await invigil.records.archive("studio", "category", cat.name, archived))) return;
      } catch (e) {
        return invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      }
      this.moveArchived(cat, archived);
    },

    async deleteCategory(cat) {
      var done;
      try {
        done = await invigil.records.remove("studio", "category", cat.name);
      } catch (e) {
        return invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      }
      if (done === "deleted") this.moveArchived(cat, null);
      if (done === "archived") this.moveArchived(cat, true);
    },

    async archiveQuestion(q, archived) {
      try {
        if (!(await invigil.records.archive("studio", "question", q.name, archived))) return;
      } catch (e) {
        return invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      }
      q.archived = archived || !!q.archived_via;
      this.persistState();
    },

    // deleteQuestion deletes a saved question, or archives it instead.
    async deleteQuestion(q) {
      var done;
      try {
        done = await invigil.records.remove("studio", "question", q.name);
      } catch (e) {
        return invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      }
      if (done === "archived") q.archived = true;
      if (done === "deleted") {
        var at = this.approvedQuestions.findIndex(function (x) { return x.name === q.name; });
        if (at >= 0) this.approvedQuestions.splice(at, 1);
        this.setQuestionCount(q.category || this.category, -1);
      }
      this.persistState();
      return done;
    },

    clearCategorySearch() {
      this.categorySearchQuery = "";
      this.categories = this.showArchivedCats ? this.archivedCats : this.allCategories;
    },

    openGenerateModal() {
      this.$refs.generateQuestionsModal.showModal();
    },

    async generateFromModal() {
      await this.generateQuestions();
      this.$refs.generateQuestionsModal.close();
    },

    async onCategoryChange() {
      if (!this.category) {
        this.approvedQuestions = [];
        this.persistState();
        return;
      }
      this.loadingExisting = true;
      try {
        const r = await invigil.call({
          method: "studio.get_category_questions",
          args: { category: this.category },
        });
        if (r.message && r.message.questions) {
          this.approvedQuestions = r.message.questions;
          this.persistState();
        }
      } catch (e) {
        // error shown by invigil
      }
      this.loadingExisting = false;
    },

    // stripHtml is the text of html. It parses into an inert document: a
    // detached div would still load an <img> and run its onerror.
    stripHtml(html) {
      if (!html) return "";
      return new DOMParser().parseFromString(html, "text/html").body.textContent || "";
    },

    currentQ() {
      if (this.selectedIndex === null) return null;
      if (this.editSource === "approved") return this.approvedQuestions[this.selectedIndex];
      return this.generatedQuestions[this.selectedIndex];
    },

    ensureHelpFields(q) {
      if (!q) return;
      if (q.help_show === undefined) q.help_show = "Do not show";
      if (q.help_type === undefined) q.help_type = "Text";
      if (q.help_text === undefined) q.help_text = "";
      if (q.help_link === undefined) q.help_link = "";
      if (q.help_quiz === undefined) q.help_quiz = [];
    },

    ensureImageFields(q) {
      if (!q) return;
      if (q.description_image === undefined) q.description_image = "";
      if (q.helper_text_image === undefined) q.helper_text_image = "";
      if (q.type === "Choices" && q.options) {
        q.options.forEach(function(opt) {
          if (opt.image === undefined) opt.image = "";
        });
      }
    },

    openModal(index, source) {
      this.selectedIndex = index;
      this.editSource = source;
      this.modalTab = "question";
      this.ensureHelpFields(this.currentQ());
      this.ensureImageFields(this.currentQ());
      this.$refs.questionEditorModal.showModal();
      this.$nextTick(() => {
        this.syncEditorsToData();
      });
    },

    syncEditorsToData() {
      var q = this.currentQ();
      if (!q) return;
      if (this.$refs.questionEditor) {
        this.$refs.questionEditor.innerHTML = q.question || "";
      }
      if (this.$refs.helpTextEditor) {
        this.$refs.helpTextEditor.innerHTML = q.help_text || "";
      }
      if (this.$refs.explanationEditor) {
        this.$refs.explanationEditor.innerHTML = q.explanation || "";
      }
    },

    closeModal() {
      this.$refs.questionEditorModal.close();
    },

    addHelpQuiz() {
      var q = this.currentQ();
      if (!q) return;
      if (!q.help_quiz) q.help_quiz = [];
      if (q.help_quiz.length >= 3) return;
      q.help_quiz.push({
        quiz_question: "",
        choice_1: "",
        choice_2: "",
        choice_3: "",
        correct_choice: "1",
      });
    },

    removeHelpQuiz(index) {
      var q = this.currentQ();
      if (q && q.help_quiz) {
        q.help_quiz.splice(index, 1);
      }
    },

    async generateHelpText() {
      var q = this.currentQ();
      if (!q || !q.question) return;
      this.generatingHelpText = true;

      try {
        var args = {
          question: q.question,
          question_type: q.type || "Choices",
          category: q.category || this.category,
          text_size: this.helpTextSize,
        };
        if (q.type === "Choices" && q.options) {
          args.options = JSON.stringify(q.options);
        } else if (q.type === "User Input" && q.possible_answers) {
          args.possible_answers = JSON.stringify(q.possible_answers);
        }

        const r = await invigil.call({
          method: "studio.generate_help_text",
          args: args,
        });

        if (r.message && r.message.help_text) {
          q.help_text = r.message.help_text;
          if (q.help_show === "Do not show") {
            q.help_show = "Before question";
          }
          this.$nextTick(() => {
            if (this.$refs.helpTextEditor) {
              this.$refs.helpTextEditor.innerHTML = q.help_text;
            }
          });
          this.persistState();
          invigil.show_alert({ message: "Help text generated", indicator: "green" });
        }
      } catch (e) {
        // error shown by invigil
      }

      this.generatingHelpText = false;
    },

    // --- Image generation & upload ---

    async generateAllImages() {
      var q = this.currentQ();
      if (!q || !q.question || this.generatingImage) return;

      var jobs = [];
      if (!q.description_image) {
        jobs.push({ fieldKey: "description_image", prompt: q.question });
      }
      if (q.type === "Choices" && q.options) {
        for (var i = 0; i < q.options.length; i++) {
          if (!q.options[i].image && q.options[i].text) {
            jobs.push({ fieldKey: "option_" + (i + 1) + "_image", prompt: q.options[i].text });
          }
        }
      }
      if (!q.helper_text_image) {
        jobs.push({ fieldKey: "helper_text_image", prompt: q.question });
      }

      if (jobs.length === 0) {
        invigil.show_alert({ message: "All images already set", indicator: "blue" });
        return;
      }

      for (var j = 0; j < jobs.length; j++) {
        await this.generateImage(jobs[j].fieldKey, jobs[j].prompt);
      }
      invigil.show_alert({ message: "All images generated", indicator: "green" });
    },

    async uploadImage(event, fieldKey) {
      var file = event.target.files[0];
      if (!file) return;

      var formData = new FormData();
      formData.append("file", file);
      formData.append("is_private", "0");
      formData.append("folder", "Home");

      try {
        const r = await fetch("/api/upload", {
          method: "POST",
          body: formData,
          headers: { "X-CSRF-Token": invigil.csrf_token },
        });
        const data = await r.json();
        if (data.message && data.message.file_url) {
          this.currentQ()[fieldKey] = data.message.file_url;
          this.persistState();
          invigil.show_alert({ message: "Image uploaded", indicator: "green" });
        }
      } catch (e) {
        invigil.show_alert({ message: "Upload failed", indicator: "red" });
      }
      event.target.value = "";
    },

    // The options share one hidden file input (x-ref="optionImageInput").
    triggerOptionImageUpload(optionIndex) {
      this.optionImageIndex = optionIndex;
      this.$refs.optionImageInput.click();
    },

    uploadOptionImage(event) {
      var self = this;
      var optionIndex = this.optionImageIndex;
      var file = event.target.files[0];
      event.target.value = "";
      if (!file) return;

      var formData = new FormData();
      formData.append("file", file);
      formData.append("is_private", "0");
      formData.append("folder", "Home");

      fetch("/api/upload", {
        method: "POST",
        body: formData,
        headers: { "X-CSRF-Token": invigil.csrf_token },
      })
        .then(function(r) { return r.json(); })
        .then(function(data) {
          if (data.message && data.message.file_url) {
            self.currentQ().options[optionIndex].image = data.message.file_url;
            self.persistState();
            invigil.show_alert({ message: "Image uploaded", indicator: "green" });
          }
        })
        .catch(function() {
          invigil.show_alert({ message: "Upload failed", indicator: "red" });
        });
    },

    async generateImage(fieldKey, textPrompt) {
      if (!textPrompt || this.generatingImage) return;
      this.generatingImage = fieldKey;

      try {
        const r = await invigil.call({
          method: "studio.generate_image",
          args: {
            prompt: this.stripHtml(textPrompt),
            style: this.imageStyle,
            field_context: fieldKey,
          },
        });

        if (r.message && r.message.file_url) {
          if (fieldKey.startsWith("option_") && fieldKey.endsWith("_image")) {
            var idx = parseInt(fieldKey.split("_")[1]) - 1;
            this.currentQ().options[idx].image = r.message.file_url;
          } else {
            this.currentQ()[fieldKey] = r.message.file_url;
          }
          this.persistState();
          invigil.show_alert({ message: "Image generated", indicator: "green" });
        }
      } catch (e) {
        // error shown by invigil
      }

      this.generatingImage = null;
    },

    // --- File upload ---

    handleFileSelect(event) {
      var file = event.target.files[0];
      if (file) this.processFile(file);
    },

    handleFileDrop(event) {
      this.fileDragOver = false;
      var file = event.dataTransfer.files[0];
      if (file) this.processFile(file);
    },

    processFile(file) {
      this.fileError = "";
      var validTypes = ["text/plain", "text/csv", "application/vnd.ms-excel"];
      var validExts = [".txt", ".csv"];
      var ext = file.name.substring(file.name.lastIndexOf(".")).toLowerCase();

      if (!validTypes.includes(file.type) && !validExts.includes(ext)) {
        this.fileError = "Only .txt and .csv files are supported.";
        return;
      }

      if (file.size > 2 * 1024 * 1024) {
        this.fileError = "File must be under 2 MB.";
        return;
      }

      var self = this;
      var reader = new FileReader();
      reader.onload = function(e) {
        self.fileContent = e.target.result;
        self.uploadedFile = { name: file.name, size: file.size };
      };
      reader.onerror = function() {
        self.fileError = "Failed to read file.";
      };
      reader.readAsText(file);
    },

    removeFile() {
      this.uploadedFile = null;
      this.fileContent = "";
      this.fileError = "";
      if (this.$refs.fileInput) this.$refs.fileInput.value = "";
    },

    formatFileSize(bytes) {
      if (bytes < 1024) return bytes + " B";
      if (bytes < 1024 * 1024) return (bytes / 1024).toFixed(1) + " KB";
      return (bytes / (1024 * 1024)).toFixed(1) + " MB";
    },

    // --- Generate ---

    async generateQuestions() {
      if (!this.category || (!this.prompt.trim() && !this.fileContent)) return;
      this.generating = true;
      this.generatedQuestions = [];
      this.selectedIndex = null;

      try {
        var args = {
          category: this.category,
          count: this.count,
          difficulty: this.difficulty,
          question_type: this.questionType,
          prompt: this.prompt,
          mark: this.mark,
        };
        if (this.fileContent) {
          args.file_content = this.fileContent;
        }

        const r = await invigil.call({
          method: "studio.generate_questions",
          args: args,
        });

        if (r.message && r.message.questions) {
          this.generatedQuestions = r.message.questions;
          this.persistState();
        }
      } catch (e) {
        // invigil.call already shows the error via msgprint
      }

      this.generating = false;
    },

    // --- Modal actions for generated questions ---

    insertFromModal() {
      var idx = this.selectedIndex;
      var q = this.generatedQuestions.splice(idx, 1)[0];
      this.approvedQuestions.push(q);
      this.persistState();
      this.closeModal();
    },

    async regenerateFromModal() {
      this.regenerating = true;
      var idx = this.selectedIndex;
      var original = this.generatedQuestions[idx];

      try {
        const r = await invigil.call({
          method: "studio.generate_questions",
          args: {
            category: original.category || this.category,
            count: 1,
            difficulty: original.difficulty || this.difficulty,
            question_type: original.type || this.questionType,
            prompt: this.prompt,
            mark: original.mark || this.mark,
          },
        });

        if (r.message && r.message.questions && r.message.questions.length > 0) {
          this.generatedQuestions.splice(idx, 1, r.message.questions[0]);
          this.ensureHelpFields(this.generatedQuestions[idx]);
          this.ensureImageFields(this.generatedQuestions[idx]);
          this.persistState();
          // The question box is a contenteditable filled by hand.
          this.$nextTick(() => this.syncEditorsToData());
        }
      } catch (e) {
        // error shown by invigil
      }

      this.regenerating = false;
    },

    insertAll() {
      this.approvedQuestions.push(...this.generatedQuestions);
      this.generatedQuestions = [];
      this.persistState();
    },

    // --- Modal actions for approved questions ---

    async updateQuestion() {
      var q = this.currentQ();
      if (!q) return;

      if (q._existing && q.name) {
        this.updating = true;
        try {
          await invigil.call({
            method: "studio.update_question",
            args: { name: q.name, data: JSON.stringify(q) },
          });
          invigil.show_alert({ message: "Question updated", indicator: "green" });
        } catch (e) {
          // error shown by invigil
        }
        this.updating = false;
      } else {
        this.persistState();
        invigil.show_alert({ message: "Changes saved locally", indicator: "blue" });
      }
    },

    removeFromModal() {
      var self = this;
      var idx = this.selectedIndex;
      var q = this.approvedQuestions[idx];
      if (!q) return;
      if (!(q._existing && q.name)) {
        // A draft lives only in this page.
        this.approvedQuestions.splice(idx, 1);
        this.persistState();
        this.closeModal();
        return;
      }
      self.deleteQuestion(q).then(function (done) {
        if (done) self.closeModal();
      });
    },

    // Keeps a category's "N questions" line in step with a save or delete.
    setQuestionCount(category, change) {
      this.allCategories.concat(this.categories, this.examCategories).filter(function (c, i, all) {
        return c.name === category && all.indexOf(c) === i;
      }).forEach(function (c) {
        c.question_count = Math.max(0, (c.question_count || 0) + change);
      });
    },

    removeApproved(index) {
      this.approvedQuestions.splice(index, 1);
      this.persistState();
    },

    // --- Category ---

    async createCategory() {
      var name = this.newCategoryName.trim();
      if (!name) return;

      try {
        const r = await invigil.call({
          method: "studio.create_category",
          args: { title: name, team: this.newCategoryTeam },
        });

        if (r.message) {
          var newCat = {
            name: r.message.name,
            title: r.message.title,
            question_count: 0,
            team: r.message.team || "",
            access: "manage",
          };
          // `categories` is `allCategories` itself unless a search is showing.
          this.allCategories.unshift(newCat);
          if (!this.categories.some(function (c) { return c.name === newCat.name; })) {
            this.categories.unshift(newCat);
          }
          this.examCategories.unshift(Object.assign({}, newCat));
          this.category = r.message.name;
          this.newCategoryName = "";
          this.showNewCategory = false;
          this.approvedQuestions = [];
          this.persistState();
          invigil.show_alert({ message: "Category created", indicator: "green" });
        }
      } catch (e) {
        // error shown by invigil
      }
    },

    openNewQuestionModal() {
      if (!this.category) return;
      var blank = {
        question: "",
        type: "Choices",
        category: this.category,
        mark: 1,
        difficulty: "Medium",
        options: [
          { text: "", is_correct: false, explanation: "", image: "" },
          { text: "", is_correct: false, explanation: "", image: "" },
          { text: "", is_correct: false, explanation: "", image: "" },
          { text: "", is_correct: false, explanation: "", image: "" },
        ],
        possible_answers: [""],
        help_show: "Do not show",
        help_type: "Text",
        help_text: "",
        help_link: "",
        help_quiz: [],
        description_image: "",
        helper_text_image: "",
        _existing: false,
      };
      this.approvedQuestions.unshift(blank);
      this.openModal(0, "approved");
    },

    openNewCategoryModal() {
      this.newCategoryName = "";
      this.$refs.newCategoryModal.showModal();
    },

    async createCategoryFromModal() {
      await this.createCategory();
      this.$refs.newCategoryModal.close();
    },

    // --- Save all ---

    async saveAll() {
      var newQuestions = this.approvedQuestions.filter(function(q) { return !q._existing; });
      if (newQuestions.length === 0) {
        invigil.show_alert({ message: "No new questions to save", indicator: "orange" });
        return;
      }
      this.saving = true;

      try {
        const r = await invigil.call({
          method: "studio.save_questions",
          args: {
            questions: JSON.stringify(newQuestions),
          },
        });

        if (r.message) {
          var msg = r.message;
          invigil.show_alert({
            message: msg.created + " question(s) saved successfully" +
              (msg.failed.length > 0
                ? ". " + msg.failed.length + " failed."
                : ""),
            indicator: msg.failed.length > 0 ? "orange" : "green",
          });

          if (msg.created > 0) {
            // Every draft on the page belongs to the selected category.
            this.setQuestionCount(this.category, msg.created);
            this.onCategoryChange();
          }
        }
      } catch (e) {
        // error shown by invigil
      }

      this.saving = false;
    },

    // =============================================
    // Exams Tab Methods
    // =============================================

    formatDateTime(dt) {
      if (!dt) return "";
      var d = new Date(dt);
      return d.toLocaleDateString("en-IN", {
        day: "numeric", month: "short", year: "numeric",
        hour: "2-digit", minute: "2-digit",
      });
    },

    async selectExam(exam) {
      this.selectedExam = exam;
      this.selectedSchedule = null;
      this.candidates = [];
      this.schedules = [];
      await this.loadSchedules(exam.name);
    },

    async loadSchedules(examName) {
      this.loadingSchedules = true;
      try {
        const r = await invigil.call({
          method: "studio.get_exam_schedules",
          args: { exam: examName },
        });
        this.schedules = r.message || [];
      } catch (e) {
        this.schedules = [];
      }
      this.loadingSchedules = false;
    },

    async selectSchedule(sch) {
      this.selectedSchedule = sch;
      this.candidates = [];
      await this.loadCandidates(sch.name);
    },

    async loadCandidates(scheduleName) {
      this.loadingCandidates = true;
      try {
        const r = await invigil.call({
          method: "studio.get_schedule_candidates",
          args: { schedule: scheduleName },
        });
        this.candidates = r.message || [];
      } catch (e) {
        this.candidates = [];
      }
      this.loadingCandidates = false;
    },

    // --- Exam search ---

    async searchExams() {
      var q = (this.examSearchQuery || "").trim();
      if (!q) {
        this.exams = window.examStudioData?.exams || [];
        return;
      }
      try {
        const r = await invigil.call({
          method: "studio.search_exams",
          args: { query: q },
        });
        this.exams = r.message || [];
      } catch (e) {
        this.exams = [];
      }
    },

    clearExamSearch() {
      this.examSearchQuery = "";
      this.exams = window.examStudioData?.exams || [];
    },

    // --- Edit shortcuts ---

    // menuBelow places a row's menu (position: fixed) under its button,
    // aligned to the button's right edge.
    menuBelow(btn) {
      var rect = btn.getBoundingClientRect();
      return { top: (rect.bottom + 2) + "px", right: (window.innerWidth - rect.right) + "px", left: "auto" };
    },

    toggleExamDropdown(examName) {
      if (this.examDropdownOpen === examName) {
        this.examDropdownOpen = null;
        return;
      }
      this.examDropdownOpen = examName;
      this.menuStyle = this.menuBelow(this.$event.currentTarget);
    },

    toggleScheduleDropdown(scheduleName) {
      if (this.scheduleDropdownOpen === scheduleName) {
        this.scheduleDropdownOpen = null;
        return;
      }
      this.scheduleDropdownOpen = scheduleName;
      this.menuStyle = this.menuBelow(this.$event.currentTarget);
    },

    copyScheduleInviteLink(sch) {
      if (!sch.short_uuid) {
        invigil.show_alert({ message: "Invite link not available for this schedule.", indicator: "red" });
        return;
      }
      const link = window.location.origin + "/exam/invite/" + sch.short_uuid;
      navigator.clipboard.writeText(link).then(() => {
        invigil.show_alert({ message: "Invite link copied to clipboard.", indicator: "green" });
      }).catch(() => {
        invigil.show_alert({ message: "Could not copy link. Please copy manually: " + link, indicator: "orange" });
      });
    },

    // A certificate is a printable page; the browser's print dialog saves it as PDF.
    openCertificatePdf(certificateName) {
      window.open("/certificate/" + encodeURIComponent(certificateName), "_blank", "noopener");
    },

    sendScheduleCertificates(sch) {
      // The dialog shows its message as HTML, so the name is escaped.
      const name = invigil.utils.escape_html(sch.name);
      invigil.confirm(
        `Send certificates to all passing candidates for schedule <strong>${name}</strong>? This will create certificate records for eligible submissions.`,
        async () => {
          try {
            const r = await invigil.call({
              method: "studio.send_certificates",
              args: { schedule: sch.name },
            });
            const res = r.message || {};
            invigil.show_alert({
              message: `${res.issued || 0} certificate(s) issued, ${res.emailed || 0} emailed.`,
              indicator: "green",
            });
          } catch (e) {
            // error shown by invigil
          }
        }
      );
    },

    // The server sends the file as a download; the page stays where it is.
    exportScheduleResultsCsv(sch) {
      window.location.href = "/api/studio/export_results?schedule=" + encodeURIComponent(sch.name);
    },

    // --- Hand-picked questions ---

    async openExamQuestions(exam) {
      this.pool = { exam: exam, questions: [], total: 0, loading: true, category: "", options: [], question: "", placeholder: "Select a question…", busy: false };
      this.$refs.examQuestionsModal.showModal();
      await this.loadPool();
    },

    async loadPool() {
      var exam = this.pool.exam;
      this.pool.loading = true;
      try {
        const r = await invigil.call({ method: "studio.get_exam_questions", args: { exam: exam.name } });
        if (this.pool.exam !== exam) return;
        this.pool.questions = (r.message && r.message.questions) || [];
        this.pool.total = (r.message && r.message.total) || 0;
      } catch (e) {
        this.$refs.examQuestionsModal.close();
      }
      this.pool.loading = false;
    },

    async loadPoolOptions() {
      this.pool.question = "";
      this.pool.options = [];
      if (!this.pool.category) {
        this.pool.placeholder = "Select a question…";
        return;
      }
      this.pool.placeholder = "Loading…";
      try {
        const r = await invigil.call({
          method: "studio.get_exam_question_options",
          args: { exam: this.pool.exam.name, category: this.pool.category },
        });
        this.pool.options = r.message || [];
        this.pool.placeholder = this.pool.options.length ? "Select a question…" : "No questions to add";
      } catch (e) {
        this.pool.placeholder = "Select a question…";
      }
    },

    async addPoolQuestion() {
      if (!this.pool.question) return;
      this.pool.busy = true;
      try {
        await invigil.call({
          method: "studio.add_exam_question",
          args: { exam: this.pool.exam.name, question: this.pool.question },
        });
        invigil.show_alert({ message: "Question added.", indicator: "green" });
        await this.loadPool();
        await this.loadPoolOptions();
      } catch (e) {
        // error shown by invigil
      }
      this.pool.busy = false;
    },

    async removePoolQuestion(q) {
      if (!confirm("Remove this question from the exam?")) return;
      this.pool.busy = true;
      try {
        await invigil.call({
          method: "studio.remove_exam_question",
          args: { exam: this.pool.exam.name, question: q.exam_question },
        });
        invigil.show_alert({ message: "Question removed.", indicator: "orange" });
        await this.loadPool();
        if (this.pool.category) await this.loadPoolOptions();
      } catch (e) {
        // error shown by invigil
      }
      this.pool.busy = false;
    },

    async duplicateExam(exam) {
      try {
        const r = await invigil.call({
          method: "studio.duplicate_exam",
          args: { name: exam.name },
        });
        if (r.message) {
          this.exams.unshift(r.message);
          invigil.show_alert({ message: "Exam duplicated", indicator: "green" });
        }
      } catch (e) {
        // error shown by invigil
      }
    },

    async editExam(exam) {
      this.examModalMode = "edit";
      this.examModalTab = "details";
      this.examForm = {
        name: exam.name,
        title: exam.title || "",
        exam_mode: exam.exam_mode || "Exam",
        duration: exam.duration || 60,
        pass_percentage: exam.pass_percentage == null ? 50 : exam.pass_percentage,
        question_type: exam.question_type || "Choices",
        description: "",
        instructions: "",
        randomize_questions: false,
        question_subset: 0,
        select_questions: [],
        enable_certification: false,
        expiry: 0,
        certificate_template: "",
        partner: "",
        team: defaultTeam,
        partner_manages_questions: false,
        is_public: false,
        enable_payment: false,
        price: 0,
        enable_video_proctoring: false,
        enable_screen_recording: false,
        require_seb: false,
        allow_answer_review: false,
        enable_chat: false,
        enable_calculator: false,
        max_warning_count: 3,
        image: "",
        show_result: "After Schedule Completion",
        show_result_after_date: "",
        evaluation_ends_in_days: 3,
        disable_copy_paste: true,
        leaderboard: "No Leaderboard",
        leaderboard_rows: 10,
        ...examRules(),
      };
      this.$refs.examEditorModal.showModal();
      this.syncExamEditors();

      try {
        const r = await invigil.call({
          method: "studio.get_exam_detail",
          args: { name: exam.name },
        });
        if (r.message) {
          var detail = r.message;
          this.examForm.description = detail.description || "";
          this.examForm.instructions = detail.instructions || "";
          this.examForm.randomize_questions = detail.randomize_questions || false;
          this.examForm.question_subset = detail.question_subset || 0;
          this.examForm._pool = examPoolOf(detail);
          this.examForm.pass_percentage = detail.pass_percentage == null ? 50 : detail.pass_percentage;
          this.examForm.select_questions = (detail.select_questions || []).map(function(sq) {
            return {
              question_category: sq.question_category,
              no_of_questions: sq.no_of_questions,
              mark_per_question: sq.mark_per_question,
            };
          });
          this.examForm.enable_certification = detail.enable_certification || false;
          this.examForm.expiry = detail.expiry == null ? 1 : detail.expiry;
          this.examForm.certificate_template = detail.certificate_template || "";
          this.examForm.partner = detail.partner || "";
          this.examForm.team = detail.team || "";
          this.examForm.partner_manages_questions = detail.partner_manages_questions || false;
          this.examForm.is_public = detail.is_public || false;
          this.examForm.enable_payment = detail.enable_payment || false;
          this.examForm.price = detail.price || 0;
          this.examForm.enable_video_proctoring = detail.enable_video_proctoring || false;
          this.examForm.enable_screen_recording = detail.enable_screen_recording || false;
          this.examForm.require_seb = detail.require_seb || false;
          this.examForm.allow_answer_review = !!detail.allow_answer_review;
          this.examForm.enable_chat = detail.enable_chat || false;
          this.examForm.enable_calculator = detail.enable_calculator || false;
          this.examForm.max_warning_count = detail.max_warning_count !== undefined ? detail.max_warning_count : 3;
          this.examForm.image = detail.image || "";
          this.examForm.show_result = detail.show_result || "After Schedule Completion";
          this.examForm.show_result_after_date = (detail.show_result_after_date || "").substring(0, 16).replace(" ", "T");
          this.examForm.evaluation_ends_in_days = detail.evaluation_ends_in_days !== undefined ? detail.evaluation_ends_in_days : 3;
          this.examForm.disable_copy_paste = detail.disable_copy_paste !== false;
          this.examForm.leaderboard = detail.leaderboard || "No Leaderboard";
          this.examForm.leaderboard_rows = detail.leaderboard_rows || 10;
          Object.assign(this.examForm, examRules(detail));
        }
      } catch (e) {
        // keep modal open with basic data
      }
      this.syncExamEditors();
    },

    editSchedule(sch) {
      this.openScheduleModal("edit", sch);
    },

    // --- Exam modal ---

    syncExamEditors() {
      this.$nextTick(() => {
        if (this.$refs.examDescriptionEditor) {
          this.$refs.examDescriptionEditor.innerHTML = this.examForm.description || "";
        }
        if (this.$refs.examInstructionsEditor) {
          this.$refs.examInstructionsEditor.innerHTML = this.examForm.instructions || "";
        }
      });
    },

    openExamModal(mode, exam) {
      this.examModalMode = mode;
      this.examModalTab = "details";
      if (mode === "edit" && exam) {
        this.examForm = {
          name: exam.name,
          title: exam.title || "",
          exam_mode: exam.exam_mode || "Exam",
          duration: exam.duration || 60,
          pass_percentage: exam.pass_percentage == null ? 50 : exam.pass_percentage,
          question_type: exam.question_type || "Choices",
          description: exam.description || "",
          instructions: exam.instructions || "",
          randomize_questions: exam.randomize_questions || false,
          question_subset: exam.question_subset || 0,
          _pool: examPoolOf(exam),
          select_questions: (exam.select_questions || []).map(function(sq) {
            return {
              question_category: sq.question_category,
              no_of_questions: sq.no_of_questions,
              mark_per_question: sq.mark_per_question,
            };
          }),
          enable_certification: exam.enable_certification || false,
          expiry: (exam.expiry != null ? exam.expiry : 0),
          certificate_template: exam.certificate_template || "",
          partner: exam.partner || "",
          team: exam.team || "",
          partner_manages_questions: exam.partner_manages_questions || false,
          is_public: exam.is_public || false,
          enable_payment: exam.enable_payment || false,
          price: exam.price || 0,
          enable_video_proctoring: exam.enable_video_proctoring || false,
          enable_screen_recording: exam.enable_screen_recording || false,
          require_seb: exam.require_seb || false,
          allow_answer_review: !!exam.allow_answer_review,
          enable_chat: exam.enable_chat || false,
          enable_calculator: exam.enable_calculator || false,
          max_warning_count: exam.max_warning_count !== undefined ? exam.max_warning_count : 3,
          ...examRules(exam),
        };
      } else {
        this.examForm = {
          name: "",
          title: "",
          exam_mode: "Exam",
          duration: 60,
          pass_percentage: 50,
          question_type: "Choices",
          description: "",
          instructions: "",
          randomize_questions: false,
          question_subset: 0,
          select_questions: [],
          enable_certification: false,
          expiry: 0,
          certificate_template: "",
          partner: "",
          team: defaultTeam,
          partner_manages_questions: false,
          is_public: false,
          enable_payment: false,
          price: 0,
          enable_video_proctoring: false,
          enable_screen_recording: false,
          require_seb: false,
          allow_answer_review: false,
          enable_chat: false,
          enable_calculator: false,
          max_warning_count: 3,
          image: "",
          show_result: "After Schedule Completion",
          show_result_after_date: "",
          evaluation_ends_in_days: 3,
          disable_copy_paste: true,
          leaderboard: "No Leaderboard",
          leaderboard_rows: 10,
          ...examRules(),
        };
      }
      this.$refs.examEditorModal.showModal();
      this.syncExamEditors();
    },

    addExamCategory() {
      this.examForm.select_questions.push({
        question_category: "",
        no_of_questions: 1,
        mark_per_question: 1,
      });
    },

    async saveExam() {
      if (!this.examForm.title || !this.examForm.duration || !this.examForm.description) return;
      this.savingExam = true;

      try {
        var payload = {
          title: this.examForm.title,
          exam_mode: this.examForm.exam_mode,
          duration: this.examForm.duration,
          pass_percentage: this.examForm.pass_percentage,
          question_type: this.examForm.question_type,
          description: this.examForm.description,
          instructions: this.examForm.instructions,
          randomize_questions: this.examForm.randomize_questions,
          question_subset: this.examForm.question_subset,
          select_questions: this.examForm.select_questions.filter(function(sq) {
            return sq.question_category;
          }),
          enable_certification: this.examForm.enable_certification,
          expiry: this.examForm.expiry,
          certificate_template: this.examForm.certificate_template,
          partner: this.examForm.partner,
          team: this.examForm.team,
          partner_manages_questions: this.examForm.partner_manages_questions,
          is_public: this.examForm.is_public,
          enable_payment: this.examForm.enable_payment,
          price: this.examForm.price,
          enable_video_proctoring: this.examForm.enable_video_proctoring,
          enable_screen_recording: this.examForm.require_seb ? false : this.examForm.enable_screen_recording,
          require_seb: this.examForm.require_seb,
          allow_answer_review: this.examForm.show_result === "Do Not Show Score" ? false : !!this.examForm.allow_answer_review,
          enable_chat: this.examForm.enable_chat,
          enable_calculator: this.examForm.enable_calculator,
          max_warning_count: this.examForm.max_warning_count,
          image: this.examForm.image,
          show_result: this.examForm.show_result,
          show_result_after_date: this.examForm.show_result === "After Specific Date" ? this.examForm.show_result_after_date : "",
          evaluation_ends_in_days: this.examForm.evaluation_ends_in_days,
          disable_copy_paste: this.examForm.disable_copy_paste,
          leaderboard: this.examForm.leaderboard,
          leaderboard_rows: this.examForm.leaderboard_rows,
          ...examRules(this.examForm),
        };
        if (this.examModalMode === "edit" && this.examForm.name) {
          payload.name = this.examForm.name;
        }

        const r = await invigil.call({
          method: "studio.save_exam",
          args: { data: JSON.stringify(payload) },
        });

        if (r.message) {
          var result = r.message;
          if (this.examModalMode === "create") {
            this.exams.unshift(result);
            invigil.show_alert({ message: "Exam created", indicator: "green" });
          } else {
            var idx = this.exams.findIndex(function(e) { return e.name === result.name; });
            if (idx >= 0) {
              this.exams[idx] = result;
            }
            invigil.show_alert({ message: "Exam updated", indicator: "green" });
          }
        }

        this.$refs.examEditorModal.close();
      } catch (e) {
        // error shown by invigil
      }

      this.savingExam = false;
    },

    // --- Schedule modal ---

    openScheduleModal(mode, sch) {
      this.scheduleModalMode = mode || "create";
      this.conflictingSchedules = [];
      this.conflictsChecked = false;
      this.loadingConflicts = false;
      if (mode === "edit" && sch) {
        var dt = (sch.start_date_time || "").replace(" ", "T");
        if (dt.length > 16) dt = dt.substring(0, 16);
        this.scheduleForm = {
          name: sch.name,
          schedule_name: sch.name,
          start_date_time: dt,
          schedule_type: sch.schedule_type || "Fixed",
          schedule_expire_in_days: sch.schedule_expire_in_days || 7,
          badge: sch.badge || "",
          answer_review: sch.answer_review || "Exam Setting",
        };
      } else {
        this.scheduleForm = {
          name: "",
          schedule_name: "",
          start_date_time: "",
          schedule_type: "Fixed",
          schedule_expire_in_days: 7,
          badge: "",
          answer_review: "Exam Setting",
        };
      }
      this.loadScheduleStaffing(mode === "edit" && sch ? sch : null);
      this.$refs.scheduleEditorModal.showModal();
      if (this.scheduleForm.start_date_time) {
        this.checkConflicts(this.scheduleForm.start_date_time);
      }
    },

    // The start time is a native datetime-local input; the form keeps it as
    // "YYYY-MM-DD HH:MM:SS".
    scheduleStartLocal() {
      return (this.scheduleForm.start_date_time || "").replace(" ", "T").slice(0, 16);
    },

    setScheduleStart(value) {
      this.scheduleForm.start_date_time = value ? value.replace("T", " ") + ":00" : "";
      this.checkConflicts(this.scheduleForm.start_date_time);
    },

    async checkConflicts(dateStr) {
      if (!dateStr || !this.selectedExam) {
        this.conflictingSchedules = [];
        this.conflictsChecked = false;
        return;
      }
      this.loadingConflicts = true;
      try {
        var startDt = dateStr.replace("T", " ");
        if (startDt.length === 16) startDt += ":00";
        const r = await invigil.call({
          method: "studio.get_conflicting_schedules",
          args: {
            start_date_time: startDt,
            duration_minutes: this.selectedExam.duration || 0,
            exclude_schedule: this.scheduleForm.name || null,
          },
        });
        this.conflictingSchedules = r.message || [];
        this.conflictsChecked = true;
      } catch (e) {
        this.conflictingSchedules = [];
        this.conflictsChecked = false;
      }
      this.loadingConflicts = false;
    },

    async saveSchedule() {
      if (!this.scheduleForm.start_date_time || !this.selectedExam) return;

      var problem = this.scheduleStaffingProblem();
      if (problem) {
        invigil.show_alert({ message: problem, indicator: "orange" });
        return;
      }

      if (this.conflictingSchedules.length > 0) {
        const count = this.conflictingSchedules.length;
        const confirmed = await new Promise(resolve => {
          invigil.confirm(
            `This schedule overlaps with ${count} other exam${count > 1 ? "s" : ""}. Do you want to continue?`,
            () => resolve(true),
            () => resolve(false)
          );
        });
        if (!confirmed) return;
      }

      this.savingSchedule = true;

      try {
        var startDt = this.scheduleForm.start_date_time.replace("T", " ");
        if (startDt.length === 16) startDt += ":00";

        var payload = {
          exam: this.selectedExam.name,
          schedule_name: this.scheduleForm.schedule_name,
          start_date_time: startDt,
          schedule_type: this.scheduleForm.schedule_type,
          badge: this.scheduleForm.badge || "",
          answer_review: this.scheduleForm.answer_review || "Exam Setting",
        };
        if (this.scheduleForm.schedule_type === "Flexible") {
          payload.schedule_expire_in_days = this.scheduleForm.schedule_expire_in_days;
        }
        payload.auto_assign_batch_users = this.scheduleAutoAssign;
        if (this.scheduleModalMode === "edit" && this.scheduleForm.name) {
          payload.name = this.scheduleForm.name;
        }

        const r = await invigil.call({
          method: "studio.save_schedule",
          args: { data: JSON.stringify(payload) },
        });

        if (r.message) {
          await this.saveScheduleStaffing(r.message.name);
          var label = this.scheduleModalMode === "create" ? "Schedule created" : "Schedule updated";
          invigil.show_alert({ message: label, indicator: "green" });
          await this.loadSchedules(this.selectedExam.name);
        }

        this.$refs.scheduleEditorModal.close();
      } catch (e) {
        // error shown by invigil
      }

      this.savingSchedule = false;
    },

    // --- Candidate modal ---

    openCandidateModal() {
      this.candidateAddMode = "search";
      this.candidateEmails = "";
      this.candidateSearchQuery = "";
      this.candidateSearchResults = [];
      this.selectedUsers = [];
      this.candidateBatch = "";
      this.$refs.candidateAddModal.showModal();
    },

    async searchUsers() {
      var q = (this.candidateSearchQuery || "").trim();
      if (q.length < 2) {
        this.candidateSearchResults = [];
        return;
      }

      try {
        const r = await invigil.call({
          method: "studio.search_users",
          args: { query: q },
        });
        this.candidateSearchResults = r.message || [];
      } catch (e) {
        this.candidateSearchResults = [];
      }
    },

    toggleUserSelection(user) {
      var idx = this.selectedUsers.indexOf(user.name);
      if (idx >= 0) {
        this.selectedUsers.splice(idx, 1);
      } else {
        this.selectedUsers.push(user.name);
      }
    },

    async addCandidates() {
      if (!this.selectedSchedule) return;
      this.addingCandidates = true;

      try {
        var args = { schedule_name: this.selectedSchedule.name };

        if (this.candidateAddMode === "search") {
          args.emails = this.selectedUsers.join(",");
        } else if (this.candidateAddMode === "email") {
          args.emails = this.candidateEmails;
        } else if (this.candidateAddMode === "batch") {
          args.batch_name = this.candidateBatch;
        }

        const r = await invigil.call({
          method: "studio.add_candidates_to_schedule",
          args: args,
        });

        if (r.message) {
          var msg = r.message;
          var text = msg.added + " candidate(s) added";
          if (msg.duplicates > 0) text += ", " + msg.duplicates + " already registered";
          if (msg.invalid_users && msg.invalid_users.length > 0) {
            text += ", not added: " + msg.invalid_users.join(", ");
          }
          invigil.show_alert({
            message: text,
            indicator: msg.added > 0 ? "green" : "orange",
          });

          await this.loadCandidates(this.selectedSchedule.name);

          if (this.selectedExam) {
            await this.loadSchedules(this.selectedExam.name);
          }
        }

        this.$refs.candidateAddModal.close();
      } catch (e) {
        // error shown by invigil
      }

      this.addingCandidates = false;
    },
  };
}

window.examStudioApp = examStudioApp;
