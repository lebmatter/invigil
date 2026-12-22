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
          frappe.msgprint({ title: "Error", message: frappe.utils.escape_html(err.message) });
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
      this.viewing = t;
      if (!this.$refs.certViewer.open) this.$refs.certViewer.showModal();
    },

    // step shows the next (1) or previous (-1) template in the viewer.
    step: function (by) {
      var n = this.templates.length;
      if (!this.viewing || n < 2) return;
      var self = this;
      var i = this.templates.findIndex(function (t) { return t.name === self.viewing.name; });
      this.viewing = this.templates[(i + by + n) % n];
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
      frappe.confirm("Leave the editor? The changes since the last save are lost.", function () {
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
