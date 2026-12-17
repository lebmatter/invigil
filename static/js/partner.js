// Partner pages: an exam's questions (/partner/exam/<name>) and a schedule's
// candidates (/partner/schedule/<name>), as Alpine components. Everything
// the server sends is put on the page as text, never as markup.

// <div x-data="partnerExam()" data-exam="..." data-total="...">
function partnerExam() {
  return {
    exam: "",
    total: 0,
    category: "",
    question: "",
    questions: [],
    placeholder: "— Select question —",
    adding: false,
    // Questions taken off the exam since the page was drawn.
    removed: [],
    removing: "",

    init() {
      this.exam = this.$el.dataset.exam;
      this.total = Number(this.$el.dataset.total);
    },

    label(q) {
      return q.question + " (" + q.mark + (q.mark === 1 ? " mark)" : " marks)");
    },

    loadQuestions() {
      this.question = "";
      this.questions = [];
      if (!this.category) {
        this.placeholder = "— Select question —";
        return;
      }
      this.placeholder = "— loading —";
      frappe.call({
        method: "partner.get_questions_by_category",
        args: { exam_name: this.exam, category: this.category },
        callback: (r) => {
          this.questions = r.message || [];
          this.placeholder = this.questions.length ? "— Select question —" : "— No questions to add —";
        },
        error: () => {
          this.placeholder = "— Select question —";
        },
      });
    },

    add() {
      if (!this.question) return;
      this.adding = true;
      frappe.call({
        method: "partner.add_question_to_exam",
        args: { exam_name: this.exam, question_name: this.question },
        callback: function () {
          frappe.show_alert({ message: "Question added.", indicator: "green" });
          setTimeout(function () {
            location.reload();
          }, 800);
        },
        error: () => {
          this.adding = false;
        },
      });
    },

    remove(name) {
      if (!confirm("Remove this question from the exam?")) return;
      this.removing = name;
      frappe.call({
        method: "partner.remove_question_from_exam",
        args: { exam_name: this.exam, question_name: name },
        callback: (r) => {
          this.removed.push(name);
          if (r.message) this.total = r.message.total;
          frappe.show_alert({ message: "Question removed.", indicator: "orange" });
        },
        always: () => {
          this.removing = "";
        },
      });
    },
  };
}

// <div x-data="partnerSchedule()" data-schedule="...">
function partnerSchedule() {
  return {
    schedule: "",
    emails: "",
    adding: false,
    // Outcome of the last "add candidates": {text, warning}.
    added: null,
    sending: false,

    init() {
      this.schedule = this.$el.dataset.schedule;
    },

    addCandidates() {
      if (!this.emails.trim()) return;
      this.adding = true;
      frappe.call({
        method: "partner.add_candidates",
        args: { schedule_name: this.schedule, email_list: this.emails },
        callback: (r) => {
          var res = r.message || {};
          var parts = [(res.added || 0) + " added"];
          if (res.duplicates) parts.push(res.duplicates + " already registered");
          var unknown = res.invalid_users || [];
          if (unknown.length) parts.push("no account for: " + unknown.join(", "));
          this.added = { text: parts.join(" · "), warning: unknown.length > 0 };
          if (res.added && !unknown.length) {
            setTimeout(function () {
              location.reload();
            }, 1200);
          }
        },
        always: () => {
          this.adding = false;
        },
      });
    },

    sendCertificates() {
      if (!confirm("Send certificates to all passing candidates?")) return;
      this.sending = true;
      frappe.call({
        method: "partner.send_certificates",
        args: { schedule_name: this.schedule },
        callback: function (r) {
          var res = r.message || {};
          frappe.msgprint({
            title: "Certificates",
            message: (res.issued || 0) + " issued, " + (res.emailed || 0) + " emailed.",
          });
        },
        always: () => {
          this.sending = false;
        },
      });
    },
  };
}
