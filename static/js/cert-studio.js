// The studio's certificates tab: a gallery of the site's certificate
// templates drawn with sample values, a viewer, and the template editor
// (cert-editor.js). For staff; the server checks.
function certStudioApp() {
  function call(method, args) {
    return apiCall({ method: "studio." + method, args: args || {} }).then(function (r) {
      return r.message;
    });
  }

  return Object.assign(certEditor(call), {
    templates: [],
    loaded: false,
    loading: false,
    editing: false,
    viewing: null,
    // broken are the templates whose drawing did not load.
    broken: {},
    // The viewer's drawing, with the values in data.json.
    viewerCheck: { image: "", errors: [], warnings: [] },
    viewerChecking: false,
    viewerStale: false,
    viewerRun: 0,

    // load fetches the templates the first time the tab is shown.
    load: function () {
      if (this.loaded) return;
      this.loaded = true;
      this.reload();
    },

    reload: function () {
      var self = this;
      self.loading = true;
      return call("get_certificate_templates")
        .then(function (list) {
          self.templates = list || [];
          self.broken = {};
        }, function (err) {
          invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(err.message) });
        })
        .finally(function () {
          self.loading = false;
        });
    },

    // imageURL is a template's drawing; its last change is in the URL, so
    // an edit shows at once and an unchanged one comes from the cache.
    imageURL: function (t) {
      return "/studio/certificate-template.svg?name=" + encodeURIComponent(t.name) + "&v=" + encodeURIComponent(t.updated_at);
    },

    usedBy: function (t) {
      if (!t.exam_count) return "Not used by an exam yet";
      return "Used by " + t.exam_count + (t.exam_count === 1 ? " exam" : " exams");
    },

    view: function (t) {
      var self = this;
      self.viewing = t;
      self.viewerCheck = { image: "", errors: [], warnings: [] };
      if (!self.$refs.certViewer.open) self.$refs.certViewer.showModal();
      self.certLoadSample().then(function () { self.viewerPreview(); });
    },

    // viewerPreview draws the viewed template with the values in data.json.
    // An answer that a later preview overtook is dropped.
    viewerPreview: function () {
      var self = this;
      clearTimeout(self.certTimer);
      if (!self.viewing) return;
      var data = self.certData();
      if (data === null) {
        self.viewerStale = true;
        return;
      }
      var run = ++self.viewerRun;
      var dataText = self.certDataText;
      self.viewerChecking = true;
      self.viewerStale = false;
      call("preview_certificate_template", { template: self.viewing.template, data: data })
        .then(function (r) {
          if (run !== self.viewerRun) return;
          self.viewerCheck = { image: r.image || "", errors: r.errors || [], warnings: r.warnings || [] };
        }, function (err) {
          if (run !== self.viewerRun) return;
          self.viewerCheck = { image: "", errors: [{ severity: "error", line: 0, column: 0, message: err.message }], warnings: [] };
        })
        .finally(function () {
          if (run !== self.viewerRun) return;
          self.viewerChecking = false;
          if (self.certDataText !== dataText) self.viewerStale = true;
        });
    },

    // certRefresh draws what is on screen: the viewer's template while it
    // is open, else the editor's.
    certRefresh: function () {
      if (this.$refs.certViewer.open) this.viewerPreview();
      else this.previewCertTemplate();
    },

    // step shows the next (1) or previous (-1) template in the viewer.
    step: function (by) {
      var n = this.templates.length;
      if (!this.viewing || n < 2) return;
      var self = this;
      var i = this.templates.findIndex(function (t) { return t.name === self.viewing.name; });
      this.viewing = this.templates[(i + by + n) % n];
      this.viewerPreview();
    },

    edit: function (t) {
      if (this.$refs.certViewer.open) this.$refs.certViewer.close();
      this.certOpen(t);
      this.editing = true;
      window.scrollTo(0, 0);
    },

    // newTemplate starts from the default template.
    newTemplate: function () {
      var stock = this.templates.find(function (t) { return t.name === "Default Certificate"; }) || this.templates[0];
      this.certOpen(null, stock ? stock.template : "");
      this.editing = true;
      window.scrollTo(0, 0);
    },

    back: function () {
      var self = this;
      if (!self.certDirty()) {
        self.editing = false;
        return;
      }
      invigil.confirm("Leave the editor? The changes since the last save are lost.", function () {
        self.editing = false;
      });
    },

    certSaved: function () {
      this.reload();
    },

    certDeleted: function () {
      this.editing = false;
      this.reload();
    },
  });
}

window.certStudioApp = certStudioApp;
