// The studio's Trainings tab: the list of trainings, the slides of the open
// one, and the editor (and preview) of the picked slide. The whole training
// is saved at once; slides and quiz questions carry their ids so learners'
// progress stays with them.
function trainingStudioApp() {
  var KINDS = [
    { kind: "Text", label: "Text", hint: "rich text" },
    { kind: "YouTube", label: "Video", hint: "a YouTube link" },
    { kind: "PDF", label: "PDF", hint: "its pages, one after another" },
    { kind: "Acknowledge", label: "Acknowledge", hint: "a statement to agree to" },
  ];
  var seq = 0;
  function key() { return "k" + (++seq); }

  // withKeys gives slides and questions a local key for x-for, kept apart
  // from their ids (a new one has none until saved).
  function withKeys(tr) {
    tr.slides.forEach(function (s) {
      s._key = key();
      s.youtube_url = s.youtube_id ? "https://www.youtube.com/watch?v=" + s.youtube_id : "";
      s.pdf_pages = s.pdf_pages || [];
      s.quiz.forEach(function (q) { q._key = key(); });
    });
    return tr;
  }

  function strip(o) {
    var out = {};
    Object.keys(o).forEach(function (k) { if (k.charAt(0) !== "_") out[k] = o[k]; });
    return out;
  }

  return {
    kinds: KINDS,
    trainings: [],
    loading: true,
    search: "",
    showArchived: false,
    current: null,
    assign: null,
    assignments: [],
    progress: null,
    progressQuery: "",
    progressStatus: "",
    batches: [],
    slideIdx: -1,
    view: "edit",
    dirty: false,
    saving: false,
    uploading: false,
    form: null,
    menuOpen: false,
    menuStyle: {},
    addOpen: false,
    teams: (window.examStudioData && window.examStudioData.teams) || [],
    isAdmin: !!(window.examStudioData && window.examStudioData.isAdmin),
    certificateTemplates: (window.examStudioData && window.examStudioData.certificateTemplates) || [],

    init() {
      var self = this;
      this.load();
      window.addEventListener("beforeunload", function (e) {
        if (self.dirty) { e.preventDefault(); e.returnValue = ""; }
      });
    },

    get shownTrainings() {
      var want = this.showArchived, q = this.search.trim().toLowerCase();
      return this.trainings.filter(function (t) {
        return !!t.archived === want && (!q || t.title.toLowerCase().indexOf(q) >= 0);
      });
    },

    get archivedCount() {
      return this.trainings.filter(function (t) { return t.archived; }).length;
    },

    get slide() {
      return this.current && this.slideIdx >= 0 ? this.current.slides[this.slideIdx] || null : null;
    },

    kindLabel(kind) {
      var k = KINDS.find(function (x) { return x.kind === kind; });
      return k ? k.label : kind;
    },

    bodyLabel(kind) {
      return kind === "Text" ? "Text" : kind === "Acknowledge" ? "Statement to acknowledge" : "Caption (optional)";
    },

    bodyPlaceholder(kind) {
      return kind === "Acknowledge" ? "e.g. I have read the information security policy and will follow it." :
        kind === "Text" ? "What learners read on this slide" : "Shown under the " + (kind === "PDF" ? "pages" : "video");
    },

    // missing is what a slide lacks before the training can be published.
    missing(s) {
      var text = (s.body || "").replace(/<[^>]*>/g, "").trim();
      if (s.kind === "Text" && !text && s.body.indexOf("<img") < 0) return "No text";
      if (s.kind === "YouTube" && !this.ytId(s)) return "No video";
      if (s.kind === "PDF" && !s.pdf_pages.length) return "No PDF";
      if (s.kind === "Acknowledge" && !text) return "No statement";
      return "";
    },

    ytId(s) {
      var m = /(?:youtube\.com\/(?:watch\?(?:.*&)?v=|embed\/|shorts\/|live\/)|youtu\.be\/)([A-Za-z0-9_-]{11})/.exec(s.youtube_url || "");
      return m ? m[1] : "";
    },

    fileURL(name) {
      return "/api/trainingstudio/file/" + encodeURIComponent(name);
    },

    toggleArchived() {
      if (!this.leave()) return;
      this.showArchived = !this.showArchived;
      this.search = "";
    },

    toggleMenu(ev) {
      this.menuOpen = !this.menuOpen;
      if (this.menuOpen) {
        var r = ev.currentTarget.getBoundingClientRect();
        this.menuStyle = { top: (r.bottom + 2) + "px", right: (window.innerWidth - r.right) + "px", left: "auto" };
      }
    },

    load() {
      var self = this;
      return apiCall({ method: "trainingstudio.get_trainings" }).then(function (r) {
        self.trainings = r.message.trainings || [];
        self.loading = false;
      }, function (e) {
        self.loading = false;
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    // leave asks before unsaved changes are dropped; false keeps them.
    leave() {
      if (this.dirty && !window.confirm("Drop the unsaved changes to this training?")) return false;
      this.current = null;
      this.slideIdx = -1;
      this.dirty = false;
      return true;
    },

    open(name, keepSlide) {
      if (this.current && this.current.name === name && !keepSlide) return Promise.resolve();
      if (!keepSlide && !this.leave()) return Promise.resolve();
      var self = this, at = keepSlide ? this.slideIdx : 0;
      return apiCall({ method: "trainingstudio.get_training", args: { name: name } }).then(function (r) {
        self.show(r.message, at);
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    show(tr, at) {
      this.current = withKeys(tr);
      this.dirty = false;
      this.pickSlide(tr.slides.length ? Math.min(Math.max(at || 0, 0), tr.slides.length - 1) : -1);
    },

    pickSlide(i) {
      this.slideIdx = i;
      var self = this;
      this.$nextTick(function () {
        if (self.$refs.slideBody && self.slide) self.$refs.slideBody.innerHTML = self.slide.body || "";
      });
    },

    touch() { this.dirty = true; },

    addSlide(kind) {
      this.current.slides.push({ _key: key(), id: "", kind: kind, title: "", body: "", youtube_id: "", youtube_url: "",
        pdf_file: "", pdf_pages: [], min_seconds: 0, quiz: [] });
      this.touch();
      this.view = "edit";
      this.pickSlide(this.current.slides.length - 1);
    },

    moveSlide(i, by) {
      var s = this.current.slides, j = i + by;
      if (j < 0 || j >= s.length) return;
      var x = s.splice(i, 1)[0];
      s.splice(j, 0, x);
      this.touch();
      if (this.slideIdx === i) this.slideIdx = j;
      else if (this.slideIdx === j) this.slideIdx = i;
    },

    removeSlide(i) {
      var s = this.current.slides[i];
      var what = s.title || this.kindLabel(s.kind) + " slide";
      if (s.id && !window.confirm("Delete " + what + "? Learners' progress on it goes with it once you save.")) return;
      this.current.slides.splice(i, 1);
      this.touch();
      this.pickSlide(Math.min(this.slideIdx, this.current.slides.length - 1));
    },

    addQuestion() {
      this.slide.quiz.push({ _key: key(), id: "", question: "", option_1: "", option_2: "", option_3: "", option_4: "",
        is_correct_1: true, is_correct_2: false, is_correct_3: false, is_correct_4: false, multiple: false, explanation: "" });
      this.touch();
    },

    removeQuestion(i) {
      this.slide.quiz.splice(i, 1);
      this.touch();
    },

    setMultiple(q, on) {
      q.multiple = on;
      if (!on) {
        // One right answer: keep the first ticked.
        var seen = false;
        [1, 2, 3, 4].forEach(function (n) {
          if (q["is_correct_" + n] && !seen) seen = true;
          else q["is_correct_" + n] = false;
        });
      }
      this.touch();
    },

    setCorrect(q, n, on) {
      if (!q.multiple) [1, 2, 3, 4].forEach(function (m) { q["is_correct_" + m] = false; });
      q["is_correct_" + n] = q.multiple ? on : true;
      this.touch();
    },

    // payload is the training as save_training takes it.
    payload(extra) {
      var tr = this.current;
      var data = {
        name: tr.name,
        slides: tr.slides.map(function (s) {
          var out = strip(s);
          out.quiz = s.quiz.map(strip);
          out.min_seconds = parseInt(s.min_seconds, 10) || 0;
          delete out.youtube_id;
          return out;
        }),
      };
      return Object.assign(data, extra || {});
    },

    save(extra) {
      var self = this;
      if (!this.current) return Promise.resolve();
      this.saving = true;
      return apiCall({ method: "trainingstudio.save_training", args: { data: this.payload(extra) } }).then(function (r) {
        self.saving = false;
        self.show(r.message, self.slideIdx);
        self.refreshRow(r.message);
        invigil.show_alert({ message: "Training saved", indicator: "green" });
        return true;
      }, function (e) {
        self.saving = false;
        invigil.msgprint({ title: "Not saved", message: invigil.utils.escape_html(e.message) });
        return false;
      });
    },

    refreshRow(tr) {
      var row = this.trainings.find(function (t) { return t.name === tr.name; });
      var item = { name: tr.name, title: tr.title, short_uuid: tr.short_uuid, status: tr.status, total_slides: tr.total_slides,
        estimated_minutes: tr.estimated_minutes, team: tr.team, archived: tr.archived };
      if (row) Object.assign(row, item);
      else this.trainings.unshift(item);
    },

    setStatus(status) {
      this.save({ status: status });
    },

    openSettings(isNew) {
      var t = isNew ? null : this.current;
      if (isNew && !this.leave()) return;
      this.form = {
        name: t ? t.name : "",
        title: t ? t.title : "",
        description: t ? t.description : "",
        team: t ? (t.team || "") : (this.teams.length && !this.isAdmin ? this.teams[0] : ""),
        estimated_minutes: t ? t.estimated_minutes : 0,
        quiz_gate: t ? t.quiz_gate : "Correct",
        valid_for_days: t ? t.valid_for_days : 0,
        sequential: t ? t.sequential : true,
        enable_certificate: t ? t.enable_certificate : false,
        certificate_template: t ? (t.certificate_template || "") : "",
        self_enroll: t ? !!t.self_enroll : false,
      };
      this.$refs.settings.showModal();
    },

    saveSettings() {
      var self = this, f = this.form;
      var data = { title: f.title, description: f.description, team: f.team, estimated_minutes: f.estimated_minutes || 0,
        quiz_gate: f.quiz_gate, valid_for_days: f.valid_for_days || 0, sequential: f.sequential,
        enable_certificate: f.enable_certificate, certificate_template: f.certificate_template, self_enroll: f.self_enroll };
      if (f.name) {
        // Unsaved slide edits go with the settings.
        this.save(data).then(function (ok) { if (ok) self.$refs.settings.close(); });
        return;
      }
      this.saving = true;
      apiCall({ method: "trainingstudio.save_training", args: { data: data } }).then(function (r) {
        self.saving = false;
        self.$refs.settings.close();
        self.showArchived = false;
        self.refreshRow(r.message);
        self.show(r.message, 0);
      }, function (e) {
        self.saving = false;
        invigil.msgprint({ title: "Not saved", message: invigil.utils.escape_html(e.message) });
      });
    },

    duplicate() {
      var self = this;
      if (this.dirty && !window.confirm("Drop the unsaved changes to this training?")) return;
      apiCall({ method: "trainingstudio.duplicate_training", args: { name: this.current.name } }).then(function (r) {
        self.dirty = false;
        self.refreshRow(r.message);
        self.show(r.message, 0);
        invigil.show_alert({ message: "Training duplicated", indicator: "green" });
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    // --- progress ---

    openProgress() {
      var self = this;
      this.progress = null;
      this.progressQuery = "";
      this.progressStatus = "";
      apiCall({ method: "trainingstudio.get_progress", args: { name: this.current.name } }).then(function (r) {
        self.progress = r.message;
        self.$refs.progress.showModal();
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    progressRows() {
      var q = this.progressQuery.trim().toLowerCase(), st = this.progressStatus;
      return this.progress.learners.filter(function (l) {
        if (q && (l.full_name + " " + l.email).toLowerCase().indexOf(q) < 0) return false;
        if (st === "overdue") return l.overdue;
        return !st || l.status === st;
      });
    },

    fmtDay(iso) {
      return iso ? new Date(iso).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" }) : "";
    },

    // --- assignment ---

    openAssign() {
      var self = this, name = this.current.name;
      this.assign = { batches: [], emails: "", due: "" };
      this.assignments = [];
      this.$refs.assign.showModal();
      apiCall({ method: "studio.get_batches" }).then(function (r) { self.batches = r.message || []; }, function () {});
      this.loadAssignments(name);
    },

    loadAssignments(name) {
      var self = this;
      apiCall({ method: "trainingstudio.get_assignments", args: { name: name } }).then(function (r) {
        self.assignments = r.message || [];
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    doAssign() {
      var self = this, a = this.assign, name = this.current.name;
      var emails = a.emails.split(/[\s,;]+/).map(function (e) { return e.trim(); }).filter(Boolean);
      this.saving = true;
      apiCall({ method: "trainingstudio.assign", args: { name: name, batches: a.batches, emails: emails, due: a.due } }).then(function (r) {
        self.saving = false;
        var res = r.message;
        self.assign = { batches: [], emails: (res.unknown || []).join("\n"), due: a.due };
        self.loadAssignments(name);
        invigil.show_alert({ message: "Assigned " + res.assigned, indicator: "green" });
        if (res.unknown && res.unknown.length) {
          invigil.msgprint({ title: "Not assigned", message: "No account has these emails: " +
            invigil.utils.escape_html(res.unknown.join(", ")) + ". They are left in the box." });
        }
      }, function (e) {
        self.saving = false;
        invigil.msgprint({ title: "Not assigned", message: invigil.utils.escape_html(e.message) });
      });
    },

    unassign(a) {
      var self = this, name = this.current.name;
      apiCall({ method: "trainingstudio.unassign", args: { name: name, id: a.id } }).then(function () {
        self.assignments = self.assignments.filter(function (x) { return x.id !== a.id; });
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    copyLink() {
      var url = location.origin + "/training/" + this.current.short_uuid;
      navigator.clipboard.writeText(url).then(function () {
        invigil.show_alert({ message: "Link copied", indicator: "green" });
      });
    },

    archive(archived) {
      var self = this, name = this.current.name;
      invigil.records.archive("studio", "training", name, archived).then(function (done) {
        if (!done) return;
        var row = self.trainings.find(function (t) { return t.name === name; });
        if (row) row.archived = archived;
        self.dirty = false;
        self.leave();
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    remove() {
      var self = this, name = this.current.name;
      invigil.records.remove("studio", "training", name).then(function (done) {
        if (!done) return;
        self.dirty = false;
        self.leave();
        self.load();
      }, function (e) {
        invigil.msgprint({ title: "Error", message: invigil.utils.escape_html(e.message) });
      });
    },

    uploadPDF(ev) {
      var file = ev.target.files && ev.target.files[0];
      ev.target.value = "";
      if (!file) return;
      var self = this, slide = this.slide;
      var body = new FormData();
      body.append("file", file);
      this.uploading = true;
      fetch("/api/trainingstudio/upload_pdf", {
        method: "POST", credentials: "same-origin", body: body,
        headers: { Accept: "application/json", "X-CSRF-Token": invigil.csrf_token },
      }).then(function (res) {
        return res.json().then(function (d) {
          if (!res.ok) throw new Error((d && d.message) || "The PDF could not be read");
          return d.message;
        });
      }).then(function (m) {
        self.uploading = false;
        slide.pdf_file = m.pdf_file;
        slide.pdf_pages = m.pages;
        self.touch();
      }, function (e) {
        self.uploading = false;
        invigil.msgprint({ title: "Not uploaded", message: invigil.utils.escape_html(e.message) });
      });
    },
  };
}

window.trainingStudioApp = trainingStudioApp;
