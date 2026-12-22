// The certificate template editor's state and methods, shared by the admin
// page's dialog and the studio's certificates tab (both show the
// "cert-editor" partial). call(method, args) reaches the page's API and
// resolves to the reply's message. The host may define certSaved(t) and
// certDeleted(name), called after a save or a delete.
function certEditor(call) {
  return {
    certForm: { name: "", template: "", isNew: false, stock: false },
    // certOriginal is the source as last opened or saved, to tell edits.
    certOriginal: "",
    // certCheck is the last preview: the drawing, or Typst's errors.
    certCheck: { image: "", errors: [], warnings: [] },
    certStale: false,
    certChecking: false,
    certBusy: false,
    // certLive previews a moment after typing stops.
    certLive: true,
    certTimer: null,
    certAgain: false,
    // certFields are the values in a certificate's data.json.
    certFields: ["student_name", "exam_title", "score", "marks_obtained", "total_marks", "pass_percentage",
      "completion_date", "exam_duration", "certificate_id", "issue_date", "expiry_date",
      "site_name", "site_logo", "partner_name", "partner_logo", "verify_url"],

    // certOpen loads a template into the editor, or a new one started from
    // the given source, and previews it.
    certOpen: function (t, source) {
      clearTimeout(this.certTimer);
      this.certForm = t
        ? { name: t.name, template: t.template, isNew: false, stock: !!t.stock }
        : { name: "", template: source || "", isNew: true, stock: false };
      this.certOriginal = this.certForm.template;
      this.certCheck = { image: "", errors: [], warnings: [] };
      this.certStale = false;
      if (this.certForm.template.trim()) this.previewCertTemplate();
    },

    certDirty: function () {
      return this.certForm.isNew ? this.certForm.template.trim() !== "" : this.certForm.template !== this.certOriginal;
    },

    certEdited: function () {
      var self = this;
      self.certStale = true;
      clearTimeout(self.certTimer);
      if (!self.certLive) return;
      self.certTimer = setTimeout(function () { self.previewCertTemplate(); }, 700);
    },

    // previewCertTemplate compiles the template with sample values on the
    // server and shows the drawing, or Typst's errors. Asked again while
    // compiling, it compiles once more when the first is done.
    previewCertTemplate: function () {
      var self = this;
      clearTimeout(self.certTimer);
      if (self.certChecking) {
        self.certAgain = true;
        return;
      }
      self.certChecking = true;
      self.certStale = false;
      var source = self.certForm.template;
      call("preview_certificate_template", { template: source })
        .then(function (r) {
          self.certCheck = { image: r.image || "", errors: r.errors || [], warnings: r.warnings || [] };
        })
        .catch(function (err) {
          self.certCheck = { image: "", errors: [{ severity: "error", line: 0, column: 0, message: err.message }], warnings: [] };
        })
        .finally(function () {
          self.certChecking = false;
          if (self.certForm.template !== source) self.certStale = true;
          if (self.certAgain) {
            self.certAgain = false;
            self.previewCertTemplate();
          }
        });
    },

    // copyCertTemplate turns the open template into a new one with the same
    // source, to save under another name.
    copyCertTemplate: function () {
      this.certForm = { name: this.certForm.name + " (copy)", template: this.certForm.template, isNew: true, stock: false };
    },

    saveCertTemplate: function () {
      var self = this;
      if (self.certBusy) return;
      self.certBusy = true;
      var args = { name: self.certForm.name, template: self.certForm.template, new: self.certForm.isNew };
      call("save_certificate_template", args)
        .then(function (t) {
          frappe.show_alert({ message: "Template saved", indicator: "green" });
          self.certForm = { name: t.name, template: t.template, isNew: false, stock: !!t.stock };
          self.certOriginal = t.template;
          if (self.certSaved) self.certSaved(t);
        }, function (err) {
          frappe.msgprint({ title: "Not saved", message: frappe.utils.escape_html(err.message) });
          // The preview shows where.
          self.previewCertTemplate();
        })
        .finally(function () {
          self.certBusy = false;
        });
    },

    deleteCertTemplate: function () {
      var self = this;
      var name = self.certForm.name;
      frappe.confirm("<strong>" + frappe.utils.escape_html(name) + "</strong><br>Delete this certificate template?", function () {
        self.certBusy = true;
        call("delete_certificate_template", { name: name })
          .then(function () {
            frappe.show_alert({ message: "Template deleted", indicator: "green" });
            if (self.certDeleted) self.certDeleted(name);
          }, function (err) {
            frappe.msgprint({ title: "Not deleted", message: frappe.utils.escape_html(err.message) });
          })
          .finally(function () {
            self.certBusy = false;
          });
      });
    },

    // goToCertLine selects the line of a diagnostic in the editor, with the
    // cursor at its column.
    goToCertLine: function (d) {
      var ta = this.$refs.certSource;
      var lines = this.certForm.template.split("\n");
      var start = 0;
      for (var i = 0; i < d.line - 1 && i < lines.length; i++) start += lines[i].length + 1;
      var len = (lines[d.line - 1] || "").length;
      ta.focus();
      ta.setSelectionRange(start + Math.max(0, Math.min(d.column - 1, len)), start + len);
      // Scroll the line into view: rows are one line-height tall.
      var lh = parseFloat(getComputedStyle(ta).lineHeight) || 20;
      ta.scrollTop = Math.max(0, (d.line - 4) * lh);
    },

    // insertCertField writes #d.<field> at the cursor.
    insertCertField: function (f) {
      var ta = this.$refs.certSource;
      var text = "#d." + f;
      var at = ta.selectionStart, end = ta.selectionEnd;
      this.certForm.template = this.certForm.template.slice(0, at) + text + this.certForm.template.slice(end);
      this.certEdited();
      this.$nextTick(function () {
        ta.focus();
        ta.setSelectionRange(at + text.length, at + text.length);
      });
    },
  };
}

window.certEditor = certEditor;
