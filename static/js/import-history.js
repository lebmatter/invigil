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
  // VIEWS are the tabs of one import's page, /imports/<id>[/<tab>]; the
  // server knows the same (importViews).
  var VIEWS = ["summary", "failures"];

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
      // record is the import open as a page ({id, view, error}), or null on
      // the list; detail is what was read for it, kept while another is
      // read so nothing on the page reads a null.
      record: null,
      detail: { id: 0, kind: "", failures: [] },
      // listURL is the list's address as it was left, for the way back.
      listURL: "/imports",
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
          rowHref: function (r) { return "/imports/" + r.id; },
          source: self.source(),
        });
        // Kept out of Alpine's reach: the table is not reactive state.
        self.reload = function () { table.reload(); };
        self.syncTable = function () { table.sync(); };
        self.destroyTable = function () { table.destroy(); };
        // Imports started elsewhere (another tab, the studio) move on too,
        // and the one open as a page while it runs.
        self.timer = setInterval(function () {
          if (self.record && self.shownRecord && window.importRunning(self.detail)) self.load(self.record.id);
          else if (!self.record && self.running) self.reload();
        }, 3000);
        self.onPop = function () { self.route(); };
        window.addEventListener("popstate", self.onPop);
        self.route(true);
      },

      // ---- one import as a page ---------------------------------------------

      // route shows what the address names: the list, or an import on one
      // of its tabs. The first time the server's reading of it is used.
      route: function (initial) {
        var parts = location.pathname.split("/").slice(2);
        var id = initial ? data.item || "" : parts[0] || "";
        if (!id) {
          var was = !!this.record;
          this.record = null;
          if (was && this.syncTable) this.$nextTick(this.syncTable);
          return;
        }
        var want = initial ? data.view : parts[1];
        var view = VIEWS.indexOf(want) >= 0 ? want : VIEWS[0];
        var same = this.record && this.record.id === id;
        this.record = { id: id, view: view, error: same ? this.record.error : "" };
        window.scrollTo(0, 0);
        if (!same) this.load(id);
      },

      load: function (id) {
        var self = this;
        api("get_import", { id: Number(id) }).then(function (imp) {
          if (self.record && self.record.id === id) self.detail = imp;
        }, function (err) {
          if (self.record && self.record.id === id) self.record.error = err.message || "Could not load this import.";
        });
      },

      get shownRecord() {
        return !!this.record && String(this.detail.id) === this.record.id;
      },

      // recordShown is what the shared loading line (record-state) asks.
      get recordShown() {
        return this.shownRecord;
      },

      get recordTab() {
        return this.record ? this.record.view : "";
      },

      viewURL: function (view) {
        var u = "/imports/" + this.record.id;
        return view === VIEWS[0] ? u : u + "/" + view;
      },

      listHref: function () {
        return this.listURL;
      },

      // follow opens a link inside the page without reloading it; a click
      // with a modifier key opens it the browser's way. Tabs replace the
      // address rather than add to Back.
      follow: function (e, replace) {
        if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
        e.preventDefault();
        this.navigate(e.currentTarget.getAttribute("href"), replace);
      },

      navigate: function (url, replace) {
        if (!this.record) this.listURL = location.pathname + location.search;
        if (url !== location.pathname + location.search) history[replace ? "replaceState" : "pushState"](null, "", url);
        this.route();
      },

      // facts are what the Summary tab lists.
      get facts() {
        var d = this.detail;
        var out = [
          { label: "Kind", value: this.kindLabel(d.kind) },
          { label: "Status", value: this.statusLabel(d), badge: true },
          { label: "When", value: DataTable.date(d.created_at, true) },
          { label: "Into", value: d.target || "—" },
          { label: "File", value: d.filename || "—" },
          { label: "Rows", value: String(d.total) },
        ];
        if (data.isAdmin) out.push({ label: "Who", value: d.created_by_email || "—" });
        return out;
      },

      destroy: function () {
        clearInterval(this.timer);
        window.removeEventListener("popstate", this.onPop);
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

      // open opens an import's page.
      open: function (r) {
        this.navigate("/imports/" + r.id);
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
