// The bulk import dialogs, shared by the admin page, the studio and the
// import history page (/imports). Each dialog is a component of its own
// (templates/partials/import_dialogs.html) and talks to its page by window
// events, so any page can open one:
//
//   open-import    {kind, target?, choices?}  opens the dialog of that kind.
//                  target fixes what the file goes into (a batch or a
//                  category); without it the dialog offers choices.
//   follow-import  {kind, target, imp}        follows a running user import
//                  without opening the dialog (e.g. found after a reload).
//   import-changed {kind, target, imp}        an import moved on.
//   import-done    {kind, target, imp|result} an import ended.
//
// Kinds: users, batch_users, questions, exam.
(function () {
  "use strict";

  var MAX_BYTES = 5 * 1024 * 1024;

  function running(imp) {
    return !!imp && (imp.status === "Pending" || imp.status === "Running");
  }

  function emit(name, detail) {
    window.dispatchEvent(new CustomEvent(name, { detail: detail }));
  }

  function api(method, args) {
    return invigil.call({ method: method, args: args || {}, silent: true }).then(function (r) {
      return r.message;
    });
  }

  // extend copies src onto o with descriptors, so getters stay getters.
  function extend(o, src) {
    Object.defineProperties(o, Object.getOwnPropertyDescriptors(src));
    return o;
  }

  function message(e, fallback) {
    return (e && e.message) || fallback;
  }

  // openImport opens an import dialog from a page script.
  window.openImport = function (kind, detail) {
    emit("open-import", Object.assign({ kind: kind }, detail || {}));
  };
  window.importRunning = running;

  // base is what every dialog has: the file picked, the error shown, and
  // the target (a batch or a category), fixed by the opener or chosen here.
  function base(kind) {
    return {
      kind: kind,
      file: null,
      error: "",
      busy: false,
      dragOver: false,
      target: "",
      fixedTarget: false,
      choices: [],

      running: running,

      // onOpenEvent is bound to open-import on the window.
      onOpenEvent: function (d) {
        if (!d || d.kind !== this.kind) return;
        this.target = d.target || "";
        this.fixedTarget = !!d.target;
        if (d.choices) this.choices = d.choices;
        if (!this.fixedTarget && !this.target && this.choices.length === 1) this.target = this.choices[0].name;
        this.opened();
        this.$root.showModal();
      },

      opened: function () {
        this.file = null;
        this.error = "";
      },

      close: function () {
        this.$root.close();
      },

      // checkFile takes a picked file, or says why it cannot.
      checkFile: function (file, ext, what) {
        this.error = "";
        if (!file) return false;
        if (!new RegExp("\\." + ext + "$", "i").test(file.name)) {
          this.error = "Choose " + what;
          return false;
        }
        if (file.size > MAX_BYTES) {
          this.error = "The file is larger than 5 MB.";
          return false;
        }
        return true;
      },

      // ended is called when a followed import has ended (followable).
      ended: function () {},

      targetTitle: function () {
        var t = this.target;
        var c = this.choices.find(function (x) { return x.name === t; });
        return c ? c.title || c.name : t;
      },
    };
  }

  // followable adds following a background user import: it asks again every
  // second until the import ends, and tells the page as it goes.
  function followable(o) {
    return extend(o, {
      imp: null,
      impTarget: "",
      timer: null,

      // shown is the import of the dialog's current target, if any.
      shown: function () {
        return this.imp && this.impTarget === this.target ? this.imp : null;
      },

      follow: function (target, imp) {
        var self = this;
        clearTimeout(self.timer);
        if (!imp) return;
        self.imp = imp;
        self.impTarget = target;
        emit("import-changed", { kind: self.kind, target: target, imp: imp });
        if (!running(imp)) {
          self.ended(target, imp);
          emit("import-done", { kind: self.kind, target: target, imp: imp });
          return;
        }
        self.timer = setTimeout(function () {
          self.poll(target, imp).then(
            function (r) { self.follow(target, r || imp); },
            function (err) {
              // The batch or the import is gone: there is nothing to follow.
              if (err && (err.status === 404 || err.status === 403)) {
                if (self.impTarget === target) self.imp = null;
                return;
              }
              self.follow(target, imp);
            }
          );
        }, 1000);
      },

      onFollowEvent: function (d) {
        if (!d || d.kind !== this.kind || !running(d.imp)) return;
        if (running(this.imp) && this.impTarget === d.target) return;
        this.follow(d.target, d.imp);
      },
    });
  }

  // --- users (admin) --------------------------------------------------------

  window.userImportDialog = function () {
    return followable(extend(base("users"), {
      invite: true,

      opened: function () {
        var self = this;
        self.error = "";
        if (!running(self.imp)) self.imp = null;
        // Show an import that is still running, e.g. after a reload.
        api("admin.get_user_import", {}).then(function (r) {
          if (r && running(r) && !running(self.imp)) self.follow("", r);
        }, function () {});
      },

      poll: function (target, imp) {
        return api("admin.get_user_import", { id: imp.id });
      },

      pick: function (file) {
        var self = this;
        if (!self.checkFile(file, "csv", "a .csv file")) return;
        self.busy = true;
        file.text().then(function (text) {
          return api("admin.import_users", { csv: text, send_invite: self.invite ? 1 : 0, filename: file.name });
        }).then(function (r) {
          self.busy = false;
          self.follow("", r);
        }, function (e) {
          self.busy = false;
          self.error = message(e, "The file could not be imported");
        });
      },
    }));
  };

  // --- users into a batch ---------------------------------------------------

  window.batchImportDialog = function () {
    return followable(extend(base("batch_users"), {
      text: "",
      rows: [],
      queueing: false,

      get importing() {
        return this.queueing || running(this.shown());
      },

      opened: function () {
        var self = this;
        if (!running(self.shown())) {
          if (self.impTarget !== self.target || !running(self.imp)) self.imp = null;
          self.removeFile();
        }
        self.lookUp();
      },

      // lookUp shows an import into the target that is still running.
      lookUp: function () {
        var self = this, target = self.target;
        if (!target || running(self.shown())) return;
        api("studio.get_batch_import", { batch_name: target }).then(function (r) {
          if (self.target === target && running(r) && !running(self.shown())) self.follow(target, r);
        }, function () {});
      },

      poll: function (target, imp) {
        return api("studio.get_batch_import", { batch_name: target, id: imp.id });
      },

      chooseTarget: function (name) {
        this.target = name;
        this.removeFile();
        this.lookUp();
      },

      pick: function (file) {
        var self = this;
        if (!file) return;
        if (!/\.csv$/i.test(file.name)) {
          self.error = "Please upload a .csv file";
          return;
        }
        self.file = file;
        self.text = "";
        self.rows = [];
        self.error = "";
        if (!running(self.shown())) self.imp = null;
        var reader = new FileReader();
        reader.onload = function (e) { self.parse(e.target.result); };
        reader.readAsText(file);
      },

      // parse reads the file for the preview only. The server reads the file
      // itself when it is imported.
      parse: function (content) {
        this.text = content;
        var lines = content.split(/\r?\n/).map(function (text, index) {
          return { text: text, line: index + 1 };
        }).filter(function (row) { return row.text.trim(); });
        if (lines.length < 2) {
          this.error = "CSV must have a header row and at least one data row";
          return;
        }
        var unquote = function (c) { return c.trim().replace(/^["']|["']$/g, ""); };
        var headers = lines[0].text.toLowerCase().split(",").map(unquote);
        var emailIdx = headers.indexOf("email");
        var fnIdx = headers.indexOf("first_name");
        var lnIdx = headers.indexOf("last_name");
        if (emailIdx === -1) {
          this.error = "CSV must have an 'email' column";
          return;
        }
        if (fnIdx === -1) {
          this.error = "CSV must have a 'first_name' column";
          return;
        }
        var rows = [];
        for (var i = 1; i < lines.length; i++) {
          var cols = lines[i].text.split(",").map(unquote);
          rows.push({
            line: lines[i].line,
            email: cols[emailIdx] || "",
            first_name: cols[fnIdx] || "",
            last_name: lnIdx !== -1 ? (cols[lnIdx] || "") : "",
          });
        }
        this.rows = rows;
      },

      removeFile: function () {
        this.file = null;
        this.text = "";
        this.rows = [];
        this.error = "";
        if (this.$refs.batchCsvInput) this.$refs.batchCsvInput.value = "";
      },

      // send hands the file to the server, which creates the users in the
      // background, and follows the import to its end.
      send: function () {
        var self = this, target = self.target;
        if (self.rows.length === 0 || !target || self.importing) return;
        self.queueing = true;
        api("studio.import_batch_users", { batch_name: target, csv: self.text, filename: self.file && self.file.name }).then(
          function (r) {
            self.queueing = false;
            self.follow(target, r);
          },
          function (e) {
            self.queueing = false;
            self.error = message(e, "The file could not be imported");
          }
        );
      },

      ended: function (target, imp) {
        if (imp.status === "Failed") {
          invigil.show_alert({ message: "The import could not be completed", indicator: "red" });
        } else {
          var parts = [];
          if (imp.created) parts.push(imp.created + " created");
          if (imp.existing) parts.push(imp.existing + " existing skipped");
          if (imp.failed) parts.push(imp.failed + " errors");
          invigil.show_alert({ message: parts.join(", ") || "Done", indicator: imp.created ? "green" : "orange" });
        }
        if (this.target === target) this.removeFile();
      },
    }));
  };

  // --- questions into a category -------------------------------------------

  window.questionImportDialog = function () {
    return extend(base("questions"), {
      result: null,

      opened: function () {
        this.file = null;
        this.error = "";
        this.result = null;
      },

      pick: function (file) {
        this.result = null;
        this.file = this.checkFile(file, "csv", "a .csv file") ? file : null;
      },

      // send hands the file to the server, which checks every row and saves
      // all of them or none.
      send: function () {
        var self = this, target = self.target, file = self.file;
        if (!file || !target || self.busy) return;
        self.busy = true;
        self.error = "";
        self.result = null;
        file.text().then(function (text) {
          return api("studio.import_questions", { category: target, csv: text, filename: file.name });
        }).then(function (r) {
          self.busy = false;
          self.result = r;
          if (r && r.created > 0) {
            self.file = null;
            invigil.show_alert({ message: r.created + " questions imported", indicator: "green" });
          }
          emit("import-done", { kind: self.kind, target: target, result: r });
        }, function (e) {
          self.busy = false;
          self.error = message(e, "The questions could not be imported");
          emit("import-done", { kind: self.kind, target: target, result: null });
        });
      },
    });
  };

  // --- an exam from a JSON export ------------------------------------------

  window.examImportDialog = function () {
    return extend(base("exam"), {
      pick: function (file) {
        this.file = this.checkFile(file, "json", "a .json file made by an exam's Export") ? file : null;
      },

      send: function () {
        var self = this, file = self.file;
        if (!file || self.busy) return;
        self.busy = true;
        self.error = "";
        file.text().then(function (text) {
          return api("studio.import_exam", { json_text: text, filename: file.name });
        }).then(function (exam) {
          self.busy = false;
          invigil.show_alert({ message: "Imported " + exam.title, indicator: "green" });
          self.close();
          emit("import-done", { kind: self.kind, target: exam.name, exam: exam });
        }, function (e) {
          self.busy = false;
          self.error = message(e, "The exam could not be imported");
          emit("import-done", { kind: self.kind, target: "", exam: null });
        });
      },
    });
  };
})();
