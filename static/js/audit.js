// The audit log page (/audit): the entries the caller may see, newest
// first, narrowed by filters kept in the address, with each entry's
// changes in a dialog.
(function () {
  "use strict";

  var ENTITIES = [
    { value: "exam", label: "Exams" },
    { value: "schedule", label: "Schedules" },
    { value: "submission", label: "Attempts" },
    { value: "question", label: "Questions" },
    { value: "category", label: "Question categories" },
    { value: "batch", label: "Batches" },
    { value: "quiz", label: "Quizzes" },
    { value: "certificate", label: "Certificates" },
    { value: "user", label: "Users" },
    { value: "team", label: "Teams" },
    { value: "partner", label: "Partners" },
    { value: "grant", label: "Team access" },
    { value: "token", label: "API tokens" },
    { value: "settings", label: "Settings" },
    { value: "email_template", label: "Email templates" },
    { value: "certificate_template", label: "Certificate templates" },
    { value: "user_import", label: "User imports" },
    { value: "audit_log", label: "Audit log" },
  ];

  var ENTITY_NAMES = {
    exam: "Exam", schedule: "Schedule", submission: "Attempt", question: "Question", category: "Question category",
    batch: "Batch", quiz: "Quiz", certificate: "Certificate", user: "User", team: "Team", partner: "Partner",
    grant: "Team access", token: "API token", settings: "Settings", email_template: "Email template",
    certificate_template: "Certificate template", user_import: "User import", audit_log: "Audit log",
  };

  var CHANNELS = { web: "Web", api: "REST API", mcp: "MCP", system: "System" };

  var KINDS = [
    { value: "change", label: "Changes" },
    { value: "access", label: "Exports and recordings" },
    { value: "call", label: "Token calls" },
  ];
  var OUTCOMES = [
    { value: "ok", label: "Done" },
    { value: "denied", label: "Refused" },
    { value: "error", label: "Failed" },
  ];

  // Links into the log (an exam's history, a token's calls) name the call's
  // own filters: ?entity=exam&id=..., ?token=..., ?team=.... They become the
  // table's filters, on these columns.
  var LINKED = { kind: "kind", entity: "entity", id: "record", channel: "channel", outcome: "outcome", token: "token", actor: "actor", team: "team" };

  function fromLink() {
    var q = new URLSearchParams(location.search);
    var st = { search: q.get("search") || "", filters: [] };
    var found = !!st.search;
    Object.keys(LINKED).forEach(function (k) {
      var v = q.get(k);
      if (!v) return;
      found = true;
      var col = LINKED[k];
      var op = col === "record" || col === "token" || col === "team" || col === "actor" ? "eq" : "is";
      st.filters.push({ column: col, op: op, value: v });
    });
    if (q.get("from") || q.get("to")) {
      found = true;
      st.filters.push({ column: "at", op: "between", value: [q.get("from") || "", q.get("to") || ""] });
    }
    return found ? st : null;
  }

  // args are the call's arguments for a query of the table.
  function args(q) {
    var a = {};
    if (q.search) a.search = q.search;
    q.filters.forEach(function (f) {
      if (f.column === "at") {
        if (f.value[0]) a.from = f.value[0];
        if (f.value[1]) a.to = f.value[1];
        return;
      }
      var name = { record: "id" }[f.column] || f.column;
      a[name] = String(f.value);
    });
    return a;
  }

  function show(v) {
    if (v === null || v === undefined) return "\u2014";
    if (typeof v === "object") {
      if (v.sha256 && v.len) return "(" + v.len + " characters, fingerprint " + String(v.sha256).slice(0, 12) + "…)";
      return JSON.stringify(v);
    }
    if (v === "") return "(empty)";
    return String(v);
  }

  window.auditApp = function (isAdmin) {
    var table = null;
    return {
      isAdmin: isAdmin,
      entry: null,
      // The current view's call arguments, for the download.
      viewArgs: {},

      init: function () {
        var self = this;
        // A link in the old form is read, then left to the table to keep.
        var linked = fromLink();
        if (linked) history.replaceState(null, "", location.pathname);
        table = DataTable(self.$el.querySelector("[data-audit-table]"), {
          columns: self.columns(),
          url: true,
          searchLabel: "Person, action, record or label",
          empty: "Nothing recorded that you can see matches.",
          state: linked || {},
          onRow: function (r) { self.open(r); },
          onChange: function (q) { self.viewArgs = args(q); },
          source: self.source(),
        });
        if (linked) table.sync();
      },

      destroy: function () {
        if (table) table.destroy();
      },

      // source reads the log a page at a time, newest first; "Older" reads on.
      source: function () {
        var src = function (q) {
          var a = args(q);
          a.limit = String(q.size);
          if (q.cursor) a.cursor = q.cursor;
          return invigil.call({ method: "audit.get_audit_log", args: a }).then(function (r) {
            var page = r.message || { rows: [], next: "" };
            return { rows: page.rows || [], next: page.next || "" };
          });
        };
        src.single = true;
        src.any = false;
        return src;
      },

      columns: function () {
        var self = this;
        return [
          { key: "at", label: "When", type: "date", time: true, sort: false, ops: ["between"], quick: true },
          { key: "who", label: "Who", type: "text", sort: false, ops: [], value: function (r) { return self.who(r); },
            sub: function (r) { return r.token_label ? "token " + r.token_label : ""; } },
          { key: "action", label: "Action", type: "text", sort: false, ops: [], value: function (r) { return self.label(r.action); },
            variant: function (r) { return self.variant(r); } },
          { key: "record", label: "Record", type: "text", sort: false, ops: ["eq"], value: function (r) { return r.target || r.entity_id; },
            sub: function (r) { return self.recordSub(r); } },
          { key: "changed", label: "What changed", type: "text", sort: false, ops: [], value: function (r) { return self.summary(r); } },
          { key: "channel", label: "Channel", type: "enum", sort: false, ops: ["is"], quick: true,
            text: function (r) { return self.channelName(r.channel); },
            options: Object.keys(CHANNELS).map(function (k) { return { value: k, label: CHANNELS[k] }; }) },
          { key: "kind", label: "Kind", type: "enum", sort: false, ops: ["is"], quick: true, hidden: true, options: KINDS },
          { key: "entity", label: "Record type", type: "enum", sort: false, ops: ["is"], hidden: true, options: ENTITIES,
            text: function (r) { return self.entityName(r.entity); } },
          { key: "outcome", label: "Outcome", type: "enum", sort: false, ops: ["is"], hidden: true, options: OUTCOMES },
          { key: "team", label: "Team", type: "text", sort: false, ops: ["eq"], hidden: true, value: function (r) { return r.owner_team; } },
          { key: "token", label: "Token", type: "text", sort: false, ops: ["eq"], hidden: true, value: function (r) { return r.token_id; },
            text: function (r) { return r.token_label; } },
          { key: "actor", label: "Person id", type: "number", sort: false, ops: ["eq"], hidden: true, value: function (r) { return r.actor_id; } },
        ];
      },

      exportURL: function () {
        var q = new URLSearchParams(this.viewArgs).toString();
        return "/api/audit/export_audit_log" + (q ? "?" + q : "");
      },

      open: function (r) {
        this.entry = r;
        this.$refs.entry.showModal();
      },

      when: function (v, long) {
        if (!v) return "";
        var d = new Date(v);
        return long ? d.toLocaleString() : d.toLocaleString(undefined, { dateStyle: "medium", timeStyle: "short" });
      },

      label: function (action) {
        var s = String(action || "").replace(/_/g, " ");
        return s.charAt(0).toUpperCase() + s.slice(1);
      },

      who: function (r) {
        if (r.actor_name || r.actor_email) {
          return r.actor_name && r.actor_name !== r.actor_email ? r.actor_name + " (" + r.actor_email + ")" : r.actor_email;
        }
        if (r.token_label) return "Team token";
        if (r.actor_id) return "Person #" + r.actor_id;
        return "System";
      },

      about: function (r) {
        if (r.subject_email) return r.subject_name && r.subject_name !== r.subject_email ? r.subject_name + " (" + r.subject_email + ")" : r.subject_email;
        return r.subject_id ? "Person #" + r.subject_id : "";
      },

      entityName: function (e) {
        return ENTITY_NAMES[e] || e || "";
      },

      channelName: function (c) {
        return CHANNELS[c] || c;
      },

      recordSub: function (r) {
        var parts = [this.entityName(r.entity)];
        var who = this.about(r);
        if (who) parts.push(who);
        return parts.filter(Boolean).join(" · ");
      },

      // recordLink opens the record itself, where there is a page for it.
      recordLink: function (r) {
        if (!this.isAdmin || !r) return "";
        if (r.entity === "schedule") return "/admin/schedules/" + encodeURIComponent(r.entity_id);
        if (r.entity === "submission") return "/admin/submissions/" + encodeURIComponent(r.entity_id);
        return "";
      },

      variant: function (r) {
        if (r.outcome === "denied") return "warning";
        if (r.outcome === "error") return "danger";
        if (r.kind === "access") return "secondary";
        if (/^(delete|terminate|revoke|remove|auto_terminate)/.test(r.action)) return "danger";
        return "";
      },

      // summary is one line on what an entry did.
      summary: function (r) {
        var ch = r.changes || {};
        var keys = Object.keys(ch);
        var m = r.meta || {};
        var parts = [];
        if (keys.length) {
          var created = keys.every(function (k) { return Array.isArray(ch[k]) && ch[k][0] === null; });
          var deleted = keys.every(function (k) { return Array.isArray(ch[k]) && ch[k][1] === null; });
          if (created && keys.length > 3) parts.push("created");
          else if (deleted && keys.length > 3) parts.push("deleted");
          else parts.push(keys.slice(0, 4).join(", ") + (keys.length > 4 ? " and " + (keys.length - 4) + " more" : ""));
        }
        ["added", "created", "terminated", "rescored", "issued", "registered", "rows"].forEach(function (k) {
          if (typeof m[k] === "number") parts.push(k + " " + m[k]);
        });
        if (m.from_team) parts.push("moved from " + m.from_team);
        if (m.reason) parts.push(m.reason);
        if (!parts.length && r.kind === "access") parts.push("viewed");
        return parts.join(" · ") || "\u2014";
      },

      diff: function (r) {
        var ch = (r && r.changes) || {};
        return Object.keys(ch).sort().map(function (k) {
          var v = ch[k];
          if (v === "changed") return { field: k, personal: true };
          return { field: k, before: show(v[0]), after: show(v[1]) };
        });
      },

      details: function (r) {
        var m = (r && r.meta) || {};
        return Object.keys(m).sort().map(function (k) {
          var v = m[k];
          if (Array.isArray(v)) v = v.length ? v.join(", ") : "(none)";
          return { key: k.replace(/_/g, " "), value: show(v) };
        });
      },
    };
  };
})();
