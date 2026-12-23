// The bulk import page (/imports): the history of imports and a menu that
// opens the shared import dialogs (static/js/imports.js).
(function () {
  "use strict";

  var KINDS = [
    { kind: "users", label: "Users", menu: "Users" },
    { kind: "batch_users", label: "Users into a batch", menu: "Users into a batch" },
    { kind: "questions", label: "Questions", menu: "Questions into a category" },
    { kind: "exam", label: "Exam", menu: "An exam (JSON export)" },
  ];
  var PAGE = 50;

  function api(method, args) {
    return frappe.call({ method: "imports." + method, args: args || {} }).then(function (r) {
      return r.message;
    });
  }

  window.importHistoryApp = function () {
    var data = window.importPageData || {};
    return {
      data: data,
      allKinds: KINDS,
      kind: "",
      rows: [],
      more: false,
      loading: false,
      detail: null,
      timer: null,
      menuOpen: false,
      menuStyle: {},

      importRunning: window.importRunning,

      init: function () {
        var self = this;
        self.reload();
        // Imports started elsewhere (another tab, the studio) move on too.
        self.timer = setInterval(function () {
          if (self.rows.some(function (r) { return window.importRunning(r); })) self.reload(true);
        }, 3000);
      },

      destroy: function () {
        clearInterval(this.timer);
      },

      // kinds are what the import menu offers the caller.
      kinds: function () {
        return KINDS.filter(function (k) {
          if (k.kind === "users") return !!data.canUsers;
          if (k.kind === "exam") return !!data.canExam;
          return true;
        });
      },

      // toggleMenu opens the Import menu (position: fixed) under its button,
      // aligned to the button's right edge, as the studio's row menus are.
      toggleMenu: function () {
        if (this.menuOpen) {
          this.menuOpen = false;
          return;
        }
        var rect = this.$event.currentTarget.getBoundingClientRect();
        this.menuStyle = { top: (rect.bottom + 2) + "px", right: (window.innerWidth - rect.right) + "px", left: "auto" };
        this.menuOpen = true;
      },

      start: function (kind) {
        this.menuOpen = false;
        var detail = {};
        if (kind === "batch_users") {
          detail.choices = (data.batches || []).map(function (b) { return { name: b.name, title: b.batch_name }; });
        }
        if (kind === "questions") detail.choices = data.categories || [];
        window.openImport(kind, detail);
      },

      reload: function (quiet) {
        var self = this;
        if (!quiet) self.loading = true;
        var shown = Math.max(PAGE, quiet ? self.rows.length : 0);
        return api("get_imports", { kind: self.kind, limit: shown + 1 }).then(function (rows) {
          self.more = rows.length > shown;
          self.rows = rows.slice(0, shown);
          self.loading = false;
        }, function () {
          self.loading = false;
        });
      },

      loadMore: function () {
        var self = this;
        var last = self.rows[self.rows.length - 1];
        if (!last) return;
        self.loading = true;
        api("get_imports", { kind: self.kind, before: last.id, limit: PAGE + 1 }).then(function (rows) {
          self.more = rows.length > PAGE;
          self.rows = self.rows.concat(rows.slice(0, PAGE));
          self.loading = false;
        }, function () {
          self.loading = false;
        });
      },

      // onChanged updates a row as its dialog follows the import; a new
      // import brings the list again.
      onChanged: function (d) {
        if (!d || !d.imp) return;
        var row = this.rows.find(function (r) { return r.id === d.imp.id; });
        if (!row) {
          this.reload(true);
          return;
        }
        ["status", "processed", "created", "existing", "failed", "error", "finished_at"].forEach(function (k) {
          row[k] = d.imp[k];
        });
      },

      onDone: function () {
        this.reload(true);
      },

      open: function (r) {
        var self = this;
        api("get_import", { id: r.id }).then(function (imp) {
          self.detail = imp;
          self.$refs.importDetail.showModal();
        });
      },

      kindLabel: function (k) {
        var m = KINDS.find(function (x) { return x.kind === k; });
        return m ? m.label : k;
      },

      statusLabel: function (r) {
        if (r.status === "Done" && r.failed > 0 && (r.kind === "users" || r.kind === "batch_users")) return "Done with errors";
        if (r.status === "Failed") return "Failed";
        if (r.status === "Pending") return "Waiting";
        if (r.status === "Running") return "Running";
        return "Done";
      },

      variant: function (r) {
        if (r.status === "Failed") return "danger";
        if (window.importRunning(r)) return "info";
        if (r.failed > 0) return "warning";
        return "success";
      },

      summary: function (r) {
        if (window.importRunning(r)) return r.processed + " of " + r.total + " rows done so far.";
        if (r.kind === "users" || r.kind === "batch_users") {
          return r.created + " created, " + r.existing + " already had an account, " + r.failed + " not imported, of " + r.total + " rows.";
        }
        if (r.kind === "questions") {
          if (r.status === "Failed" && r.failed > 0) return "Nothing was imported: " + r.failed + " of " + r.total + " rows needed fixing.";
          if (r.status === "Failed") return "Nothing was imported.";
          return r.created + " questions imported.";
        }
        if (r.status === "Failed") return "The exam was not imported.";
        return "Imported as " + r.target + ", with " + r.created + " questions.";
      },

      when: function (at) {
        if (!at) return "";
        return new Date(at).toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
      },
    };
  };
})();
