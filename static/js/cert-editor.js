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
    // certTab is the left panel's tab: the template ("source") or the
    // values it is previewed with ("data").
    certTab: "source",
    // certSample is the data.json previews start from; certDataText is
    // that, as changed in the editor. It is kept while the page is open, so
    // every template is previewed with the same values.
    certSample: null,
    certDataText: "",
    certDataError: "",
    // certFields are the values in a certificate's data.json.
    certFields: ["student_name", "exam_title", "score", "marks_obtained", "total_marks", "pass_percentage",
      "completion_date", "exam_duration", "certificate_id", "issue_date", "expiry_date",
      "site_name", "site_logo", "partner_name", "partner_logo", "verify_url"],

    // certOpen loads a template into the editor, or a new one started from
    // the given source, and previews it.
    certOpen: function (t, source) {
      var self = this;
      clearTimeout(self.certTimer);
      self.certForm = t
        ? { name: t.name, template: t.template, isNew: false, stock: !!t.stock }
        : { name: "", template: source || "", isNew: true, stock: false };
      self.certOriginal = self.certForm.template;
      self.certCheck = { image: "", errors: [], warnings: [] };
      self.certStale = false;
      self.certTab = "source";
      self.certLoadSample().finally(function () {
        if (self.certForm.template.trim()) self.previewCertTemplate();
      });
    },

    // certLoadSample fetches the sample data.json, once.
    certLoadSample: function () {
      var self = this;
      if (self.certSample) return Promise.resolve(self.certSample);
      return call("get_certificate_sample").then(function (v) {
        // In the order of certFields (the name first), not the server's.
        v = v || {};
        var ordered = {};
        self.certFields.forEach(function (f) { if (f in v) ordered[f] = v[f]; });
        Object.keys(v).forEach(function (f) { if (!(f in ordered)) ordered[f] = v[f]; });
        self.certSample = ordered;
        if (!self.certDataText) self.certDataText = JSON.stringify(self.certSample, null, 2);
        return self.certSample;
      }, function () {
        // Previews then use the sample the server has.
        return {};
      });
    },

    // certResetData puts the sample values back.
    certResetData: function () {
      this.certDataText = JSON.stringify(this.certSample || {}, null, 2);
      this.certDataError = "";
      this.certEdited();
    },

    // certData reads the values to preview with, or returns null and says
    // what is wrong with them. Empty means the sample's.
    certData: function () {
      this.certDataError = "";
      if (!this.certDataText.trim()) return {};
      var v;
      try {
        v = JSON.parse(this.certDataText);
      } catch (e) {
        this.certDataError = "data.json is not valid JSON: " + e.message;
        return null;
      }
      if (!v || typeof v !== "object" || Array.isArray(v)) {
        this.certDataError = "data.json must be an object: { \"student_name\": \"…\", … }";
        return null;
      }
      for (var k in v) {
        if (typeof v[k] !== "string") {
          this.certDataError = "data.json: " + k + " must be text, in quotes";
          return null;
        }
      }
      return v;
    },

    certDirty: function () {
      return this.certForm.isNew ? this.certForm.template.trim() !== "" : this.certForm.template !== this.certOriginal;
    },

    certEdited: function () {
      var self = this;
      self.certStale = true;
      clearTimeout(self.certTimer);
      if (!self.certLive) return;
      self.certTimer = setTimeout(function () { self.certRefresh(); }, 700);
    },

    // certRefresh draws the preview again. A page that shows the values
    // elsewhere too (the studio's viewer) points it at what is on screen.
    certRefresh: function () {
      this.previewCertTemplate();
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
      var data = self.certData();
      if (data === null) {
        self.certStale = true;
        return;
      }
      self.certChecking = true;
      self.certStale = false;
      var source = self.certForm.template;
      var dataText = self.certDataText;
      call("preview_certificate_template", { template: source, data: data })
        .then(function (r) {
          self.certCheck = { image: r.image || "", errors: r.errors || [], warnings: r.warnings || [] };
        })
        .catch(function (err) {
          self.certCheck = { image: "", errors: [{ severity: "error", line: 0, column: 0, message: err.message }], warnings: [] };
        })
        .finally(function () {
          self.certChecking = false;
          if (self.certForm.template !== source || self.certDataText !== dataText) self.certStale = true;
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
          invigil.show_alert({ message: "Template saved", indicator: "green" });
          self.certForm = { name: t.name, template: t.template, isNew: false, stock: !!t.stock };
          self.certOriginal = t.template;
          if (self.certSaved) self.certSaved(t);
        }, function (err) {
          invigil.msgprint({ title: "Not saved", message: invigil.utils.escape_html(err.message) });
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
      // How many exams use it, when the page lists the templates: one in
      // use cannot be deleted, and the server would say so.
      var t = (self.templates || []).find(function (x) { return x.name === name; });
      var used = t ? t.exam_count || 0 : -1;
      var msg = "<strong>" + invigil.utils.escape_html(name) + "</strong><br>Delete this certificate template? ";
      if (used > 0) msg += used + (used === 1 ? " exam uses" : " exams use") + " it: pick another template for " + (used === 1 ? "it" : "them") + " first, or it will not be deleted.";
      else if (used === 0) msg += "No exam uses it. This removes it for good, and cannot be undone.";
      else msg += "This removes it for good, and cannot be undone.";
      invigil.confirm(msg, function () {
        self.certBusy = true;
        call("delete_certificate_template", { name: name })
          .then(function () {
            invigil.show_alert({ message: "Template deleted", indicator: "green" });
            if (self.certDeleted) self.certDeleted(name);
          }, function (err) {
            invigil.msgprint({ title: "Not deleted", message: invigil.utils.escape_html(err.message) });
          })
          .finally(function () {
            self.certBusy = false;
          });
      });
    },

    // goToCertLine selects the line of a diagnostic in the editor, with the
    // cursor at its column.
    goToCertLine: function (d) {
      var self = this;
      if (self.certTab !== "source") {
        self.certTab = "source";
        self.$nextTick(function () { self.goToCertLine(d); });
        return;
      }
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
