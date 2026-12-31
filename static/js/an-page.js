// The analysis page (/analyse, templates/pages/analyse.html). The server
// decides which cards there are (core.Analyse); this draws each by its kind
// and loads another level when the picker changes. Every text put into the
// page's HTML goes through esc.
(function (window) {
  "use strict";

  var C = window.Charts, esc = C.esc, fmt = C.fmt, clip = C.clip;

  var ALERTS = {
    tabchange: "Tab switched",
    monitorchange: "Monitor changed",
    nowebcam: "Camera off",
    nowebcamtimeout: "Camera off too long",
    noface: "Face not seen",
    nofacetimeout: "Face away too long",
    fullscreenexit: "Left full screen",
    screencapturelost: "Screen share lost",
    noscreencapturetimeout: "No screen share too long",
    other: "Other",
  };
  var PERIODS = { "24h": "the last 24 hours", "7d": "the last 7 days", "30d": "the last 30 days", all: "all time" };
  var UNITS = { "24h": "by hour (UTC)", "7d": "by day (UTC)", "30d": "by day (UTC)", all: "by month (UTC), last 12 months" };
  var DAY = ["Su", "Mo", "Tu", "We", "Th", "Fr", "Sa"];

  // ---- small helpers ----

  function rate(n, of) {
    return of ? Math.round((n * 100) / of) + "%" : "–";
  }
  function pct1(v) {
    return v == null ? "–" : Math.round(v * 10) / 10 + "%";
  }
  function num(v, places) {
    var p = Math.pow(10, places || 1);
    return fmt(Math.round(v * p) / p);
  }
  function minutes(m) {
    return m ? num(m) + " min" : "–";
  }
  function seconds(s) {
    if (!s) return "0 min";
    if (s < 60) return Math.round(s) + " s";
    if (s < 3600) return Math.round(s / 60) + " min";
    return num(s / 3600) + " h";
  }
  function when(iso) {
    if (!iso) return "–";
    var t = new Date(iso);
    return t.toLocaleDateString("en-IN", { day: "numeric", month: "short" }) + ", " +
      t.toLocaleTimeString("en-IN", { hour: "2-digit", minute: "2-digit", hour12: false });
  }
  function clock(t) {
    return t.toLocaleTimeString("en-IN", { hour: "2-digit", minute: "2-digit", hour12: false });
  }
  function none(text) {
    return '<p class="an-none">' + esc(text) + "</p>";
  }
  function legend(items) {
    return '<ul class="legend">' + items.map(function (i) {
      return '<li><i class="' + i[0] + '"></i>' + esc(i[1]) + "</li>";
    }).join("") + "</ul>";
  }
  function foot(text) {
    return '<p class="foot">' + esc(text) + "</p>";
  }
  function tiles(list) {
    return '<div class="an-tiles">' + list.map(function (t) {
      return '<div class="an-tile' + (t[2] ? " " + t[2] : "") + '"><strong class="num">' + esc(t[0]) + "</strong><small>" + esc(t[1]) + "</small></div>";
    }).join("") + "</div>";
  }
  function pill(text, tone) {
    return '<span class="pill ' + (tone || "muted") + '">' + esc(text) + "</span>";
  }
  function outcome(r) {
    if (r.status === "Submitted") {
      if (r.evaluation === "Pending") return pill("Awaiting marks", "sun");
      if (r.result === "Passed") return pill("Passed", "mint");
      if (r.result === "Failed") return pill("Failed", "coral");
      return pill("Submitted");
    }
    if (r.status === "Terminated") return pill("Terminated", "coral");
    if (r.status === "Started") return pill("Sitting", "lav");
    if (r.status === "Not Attempted") return pill("Absent");
    return pill("Not started");
  }
  function ordinal(n) {
    var s = ["th", "st", "nd", "rd"], v = n % 100;
    return n + (s[(v - 20) % 10] || s[v] || s[0]);
  }
  function alertLabel(k) {
    return ALERTS[k] || k;
  }

  // table draws rows under cols [{key, label, num, sort, cell(row)}].
  // pick(row) gives a row's data attributes to open it; sort is the card's
  // {key, dir} if its columns sort.
  function table(kind, cols, rows, pick, sort) {
    if (sort && sort.key) {
      var col = cols.find(function (c) { return c.key === sort.key; });
      var get = (col && col.sort) || function (r) { return r[sort.key]; };
      rows = rows.slice().sort(function (a, b) {
        var x = get(a), y = get(b);
        if (x == null) return 1;
        if (y == null) return -1;
        var d = typeof x === "string" ? x.localeCompare(y) : x - y;
        return sort.dir === "desc" ? -d : d;
      });
    }
    var h = '<table class="an-table"><thead><tr>' + cols.map(function (c) {
      var cls = c.num ? ' class="r"' : "";
      if (!sort) return "<th" + cls + ">" + esc(c.label) + "</th>";
      var mark = sort.key === c.key ? (sort.dir === "desc" ? " ↓" : " ↑") : "";
      return "<th" + cls + ' aria-sort="' + (sort.key === c.key ? (sort.dir === "desc" ? "descending" : "ascending") : "none") + '">' +
        '<button type="button" data-sort="' + esc(kind + ":" + c.key) + '">' + esc(c.label) + mark + "</button></th>";
    }).join("") + "</tr></thead><tbody>";
    rows.forEach(function (r) {
      var attrs = "";
      if (pick) {
        var p = pick(r);
        attrs = ' class="pick" tabindex="0"' + Object.keys(p).map(function (k) {
          return " data-" + k + '="' + esc(p[k]) + '"';
        }).join("");
      }
      h += "<tr" + attrs + ">" + cols.map(function (c) {
        return "<td" + (c.num ? ' class="r num"' : "") + ">" + (c.cell ? c.cell(r) : esc(r[c.key])) + "</td>";
      }).join("") + "</tr>";
    });
    return '<div class="an-scroll">' + h + "</tbody></table></div>";
  }

  function questionCols() {
    return [
      { key: "question", label: "Question", cell: function (q) { return '<span title="' + esc(q.question) + '">' + esc(clip(q.question || "(no text)", 70)) + "</span>"; } },
      { key: "category", label: "Category" },
      { key: "difficulty", label: "Difficulty", cell: function (q) { return esc(q.difficulty || "–"); } },
      { key: "total_attempts", label: "Tries", num: true },
      { key: "success_rate", label: "Right", num: true, cell: function (q) { return pct1(q.success_rate); } },
      { key: "d_index", label: "D", num: true, cell: function (q) { return q.d_index == null ? "–" : esc(q.d_index); } },
    ];
  }

  // ---- the cards: title, an optional line under it, and the body ----

  var CARDS = {
    // every exam
    stats: {
      title: "At a glance",
      sub: function (d, p) { return "In " + PERIODS[p.period] + "."; },
      body: function (d) {
        return tiles([
          [fmt(d.held), "Exams held"], [fmt(d.candidates), "Candidates"], [fmt(d.done), "Exams done"],
          [rate(d.passed, d.passed + d.failed), "Pass rate"], [fmt(d.waiting), "Awaiting marks now", d.waiting ? "sun" : ""],
        ]);
      },
    },
    outcome: {
      title: "Attempts started",
      sub: function (d) { return UNITS[d.period] + ", and how they went."; },
      body: function (d) {
        var items = (d.bars || []).map(function (b) {
          return {
            label: b.l,
            title: b.v + " started: " + b.passed + " passed, " + b.failed + " failed, " + b.awaiting + " awaiting marks, " +
              b.terminated + " terminated, " + b.other + " sitting or without a result",
            parts: [[b.passed, "c-pass"], [b.failed, "c-fail"], [b.awaiting, "c-wait"], [b.terminated, "c-term"], [b.other, "c-other"]],
          };
        });
        return C.bars(items, C.W, 120, "Attempts started") +
          legend([["c-pass", "Passed"], ["c-fail", "Failed"], ["c-wait", "Awaiting marks"], ["c-term", "Terminated"], ["c-other", "Other"]]);
      },
    },
    funnel: {
      title: "Drop-off",
      sub: function (d, p) { return p.level ? "From registration to a pass." : "Candidates of the schedules that started in the period."; },
      body: function (d) {
        if (!d || !d.registered) return none("No one registered.");
        return C.funnel([["Registered", d.registered], ["Started", d.started], ["Submitted", d.submitted], ["Passed", d.passed]], "Drop-off");
      },
    },
    busiest: {
      title: "Busiest exams",
      sub: function () { return "By attempts started. Pick one to open it."; },
      body: function (d) {
        if (!d || !d.length) return none("No attempts in this period.");
        return table("busiest", [
          { key: "title", label: "Exam" },
          { key: "candidates", label: "Tries", num: true },
          { key: "rate", label: "Pass", num: true, cell: function (e) { return rate(e.passed, e.passed + e.failed); } },
          { key: "waiting", label: "Waiting", num: true },
          { key: "terminated", label: "Term.", num: true },
        ], d, function (e) { return { exam: e.id }; });
      },
    },
    rates: {
      title: "Hardest and easiest exams",
      sub: function (d) { return "By pass rate, among exams with " + d.min + " or more papers with a result."; },
      body: function (d) {
        if (!d.hardest.length) return none("No exam has enough marked papers in this period.");
        var cols = [
          { key: "title", label: "Exam" },
          { key: "decided", label: "Papers", num: true },
          { key: "rate", label: "Pass", num: true, cell: function (e) { return pct1(e.rate); } },
        ];
        var pick = function (e) { return { exam: e.id }; };
        var h = '<h4 class="an-h4">Lowest pass rate</h4>' + table("rates", cols, d.hardest, pick);
        if (d.easiest.length) h += '<h4 class="an-h4">Highest pass rate</h4>' + table("rates", cols, d.easiest, pick);
        return h;
      },
    },
    ahead: {
      title: "Coming up",
      sub: function (d) {
        var n = d.reduce(function (a, x) { return a + x.candidates; }, 0);
        return fmt(n) + " candidates scheduled in the next 14 days.";
      },
      body: function (d) {
        var items = d.map(function (x, i) {
          var day = new Date(x.day);
          return {
            label: i % 3 === 0 ? DAY[day.getUTCDay()] + " " + day.getUTCDate() : "",
            title: day.toUTCString().slice(0, 11) + ": " + x.candidates + " candidates in " + x.schedules + " schedule" + (x.schedules === 1 ? "" : "s"),
            parts: [[x.candidates, "c-primary"]],
          };
        });
        return C.bars(items, C.W, 110, "Candidates scheduled for the next 14 days");
      },
    },
    backlog: {
      title: "Evaluation backlog",
      body: function (d, p) {
        var t = d.trend || [];
        var h = '<div class="an-big"><strong class="num">' + fmt(d.waiting) + "</strong><small>" +
          (d.waiting ? "waiting · oldest " + esc(seconds((new Date(p.now) - new Date(d.oldest)) / 1000)) : "nothing waiting") + "</small></div>";
        if (t.length) {
          var labels = t.map(function (_, i) { return i === 0 ? t.length - 1 + " days ago" : i === t.length - 1 ? "now" : ""; });
          h += C.lines([{ data: t, cls: "c-wait", fill: true }], labels, 60, "Papers waiting for marks, last 14 days").svg;
          h += foot("Waiting at this time of day, over the last 14 days.");
        }
        return h;
      },
    },
    alerts: {
      title: "Warnings by type",
      sub: function (d, p) { return p.level ? "Every warning raised in these papers." : "Raised in " + PERIODS[p.period] + "."; },
      body: function (d, p) {
        var h = d.length ? C.hbars(d.map(function (x) { return [alertLabel(x.label), x.n]; }), "c-fail", "Warnings by type") : none("No warnings.");
        if (p.level === 1 || p.level === 2) {
          var q = "exam_name=" + encodeURIComponent(p.exam) + (p.schedule ? "&schedule_name=" + encodeURIComponent(p.schedule) : "");
          h += '<p class="foot"><a href="/api/analytics/export_incidents_csv?' + esc(q) + '">Download the incidents (CSV)</a></p>';
        }
        return h;
      },
    },
    noisy: {
      title: "Noisiest sessions",
      sub: function () { return "Schedules with the most warnings. Pick one to open it."; },
      body: function (d) {
        if (!d.length) return none("No warnings in this period.");
        return table("noisy", [
          { key: "title", label: "Session", cell: function (s) { return esc(s.title) + ' <small class="muted">' + esc(when(s.start)) + "</small>"; } },
          { key: "alerts", label: "Warn.", num: true },
          { key: "per", label: "Each", num: true, cell: function (s) { return s.candidates ? (s.alerts / s.candidates).toFixed(1) : "–"; } },
          { key: "terminated", label: "Term.", num: true },
        ], d, function (s) { return { exam: s.exam, schedule: s.schedule }; });
      },
    },
    load: {
      title: "Load by hour",
      sub: function () { return "Most candidates in an exam at once, by hour of day, last 7 days (UTC)."; },
      body: function (d) {
        var labels = d.map(function (_, h) { return h % 6 === 0 || h === 23 ? String(h).padStart(2, "0") + ":00" : ""; });
        var ch = C.lines([{ data: d, cls: "c-primary", fill: true }], labels, 110, "Most candidates in an exam at once, by hour of day");
        var peak = d.indexOf(Math.max.apply(null, d)), s = ch.svg;
        if (d[peak]) {
          s = s.replace("</svg>", '<circle class="c-primary" cx="' + ch.x(peak) + '" cy="' + ch.y(d[peak]) + '" r="4"/>' +
            '<text class="val" x="' + ch.x(peak) + '" y="' + (ch.y(d[peak]) - 9) + '" text-anchor="middle">Peak ' + d[peak] + " at " +
            String(peak).padStart(2, "0") + ":00</text></svg>");
        }
        return s;
      },
    },
    groups: {
      title: "By partner and team",
      sub: function () { return "Attempts started in the period."; },
      body: function (d) {
        if (!d || !d.length) return none("No attempts in this period.");
        return C.hbars(d.map(function (x) {
          return [x.kind === "partner" ? x.label + " (partner)" : x.kind === "team" ? x.label : "No team", x.n];
        }), "c-primary", "Attempts by partner and team");
      },
    },

    // an exam or a schedule
    summary: {
      title: "At a glance",
      body: function (d, p) {
        var avg = d.marked ? num(d.avg_score, 2) + " / " + d.total_marks : "–";
        if (p.level === 2) {
          return tiles([
            [fmt(d.registered), "Registered"], [fmt(d.started), "Started"], [fmt(d.not_started + d.absent), "Did not start"],
            [d.passed + d.failed ? pct1(d.pass_rate) : "–", "Pass rate"], [avg, "Average"], [fmt(d.pending), "Awaiting marks", d.pending ? "sun" : ""],
          ]);
        }
        return tiles([
          [fmt(d.submitted), "Submitted"], [d.passed + d.failed ? pct1(d.pass_rate) : "–", "Pass rate"], [avg, "Average"],
          [d.marked ? num(d.min_score, 2) + "–" + num(d.max_score, 2) : "–", "Lowest–highest"],
          [minutes(d.avg_minutes), "Average time"], [fmt(d.pending), "Awaiting marks", d.pending ? "sun" : ""],
        ]);
      },
    },
    results: {
      title: "How papers came out",
      body: function (d) {
        var decided = d.passed + d.failed;
        return C.donut([[d.passed, "c-pass", "Passed"], [d.failed, "c-fail", "Failed"], [d.pending, "c-wait", "Awaiting marks"],
          [d.terminated, "c-term", "Terminated"], [d.sitting, "c-other", "Sitting"]],
        decided ? rate(d.passed, decided) : "–", "pass rate", "How papers came out");
      },
    },
    scores: {
      title: function (p) { return p.level === 3 ? "Where they stand" : "Score distribution"; },
      sub: function (d) { return fmt(d.marked) + " marked papers, in tenths of the total."; },
      body: function (d, p) {
        if (!d.marked) return none("No marked papers yet.");
        var h = C.hist(d.bins, d.pass_mark, d.mark, "Score distribution");
        h += legend([["c-pass", "At or over the pass mark"], ["c-fail", "Under it"]].concat(p.level === 3 && d.mark != null ? [["c-you", "This candidate"]] : []));
        return h;
      },
    },
    schedules: {
      title: "Schedules compared",
      sub: function () { return "Schedules with submitted papers, oldest first. Pick one to open it."; },
      body: function (d, p) {
        if (!d.length) return none("No schedule has submitted papers yet.");
        var h = "";
        if (d.length > 1) {
          var labels = d.map(function (s, i) { return i === 0 || i === d.length - 1 ? new Date(s.start_date_time).toLocaleDateString("en-IN", { day: "numeric", month: "short" }) : ""; });
          var total = p.total_marks || 1;
          h += C.lines([
            { data: d.map(function (s) { return s.pass_rate; }), cls: "c-primary", dots: true, titles: d.map(function (s) { return s.schedule_name + ": " + s.pass_rate + "% passed"; }) },
            { data: d.map(function (s) { return Math.round((s.avg_score * 100) / total); }), cls: "c-wait", dots: true, titles: d.map(function (s) { return s.schedule_name + ": average " + s.avg_score; }) },
          ], labels, 90, "Pass rate and average score by schedule").svg;
          h += legend([["c-primary", "Pass rate %"], ["c-wait", "Average, % of total"]]);
        }
        return h + table("schedules", [
          { key: "schedule_name", label: "Schedule", cell: function (s) { return esc(s.schedule_name) + ' <small class="muted">' + esc(when(s.start_date_time)) + "</small>"; } },
          { key: "candidate_count", label: "Papers", num: true },
          { key: "pass_rate", label: "Pass", num: true, cell: function (s) { return pct1(s.pass_rate); } },
          { key: "avg_score", label: "Avg", num: true },
        ], d, function (s) { return { exam: p.exam, schedule: s.schedule_name }; });
      },
    },
    durations: {
      title: "Time taken",
      sub: function (d) { return fmt(d.papers) + " submitted papers, against the " + d.duration + " minutes allowed."; },
      body: function (d) {
        if (!d.papers) return none("No submitted papers yet.");
        var step = d.duration / 10;
        var items = d.bins.map(function (n, i) {
          var from = Math.round(i * step), to = Math.round((i + 1) * step);
          return {
            label: i === 10 ? ">" + d.duration : i % 2 === 0 ? String(from) : "",
            title: (i === 10 ? "Over " + d.duration + " min (extra time)" : from + "–" + to + " min") + ": " + n,
            parts: [[n, i === 10 ? "c-wait" : "c-primary"]],
          };
        });
        return C.bars(items, C.W, 110, "Papers by minutes taken") + foot("Minutes from start to submission.");
      },
    },
    hardest: {
      title: "Hardest questions",
      sub: function () { return "The lowest share of right answers."; },
      body: function (d) {
        if (!d.length) return none("No question has been tried yet.");
        return table("hardest", [questionCols()[0], questionCols()[1], questionCols()[4]], d);
      },
    },
    review: {
      title: "Questions to review",
      sub: function () { return "A D-index under 0.1: strong and weak papers do about as well. Check the wording and the key."; },
      body: function (d) {
        if (!d.length) return none("No question needs review.");
        return table("review", [questionCols()[0], questionCols()[5], questionCols()[4]], d);
      },
    },
    questions: {
      title: "All questions",
      sub: function () { return "D-index: 0.3 or more good, 0.1 to 0.3 fair, under 0.1 poor."; },
      body: function (d, p, ui) {
        if (!d.length) return none("No answers yet.");
        return table("questions", questionCols(), d, null, ui.sort("questions"));
      },
    },
    categories: {
      title: "By category",
      sub: function () { return "Share of right answers in each category."; },
      body: function (d) {
        if (!d.length) return none("No answers yet.");
        return C.hbars(d.map(function (g) { return [g.label, g.rate, g.rate + "% · " + g.questions + " q"]; }), "c-primary", "Right answers by category", 100);
      },
    },
    difficulty: {
      title: "Tagged vs actual difficulty",
      sub: function () { return "Share of right answers by the difficulty questions were tagged with."; },
      body: function (d) {
        if (!d.length) return none("No answers yet.");
        return C.hbars(d.map(function (g) { return [g.label, g.rate, g.rate + "% · " + g.questions + " q"]; }), "c-primary", "Right answers by tagged difficulty", 100) +
          foot("Harder tags should have fewer right answers.");
      },
    },
    ranking: {
      title: "Candidates",
      sub: function () { return "Pick one to open their attempt."; },
      body: function (d, p, ui) {
        if (!d.length) return none("No candidates.");
        var proctoring = d.some(function (r) { return r.warnings != null; });
        var cols = [
          { key: "name", label: "Candidate", cell: function (r) { return '<span title="' + esc(r.email) + '">' + esc(r.name) + "</span>"; } },
          { key: "status", label: "Status", cell: outcome },
          { key: "marks", label: "Marks", num: true },
          { key: "minutes", label: "Min", num: true, cell: function (r) { return r.minutes ? num(r.minutes) : "–"; } },
        ];
        if (proctoring) {
          cols.push({ key: "warnings", label: "Warn.", num: true });
          cols.push({ key: "attention", label: "Att.", num: true });
        }
        return table("ranking", cols, d, function (r) { return { candidate: r.id }; }, ui.sort("ranking"));
      },
    },
    spread: {
      title: "Start and submit times",
      sub: function () { return "Across the schedule's window, in your time."; },
      body: function (d) {
        var n = d.started.length, from = new Date(d.from).getTime();
        var labels = d.started.map(function (_, i) { return i % 3 === 0 || i === n - 1 ? clock(new Date(from + i * d.step * 1000)) : ""; });
        var any = d.started.concat(d.submitted).some(function (v) { return v; });
        if (!any) return none("No one has started.");
        return C.lines([
          { data: d.started, cls: "c-primary", fill: true },
          { data: d.submitted, cls: "c-pass" },
        ], labels, 100, "Candidates who started and submitted, over the window").svg + legend([["c-primary", "Started"], ["c-pass", "Submitted"]]);
      },
    },
    timeline: {
      title: "Warnings over time",
      sub: function (d, p) { return (p.level === 3 ? "From the start of the attempt" : "From the start of the schedule") + ", every " + seconds(d.step) + "."; },
      body: function (d, p) {
        if (!d.detail.length) return none("No warnings.");
        var from = new Date(d.from).getTime(), every = Math.max(1, Math.ceil(d.totals.length / 6));
        var items = d.totals.map(function (n, i) {
          var types = d.detail.filter(function (b) { return b.at === i; }).map(function (b) { return alertLabel(b.type) + " " + b.n; });
          var at = p.level === 3 ? "+" + Math.round((i * d.step) / 60) + " min" : clock(new Date(from + i * d.step * 1000));
          return { label: i % every === 0 ? at : "", title: at + ": " + n + (types.length ? " (" + types.join(", ") + ")" : ""), parts: [[n, "c-fail"]] };
        });
        return C.bars(items, C.W, 100, "Warnings over time");
      },
    },
    flagged: {
      title: "Most flagged candidates",
      sub: function () { return "The most warnings. Pick one to open their attempt."; },
      body: function (d, p) {
        if (!d.length) return none("No warnings.");
        return table("flagged", [
          { key: "candidate_name", label: "Candidate", cell: function (r) { return '<span title="' + esc(r.candidate) + '">' + esc(r.candidate_name) + "</span>"; } },
          { key: "schedule", label: "Schedule" },
          { key: "total", label: "Warn.", num: true },
          { key: "attention_score", label: "Att.", num: true },
        ], d, function (r) { return { exam: p.exam, schedule: r.schedule_id, candidate: r.submission }; });
      },
    },
    proctors: {
      title: "Proctors",
      sub: function () { return "Candidates who started, by proctor."; },
      body: function (d) {
        if (!d.length) return none("No one has started.");
        return table("proctors", [
          { key: "name", label: "Proctor", cell: function (r) { return esc(r.name || "No proctor"); } },
          { key: "candidates", label: "Cand.", num: true, cell: function (r) { return fmt(r.candidates); } },
          { key: "warnings", label: "Warn.", num: true, cell: function (r) { return fmt(r.warnings); } },
          { key: "terminated", label: "Term.", num: true, cell: function (r) { return fmt(r.terminated); } },
        ], d);
      },
    },
    evaluators: {
      title: "Evaluation progress",
      sub: function () { return "Submitted papers, by evaluator."; },
      body: function (d) {
        if (!d.length) return none("No submitted papers yet.");
        var marked = 0, pending = 0;
        d.forEach(function (r) { marked += r.marked || 0; pending += r.pending || 0; });
        return C.stack([[marked, "c-pass", marked + " marked"], [pending, "c-wait", pending + " waiting"]], "Marked and waiting") +
          legend([["c-pass", fmt(marked) + " marked"], ["c-wait", fmt(pending) + " waiting"]]) +
          table("evaluators", [
            { key: "name", label: "Evaluator", cell: function (r) { return esc(r.name || "No evaluator"); } },
            { key: "marked", label: "Marked", num: true, cell: function (r) { return fmt(r.marked); } },
            { key: "pending", label: "Waiting", num: true, cell: function (r) { return fmt(r.pending); } },
          ], d);
      },
    },
    attention: {
      title: "Attention vs score",
      sub: function (d) { return "Each marked paper" + (d.truncated ? " (the first " + d.points.length + ")" : "") + ". Red: one with warnings."; },
      body: function (d) {
        if (!d.points.length) return none("No marked papers yet.");
        return C.scatter(d.points.map(function (pt) {
          return { x: pt.attention, y: pt.marks, cls: pt.warnings ? "c-fail" : "c-primary",
            title: pt.name + ": attention " + pt.attention + ", marks " + pt.marks + ", " + pt.warnings + " warnings" };
        }), 100, d.total_marks || 1, "attention", "marks", "Attention score against marks");
      },
    },

    // one candidate
    result: {
      title: "Result",
      body: function (d) {
        var h = '<div class="an-big"><strong class="num">' + esc(num(d.marks, 2)) + " / " + esc(d.total_marks) + "</strong><small>" + esc(pct1(d.percent)) + " · pass at " + esc(d.pass_mark) + "%</small></div>";
        h += "<p>" + outcome(d) + "</p>";
        if (d.rank) {
          h += tiles([[ordinal(d.rank), "of " + d.of + " marked"], [pct1(d.percentile), "scored lower"]]);
        } else {
          h += foot("Rank and percentile come once the paper is marked.");
        }
        return h;
      },
    },
    answers: {
      title: "Answers",
      sub: function () { return "Each question of the paper, in order."; },
      body: function (d) {
        if (!d.length) return none("No questions on this paper yet.");
        var count = { right: 0, wrong: 0, skipped: 0, pending: 0 };
        var cells = d.map(function (a) {
          count[a.outcome]++;
          return '<span class="an-cell ' + a.outcome + '" title="' + esc("Q" + a.seq + " · " + a.category + (a.difficulty ? " · " + a.difficulty : "") + " · " + a.mark + "/" + a.max) + '">' + esc(a.seq) + "</span>";
        }).join("");
        return '<div class="an-cells">' + cells + "</div>" +
          legend([["c-pass", count.right + " right"], ["c-fail", count.wrong + " wrong"], ["c-other", count.skipped + " skipped"], ["c-wait", count.pending + " awaiting marks"]]);
      },
    },
    cohort: {
      title: "By category vs the sitting",
      sub: function () { return "Share of right answers in each category."; },
      body: function (d) {
        if (!d.length) return none("No answers yet.");
        return C.pairs(d.map(function (r) { return [r.label, r.you, r.cohort]; }), "c-you", "c-primary", "Right answers by category") +
          legend([["c-you", "This candidate"], ["c-primary", "Everyone in the schedule"]]);
      },
    },
    timing: {
      title: "Timing",
      body: function (d) {
        var allowed = d.duration + d.extra_minutes;
        var h = '<dl class="an-dl"><dt>Started</dt><dd>' + esc(when(d.started)) + "</dd><dt>Submitted</dt><dd>" + esc(when(d.submitted)) + "</dd>" +
          "<dt>Extra time</dt><dd>" + esc(d.extra_minutes ? d.extra_minutes + " min" : "none") + "</dd></dl>";
        if (!d.minutes && !d.median) return h;
        return h + C.hbars([["This candidate", d.minutes, minutes(d.minutes)], ["Median", d.median, minutes(d.median)], ["Allowed", allowed, allowed + " min"]],
          "c-primary", "Minutes taken against the median", Math.max(allowed, d.minutes, d.median));
      },
    },
    attention1: {
      title: "Attention",
      body: function (d) {
        return tiles([
          [d.score, "Attention score", d.score < 60 ? "coral" : ""], [fmt(d.warnings), "Warnings", d.warnings ? "sun" : ""],
          [seconds(d.away), "Looking away"], [seconds(d.distracted), "Distracted"], [fmt(d.face_changes), "Face count changes"],
        ]);
      },
    },
    gaze: {
      title: "Gaze",
      sub: function () { return "Where the camera saw them look."; },
      body: function (d) {
        if (!window.GazeCharts) return none("Gaze charts are not loaded.");
        var points = window.GazeCharts.parseRetinaLog(d.retina_location_log);
        if (!points.length) return none("No gaze data recorded.");
        var g = window.GazeCharts.summarize(points, { faceCountChanges: d.face_count_changes, examStartedTime: d.exam_started_time, examSubmittedTime: d.exam_submitted_time });
        var s = "", at = 0;
        g.rows.forEach(function (r) {
          var w = ((C.W - 2) * Number(r.percent)) / 100;
          if (w > 0) s += '<rect x="' + (1 + at) + '" y="2" width="' + Math.max(1, w - 2) + '" height="22" rx="4" style="fill:' + esc(r.color) + '"><title>' + esc(r.label + ": " + r.percent + "%") + "</title></rect>";
          at += w;
        });
        return C.svg(C.W, 26, "Time by where they looked", s) +
          '<ul class="legend">' + g.rows.map(function (r) {
            return '<li><i style="background:' + esc(r.color) + '"></i>' + esc(r.label + " " + r.duration + " (" + r.percent + "%)") + "</li>";
          }).join("") + "</ul>" + foot(g.caption + " · " + g.total + " recorded.");
      },
    },
    log: {
      title: "Proctor log",
      body: function (d) {
        var names = { Candidate: "Chats from the candidate", Proctor: "Chats from the proctor", System: "System notes", Warning: "Warnings", Critical: "Critical warnings" };
        var h = d.counts.length ? C.hbars(d.counts.map(function (c) { return [names[c.label] || c.label, c.n]; }), "c-primary", "Messages by kind") : none("No messages.");
        return h + '<p class="foot"><a href="' + esc(d.href) + '">Open the proctor archive</a> for the recording.</p>';
      },
    },
  };

  document.addEventListener("alpine:init", function () {
    window.Alpine.data("analyse", function () {
      var first = window.analyseData;
      return {
        p: first,
        exam: first.exam,
        schedule: first.schedule,
        candidate: first.candidate,
        period: first.period,
        loading: false,
        error: "",
        // sorts holds each sortable card's {key, dir}.
        sorts: {},

        known: function (card) {
          return !!CARDS[card.kind];
        },
        title: function (card) {
          var t = CARDS[card.kind].title;
          return typeof t === "function" ? t(this.p) : t;
        },
        sub: function (card) {
          var s = CARDS[card.kind].sub;
          return s ? s(card.data, this.p) : "";
        },
        body: function (card) {
          var self = this;
          var ui = { sort: function (kind) { return self.sorts[kind] || { key: "", dir: "asc" }; } };
          try {
            return CARDS[card.kind].body(card.data, this.p, ui);
          } catch (e) {
            if (window.console) console.error(card.kind, e);
            return none("This card could not be drawn.");
          }
        },

        // The picker: each choice clears the narrower ones.
        pickExam: function () {
          this.go({ exam: this.exam });
        },
        pickSchedule: function () {
          this.go({ exam: this.exam, schedule: this.schedule });
        },
        pickCandidate: function () {
          this.go({ exam: this.exam, schedule: this.schedule, candidate: this.candidate });
        },
        pickPeriod: function () {
          this.go({ period: this.period });
        },
        up: function (level) {
          this.go(level === 0 ? {} : level === 1 ? { exam: this.p.exam } : { exam: this.p.exam, schedule: this.p.schedule });
        },

        go: function (q) {
          var self = this;
          q.period = q.period || this.period;
          this.loading = true;
          this.error = "";
          window.invigil.call({ method: "analyse.get", args: q, silent: true }).then(function (r) {
            self.took(r.message);
          }).catch(function (e) {
            self.error = e.message || "Could not load the analysis.";
            self.exam = self.p.exam;
            self.schedule = self.p.schedule;
            self.candidate = self.p.candidate;
          }).finally(function () {
            self.loading = false;
          });
        },
        took: function (p) {
          this.p = p;
          this.exam = p.exam;
          this.schedule = p.schedule;
          this.candidate = p.candidate;
          this.period = p.period;
          this.sorts = {};
          var v = new URLSearchParams();
          if (p.exam) v.set("exam", p.exam);
          if (p.schedule) v.set("schedule", p.schedule);
          if (p.candidate) v.set("candidate", p.candidate);
          if (!p.level && p.period !== "30d") v.set("period", p.period);
          var qs = v.toString();
          window.history.replaceState(null, "", "/analyse" + (qs ? "?" + qs : ""));
          window.scrollTo({ top: 0 });
        },

        // A click in a card: a row that opens something, or a sortable
        // column.
        click: function (ev) {
          var sort = ev.target.closest("[data-sort]");
          if (sort) {
            var parts = sort.dataset.sort.split(":"), cur = this.sorts[parts[0]] || {};
            var dir = cur.key === parts[1] && cur.dir === "asc" ? "desc" : "asc";
            this.sorts = Object.assign({}, this.sorts, { [parts[0]]: { key: parts[1], dir: dir } });
            return;
          }
          var row = ev.target.closest("tr.pick");
          if (!row || ev.target.closest("a")) return;
          var d = row.dataset;
          if (d.candidate) {
            this.go({ exam: d.exam || this.p.exam, schedule: d.schedule || this.p.schedule, candidate: d.candidate });
          } else if (d.schedule) {
            this.go({ exam: d.exam || this.p.exam, schedule: d.schedule });
          } else if (d.exam) {
            this.go({ exam: d.exam });
          }
        },
        key: function (ev) {
          if ((ev.key === "Enter" || ev.key === " ") && ev.target.matches("tr.pick")) {
            ev.preventDefault();
            this.click(ev);
          }
        },
      };
    });
  });
})(window);
