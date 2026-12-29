function usersStudioApp() {
  return {
    batches: [],
    selectedBatch: null,
    batchUsers: [],
    batchSearchQuery: "",
    userFilterQuery: "",

    loadingUsers: false,
    addingUsers: false,
    creatingUser: false,
    removingUser: null,
    creatingBatch: false,
    // The selected batch's running import, as the import dialog follows it
    // (static/js/imports.js), for the line in the "Add new users" panel.
    batchImport: null,

    existingAddMode: "search",
    searchQuery: "",
    searchResults: [],
    selectedEmails: [],
    bulkEmailsText: "",

    newUserForm: { email: "", first_name: "", last_name: "" },

    batchForm: { batch_name: "", description: "" },

    get filteredBatches() {
      if (!this.batchSearchQuery) return this.batches;
      var q = this.batchSearchQuery.toLowerCase();
      return this.batches.filter(function(b) {
        return (b.batch_name || "").toLowerCase().includes(q) ||
               (b.description || "").toLowerCase().includes(q);
      });
    },

    get filteredUsers() {
      if (!this.userFilterQuery) return this.batchUsers;
      var q = this.userFilterQuery.toLowerCase();
      return this.batchUsers.filter(function(u) {
        return (u.full_name || "").toLowerCase().includes(q) ||
               (u.candidate || "").toLowerCase().includes(q);
      });
    },

    init() {
      this.loadBatches();
    },

    importRunning(imp) {
      return !!imp && (imp.status === "Pending" || imp.status === "Running");
    },

    loadBatches() {
      var self = this;
      invigil.call({
        method: "studio.get_batches_with_counts",
        callback: function(r) {
          self.batches = r.message || [];
        },
      });
    },

    selectBatch(batch) {
      this.selectedBatch = batch;
      this.userFilterQuery = "";
      this.searchQuery = "";
      this.searchResults = [];
      this.selectedEmails = [];
      this.batchImport = null;
      this.loadBatchUsers(batch.name);
      // Pick up an import that is still running, e.g. after a reload.
      var self = this;
      invigil.call({
        method: "studio.get_batch_import",
        args: { batch_name: batch.name },
        silent: true,
        callback: function(r) {
          // The import dialog follows it and reports back (onImportChanged).
          if (self.isSelected(batch.name) && self.importRunning(r.message)) {
            window.dispatchEvent(new CustomEvent("follow-import", {
              detail: { kind: "batch_users", target: batch.name, imp: r.message },
            }));
          }
        },
      });
    },

    isSelected(batchName) {
      return !!this.selectedBatch && this.selectedBatch.name === batchName;
    },

    loadBatchUsers(batchName) {
      var self = this;
      self.loadingUsers = true;
      invigil.call({
        method: "studio.get_batch_users",
        args: { batch_name: batchName },
        callback: function(r) {
          self.batchUsers = r.message || [];
          self.loadingUsers = false;
          self.refreshBatchCount(batchName);
        },
        error: function() {
          self.loadingUsers = false;
        },
      });
    },

    openBatchModal() {
      this.batchForm = { batch_name: "", description: "" };
      this.$refs.batchCreateModal.showModal();
    },

    createBatch() {
      var self = this;
      if (!self.batchForm.batch_name.trim()) return;
      self.creatingBatch = true;
      invigil.call({
        method: "studio.create_batch",
        args: {
          batch_name: self.batchForm.batch_name.trim(),
          description: self.batchForm.description.trim(),
        },
        callback: function(r) {
          self.creatingBatch = false;
          if (r.message) {
            self.batches.push(r.message);
            self.$refs.batchCreateModal.close();
            invigil.show_alert({ message: "Batch created", indicator: "green" });
            self.selectBatch(r.message);
          }
        },
        error: function() {
          self.creatingBatch = false;
        },
      });
    },

    searchExistingUsers() {
      var self = this;
      if (!self.searchQuery || self.searchQuery.length < 2) {
        self.searchResults = [];
        return;
      }
      invigil.call({
        method: "studio.search_users",
        args: { query: self.searchQuery },
        callback: function(r) {
          self.searchResults = r.message || [];
        },
      });
    },

    toggleUserSelection(email) {
      var idx = this.selectedEmails.indexOf(email);
      if (idx === -1) {
        this.selectedEmails.push(email);
      } else {
        this.selectedEmails.splice(idx, 1);
      }
    },

    addSelectedUsers() {
      var self = this;
      if (self.selectedEmails.length === 0 || !self.selectedBatch) return;
      self.addingUsers = true;
      invigil.call({
        method: "studio.add_users_to_batch",
        args: {
          batch_name: self.selectedBatch.name,
          emails: self.selectedEmails.join(","),
        },
        callback: function(r) {
          self.addingUsers = false;
          var d = r.message || {};
          var parts = [];
          if (d.added) parts.push(d.added + " added");
          if (d.skipped) parts.push(d.skipped + " already in batch");
          if (d.not_found && d.not_found.length) parts.push(d.not_found.length + " not found");
          invigil.show_alert({ message: parts.join(", ") || "Done", indicator: d.added ? "green" : "orange" });
          self.selectedEmails = [];
          self.searchQuery = "";
          self.searchResults = [];
          self.loadBatchUsers(self.selectedBatch.name);
          self.refreshBatchCount(self.selectedBatch.name);
        },
        error: function() {
          self.addingUsers = false;
        },
      });
    },

    openAddExistingModal() {
      this.existingAddMode = "search";
      this.searchQuery = "";
      this.searchResults = [];
      this.selectedEmails = [];
      this.bulkEmailsText = "";
      this.$refs.addExistingUsersModal.showModal();
    },

    addExistingUsersFromModal() {
      var self = this;
      if (!self.selectedBatch) return;

      var emails;
      if (self.existingAddMode === "search") {
        if (self.selectedEmails.length === 0) return;
        emails = self.selectedEmails.join(",");
      } else {
        if (!self.bulkEmailsText.trim()) return;
        emails = self.bulkEmailsText.trim();
      }

      self.addingUsers = true;
      invigil.call({
        method: "studio.add_users_to_batch",
        args: {
          batch_name: self.selectedBatch.name,
          emails: emails,
        },
        callback: function(r) {
          self.addingUsers = false;
          var d = r.message || {};
          var parts = [];
          if (d.added) parts.push(d.added + " added");
          if (d.skipped) parts.push(d.skipped + " already in batch");
          if (d.not_found && d.not_found.length) parts.push(d.not_found.length + " not found");
          invigil.show_alert({ message: parts.join(", ") || "Done", indicator: d.added ? "green" : "orange" });
          self.$refs.addExistingUsersModal.close();
          self.selectedEmails = [];
          self.searchQuery = "";
          self.searchResults = [];
          self.bulkEmailsText = "";
          self.loadBatchUsers(self.selectedBatch.name);
          self.refreshBatchCount(self.selectedBatch.name);
        },
        error: function() {
          self.addingUsers = false;
        },
      });
    },

    createAndAddUser() {
      var self = this;
      if (!self.newUserForm.email || !self.newUserForm.first_name || !self.selectedBatch) return;
      self.creatingUser = true;
      invigil.call({
        method: "studio.create_users_and_add_to_batch",
        args: {
          batch_name: self.selectedBatch.name,
          users_data: JSON.stringify([{
            email: self.newUserForm.email.trim(),
            first_name: self.newUserForm.first_name.trim(),
            last_name: self.newUserForm.last_name.trim(),
          }]),
        },
        callback: function(r) {
          self.creatingUser = false;
          var d = r.message || {};
          if (d.errors && d.errors.length) {
            invigil.show_alert({ message: d.errors[0].error, indicator: "red" });
            return;
          }
          if (d.skipped) {
            invigil.show_alert({ message: "User already exists", indicator: "orange" });
          } else if (d.created) {
            invigil.show_alert({ message: "User created and added to batch", indicator: "green" });
          }
          self.newUserForm = { email: "", first_name: "", last_name: "" };
          self.loadBatchUsers(self.selectedBatch.name);
          self.refreshBatchCount(self.selectedBatch.name);
        },
        error: function() {
          self.creatingUser = false;
        },
      });
    },

    removeUser(user) {
      var self = this;
      self.removingUser = user.candidate;
      invigil.call({
        method: "studio.remove_user_from_batch",
        args: {
          batch_name: self.selectedBatch.name,
          email: user.candidate,
        },
        callback: function() {
          self.removingUser = null;
          self.batchUsers = self.batchUsers.filter(function(u) { return u.candidate !== user.candidate; });
          self.refreshBatchCount(self.selectedBatch.name);
          invigil.show_alert({ message: "User removed", indicator: "green" });
        },
        error: function() {
          self.removingUser = null;
        },
      });
    },

    refreshBatchCount(batchName) {
      var batch = this.batches.find(function(b) { return b.name === batchName; });
      if (batch) {
        batch.user_count = this.batchUsers.length;
      }
    },

    // onImportChanged hears from the import dialog: the panel shows a
    // running import of the selected batch, and its users are read again
    // when one ends.
    onImportChanged(d) {
      if (!d || d.kind !== "batch_users" || !this.isSelected(d.target)) return;
      this.batchImport = this.importRunning(d.imp) ? d.imp : null;
      if (!this.importRunning(d.imp)) this.loadBatchUsers(d.target);
    },
  };
}
window.usersStudioApp = usersStudioApp;
