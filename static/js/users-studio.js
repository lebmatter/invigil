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
    // Set while the file is being handed to the server.
    queueingCsv: false,
    // The selected batch's import: the one running, or the last one that
    // was followed to its end here.
    batchImport: null,
    importTimer: null,

    existingAddMode: "search",
    searchQuery: "",
    searchResults: [],
    selectedEmails: [],
    bulkEmailsText: "",

    newUserForm: { email: "", first_name: "", last_name: "" },

    csvFile: null,
    csvText: "",
    csvParsed: [],
    csvError: "",
    csvDragOver: false,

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

    // An import is created by the server in the background; this is true
    // from the upload until it has ended.
    get importingCsv() {
      return this.queueingCsv || this.importRunning(this.batchImport);
    },

    init() {
      this.loadBatches();
    },

    importRunning(imp) {
      return !!imp && (imp.status === "Pending" || imp.status === "Running");
    },

    loadBatches() {
      var self = this;
      frappe.call({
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
      clearTimeout(this.importTimer);
      this.batchImport = null;
      this.loadBatchUsers(batch.name);
      // Pick up an import that is still running, e.g. after a reload.
      var self = this;
      frappe.call({
        method: "studio.get_batch_import",
        args: { batch_name: batch.name },
        silent: true,
        callback: function(r) {
          if (self.isSelected(batch.name) && !self.batchImport && self.importRunning(r.message)) {
            self.followImport(batch.name, r.message);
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
      frappe.call({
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
      frappe.call({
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
            frappe.show_alert({ message: "Batch created", indicator: "green" });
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
      frappe.call({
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
      frappe.call({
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
          frappe.show_alert({ message: parts.join(", ") || "Done", indicator: d.added ? "green" : "orange" });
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
      frappe.call({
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
          frappe.show_alert({ message: parts.join(", ") || "Done", indicator: d.added ? "green" : "orange" });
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
      frappe.call({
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
            frappe.show_alert({ message: d.errors[0].error, indicator: "red" });
            return;
          }
          if (d.skipped) {
            frappe.show_alert({ message: "User already exists", indicator: "orange" });
          } else if (d.created) {
            frappe.show_alert({ message: "User created and added to batch", indicator: "green" });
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
      frappe.call({
        method: "studio.remove_user_from_batch",
        args: {
          batch_name: self.selectedBatch.name,
          email: user.candidate,
        },
        callback: function() {
          self.removingUser = null;
          self.batchUsers = self.batchUsers.filter(function(u) { return u.candidate !== user.candidate; });
          self.refreshBatchCount(self.selectedBatch.name);
          frappe.show_alert({ message: "User removed", indicator: "green" });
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

    handleCsvSelect(event) {
      var file = event.target.files[0];
      if (file) this.processCsvFile(file);
    },

    handleCsvDrop(event) {
      var file = event.dataTransfer.files[0];
      if (file) this.processCsvFile(file);
    },

    processCsvFile(file) {
      if (!file.name.toLowerCase().endsWith(".csv")) {
        this.csvError = "Please upload a .csv file";
        if (this.$refs.csvFileInput) this.$refs.csvFileInput.value = "";
        return;
      }
      var self = this;
      self.csvFile = file;
      self.csvText = "";
      self.csvError = "";
      self.csvParsed = [];
      if (!self.importRunning(self.batchImport)) self.batchImport = null;

      var reader = new FileReader();
      reader.onload = function(e) {
        self.parseCsv(e.target.result);
      };
      reader.readAsText(file);
    },

    // parseCsv reads the file for the preview only. The server reads the
    // file itself when it is imported.
    parseCsv(content) {
      this.csvText = content;
      var lines = content.split(/\r?\n/).map(function (text, index) {
        return { text: text, line: index + 1 };
      }).filter(function (row) { return row.text.trim(); });
      if (lines.length < 2) {
        this.csvError = "CSV must have a header row and at least one data row";
        return;
      }

      var headerLine = lines[0].text.toLowerCase();
      var headers = headerLine.split(",").map(function(h) { return h.trim().replace(/^["']|["']$/g, ""); });
      var emailIdx = headers.indexOf("email");
      var fnIdx = headers.indexOf("first_name");
      var lnIdx = headers.indexOf("last_name");

      if (emailIdx === -1) {
        this.csvError = "CSV must have an 'email' column";
        return;
      }
      if (fnIdx === -1) {
        this.csvError = "CSV must have a 'first_name' column";
        return;
      }

      var parsed = [];
      for (var i = 1; i < lines.length; i++) {
        var cols = lines[i].text.split(",").map(function(c) { return c.trim().replace(/^["']|["']$/g, ""); });
        parsed.push({
          line: lines[i].line,
          email: cols[emailIdx] || "",
          first_name: cols[fnIdx] || "",
          last_name: lnIdx !== -1 ? (cols[lnIdx] || "") : "",
        });
      }
      this.csvParsed = parsed;
    },

    // openBatchImportModal opens the CSV import of the selected batch. A
    // finished import's result is cleared; a running one is shown.
    openBatchImportModal() {
      if (!this.selectedBatch) return;
      if (!this.importRunning(this.batchImport)) {
        this.batchImport = null;
        this.removeCsvFile();
      }
      this.$refs.batchImportModal.showModal();
    },

    removeCsvFile() {
      this.csvFile = null;
      this.csvText = "";
      this.csvParsed = [];
      this.csvError = "";
      if (this.$refs.csvFileInput) this.$refs.csvFileInput.value = "";
    },

    // importCsvUsers hands the file to the server, which creates the users
    // in the background, and follows the import to its end.
    importCsvUsers() {
      var self = this;
      if (self.csvParsed.length === 0 || !self.selectedBatch || self.importingCsv) return;
      var batchName = self.selectedBatch.name;
      self.queueingCsv = true;
      frappe.call({
        method: "studio.import_batch_users",
        args: { batch_name: batchName, csv: self.csvText },
        callback: function(r) {
          self.queueingCsv = false;
          if (self.isSelected(batchName)) self.followImport(batchName, r.message);
        },
        error: function() {
          self.queueingCsv = false;
        },
      });
    },

    // followImport shows an import of the selected batch and asks again
    // every second until it has ended.
    followImport(batchName, imp) {
      var self = this;
      clearTimeout(self.importTimer);
      if (!self.isSelected(batchName)) return;
      self.batchImport = imp;
      if (!self.importRunning(imp)) {
        self.importEnded(batchName, imp);
        return;
      }
      self.importTimer = setTimeout(function() {
        frappe.call({
          method: "studio.get_batch_import",
          args: { batch_name: batchName, id: imp.id },
          silent: true,
          callback: function(r) { self.followImport(batchName, r.message || imp); },
          error: function(err) {
            // The batch or the import is gone: there is nothing to follow.
            if (err && (err.status === 404 || err.status === 403)) {
              if (self.isSelected(batchName)) self.batchImport = null;
              return;
            }
            self.followImport(batchName, imp);
          },
        });
      }, 1000);
    },

    importEnded(batchName, imp) {
      if (imp.status === "Failed") {
        frappe.show_alert({ message: "The import could not be completed", indicator: "red" });
      } else {
        var parts = [];
        if (imp.created) parts.push(imp.created + " created");
        if (imp.existing) parts.push(imp.existing + " existing skipped");
        if (imp.failed) parts.push(imp.failed + " errors");
        frappe.show_alert({ message: parts.join(", ") || "Done", indicator: imp.created ? "green" : "orange" });
      }
      this.removeCsvFile();
      this.loadBatchUsers(batchName);
    },
  };
}
window.usersStudioApp = usersStudioApp;
