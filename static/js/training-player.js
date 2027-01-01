// The training player. The server decides when a slide is done; this page
// tells it what the learner does: a beat every few seconds while the slide
// is in view, the PDF pages that come into view, the video's end (from the
// YouTube player's messages, or the learner's word when the player says
// nothing), the acknowledgement and the quiz answers.
function trainingPlayer() {
  var BEAT_MS = 5000;
  var KINDS = { Text: "Text", YouTube: "Video", PDF: "PDF", Acknowledge: "Acknowledge" };
  var data = JSON.parse(document.getElementById("trainingData").textContent);

  return {
    t: data,
    idx: data.current || 0,
    busy: false,
    picks: {},
    ackPreview: false,
    now: Date.now(),
    beatAt: Date.now(),
    zeroSent: false,
    playerHeard: false,
    videoAt: 0,
    observer: null,
    pending: {},
    flushTimer: 0,

    init() {
      var self = this;
      if (this.idx >= this.t.total || this.locked(this.idx)) this.idx = this.firstOpen();
      this.$watch("idx", function () { self.enter(); });
      this.enter();
      setInterval(function () { self.tick(); }, 1000);
      setInterval(function () { self.beatIfNeeded(); }, BEAT_MS);
      window.addEventListener("message", function (e) { self.onMessage(e); });
      document.addEventListener("visibilitychange", function () {
        if (document.visibilityState === "visible") self.beat();
      });
    },

    get slide() { return this.t.slides[this.idx] || null; },
    get pct() { return this.t.total ? Math.round((this.t.done / this.t.total) * 100) : 0; },
    get overdue() {
      return !!this.t.due_at && new Date(this.t.due_at).getTime() < this.now && this.t.status !== "Completed";
    },

    kindLabel(k) { return KINDS[k] || k; },

    fmtDate(iso) {
      return new Date(iso).toLocaleDateString(undefined, { day: "numeric", month: "short", year: "numeric" });
    },

    firstOpen() {
      for (var i = 0; i < this.t.total; i++) {
        if (!this.t.slides[i].progress.completed) return i;
      }
      return 0;
    },

    // locked: in a training taken in order, a slide opens once every slide
    // before it is done.
    locked(i) {
      if (this.t.preview || !this.t.sequential || this.t.status === "Completed") return false;
      for (var j = 0; j < i; j++) {
        if (!this.t.slides[j].progress.completed) return true;
      }
      return false;
    },

    canNext() {
      var s = this.slide;
      return !!s && (this.t.preview || !this.t.sequential || this.t.status === "Completed" || s.progress.completed);
    },

    go(i) {
      if (i < 0 || i >= this.t.total || this.locked(i)) return;
      this.idx = i;
      window.scrollTo({ top: 0, behavior: "smooth" });
    },

    key(e) {
      var tag = (e.target.tagName || "").toLowerCase();
      if (tag === "input" || tag === "textarea" || tag === "select" || e.altKey || e.ctrlKey || e.metaKey) return;
      if (e.key === "ArrowRight" && this.canNext()) this.go(this.idx + 1);
      if (e.key === "ArrowLeft") this.go(this.idx - 1);
    },

    // enter starts a slide: a beat (which also marks where the learner is),
    // and the watchers its kind needs.
    enter() {
      var self = this;
      this.zeroSent = false;
      this.playerHeard = false;
      // The fallback's clock starts with the slide, not the player's load:
      // a blocked player may never load.
      this.videoAt = this.slide && this.slide.kind === "YouTube" ? Date.now() : 0;
      if (this.observer) this.observer.disconnect();
      this.observer = null;
      this.pending = {};
      this.beat();
      this.$nextTick(function () { self.watchPages(); });
    },

    tick() {
      this.now = Date.now();
      var s = this.slide;
      if (!s || this.t.preview || s.progress.completed || this.zeroSent) return;
      if (s.min_seconds > 0 && this.secondsLeft() === 0) {
        this.zeroSent = true;
        this.beat();
      }
    },

    secondsLeft() {
      var s = this.slide;
      if (!s || s.progress.completed) return 0;
      var since = Math.floor((this.now - this.beatAt) / 1000);
      return Math.max(0, s.min_seconds - s.progress.seconds - Math.min(since, 15));
    },

    beatIfNeeded() {
      var s = this.slide;
      if (s && !s.progress.completed && document.visibilityState === "visible") this.beat();
    },

    beat() {
      if (this.t.preview || !this.slide || document.visibilityState !== "visible") return;
      this.record({ slide: this.slide.id, kind: "beat" });
    },

    record(ev) {
      var self = this, at = this.idx;
      return invigil.call({ method: "training.record", args: { uuid: this.t.short_uuid, event: ev }, silent: true }).then(function (r) {
        self.apply(r.message, at, ev);
        return r.message;
      }, function (e) {
        var msg = (e.responseJSON && e.responseJSON.message) || e.message || "Request failed";
        invigil.msgprint({ title: "Not saved", message: invigil.utils.escape_html(msg) });
        throw e;
      });
    },

    // apply takes the slide and the training's standing from the server.
    apply(res, at, ev) {
      var s = this.t.slides[at];
      if (!s || s.id !== res.slide.id) return;
      if (this.t.preview) {
        res.slide.quiz.forEach(function (q, i) { if (q.answered) s.quiz[i] = q; });
        return;
      }
      var was = this.t.status;
      this.t.slides[at] = res.slide;
      if (ev.kind === "beat") this.beatAt = Date.now();
      this.t.done = res.done;
      this.t.status = res.status;
      if (res.completed_at) this.t.completed_at = res.completed_at;
      if (res.certificate) this.t.certificate = res.certificate;
      if (was !== "Completed" && res.status === "Completed") {
        invigil.show_alert({ message: "Training completed", indicator: "green" });
      }
    },

    // needs says what the slide still asks before the learner moves on.
    needs() {
      var s = this.slide;
      if (!s || this.t.preview) return "";
      if (s.progress.completed) return this.idx < this.t.total - 1 ? "" : this.t.status === "Completed" ? "All done" : "";
      var left = this.secondsLeft();
      if (left > 0) return "Stay on this slide " + left + " s more";
      if (s.kind === "PDF" && s.progress.pages_seen.length < s.pages) {
        return "See every page (" + s.progress.pages_seen.length + " of " + s.pages + ")";
      }
      if (s.kind === "YouTube" && !s.progress.video_done) return "Play the video to the end";
      if (s.kind === "Acknowledge" && !s.progress.acknowledged) return "Tick the statement";
      var gate = this.t.quiz_gate;
      var open = s.quiz.filter(function (q) { return !q.answered || (gate === "Correct" && !q.correct); }).length;
      if (open) return (gate === "Correct" ? "Answer correctly: " : "Answer: ") + open + (open === 1 ? " question" : " questions");
      return "";
    },

    // --- PDF pages ---

    pageURL(s, n) {
      return "/training/" + encodeURIComponent(this.t.short_uuid) + "/page/" + encodeURIComponent(s.id) + "/" + n;
    },

    // watchPages records the pages of a PDF slide as they come into view.
    // The pages are drawn a moment after the slide opens, and a page is
    // watched only once its image has loaded: before, it has no height,
    // and every page would seem in view at once.
    watchPages() {
      var s = this.slide, self = this, tries = 0;
      if (!s || s.kind !== "PDF" || this.t.preview || s.progress.completed || !("IntersectionObserver" in window)) return;
      var obs = new IntersectionObserver(function (entries) {
        entries.forEach(function (en) {
          if (!en.isIntersecting) return;
          var n = parseInt(en.target.dataset.page, 10);
          if (self.slide && self.slide.progress.pages_seen.indexOf(n) < 0) self.pending[n] = true;
        });
        clearTimeout(self.flushTimer);
        self.flushTimer = setTimeout(function () { self.flushPages(); }, 600);
      }, { threshold: 0.5 });
      this.observer = obs;
      var attach = function () {
        if (self.observer !== obs) return; // the slide changed meanwhile
        var pages = document.querySelectorAll(".tp-page");
        if (pages.length < s.pages) {
          if (tries++ < 50) setTimeout(attach, 100);
          return;
        }
        pages.forEach(function (el) {
          var img = el.querySelector("img");
          if (img.complete && img.naturalWidth) obs.observe(el);
          else img.addEventListener("load", function () { if (self.observer === obs) obs.observe(el); }, { once: true });
        });
      };
      attach();
    },

    flushPages() {
      var pages = Object.keys(this.pending).map(Number);
      this.pending = {};
      if (pages.length && this.slide) this.record({ slide: this.slide.id, kind: "pages", pages: pages });
    },

    // --- video ---

    videoSrc(s) {
      return "https://www.youtube-nocookie.com/embed/" + encodeURIComponent(s.youtube_id) +
        "?enablejsapi=1&rel=0&origin=" + encodeURIComponent(location.origin);
    },

    // listen asks the player to send its state: YouTube's embed answers a
    // "listening" message with its events.
    listen(frame) {
      var self = this, tries = 0;
      var ask = function () {
        if (self.playerHeard || tries++ > 10 || !frame.contentWindow) return;
        frame.contentWindow.postMessage(JSON.stringify({ event: "listening", id: 1, channel: "widget" }), "*");
        setTimeout(ask, 1000);
      };
      ask();
    },

    onMessage(e) {
      if (!/^https:\/\/www\.youtube(-nocookie)?\.com$/.test(e.origin)) return;
      var d;
      try { d = typeof e.data === "string" ? JSON.parse(e.data) : e.data; } catch (err) { return; }
      if (!d || !d.event) return;
      this.playerHeard = true;
      var ended = (d.event === "onStateChange" && d.info === 0) ||
        (d.event === "infoDelivery" && d.info && d.info.playerState === 0);
      if (ended) this.videoEnded(false);
    },

    // needsSelfSay: the player has said nothing for a while (a blocker may
    // stop it), so the learner may say they watched.
    needsSelfSay() {
      var s = this.slide;
      return !!s && !this.t.preview && s.kind === "YouTube" && !s.progress.video_done && !this.playerHeard &&
        this.videoAt > 0 && this.now - this.videoAt > 15000;
    },

    videoEnded(selfSaid) {
      var s = this.slide;
      if (!s || this.t.preview || s.kind !== "YouTube" || s.progress.video_done) return;
      s.progress.video_done = true;
      this.record({ slide: s.id, kind: "video", self_said: !!selfSaid });
    },

    // --- acknowledge ---

    acknowledge(e) {
      if (!e.target.checked) return;
      if (this.t.preview) { this.ackPreview = true; return; }
      this.record({ slide: this.slide.id, kind: "ack" });
    },

    // --- quiz ---

    picked(q) {
      if (this.picks[q.id]) return this.picks[q.id];
      return q.answered ? q.answer : [];
    },

    pick(q, n, on) {
      var cur = this.picked(q).slice();
      if (!q.multiple) cur = on ? [n] : [];
      else if (on && cur.indexOf(n) < 0) cur.push(n);
      else if (!on) cur = cur.filter(function (x) { return x !== n; });
      this.picks[q.id] = cur;
    },

    // closed: the question takes no more answers.
    closed(q) {
      if (!q.answered) return false;
      if (this.t.preview) return q.correct;
      return q.correct || this.t.quiz_gate !== "Correct";
    },

    answer(q) {
      var self = this;
      this.busy = true;
      this.record({ slide: this.slide.id, kind: "answer", quiz: q.id, answer: this.picked(q) }).then(function () {
        self.busy = false;
        delete self.picks[q.id];
      }, function () { self.busy = false; });
    },
  };
}

window.trainingPlayer = trainingPlayer;
