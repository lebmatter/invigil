// Admin page: partners for staff; users, settings and email templates for
// admins. Everything shown comes through x-text, so nothing a user typed is
// ever inserted as HTML.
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

  return {
    tab: data.tab || "partners",
    isAdmin: !!data.isAdmin,
    roles: data.roles || [],
    me: data.me,
    busy: false,
    loaded: {},

    // partners
    partners: [],
    partner: null,
    partnerForm: { partner_name: "", description: "", is_active: true },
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

    // settings
    settingsForm: {
      allowed_email_domains: "",
      linkedin_share_text: "",
      x_share_text: "",
      default_text_model: "",
      default_image_model: "",
    },
    configured: {},
    integrations: [
      { key: "smtp", label: "Outgoing email (SMTP)" },
      { key: "storage", label: "Recordings bucket (S3)" },
      { key: "oidc", label: "Single sign-on (OIDC)" },
      { key: "ai", label: "AI generation" },
      { key: "payments", label: "Online payments" },
    ],

    // email templates
    emailTemplates: [],
    emailForm: { id: "", subject: "", body: "" },

    init: function () {
      this.show(this.tab, true);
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
          self.$nextTick(function () {
            if (window.feather) window.feather.replace();
          });
        });
    },

    show: function (tab, initial) {
      this.tab = tab;
      if (!initial) history.replaceState(null, "", "/admin/" + tab);
      if (this.loaded[tab]) return;
      this.loaded[tab] = true;
      if (tab === "partners") this.loadPartners();
      if (tab === "users") this.loadUsers(1);
      if (tab === "settings") this.loadSettings();
      if (tab === "email") this.loadEmailTemplates();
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
      this.partnerForm = { partner_name: "", description: "", is_active: true };
      this.members = [];
    },

    selectPartner: function (p) {
      var self = this;
      self.partner = p;
      self.partnerForm = { partner_name: p.name, description: p.description || "", is_active: !!p.is_active };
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
      bootstrap.Modal.getOrCreateInstance(document.getElementById("adminUserModal")).show();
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
        bootstrap.Modal.getOrCreateInstance(document.getElementById("adminUserModal")).hide();
        alertOK("User saved");
        self.loadUsers(self.userPage);
      });
    },

    sendPasswordLink: function () {
      this.run(call("send_password_link", { user: this.userForm.id })).then(function () {
        alertOK("Password link sent");
      });
    },

    // ---- settings ----------------------------------------------------------

    loadSettings: function () {
      var self = this;
      self.run(call("get_settings")).then(function (r) {
        var s = r.settings;
        self.settingsForm = {
          allowed_email_domains: (s.allowed_email_domains || []).join(", "),
          linkedin_share_text: s.linkedin_share_text || "",
          x_share_text: s.x_share_text || "",
          default_text_model: s.default_text_model || "",
          default_image_model: s.default_image_model || "",
        };
        self.configured = r.configured || {};
      });
    },

    saveSettings: function () {
      this.run(call("save_settings", this.settingsForm)).then(function () {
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
