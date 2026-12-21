// The studio overview's charts (templates/pages/studio_overview.html). The
// numbers come from the analysis package as window.overviewData; this
// draws them as small SVG charts and feeds the lists. Every label put into
// an SVG string is escaped.
(function (window) {
  "use strict";

  var W = 360; // chart width in SVG units, about a card's width in pixels

  function esc(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }

  function fmt(n) {
    return Number(n || 0).toLocaleString("en-IN");
  }

  // niceMax rounds a chart's top up to three round steps (1, 2, 2.5 or 5
  // times a power of ten), so the grid lines fall on round numbers.
  function niceMax(v) {
    var step = Math.max(1, v / 3), p = Math.pow(10, Math.floor(Math.log10(step)));
    var m = [1, 2, 2.5, 5, 10].find(function (f) { return f * p >= step && (p >= 10 || f !== 2.5); });
    return 3 * m * p;
  }

  // grid draws three horizontal lines with their values on the left.
  function grid(max, w, h, pad) {
    var s = "";
    for (var i = 0; i <= 3; i++) {
      var y = pad + (h - pad * 2) * (1 - i / 3);
      s += '<line class="grid" x1="30" x2="' + w + '" y1="' + y + '" y2="' + y + '"/>';
      s += '<text x="24" y="' + (y + 4) + '" text-anchor="end">' + fmt(Math.round((max * i) / 3)) + "</text>";
    }
    return s;
  }

  function svg(w, h, label, body) {
    return '<svg class="chart" viewBox="0 0 ' + w + " " + h + '" role="img" aria-label="' + esc(label) + '">' + body + "</svg>";
  }

  // bars draws vertical bars: each item is {label, parts: [[value, class, name]], title}.
  function bars(items, w, h, label) {
    var pad = 12;
    var total = function (it) {
      return it.parts.reduce(function (a, p) { return a + p[0]; }, 0);
    };
    var max = niceMax(Math.max.apply(null, items.map(total).concat([1])));
    var cw = (w - 34) / items.length;
    var y = function (v) { return pad + (h - pad * 2) * (1 - v / max); };
    var s = grid(max, w, h, pad);
    items.forEach(function (it, i) {
      var x = 34 + i * cw + cw * 0.15, bw = cw * 0.7, acc = 0;
      s += '<g class="bar-slot"><title>' + esc(it.title) + "</title>";
      // An invisible full-height target, so a short bar is easy to hover.
      s += '<rect class="hit" x="' + (34 + i * cw) + '" y="0" width="' + cw + '" height="' + h + '"/>';
      it.parts.forEach(function (p) {
        if (!p[0]) return;
        s += '<rect class="' + p[1] + '" x="' + x + '" y="' + y(acc + p[0]) + '" width="' + bw + '" height="' + (y(acc) - y(acc + p[0])) + '" rx="2"/>';
        acc += p[0];
      });
      if (it.label) s += '<text x="' + (x + bw / 2) + '" y="' + (h + 12) + '" text-anchor="middle">' + esc(it.label) + "</text>";
      s += "</g>";
    });
    return svg(w, h + 16, label, s);
  }

  // hbars draws labelled horizontal bars of [label, value] rows.
  function hbars(rows, cls, label) {
    var rowH = 24, lw = 130;
    var max = Math.max.apply(null, rows.map(function (r) { return r[1]; }).concat([1]));
    var s = "";
    rows.forEach(function (r, i) {
      var w = ((W - lw - 50) * r[1]) / max, y = i * rowH;
      s += '<text class="label" x="' + (lw - 8) + '" y="' + (y + rowH / 2 + 4) + '" text-anchor="end">' + esc(r[0]) + "</text>";
      s += '<rect class="' + cls + '" x="' + lw + '" y="' + (y + 6) + '" width="' + Math.max(2, w) + '" height="' + (rowH - 12) + '" rx="4"/>';
      s += '<text class="val" x="' + (lw + Math.max(2, w) + 6) + '" y="' + (y + rowH / 2 + 4) + '">' + fmt(r[1]) + "</text>";
    });
    return svg(W, Math.max(rowH, rows.length * rowH), label, s);
  }

  // lines draws one or more series of equal length over a grid.
  function lines(series, labels, h, label) {
    var pad = 10, n = labels.length;
    var all = [].concat.apply([1], series.map(function (s) { return s.data; }));
    var max = niceMax(Math.max.apply(null, all));
    var x = function (i) { return 34 + (i * (W - 40)) / Math.max(1, n - 1); };
    var y = function (v) { return pad + (h - pad * 2) * (1 - v / max); };
    var s = grid(max, W, h, pad);
    series.forEach(function (se) {
      var pts = se.data.map(function (v, i) { return x(i) + "," + y(v); }).join(" ");
      if (se.fill) s += '<polygon class="' + se.cls + ' area" points="' + x(0) + "," + y(0) + " " + pts + " " + x(n - 1) + "," + y(0) + '"/>';
      s += '<polyline class="' + se.cls + ' line" points="' + pts + '"/>';
    });
    labels.forEach(function (l, i) {
      if (l) s += '<text x="' + x(i) + '" y="' + (h + 12) + '" text-anchor="middle">' + esc(l) + "</text>";
    });
    return { svg: svg(W, h + 16, label, s), x: x, y: y, max: max };
  }

  var DAY = ["Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"];
  var ALERTS = {
    tabchange: "Tab switched",
    monitorchange: "Monitor changed",
    nowebcam: "Camera off",
    nowebcamtimeout: "Camera off too long",
    noface: "Face not seen",
    nofacetimeout: "Face away too long",
    fullscreenexit: "Left fullscreen",
    screencapturelost: "Screen share lost",
    noscreencapturetimeout: "No screen share too long",
    other: "Other",
  };
  var CHART_TITLES = {
    "24h": "Attempts started, by hour",
    "7d": "Attempts started, by day",
    "30d": "Attempts started, by day",
    all: "Attempts started, by month (last 12 months)",
  };

  function days(seconds) {
    var h = seconds / 3600;
    if (h < 1) return Math.max(1, Math.round(seconds / 60)) + " min";
    if (h < 48) return (Math.round(h * 10) / 10) + " hours";
    return (Math.round((h / 24) * 10) / 10) + " days";
  }

  function since(iso, now) {
    if (!iso) return "";
    return days((new Date(now) - new Date(iso)) / 1000);
  }

  document.addEventListener("alpine:init", function () {
    window.Alpine.data("studioOverview", function () {
      var d = window.overviewData || {};
      return {
        period: "7d",
        exam: "",
        d: d,
        fmt: fmt,

        act: function () {
          return (d.activity || []).find(function (a) { return a.key === this.period; }, this) || { bars: [], max: 0, top: [] };
        },
        passRate: function () {
          var a = this.act(), n = (a.passed || 0) + (a.failed || 0);
          return n ? Math.round((a.passed * 100) / n) : -1;
        },
        evaluated: function () {
          var a = this.act();
          return (a.passed || 0) + (a.failed || 0);
        },
        chartTitle: function () {
          return CHART_TITLES[this.period];
        },

        // ---- every role: attempts by outcome ----
        outcomeSvg: function () {
          var items = (this.act().bars || []).map(function (b) {
            return {
              label: b.l,
              title: b.v + " started: " + b.passed + " passed, " + b.failed + " failed, " + b.awaiting + " awaiting evaluation, " +
                b.terminated + " terminated, " + b.other + " in progress or without a result",
              parts: [[b.passed, "c-pass"], [b.failed, "c-fail"], [b.awaiting, "c-wait"], [b.terminated, "c-term"], [b.other, "c-other"]],
            };
          });
          return bars(items, 720, 130, this.chartTitle());
        },

        // ---- authoring ----
        top: function () {
          return this.act().top || [];
        },
        topWidth: function (e) {
          var first = this.top()[0];
          return first ? (e.candidates * 100) / first.candidates : 0;
        },
        rate: function (e) {
          var n = e.passed + e.failed;
          return n ? Math.round((e.passed * 100) / n) + "%" : "–";
        },
        examHref: function (e) {
          return "/exam-analytics?exam=" + encodeURIComponent(e.id);
        },
        scoreExam: function () {
          var top = this.top(), self = this;
          return top.find(function (e) { return e.id === self.exam; }) || top[0];
        },
        scored: function () {
          var e = this.scoreExam();
          return e ? e.bins.reduce(function (a, b) { return a + b; }, 0) : 0;
        },
        histSvg: function () {
          var e = this.scoreExam();
          if (!e) return "";
          var h = 110, pad = 12, cw = (W - 34) / 10;
          var max = niceMax(Math.max.apply(null, e.bins.concat([1])));
          var y = function (v) { return pad + (h - pad * 2) * (1 - v / max); };
          var s = grid(max, W, h, pad);
          e.bins.forEach(function (v, i) {
            var x = 34 + i * cw + 1, pass = i * 10 >= e.pass_mark;
            s += '<g class="bar-slot"><title>' + i * 10 + "–" + (i * 10 + 10) + "%: " + v + "</title>";
            if (v) s += '<rect class="' + (pass ? "c-pass" : "c-fail") + '" x="' + x + '" y="' + y(v) + '" width="' + (cw - 2) + '" height="' + (y(0) - y(v)) + '" rx="3"/>';
            s += '<text x="' + (x + cw / 2) + '" y="' + (h + 12) + '" text-anchor="middle">' + i * 10 + "</text></g>";
          });
          var px = 34 + (e.pass_mark / 10) * cw;
          s += '<line class="mark" x1="' + px + '" x2="' + px + '" y1="' + (pad - 6) + '" y2="' + y(0) + '"/>';
          s += '<text class="val" x="' + (px + 4) + '" y="' + pad + '">Pass ' + esc(Math.round(e.pass_mark)) + "%</text>";
          return svg(W, h + 16, "Score distribution of " + e.title, s);
        },
        funnelSvg: function () {
          var f = this.act().funnel;
          if (!f || !f.registered) return "";
          var steps = [["Registered", f.registered], ["Started", f.started], ["Submitted", f.submitted], ["Passed", f.passed]];
          var w = W, rowH = 32, s = "";
          steps.forEach(function (st, i) {
            var bw = Math.max(70, ((w - 10) * st[1]) / steps[0][1]), x = (w - bw) / 2, y = i * rowH;
            s += '<rect class="c-primary step' + i + '" x="' + x + '" y="' + (y + 4) + '" width="' + bw + '" height="' + (rowH - 12) + '" rx="6"/>';
            s += '<text class="on-bar" x="' + w / 2 + '" y="' + (y + rowH / 2 + 2) + '" text-anchor="middle">' + st[0] + " · " + fmt(st[1]) + "</text>";
            if (i) {
              var prev = steps[i - 1][1];
              s += '<text x="' + w + '" y="' + (y + 2) + '" text-anchor="end" class="small">' + (prev ? Math.round((st[1] * 100) / prev) : 0) + "% of previous</text>";
            }
          });
          return svg(w, steps.length * rowH, "Drop-off from registration to pass", s);
        },
        aheadTotal: function () {
          return (d.ahead || []).reduce(function (a, x) { return a + x.candidates; }, 0);
        },
        aheadSvg: function () {
          var items = (d.ahead || []).map(function (x, i) {
            var day = new Date(x.day);
            return {
              label: i % 3 === 0 ? DAY[day.getUTCDay()] + " " + day.getUTCDate() : "",
              title: day.toUTCString().slice(0, 11) + ": " + x.candidates + " candidates in " + x.schedules + " schedule" + (x.schedules === 1 ? "" : "s"),
              parts: [[x.candidates, "c-primary"]],
            };
          });
          return bars(items, W, 110, "Candidates scheduled for the next 14 days");
        },
        backlog: function () {
          return d.backlog || { waiting: 0, trend: [] };
        },
        oldest: function () {
          return since(this.backlog().oldest, d.now);
        },
        backlogSvg: function () {
          var t = this.backlog().trend || [];
          if (!t.length) return "";
          var labels = t.map(function (_, i) { return i === 0 ? t.length - 1 + " days ago" : i === t.length - 1 ? "now" : ""; });
          return lines([{ data: t, cls: "c-wait", fill: true }], labels, 50, "Papers waiting for evaluation, last 14 days").svg;
        },

        // ---- admin ----
        loadSvg: function () {
          var load = d.load || [];
          if (!load.length) return "";
          var labels = load.map(function (_, h) { return h % 6 === 0 || h === 23 ? String(h).padStart(2, "0") + ":00" : ""; });
          var ch = lines([{ data: load, cls: "c-primary", fill: true }], labels, 110, "Most candidates in an exam at once, by hour of day");
          var peak = load.indexOf(Math.max.apply(null, load));
          var s = ch.svg;
          if (load[peak]) {
            var mark = '<circle class="c-primary" cx="' + ch.x(peak) + '" cy="' + ch.y(load[peak]) + '" r="4"/>' +
              '<text class="val" x="' + ch.x(peak) + '" y="' + (ch.y(load[peak]) - 9) + '" text-anchor="middle">Peak ' + load[peak] + " at " + String(peak).padStart(2, "0") + ":00</text>";
            s = s.replace("</svg>", mark + "</svg>");
          }
          return s;
        },
        groupsSvg: function () {
          var g = this.act().groups || [];
          if (!g.length) return "";
          return hbars(g.map(function (x) {
            return [x.kind === "partner" ? x.label + " (partner)" : x.kind === "team" ? x.label : "No team", x.n];
          }), "c-primary", "Attempts by partner and team");
        },

        // ---- proctor ----
        proctor: function () {
          return d.proctor || { alerts: [], noisy: [] };
        },
        alertsSvg: function () {
          var a = this.proctor().alerts;
          if (!a.length) return "";
          return hbars(a.map(function (x) { return [ALERTS[x.label] || x.label, x.n]; }), "c-fail", "Warnings by type");
        },
        noisyWidth: function (s) {
          var first = this.proctor().noisy[0];
          return first ? (s.alerts * 100) / first.alerts : 0;
        },
        sessionName: function (s) {
          var t = new Date(s.start);
          return s.title + " — " + t.toLocaleDateString("en-IN", { day: "numeric", month: "short" }) + ", " +
            t.toLocaleTimeString("en-IN", { hour: "2-digit", minute: "2-digit", hour12: false });
        },
        perCandidate: function (s) {
          return s.candidates ? (s.alerts / s.candidates).toFixed(1) : "–";
        },

        // ---- evaluator ----
        evals: function () {
          return d.eval || { queue: [], throughput: [] };
        },
        waiting: function (q) {
          return q.fresh + q.mid + q.old;
        },
        turnaround: function () {
          var e = this.evals();
          return e.marked ? days(e.median) : "–";
        },
        turnaroundDelta: function () {
          var e = this.evals();
          if (!e.marked || !e.prev_marked) return null;
          var diff = e.median - e.prev_median;
          return { better: diff <= 0, text: (diff <= 0 ? "▼ " : "▲ ") + days(Math.abs(diff)) };
        },
        throughputSvg: function () {
          var t = this.evals().throughput || [];
          if (!t.length) return "";
          var labels = t.map(function (x, i) {
            var day = new Date(x.day);
            return i % 3 === 0 || i === t.length - 1 ? day.getUTCDate() + "/" + (day.getUTCMonth() + 1) : "";
          });
          return lines([
            { data: t.map(function (x) { return x.arrived; }), cls: "c-wait" },
            { data: t.map(function (x) { return x.done; }), cls: "c-primary" },
          ], labels, 100, "Papers marked and papers arrived, last 14 days").svg;
        },
      };
    });
  });
})(window);
