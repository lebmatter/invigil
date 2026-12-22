// The audit log page (/audit): the entries the caller may see, newest
// first, narrowed by filters kept in the address, with each entry's
// changes in a dialog.
(function () {
  "use strict";

  var FILTERS = ["search", "kind", "entity", "id", "channel", "outcome", "from", "to", "token", "actor", "team"];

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

  function blank() {
    var f = {};
    FILTERS.forEach(function (k) { f[k] = ""; });
    return f;
  }

  function fromURL() {
    var f = blank();
    var q = new URLSearchParams(location.search);
    FILTERS.forEach(function (k) { f[k] = q.get(k) || ""; });
    return f;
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
    return {
      isAdmin: isAdmin,
      entities: ENTITIES,
      f: fromURL(),
      rows: [],
      next: "",
      loading: false,
      seq: 0,
      entry: null,

      init: function () {
        this.load(false);
      },

      args: function () {
        var a = {};
        var f = this.f;
        FILTERS.forEach(function (k) { if (f[k]) a[k] = f[k]; });
        return a;
      },

      // The filters are kept in the address, so a filtered view is a link.
      remember: function () {
        var q = new URLSearchParams(this.args()).toString();
        history.replaceState(null, "", location.pathname + (q ? "?" + q : ""));
      },

      load: function (more) {
        var self = this;
        var seq = ++self.seq;
        var args = self.args();
        args.limit = "50";
        if (more) args.cursor = self.next;
        self.loading = true;
        return frappe.call({ method: "audit.get_audit_log", args: args }).then(function (r) {
          if (seq !== self.seq) return;
          var page = r.message || { rows: [], next: "" };
          self.rows = more ? self.rows.concat(page.rows) : page.rows;
          self.next = page.next || "";
        }).finally(function () {
          if (seq === self.seq) self.loading = false;
        });
      },

      reload: function () {
        this.remember();
        this.load(false);
      },

      more: function () {
        this.load(true);
      },

      narrowed: function () {
        var f = this.f;
        return FILTERS.some(function (k) { return f[k]; });
      },

      clear: function () {
        this.f = blank();
        this.reload();
      },

      // pins are the filters set from a link (an exam's history, a token).
      pins: function () {
        var out = [];
        if (this.f.id) out.push({ key: "id", label: (ENTITY_NAMES[this.f.entity] || "Record") + " " + this.f.id });
        if (this.f.token) out.push({ key: "token", label: "Token " + this.f.token });
        if (this.f.actor) out.push({ key: "actor", label: "Person #" + this.f.actor });
        if (this.f.team) out.push({ key: "team", label: "Team " + this.f.team });
        return out;
      },

      exportURL: function () {
        var q = new URLSearchParams(this.args()).toString();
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
