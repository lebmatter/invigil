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
    return invigil.call({ method: "imports." + method, args: args || {} }).then(function (r) {
      return r.message;
    });
  }

  window.importHistoryApp = function () {
    var data = window.importPageData || {};
    return {
      data: data,
      allKinds: KINDS,
      kind: "",
      // Whether any import on screen is still running, for the poll.
      running: false,
      detail: null,
      timer: null,
      menuOpen: false,
      menuStyle: {},

      importRunning: window.importRunning,

      init: function () {
        var self = this;
        var table = DataTable(self.$el.querySelector("[data-imports-table]"), {
          columns: self.columns(),
          url: true,
          search: false,
          sizes: [PAGE, 100],
          empty: "No imports of this kind.",
          nothing: "No imports yet.",
          onRow: function (r) { self.open(r); },
          source: self.source(),
        });
        // Kept out of Alpine's reach: the table is not reactive state.
        self.reload = function () { table.reload(); };
        self.destroyTable = function () { table.destroy(); };
        // Imports started elsewhere (another tab, the studio) move on too.
        self.timer = setInterval(function () {
          if (self.running) self.reload();
        }, 3000);
      },

      destroy: function () {
        clearInterval(this.timer);
        if (this.destroyTable) this.destroyTable();
      },

      // source reads the history newest first, a page at a time; "Older"
      // reads on from the last import shown.
      source: function () {
        var self = this;
        var src = function (q) {
          var kind = q.filters.length ? q.filters[0].value : "";
          var args = { kind: kind, limit: q.size + 1 };
          if (q.cursor) args.before = q.cursor;
          return api("get_imports", args).then(function (rows) {
            var more = rows.length > q.size;
            rows = rows.slice(0, q.size);
            if (!q.cursor) self.running = rows.some(window.importRunning);
            return { rows: rows, next: more && rows.length ? String(rows[rows.length - 1].id) : "" };
          });
        };
        src.single = true;
        src.any = false;
        return src;
      },

      columns: function () {
        var self = this;
        var cols = [
          { key: "when", label: "When", type: "date", time: true, sort: false, ops: [], value: function (r) { return r.created_at; } },
          { key: "kind", label: "Kind", type: "enum", sort: false, ops: ["is"], quick: true,
            text: function (r) { return self.kindLabel(r.kind); },
            options: KINDS.map(function (k) { return { value: k.kind, label: k.label }; }) },
          { key: "target", label: "Into", type: "text", sort: false, ops: [] },
          { key: "filename", label: "File", type: "text", sort: false, ops: [] },
          { key: "status", label: "Status", type: "text", sort: false, ops: [], value: function (r) { return self.statusLabel(r); },
            variant: function (r) { return self.variant(r); },
            sub: function (r) { return window.importRunning(r) ? r.processed + " of " + r.total + " rows" : ""; } },
          { key: "total", label: "Rows", type: "number", sort: false, ops: [] },
          { key: "created", label: "Created", type: "number", sort: false, ops: [] },
          { key: "existing", label: "Existing", type: "number", sort: false, ops: [],
            value: function (r) { return r.kind === "users" || r.kind === "batch_users" ? r.existing : null; } },
          { key: "failed", label: "Failed", type: "number", sort: false, ops: [] },
        ];
        if (data.isAdmin) {
          cols.push({ key: "who", label: "Who", type: "text", sort: false, ops: [],
            value: function (r) { return r.created_by_name || r.created_by_email; } });
        }
        return cols;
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

      // A dialog following an import, or one that finished, brings the
      // list again.
      onChanged: function (d) {
        if (d && d.imp && this.reload) this.reload();
      },

      onDone: function () {
        if (this.reload) this.reload();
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
