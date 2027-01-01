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
    invigil.show_alert({ message: message, indicator: "green" });
  }

  function newSettingsForm() {
    return {
      allowed_email_domains: "",
      allow_signup: false,
      linkedin_share_text: "",
      x_share_text: "",
      default_text_model: "",
      default_image_model: "",
      site: { name: "", logo: "", logo_dark: "", favicon: "", contact_email: "", timezone: "", accent_color: "", default_theme: "", footer_html: "" },
      email: {
        adapter: "smtp",
        smtp: { host: "", port: 587, username: "", password: "", from: "", tls: "starttls" },
        gmail: { client_id: "", client_secret: "", refresh_token: "", from: "" },
        microsoft: { tenant_id: "", client_id: "", client_secret: "", from: "" },
        // Empty: the adapter's default rate (MAIL_RATES).
        rate_per_minute: "",
      },
      recording_retention_days: 365,
      outbox_retention_days: 90,
      storage: { provider: "filesystem", max_size: "", endpoint: "", region: "", bucket: "", access_key: "", secret_key: "", admin_endpoint: "", admin_token: "" },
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
    out.outbox_retention_days = s.outbox_retention_days || 90;
    if (s.site) out.site = Object.assign(out.site, s.site);
    if (s.email) {
      out.email.adapter = s.email.adapter || "smtp";
      out.email.smtp = Object.assign(out.email.smtp, s.email.smtp || {});
      out.email.gmail = Object.assign(out.email.gmail, s.email.gmail || {});
      out.email.microsoft = Object.assign(out.email.microsoft, s.email.microsoft || {});
      out.email.rate_per_minute = s.email.rate_per_minute || "";
    }
    if (s.storage) out.storage = Object.assign(out.storage, s.storage);
    if (s.oidc) out.oidc = Object.assign(out.oidc, s.oidc);
    if (s.ai) out.ai = Object.assign(out.ai, s.ai);
    if (s.payments) out.payments = Object.assign(out.payments, s.payments);
    return out;
  }


  // The component, once Alpine has made it: what the tables below call back.
  var app = null;
  // The submission page's recordings player (VideoPlayer). Kept out of the
  // reactive state: nothing renders from it, playerIndex is what shows.
  var player = null;

  function when(v) {
    return v ? invigil.datetime.str_to_user(v) : "";
  }

  // tokenKind names a token's kind.
  function tokenKind(r) {
    return r.kind === "team" ? "Team (API)" : "Personal (MCP)";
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

  // dateText writes a date as the tables do: "30 Dec 2026", with time
  // "30 Dec 2026, 13:22".
  function dateText(v, time) {
    return v ? DataTable.date(v, time) : "";
  }

  function plural(n, one, many) {
    return n + " " + (n === 1 ? one : many);
  }

  // clip shortens a line of text to n characters.
  function clip(text, n) {
    text = text || "";
    return text.length > n ? text.slice(0, n - 1) + "\u2026" : text;
  }

  // download fetches a file and saves it under the name the server gives;
  // a refusal is thrown with the server's message, to be shown.
  function download(url, fallback) {
    return fetch(url, { credentials: "same-origin" }).then(function (r) {
      if (!r.ok) {
        return r.text().then(function (t) {
          var msg = "";
          try { msg = JSON.parse(t).message; } catch (_) {}
          throw new Error(typeof msg === "string" && msg ? msg : "The file could not be made (" + r.status + ")");
        });
      }
      var m = /filename="([^"]+)"/.exec(r.headers.get("Content-Disposition") || "");
      return r.blob().then(function (b) {
        var a = document.createElement("a");
        a.href = URL.createObjectURL(b);
        a.download = m ? m[1] : fallback;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
      });
    });
  }

  // textOf is the text of some HTML, without its markup.
  function textOf(html) {
    var el = document.createElement("div");
    el.innerHTML = html || "";
    return (el.textContent || "").replace(/\s+/g, " ").trim();
  }

  // questionFormOf is the form of a question's page: four options (or four
  // accepted answers) whether used or not, and the help quiz as rows.
  function questionFormOf(q) {
    var options = (q.options || []).map(function (o) {
      return { text: o.text || "", is_correct: !!o.is_correct, explanation: o.explanation || "", image: o.image || "" };
    });
    while (options.length < 4) options.push({ text: "", is_correct: false, explanation: "", image: "" });
    var answers = (q.possible_answers || []).slice();
    while (answers.length < 4) answers.push("");
    return {
      type: q.type, question: q.question || "", category: q.category || "", mark: q.mark, difficulty: q.difficulty || "",
      options: options, possible_answers: answers,
      help_show: q.help_show || "Do not show", help_type: q.help_type || "Text", help_link: q.help_link || "", help_text: q.help_text || "",
      help_quiz: (q.help_quiz || []).map(function (r) {
        return { quiz_question: r.quiz_question, choice_1: r.choice_1, choice_2: r.choice_2, choice_3: r.choice_3 || "", correct_choice: String(r.correct_choice) };
      }),
      description_image: q.description_image || "", helper_text_image: q.helper_text_image || "",
    };
  }

  // The columns of a list of questions, the whole site's or a category's.
  var DIFFICULTIES = [
    { value: "Simple", label: "Simple", variant: "secondary" },
    { value: "Medium", label: "Medium", variant: "secondary" },
    { value: "Hard", label: "Hard", variant: "secondary" },
    { value: "-", label: "Not set", variant: "secondary" },
  ];
  // bulkSelect ticks rows of a list of kind (question or category), to
  // archive, bring back or delete many at a time. Archive takes the live
  // ones of the ticked, Unarchive those archived by themselves (a question
  // archived with its category comes back with it).
  function bulkSelect(kind) {
    return {
      key: function (r) { return r.name; },
      actions: function (rows) {
        var live = rows.filter(function (r) { return !r.archived; });
        var back = rows.filter(function (r) { return r.archived && !r.archived_via; });
        var label = function (verb, n) { return n === rows.length ? verb : verb + " " + n; };
        var out = [];
        if (live.length) out.push({ label: label("Archive", live.length), run: function () { app.bulkRecords(kind, "archive", live); } });
        if (back.length) out.push({ label: label("Unarchive", back.length), run: function () { app.bulkRecords(kind, "unarchive", back); } });
        out.push({ label: "Delete", danger: true, run: function () { app.bulkRecords(kind, "delete", rows); } });
        return out;
      },
    };
  }

  var QUESTION_COLUMNS = {
    question: { key: "question", label: "Question", type: "text", value: function (r) { return r.text; },
      text: function (r) { return clip(r.text, 140); } },
    type: { key: "type", label: "Type", type: "enum", quick: true, arg: "type",
      options: [{ value: "Choices", label: "Choices", variant: "secondary" }, { value: "User Input", label: "User Input", variant: "secondary" }] },
    mark: { key: "mark", label: "Marks", type: "number" },
    difficulty: { key: "difficulty", label: "Difficulty", type: "enum", arg: "difficulty", value: function (r) { return r.difficulty || "-"; },
      options: DIFFICULTIES },
    exams: { key: "exams", label: "In exams", type: "number", value: function (r) { return r.exam_count; } },
    updated: { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.updated_at; } },
  };

  // dataTable is one list of the page, drawn by DataTable (datatable.js)
  // into the element <div data-table="name">. It mounts when first loaded.
  //
  // A table with `method` asks the server for each page: its search, sort
  // and pages, and the filters the call takes, one choice each (a column's
  // `arg` names the call's argument; `toArg` turns the choice into it).
  // One with `list` loads all of its rows once; every filter works on it.
  //
  // A table with `kind` lists records that archive and delete (see
  // invigil.records): archived rows are behind its "Archived N" button and
  // each row has a "..." menu with Archive (or Unarchive) and Delete. With
  // `withArchived` the archived rows are listed with the others, badged.
  //
  // What the page reads: total (for the heading's count) and, for a `list`
  // table, all (every row, as loaded).
  function dataTable(def) {
    var dt = null;
    var host = null;
    var fetched = false;
    var rows = [];

    // alive says whether the table is mounted where the page still shows
    // it; one whose element Alpine took away (an x-if) is let go.
    function alive() {
      if (dt && !host.isConnected) {
        dt.destroy();
        dt = null;
      }
      return !!dt;
    }

    var archive = def.kind ? { is: function (r) { return !!r.archived; }, label: invigil.records.label, toggle: !def.withArchived } : null;

    function source(self) {
      if (def.list) {
        var local = DataTable.client(function () { return rows; }, def.columns, archive);
        var src = function (q) {
          var ready = fetched ? Promise.resolve() : def.list().then(function (list) {
            rows = list || [];
            fetched = true;
            self.all = rows;
          });
          return ready.then(function () { return local(q); });
        };
        src.facets = local.facets;
        return src;
      }
      var cols = {};
      def.columns.forEach(function (c) { cols[c.key] = c; });
      var server = function (q) {
        var args = Object.assign({
          search: q.search, page: q.page, page_size: q.size,
          sort: q.sort ? q.sort.column : "", dir: q.sort ? q.sort.dir : "asc",
        }, def.args ? def.args() : {});
        if (def.kind) args.archived = def.withArchived ? "all" : q.archived ? "archived" : "";
        q.filters.forEach(function (f) {
          var c = cols[f.column];
          if (c && c.arg) args[c.arg] = c.toArg ? c.toArg(f.value) : f.value;
        });
        self.args = args;
        return call(def.method, args).then(function (r) {
          // loaded sees the whole reply, for what comes with the rows.
          if (def.loaded) def.loaded(r);
          return { rows: r[def.rows] || [], total: r.total || 0, archived: r.archived_total };
        });
      };
      server.single = true;
      server.any = false;
      return server;
    }

    // A server list filters only the columns its call takes, by one choice.
    var columns = def.columns.map(function (c) {
      if (def.list) return c;
      return Object.assign({}, c, { ops: c.arg ? c.ops || ["is"] : [] });
    });

    return {
      total: 0,
      all: [],
      // args are what a server list last asked for: its search, filters
      // and order (an export of what it shows reads them).
      args: {},

      load: function () {
        var self = this;
        if (alive()) return dt.reload();
        // Mounted once Alpine has drawn the section, so that the table can
        // tell it is on screen and read its view from the address.
        Alpine.nextTick(function () { self.mount(); });
      },

      mount: function () {
        var self = this;
        if (alive()) return;
        var el = document.querySelector('[data-table="' + def.name + '"]');
        if (!el) return;
        host = el;
        var src = source(self);
        var counted = function (q) {
          return src(q).then(function (r) {
            self.total = r.total;
            return r;
          });
        };
        counted.facets = src.facets;
        counted.single = src.single;
        counted.any = src.any;
        dt = DataTable(el, {
          columns: columns,
          source: counted,
          state: def.state,
          url: def.url !== false,
          searchLabel: def.hint,
          empty: def.empty,
          nothing: def.nothing,
          onRow: def.open,
          rowHref: def.href,
          archive: archive,
          rowMenu: def.kind ? function (r) { return app.recordActions(def.kind, def.id ? def.id(r) : r.name, r); } : null,
          select: def.select || null,
        });
      },

      // reload asks the server again and stays on the page.
      reload: function () {
        fetched = false;
        if (alive()) dt.reload();
      },

      // clear drops the search and filters, back to the table's first view.
      clear: function () {
        if (alive()) dt.setState(Object.assign({}, def.state));
        else this.load();
      },

      // sync puts the table's view in the address, for a section shown again.
      sync: function () {
        if (alive()) dt.sync();
      },
    };
  }

  // options turns names into choices.
  function names(list) {
    return (list || []).map(function (n) { return { value: n, label: n }; });
  }

  // seen is the distinct values of a loaded list, as choices.
  function seen(list, get) {
    var out = {};
    (list || []).forEach(function (r) {
      var v = get(r);
      if (v !== null && v !== undefined && v !== "") out[v] = true;
    });
    return names(Object.keys(out).sort());
  }

  // RECORDS are the sections whose rows open as a page of their own,
  // /admin/<section>/<id>, and the tabs of that page; the first tab is the
  // one the bare address shows, the others are /admin/<section>/<id>/<tab>.
  // The server (adminRecords in handlers_admin.go) knows the same tabs.
  // /admin/exams/new is a new exam's page (the server makes exam ids, so
  // none is "new"); a new team, partner or user is made in a dialog, as a
  // team's or partner's name is its address. A user's address is their id,
  // not their email.
  // RECORD_KIND is the kind (for archive and delete) of each section's
  // records.
  var RECORD_KIND = {
    exams: "exam", categories: "category", questions: "question", schedules: "schedule", submissions: "submission", partners: "partner", teams: "team",
    "certificate-templates": "certificate_template",
  };

  var RECORDS = {
    schedules: ["candidates", "actions"],
    submissions: ["overview", "messages", "gaze", "recordings"],
    exams: ["details", "questions"],
    categories: ["details", "questions"],
    questions: ["question", "help", "images"],
    teams: ["details", "managers", "access", "tokens"],
    users: ["details", "submissions"],
    partners: ["details", "members"],
    certificates: ["certificate", "verifications"],
    payments: ["details", "orders"],
    email: ["wording"],
    "certificate-templates": ["template", "exams"],
    outbox: ["message"],
  };

  // OUTBOX_TYPES name the types of message the outbox holds (only email is
  // sent today; core.OutboxTypes).
  var OUTBOX_TYPES = { email: "Email" };

  // OUTBOX_PRIORITIES name the outbox's priorities (core.PriorityUrgent...).
  var OUTBOX_PRIORITIES = ["Urgent", "Normal", "Bulk"];

  // MAIL_RATES are the default sending rates, a minute, of each email
  // adapter (mailer.DefaultRate).
  var MAIL_RATES = { smtp: 300, gmail: 60, microsoft: 30 };

  // stripActive parses email markup inertly (a template fetches nothing)
  // and drops what could run or load: the preview stays isolated from the
  // app and never loads remote assets.
  function stripActive(html) {
    var template = document.createElement("template");
    template.innerHTML = html || "";
    template.content.querySelectorAll("meta, base, script, iframe, object, embed, link").forEach(function (node) {
      node.remove();
    });
    return template.innerHTML;
  }

  // withMailCSP puts a policy in an email that blocks everything but its
  // own styles and inline images, for an iframe's srcdoc.
  function withMailCSP(body) {
    var csp = `<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'; img-src data:; base-uri 'none'">`;
    return body.indexOf("<head>") !== -1 ? body.replace("<head>", "<head>" + csp) : csp + body;
  }

  // inertMail is a stored mail (a whole document, layout and all) made safe
  // to draw: its <head> is dropped by a template parse, so the layout's
  // styles are kept by reading the document with DOMParser, which runs and
  // fetches nothing either.
  function inertMail(html) {
    var doc = new DOMParser().parseFromString(html || "", "text/html");
    doc.querySelectorAll("meta, base, script, iframe, object, embed, link").forEach(function (node) {
      node.remove();
    });
    return withMailCSP("<!DOCTYPE html>" + doc.documentElement.outerHTML);
  }

  // decode is one part of a path, decoded; a broken escape stays as it is.
  function decode(p) {
    try { return decodeURIComponent(p); } catch (_) { return p; }
  }

  // How a team shares its questions or results.
  var SHARING = [
    { value: "team", label: "This team only", variant: "secondary" },
    { value: "all", label: "All teams", variant: "secondary" },
    { value: "selected", label: "Selected teams", variant: "secondary" },
  ];

  // badge gives words the colour statusVariant picks for them.
  function badges(words) {
    return words.map(function (w) {
      var o = typeof w === "object" ? w : { value: w, label: w };
      return Object.assign({ variant: statusVariant(o.value) }, o);
    });
  }

  function newExamForm() {
    return Object.assign({
      name: "",
      title: "",
      duration: 60,
      pass_percentage: 50,
      question_type: "Choices",
      description: "",
      instructions: "",
      randomize_questions: false,
      question_subset: 0,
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
      allow_answer_review: false,
      enable_chat: false,
      enable_calculator: true,
      max_warning_count: 3,
      image: "",
      show_result: "After Schedule Completion",
      show_result_after_date: "",
      evaluation_ends_in_days: 3,
      leaderboard: "No Leaderboard",
      leaderboard_rows: 10,
    }, window.examRules());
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
    f._pool = examPoolOf(e);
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
    return fetch("/api/upload", { method: "POST", body: form, headers: { "X-CSRF-Token": invigil.csrf_token } })
      .then(function (r) {
        return r.json().catch(function () { return {}; }).then(function (d) {
          if (r.ok && d.message && d.message.file_url) return d.message.file_url;
          throw new Error(typeof d.message === "string" ? d.message : "Upload failed");
        });
      });
  }

  // The certificate template editor (cert-editor.js) is mixed in below.
  return Object.assign({
    tab: data.tab || "schedules",
    roles: data.roles || [],
    me: data.me,
    busy: false,
    loaded: {},

    // Every list of the page (see dataTable). The keys of a server list's
    // columns are the sort names its call knows.
    tables: {
      exams: dataTable({
        name: "exams", hint: "Search by title", empty: "No exams match.", method: "get_exams", rows: "exams", kind: "exam",
        open: function (r) { app.openExam(r.name); },
        href: function (r) { return app.recordURL("exams", r.name); },
        columns: [
          { key: "title", label: "Exam", type: "text", sub: function (r) { return r.name; } },
          { key: "type", label: "Question type", type: "enum", hidden: true, arg: "question_type", value: function (r) { return r.question_type; },
            options: ["Choices", "User Input", "Mixed"] },
          { key: "questions", label: "Questions", type: "number", value: function (r) { return r.total_questions; } },
          { key: "marks", label: "Marks", type: "number", hidden: true, value: function (r) { return r.total_marks; } },
          { key: "duration", label: "Duration", type: "number", value: function (r) { return r.duration; }, text: function (r) { return r.duration + " min"; } },
          { key: "schedules", label: "Schedules", type: "number", value: function (r) { return r.schedule_count; } },
          { key: "team", label: "Team", type: "enum", hidden: true, arg: "team", value: function (r) { return r.team; },
            options: function () { return [{ value: "-", label: "No team" }].concat(names(app.examOptions.teams)); } },
          { key: "partner", label: "Partner", type: "enum", hidden: true, arg: "partner", value: function (r) { return r.partner; },
            options: function () { return [{ value: "-", label: "No partner" }].concat(names(app.examOptions.partners)); } },
          { key: "seb", label: "Browser", type: "enum", quick: true, sort: false, arg: "browser", value: function (r) { return r.require_seb ? "seb" : "any"; },
            options: [{ value: "seb", label: "SEB", variant: "info" }, { value: "any", label: "Any", variant: "secondary" }],
            choices: [{ value: "seb", label: "Safe Exam Browser only" }, { value: "any", label: "No browser requirement" }] },
          { key: "public", label: "Listing", type: "enum", quick: true, arg: "visibility", value: function (r) { return r.is_public ? "public" : "private"; },
            options: [{ value: "public", label: "Public", variant: "secondary" }, { value: "private", label: "Private", variant: "secondary" }] },
          { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.updated_at; } },
        ],
      }),

      categories: dataTable({
        name: "categories", hint: "Search by name", empty: "No categories match.", method: "get_categories", rows: "categories", kind: "category",
        select: bulkSelect("category"),
        open: function (r) { app.openCategory(r.name); },
        href: function (r) { return app.recordURL("categories", r.name); },
        columns: [
          { key: "name", label: "Category", type: "text" },
          { key: "team", label: "Team", type: "enum", arg: "team", value: function (r) { return r.team || "-"; },
            text: function (r) { return r.team || "No team"; },
            options: function () { return [{ value: "-", label: "No team" }].concat(names(app.examOptions.teams)); } },
          { key: "partner", label: "Partner", type: "enum", hidden: true, arg: "partner", value: function (r) { return r.partner || "-"; },
            text: function (r) { return r.partner || ""; },
            options: function () { return [{ value: "-", label: "No partner" }].concat(names(app.examOptions.partners)); } },
          { key: "questions", label: "Questions", type: "number", value: function (r) { return r.question_count; } },
          { key: "exams", label: "Used by", type: "number", value: function (r) { return r.exam_count; },
            text: function (r) { return plural(r.exam_count, "exam", "exams"); } },
          { key: "reading", label: "Help reading time", type: "number", hidden: true, value: function (r) { return r.help_minimum_reading_time; },
            text: function (r) { return r.help_minimum_reading_time + " s"; } },
          { key: "created", label: "Created", type: "date", time: true, value: function (r) { return r.created_at; } },
        ],
      }),

      questions: dataTable({
        name: "questions", hint: "Search by text or id", empty: "No questions match.", method: "get_questions", rows: "questions", kind: "question",
        select: bulkSelect("question"),
        open: function (r) { app.openQuestion(r.name); },
        href: function (r) { return app.recordURL("questions", r.name); },
        columns: [
          QUESTION_COLUMNS.question,
          { key: "category", label: "Category", type: "enum", arg: "category", value: function (r) { return r.category; },
            options: function () { return names(app.examOptions.categories); } },
          QUESTION_COLUMNS.type,
          QUESTION_COLUMNS.mark,
          QUESTION_COLUMNS.difficulty,
          { key: "team", label: "Team", type: "enum", hidden: true, arg: "team", value: function (r) { return r.team || "-"; },
            text: function (r) { return r.team || "No team"; },
            options: function () { return [{ value: "-", label: "No team" }].concat(names(app.examOptions.teams)); } },
          { key: "partner", label: "Partner", type: "enum", hidden: true, sort: false, arg: "partner", value: function (r) { return r.partner || "-"; },
            text: function (r) { return r.partner || ""; },
            options: function () { return [{ value: "-", label: "No partner" }].concat(names(app.examOptions.partners)); } },
          QUESTION_COLUMNS.exams,
          QUESTION_COLUMNS.updated,
        ],
      }),

      // The open category's questions (the Questions tab of its page),
      // archived ones among them.
      catQuestions: dataTable({
        name: "catQuestions", hint: "Search by text or id", empty: "No questions match.", nothing: "No questions in this category yet.",
        method: "get_questions", rows: "questions", url: false, kind: "question", withArchived: true, select: bulkSelect("question"),
        args: function () { return { category: app.category ? app.category.name : "" }; },
        open: function (r) { app.openQuestion(r.name); },
        href: function (r) { return app.recordURL("questions", r.name); },
        columns: [QUESTION_COLUMNS.question, QUESTION_COLUMNS.type, QUESTION_COLUMNS.mark, QUESTION_COLUMNS.difficulty, QUESTION_COLUMNS.exams, QUESTION_COLUMNS.updated],
      }),

      // The open exam's questions (the Added questions card of its
      // Questions tab), archived ones among them. Only to look at: what an
      // exam holds is changed by its categories, or in the Studio.
      examQuestions: dataTable({
        name: "examQuestions", hint: "Search by text or id", empty: "No questions match.",
        nothing: "No questions yet. Save the exam with categories to draw them.",
        method: "get_questions", rows: "questions", url: false,
        args: function () { return { exam: app.examFor, archived: "all" }; },
        open: function (r) { app.openQuestion(r.name); },
        href: function (r) { return app.recordURL("questions", r.name); },
        columns: [
          QUESTION_COLUMNS.question,
          { key: "category", label: "Category", type: "enum", arg: "category", value: function (r) { return r.category; },
            options: function () { return names(app.examOptions.categories); } },
          QUESTION_COLUMNS.type, QUESTION_COLUMNS.mark, QUESTION_COLUMNS.difficulty, QUESTION_COLUMNS.exams, QUESTION_COLUMNS.updated,
        ],
      }),

      schedules: dataTable({
        name: "schedules", hint: "Search schedules", empty: "No schedules match.", kind: "schedule",
        list: function () {
          return call("get_schedules").then(function (list) {
            // Running exams first, then what is coming, then the past.
            var order = { Ongoing: 0, Upcoming: 1, Completed: 2 };
            return list.sort(function (a, b) {
              return order[a.status] - order[b.status] || (a.start_date_time < b.start_date_time ? 1 : -1);
            });
          });
        },
        open: function (r) { app.openBoard(r.name); },
        href: function (r) { return app.recordURL("schedules", r.name); },
        columns: [
          { key: "name", label: "Schedule", type: "text" },
          { key: "exam", label: "Exam", type: "enum", value: function (r) { return r.exam_title; },
            options: function () { return seen(app.tables.schedules.all, function (s) { return s.exam_title; }); }, text: function (r) { return r.exam_title; } },
          { key: "start", label: "Starts", type: "date", quick: true, time: true, value: function (r) { return r.start_date_time; } },
          { key: "end", label: "Ends", type: "date", time: true, value: function (r) { return r.end_date_time; } },
          { key: "type", label: "Type", type: "enum", value: function (r) { return r.schedule_type; },
            options: function () { return seen(app.tables.schedules.all, function (s) { return s.schedule_type; }); }, text: function (r) { return r.schedule_type; } },
          { key: "status", label: "Status", type: "enum", quick: true, options: badges(["Ongoing", "Upcoming", "Completed"]) },
          { key: "candidates", label: "Candidates", type: "number", value: function (r) { return r.candidate_count; } },
        ],
      }),

      submissions: dataTable({
        name: "submissions", hint: "Candidate name, email or submission id", empty: "No submissions match.", method: "get_submissions", rows: "submissions", kind: "submission",
        open: function (r) { app.openSubmission(r.name); },
        href: function (r) { return app.recordURL("submissions", r.name); },
        columns: [
          { key: "candidate", label: "Candidate", type: "text", value: function (r) { return r.candidate_name; }, sub: function (r) { return r.candidate; } },
          { key: "exam", label: "Exam", type: "text", value: function (r) { return r.exam_title; } },
          { key: "schedule", label: "Schedule", type: "enum", arg: "schedule", value: function (r) { return r.exam_schedule; },
            options: function () { return names(app.tables.schedules.all.map(function (s) { return s.name; })); }, text: function (r) { return r.exam_schedule; } },
          { key: "status", label: "Status", type: "enum", quick: true, arg: "status",
            options: badges(["Registered", "Started", "Submitted", "Terminated", "Not Attempted", "Registration Cancelled"]) },
          { key: "marks", label: "Marks", type: "number", value: function (r) { return r.total_marks; },
            text: function (r) { return r.total_marks + " / " + r.exam_total_marks; } },
          { key: "result", label: "Result", type: "text", value: function (r) { return r.result_status; } },
          { key: "started", label: "Started", type: "date", time: true, value: function (r) { return r.exam_started_time; } },
        ],
      }),

      certificates: dataTable({
        name: "certificates", hint: "Certificate id, candidate or exam", empty: "No certificates match.", method: "get_certificates", rows: "certificates",
        open: function (r) { app.openCertificate(r.name); },
        href: function (r) { return app.recordURL("certificates", r.name); },
        columns: [
          { key: "name", label: "Certificate", type: "text", mono: true },
          { key: "candidate", label: "Candidate", type: "text", value: function (r) { return r.candidate_name; }, sub: function (r) { return r.candidate; } },
          { key: "exam", label: "Exam", type: "text", value: function (r) { return r.exam_title; } },
          { key: "issued", label: "Issued", type: "date", value: function (r) { return day(r.issue_date); } },
          { key: "expires", label: "Expires", type: "date", empty: "Never", value: function (r) { return day(r.expiry_date); } },
          { key: "emailed", label: "Emailed", type: "date", time: true, empty: "No", value: function (r) { return r.email_sent_at; } },
        ],
      }),

      certTemplates: dataTable({
        name: "certTemplates", hint: "Search by name", empty: "No templates match.", kind: "certificate_template",
        list: function () { return call("get_certificate_templates"); },
        open: function (r) { app.openCertTemplate(r.name); },
        href: function (r) { return app.recordURL("certificate-templates", r.name); },
        columns: [
          { key: "name", label: "Template", type: "text" },
          { key: "kind", label: "Kind", type: "enum", quick: true, value: function (r) { return r.stock ? "Stock" : "Custom"; },
            options: [{ value: "Stock", label: "Stock", variant: "secondary" }, { value: "Custom", label: "Custom", variant: "info" }] },
          { key: "exams", label: "Used by", type: "number", value: function (r) { return r.exam_count; },
            text: function (r) { return plural(r.exam_count, "exam", "exams"); } },
          { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.updated_at; } },
        ],
      }),

      verifications: dataTable({
        name: "verifications", hint: "Certificate id, candidate, exam or who checked", empty: "No verifications match.",
        method: "get_certificate_verifications", rows: "verifications",
        // A check of a real certificate opens that certificate's checks; one
        // of an id that matched nothing has only itself to show.
        open: function (r) { app.openVerification(r); },
        href: function (r) { return r.result === "Not Found" ? "" : app.recordURL("certificates", r.certificate_id) + "/verifications"; },
        columns: [
          { key: "when", label: "When", type: "date", time: true, value: function (r) { return r.created_at; } },
          { key: "certificate", label: "Certificate", type: "text", mono: true, value: function (r) { return r.certificate_id; } },
          { key: "result", label: "Result", type: "enum", quick: true, arg: "result", options: badges(["Valid", "Expired", "Not Found"]) },
          { key: "candidate", label: "Candidate", type: "text", value: function (r) { return r.candidate_name; } },
          { key: "exam", label: "Exam", type: "text", value: function (r) { return r.exam_title; } },
          { key: "verified_by", label: "Checked by", type: "text" },
          { key: "ip", label: "IP address", type: "text", mono: true, sort: false, value: function (r) { return r.ip_address; } },
        ],
      }),

      payments: dataTable({
        name: "payments", hint: "Candidate, exam, order id or payment id", empty: "No payments match.", method: "get_payments", rows: "payments",
        open: function (r) { app.openPayment(r.name); },
        href: function (r) { return app.recordURL("payments", r.name); },
        columns: [
          { key: "date", label: "Date", type: "date", time: true, value: function (r) { return r.created_at; } },
          { key: "candidate", label: "Candidate", type: "text", value: function (r) { return r.candidate_name; }, sub: function (r) { return r.candidate; } },
          { key: "exam", label: "Exam", type: "text", value: function (r) { return r.exam_title; } },
          { key: "amount", label: "Amount", type: "number", value: function (r) { return Number(r.amount); },
            text: function (r) { return r.currency + " " + Number(r.amount).toFixed(2); } },
          { key: "status", label: "Status", type: "enum", quick: true, arg: "status",
            options: badges(["Paid", "Created", "Failed"]),
            choices: [{ value: "Paid", label: "Paid" }, { value: "Created", label: "Created (not completed)" }, { value: "Failed", label: "Failed" }] },
          { key: "order", label: "Order", type: "text", mono: true, value: function (r) { return r.razorpay_order_id; } },
          { key: "payment", label: "Payment", type: "text", mono: true, sort: false, value: function (r) { return r.razorpay_payment_id; } },
        ],
      }),

      // The open certificate's checks (the Verifications tab of its page).
      certChecks: dataTable({
        name: "certChecks", hint: "Who checked", empty: "No checks match.", nothing: "Nobody has checked this certificate yet.",
        method: "get_certificate_verifications", rows: "verifications", url: false,
        args: function () { return { certificate: app.cert ? app.cert.name : "" }; },
        open: function (r) { app.openVerification(r); },
        columns: [
          { key: "when", label: "When", type: "date", time: true, value: function (r) { return r.created_at; } },
          { key: "result", label: "Result", type: "enum", quick: true, arg: "result", options: badges(["Valid", "Expired"]) },
          { key: "verified_by", label: "Checked by", type: "text" },
          { key: "ip", label: "IP address", type: "text", mono: true, sort: false, value: function (r) { return r.ip_address; } },
        ],
      }),

      // Every order the open payment's candidate opened for its schedule
      // (the Orders tab of its page): the tries that came before or after.
      payOrders: dataTable({
        name: "payOrders", hint: "Order or payment id", empty: "No orders match.", nothing: "No orders.",
        method: "get_payments", rows: "payments", url: false,
        args: function () { return app.payment ? { schedule: app.payment.exam_schedule, candidate: app.payment.candidate_id } : {}; },
        open: function (r) { app.openPayment(r.name); },
        href: function (r) { return app.recordURL("payments", r.name); },
        columns: [
          { key: "date", label: "Date", type: "date", time: true, value: function (r) { return r.created_at; } },
          { key: "amount", label: "Amount", type: "number", value: function (r) { return Number(r.amount); },
            text: function (r) { return r.currency + " " + Number(r.amount).toFixed(2); } },
          { key: "status", label: "Status", type: "enum", quick: true, arg: "status", options: badges(["Paid", "Created", "Failed"]) },
          { key: "order", label: "Order", type: "text", mono: true, value: function (r) { return r.razorpay_order_id; } },
          { key: "payment", label: "Payment", type: "text", mono: true, sort: false, value: function (r) { return r.razorpay_payment_id; } },
        ],
      }),

      partners: dataTable({
        name: "partners", hint: "Search partners", empty: "No partners match.", kind: "partner",
        list: function () { return call("get_partners"); },
        open: function (r) { app.openPartner(r.name); },
        href: function (r) { return app.recordURL("partners", r.name); },
        columns: [
          { key: "name", label: "Partner", type: "text" },
          { key: "description", label: "Description", type: "text" },
          { key: "members", label: "Members", type: "number", value: function (r) { return r.user_count; } },
          { key: "status", label: "Status", type: "enum", quick: true, value: function (r) { return r.is_active ? "Active" : "Inactive"; },
            options: [{ value: "Active", label: "Active", variant: "success" }, { value: "Inactive", label: "Inactive", variant: "secondary" }] },
          { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.updated_at; } },
        ],
      }),

      // The open team's tokens (the Tokens tab of its dialog). Its view is
      // not kept in the address: it lives in a dialog.
      tokens: dataTable({
        name: "tokens", hint: "Token name or user", empty: "No tokens match.", method: "get_tokens", rows: "tokens", url: false,
        args: function () { return { team: app.team.name }; },
        state: { filters: [{ column: "status", op: "is", value: "active" }] },
        open: function (r) { app.openToken(r); },
        columns: [
          { key: "label", label: "Token", type: "text", sort: false, sub: function (r) { return "…" + r.hint; } },
          { key: "kind", label: "Kind", type: "enum", sort: false, arg: "kind",
            options: [{ value: "personal", label: "Personal (MCP)", variant: "secondary" }, { value: "team", label: "Team (API)", variant: "info" }] },
          { key: "user", label: "User", type: "text", sort: false },
          { key: "status", label: "Status", type: "enum", sort: false, arg: "all", value: tokenStatus,
            toArg: function (v) { return v === "any" ? "1" : ""; },
            options: [{ value: "Active", label: "Active", variant: "success" }, { value: "Revoked", label: "Revoked", variant: "secondary" }, { value: "Expired", label: "Expired", variant: "secondary" }],
            choices: [{ value: "active", label: "Active" }, { value: "any", label: "Any, with revoked and expired" }] },
          { key: "expires", label: "Expires", type: "date", sort: false, value: function (r) { return day(r.expires_at); } },
          { key: "used", label: "Last used", type: "date", time: true, sort: false, empty: "never", value: function (r) { return r.last_used_at; } },
        ],
      }),

      // Trainings and quick quizzes, archived ones too: the studio lists
      // only the live ones, so here is where one comes back or is deleted.
      trainings: dataTable({
        name: "trainings", hint: "Search by title", empty: "No trainings match.", nothing: "No trainings yet.", kind: "training",
        list: function () { return call("get_trainings"); },
        columns: [
          { key: "title", label: "Training", type: "text", sub: function (r) { return r.name; } },
          { key: "status", label: "Status", type: "enum", quick: true, options: badges(["Published", "Draft"]) },
          { key: "slides", label: "Slides", type: "number", value: function (r) { return r.total_slides; } },
          { key: "minutes", label: "Length", type: "number", hidden: true, value: function (r) { return r.estimated_minutes; },
            text: function (r) { return r.estimated_minutes ? r.estimated_minutes + " min" : ""; } },
          { key: "team", label: "Team", type: "enum", value: function (r) { return r.team || "-"; },
            text: function (r) { return r.team || "No team"; },
            options: function () { return [{ value: "-", label: "No team" }].concat(seen(app.tables.trainings.all, function (r) { return r.team; })); } },
          { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.modified; } },
        ],
      }),

      quizzes: dataTable({
        name: "quizzes", hint: "Search by title", empty: "No quizzes match.", nothing: "No quizzes yet.", kind: "quiz",
        list: function () { return call("get_quizzes"); },
        columns: [
          { key: "title", label: "Quiz", type: "text", sub: function (r) { return r.name; } },
          { key: "status", label: "Status", type: "enum", quick: true, options: badges(["Published", "Draft", "Archived"]) },
          { key: "mode", label: "Mode", type: "enum", value: function (r) { return r.quiz_mode; },
            options: [{ value: "Simple", label: "Simple", variant: "secondary" }, { value: "Kahoot", label: "Kahoot", variant: "secondary" }] },
          { key: "questions", label: "Questions", type: "number", value: function (r) { return r.total_questions; } },
          { key: "responses", label: "Responses", type: "number", value: function (r) { return r.submission_count; } },
          { key: "partner", label: "Partner", type: "enum", hidden: true, value: function (r) { return r.partner || "-"; },
            text: function (r) { return r.partner || ""; },
            options: function () { return [{ value: "-", label: "No partner" }].concat(seen(app.tables.quizzes.all, function (r) { return r.partner; })); } },
          { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.modified; } },
        ],
      }),

      teams: dataTable({
        name: "teams", hint: "Search teams", empty: "No teams match.", kind: "team",
        list: function () { return call("get_teams"); },
        open: function (r) { app.openTeam(r.name); },
        href: function (r) { return app.recordURL("teams", r.name); },
        columns: [
          { key: "name", label: "Team", type: "text", sub: function (r) { return r.description || ""; } },
          { key: "managers", label: "Managers", type: "number", value: function (r) { return r.manager_count; } },
          { key: "exams", label: "Exams", type: "number", value: function (r) { return r.exam_count; } },
          { key: "categories", label: "Question categories", type: "number", value: function (r) { return r.category_count; } },
          { key: "questions", label: "Questions shared with", type: "enum", value: function (r) { return r.questions_visibility || "team"; },
            text: function (r) { return visibilityLabel(r.questions_visibility, r.questions_teams); }, options: SHARING },
          { key: "results", label: "Results shared with", type: "enum", value: function (r) { return r.results_visibility || "team"; },
            text: function (r) { return visibilityLabel(r.results_visibility, r.results_teams); }, options: SHARING },
        ],
      }),

      users: dataTable({
        name: "users", hint: "Search by name or email", empty: "No users match.", method: "get_users", rows: "users",
        open: function (r) { app.openUser(r.id); },
        href: function (r) { return app.recordURL("users", r.id); },
        columns: [
          { key: "name", label: "Name", type: "text", value: function (r) { return r.full_name; } },
          { key: "email", label: "Email", type: "text" },
          { key: "roles", label: "Roles", type: "enum", quick: true, sort: false, arg: "role", value: function (r) { return r.roles || []; },
            options: (data.roles || []).map(function (n) { return { value: n, label: n, variant: "secondary" }; }) },
          { key: "last_login", label: "Last login", type: "date", time: true, empty: "Never" },
          { key: "enabled", label: "Status", type: "enum", quick: true, arg: "status", value: function (r) { return r.enabled ? "active" : "disabled"; },
            options: [{ value: "active", label: "Active", variant: "success" }, { value: "disabled", label: "Disabled", variant: "danger" }] },
        ],
      }),

      // The open user's attempts (the Submissions tab of their page). Its
      // view is not kept in the address.
      userSubs: dataTable({
        name: "userSubs", hint: "Exam, schedule or submission id", empty: "No submissions match.", nothing: "No submissions yet.",
        method: "get_submissions", rows: "submissions", url: false, kind: "submission",
        args: function () { return { candidate: app.userForm.id }; },
        open: function (r) { app.openSubmission(r.name); },
        href: function (r) { return app.recordURL("submissions", r.name); },
        columns: [
          { key: "exam", label: "Exam", type: "text", value: function (r) { return r.exam_title; } },
          { key: "schedule", label: "Schedule", type: "text", value: function (r) { return r.exam_schedule; } },
          { key: "status", label: "Status", type: "enum", quick: true, arg: "status",
            options: badges(["Registered", "Started", "Submitted", "Terminated", "Not Attempted", "Registration Cancelled"]) },
          { key: "marks", label: "Marks", type: "number", value: function (r) { return r.total_marks; },
            text: function (r) { return r.total_marks + " / " + r.exam_total_marks; } },
          { key: "result", label: "Result", type: "text", value: function (r) { return r.result_status; } },
          { key: "started", label: "Started", type: "date", time: true, value: function (r) { return r.exam_started_time; } },
        ],
      }),

      // The exams that draw their certificates from the open template (the
      // Used by tab of its page).
      certTplExams: dataTable({
        name: "certTplExams", hint: "Search by title", empty: "No exams match.", nothing: "No exam uses this template.",
        method: "get_exams", rows: "exams", url: false, kind: "exam", withArchived: true,
        args: function () { return { certificate_template: app.certTplFor }; },
        open: function (r) { app.openExam(r.name); },
        href: function (r) { return app.recordURL("exams", r.name); },
        columns: [
          { key: "title", label: "Exam", type: "text", sub: function (r) { return r.name; } },
          { key: "schedules", label: "Schedules", type: "number", value: function (r) { return r.schedule_count; } },
          { key: "partner", label: "Partner", type: "text", sort: false, value: function (r) { return r.partner; } },
          { key: "updated", label: "Updated", type: "date", time: true, value: function (r) { return r.updated_at; } },
        ],
      }),

      email: dataTable({
        name: "email", hint: "Search by email or subject", empty: "No email templates match.",
        list: function () { return call("get_email_templates"); },
        open: function (r) { app.openEmail(r.id); },
        href: function (r) { return app.recordURL("email", r.id); },
        columns: [
          { key: "id", label: "Email", type: "text" },
          { key: "subject", label: "Subject", type: "text" },
        ],
      }),

      // The outbox: what the site queued, newest first. Only read.
      outbox: dataTable({
        name: "outbox", hint: "Recipient or subject", empty: "No messages match.", nothing: "Nothing has been sent yet.",
        method: "get_outbox", rows: "outbox",
        // How long finished messages are kept comes with the list.
        loaded: function (r) { app.outboxRetention = r.retention_days || 0; },
        open: function (r) { app.openOutbox(r.id); },
        href: function (r) { return app.recordURL("outbox", r.id); },
        columns: [
          { key: "queued", label: "Queued", type: "date", time: true, value: function (r) { return r.queued_at; } },
          { key: "type", label: "Type", type: "enum", arg: "type",
            options: Object.keys(OUTBOX_TYPES).map(function (k) { return { value: k, label: OUTBOX_TYPES[k], variant: "secondary" }; }) },
          { key: "priority", label: "Priority", type: "number", value: function (r) { return r.priority; },
            text: function (r) { return OUTBOX_PRIORITIES[r.priority] || String(r.priority); } },
          { key: "recipient", label: "To", type: "text", value: function (r) { return r.recipient; }, sub: function (r) { return r.user_name; } },
          { key: "subject", label: "Subject", type: "text" },
          { key: "status", label: "Status", type: "enum", quick: true, arg: "status", options: badges(["Sent", "Pending", "Failed"]) },
          { key: "sent", label: "Sent", type: "date", time: true, empty: "—", value: function (r) { return r.sent_at; } },
          { key: "attempts", label: "Attempts", type: "number" },
        ],
      }),
    },

    // A record that is only read (a payment, a certificate, a verification),
    // in the same dialog as the ones that are edited.
    info: { title: "", fields: [], actions: [] },

    // exams
    // The exam open as a page: its form, the record it was read for ("new"
    // for a new exam) and its title as saved, for the heading.
    examForm: newExamForm(),
    // Whether the open exam, and the open certificate template, are archived.
    examArchive: {},
    certArchive: {},
    examFor: "",
    examTitle: "",
    // What the exam form chooses from, by name.
    examOptions: { categories: [], teams: [], partners: [], certificate_templates: [] },

    // question categories and questions
    category: null,
    categoryForm: { title: "", team: "", reading: 15 },
    newCategory: { title: "", team: "" },
    question: null,
    questionForm: null,
    questionWas: "",

    // partners
    partner: null,
    // The new partner dialog: a partner is made with its name, then opens.
    newPartner: { partner_name: "", description: "" },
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
        about: "Lets admins make team tokens for integrations such as an ERP or an LMS (on the Tokens tab). A team token belongs to the team, not to a person, works inside this team only and holds at most what is ticked here. Deleting is never possible through a token." },
    ],
    channels: null,
    grants: {},
    // grantsWas is each grant as last read or saved, as JSON: the Access
    // tab's Save sends only the ones changed since.
    grantsWas: {},
    // tokenGrant is the open team's API grant as saved, null while it is off;
    // teamToken is the team token being made; tokenMade is the token just
    // made, shown once.
    tokenGrant: null,
    teamToken: null,
    tokenMade: null,
    copied: "",
    teamForm: newTeamForm(),
    // Every team, as read with the open team: what it may share with.
    allTeams: [],
    // The new team dialog: a team is made with its name, then opens.
    newTeam: { team_name: "", description: "" },
    teamManagers: [],
    teamManagerEmail: "",
    teamKinds: [
      { key: "questions", label: "Questions", hint: "The team's question categories and their questions." },
      { key: "results", label: "Results", hint: "Candidates, scores, result exports and analytics of the team's exams." },
    ],

    // users
    // The user open as a page (userFor is the id it was read for), and the
    // new user dialog.
    userForm: { id: 0, email: "", first_name: "", last_name: "", roles: [], enabled: true },
    userFor: "",
    userWas: null,
    newUser: { email: "", first_name: "", last_name: "", roles: ["candidate"], send_invite: true },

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
    demoTrainings: [],
    // What decides whether each block of a section counts as set: a saved
    // field, or an integration the server reports as configured.
    settingsParts: {
      siteName: { site: "name" },
      logo: { site: "logo" },
      favicon: { site: "favicon" },
      contact: { site: "contact_email" },
      timezone: { site: "timezone" },
      theme: { site: "accent_color" },
      footer: { site: "footer_html" },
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
    siteDefaults: { name: "Invigil", timezone: "", default_theme: "light", footer_html: "" },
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
    storageProviders: [
      { key: "filesystem", label: "This server", covers: "Files in a directory on this server's disk" },
      { key: "garage", label: "Garage", covers: "Your own Garage cluster on the private network" },
      { key: "s3", label: "Amazon S3", covers: "Amazon S3, or another server that speaks the S3 API" },
      { key: "r2", label: "Cloudflare R2", covers: "An R2 bucket, with no fees for playback" },
      { key: "none", label: "Off", covers: "Record nothing" },
    ],
    // The filesystem provider's directory, from the config file.
    storagePath: "",

    emailAdapters: [
      { key: "smtp", label: "SMTP", covers: "SES, Resend, ZeptoMail, Brevo, SendGrid, Mailgun, Postmark and custom servers" },
      { key: "gmail", label: "Gmail API", covers: "Gmail and Google Workspace" },
      { key: "microsoft", label: "Microsoft Graph", covers: "Outlook and Microsoft 365" },
    ],

    // mailRateDefault is the chosen adapter's sending rate when none is set.
    mailRateDefault: function () {
      return MAIL_RATES[this.settingsForm.email.adapter] || MAIL_RATES.smtp;
    },

    emailAdapterLabel: function () {
      var a = this.emailAdapters.find((x) => x.key === this.settingsForm.email.adapter);
      return a ? a.label : "SMTP";
    },


    // email templates
    emailPreview: "",
    // The certificate template open as a page: the name it was read for
    // (the editor's state is certEditor's), and the dialog that names a new
    // one or a copy.
    certTplFor: "",
    newCertTpl: { name: "", source: "", copy: false },

    // The email template open as a page (emailWas is it as saved).
    emailForm: { id: "", subject: "", body: "" },
    emailWas: null,

    // certificates
    certView: "issued",
    // The certificate and the payment open as a page.
    cert: null,
    payment: null,
    // The outbox message open as a page, and its body as the preview draws it.
    outboxMsg: null,
    outboxPreview: "",
    // How many days sent and failed messages are kept (Settings > Email).
    outboxRetention: 0,

    // The record open as a page, /admin/<tab>/<id>[/<view>]: { id, view,
    // error }; null on a section's list. listURL keeps, for each section,
    // the address of the list it was opened from (search and filters).
    record: null,
    listURL: {},

    // schedules
    board: null,
    terminateConfirm: "",
    bulkEmails: "",

    // submissions
    detail: null,
    detailMessages: [],
    detailVideos: [],
    detailScreenshots: [],
    detailMediaNote: "",
    detailMediaLoaded: false,
    detailGaze: "",
    // What GazeCharts.renderAll() worked out, for the text beside the charts.
    gaze: null,
    // The recordings' player ("3/12": chunk shown / chunks), as on the proctor pages.
    playerIndex: "0/0",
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
      self.route(true);
      // Back and Forward between a list and its records.
      window.addEventListener("popstate", function () { self.route(); });
      // A running schedule's page keeps itself current while it is on
      // screen, nothing is open over it and nobody is typing in it.
      setInterval(function () {
        if (!self.shownBoard || self.board.schedule.status !== "Ongoing") return;
        if (document.hidden || self.busy || self.terminateConfirm || self.bulkEmails || document.querySelector("dialog[open]")) return;
        self.refreshBoard();
      }, 30000);
    },

    // run wraps an action: one at a time, and an error is shown, not thrown.
    run: function (promise) {
      var self = this;
      self.busy = true;
      return promise
        .catch(function (err) {
          invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(err.message) });
          return Promise.reject(err);
        })
        .finally(function () {
          self.busy = false;
        });
    },

    // show puts a section on screen: from the header's Admin menu (its list, leaving
    // any record) or, with initial, as the address already says.
    show: function (tab, initial) {
      if (!initial) {
        var fromRecord = !!this.record;
        this.closeRecord();
        history[fromRecord ? "pushState" : "replaceState"](null, "", "/admin/" + tab);
      }
      this.tab = tab;
      Alpine.store("nav").section = tab;
      // A record's page: its section's list loads when it is shown.
      if (this.record) return;
      if (this.loaded[tab]) {
        // The section's table puts its view back in the address.
        var shown = this.sectionTable(tab);
        if (shown) Alpine.nextTick(function () { shown.sync(); });
        return;
      }
      this.loaded[tab] = true;
      var t = this.tables;
      if (tab === "exams") {
        this.loadExamOptions();
        t.exams.load(1);
      }
      // The categories, teams and partners are what the lists filter by.
      if (tab === "categories") {
        this.loadExamOptions();
        t.categories.load(1);
      }
      if (tab === "questions") {
        this.loadExamOptions();
        t.questions.load(1);
      }
      if (tab === "trainings") t.trainings.load(1);
      if (tab === "quizzes") t.quizzes.load(1);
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
      if (tab === "users") t.users.load(1);
      if (tab === "settings") this.loadSettings();
      if (tab === "email") t.email.load(1);
      if (tab === "certificate-templates") t.certTemplates.load(1);
      if (tab === "outbox") t.outbox.load(1);
    },

    // sectionTable is the list a section of the page shows.
    sectionTable: function (tab) {
      if (tab === "certificates") return this.certView === "log" ? this.tables.verifications : this.tables.certificates;
      if (tab === "certificate-templates") return this.tables.certTemplates;
      return this.tables[tab] || null;
    },

    // The certificates section has two lists; each loads when first shown.
    showCerts: function (view) {
      this.certView = view;
      history.replaceState(null, "", "/admin/certificates");
      var t = view === "log" ? this.tables.verifications : this.tables.certificates;
      if (view === "log" && !this.loaded["cert-" + view]) {
        this.loaded["cert-" + view] = true;
        t.load(1);
      } else {
        Alpine.nextTick(function () { t.sync(); });
      }
    },

    // ---- record pages ----------------------------------------------------

    // recordURL is the address of a record's page, on one of its tabs.
    recordURL: function (section, id, view) {
      var u = "/admin/" + section + "/" + encodeURIComponent(id);
      return view && view !== RECORDS[section][0] ? u + "/" + view : u;
    },

    // viewURL is the open record's address on another of its tabs.
    viewURL: function (view) {
      return this.record ? this.recordURL(this.tab, this.record.id, view) : "#";
    },

    // listHref is the list a record was opened from, as it was left.
    listHref: function () {
      return this.listURL[this.tab] || "/admin/" + this.tab;
    },

    // follow opens a link of this page in place. With a modifier key the
    // browser opens it its own way (a new tab), as any link. Tabs of a
    // record replace the address rather than add to Back.
    follow: function (e, replace) {
      if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
      e.preventDefault();
      this.navigate(e.currentTarget.getAttribute("href"), replace);
    },

    navigate: function (url, replace) {
      // Leaving a list for a record: remember the list's view for its link.
      if (!this.record && RECORDS[this.tab]) this.listURL[this.tab] = location.pathname + location.search;
      if (url !== location.pathname + location.search) history[replace ? "replaceState" : "pushState"](null, "", url);
      this.route();
    },

    // route shows what the address names: a section's list, or a record on
    // one of its tabs. The first time the server's reading of the address
    // is used (it decodes names with a comma or a percent sign).
    route: function (initial) {
      var parts = location.pathname.split("/").slice(2).map(decode);
      var section = initial ? data.tab || "schedules" : parts[0] || "schedules";
      var views = RECORDS[section];
      var id = views ? (initial ? data.item : parts[1]) || "" : "";
      if (!id) {
        var wasRecord = !!this.record;
        this.closeRecord();
        // Back within a list is the list's own business (its view is in the
        // address): only a change of section or leaving a record shows it.
        if (initial || wasRecord || section !== this.tab) this.show(section, true);
        return;
      }
      var want = initial ? data.view : parts[2];
      var view = views.indexOf(want) >= 0 ? want : views[0];
      var same = this.record && this.tab === section && this.record.id === id;
      if (!same) this.closeRecord();
      this.record = { id: id, view: view, error: same ? this.record.error : "" };
      this.show(section, true);
      window.scrollTo(0, 0);
      if (same) this.recordView();
      else if (section === "schedules") this.loadBoard(id);
      else if (section === "submissions") this.loadSubmission(id);
      else if (section === "exams") this.loadExam(id);
      else if (section === "categories") this.loadCategory(id);
      else if (section === "questions") this.loadQuestion(id);
      else if (section === "teams") this.loadTeam(id);
      else if (section === "users") this.loadUser(id);
      else if (section === "partners") this.loadPartner(id);
      else if (section === "certificates") this.loadCertificate(id);
      else if (section === "payments") this.loadPayment(id);
      else if (section === "email") this.loadEmail(id);
      else if (section === "certificate-templates") this.loadCertTemplate(id);
      else if (section === "outbox") this.loadOutbox(id);
    },

    // closeRecord leaves the open record. What its page showed (board,
    // detail) stays until another record is read: a page is shown only
    // while what it holds is the record the address names (shownBoard,
    // shownDetail), so nothing on it ever reads a null.
    closeRecord: function () {
      this.terminateConfirm = "";
      this.record = null;
    },

    // recordTab is the open record's tab ("" on a list).
    get recordTab() {
      return this.record ? this.record.view : "";
    },

    get shownBoard() {
      return this.tab === "schedules" && !!this.record && !!this.board && this.board.schedule.name === this.record.id;
    },

    get shownDetail() {
      return this.tab === "submissions" && !!this.record && !!this.detail && this.detail.submission.name === this.record.id;
    },

    get shownExam() {
      return this.tab === "exams" && !!this.record && this.examFor === this.record.id;
    },

    get shownCategory() {
      return this.tab === "categories" && !!this.record && !!this.category && this.category.name === this.record.id;
    },

    get shownQuestion() {
      return this.tab === "questions" && !!this.record && !!this.question && this.question.name === this.record.id;
    },

    get shownUser() {
      return this.tab === "users" && !!this.record && this.userFor === this.record.id;
    },

    get shownPartner() {
      return this.tab === "partners" && !!this.record && !!this.partner && this.partner.name === this.record.id;
    },

    get shownCertTpl() {
      return this.tab === "certificate-templates" && !!this.record && this.certTplFor === this.record.id && this.certForm.name === this.record.id;
    },

    get shownEmail() {
      return this.tab === "email" && !!this.record && !!this.emailWas && this.emailWas.id === this.record.id;
    },

    get shownCert() {
      return this.tab === "certificates" && !!this.record && !!this.cert && this.cert.name === this.record.id;
    },

    get shownPayment() {
      return this.tab === "payments" && !!this.record && !!this.payment && this.payment.name === this.record.id;
    },

    get shownOutbox() {
      return this.tab === "outbox" && !!this.record && !!this.outboxMsg && String(this.outboxMsg.id) === this.record.id;
    },

    get shownTeam() {
      return this.tab === "teams" && !!this.record && !!this.team && this.team.name === this.record.id;
    },

    // leaveDeleted goes back to the list of a record just deleted, in place
    // of its page: Back does not lead to it again.
    leaveDeleted: function (section) {
      if (this.loaded[section]) this.sectionTable(section).reload();
      this.navigate(this.listHref(), true);
    },

    // ---- archive and delete ------------------------------------------------

    // recordActions are the archive and delete actions of a record, for a
    // row's "..." menu. One archived through its parent comes back with it.
    recordActions: function (kind, name, r) {
      var self = this;
      var out = [];
      if (!r.archived) out.push({ label: "Archive", run: function () { self.archiveRecord(kind, name, true); } });
      else if (!r.archived_via) out.push({ label: "Unarchive", run: function () { self.archiveRecord(kind, name, false); } });
      out.push({ label: "Delete", danger: true, run: function () { self.deleteRecord(kind, name); } });
      return out;
    },

    archiveRecord: function (kind, name, archived) {
      var self = this;
      self.run(invigil.records.archive("admin", kind, name, archived)).then(function (done) {
        if (done) self.afterArchive();
      });
    },

    deleteRecord: function (kind, name) {
      var self = this;
      self.run(invigil.records.remove("admin", kind, name)).then(function (done) {
        if (!done) return;
        var open = self.record && RECORD_KIND[self.tab] === kind && self.record.id === name;
        if (done === "deleted" && open) {
          self.reloadTables();
          return self.navigate(self.listHref(), true);
        }
        self.afterArchive();
      });
    },

    // afterArchive brings the lists, and the open record's page, up to date.
    afterArchive: function () {
      this.reloadTables();
      if (this.record) {
        var id = this.record.id;
        this.closeRecord();
        this.route();
        if (this.record && this.record.id !== id) return;
      }
    },

    // archivedText says when a record was archived, and through what.
    archivedText: function (a) {
      if (!a || !a.archived) return "";
      var when = a.archived_on ? " on " + DataTable.date(a.archived_on) : "";
      if (a.archived_via) return "Archived with its " + a.archived_via + when + ". Unarchive the " + a.archived_via + " to bring it back.";
      return "Archived" + when + ". It is out of the lists and takes no new activity.";
    },

    reloadTables: function () {
      var t = this.tables;
      Object.keys(t).forEach(function (k) { t[k].reload(); });
    },

    // recordKind is what the open record is, for archive and delete.
    get recordKind() {
      return this.record ? RECORD_KIND[this.tab] || "" : "";
    },

    // recordArchive is whether the open record is archived, and how.
    get recordArchive() {
      var r = null;
      if (this.shownExam) r = this.examArchive;
      else if (this.shownCategory) r = this.category;
      else if (this.shownQuestion) r = this.question;
      else if (this.shownBoard) r = this.board.schedule;
      else if (this.shownDetail) r = this.detail.submission;
      else if (this.shownPartner) r = this.partner;
      else if (this.shownTeam) r = this.team;
      else if (this.shownCertTpl) r = this.certArchive;
      return r || {};
    },

    // archiveRecordOpen archives the open record, or brings it back.
    archiveOpen: function (archived) {
      if (this.record) this.archiveRecord(this.recordKind, this.record.id, archived);
    },

    deleteOpen: function () {
      if (this.record) this.deleteRecord(this.recordKind, this.record.id);
    },

    // recordShown says the open record's page has what it shows.
    get recordShown() {
      return this.shownBoard || this.shownDetail || this.shownExam || this.shownCategory || this.shownQuestion || this.shownTeam || this.shownUser || this.shownPartner ||
        this.shownCert || this.shownPayment || this.shownEmail ||
        this.shownCertTpl || this.shownOutbox;
    },

    // goTab shows another tab of the open record.
    goTab: function (view) {
      this.navigate(this.viewURL(view), true);
    },

    // current says whether the record a reply is for is still the one open.
    current: function (section, id) {
      return this.tab === section && !!this.record && this.record.id === id;
    },

    // recordFailed shows why a record cannot be shown, in its page.
    recordFailed: function (section, id) {
      var self = this;
      return function (err) {
        if (self.current(section, id)) self.record.error = err.message || "Could not load this record.";
      };
    },

    // recordView loads what the open tab shows, the first time it is shown.
    recordView: function () {
      var self = this;
      // A team's tokens start from the list's own view, not another team's.
      if (self.shownTeam && self.record.view === "tokens") {
        self.$nextTick(function () { self.tables.tokens.clear(); });
      }
      // A user's attempts, read for the user now open.
      if (self.shownUser && self.record.view === "submissions") {
        self.$nextTick(function () { self.tables.userSubs.clear(); });
      }
      if (self.shownCert && self.record.view === "verifications") {
        self.$nextTick(function () { self.tables.certChecks.clear(); });
      }
      // An exam's questions, read for the exam now open.
      if (self.shownExam && self.record.view === "questions" && self.examFor !== "new") {
        self.$nextTick(function () { self.tables.examQuestions.clear(); });
      }
      // A category's questions, read for the category now open.
      if (self.shownCategory && self.record.view === "questions") {
        self.$nextTick(function () { self.tables.catQuestions.clear(); });
      }
      if (self.shownCertTpl && self.record.view === "exams") {
        self.$nextTick(function () { self.tables.certTplExams.clear(); });
      }
      // The preview, beside the wording, is drawn from the form as it
      // stands, saved or not.
      if (self.shownEmail) self.previewEmail();
      if (self.shownPayment && self.record.view === "orders") {
        self.$nextTick(function () { self.tables.payOrders.clear(); });
      }
      if (!self.shownDetail) {
        self.pausePlayer();
        return;
      }
      var view = self.record.view;
      if (view !== "recordings") self.pausePlayer();
      if (view === "recordings" && !self.detailMediaLoaded) self.loadMedia(self.detail.submission.name);
      if (view === "gaze" && !self.detailGaze) self.$nextTick(function () { self.showGaze(); });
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

    // ---- question categories and questions ---------------------------------

    openCategory: function (name) {
      this.navigate(this.recordURL("categories", name));
    },

    loadCategory: function (name) {
      var self = this;
      self.loadExamOptions();
      call("get_category", { name: name }).then(function (cat) {
        if (!self.current("categories", name)) return;
        self.category = cat;
        self.categoryForm = self.categoryFormOf(cat);
        self.$nextTick(function () { self.recordView(); });
      }, self.recordFailed("categories", name));
    },

    // A new category is made in a dialog, with its name, and then opens.
    openNewCategory: function () {
      this.loadExamOptions();
      this.newCategory = { title: "", team: "" };
      this.$refs.adminNewCategoryModal.showModal();
    },

    createCategory: function () {
      var self = this;
      var args = { title: self.newCategory.title.trim(), team: self.newCategory.team };
      self.run(apiCall({ method: "studio.create_category", args: args })).then(function (r) {
        self.$refs.adminNewCategoryModal.close();
        alertOK("Category created");
        if (self.loaded.categories) self.tables.categories.reload();
        self.loadExamOptions();
        self.openCategory(r.message.name);
      });
    },

    categoryFormOf: function (cat) {
      return { title: cat.name, team: cat.team || "", reading: cat.help_minimum_reading_time };
    },

    // categoryDirty says the form differs from the category as saved.
    get categoryDirty() {
      if (!this.category) return false;
      var was = this.categoryFormOf(this.category);
      var f = this.categoryForm;
      return f.title.trim() !== was.title || f.team !== was.team || Number(f.reading) !== was.reading;
    },

    // categoryTeams are the teams a category can move to, its own among them.
    get categoryTeams() {
      var list = (this.examOptions.teams || []).slice();
      var own = this.category && this.category.team;
      if (own && list.indexOf(own) < 0) list.push(own);
      return list;
    },

    // saveCategory renames the open category, moves it to the team chosen
    // and sets its help reading time. A new name is a new address.
    saveCategory: function () {
      var self = this;
      var was = self.category.name;
      var f = self.categoryForm;
      var args = { name: was, title: f.title.trim(), team: f.team, help_minimum_reading_time: Number(f.reading) || 0 };
      self.run(call("save_category", args)).then(function (cat) {
        alertOK("Category saved");
        if (self.loaded.categories) self.tables.categories.reload();
        if (self.loaded.questions) self.tables.questions.reload();
        self.loadExamOptions();
        if (!self.current("categories", was)) return;
        if (cat.name !== was) return self.navigate(self.recordURL("categories", cat.name, self.record.view), true);
        self.category = cat;
        self.categoryForm = self.categoryFormOf(cat);
      });
    },

    // categoryFacts are what the Details tab of a category's page lists.
    get categoryFacts() {
      var c = this.category;
      if (!c) return [];
      return [
        { label: "Name", value: c.name },
        { label: "Team", value: c.team || "No team" },
        { label: "Partner", value: c.partner || "None", href: c.partner ? this.recordURL("partners", c.partner) : "" },
        { label: "Questions", value: String(c.question_count) },
        { label: "Help reading time", value: plural(c.help_minimum_reading_time, "second", "seconds") },
        { label: "Created", value: dateText(c.created_at, true) },
      ];
    },

    openQuestion: function (name) {
      this.navigate(this.recordURL("questions", name));
    },

    // openQuestionImport opens the studio's questions import: into the
    // category named, or one chosen in the dialog from all of them.
    openQuestionImport: function (category) {
      this.loadExamOptions().then(function () {
        if (category) return window.openImport("questions", { target: category, choices: [{ name: category, title: category }] });
        var choices = (app.examOptions.categories || []).map(function (n) { return { name: n, title: n }; });
        window.openImport("questions", { choices: choices });
      });
    },

    // exportQuestions downloads, as a CSV in the import template's columns,
    // the questions a list shows: its search and filters, in its order.
    exportQuestions: function (table) {
      var a = this.tables[table].args || {};
      var params = new URLSearchParams();
      ["search", "category", "type", "difficulty", "team", "partner", "archived", "sort", "dir"].forEach(function (k) {
        if (a[k]) params.set(k, a[k]);
      });
      this.run(download("/api/admin/export_questions?" + params.toString(), "questions.csv"));
    },

    // bulkRecords archives ("archive"), brings back ("unarchive") or
    // deletes ("delete") the rows of kind (question or category) all at
    // once, after a dialog that says how many and what goes with them.
    bulkRecords: function (kind, what, rows) {
      var self = this;
      var names = rows.map(function (r) { return r.name; });
      var done = what === "delete"
        ? invigil.records.removeMany("admin", kind, names)
        : invigil.records.archiveMany("admin", kind, names, what === "archive");
      self.run(done).then(function (r) {
        if (r) self.afterQuestionImport();
      });
    },

    // afterQuestionImport shows what an import (or a bulk change) did: the
    // lists, and the open category's count.
    afterQuestionImport: function () {
      var t = this.tables;
      if (this.loaded.questions) t.questions.reload();
      if (this.loaded.categories) t.categories.reload();
      if (this.shownCategory) {
        var name = this.category.name;
        t.catQuestions.reload();
        call("get_category", { name: name }).then(function (cat) {
          if (app.current("categories", name)) app.category = cat;
        });
      }
    },

    // openNewQuestion opens a new question's page, in a category if named.
    openNewQuestion: function (category) {
      this.navigate(this.recordURL("questions", "new") + (category ? "?category=" + encodeURIComponent(category) : ""));
    },

    // newQuestion says the open page is a new question's.
    get newQuestion() {
      return this.tab === "questions" && !!this.record && this.record.id === "new";
    },

    loadQuestion: function (name) {
      var self = this;
      self.loadExamOptions();
      var read = name === "new"
        ? Promise.resolve({
          name: "new", type: "Choices", category: new URLSearchParams(location.search).get("category") || "",
          question: "", mark: 1, difficulty: "", options: [], possible_answers: [], help_quiz: [],
        })
        : call("get_question", { name: name });
      read.then(function (q) {
        if (!self.current("questions", name)) return;
        self.question = q;
        self.questionForm = questionFormOf(q);
        self.questionWas = JSON.stringify(self.questionForm);
        // The two rich text boxes are filled once drawn, and then read as
        // they are typed in.
        self.$nextTick(function () {
          var page = document.getElementById("question-page");
          page.querySelector('[data-editor="question"]').innerHTML = self.questionForm.question;
          page.querySelector('[data-editor="help"]').innerHTML = self.questionForm.help_text;
        });
      }, self.recordFailed("questions", name));
    },

    get questionDirty() {
      return !!this.questionForm && JSON.stringify(this.questionForm) !== this.questionWas;
    },

    // questionRequirement is what the question still needs before it can be
    // saved, in words; "" when it can be.
    get questionRequirement() {
      var f = this.questionForm;
      if (!f || !this.question) return "";
      if (!textOf(f.question)) return "Enter the question";
      if (!f.category) return "Choose a category";
      if (!(f.mark >= 1)) return "Give it at least 1 mark";
      if (f.type === "Choices") {
        var filled = f.options.filter(function (o) { return o.text.trim(); });
        if (!f.options[0].text.trim() || !f.options[1].text.trim()) return "Fill in options 1 and 2";
        if (!filled.some(function (o) { return o.is_correct; })) return "Tick a correct option";
        if (f.options.some(function (o) { return o.is_correct && !o.text.trim(); })) return "An empty option cannot be correct";
      }
      return "";
    },

    // questionCategories are the categories a question can move to, its
    // own among them.
    get questionCategories() {
      var list = (this.examOptions.categories || []).slice();
      var own = this.question && this.question.category;
      if (own && list.indexOf(own) < 0) list.push(own);
      return list;
    },

    // helpShowChoices are when help can be shown: after a wrong answer
    // only for a choice question.
    get helpShowChoices() {
      var all = ["Do not show", "Before question", "After wrong answer", "After any answer"];
      if (this.questionForm && this.questionForm.type === "Choices") return all;
      return all.filter(function (v) { return v !== "After wrong answer"; });
    },

    // saveQuestion saves the form through the studio's update_question,
    // then moves the question if its category was changed.
    saveQuestion: function () {
      var self = this;
      var q = self.question;
      var f = self.questionForm;
      var data = {
        question: f.question, mark: f.mark, difficulty: f.difficulty,
        help_show: f.help_show, help_type: f.help_type, help_link: f.help_link.trim(), help_text: f.help_text,
        help_quiz: f.help_quiz, description_image: f.description_image, helper_text_image: f.helper_text_image,
      };
      if (f.type === "Choices") {
        data.options = f.options.filter(function (o) { return o.text.trim(); });
      } else {
        data.possible_answers = f.possible_answers.map(function (a) { return a.trim(); }).filter(Boolean);
      }
      if (self.newQuestion) {
        data.type = f.type;
        data.category = f.category;
        self.run(call("create_question", { data: JSON.stringify(data) })).then(function (made) {
          alertOK("Question created");
          if (self.loaded.questions) self.tables.questions.reload();
          if (self.loaded.categories) self.tables.categories.reload();
          if (self.current("questions", "new")) self.navigate(self.recordURL("questions", made.name, self.record.view), true);
        });
        return;
      }
      var args = { name: q.name, data: JSON.stringify(data) };
      // An update never moves a question: a new category is a move of its own.
      var saved = apiCall({ method: "studio.update_question", args: args }).then(function () {
        if (f.category !== q.category) return call("move_question", { name: q.name, category: f.category });
      });
      self.run(saved).then(function () {
        alertOK("Question saved");
        if (self.loaded.questions) self.tables.questions.reload();
        if (self.loaded.categories) self.tables.categories.reload();
        if (self.current("questions", q.name)) self.loadQuestion(q.name);
      });
    },

    // uploadQuestionImage puts an uploaded image in the form: the
    // question's or the help's (by field name) or an option's (by index).
    uploadQuestionImage: function (event, field) {
      var self = this;
      var sent = upload(event);
      if (!sent) return;
      var f = self.questionForm;
      self.run(sent).then(function (url) {
        if (self.questionForm !== f) return;
        if (typeof field === "number") f.options[field].image = url;
        else f[field] = url;
      });
    },

    // questionTitle is the start of the open question's text, as its name.
    get questionTitle() {
      if (!this.question) return "";
      return clip(textOf(this.question.question), 80) || this.question.name;
    },

    // questionFacts are what a question's page lists beside it.
    get questionFacts() {
      var q = this.question;
      if (!q) return [];
      var out = [
        { label: "Question id", value: q.name, mono: true },
        { label: "Category", value: q.category, href: this.recordURL("categories", q.category) },
        { label: "Type", value: q.type },
        { label: "Marks", value: String(q.mark) },
        { label: "Difficulty", value: q.difficulty || "Not set" },
        { label: "Team", value: q.team || "No team" },
      ];
      if (q.partner) out.push({ label: "Partner", value: q.partner, href: this.recordURL("partners", q.partner) });
      out.push({ label: "Help", value: q.help_show || "Do not show" });
      out.push({ label: "Created", value: dateText(q.created_at, true) });
      out.push({ label: "Updated", value: dateText(q.updated_at, true) });
      return out;
    },

    plural: plural,

    // openExam opens an exam's page, or a new exam's (no name).
    openExam: function (name) {
      this.navigate(this.recordURL("exams", name || "new"));
    },

    // loadExam fills the form of an exam's page: empty for "new". What an
    // exam holds is read and written through the studio's calls.
    loadExam: function (id) {
      var self = this;
      self.loadExamOptions();
      var done = function (form) {
        self.examForm = form;
        self.examTitle = form.title;
        self.examFor = id;
        self.syncExamEditors();
        self.$nextTick(function () { self.recordView(); });
      };
      if (id === "new") {
        self.examArchive = {};
        return done(newExamForm());
      }
      apiCall({ method: "studio.get_exam_detail", args: { name: id } }).then(function (r) {
        if (!self.current("exams", id)) return;
        self.examArchive = { archived: r.message.archived, archived_via: r.message.archived_via, archived_on: r.message.archived_on };
        done(examFormFrom(r.message));
      }, self.recordFailed("exams", id));
    },

    addExamCategory: function () {
      this.examForm.select_questions.push({ question_category: "", no_of_questions: 1, mark_per_question: 1 });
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
      delete payload._pool;
      if (!f.name) delete payload.name;
      self.run(apiCall({ method: "studio.save_exam", args: { data: JSON.stringify(payload) } })).then(function (r) {
        alertOK(f.name ? "Exam saved" : "Exam created");
        if (self.loaded.exams) self.tables.exams.reload();
        // A new exam moves to its own address, on the tab it was saved from.
        if (!f.name) return self.navigate(self.recordURL("exams", r.message.name, self.recordTab), true);
        self.examTitle = f.title;
        // The server settles the subset against what the exam now holds.
        f.question_subset = r.message.question_subset;
        f._pool = examPoolOf(r.message);
        self.tables.examQuestions.reload();
      });
    },

    // ---- schedules ---------------------------------------------------------

    // openBoard opens a schedule's page.
    openBoard: function (name) {
      this.navigate(this.recordURL("schedules", name));
    },

    // loadBoard reads the open schedule's page, or brings it up to date.
    loadBoard: function (name) {
      var self = this;
      return call("get_schedule_board", { schedule: name }).then(function (b) {
        if (self.current("schedules", name)) self.board = b;
      }, self.recordFailed("schedules", name));
    },

    // reloadBoard is the Refresh button, and what follows a change.
    reloadBoard: function () {
      return this.run(this.loadBoard(this.board.schedule.name));
    },

    // boardTotal is how many candidates the schedule has.
    boardTotal: function () {
      var c = this.board ? this.board.counts : {};
      return Object.keys(c).reduce(function (n, k) { return n + c[k]; }, 0);
    },

    // refreshBoard reloads the open board quietly: no busy state, and a
    // failure (a network blip, an ended session) waits for the next round.
    refreshBoard: function () {
      var self = this;
      var name = self.board.schedule.name;
      call("get_schedule_board", { schedule: name }).then(function (b) {
        if (self.current("schedules", name)) self.board = b;
      }).catch(function () {});
    },

    recomputeSchedule: function () {
      var self = this;
      self.run(call("recompute_schedule", { schedule: self.board.schedule.name })).then(function (r) {
        alertOK(r.updated + " result(s) updated");
        self.reloadBoard();
      });
    },

    terminateSchedule: function () {
      var self = this;
      var name = self.board.schedule.name;
      self.run(call("terminate_schedule", { schedule: name, confirm: self.terminateConfirm })).then(function (r) {
        alertOK(r.terminated + " exam(s) terminated");
        self.terminateConfirm = "";
        if (self.current("schedules", name)) self.reloadBoard();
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
        self.reloadBoard();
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
        invigil.msgprint({ title: "Invite link", message: invigil.utils.escape_html(link) });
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

    // historyURL is a record's entries in the audit log.
    historyURL: function (entity, id) {
      return "/audit?entity=" + encodeURIComponent(entity) + "&id=" + encodeURIComponent(id || "");
    },

    // openSubmission opens a submission's page.
    openSubmission: function (id) {
      this.navigate(this.recordURL("submissions", id));
    },

    // loadSubmission reads a submission for its page. Its messages come
    // with it (their count is on the tab); recordings and gaze wait for
    // their tab.
    loadSubmission: function (id) {
      var self = this;
      self.detailMessages = [];
      self.detailVideos = [];
      self.detailScreenshots = [];
      self.detailMediaNote = "";
      self.detailMediaLoaded = false;
      self.detailGaze = "";
      self.gaze = null;
      self.dropPlayer();
      call("get_submission", { submission: id }).then(function (d) {
        if (!self.current("submissions", id)) return;
        self.setDetail(d);
        self.loadMessages(id);
        self.recordView();
      }, self.recordFailed("submissions", id));
    },

    // submissionCall is one of the submission API's calls about one attempt.
    submissionCall: function (fn, id) {
      return apiCall({ method: "submission." + fn, args: { exam_submission: id } }).then(function (r) {
        return r.message;
      });
    },

    loadMessages: function (id) {
      var self = this;
      self.submissionCall("exam_messages", id).then(function (r) {
        if (self.current("submissions", id)) self.detailMessages = r.messages || [];
      }).catch(function () {});
    },

    // Recordings and screenshots. A missing recordings bucket is a note on
    // the page, not an error dialog.
    loadMedia: function (id) {
      var self = this;
      self.detailMediaLoaded = true;
      Promise.all([self.submissionCall("exam_video_list", id), self.submissionCall("get_screenshot_list", id)]).then(function (res) {
        if (!self.current("submissions", id)) return;
        var vids = res[0].videos || {};
        // Keyed "<unix ms>-<suffix>": play them oldest first.
        self.detailVideos = Object.keys(vids).sort(function (a, b) { return parseInt(a, 10) - parseInt(b, 10); }).map(function (name) {
          return { name: name, url: vids[name] };
        });
        self.startPlayer(self.detailVideos.map(function (v) { return v.url; }));
        self.detailScreenshots = res[1].screenshots || [];
        if (!self.detailVideos.length && !self.detailScreenshots.length) self.detailMediaNote = "No recordings or screenshots.";
      }).catch(function (err) {
        if (self.current("submissions", id)) self.detailMediaNote = "Recordings are not available: " + err.message;
      });
    },

    // The recordings are chunks of one attempt; VideoPlayer plays them back
    // to back, the same player the proctor pages use. It is cued on the
    // first chunk, not started: playing waits for the play button.
    startPlayer: function (chunks) {
      var self = this;
      self.dropPlayer();
      if (!chunks.length || typeof VideoPlayer === "undefined" || !self.$refs.adminVideo) return;
      player = new VideoPlayer({
        videoEl: self.$refs.adminVideo,
        onChange: function (shown, total) { self.playerIndex = shown + "/" + total; },
      });
      player.setChunks(chunks);
      player.cue(0);
    },

    // The player's buttons and its <video>'s ended event:
    // playerDo('next'), playerDo('seekRelative', -10), ...
    playerDo: function (action, arg) {
      if (player) player[action](arg);
    },

    pausePlayer: function () {
      if (player) player.pause();
    },

    dropPlayer: function () {
      if (player) player.destroy();
      player = null;
      this.playerIndex = "0/0";
    },

    // Gaze charts are drawn when the Gaze view is first shown: the canvas
    // takes the width it is laid out at, which it only has once on screen.
    showGaze: function () {
      var self = this;
      var id = self.detail.submission.name;
      self.detailGaze = "loading";
      apiCall({ method: "proctor.get_submission_gaze_data", args: { exam_submission: id } }).then(function (r) {
        if (!self.current("submissions", id)) return;
        var g = r.message || {};
        if (!g.retina_location_log || !g.retina_location_log.length) {
          self.detailGaze = "none";
          return;
        }
        self.detailGaze = "shown";
        self.$nextTick(function () {
          self.gaze = GazeCharts.renderAll({
            retinaLog: g.retina_location_log,
            timelineCanvas: self.$refs.gazeTimeline,
            pieCanvas: self.$refs.gazePie,
            faceCountChanges: g.face_count_changes || 0,
            examStartedTime: g.exam_started_time,
            examSubmittedTime: g.exam_submitted_time,
          });
        });
      }).catch(function () {
        if (self.current("submissions", id)) self.detailGaze = "failed";
      });
    },

    // After a change to a submission: the list that shows it. (A schedule's
    // page reads its candidates again when it is opened.)
    refreshLists: function () {
      if (this.loaded.submissions) this.tables.submissions.reload();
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
      invigil.confirm("Terminate this candidate's exam? This cannot be undone.", function () {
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

    // openCertificate opens an issued certificate's page.
    openCertificate: function (id) {
      this.navigate(this.recordURL("certificates", id));
    },

    loadCertificate: function (id) {
      var self = this;
      call("get_certificate", { certificate: id }).then(function (ct) {
        if (!self.current("certificates", id)) return;
        self.cert = ct;
        self.recordView();
      }, self.recordFailed("certificates", id));
    },

    // certExpired says the open certificate's validity has run out.
    get certExpired() {
      return !!(this.cert && this.cert.expiry_date && day(this.cert.expiry_date) < day(new Date().toISOString()));
    },

    // certFacts are what the Certificate tab lists; links lead to the
    // records the certificate came from.
    get certFacts() {
      var ct = this.cert;
      if (!ct) return [];
      return [
        { label: "Certificate id", value: ct.name, mono: true },
        { label: "Candidate", value: ct.candidate_name, href: this.recordURL("users", ct.candidate_id) },
        { label: "Email", value: ct.candidate },
        { label: "Exam", value: ct.exam_title, href: this.recordURL("exams", ct.exam) },
        { label: "Schedule", value: ct.exam_schedule, href: this.recordURL("schedules", ct.exam_schedule) },
        { label: "Submission", value: ct.exam_submission, mono: true, href: this.recordURL("submissions", ct.exam_submission) },
        { label: "Template", value: ct.certificate_template || "Default" },
        { label: "Issued", value: dateText(day(ct.issue_date)) },
        { label: "Expires", value: dateText(day(ct.expiry_date)) || "Never" },
        { label: "Emailed", value: dateText(ct.email_sent_at, true) || "No" },
      ];
    },

    resendCertificate: function () {
      var self = this;
      var ct = self.cert;
      self.run(call("resend_certificate", { certificate: ct.name })).then(function () {
        alertOK("Certificate emailed to " + ct.candidate);
        self.loadCertificate(ct.name);
        if (self.loaded.certificates) self.tables.certificates.reload();
      });
    },

    // openVerification opens the checked certificate's checks; a check of
    // an id that matched nothing is shown by itself.
    openVerification: function (v) {
      if (v.result !== "Not Found") {
        if (this.shownCert && this.cert.name === v.certificate_id) this.goTab("verifications");
        else this.navigate(this.recordURL("certificates", v.certificate_id) + "/verifications");
        return;
      }
      this.showInfo({
        title: "Certificate verification",
        fields: [
          { label: "When", value: when(v.created_at) },
          { label: "Certificate id", value: v.certificate_id, mono: true },
          { label: "Result", value: v.result, badge: true },
          { label: "Checked by", value: v.verified_by || "—" },
          { label: "IP address", value: v.ip_address || "—", mono: true },
        ],
      });
    },

    // openCertTemplate opens a certificate template's page.
    openCertTemplate: function (name) {
      this.navigate(this.recordURL("certificate-templates", name));
    },

    // loadCertTemplate reads a template, from the list of them, into the
    // editor (cert-editor.js), which previews it.
    loadCertTemplate: function (name) {
      var self = this;
      call("get_certificate_templates").then(function (list) {
        if (!self.current("certificate-templates", name)) return;
        var t = (list || []).find(function (x) { return x.name === name; });
        if (!t) throw new Error("There is no certificate template called " + name + ".");
        self.certOpen(t);
        self.certArchive = { archived: t.archived, archived_on: t.archived_on };
        self.certTplFor = name;
        self.recordView();
      }).catch(self.recordFailed("certificate-templates", name));
    },

    // A new template is named in a dialog, started from the stock one, and
    // then opens; a copy is named the same way, with the open one's source.
    openNewCertTemplate: function () {
      var self = this;
      call("get_certificate_templates").then(function (list) {
        var stock = (list || []).find(function (r) { return r.name === "Default Certificate"; });
        self.newCertTpl = { name: "", source: stock ? stock.template : "", copy: false };
        self.$refs.adminNewCertTplModal.showModal();
      }).catch(function (err) { invigil.msgprint(invigil.utils.escape_html(err.message)); });
    },

    copyOpenCertTemplate: function () {
      this.newCertTpl = { name: this.certForm.name + " (copy)", source: this.certForm.template, copy: true };
      this.$refs.adminNewCertTplModal.showModal();
    },

    createCertTemplate: function () {
      var self = this;
      var f = self.newCertTpl;
      self.run(call("save_certificate_template", { name: f.name.trim(), template: f.source, new: true })).then(function (t) {
        self.$refs.adminNewCertTplModal.close();
        alertOK("Template created");
        if (self.loaded["certificate-templates"]) self.tables.certTemplates.reload();
        self.openCertTemplate(t.name);
      });
    },

    certSaved: function () {
      if (this.loaded["certificate-templates"]) this.tables.certTemplates.reload();
    },

    certDeleted: function () {
      this.leaveDeleted("certificate-templates");
    },

    // ---- payments ----------------------------------------------------------

    // openPayment opens a payment order's page.
    openPayment: function (id) {
      this.navigate(this.recordURL("payments", id));
    },

    loadPayment: function (id) {
      var self = this;
      call("get_payment", { payment: id }).then(function (p) {
        if (!self.current("payments", id)) return;
        self.payment = p;
        self.recordView();
      }, self.recordFailed("payments", id));
    },

    get paymentAmount() {
      return this.payment ? this.payment.currency + " " + Number(this.payment.amount).toFixed(2) : "";
    },

    // paymentFacts are what the Details tab lists. An order that was never
    // paid has no attempt to link to.
    get paymentFacts() {
      var p = this.payment;
      if (!p) return [];
      return [
        { label: "Date", value: dateText(p.created_at, true) },
        { label: "Status", value: p.status, badge: true },
        { label: "Amount", value: this.paymentAmount },
        { label: "Candidate", value: p.candidate_name, href: this.recordURL("users", p.candidate_id) },
        { label: "Email", value: p.candidate },
        { label: "Exam", value: p.exam_title, href: this.recordURL("exams", p.exam) },
        { label: "Schedule", value: p.exam_schedule, href: this.recordURL("schedules", p.exam_schedule) },
        { label: "Submission", value: p.exam_submission || "—", mono: !!p.exam_submission,
          href: p.exam_submission ? this.recordURL("submissions", p.exam_submission) : "" },
        { label: "Order id", value: p.razorpay_order_id, mono: true },
        { label: "Payment id", value: p.razorpay_payment_id || "—", mono: !!p.razorpay_payment_id },
        { label: "Last change", value: dateText(p.updated_at, true) },
      ];
    },

    // dateText writes a date as the tables do, for the record pages.
    dateText: dateText,

    // ---- partners ----------------------------------------------------------

    // openPartner opens a partner's page.
    openPartner: function (name) {
      this.navigate(this.recordURL("partners", name));
    },

    // loadPartner reads a partner for its page: from the list of partners,
    // which the server sends whole.
    loadPartner: function (name) {
      var self = this;
      call("get_partners").then(function (list) {
        if (!self.current("partners", name)) return;
        var p = (list || []).find(function (x) { return x.name === name; });
        if (!p) throw new Error("There is no partner called " + name + ".");
        self.selectPartner(p);
      }).catch(self.recordFailed("partners", name));
    },

    selectPartner: function (p) {
      this.partner = p;
      this.partnerForm = { partner_name: p.name, description: p.description || "", logo: p.logo || "", is_active: !!p.is_active };
      this.members = [];
      this.memberEmail = "";
      this.loadMembers();
    },

    loadMembers: function () {
      var self = this;
      var name = self.partner.name;
      return self.run(call("get_partner_users", { partner: name })).then(function (list) {
        if (self.partner && self.partner.name === name) self.members = list;
      });
    },

    // A new partner is made in a dialog, with its name, and then opens.
    openNewPartner: function () {
      this.newPartner = { partner_name: "", description: "" };
      this.$refs.adminNewPartnerModal.showModal();
    },

    createPartner: function () {
      var self = this;
      var args = Object.assign({ name: "", logo: "", is_active: true }, self.newPartner);
      self.run(call("save_partner", args)).then(function (p) {
        self.$refs.adminNewPartnerModal.close();
        alertOK("Partner created");
        if (self.loaded.partners) self.tables.partners.reload();
        self.openPartner(p.name);
      });
    },

    // Saving keeps the members as they are.
    savePartner: function () {
      var self = this;
      var args = Object.assign({ name: self.partner.name }, self.partnerForm);
      self.run(call("save_partner", args)).then(function (p) {
        alertOK("Partner saved");
        self.partner = p;
        if (self.loaded.partners) self.tables.partners.reload();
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

    addMember: function () {
      var self = this;
      self.run(call("add_partner_user", { partner: self.partner.name, email: self.memberEmail.trim() })).then(function () {
        self.memberEmail = "";
        self.loadMembers();
        if (self.loaded.partners) self.tables.partners.reload();
      });
    },

    removeMember: function (m) {
      var self = this;
      self.run(call("remove_partner_user", { partner: self.partner.name, user: m.id })).then(function () {
        self.loadMembers();
        if (self.loaded.partners) self.tables.partners.reload();
      });
    },

    // ---- exam teams --------------------------------------------------------

    // The teams this one can share with.
    otherTeams: function () {
      var self = this;
      return self.allTeams.filter(function (t) {
        return !self.team || t.name !== self.team.name;
      });
    },

    // openTeam opens a team's page.
    openTeam: function (name) {
      this.navigate(this.recordURL("teams", name));
    },

    // loadTeam reads a team for its page: from the list of teams, which
    // the server sends whole.
    loadTeam: function (name) {
      var self = this;
      call("get_teams").then(function (list) {
        if (!self.current("teams", name)) return;
        self.allTeams = list || [];
        var t = self.allTeams.find(function (x) { return x.name === name; });
        if (!t) throw new Error("There is no team called " + name + ".");
        self.selectTeam(t);
        self.recordView();
      }).catch(self.recordFailed("teams", name));
    },

    // A new team is made in a dialog, with its name, and then opens.
    openNewTeam: function () {
      this.newTeam = { team_name: "", description: "" };
      this.$refs.adminNewTeamModal.showModal();
    },

    createTeam: function () {
      var self = this;
      var args = Object.assign(newTeamForm(), self.newTeam, { name: "" });
      self.run(call("save_team", args)).then(function (t) {
        self.$refs.adminNewTeamModal.close();
        alertOK("Team created");
        if (self.loaded.teams) self.tables.teams.reload();
        self.openTeam(t.name);
      });
    },

    selectTeam: function (t) {
      var self = this;
      self.team = t;
      self.teamForm = newTeamForm();
      self.teamManagers = [];
      self.teamManagerEmail = "";
      self.grants = {};
      self.tokenGrant = null;
      if (!t.name) return;
      self.fillTeamForm(t);
      self.loadGrants(t.name);
      self.loadTeamManagers();
    },

    fillTeamForm: function (t) {
      this.teamForm = {
        team_name: t.name,
        description: t.description || "",
        questions_visibility: t.questions_visibility || "team",
        questions_teams: (t.questions_teams || []).slice(),
        results_visibility: t.results_visibility || "team",
        results_teams: (t.results_teams || []).slice(),
      };
    },

    loadTeamManagers: function () {
      var self = this;
      var team = self.team.name;
      return self.run(call("get_team_managers", { team: team })).then(function (list) {
        if (self.team && self.team.name === team) self.teamManagers = list;
      });
    },

    // What is not saved on the other tabs stays as edited.
    saveTeam: function () {
      var self = this;
      var args = Object.assign({ name: self.team.name }, self.teamForm);
      self.run(call("save_team", args)).then(function (t) {
        alertOK("Team saved");
        self.team = t;
        self.fillTeamForm(t);
        if (self.loaded.teams) self.tables.teams.reload();
      });
    },

    addTeamManager: function () {
      var self = this;
      self.run(call("add_team_manager", { team: self.team.name, email: self.teamManagerEmail.trim() })).then(function () {
        self.teamManagerEmail = "";
        self.loadTeamManagers();
        if (self.loaded.teams) self.tables.teams.reload();
      });
    },

    removeTeamManager: function (m) {
      var self = this;
      self.run(call("remove_team_manager", { team: self.team.name, user: m.id })).then(function () {
        self.loadTeamManagers();
        if (self.loaded.teams) self.tables.teams.reload();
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
        self.grantsWas = { mcp: JSON.stringify(g.mcp), api: JSON.stringify(g.api) };
        self.keepTokenGrant(r[2]);
      });
    },

    // keepTokenGrant notes the API grant as saved: what a new team token may
    // hold, whatever is being edited on the API access tab.
    keepTokenGrant: function (g) {
      this.tokenGrant = g.enabled && (g.permissions || []).length > 0
        ? { permissions: g.permissions.slice(), max_ttl_days: g.max_ttl_days } : null;
    },

    saveGrant: function (ch) {
      var self = this;
      var name = ch === "api" ? "API access" : "MCP access";
      var args = Object.assign({ team: self.team.name, channel: ch }, self.grants[ch]);
      return self.run(call("set_team_grant", args)).then(function (g) {
        self.grants[ch] = { enabled: g.enabled, permissions: (g.permissions || []).slice(), max_ttl_days: g.max_ttl_days };
        self.grantsWas[ch] = JSON.stringify(self.grants[ch]);
        if (ch === "api") self.keepTokenGrant(g);
        alertOK(g.enabled ? name + " saved" : name + " turned off");
      });
    },

    // grantsChanged lists the channels whose grant differs from the saved one.
    grantsChanged: function () {
      var self = this;
      return self.grantChannels.map(function (c) { return c.id; }).filter(function (ch) {
        return self.grants[ch] && JSON.stringify(self.grants[ch]) !== self.grantsWas[ch];
      });
    },

    // grantsInvalid says a changed grant is on with nothing it may do.
    grantsInvalid: function () {
      var self = this;
      return self.grantsChanged().some(function (ch) { return self.grants[ch].enabled && self.grants[ch].permissions.length === 0; });
    },

    // saveGrants saves the Access tab: each changed grant, one after the other.
    saveGrants: function () {
      var self = this;
      var todo = self.grantsChanged();
      if (todo.length === 0) {
        alertOK("No changes to save");
        return;
      }
      todo.reduce(function (p, ch) {
        return p.then(function () { return self.saveGrant(ch); });
      }, Promise.resolve()).catch(function () { /* said in a dialog by run */ });
    },

    // openTeamToken starts a token of the open team, with everything its API
    // grant offers ticked.
    openTeamToken: function () {
      var g = this.tokenGrant;
      if (!g) return;
      this.teamToken = {
        label: "", team: this.team.name, ttl_days: Math.min(90, g.max_ttl_days),
        permissions: this.tokenAllowed().map(function (p) { return p.name; }),
      };
      this.$refs.adminTeamTokenModal.showModal();
    },

    // tokenAllowed lists what the open team's API grant offers, reads
    // implied by its writes included.
    tokenAllowed: function () {
      var g = this.tokenGrant;
      if (!g || !this.channels) return [];
      var set = {};
      g.permissions.forEach(function (p) {
        set[p] = true;
        if (/:write$/.test(p)) set[p.replace(/:write$/, ":read")] = true;
      });
      return this.channels.api.permissions.filter(function (p) { return set[p.name]; });
    },

    tokenTTLs: function () {
      var g = this.tokenGrant;
      var all = this.channels ? this.channels.api.ttl_days : [];
      return all.filter(function (d) { return !g || d <= g.max_ttl_days; });
    },

    createTeamToken: function () {
      var self = this;
      self.run(call("create_team_token", self.teamToken)).then(function (r) {
        self.$refs.adminTeamTokenModal.close();
        self.copied = "";
        self.tokenMade = r;
        self.$refs.adminTokenMadeModal.showModal();
        self.tables.tokens.reload();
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
        actions: [{ label: "Audit log", href: "/audit?token=" + encodeURIComponent(r.id) }].concat(
          tokenStatus(r) === "Active" ? [{ label: "Revoke", run: function () { self.revokeToken(r); } }] : []),
      });
    },

    revokeToken: function (r) {
      var self = this;
      var whose = r.kind === "team" ? "the team " + r.team_id : r.user;
      invigil.confirm("Revoke the token <strong>" + invigil.utils.escape_html(r.label) + "</strong> of " +
        invigil.utils.escape_html(whose) + "? Whatever uses it stops working at once.", function () {
        self.run(call("revoke_token", { id: r.id })).then(function () {
          self.$refs.adminInfoModal.close();
          alertOK("Token revoked");
          self.tables.tokens.reload();
        });
      });
    },

    // ---- users -------------------------------------------------------------

    // openUser opens a user's page, by their id.
    openUser: function (id) {
      this.navigate(this.recordURL("users", id));
    },

    // loadUser reads a user for their page.
    loadUser: function (id) {
      var self = this;
      call("get_user", { user: Number(id) || 0 }).then(function (u) {
        if (!self.current("users", id)) return;
        self.setUser(u);
        self.userFor = id;
        self.recordView();
      }, self.recordFailed("users", id));
    },

    setUser: function (u) {
      this.userWas = u;
      this.userForm = { id: u.id, email: u.email, first_name: u.first_name, last_name: u.last_name, roles: (u.roles || []).slice(), enabled: u.enabled };
    },

    // A new user is made in a dialog, and then opens.
    openNewUser: function () {
      this.newUser = { email: "", first_name: "", last_name: "", roles: ["candidate"], send_invite: true };
      this.$refs.adminUserModal.showModal();
    },

    createUser: function () {
      var self = this;
      var f = self.newUser;
      self.run(call("create_user", {
        email: f.email, first_name: f.first_name, last_name: f.last_name, roles: f.roles, send_invite: f.send_invite ? 1 : 0,
      })).then(function (u) {
        self.$refs.adminUserModal.close();
        alertOK("User created");
        if (self.loaded.users) self.tables.users.reload();
        self.openUser(u.id);
      });
    },

    // saveUser saves the names, the roles and whether the account is
    // enabled, each as its own guarded call; the page stays.
    saveUser: function () {
      var self = this;
      var f = self.userForm;
      var was = self.userWas;
      var work = call("update_user", { user: f.id, first_name: f.first_name, last_name: f.last_name }).then(function () {
        return call("set_user_roles", { user: f.id, roles: f.roles });
      });
      if (f.enabled !== was.enabled) {
        work = work.then(function () {
          return call("set_user_enabled", { user: f.id, enabled: f.enabled ? 1 : 0 });
        });
      }
      self.run(work.then(function () { return call("get_user", { user: f.id }); })).then(function (u) {
        alertOK("User saved");
        if (self.userForm.id === u.id) self.setUser(u);
        if (self.loaded.users) self.tables.users.reload();
      });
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
      if (r && r.storage_path) this.storagePath = r.storage_path;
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
      return Promise.all([call("get_demo_exams"), call("get_demo_quizzes"), call("get_demo_trainings")]).then(function (lists) {
        self.demoExams = lists[0] || [];
        self.demoQuizzes = lists[1] || [];
        self.demoTrainings = lists[2] || [];
      });
    },

    demoTrainingFacts: function (d) {
      return d.slides + " slides · " + d.questions + " questions · about " + d.estimated_minutes + " min";
    },

    // Lands in the studio as a draft of no team, ready to publish and assign.
    importDemoTraining: function (d) {
      var self = this;
      self.run(call("import_demo_training", { key: d.key })).then(function (r) {
        alertOK(r.created ? "Imported " + r.title + " as a draft" : r.title + " is already imported");
        return self.loadDemoExams();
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

    selectStorageProvider: function (provider) {
      this.settingsForm.storage.provider = provider;
      this.storageCheck = null;
    },

    isBucketProvider: function (p) {
      return p === "garage" || p === "s3" || p === "r2";
    },

    // The provider saved on the server, which the test button checks.
    get storageSavedProvider() {
      return this.settingsSaved.storage.provider;
    },

    storageRegionHint: function () {
      return { garage: "garage", s3: "us-east-1", r2: "auto" }[this.settingsForm.storage.provider] || "";
    },

    storageEndpointHint: function () {
      return {
        garage: "http://garage:3900",
        s3: "Amazon S3",
        r2: "https://<account id>.r2.cloudflarestorage.com",
      }[this.settingsForm.storage.provider] || "";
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
      // An empty rate is the adapter's default, sent as 0.
      var form = Object.assign({}, this.settingsForm, {
        email: Object.assign({}, this.settingsForm.email, { rate_per_minute: Number(this.settingsForm.email.rate_per_minute) || 0 }),
      });
      this.run(call("save_settings", form)).then(function (r) {
        var data = r && r.settings ? r : { settings: r };
        self.applySettings(data.settings);
        self.applySettingsMeta(data);
        alertOK("Settings saved");
        // The store may have changed: what it holds, and its last test,
        // are of the new one.
        self.storageCheck = null;
        if (self.settingsSection === "storage") self.loadStorageReport();
      });
    },

    // ---- outbox --------------------------------------------------------------

    // openOutbox opens an outbox message's page.
    openOutbox: function (id) {
      this.navigate(this.recordURL("outbox", id));
    },

    loadOutbox: function (id) {
      var self = this;
      call("get_outbox_message", { id: Number(id) }).then(function (m) {
        if (!self.current("outbox", id)) return;
        self.outboxMsg = m;
        self.outboxPreview = m.type === "email" ? inertMail(m.body) : "";
        self.recordView();
      }, self.recordFailed("outbox", id));
    },

    outboxTypeLabel: function (type) {
      return OUTBOX_TYPES[type] || type;
    },

    // outboxFacts are what the Delivery panel lists. A pending message says
    // when it is tried next; a sent one, when it went.
    get outboxFacts() {
      var m = this.outboxMsg;
      if (!m) return [];
      var out = [
        { label: "Status", value: m.status, badge: true },
        { label: "Type", value: this.outboxTypeLabel(m.type) },
        { label: "Priority", value: OUTBOX_PRIORITIES[m.priority] || String(m.priority) },
        { label: "To", value: m.recipient, href: m.user_id ? this.recordURL("users", m.user_id) : "" },
        { label: "Queued", value: dateText(m.queued_at, true) },
        { label: "Sent", value: dateText(m.sent_at, true) || "—" },
      ];
      if (m.status === "Pending") out.push({ label: "Next try", value: dateText(m.next_attempt_at, true) });
      out.push({ label: "Attempts", value: String(m.attempts) });
      if (m.certificate_id) out.push({ label: "Certificate", value: m.certificate_id, mono: true, href: this.recordURL("certificates", m.certificate_id) });
      if (m.last_error) out.push({ label: "Last error", value: m.last_error, mono: true });
      return out;
    },

    // ---- email templates ---------------------------------------------------

    // openEmail opens an email template's page.
    openEmail: function (id) {
      this.navigate(this.recordURL("email", id));
    },

    // loadEmail reads a template for its page, from the list of them.
    loadEmail: function (id) {
      var self = this;
      call("get_email_templates").then(function (list) {
        if (!self.current("email", id)) return;
        var t = (list || []).find(function (x) { return x.id === id; });
        if (!t) throw new Error("There is no email called " + id + ".");
        self.setEmail(t);
      }).catch(self.recordFailed("email", id));
    },

    setEmail: function (t) {
      this.emailForm = { id: t.id, subject: t.subject, body: t.body };
      this.emailPreview = "";
      this.emailWas = t;
      this.recordView();
    },

    previewEmail: function () {
      // The page carries the layout every email is sent in; the body goes
      // where its marker is.
      var body = stripActive(this.emailForm.body);
      var el = document.getElementById("email-layout");
      if (el) {
        var frame = JSON.parse(el.textContent);
        var at = frame.layout.indexOf(frame.marker);
        if (at !== -1) body = frame.layout.slice(0, at) + body + frame.layout.slice(at + frame.marker.length);
      }
      this.emailPreview = withMailCSP(body);
    },

    saveEmail: function () {
      var self = this;
      var saved = Object.assign({}, self.emailForm);
      self.run(call("save_email_template", saved)).then(function () {
        alertOK("Template saved");
        if (self.emailForm.id === saved.id) self.emailWas = saved;
        if (self.loaded.email) self.tables.email.reload();
      });
    },
  }, window.examPaper, certEditor(call));
}
