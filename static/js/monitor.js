// The live monitor: /monitor lists the exams running now, /monitor/<schedule>
// follows one. Both refresh themselves while the page is on screen.

var MONITOR_LIST_EVERY = 30000;
var MONITOR_SCHEDULE_EVERY = 15000;

// The kinds of warning, as the exam page raises them.
var WARNING_LABELS = {
  tabchange: "Tab changes",
  monitorchange: "Monitor changes",
  fullscreenexit: "Left full screen",
  noface: "No face",
  nofacetimeout: "No face, timed out",
  nowebcam: "No webcam",
  nowebcamtimeout: "No webcam, timed out",
  other: "Other",
};

// <div x-data="monitorList()">: the list is drawn by the server; it is
// drawn again every 30 seconds while the page is on screen.
function monitorList() {
  return {
    init() {
      setInterval(function () {
        if (!document.hidden) location.reload();
      }, MONITOR_LIST_EVERY);
    },
  };
}

// <div x-data="monitorSchedule()">: one schedule, from window.monitorData,
// refreshed through monitor.get_schedule while it runs.
function monitorSchedule() {
  return {
    m: window.monitorData,
    proctoring: false,
    loading: false,
    filter: "all",
    search: "",
    // skew is the server's clock less this browser's, so the countdown
    // follows the server.
    skew: 0,
    tick: Date.now(),
    updated: Date.now(),

    init() {
      this.proctoring = this.$el.dataset.proctoring === "true";
      this.took(this.m);
      var self = this;
      setInterval(function () {
        self.tick = Date.now();
      }, 1000);
      setInterval(function () {
        if (!document.hidden && self.live()) self.refresh();
      }, MONITOR_SCHEDULE_EVERY);
    },

    took(m) {
      this.m = m;
      this.skew = new Date(m.now).getTime() - Date.now();
      this.updated = Date.now();
    },

    refresh() {
      if (this.loading) return;
      this.loading = true;
      var self = this;
      invigil.call({
        method: "monitor.get_schedule",
        args: { schedule: this.m.schedule.name },
        callback: function (r) {
          if (r.message) self.took(r.message);
        },
        always: function () {
          self.loading = false;
        },
      });
    },

    live() {
      return this.m.schedule.status === "Ongoing";
    },

    serverNow() {
      return this.tick + this.skew;
    },

    // countdown is the time left until the schedule closes.
    countdown() {
      var left = Math.max(0, Math.floor((new Date(this.m.ends_at).getTime() - this.serverNow()) / 1000));
      return "Ends in " + this.span(left);
    },

    updatedText() {
      var ago = Math.max(0, Math.round((this.tick - this.updated) / 1000));
      return ago < 5 ? "Updated just now" : "Updated " + this.span(ago) + " ago";
    },

    // span writes seconds as "1h 04m", "12m 05s" or "40s".
    span(s) {
      var h = Math.floor(s / 3600);
      var m = Math.floor((s % 3600) / 60);
      var sec = s % 60;
      var two = function (n) {
        return (n < 10 ? "0" : "") + n;
      };
      if (h > 0) return h + "h " + two(m) + "m";
      if (m > 0) return m + "m " + two(sec) + "s";
      return sec + "s";
    },

    secs(s) {
      return this.span(Math.round(s || 0));
    },

    time(iso) {
      if (!iso) return "";
      var d = new Date(iso);
      var today = new Date(this.serverNow()).toDateString() === d.toDateString();
      return today
        ? d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" })
        : d.toLocaleString([], { day: "numeric", month: "short", hour: "2-digit", minute: "2-digit" });
    },

    // share is a count as a percentage of those registered.
    share(n) {
      return this.m.counts.registered ? ((n * 100) / this.m.counts.registered).toFixed(1) : 0;
    },

    histHeight(n) {
      var most = Math.max.apply(null, this.m.results.distribution);
      return most ? Math.max(4, (n * 100) / most) : 0;
    },

    warningKinds() {
      var by = (this.m.proctoring && this.m.proctoring.warnings_by_type) || {};
      var most = 0;
      var out = [];
      Object.keys(by).forEach(function (k) {
        if (by[k] > 0) {
          out.push({ kind: k, label: WARNING_LABELS[k] || k, count: by[k] });
          most = Math.max(most, by[k]);
        }
      });
      out.sort(function (a, b) {
        return b.count - a.count;
      });
      out.forEach(function (w) {
        w.pct = (w.count * 100) / most;
      });
      return out;
    },

    // flagged: sitting with a warning or low attention.
    flagged(cd) {
      return this.proctoring && cd.status === "Started" && ((cd.warnings || 0) > 0 || (cd.attention != null && cd.attention < 60));
    },

    filters() {
      var self = this;
      var list = [
        { key: "all", label: "All", test: function () { return true; } },
        { key: "sitting", label: "Sitting", test: function (cd) { return cd.status === "Started"; } },
      ];
      if (this.proctoring) list.push({ key: "flagged", label: "Flagged", test: function (cd) { return self.flagged(cd); } });
      list.push(
        { key: "finished", label: "Finished", test: function (cd) { return cd.status === "Submitted" || cd.status === "Terminated"; } },
        { key: "waiting", label: "Not started", test: function (cd) { return cd.status === "Registered"; } }
      );
      list.forEach(function (f) {
        f.count = self.m.candidates.filter(f.test).length;
      });
      return list;
    },

    shown() {
      var self = this;
      var f = this.filters().find(function (x) { return x.key === self.filter; }) || this.filters()[0];
      var q = this.search.trim().toLowerCase();
      return this.m.candidates.filter(function (cd) {
        if (!f.test(cd)) return false;
        return !q || (cd.candidate_name || "").toLowerCase().indexOf(q) >= 0 || (cd.candidate || "").toLowerCase().indexOf(q) >= 0;
      });
    },

    // timeCell: time left for those sitting, when the others finished.
    timeCell(cd) {
      if (cd.status === "Started" && cd.ends_at) {
        var left = Math.max(0, Math.floor((new Date(cd.ends_at).getTime() - this.serverNow()) / 1000));
        return this.span(left) + " left";
      }
      if (cd.submitted_at) return (cd.status === "Terminated" ? "Ended " : "Submitted ") + this.time(cd.submitted_at);
      if (cd.started_at) return "Started " + this.time(cd.started_at);
      return "";
    },
  };
}
