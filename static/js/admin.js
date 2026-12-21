// Admin page, for admins only. Each section is one list (see dataTable) whose
// rows open in a dialog. What is shown comes through x-text, so nothing a
// user typed is inserted as HTML; the one exception is an exam's description
// and instructions, which the server sanitises when they are saved.
function adminApp() {
  var data = window.adminData || {};

  function call(method, args) {
    return apiCall({ method: "admin." + method, args: args || {} }).then(function (r) {
      return r.message;
    });
  }

  function alertOK(message) {
    frappe.show_alert({ message: message, indicator: "green" });
  }

  function newSettingsForm() {
    return {
      allowed_email_domains: "",
      allow_signup: false,
      linkedin_share_text: "",
      x_share_text: "",
      default_text_model: "",
      default_image_model: "",
      site: { name: "", logo: "", logo_dark: "", favicon: "", contact_email: "", timezone: "", accent_color: "", default_theme: "" },
      email: {
        adapter: "smtp",
        smtp: { host: "", port: 587, username: "", password: "", from: "", tls: "starttls" },
        gmail: { client_id: "", client_secret: "", refresh_token: "", from: "" },
        microsoft: { tenant_id: "", client_id: "", client_secret: "", from: "" },
      },
      recording_retention_days: 365,
      storage: { endpoint: "", region: "garage", bucket: "", access_key: "", secret_key: "", admin_endpoint: "", admin_token: "" },
      oidc: { enabled: false, provider_url: "", client_id: "", client_secret: "", provider_name: "SSO", auto_create: false },
      ai: { provider: "openrouter", api_key: "", base_url: "" },
      payments: { key_id: "", key_secret: "" },
    };
  }

  function settingsFormFrom(s) {
    var out = newSettingsForm();
    s = s || {};
    out.allowed_email_domains = (s.allowed_email_domains || []).join(", ");
    out.allow_signup = !!s.allow_signup;
    out.linkedin_share_text = s.linkedin_share_text || "";
    out.x_share_text = s.x_share_text || "";
    out.default_text_model = s.default_text_model || "";
    out.default_image_model = s.default_image_model || "";
    out.recording_retention_days = s.recording_retention_days || 365;
    if (s.site) out.site = Object.assign(out.site, s.site);
    if (s.email) {
      out.email.adapter = s.email.adapter || "smtp";
      out.email.smtp = Object.assign(out.email.smtp, s.email.smtp || {});
      out.email.gmail = Object.assign(out.email.gmail, s.email.gmail || {});
      out.email.microsoft = Object.assign(out.email.microsoft, s.email.microsoft || {});
    }
    if (s.storage) out.storage = Object.assign(out.storage, s.storage);
    if (s.oidc) out.oidc = Object.assign(out.oidc, s.oidc);
    if (s.ai) out.ai = Object.assign(out.ai, s.ai);
    if (s.payments) out.payments = Object.assign(out.payments, s.payments);
    return out;
  }


  // The component, once Alpine has made it: what the tables below call back.
  var app = null;

  function when(v) {
    return v ? frappe.datetime.str_to_user(v) : "";
  }

  // tokenKind names a token's kind.
  function tokenKind(r) {
    return r.kind === "team" ? "Team (API)" : "Personal (MCP)";
  }

  // channelName names a channel of the audit log.
  function channelName(ch) {
    return { mcp: "MCP", api: "REST API", web: "Browser" }[ch] || ch;
  }

  // tokenStatus says whether an API token still works.
  function tokenStatus(r) {
    if (!r) return "";
    if (r.revoked_at) return "Revoked";
    if (new Date(r.expires_at) <= new Date()) return "Expired";
    return "Active";
  }

  function day(v) {
    return v ? String(v).slice(0, 10) : "";
  }

  function plural(n, one, many) {
    return n + " " + (n === 1 ? one : many);
  }

  // dataTable is one list of the page, and every list is one: a search box,
  // filters on the columns that have few values, sorting on a column, and
  // pages. A row opens its record in a dialog.
  //
  // A table with `fetch` asks the server for each page; one with `list`
  // loads all of its rows once and searches, sorts and pages them here.
  //
  // A column is { key, label, value(row) } with, as needed: sub(row) for a
  // second line, type ("badge", "badges"), variant(row) for a badge's
  // colour, cls for the cell, sort (false for a column that cannot be
  // sorted) and order(row) for what a `list` table sorts it by.
  function dataTable(def) {
    var filter = {};
    (def.filters || []).forEach(function (f) {
      filter[f.key] = "";
    });
    return {
      noun: def.noun,
      hint: def.hint || "Search",
      empty: def.empty,
      columns: def.columns,
      hasExtraColumns: def.columns.some(function (c) { return c.extra; }),
      expanded: false,
      filters: def.filters || [],
      search: "",
      filter: filter,
      sort: "",
      dir: "asc",
      page: 1,
      size: 20,
      sizes: [20, 50, 100],
      total: 0,
      rows: [],
      // Every row of a `list` table, as loaded.
      all: [],
      fetched: false,
      loading: false,
      seq: 0,

      id: function (r) {
        return r && r[def.id || "name"];
      },

      open: function (r) {
        def.open(r);
      },

      // What a cell shows. Alpine can ask once more for a row it is taking
      // away, so a missing row is an empty cell.
      val: function (c, r) {
        return r ? c.value(r) : c.type === "badges" ? [] : "";
      },

      sub: function (c, r) {
        return r ? c.sub(r) : "";
      },

      variant: function (c, r) {
        if (!r) return "secondary";
        return c.variant ? c.variant(r) : statusVariant(c.value(r));
      },

      options: function (f) {
        var list = typeof f.options === "function" ? f.options() : f.options;
        return (list || []).map(function (o) {
          return typeof o === "string" ? { value: o, label: o } : o;
        });
      },

      narrowed: function () {
        var t = this;
        return t.search !== "" || Object.keys(t.filter).some(function (k) {
          return t.filter[k] !== "";
        });
      },

      clear: function () {
        var t = this;
        t.search = "";
        Object.keys(t.filter).forEach(function (k) {
          t.filter[k] = "";
        });
        t.load(1);
      },

      // A column header sorts ascending, then descending, then not at all.
      sortBy: function (c) {
        if (this.sort !== c.key) {
          this.sort = c.key;
          this.dir = "asc";
        } else if (this.dir === "asc") {
          this.dir = "desc";
        } else {
          this.sort = "";
        }
        this.load(1);
      },

      ariaSort: function (c) {
        if (this.sort !== c.key) return null;
        return this.dir === "asc" ? "ascending" : "descending";
      },

      pages: function () {
        return Math.max(1, Math.ceil(this.total / this.size));
      },

      summary: function () {
        if (!this.total) return this.loading ? "Loading…" : "Nothing to show";
        var from = (this.page - 1) * this.size + 1;
        return from + "–" + Math.min(this.total, from + this.size - 1) + " of " + this.total;
      },

      load: function (page) {
        var t = this;
        var seq = ++t.seq;
        page = page || 1;
        if (def.list) {
          if (t.fetched) {
            t.page = page;
            t.view();
            return Promise.resolve();
          }
          t.loading = true;
          return app.run(def.list()).then(function (rows) {
            if (seq !== t.seq) return;
            t.all = rows || [];
            t.fetched = true;
            t.page = page;
            t.view();
          }).finally(function () {
            if (seq === t.seq) t.loading = false;
          });
        }
        var args = { search: t.search, page: page, page_size: t.size, sort: t.sort, dir: t.dir };
        Object.keys(t.filter).forEach(function (k) {
          args[k] = t.filter[k];
        });
        t.loading = true;
        return app.run(def.fetch(args)).then(function (r) {
          // An answer overtaken by a later question is dropped.
          if (seq !== t.seq) return;
          t.rows = r[def.rows] || [];
          t.total = r.total;
          t.page = r.page;
          // The last page emptied, e.g. after a delete: show the one before.
          if (!t.rows.length && t.total && t.page > 1) return t.load(t.pages());
        }).finally(function () {
          if (seq === t.seq) t.loading = false;
        });
      },

      // reload asks the server again and stays on the page.
      reload: function () {
        this.fetched = false;
        return this.load(this.page);
      },

      // view works out the page of a `list` table from all of its rows.
      view: function () {
        var t = this;
        var q = t.search.trim().toLowerCase();
        var rows = t.all.filter(function (r) {
          if (q && def.text(r).toLowerCase().indexOf(q) === -1) return false;
          return t.filters.every(function (f) {
            var want = t.filter[f.key];
            return !want || (f.test ? f.test(r, want) : String(r[f.key]) === want);
          });
        });
        var col = t.columns.find(function (c) {
          return c.key === t.sort;
        });
        if (col) {
          var val = col.order || col.value;
          var sign = t.dir === "desc" ? -1 : 1;
          rows = rows.slice().sort(function (a, b) {
            var x = val(a), y = val(b);
            if (typeof x === "string" || typeof y === "string") {
              return sign * String(x).localeCompare(String(y), undefined, { numeric: true, sensitivity: "base" });
            }
            return sign * ((x > y) - (x < y));
          });
        }
        t.total = rows.length;
        t.page = Math.min(Math.max(t.page, 1), t.pages());
        t.rows = rows.slice((t.page - 1) * t.size, t.page * t.size);
      },
    };
  }

  function newExamForm() {
    return {
      name: "",
      title: "",
      exam_mode: "Exam",
      duration: 60,
      pass_percentage: 50,
      question_type: "Choices",
      description: "",
      instructions: "",
      randomize_questions: false,
      select_questions: [],
      enable_certification: false,
      expiry: 1,
      certificate_template: "",
      partner: "",
      team: "",
      partner_manages_questions: false,
      is_public: false,
      enable_payment: false,
      price: 0,
      enable_video_proctoring: false,
      enable_screen_recording: false,
      require_seb: false,
      enable_chat: false,
      enable_calculator: true,
      max_warning_count: 3,
      image: "",
      show_result: "After Schedule Completion",
      show_result_after_date: "",
      evaluation_ends_in_days: 3,
      disable_copy_paste: true,
      leaderboard: "No Leaderboard",
      leaderboard_rows: 10,
    };
  }

  function examFormFrom(e) {
    var f = newExamForm();
    Object.keys(f).forEach(function (k) {
      if (e[k] !== undefined && e[k] !== null) f[k] = e[k];
    });
    f.select_questions = (e.select_questions || []).map(function (q) {
      return { question_category: q.question_category, no_of_questions: q.no_of_questions, mark_per_question: q.mark_per_question };
    });
    f.show_result_after_date = String(e.show_result_after_date || "").substring(0, 16).replace(" ", "T");
    return f;
  }

  function newTeamForm() {
    return { team_name: "", description: "", questions_visibility: "team", questions_teams: [], results_visibility: "team", results_teams: [] };
  }

  function visibilityLabel(visibility, teams) {
    if (visibility === "all") return "All teams";
    if (visibility === "selected") return (teams || []).join(", ") || "Selected teams";
    return "This team only";
  }

  // upload sends the file an <input type=file> holds and answers with its
  // address on this site.
  function upload(event) {
    var file = event.target.files[0];
    event.target.value = "";
    if (!file) return null;
    var form = new FormData();
    form.append("file", file);
    return fetch("/api/upload", { method: "POST", body: form, headers: { "X-CSRF-Token": frappe.csrf_token } })
      .then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (d) {
          if (r.ok && d.message && d.message.file_url) return d.message.file_url;
          throw new Error(typeof d.message === "string" ? d.message : "Upload failed");
        });
      });
  }

  return {
    tab: data.tab || "schedules",
    roles: data.roles || [],
    me: data.me,
    busy: false,
    loaded: {},

    // Every list of the page (see dataTable).
    tables: {
      exams: dataTable({
        noun: "exams", hint: "Search by title", empty: "No exams found.", rows: "exams",
        fetch: function (args) { return call("get_exams", args); },
        open: function (r) { app.openExam(r); },
        columns: [
          { key: "title", label: "Exam", value: function (r) { return r.title; }, sub: function (r) { return r.name; } },
          { key: "type", extra: true, label: "Question type", value: function (r) { return r.question_type; } },
          { key: "questions", label: "Questions", cls: "num", value: function (r) { return r.total_questions; } },
          { key: "marks", extra: true, label: "Marks", cls: "num", value: function (r) { return r.total_marks; } },
          { key: "duration", label: "Duration", cls: "num", value: function (r) { return r.duration + " min"; } },
          { key: "schedules", label: "Schedules", cls: "num", value: function (r) { return r.schedule_count; } },
          { key: "team", extra: true, label: "Team", value: function (r) { return r.team || "—"; } },
          { key: "partner", extra: true, label: "Partner", value: function (r) { return r.partner || "—"; } },
          { key: "seb", label: "Browser", type: "badge", value: function (r) { return r.require_seb ? "SEB" : "Any"; },
            variant: function (r) { return r.require_seb ? "info" : "secondary"; } },
          { key: "public", label: "Listing", type: "badge", value: function (r) { return r.is_public ? "Public" : "Private"; },
            variant: function () { return "secondary"; } },
          { key: "updated", label: "Updated", value: function (r) { return when(r.updated_at); } },
        ],
        filters: [
          { key: "question_type", label: "Filter by question type", all: "All question types", options: ["Choices", "User Input", "Mixed"] },
          { key: "team", label: "Filter by team", all: "All teams",
            options: function () { return [{ value: "-", label: "No team" }].concat(app.examOptions.teams); } },
          { key: "partner", label: "Filter by partner", all: "All partners",
            options: function () { return [{ value: "-", label: "No partner" }].concat(app.examOptions.partners); } },
          { key: "visibility", label: "Filter by listing", all: "Public and private",
            options: [{ value: "public", label: "Public" }, { value: "private", label: "Private" }] },
          { key: "browser", label: "Filter by browser", all: "Any browser",
            options: [{ value: "seb", label: "Safe Exam Browser only" }, { value: "any", label: "No browser requirement" }] },
        ],
      }),

      schedules: dataTable({
        noun: "schedules", hint: "Search by schedule or exam", empty: "No schedules found.",
        list: function () {
          return call("get_schedules").then(function (list) {
            // Running exams first, then what is coming, then the past.
            var order = { Ongoing: 0, Upcoming: 1, Completed: 2 };
            return list.sort(function (a, b) {
              return order[a.status] - order[b.status] || (a.start_date_time < b.start_date_time ? 1 : -1);
            });
          });
        },
        text: function (r) { return r.name + " " + r.exam_title; },
        open: function (r) { app.openBoard(r.name); },
        columns: [
          { key: "name", label: "Schedule", value: function (r) { return r.name; } },
          { key: "exam", label: "Exam", value: function (r) { return r.exam_title; } },
          { key: "start", label: "Starts", value: function (r) { return when(r.start_date_time); }, order: function (r) { return r.start_date_time; } },
          { key: "end", label: "Ends", value: function (r) { return when(r.end_date_time); }, order: function (r) { return r.end_date_time; } },
          { key: "type", label: "Type", value: function (r) { return r.schedule_type; } },
          { key: "status", label: "Status", type: "badge", value: function (r) { return r.status; } },
          { key: "candidates", label: "Candidates", cls: "num", value: function (r) { return r.candidate_count; } },
        ],
        filters: [
          { key: "status", label: "Filter by status", all: "All statuses", options: ["Ongoing", "Upcoming", "Completed"] },
          { key: "exam_title", label: "Filter by exam", all: "All exams",
            options: function () {
              var seen = {};
              app.tables.schedules.all.forEach(function (s) { seen[s.exam_title] = true; });
              return Object.keys(seen).sort();
            } },
        ],
      }),

      submissions: dataTable({
        noun: "submissions", hint: "Candidate name, email or submission id", empty: "No submissions found.", rows: "submissions",
        fetch: function (args) { return call("get_submissions", args); },
        open: function (r) { app.openSubmission(r.name); },
        columns: [
          { key: "candidate", label: "Candidate", value: function (r) { return r.candidate_name; }, sub: function (r) { return r.candidate; } },
          { key: "exam", label: "Exam", value: function (r) { return r.exam_title; } },
          { key: "schedule", label: "Schedule", value: function (r) { return r.exam_schedule; } },
          { key: "status", label: "Status", type: "badge", value: function (r) { return r.status; } },
          { key: "marks", label: "Marks", cls: "num", value: function (r) { return r.total_marks + " / " + r.exam_total_marks; } },
          { key: "result", label: "Result", value: function (r) { return r.result_status; } },
          { key: "started", label: "Started", value: function (r) { return when(r.exam_started_time); } },
        ],
        filters: [
          { key: "status", label: "Filter by status", all: "All statuses",
            options: ["Registered", "Started", "Submitted", "Terminated", "Not Attempted", "Registration Cancelled"] },
          { key: "schedule", label: "Filter by schedule", all: "All schedules",
            options: function () { return app.tables.schedules.all.map(function (s) { return s.name; }); } },
        ],
      }),

      certificates: dataTable({
        noun: "certificates", hint: "Certificate id, candidate or exam", empty: "No certificates yet.", rows: "certificates",
        fetch: function (args) { return call("get_certificates", args); },
        open: function (r) { app.openCertificate(r); },
        columns: [
          { key: "name", label: "Certificate", cls: "mono", value: function (r) { return r.name; } },
          { key: "candidate", label: "Candidate", value: function (r) { return r.candidate_name; }, sub: function (r) { return r.candidate; } },
          { key: "exam", label: "Exam", value: function (r) { return r.exam_title; } },
          { key: "issued", label: "Issued", cls: "num", value: function (r) { return day(r.issue_date); } },
          { key: "expires", label: "Expires", cls: "num", value: function (r) { return day(r.expiry_date) || "Never"; } },
          { key: "emailed", label: "Emailed", value: function (r) { return when(r.email_sent_at) || "No"; } },
        ],
      }),

      certTemplates: dataTable({
        noun: "certificate templates", hint: "Search by name", empty: "No templates yet.",
        list: function () { return call("get_certificate_templates"); },
        text: function (r) { return r.name; },
        open: function (r) { app.openCertTemplate(r); },
        columns: [
          { key: "name", label: "Template", value: function (r) { return r.name; } },
          { key: "exams", label: "Used by", cls: "num", value: function (r) { return plural(r.exam_count, "exam", "exams"); }, order: function (r) { return r.exam_count; } },
          { key: "updated", label: "Updated", value: function (r) { return when(r.updated_at); }, order: function (r) { return r.updated_at; } },
        ],
        filters: [
          { key: "used", label: "Filter by use", all: "Used or not",
            options: [{ value: "yes", label: "Used by an exam" }, { value: "no", label: "Not used" }],
            test: function (r, want) { return (r.exam_count > 0) === (want === "yes"); } },
        ],
      }),

      verifications: dataTable({
        noun: "verifications", hint: "Certificate id, candidate, exam or who checked", id: "id",
        empty: "Nobody has verified a certificate yet.", rows: "verifications",
        fetch: function (args) { return call("get_certificate_verifications", args); },
        open: function (r) { app.openVerification(r); },
        columns: [
          { key: "when", label: "When", value: function (r) { return when(r.created_at); } },
          { key: "certificate", label: "Certificate", cls: "mono", value: function (r) { return r.certificate_id; } },
          { key: "result", label: "Result", type: "badge", value: function (r) { return r.result; } },
          { key: "candidate", label: "Candidate", value: function (r) { return r.candidate_name; } },
          { key: "exam", label: "Exam", value: function (r) { return r.exam_title; } },
          { key: "verified_by", label: "Checked by", value: function (r) { return r.verified_by; } },
          { key: "ip", label: "IP address", cls: "mono", sort: false, value: function (r) { return r.ip_address; } },
        ],
        filters: [
          { key: "result", label: "Filter by result", all: "All results", options: ["Valid", "Expired", "Not Found"] },
        ],
      }),

      payments: dataTable({
        noun: "payments", hint: "Candidate, exam, order id or payment id", empty: "No payments.", rows: "payments",
        fetch: function (args) { return call("get_payments", args); },
        open: function (r) { app.openPayment(r); },
        columns: [
          { key: "date", label: "Date", value: function (r) { return when(r.created_at); } },
          { key: "candidate", label: "Candidate", value: function (r) { return r.candidate_name; }, sub: function (r) { return r.candidate; } },
          { key: "exam", label: "Exam", value: function (r) { return r.exam_title; } },
          { key: "amount", label: "Amount", cls: "align-right num", value: function (r) { return r.currency + " " + Number(r.amount).toFixed(2); } },
          { key: "status", label: "Status", type: "badge", value: function (r) { return r.status; } },
          { key: "order", label: "Order", cls: "mono", value: function (r) { return r.razorpay_order_id; } },
          { key: "payment", label: "Payment", cls: "mono", sort: false, value: function (r) { return r.razorpay_payment_id || "—"; } },
        ],
        filters: [
          { key: "status", label: "Payment status", all: "Any status",
            options: [{ value: "Paid", label: "Paid" }, { value: "Created", label: "Created (not completed)" }, { value: "Failed", label: "Failed" }] },
        ],
      }),

      partners: dataTable({
        noun: "partners", hint: "Search by name or description", empty: "No partners found.",
        list: function () { return call("get_partners"); },
        text: function (r) { return r.name + " " + (r.description || ""); },
        open: function (r) { app.openPartner(r); },
        columns: [
          { key: "name", label: "Partner", value: function (r) { return r.name; } },
          { key: "description", label: "Description", value: function (r) { return r.description || ""; } },
          { key: "members", label: "Members", cls: "num", value: function (r) { return r.user_count; } },
          { key: "status", label: "Status", type: "badge", value: function (r) { return r.is_active ? "Active" : "Inactive"; },
            variant: function (r) { return r.is_active ? "success" : "secondary"; } },
          { key: "updated", label: "Updated", value: function (r) { return when(r.updated_at); }, order: function (r) { return r.updated_at; } },
        ],
        filters: [
          { key: "status", label: "Filter by status", all: "All statuses", options: ["Active", "Inactive"],
            test: function (r, want) { return !!r.is_active === (want === "Active"); } },
        ],
      }),

      tokens: dataTable({
        noun: "tokens", hint: "Token name, user or team", empty: "No API tokens.", rows: "tokens", id: "id",
        fetch: function (args) { return call("get_tokens", args); },
        open: function (r) { app.openToken(r); },
        columns: [
          { key: "label", label: "Token", sort: false, value: function (r) { return r.label; }, sub: function (r) { return "\u2026" + r.hint; } },
          { key: "kind", label: "Kind", type: "badge", sort: false, value: tokenKind,
            variant: function (r) { return r.kind === "team" ? "info" : "secondary"; } },
          { key: "user", label: "User", sort: false, value: function (r) { return r.user || "\u2014"; } },
          { key: "team", label: "Team", sort: false, value: function (r) { return r.team_id; } },
          { key: "permissions", label: "Permissions", type: "badges", sort: false, value: function (r) { return r.permissions || []; } },
          { key: "status", label: "Status", type: "badge", sort: false, value: tokenStatus,
            variant: function (r) { return tokenStatus(r) === "Active" ? "success" : "secondary"; } },
          { key: "expires", label: "Expires", sort: false, value: function (r) { return day(r.expires_at); } },
          { key: "used", label: "Last used", sort: false, value: function (r) { return when(r.last_used_at) || "never"; } },
        ],
        filters: [
          { key: "all", label: "Which tokens", all: "Active only", options: [{ value: "1", label: "Include revoked and expired" }] },
          { key: "kind", label: "Kind", all: "Every kind",
            options: [{ value: "personal", label: "Personal (MCP)" }, { value: "team", label: "Team (API)" }] },
        ],
      }),

      audit: dataTable({
        noun: "entries", hint: "User, token, action or what it was on", empty: "Nothing recorded yet.", rows: "entries", id: "id",
        fetch: function (args) { return call("get_audit_log", args); },
        open: function (r) { app.openAudit(r); },
        columns: [
          { key: "at", label: "When", sort: false, value: function (r) { return when(r.at); } },
          { key: "user", label: "User", sort: false, value: function (r) { return r.user || "\u2014"; } },
          { key: "token", label: "Token", sort: false, value: function (r) { return r.token_label || (r.channel === "web" ? "(browser)" : "\u2014"); } },
          { key: "channel", label: "Channel", sort: false, value: function (r) { return channelName(r.channel); } },
          { key: "action", label: "Action", cls: "mono", sort: false, value: function (r) { return r.action; } },
          { key: "target", label: "On", cls: "mono", sort: false, value: function (r) { return r.target || "\u2014"; } },
          { key: "outcome", label: "Outcome", type: "badge", sort: false, value: function (r) { return r.outcome; },
            variant: function (r) { return r.outcome === "ok" ? "success" : r.outcome === "denied" ? "warning" : "danger"; } },
          { key: "ip", label: "IP", cls: "mono", extra: true, sort: false, value: function (r) { return r.ip || "\u2014"; } },
        ],
        filters: [
          { key: "outcome", label: "Outcome", all: "Any outcome",
            options: [{ value: "ok", label: "OK" }, { value: "denied", label: "Denied" }, { value: "error", label: "Error" }] },
          { key: "channel", label: "Channel", all: "Every channel",
            options: [{ value: "mcp", label: "MCP" }, { value: "api", label: "REST API" }, { value: "web", label: "Browser" }] },
        ],
      }),

      teams: dataTable({
        noun: "teams", hint: "Search by name or description", empty: "No teams found.",
        list: function () { return call("get_teams"); },
        text: function (r) { return r.name + " " + (r.description || ""); },
        open: function (r) { app.openTeam(r); },
        columns: [
          { key: "name", label: "Team", value: function (r) { return r.name; }, sub: function (r) { return r.description || ""; } },
          { key: "managers", label: "Managers", cls: "num", value: function (r) { return r.manager_count; } },
          { key: "exams", label: "Exams", cls: "num", value: function (r) { return r.exam_count; } },
          { key: "categories", label: "Question categories", cls: "num", value: function (r) { return r.category_count; } },
          { key: "questions", label: "Questions shared with", value: function (r) { return visibilityLabel(r.questions_visibility, r.questions_teams); } },
          { key: "results", label: "Results shared with", value: function (r) { return visibilityLabel(r.results_visibility, r.results_teams); } },
        ],
        filters: [
          { key: "questions_visibility", label: "Filter by question sharing", all: "Questions: any sharing",
            options: [{ value: "team", label: "Questions: this team only" }, { value: "all", label: "Questions: all teams" }, { value: "selected", label: "Questions: selected teams" }] },
          { key: "results_visibility", label: "Filter by result sharing", all: "Results: any sharing",
            options: [{ value: "team", label: "Results: this team only" }, { value: "all", label: "Results: all teams" }, { value: "selected", label: "Results: selected teams" }] },
        ],
      }),

      users: dataTable({
        noun: "users", hint: "Search by name or email", empty: "No users found.", rows: "users", id: "id",
        fetch: function (args) { return call("get_users", args); },
        open: function (r) { app.openUserModal(r); },
        columns: [
          { key: "name", label: "Name", value: function (r) { return r.full_name; } },
          { key: "email", label: "Email", value: function (r) { return r.email; } },
          { key: "roles", label: "Roles", type: "badges", sort: false, value: function (r) { return r.roles || []; } },
          { key: "last_login", label: "Last login", value: function (r) { return when(r.last_login) || "Never"; } },
          { key: "enabled", label: "Status", type: "badge", value: function (r) { return r.enabled ? "Active" : "Disabled"; },
            variant: function (r) { return r.enabled ? "success" : "danger"; } },
        ],
        filters: [
          { key: "role", label: "Filter by role", all: "All roles", options: data.roles || [] },
          { key: "status", label: "Filter by status", all: "Active and disabled",
            options: [{ value: "active", label: "Active" }, { value: "disabled", label: "Disabled" }] },
        ],
      }),

      email: dataTable({
        noun: "email templates", hint: "Search by email or subject", empty: "No email templates found.", id: "id",
        list: function () { return call("get_email_templates"); },
        text: function (r) { return r.id + " " + r.subject; },
        open: function (r) { app.openEmail(r); },
        columns: [
          { key: "id", label: "Email", value: function (r) { return r.id; } },
          { key: "subject", label: "Subject", value: function (r) { return r.subject; } },
        ],
      }),
    },

    // A record that is only read (a payment, a certificate, a verification),
    // in the same dialog as the ones that are edited.
    info: { title: "", fields: [], actions: [] },

    // exams
    examForm: newExamForm(),
    examTab: "details",
    examTabs: [
      { key: "details", label: "Details" },
      { key: "questions", label: "Questions" },
      { key: "proctoring", label: "Proctoring" },
      { key: "results", label: "Results" },
      { key: "certificate", label: "Certificate" },
      { key: "payment", label: "Payment" },
      { key: "partner", label: "Partner" },
    ],
    // What the exam form chooses from, by name.
    examOptions: { categories: [], teams: [], partners: [], certificate_templates: [] },

    // partners
    partner: null,
    partnerForm: { partner_name: "", description: "", logo: "", is_active: true },
    members: [],
    memberEmail: "",

    // exam teams
    team: null,
    // channels holds, per channel (mcp, api), its permission catalogue,
    // lifetimes and whether it is on, loaded once; grants holds the open
    // team's grant of each channel, as edited.
    grantChannels: [
      { id: "mcp", name: "MCP", title: "MCP access",
        about: "Lets this team's managers make personal tokens for AI agents such as Claude. A token works inside this team only, never with content of no team or another team's, and holds at most what is ticked here. Deleting is never possible through a token." },
      { id: "api", name: "The REST API", title: "API access",
        about: "Lets admins make team tokens for integrations such as an ERP or an LMS (Admin > API tokens). A team token belongs to the team, not to a person, works inside this team only and holds at most what is ticked here. Deleting is never possible through a token." },
    ],
    channels: null,
    grants: {},
    // teamToken is the team token being made; apiGrants are the teams with
    // API access; tokenMade is the token just made, shown once.
    teamToken: null,
    apiGrants: [],
    tokenMade: null,
    copied: "",
    teamForm: newTeamForm(),
    teamManagers: [],
    teamManagerEmail: "",
    teamKinds: [
      { key: "questions", label: "Questions", hint: "The team's question categories and their questions." },
      { key: "results", label: "Results", hint: "Candidates, scores, result exports and analytics of the team's exams." },
    ],

    // users
    userForm: { id: 0, email: "", first_name: "", last_name: "", roles: [], enabled: true, send_invite: true },
    importInvite: true,
    importResult: null,
    importTimer: null,

    // settings
    settingsSection: "app",
    settingsSections: [
      { key: "app", label: "App" },
      { key: "registration", label: "Registration" },
      { key: "email", label: "Email" },
      { key: "ai", label: "AI" },
      { key: "social", label: "Social Sharing" },
      { key: "payments", label: "Payments" },
      { key: "storage", label: "Storage" },
      { key: "demo", label: "Demo" },
    ],
    // The built-in demo exams, each imported at most once.
    demoExams: [],
    demoQuizzes: [],
    // What decides whether each block of a section counts as set: a saved
    // field, or an integration the server reports as configured.
    settingsParts: {
      siteName: { site: "name" },
      logo: { site: "logo" },
      favicon: { site: "favicon" },
      contact: { site: "contact_email" },
      timezone: { site: "timezone" },
      theme: { site: "accent_color" },
      domains: { field: "allowed_email_domains" },
      signup: { flag: "allow_signup" },
      oidc: { config: "oidc" },
      email: { config: "smtp" },
      ai: { config: "ai" },
      textModel: { field: "default_text_model" },
      imageModel: { field: "default_image_model" },
      linkedin: { field: "linkedin_share_text" },
      x: { field: "x_share_text" },
      payments: { config: "payments" },
      storage: { config: "storage" },
    },
    settingsForm: newSettingsForm(),
    settingsSaved: newSettingsForm(),
    configured: {},
    // What an empty App field falls back to (the config file, the server).
    siteDefaults: { name: "Invigil", timezone: "", default_theme: "light" },
    // IANA zone names the browser knows, for the time zone field.
    timezones: (typeof Intl !== "undefined" && Intl.supportedValuesOf) ? Intl.supportedValuesOf("timeZone") : [],
    // The indigo of the theme, shown while no accent colour is set.
    defaultAccent: "#5b5bf0",
    secrets: {
      smtp: { password: false },
      gmail: { client_secret: false, refresh_token: false },
      microsoft: { client_secret: false },
      storage: { access_key: false, secret_key: false, admin_token: false },
      oidc: { client_secret: false },
      ai: { api_key: false },
      payments: { key_secret: false },
    },
    storageCheck: null,
    storageReport: null,
    aiProviders: [
      { key: "openai", label: "Connect ChatGPT", icon: "brand-openai" },
      { key: "github-copilot", label: "Connect GitHub Copilot", icon: "brand-github-copilot" },
      { key: "openrouter", label: "Connect OpenRouter", icon: "route" },
      { key: "huggingface", label: "Connect Hugging Face", icon: "mood-smile" },
      { key: "custom", label: "Bring your own API key", icon: "key" },
    ],
    aiProviderHints: {
      openai: "Uses an OpenAI API key. Models such as gpt-4o and gpt-image-1 work out of the box.",
      "github-copilot": "Uses a GitHub token with GitHub Copilot access.",
      openrouter: "Uses an OpenRouter API key and model names like openai/gpt-4o-mini.",
      huggingface: "Uses a Hugging Face access token with Inference Providers enabled.",
      custom: "Connect any OpenAI-compatible API by entering its base URL.",
    },
    emailAdapters: [
      { key: "smtp", label: "SMTP", covers: "SES, Resend, ZeptoMail, Brevo, SendGrid, Mailgun, Postmark and custom servers" },
      { key: "gmail", label: "Gmail API", covers: "Gmail and Google Workspace" },
      { key: "microsoft", label: "Microsoft Graph", covers: "Outlook and Microsoft 365" },
    ],


    // email templates
    emailPreview: "",
    emailForm: { id: "", subject: "", body: "" },

    // certificates
    certView: "issued",
    certForm: { name: "", template: "", isNew: false },
    // certCheck is the last preview: the drawing, or Typst's errors.
    certCheck: { image: "", errors: [], warnings: [] },
    certStale: false,
    certChecking: false,
    // certFields are the values in a certificate's data.json.
    certFields: ["student_name", "exam_title", "score", "marks_obtained", "total_marks", "pass_percentage",
      "completion_date", "exam_duration", "certificate_id", "issue_date", "expiry_date",
      "site_name", "site_logo", "partner_name", "partner_logo", "verify_url"],

    // schedules
    board: null,
    terminating: false,
    terminateConfirm: "",
    bulkEmails: "",

    // submissions
    detail: null,
    detailMessages: [],
    detailVideos: [],
    detailScreenshots: [],
    detailMediaNote: "",
    detailGaze: "",
    // What GazeCharts.renderAll() worked out, for the text beside the charts.
    gaze: null,
    currentVideo: "",
    extraMinutes: 0,
    reassignProctor: "",
    reassignEvaluator: "",

    get detailOpen() {
      var st = this.detail && this.detail.submission.status;
      return st === "Registered" || st === "Started";
    },

    init: function () {
      var self = this;
      app = self;
      self.show(self.tab, true);
      // /admin/schedules/<name> and /admin/submissions/<id> open on that item.
      if (data.item && self.tab === "schedules") self.openBoard(data.item);
      if (data.item && self.tab === "submissions") self.openSubmission(data.item);
      // A running schedule's board keeps itself current while it is on
      // screen and nothing is open over it.
      setInterval(function () {
        if (!self.board || self.board.schedule.status !== "Ongoing" || !self.$refs.adminScheduleModal.open) return;
        if (document.hidden || self.busy || self.terminating || document.querySelectorAll("dialog[open]").length > 1) return;
        self.refreshBoard();
      }, 30000);
    },

    // run wraps an action: one at a time, and an error is shown, not thrown.
    run: function (promise) {
      var self = this;
      self.busy = true;
      return promise
        .catch(function (err) {
          frappe.msgprint({ title: "Error", message: frappe.utils.escape_html(err.message) });
          return Promise.reject(err);
        })
        .finally(function () {
          self.busy = false;
        });
    },

    show: function (tab, initial) {
      this.tab = tab;
      Alpine.store("nav").section = tab;
      if (!initial) history.replaceState(null, "", "/admin/" + tab);
      if (this.loaded[tab]) return;
      this.loaded[tab] = true;
      var t = this.tables;
      if (tab === "exams") {
        this.loadExamOptions();
        t.exams.load(1);
      }
      if (tab === "schedules") t.schedules.load(1);
      if (tab === "submissions") {
        // The schedules are what the list can be narrowed to.
        t.schedules.load(1);
        t.submissions.load(1);
      }
      if (tab === "certificates") t.certificates.load(1);
      if (tab === "payments") t.payments.load(1);
      if (tab === "partners") t.partners.load(1);
      if (tab === "teams") t.teams.load(1);
      if (tab === "tokens") {
        t.tokens.load(1);
        t.audit.load(1);
      }
      if (tab === "users") t.users.load(1);
      if (tab === "settings") this.loadSettings();
      if (tab === "email") t.email.load(1);
    },

    // The certificates section has three lists; each loads when first shown.
    showCerts: function (view) {
      this.certView = view;
      var t = view === "templates" ? this.tables.certTemplates : view === "log" ? this.tables.verifications : null;
      if (t && !this.loaded["cert-" + view]) {
        this.loaded["cert-" + view] = true;
        t.load(1);
      }
    },

    showInfo: function (info) {
      this.info = { title: info.title, fields: info.fields, actions: info.actions || [] };
      this.$refs.adminInfoModal.showModal();
    },

    // ---- exams -------------------------------------------------------------

    loadExamOptions: function () {
      var self = this;
      return call("get_exam_options").then(function (o) {
        self.examOptions = o;
      }).catch(function () {});
    },

    // The two rich text boxes are not bound to the form: they are filled
    // when the dialog opens and read as they are typed in.
    syncExamEditors: function () {
      var self = this;
      self.$nextTick(function () {
        self.$refs.examDescriptionEditor.innerHTML = self.examForm.description || "";
        self.$refs.examInstructionsEditor.innerHTML = self.examForm.instructions || "";
      });
    },

    execFormat: function (command) {
      document.execCommand(command, false, null);
    },

    // openExam shows an exam's form, or an empty one for a new exam. What
    // an exam holds is read and written through the studio's calls.
    openExam: function (row) {
      var self = this;
      self.examTab = "details";
      self.loadExamOptions();
      if (!row) {
        self.examForm = newExamForm();
        self.$refs.adminExamModal.showModal();
        self.syncExamEditors();
        return;
      }
      self.run(apiCall({ method: "studio.get_exam_detail", args: { name: row.name } })).then(function (r) {
        self.examForm = examFormFrom(r.message);
        self.$refs.adminExamModal.showModal();
        self.syncExamEditors();
      });
    },

    addExamCategory: function () {
      this.examForm.select_questions.push({ question_category: "", no_of_questions: 1, mark_per_question: 1 });
    },

    examTotal: function (marks) {
      return this.examForm.select_questions.reduce(function (sum, c) {
        return sum + (c.no_of_questions || 0) * (marks ? c.mark_per_question || 0 : 1);
      }, 0);
    },

    uploadExamImage: function (event) {
      var self = this;
      var work = upload(event);
      if (!work) return;
      self.run(work).then(function (url) {
        self.examForm.image = url;
      });
    },

    saveExam: function () {
      var self = this;
      var f = self.examForm;
      var payload = Object.assign({}, f, {
        select_questions: f.select_questions.filter(function (q) { return q.question_category; }),
        show_result_after_date: f.show_result === "After Specific Date" ? f.show_result_after_date : "",
      });
      if (!f.name) delete payload.name;
      self.run(apiCall({ method: "studio.save_exam", args: { data: JSON.stringify(payload) } })).then(function () {
        self.$refs.adminExamModal.close();
        alertOK(f.name ? "Exam saved" : "Exam created");
        self.tables.exams.reload();
      });
    },

    deleteExam: function () {
      var self = this;
      frappe.confirm("<strong>" + frappe.utils.escape_html(self.examForm.name) + "</strong><br>Delete this exam? Its schedules, submissions and certificates are deleted with it.", function () {
        self.run(apiCall({ method: "studio.delete_exam", args: { name: self.examForm.name } })).then(function () {
          self.$refs.adminExamModal.close();
          alertOK("Exam deleted");
          self.tables.exams.reload();
        });
      });
    },

    // ---- schedules ---------------------------------------------------------

    // openBoard shows a schedule's board in its dialog, or brings an open
    // one up to date.
    openBoard: function (name) {
      var self = this;
      self.terminating = false;
      return self.run(call("get_schedule_board", { schedule: name })).then(function (b) {
        self.board = b;
        var modal = self.$refs.adminScheduleModal;
        if (!modal.open) modal.showModal();
      });
    },

    // refreshBoard reloads the open board quietly: no busy state, and a
    // failure (a network blip, an ended session) waits for the next round.
    refreshBoard: function () {
      var self = this;
      var name = self.board.schedule.name;
      call("get_schedule_board", { schedule: name }).then(function (b) {
        if (self.board && self.board.schedule.name === name) self.board = b;
      }).catch(function () {});
    },

    recomputeSchedule: function () {
      var self = this;
      self.run(call("recompute_schedule", { schedule: self.board.schedule.name })).then(function (r) {
        alertOK(r.updated + " result(s) updated");
        self.openBoard(self.board.schedule.name);
      });
    },

    terminateSchedule: function () {
      var self = this;
      var name = self.board.schedule.name;
      self.run(call("terminate_schedule", { schedule: name, confirm: self.terminateConfirm })).then(function (r) {
        alertOK(r.terminated + " exam(s) terminated");
        self.terminateConfirm = "";
        self.openBoard(name);
      });
    },

    addCandidates: function () {
      var self = this;
      var emails = self.bulkEmails.split(/[\s,;]+/).filter(Boolean);
      self.run(call("add_candidates", { schedule: self.board.schedule.name, emails: emails })).then(function (r) {
        var note = r.added + " added";
        if (r.duplicates) note += ", " + r.duplicates + " already registered";
        if (r.invalid_users && r.invalid_users.length) note += ", " + r.invalid_users.length + " not accepted";
        alertOK(note);
        // Addresses that were refused stay in the box to be corrected.
        self.bulkEmails = (r.invalid_users || []).join("\n");
        self.openBoard(self.board.schedule.name);
        self.tables.schedules.reload();
      });
    },

    copyInvite: function () {
      var link = this.board.invite_link;
      if (navigator.clipboard) {
        navigator.clipboard.writeText(link).then(function () {
          alertOK("Invite link copied");
        });
      } else {
        frappe.msgprint({ title: "Invite link", message: frappe.utils.escape_html(link) });
      }
    },

    sendCertificates: function () {
      var self = this;
      self.run(call("send_certificates", { schedule: self.board.schedule.name })).then(function (r) {
        alertOK(r.issued ? r.issued + " certificate(s) issued and emailed" : "Nobody new to certify");
        if (self.loaded.certificates) self.tables.certificates.load(1);
      });
    },

    // ---- submissions -------------------------------------------------------

    setDetail: function (d) {
      this.detail = d;
      this.extraMinutes = d.submission.additional_time_given;
      this.reassignProctor = d.submission.assigned_proctor || "";
      this.reassignEvaluator = d.submission.assigned_evaluator || "";
    },

    openSubmission: function (id) {
      var self = this;
      self.detail = null;
      self.detailMessages = [];
      self.detailVideos = [];
      self.detailScreenshots = [];
      self.detailMediaNote = "";
      self.detailGaze = "";
      self.gaze = null;
      self.currentVideo = "";
      self.run(call("get_submission", { submission: id })).then(function (d) {
        self.setDetail(d);
        self.$refs.adminSubmissionModal.showModal();
        self.loadDetailExtras(id);
      });
    },

    // Messages and recordings come from the submission API. A missing
    // recordings bucket is a note on the page, not an error dialog.
    loadDetailExtras: function (id) {
      var self = this;
      var sub = function (fn) {
        return apiCall({ method: "submission." + fn, args: { exam_submission: id } }).then(function (r) {
          return r.message;
        });
      };
      sub("exam_messages").then(function (r) {
        self.detailMessages = r.messages || [];
      }).catch(function () {});
      Promise.all([sub("exam_video_list"), sub("get_screenshot_list")]).then(function (res) {
        var vids = res[0].videos || {};
        self.detailVideos = Object.keys(vids).sort().map(function (name) {
          return { name: name, url: vids[name] };
        });
        self.currentVideo = self.detailVideos.length ? self.detailVideos[0].url : "";
        self.detailScreenshots = res[1].screenshots || [];
        if (!self.detailVideos.length && !self.detailScreenshots.length) self.detailMediaNote = "No recordings or screenshots.";
      }).catch(function (err) {
        self.detailMediaNote = "Recordings are not available: " + err.message;
      });
    },

    // Gaze charts are drawn on request: the canvas needs its final width,
    // which it only has once the modal is on screen.
    showGaze: function () {
      var self = this;
      var args = { exam_submission: self.detail.submission.name };
      self.run(apiCall({ method: "proctor.get_submission_gaze_data", args: args })).then(function (r) {
        var g = r.message || {};
        if (!g.retina_location_log || !g.retina_location_log.length) {
          self.detailGaze = "none";
          return;
        }
        self.detailGaze = "shown";
        self.$nextTick(function () {
          var canvas = self.$refs.gazeTimeline;
          canvas.width = Math.max(400, canvas.parentElement.clientWidth - 4);
          canvas.height = 420;
          self.gaze = GazeCharts.renderAll({
            retinaLog: g.retina_location_log,
            timelineCanvas: canvas,
            pieCanvas: self.$refs.gazePie,
            faceCountChanges: g.face_count_changes || 0,
            examStartedTime: g.exam_started_time,
            examSubmittedTime: g.exam_submitted_time,
          });
        });
      });
    },

    // After a change to a submission: the lists that show it.
    refreshLists: function () {
      if (this.loaded.submissions) this.tables.submissions.reload();
      if (this.board) this.openBoard(this.board.schedule.name);
    },

    saveExtraTime: function () {
      var self = this;
      var args = { submission: self.detail.submission.name, minutes: self.extraMinutes || 0 };
      self.run(call("set_extra_time", args)).then(function (s) {
        self.detail.submission = s;
        alertOK("Extra time set to " + s.additional_time_given + " minutes");
      });
    },

    reassign: function () {
      var self = this;
      var args = { submission: self.detail.submission.name, proctor: self.reassignProctor, evaluator: self.reassignEvaluator };
      self.run(call("reassign_submission", args)).then(function (s) {
        self.detail.submission = s;
        alertOK("Examiners updated");
        self.refreshLists();
      }).catch(function () {
        self.setDetail(self.detail);
      });
    },

    terminateSubmission: function () {
      var self = this;
      var id = self.detail.submission.name;
      frappe.confirm("Terminate this candidate's exam? This cannot be undone.", function () {
        var work = apiCall({ method: "submission.terminate_exam", args: { exam_submission: id } }).then(function () {
          return call("get_submission", { submission: id });
        });
        self.run(work).then(function (d) {
          self.setDetail(d);
          self.refreshLists();
        });
      });
    },

    // ---- certificates ------------------------------------------------------

    openCertificate: function (ct) {
      var self = this;
      self.showInfo({
        title: "Certificate",
        fields: [
          { label: "Certificate id", value: ct.name, mono: true },
          { label: "Candidate", value: ct.candidate_name },
          { label: "Email", value: ct.candidate },
          { label: "Exam", value: ct.exam_title },
          { label: "Schedule", value: ct.exam_schedule },
          { label: "Template", value: ct.certificate_template || "Default" },
          { label: "Issued", value: day(ct.issue_date) },
          { label: "Expires", value: day(ct.expiry_date) || "Never" },
          { label: "Emailed", value: when(ct.email_sent_at) || "No" },
        ],
        actions: [
          { label: "View", href: "/certificate/" + encodeURIComponent(ct.name) },
          { label: "Resend", run: function () { self.resendCertificate(ct); } },
        ],
      });
    },

    resendCertificate: function (ct) {
      var self = this;
      self.run(call("resend_certificate", { certificate: ct.name })).then(function () {
        alertOK("Certificate emailed to " + ct.candidate);
        self.$refs.adminInfoModal.close();
        self.tables.certificates.reload();
      });
    },

    openVerification: function (v) {
      this.showInfo({
        title: "Certificate verification",
        fields: [
          { label: "When", value: when(v.created_at) },
          { label: "Certificate id", value: v.certificate_id, mono: true },
          { label: "Result", value: v.result, badge: true },
          { label: "Candidate", value: v.candidate_name || "—" },
          { label: "Exam", value: v.exam_title || "—" },
          { label: "Checked by", value: v.verified_by || "—" },
          { label: "IP address", value: v.ip_address || "—", mono: true },
        ],
      });
    },

    // openCertTemplate shows a template's form, or a new one started from
    // the stock template, and previews it.
    openCertTemplate: function (t) {
      var self = this;
      var stock = (self.tables.certTemplates.all || []).find(function (r) { return r.name === "Default Certificate"; });
      self.certForm = t ? { name: t.name, template: t.template, isNew: false } : { name: "", template: stock ? stock.template : "", isNew: true };
      self.certCheck = { image: "", errors: [], warnings: [] };
      self.certStale = false;
      self.$refs.adminCertTemplateModal.showModal();
      if (self.certForm.template.trim()) self.previewCertTemplate();
    },

    saveCertTemplate: function () {
      var self = this;
      var args = { name: self.certForm.name, template: self.certForm.template };
      self.run(call("save_certificate_template", args)).then(function (t) {
        alertOK("Template saved");
        self.certForm = { name: t.name, template: t.template, isNew: false };
        self.tables.certTemplates.reload();
      }, function () {
        // The reason is shown already; the preview shows where.
        self.previewCertTemplate();
      });
    },

    // previewCertTemplate compiles the template with sample values on the
    // server and shows the drawing, or Typst's errors.
    previewCertTemplate: function () {
      var self = this;
      if (self.certChecking) return;
      self.certChecking = true;
      self.certStale = false;
      call("preview_certificate_template", { template: self.certForm.template })
        .then(function (r) {
          self.certCheck = { image: r.image || "", errors: r.errors || [], warnings: r.warnings || [] };
        })
        .catch(function (err) {
          self.certCheck = { image: "", errors: [{ severity: "error", line: 0, column: 0, message: err.message }], warnings: [] };
        })
        .finally(function () {
          self.certChecking = false;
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
      this.certStale = true;
      this.$nextTick(function () {
        ta.focus();
        ta.setSelectionRange(at + text.length, at + text.length);
      });
    },

    deleteCertTemplate: function () {
      var self = this;
      frappe.confirm("<strong>" + frappe.utils.escape_html(self.certForm.name) + "</strong><br>Delete this certificate template?", function () {
        self.run(call("delete_certificate_template", { name: self.certForm.name })).then(function () {
          self.$refs.adminCertTemplateModal.close();
          self.tables.certTemplates.reload();
        });
      });
    },

    // ---- payments ----------------------------------------------------------

    openPayment: function (p) {
      var self = this;
      self.showInfo({
        title: "Payment",
        fields: [
          { label: "Date", value: when(p.created_at) },
          { label: "Status", value: p.status, badge: true },
          { label: "Amount", value: p.currency + " " + Number(p.amount).toFixed(2) },
          { label: "Candidate", value: p.candidate_name },
          { label: "Email", value: p.candidate },
          { label: "Exam", value: p.exam_title },
          { label: "Schedule", value: p.exam_schedule },
          { label: "Order id", value: p.razorpay_order_id, mono: true },
          { label: "Payment id", value: p.razorpay_payment_id || "—", mono: true },
          { label: "Last change", value: when(p.updated_at) },
        ],
        // An order that was never paid has no attempt to open.
        actions: p.exam_submission ? [{ label: "Submission", run: function () { self.openPaymentSubmission(p); } }] : [],
      });
    },

    openPaymentSubmission: function (p) {
      this.$refs.adminInfoModal.close();
      this.show("submissions");
      this.openSubmission(p.exam_submission);
    },

    // ---- partners ----------------------------------------------------------

    // openPartner shows a partner's form and members, or an empty form for
    // a new partner.
    openPartner: function (p) {
      this.selectPartner(p || { name: "" });
      this.$refs.adminPartnerModal.showModal();
    },

    selectPartner: function (p) {
      var self = this;
      self.partner = p;
      self.partnerForm = { partner_name: p.name, description: p.description || "", logo: p.logo || "", is_active: p.name ? !!p.is_active : true };
      self.members = [];
      self.memberEmail = "";
      if (!p.name) return;
      self.run(call("get_partner_users", { partner: p.name })).then(function (list) {
        self.members = list;
      });
    },

    // A saved partner stays open: a new one can be given its members.
    savePartner: function () {
      var self = this;
      var args = Object.assign({ name: self.partner.name }, self.partnerForm);
      self.run(call("save_partner", args)).then(function (p) {
        alertOK("Partner saved");
        self.selectPartner(p);
        self.tables.partners.reload();
      });
    },

    // The logo is uploaded first; it is kept once the partner is saved.
    uploadPartnerLogo: function (event) {
      var self = this;
      var work = upload(event);
      if (!work) return;
      self.run(work).then(function (url) {
        self.partnerForm.logo = url;
        alertOK("Logo uploaded. Save to keep it.");
      });
    },

    deletePartner: function () {
      var self = this;
      frappe.confirm("<strong>" + frappe.utils.escape_html(self.partner.name) + "</strong><br>Delete this partner? Its exams and questions must be removed first.", function () {
        self.run(call("delete_partner", { partner: self.partner.name })).then(function () {
          self.$refs.adminPartnerModal.close();
          self.tables.partners.reload();
        });
      });
    },

    addMember: function () {
      var self = this;
      self.run(call("add_partner_user", { partner: self.partner.name, email: self.memberEmail.trim() })).then(function () {
        self.selectPartner(self.partner);
        self.tables.partners.reload();
      });
    },

    removeMember: function (m) {
      var self = this;
      self.run(call("remove_partner_user", { partner: self.partner.name, user: m.id })).then(function () {
        self.selectPartner(self.partner);
        self.tables.partners.reload();
      });
    },

    // ---- exam teams --------------------------------------------------------

    // The teams this one can share with.
    otherTeams: function () {
      var self = this;
      return self.tables.teams.all.filter(function (t) {
        return !self.team || t.name !== self.team.name;
      });
    },

    // openTeam shows a team's form and managers, or an empty form for a new
    // team.
    openTeam: function (t) {
      this.selectTeam(t || { name: "" });
      this.$refs.adminTeamModal.showModal();
    },

    selectTeam: function (t) {
      var self = this;
      self.team = t;
      self.teamForm = newTeamForm();
      self.teamManagers = [];
      self.teamManagerEmail = "";
      if (!t.name) return;
      self.teamForm = {
        team_name: t.name,
        description: t.description || "",
        questions_visibility: t.questions_visibility || "team",
        questions_teams: (t.questions_teams || []).slice(),
        results_visibility: t.results_visibility || "team",
        results_teams: (t.results_teams || []).slice(),
      };
      self.grants = {};
      if (t.name) self.loadGrants(t.name);
      self.run(call("get_team_managers", { team: t.name })).then(function (list) {
        self.teamManagers = list;
      });
    },

    // A saved team stays open: a new one can be given its managers.
    saveTeam: function () {
      var self = this;
      var args = Object.assign({ name: self.team.name }, self.teamForm);
      self.run(call("save_team", args)).then(function (t) {
        alertOK("Team saved");
        self.selectTeam(t);
        self.tables.teams.reload();
      });
    },

    deleteTeam: function () {
      var self = this;
      frappe.confirm("<strong>" + frappe.utils.escape_html(self.team.name) + "</strong><br>Delete this team? Its exams and question categories must be moved or deleted first.", function () {
        self.run(call("delete_team", { team: self.team.name })).then(function () {
          self.$refs.adminTeamModal.close();
          self.tables.teams.reload();
        });
      });
    },

    addTeamManager: function () {
      var self = this;
      self.run(call("add_team_manager", { team: self.team.name, email: self.teamManagerEmail.trim() })).then(function () {
        self.selectTeam(self.team);
        self.tables.teams.reload();
      });
    },

    removeTeamManager: function (m) {
      var self = this;
      self.run(call("remove_team_manager", { team: self.team.name, user: m.id })).then(function () {
        self.selectTeam(self.team);
        self.tables.teams.reload();
      });
    },

    // ---- MCP access and API tokens -----------------------------------------

    // loadChannels fetches the per-channel catalogue once.
    loadChannels: function () {
      var self = this;
      if (self.channels) return Promise.resolve(self.channels);
      return call("get_team_grants").then(function (r) {
        self.channels = r.channels;
        return r.channels;
      });
    },

    loadGrants: function (team) {
      var self = this;
      Promise.all([
        self.loadChannels(),
        call("get_team_grant", { team: team, channel: "mcp" }),
        call("get_team_grant", { team: team, channel: "api" }),
      ]).then(function (r) {
        if (!self.team || self.team.name !== team) return;
        var g = {};
        [r[1], r[2]].forEach(function (x) {
          g[x.channel] = { enabled: x.enabled, permissions: (x.permissions || []).slice(), max_ttl_days: x.max_ttl_days };
        });
        self.grants = g;
      });
    },

    saveGrant: function (ch) {
      var self = this;
      var name = ch === "api" ? "API access" : "MCP access";
      var args = Object.assign({ team: self.team.name, channel: ch }, self.grants[ch]);
      self.run(call("set_team_grant", args)).then(function (g) {
        self.grants[ch] = { enabled: g.enabled, permissions: (g.permissions || []).slice(), max_ttl_days: g.max_ttl_days };
        alertOK(g.enabled ? name + " saved" : name + " turned off");
      });
    },

    openTeamToken: function () {
      var self = this;
      self.teamToken = { label: "", team: "", permissions: [], ttl_days: 90 };
      call("get_team_grants").then(function (r) {
        self.channels = r.channels;
        self.apiGrants = (r.grants || []).filter(function (g) {
          return g.channel === "api" && g.enabled && (g.permissions || []).length > 0;
        });
        if (self.apiGrants.length === 1) self.pickTokenTeam(self.apiGrants[0].team_id);
      });
      self.$refs.adminTeamTokenModal.showModal();
    },

    tokenGrant: function () {
      var team = this.teamToken && this.teamToken.team;
      return this.apiGrants.find(function (g) { return g.team_id === team; }) || null;
    },

    // tokenAllowed lists what the chosen team's API grant offers, reads
    // implied by its writes included.
    tokenAllowed: function () {
      var g = this.tokenGrant();
      if (!g || !this.channels) return [];
      var set = {};
      g.permissions.forEach(function (p) {
        set[p] = true;
        if (/:write$/.test(p)) set[p.replace(/:write$/, ":read")] = true;
      });
      return this.channels.api.permissions.filter(function (p) { return set[p.name]; });
    },

    tokenTTLs: function () {
      var g = this.tokenGrant();
      var all = this.channels ? this.channels.api.ttl_days : [];
      return all.filter(function (d) { return !g || d <= g.max_ttl_days; });
    },

    pickTokenTeam: function (team) {
      this.teamToken.team = team;
      var g = this.tokenGrant();
      this.teamToken.permissions = this.tokenAllowed().map(function (p) { return p.name; });
      if (g && this.teamToken.ttl_days > g.max_ttl_days) this.teamToken.ttl_days = g.max_ttl_days;
    },

    createTeamToken: function () {
      var self = this;
      self.run(call("create_team_token", self.teamToken)).then(function (r) {
        self.$refs.adminTeamTokenModal.close();
        self.copied = "";
        self.tokenMade = r;
        self.$refs.adminTokenMadeModal.showModal();
        self.tables.tokens.reload();
        self.tables.audit.reload();
      });
    },

    // curlExample is a first call with the token just made.
    curlExample: function () {
      if (!this.tokenMade) return "";
      return "curl -H \"Authorization: Bearer " + this.tokenMade.token + "\" " + this.tokenMade.api_url + "/me";
    },

    copyText: function (what, text) {
      var self = this;
      navigator.clipboard.writeText(text).then(function () { self.copied = what; });
    },

    openToken: function (r) {
      var self = this;
      self.showInfo({
        title: "API token \u201c" + r.label + "\u201d",
        fields: [
          { label: "Status", value: tokenStatus(r), badge: true },
          { label: "Kind", value: tokenKind(r) },
          { label: r.kind === "team" ? "Made by" : "User", value: (r.kind === "team" ? r.created_by : r.user) || "\u2014" },
          { label: "Team", value: r.team_id },
          { label: "Permissions", value: (r.permissions || []).join(", "), mono: true },
          { label: "Ends in", value: "\u2026" + r.hint, mono: true },
          { label: "Made", value: when(r.created_at) },
          { label: "Expires", value: when(r.expires_at) },
          { label: "Last used", value: r.last_used_at ? when(r.last_used_at) + (r.last_used_ip ? " from " + r.last_used_ip : "") : "never" },
          { label: "Revoked", value: r.revoked_at ? when(r.revoked_at) : "\u2014" },
        ],
        actions: tokenStatus(r) === "Active" ? [{ label: "Revoke", run: function () { self.revokeToken(r); } }] : [],
      });
    },

    revokeToken: function (r) {
      var self = this;
      var whose = r.kind === "team" ? "the team " + r.team_id : r.user;
      frappe.confirm("Revoke the token <strong>" + frappe.utils.escape_html(r.label) + "</strong> of " +
        frappe.utils.escape_html(whose) + "? Whatever uses it stops working at once.", function () {
        self.run(call("revoke_token", { id: r.id })).then(function () {
          self.$refs.adminInfoModal.close();
          alertOK("Token revoked");
          self.tables.tokens.reload();
          self.tables.audit.reload();
        });
      });
    },

    openAudit: function (r) {
      this.showInfo({
        title: "Audit entry",
        fields: [
          { label: "When", value: when(r.at) },
          { label: "Outcome", value: r.outcome, badge: true },
          { label: "User", value: r.user || "\u2014" },
          { label: "Token", value: r.token_label || "\u2014" },
          { label: "Team", value: r.team_id || "\u2014" },
          { label: "Channel", value: r.channel },
          { label: "Action", value: r.action, mono: true },
          { label: "On", value: r.target || "\u2014", mono: true },
          { label: "IP", value: r.ip || "\u2014", mono: true },
        ],
      });
    },

    // ---- users -------------------------------------------------------------

    openUserModal: function (u) {
      this.userForm = u
        ? { id: u.id, email: u.email, first_name: u.first_name, last_name: u.last_name, roles: (u.roles || []).slice(), enabled: u.enabled, was: u }
        : { id: 0, email: "", first_name: "", last_name: "", roles: ["candidate"], enabled: true, send_invite: true };
      this.$refs.adminUserModal.showModal();
    },

    saveUser: function () {
      var self = this;
      var f = self.userForm;
      var work;
      if (!f.id) {
        work = call("create_user", {
          email: f.email, first_name: f.first_name, last_name: f.last_name, roles: f.roles, send_invite: f.send_invite ? 1 : 0,
        });
      } else {
        // Only what changed is sent, each as its own guarded call.
        work = call("update_user", { user: f.id, first_name: f.first_name, last_name: f.last_name }).then(function () {
          return call("set_user_roles", { user: f.id, roles: f.roles });
        });
        if (f.enabled !== f.was.enabled) {
          work = work.then(function () {
            return call("set_user_enabled", { user: f.id, enabled: f.enabled ? 1 : 0 });
          });
        }
      }
      self.run(work).then(function () {
        self.$refs.adminUserModal.close();
        alertOK("User saved");
        self.tables.users.reload();
      });
    },

    // An import runs on the server after the upload; the dialog follows it.
    openImportModal: function () {
      var self = this;
      self.importResult = null;
      self.$refs.adminImportModal.showModal();
      // Show an import that is still running, e.g. after a reload.
      call("get_user_import", {}).then(function (r) {
        if (r && !self.importResult && self.importRunning(r)) self.followImport(r);
      });
    },

    importRunning: function (imp) {
      return !!imp && (imp.status === "Pending" || imp.status === "Running");
    },

    importUsers: function (event) {
      var self = this;
      var file = event.target.files[0];
      event.target.value = "";
      if (!file) return;
      if (file.size > 5 * 1024 * 1024) {
        frappe.msgprint({ title: "Error", message: "The file is larger than 5 MB." });
        return;
      }
      var work = file.text().then(function (text) {
        return call("import_users", { csv: text, send_invite: self.importInvite ? 1 : 0 });
      });
      self.run(work).then(function (r) {
        self.followImport(r);
      });
    },

    // followImport shows an import and asks again every second until it ends.
    followImport: function (imp) {
      var self = this;
      self.importResult = imp;
      clearTimeout(self.importTimer);
      if (!self.importRunning(imp)) {
        self.tables.users.load(1);
        return;
      }
      self.importTimer = setTimeout(function () {
        call("get_user_import", { id: imp.id }).then(
          function (r) { self.followImport(r || imp); },
          function () { self.followImport(imp); }
        );
      }, 1000);
    },

    sendPasswordLink: function () {
      this.run(call("send_password_link", { user: this.userForm.id })).then(function () {
        alertOK("Password link sent");
      });
    },

    // ---- settings ----------------------------------------------------------

    applySettings: function (s) {
      this.settingsForm = settingsFormFrom(s);
      this.settingsSaved = settingsFormFrom(s);
    },

    applySettingsMeta: function (r) {
      if (r && r.configured) this.configured = r.configured;
      if (r && r.secrets) this.secrets = Object.assign({}, this.secrets, r.secrets);
      if (r && r.site_defaults) this.siteDefaults = r.site_defaults;
    },

    loadSettings: function () {
      var self = this;
      self.run(call("get_settings")).then(function (r) {
        self.applySettings(r.settings);
        self.applySettingsMeta(r);
      });
      self.loadDemoExams();
    },

    loadDemoExams: function () {
      var self = this;
      return Promise.all([call("get_demo_exams"), call("get_demo_quizzes")]).then(function (lists) {
        self.demoExams = lists[0] || [];
        self.demoQuizzes = lists[1] || [];
      });
    },

    demoQuizFacts: function (d) {
      return d.questions + " questions · " + (d.quiz_mode === "Kahoot" ? "Live, hosted (Kahoot style)" : "Simple, self-paced");
    },

    // Lands in the studio as a draft with a PIN, ready to publish.
    importDemoQuiz: function (d) {
      var self = this;
      self.run(call("import_demo_quiz", { key: d.key })).then(function (r) {
        alertOK(r.created ? "Imported " + r.title + " as a draft" : r.title + " is already imported");
        return self.loadDemoExams();
      });
    },

    demoExamFacts: function (d) {
      return d.questions + " questions from a bank of " + d.bank + " · " + d.question_type + " · " + d.duration + " min";
    },

    // Importing a demo exam twice adds nothing: the server answers with the
    // exam that is already there.
    importDemoExam: function (d) {
      var self = this;
      self.run(call("import_demo_exam", { key: d.key })).then(function (r) {
        alertOK(r.created ? "Imported " + r.title : r.title + " is already imported");
        return self.loadDemoExams();
      });
    },

    isPartSet: function (key) {
      var part = this.settingsParts[key];
      if (part.site) return String((this.settingsSaved.site || {})[part.site] || "").trim() !== "";
      if (part.flag) return !!this.settingsSaved[part.flag];
      if (part.field) return String(this.settingsSaved[part.field] || "").trim() !== "";
      return !!this.configured[part.config];
    },

    settingsTitle: function () {
      var section = this.settingsSection;
      var found = this.settingsSections.find(function (s) { return s.key === section; });
      return found ? found.label : "Settings";
    },

    // Uploads an image for one of the App settings (logo, logo_dark,
    // favicon); saving the settings keeps it.
    uploadSiteImage: function (field, event) {
      var self = this;
      var work = upload(event);
      if (!work) return;
      self.run(work).then(function (url) {
        self.settingsForm.site[field] = url;
        alertOK("Image uploaded. Save to keep it.");
      });
    },

    // The time a zone shows now, to check the choice by.
    zoneNow: function (tz) {
      try {
        return new Intl.DateTimeFormat("en-GB", {
          timeZone: tz || undefined, weekday: "short", hour: "2-digit", minute: "2-digit", timeZoneName: "short",
        }).format(new Date());
      } catch (e) {
        return "";
      }
    },

    selectAIProvider: function (provider) {
      this.settingsForm.ai.provider = provider;
    },

    aiProviderHint: function () {
      return this.aiProviderHints[this.settingsForm.ai.provider] || "";
    },

    selectEmailAdapter: function (adapter) {
      this.settingsForm.email.adapter = adapter;
    },

    loadStorageReport: function () {
      var self = this;
      self.run(call("get_storage_report")).then(function (r) {
        self.storageReport = r;
      });
    },

    bytes: function (n) {
      n = Number(n) || 0;
      var units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
      var i = 0;
      while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
      return (i ? n.toFixed(1) : String(n)) + " " + units[i];
    },

    percent: function (part, whole) {
      if (!whole) return 0;
      return Math.min(100, Math.round(100 * part / whole));
    },

    testStorage: function () {
      var self = this;
      self.storageCheck = null;
      self.run(call("test_storage")).then(function (r) {
        self.storageCheck = r;
      });
    },

    saveSettings: function () {
      var self = this;
      this.run(call("save_settings", this.settingsForm)).then(function (r) {
        var data = r && r.settings ? r : { settings: r };
        self.applySettings(data.settings);
        self.applySettingsMeta(data);
        alertOK("Settings saved");
      });
    },

    // ---- email templates ---------------------------------------------------

    openEmail: function (t) {
      this.emailPreview = "";
      this.emailForm = { id: t.id, subject: t.subject, body: t.body };
      this.$refs.adminEmailModal.showModal();
    },

    previewEmail: function () {
      // Inert template parsing avoids fetching resources from email markup.
      // The preview stays isolated from the app and never loads remote assets.
      var template = document.createElement("template");
      template.innerHTML = this.emailForm.body;
      template.content.querySelectorAll("meta, base, script, iframe, object, embed, link").forEach(function (node) {
        node.remove();
      });
      this.emailPreview = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'">` + template.innerHTML;
    },

    saveEmail: function () {
      var self = this;
      self.run(call("save_email_template", self.emailForm)).then(function () {
        self.$refs.adminEmailModal.close();
        alertOK("Template saved");
        self.tables.email.reload();
      });
    },
  };
}
