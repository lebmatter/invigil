// Admin page, for admins only. Everything shown comes through x-text, so
// nothing a user typed is ever inserted as HTML.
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
      linkedin_share_text: "",
      x_share_text: "",
      default_text_model: "",
      default_image_model: "",
      email: {
        adapter: "smtp",
        smtp: { host: "", port: 587, username: "", password: "", from: "", tls: "starttls" },
        gmail: { client_id: "", client_secret: "", refresh_token: "", from: "" },
        microsoft: { tenant_id: "", client_id: "", client_secret: "", from: "" },
      },
      storage: { endpoint: "", region: "auto", bucket: "", access_key: "", secret_key: "", path_style: false },
      oidc: { enabled: false, provider_url: "", client_id: "", client_secret: "", provider_name: "SSO", auto_create: false },
      ai: { provider: "openrouter", api_key: "", base_url: "" },
      payments: { key_id: "", key_secret: "" },
    };
  }

  function settingsFormFrom(s) {
    var out = newSettingsForm();
    s = s || {};
    out.allowed_email_domains = (s.allowed_email_domains || []).join(", ");
    out.linkedin_share_text = s.linkedin_share_text || "";
    out.x_share_text = s.x_share_text || "";
    out.default_text_model = s.default_text_model || "";
    out.default_image_model = s.default_image_model || "";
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

  return {
    tab: data.tab || "schedules",
    roles: data.roles || [],
    me: data.me,
    busy: false,
    loaded: {},

    // partners
    partners: [],
    partner: null,
    partnerForm: { partner_name: "", description: "", logo: "", is_active: true },

    // exam teams
    teams: [],
    team: null,
    teamForm: { team_name: "", description: "", questions_visibility: "team", questions_teams: [], results_visibility: "team", results_teams: [] },
    teamManagers: [],
    teamManagerEmail: "",
    teamKinds: [
      { key: "questions", label: "Questions", hint: "The team's question categories and their questions." },
      { key: "results", label: "Results", hint: "Candidates, scores, result exports and analytics of the team's exams." },
    ],
    members: [],
    memberEmail: "",

    // users
    users: [],
    userTotal: 0,
    userPage: 1,
    userPageSize: 50,
    userSearch: "",
    userRole: "",
    userForm: { id: 0, email: "", first_name: "", last_name: "", roles: [], enabled: true, send_invite: true },
    importInvite: true,
    importResult: null,
    importTimer: null,

    // settings
    settingsSection: "registration",
    settingsSections: [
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
      domains: { field: "allowed_email_domains" },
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
    secrets: {
      smtp: { password: false },
      gmail: { client_secret: false, refresh_token: false },
      microsoft: { client_secret: false },
      storage: { access_key: false, secret_key: false },
      oidc: { client_secret: false },
      ai: { api_key: false },
      payments: { key_secret: false },
    },
    storageCheck: null,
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
    emailTemplates: [],
    emailForm: { id: "", subject: "", body: "" },

    // payments
    payments: [],
    payTotal: 0,
    payPage: 1,
    payPageSize: 50,
    paySearch: "",
    payStatus: "",

    // certificates
    certView: "issued",
    certificates: [],
    certTotal: 0,
    certPage: 1,
    certPageSize: 50,
    certSearch: "",
    certTemplates: [],
    certForm: { name: "", html_template: "", isNew: false },
    certPreview: "",
    verifications: [],
    verTotal: 0,
    verPage: 1,
    verPageSize: 50,

    // schedules
    schedules: [],
    schedulesLoaded: false,
    scheduleStatus: "",
    board: null,
    terminating: false,
    terminateConfirm: "",
    bulkEmails: "",

    // submissions
    submissions: [],
    subTotal: 0,
    subPage: 1,
    subPageSize: 50,
    subSearch: "",
    subStatus: "",
    subSchedule: "",
    subStatuses: ["Registered", "Started", "Submitted", "Terminated", "Not Attempted", "Registration Cancelled"],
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

    get filteredSchedules() {
      var want = this.scheduleStatus;
      return this.schedules.filter(function (s) {
        return !want || s.status === want;
      });
    },

    get detailOpen() {
      var st = this.detail && this.detail.submission.status;
      return st === "Registered" || st === "Started";
    },

    init: function () {
      var self = this;
      self.show(self.tab, true);
      // /admin/schedules/<name> and /admin/submissions/<id> open on that item.
      if (data.item && self.tab === "schedules") self.openBoard(data.item);
      if (data.item && self.tab === "submissions") self.openSubmission(data.item);
      // A running schedule's board keeps itself current while it is on screen.
      setInterval(function () {
        if (self.tab !== "schedules" || !self.board || self.board.schedule.status !== "Ongoing") return;
        if (document.hidden || self.busy || self.terminating || document.querySelector("dialog[open]")) return;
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
      if (tab === "schedules") this.loadSchedules();
      if (tab === "submissions") {
        this.loadSchedules();
        this.loadSubmissions(1);
      }
      if (tab === "certificates") {
        this.loadCertificates(1);
        this.loadCertTemplates();
      }
      if (tab === "payments") this.loadPayments(1);
      if (tab === "partners") this.loadPartners();
      if (tab === "teams") this.loadTeams();
      if (tab === "users") this.loadUsers(1);
      if (tab === "settings") this.loadSettings();
      if (tab === "email") this.loadEmailTemplates();
    },

    // ---- schedules ---------------------------------------------------------

    loadSchedules: function () {
      var self = this;
      if (self.schedulesLoaded) return Promise.resolve();
      self.schedulesLoaded = true;
      return self.run(call("get_schedules")).then(function (list) {
        // Running exams first, then what is coming, then the past.
        var order = { Ongoing: 0, Upcoming: 1, Completed: 2 };
        self.schedules = list.sort(function (a, b) {
          return order[a.status] - order[b.status] || (a.start_date_time < b.start_date_time ? 1 : -1);
        });
      });
    },

    openBoard: function (name) {
      var self = this;
      self.terminating = false;
      return self.run(call("get_schedule_board", { schedule: name })).then(function (b) {
        self.board = b;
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

    // ---- submissions -------------------------------------------------------

    loadSubmissions: function (page) {
      var self = this;
      var args = { search: self.subSearch, status: self.subStatus, schedule: self.subSchedule, page: page };
      return self.run(call("get_submissions", args)).then(function (r) {
        self.submissions = r.submissions;
        self.subTotal = r.total;
        self.subPage = r.page;
        self.subPageSize = r.page_size;
      });
    },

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

    refreshLists: function () {
      if (this.loaded.submissions) this.loadSubmissions(this.subPage);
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

    sendCertificates: function () {
      var self = this;
      self.run(call("send_certificates", { schedule: self.board.schedule.name })).then(function (r) {
        alertOK(r.issued ? r.issued + " certificate(s) issued and emailed" : "Nobody new to certify");
        if (self.loaded.certificates) self.loadCertificates(1);
      });
    },

    // ---- payments ----------------------------------------------------------
    loadPayments: function (page) {
      var self = this;
      return self.run(call("get_payments", { search: self.paySearch, status: self.payStatus, page: page })).then(function (r) {
        self.payments = r.payments;
        self.payTotal = r.total;
        self.payPage = r.page;
        self.payPageSize = r.page_size;
      });
    },

    openPaymentSubmission: function (p) {
      this.show("submissions");
      this.openSubmission(p.exam_submission);
    },

    loadCertificates: function (page) {
      var self = this;
      return self.run(call("get_certificates", { search: self.certSearch, page: page })).then(function (r) {
        self.certificates = r.certificates;
        self.certTotal = r.total;
        self.certPage = r.page;
        self.certPageSize = r.page_size;
      });
    },

    resendCertificate: function (ct) {
      var self = this;
      self.run(call("resend_certificate", { certificate: ct.name })).then(function () {
        alertOK("Certificate emailed to " + ct.candidate);
        self.loadCertificates(self.certPage);
      });
    },

    loadCertTemplates: function () {
      var self = this;
      return self.run(call("get_certificate_templates")).then(function (list) {
        self.certTemplates = list;
      });
    },

    selectCertTemplate: function (t) {
      this.certForm = { name: t.name, html_template: t.html_template, isNew: false };
      this.certPreview = "";
    },

    newCertTemplate: function () {
      this.certForm = { name: "", html_template: "", isNew: true };
      this.certPreview = "";
    },

    saveCertTemplate: function () {
      var self = this;
      var args = { name: self.certForm.name, html_template: self.certForm.html_template };
      self.run(call("save_certificate_template", args)).then(function (t) {
        alertOK("Template saved");
        self.certForm = { name: t.name, html_template: t.html_template, isNew: false };
        self.loadCertTemplates();
      });
    },

    previewCertTemplate: function () {
      var self = this;
      self.run(call("preview_certificate_template", { html_template: self.certForm.html_template })).then(function (r) {
        self.certPreview = r.html;
      });
    },

    deleteCertTemplate: function () {
      var self = this;
      frappe.confirm("Delete this certificate template?", function () {
        self.run(call("delete_certificate_template", { name: self.certForm.name })).then(function () {
          self.certForm = { name: "", html_template: "", isNew: false };
          self.certPreview = "";
          self.loadCertTemplates();
        });
      });
    },

    loadVerifications: function (page) {
      var self = this;
      return self.run(call("get_certificate_verifications", { page: page })).then(function (r) {
        self.verifications = r.verifications;
        self.verTotal = r.total;
        self.verPage = r.page;
        self.verPageSize = r.page_size;
      });
    },

    // ---- partners ----------------------------------------------------------

    loadPartners: function () {
      var self = this;
      return self.run(call("get_partners")).then(function (list) {
        self.partners = list;
      });
    },

    newPartner: function () {
      this.partner = { name: "" };
      this.partnerForm = { partner_name: "", description: "", logo: "", is_active: true };
      this.members = [];
    },

    selectPartner: function (p) {
      var self = this;
      self.partner = p;
      self.partnerForm = { partner_name: p.name, description: p.description || "", logo: p.logo || "", is_active: !!p.is_active };
      self.members = [];
      self.run(call("get_partner_users", { partner: p.name })).then(function (list) {
        self.members = list;
      });
    },

    savePartner: function () {
      var self = this;
      var args = Object.assign({ name: self.partner.name }, self.partnerForm);
      self.run(call("save_partner", args)).then(function (p) {
        alertOK("Partner saved");
        return self.loadPartners().then(function () {
          self.selectPartner(p);
        });
      });
    },

    // The logo is uploaded first; it is kept once the partner is saved.
    uploadPartnerLogo: function (event) {
      var self = this;
      var file = event.target.files[0];
      event.target.value = "";
      if (!file) return;
      var form = new FormData();
      form.append("file", file);
      var work = fetch("/api/upload", { method: "POST", body: form, headers: { "X-CSRF-Token": frappe.csrf_token } })
        .then(function (r) {
          return r.json().catch(function () { return {}; }).then(function (d) {
            if (r.ok && d.message && d.message.file_url) return d.message.file_url;
            throw new Error(typeof d.message === "string" ? d.message : "Upload failed");
          });
        });
      self.run(work).then(function (url) {
        self.partnerForm.logo = url;
        alertOK("Logo uploaded. Save to keep it.");
      });
    },

    deletePartner: function () {
      var self = this;
      frappe.confirm("Delete this partner? Its exams and questions must be removed first.", function () {
        self.run(call("delete_partner", { partner: self.partner.name })).then(function () {
          self.partner = null;
          self.loadPartners();
        });
      });
    },

    addMember: function () {
      var self = this;
      self.run(call("add_partner_user", { partner: self.partner.name, email: self.memberEmail.trim() })).then(function () {
        self.memberEmail = "";
        self.selectPartner(self.partner);
        self.loadPartners();
      });
    },

    removeMember: function (m) {
      var self = this;
      self.run(call("remove_partner_user", { partner: self.partner.name, user: m.id })).then(function () {
        self.selectPartner(self.partner);
        self.loadPartners();
      });
    },

    // ---- exam teams --------------------------------------------------------

    loadTeams: function () {
      var self = this;
      return self.run(call("get_teams")).then(function (list) {
        self.teams = list;
      });
    },

    visibilityLabel: function (visibility, teams) {
      if (visibility === "all") return "all teams";
      if (visibility === "selected") return (teams || []).join(", ") || "selected teams";
      return "this team only";
    },

    // The teams this one can share with.
    otherTeams: function () {
      var self = this;
      return self.teams.filter(function (t) {
        return !self.team || t.name !== self.team.name;
      });
    },

    newTeam: function () {
      this.team = { name: "" };
      this.teamForm = { team_name: "", description: "", questions_visibility: "team", questions_teams: [], results_visibility: "team", results_teams: [] };
      this.teamManagers = [];
    },

    selectTeam: function (t) {
      var self = this;
      self.team = t;
      self.teamForm = {
        team_name: t.name,
        description: t.description || "",
        questions_visibility: t.questions_visibility || "team",
        questions_teams: (t.questions_teams || []).slice(),
        results_visibility: t.results_visibility || "team",
        results_teams: (t.results_teams || []).slice(),
      };
      self.teamManagers = [];
      self.run(call("get_team_managers", { team: t.name })).then(function (list) {
        self.teamManagers = list;
      });
    },

    saveTeam: function () {
      var self = this;
      var args = Object.assign({ name: self.team.name }, self.teamForm);
      self.run(call("save_team", args)).then(function (t) {
        alertOK("Team saved");
        return self.loadTeams().then(function () {
          self.selectTeam(t);
        });
      });
    },

    deleteTeam: function () {
      var self = this;
      frappe.confirm("Delete this team? Its exams and question categories must be moved or deleted first.", function () {
        self.run(call("delete_team", { team: self.team.name })).then(function () {
          self.team = null;
          self.loadTeams();
        });
      });
    },

    addTeamManager: function () {
      var self = this;
      self.run(call("add_team_manager", { team: self.team.name, email: self.teamManagerEmail.trim() })).then(function () {
        self.teamManagerEmail = "";
        self.selectTeam(self.team);
        self.loadTeams();
      });
    },

    removeTeamManager: function (m) {
      var self = this;
      self.run(call("remove_team_manager", { team: self.team.name, user: m.id })).then(function () {
        self.selectTeam(self.team);
        self.loadTeams();
      });
    },

    // ---- users -------------------------------------------------------------

    loadUsers: function (page) {
      var self = this;
      return self.run(call("get_users", { search: self.userSearch, role: self.userRole, page: page })).then(function (r) {
        self.users = r.users;
        self.userTotal = r.total;
        self.userPage = r.page;
        self.userPageSize = r.page_size;
      });
    },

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
        self.loadUsers(self.userPage);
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
        self.loadUsers(1);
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
      if (part.field) return String(this.settingsSaved[part.field] || "").trim() !== "";
      return !!this.configured[part.config];
    },

    settingsTitle: function () {
      var section = this.settingsSection;
      var found = this.settingsSections.find(function (s) { return s.key === section; });
      return found ? found.label : "Settings";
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

    loadEmailTemplates: function () {
      var self = this;
      self.run(call("get_email_templates")).then(function (list) {
        self.emailTemplates = list;
        if (list.length && !self.emailForm.id) self.selectEmail(list[0]);
      });
    },

    selectEmail: function (t) {
      this.emailForm = { id: t.id, subject: t.subject, body: t.body };
    },

    saveEmail: function () {
      var self = this;
      self.run(call("save_email_template", self.emailForm)).then(function (t) {
        alertOK("Template saved");
        self.emailTemplates = self.emailTemplates.map(function (e) {
          return e.id === t.id ? t : e;
        });
      });
    },
  };
}
