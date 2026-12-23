// Studio additions that the Frappe desk used to cover: exam image upload,
// exam import, and a schedule's examiners and batches.
//
// They are layered onto examStudioApp() here so exam-studio.js stays close
// to the original it was ported from.
(function () {
  "use strict";

  var base = window.examStudioApp;

  var extras = {
    importingExam: false,
    examImportFile: null,
    examImportError: "",
    examImportDragOver: false,

    // The question CSV import of the selected category.
    questionImport: { file: null, busy: false, error: "", result: null, dragOver: false },

    // Schedule staffing, edited in the schedule modal.
    scheduleExaminers: [],
    scheduleBatches: [],
    scheduleAutoAssign: false,
    examinerQuery: "",
    examinerResults: [],
    searchingExaminers: false,

    // --- exam image ---

    async uploadExamImage(event) {
      var file = event.target.files[0];
      if (!file) return;
      var formData = new FormData();
      formData.append("file", file);
      try {
        const r = await fetch("/api/upload", {
          method: "POST",
          body: formData,
          headers: { "X-CSRF-Token": frappe.csrf_token },
        });
        const data = await r.json();
        if (r.ok && data.message && data.message.file_url) {
          this.examForm.image = data.message.file_url;
          frappe.show_alert({ message: "Image uploaded", indicator: "green" });
        } else {
          frappe.show_alert({ message: (data && data.message) || "Upload failed", indicator: "red" });
        }
      } catch (e) {
        frappe.show_alert({ message: "Upload failed", indicator: "red" });
      }
      event.target.value = "";
    },

    // --- exam import ---

    openExamImportModal() {
      this.examImportFile = null;
      this.examImportError = "";
      this.$refs.examImportModal.showModal();
    },

    pickExamImportFile(file) {
      if (!file) return;
      this.examImportError = "";
      if (!/\.json$/i.test(file.name)) {
        this.examImportFile = null;
        this.examImportError = "Choose a .json file made by an exam's Export";
        return;
      }
      this.examImportFile = file;
    },

    async importExam() {
      if (!this.examImportFile || this.importingExam) return;
      this.importingExam = true;
      this.examImportError = "";
      try {
        var text = await this.examImportFile.text();
        const r = await frappe.call({
          method: "studio.import_exam",
          args: { json_text: text },
          silent: true,
        });
        if (r.message) {
          frappe.show_alert({ message: "Imported " + r.message.title, indicator: "green" });
          this.$refs.examImportModal.close();
          const list = await frappe.call({ method: "studio.get_exams" });
          if (list.message) this.exams = list.message;
        }
      } catch (e) {
        this.examImportError = (e && e.message) || "The exam could not be imported";
      }
      this.importingExam = false;
    },

    // --- question import ---

    openQuestionImportModal() {
      if (!this.category || this.categoryReadOnly()) return;
      this.questionImport = { file: null, busy: false, error: "", result: null, dragOver: false };
      this.$refs.questionImportModal.showModal();
    },

    pickQuestionImportFile(file) {
      if (!file) return;
      this.questionImport.error = "";
      this.questionImport.result = null;
      if (!/\.csv$/i.test(file.name)) {
        this.questionImport.file = null;
        this.questionImport.error = "Choose a .csv file";
        return;
      }
      this.questionImport.file = file;
    },

    // importQuestions sends the file to the server, which checks every row
    // and saves all of them or none.
    async importQuestions() {
      var imp = this.questionImport;
      if (!imp.file || imp.busy) return;
      var category = this.category;
      imp.busy = true;
      imp.error = "";
      imp.result = null;
      try {
        var text = await imp.file.text();
        const r = await frappe.call({
          method: "studio.import_questions",
          args: { category: category, csv: text },
          silent: true,
        });
        imp.result = r.message;
        if (r.message && r.message.created > 0) {
          imp.file = null;
          frappe.show_alert({ message: r.message.created + " questions imported", indicator: "green" });
          if (this.category === category) await this.reloadApprovedKeepingDrafts();
        }
      } catch (e) {
        imp.error = (e && e.message) || "The questions could not be imported";
      }
      imp.busy = false;
    },

    // reloadApprovedKeepingDrafts lists the category's saved questions again,
    // keeping questions approved here that are not saved yet.
    async reloadApprovedKeepingDrafts() {
      var drafts = this.approvedQuestions.filter(function (q) { return !q._existing; });
      const r = await frappe.call({
        method: "studio.get_category_questions",
        args: { category: this.category },
      });
      if (r.message && r.message.questions) {
        this.approvedQuestions = drafts.concat(r.message.questions);
        this.persistState();
      }
    },

    // --- schedule examiners and batches ---

    // Called when the schedule modal opens. sch is null for a new schedule.
    async loadScheduleStaffing(sch) {
      this.scheduleExaminers = [];
      this.scheduleBatches = [];
      this.scheduleAutoAssign = !!(sch && sch.auto_assign_batch_users);
      this.examinerQuery = "";
      this.examinerResults = [];
      if (!sch || this.currentPartner) return;
      try {
        const ex = await frappe.call({ method: "studio.get_schedule_examiners", args: { schedule: sch.name } });
        this.scheduleExaminers = (ex.message || []).map(function (e) {
          return { examiner: e.examiner, full_name: e.full_name, can_proctor: !!e.can_proctor, can_evaluate: !!e.can_evaluate };
        });
        const b = await frappe.call({ method: "studio.get_schedule_batches", args: { schedule: sch.name } });
        this.scheduleBatches = b.message || [];
      } catch (e) {
        // error shown by frappe.call
      }
    },

    async searchExaminers() {
      var q = (this.examinerQuery || "").trim();
      if (q.length < 2) {
        this.examinerResults = [];
        return;
      }
      this.searchingExaminers = true;
      try {
        const r = await frappe.call({ method: "studio.search_examiners", args: { query: q } });
        var taken = this.scheduleExaminers.map(function (e) { return e.examiner; });
        this.examinerResults = (r.message || []).filter(function (u) { return taken.indexOf(u.name) === -1; });
      } catch (e) {
        this.examinerResults = [];
      }
      this.searchingExaminers = false;
    },

    addExaminer(u) {
      this.scheduleExaminers.push({ examiner: u.name, full_name: u.full_name, can_proctor: true, can_evaluate: true });
      this.examinerQuery = "";
      this.examinerResults = [];
    },

    removeExaminer(i) {
      this.scheduleExaminers.splice(i, 1);
    },

    toggleScheduleBatch(name) {
      var i = this.scheduleBatches.indexOf(name);
      if (i === -1) this.scheduleBatches.push(name);
      else this.scheduleBatches.splice(i, 1);
    },

    // Checked by saveSchedule() before anything is stored, so a schedule is
    // never left saved without its examiners. Says what is wrong, or "".
    scheduleStaffingProblem() {
      if (this.currentPartner) return "";
      var invalid = this.scheduleExaminers.filter(function (e) { return !e.can_proctor && !e.can_evaluate; });
      return invalid.length ? invalid[0].examiner + " must proctor, evaluate or both" : "";
    },

    // Called by saveSchedule() once the schedule itself is saved.
    async saveScheduleStaffing(scheduleName) {
      if (this.currentPartner || !scheduleName) return;
      await frappe.call({
        method: "studio.set_schedule_examiners",
        args: { schedule: scheduleName, examiners: this.scheduleExaminers },
      });
      const r = await frappe.call({
        method: "studio.set_schedule_batches",
        args: { schedule: scheduleName, batches: this.scheduleBatches },
      });
      if (r.message && r.message.added) {
        frappe.show_alert({ message: r.message.added + " candidate(s) registered from batches", indicator: "green" });
      }
    },
  };

  window.examStudioApp = function () {
    var app = base();
    // Copy with descriptors so getters on either side stay getters.
    Object.defineProperties(app, Object.getOwnPropertyDescriptors(extras));
    return app;
  };
})();
