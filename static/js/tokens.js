// API tokens on the profile page (templates/pages/profile.html): make a
// token for a team that has MCP access, see it once, list and revoke.

(function () {
  "use strict";

  function call(method, args) {
    return invigil.call({ method: "auth." + method, args: args || {} }).then(function (r) {
      return r.message;
    });
  }

  function newForm() {
    return { label: "", team: "", permissions: [], ttl_days: 30 };
  }

  // implied returns the read a write permission implies, or "".
  function implied(p) {
    return /:write$/.test(p) ? p.replace(/:write$/, ":read") : "";
  }

  window.apiTokensPage = function () {
    return {
      loaded: false,
      busy: false,
      enabled: false,
      mcpURL: "",
      catalogue: [],
      ttlDays: [],
      grants: [],
      tokens: [],
      form: newForm(),
      // made is the token just made, shown once.
      made: null,
      copied: "",

      init: function () {
        var self = this;
        Promise.all([call("get_token_options"), call("get_tokens")]).then(function (r) {
          self.enabled = r[0].enabled;
          self.mcpURL = r[0].mcp_url;
          self.catalogue = r[0].permissions;
          self.ttlDays = r[0].ttl_days;
          self.grants = r[0].grants;
          self.tokens = r[1];
          self.loaded = true;
        });
      },

      grant: function () {
        var team = this.form.team;
        return this.grants.find(function (g) { return g.team_id === team; }) || null;
      },

      // allowed lists the permissions the chosen team's grant offers,
      // reads implied by its writes included.
      allowed: function () {
        var g = this.grant();
        if (!g) return [];
        var set = {};
        g.permissions.forEach(function (p) {
          set[p] = true;
          var r = implied(p);
          if (r) set[r] = true;
        });
        return this.catalogue.filter(function (p) { return set[p.name]; });
      },

      ttlChoices: function () {
        var g = this.grant();
        return this.ttlDays.filter(function (d) { return !g || d <= g.max_ttl_days; });
      },

      openCreate: function () {
        this.form = newForm();
        if (this.grants.length === 1) this.pickTeam(this.grants[0].team_id);
        this.$refs.createDlg.showModal();
      },

      pickTeam: function (team) {
        this.form.team = team;
        var g = this.grant();
        // Everything the grant offers starts ticked except seeing names.
        this.form.permissions = this.allowed().map(function (p) { return p.name; })
          .filter(function (p) { return p !== "pii:read"; });
        if (g && this.form.ttl_days > g.max_ttl_days) this.form.ttl_days = g.max_ttl_days;
      },

      create: function () {
        var self = this;
        self.busy = true;
        call("create_token", self.form).then(function (r) {
          self.$refs.createDlg.close();
          self.made = r;
          self.copied = "";
          self.tokens.unshift(r.record);
          self.$refs.madeDlg.showModal();
        }).finally(function () { self.busy = false; });
      },

      revoke: function (t) {
        var self = this;
        // The dialog shows its message as HTML, so the label is escaped.
        invigil.confirm("Revoke the token <strong>" + invigil.utils.escape_html(t.label) + "</strong>? Agents using it stop working at once.", function () {
          self.busy = true;
          call("revoke_token", { id: t.id }).then(function () {
            self.tokens = self.tokens.filter(function (x) { return x.id !== t.id; });
            invigil.show_alert({ message: "Token revoked", indicator: "green" });
          }).finally(function () { self.busy = false; });
        });
      },

      // claudeCommand is the Claude Code command that adds the server.
      claudeCommand: function () {
        if (!this.made) return "";
        return "claude mcp add --transport http invigil " + this.mcpURL +
          " --header \"Authorization: Bearer " + this.made.token + "\"";
      },

      // jsonConfig is the mcpServers entry other clients take.
      jsonConfig: function () {
        if (!this.made) return "";
        return JSON.stringify({ mcpServers: { invigil: {
          type: "http", url: this.mcpURL, headers: { Authorization: "Bearer " + this.made.token },
        } } }, null, 2);
      },

      copy: function (what, text) {
        var self = this;
        navigator.clipboard.writeText(text).then(function () { self.copied = what; });
      },

      closeMade: function () {
        this.made = null;
        this.$refs.madeDlg.close();
      },

      date: function (s) {
        return s ? new Date(s).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric" }) : "never";
      },

      permLabel: function (name) {
        var p = this.catalogue.find(function (x) { return x.name === name; });
        return p ? p.label : name;
      },
    };
  };
})();
