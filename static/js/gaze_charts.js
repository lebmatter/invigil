/**
 * Shared gaze / attention-score charts.
 *
 * Used by the live proctor modal, the proctor archive modal and the admin
 * submission detail.
 *
 * The two charts are drawn on <canvas> elements. Everything around them (the
 * exam-window caption, the time-by-state breakdown, the attention score) is
 * returned by renderAll() / summarize() as plain data for the page's Alpine
 * component to hold and its template to render:
 *
 *   this.gaze = GazeCharts.renderAll({
 *     retinaLog: log,
 *     timelineCanvas: this.$refs.gazeTimeline,
 *     pieCanvas: this.$refs.gazePie,
 *     faceCountChanges: n, examStartedTime: t0, examSubmittedTime: t1,
 *   });
 *   // -> { caption, grandMs, total, rows: [{key,label,color,duration,percent}],
 *   //      attention: {score,color,label,awayPct,distractedPct,changesPerHr} | null }
 */

var GazeCharts = (function () {

  var LANES = [
    { key: 'screen',     label: 'Screen Gaze',     color: '#27ae60' },
    { key: 'distracted', label: 'Distracted Gaze', color: '#f1c40f' },
    { key: 'away',       label: 'Away Gaze',       color: '#e74c3c' },
    { key: 'noface',     label: 'No Face',         color: '#000000' },
  ];

  function parseRetinaLog(raw) {
    if (typeof raw === 'string') {
      try { raw = JSON.parse(raw) || []; } catch (e) { raw = []; }
    }
    if (!Array.isArray(raw)) raw = [];

    var points = [];
    raw.forEach(function (p) {
      if (!p || !p.timestamp) return;
      var state = p.state;
      if (!state) {
        if (p.gazeDirection === 'screen') state = 'screen';
        else if (p.gazeDirection === 'away') state = 'away';
        else state = 'screen';
      }
      points.push({ t: Number(p.timestamp), state: state });
    });
    points.sort(function (a, b) { return a.t - b.t; });
    return points;
  }

  function computeTotals(points) {
    var totals = {};
    LANES.forEach(function (l) { totals[l.key] = 0; });
    for (var i = 0; i < points.length - 1; i++) {
      var dur = points[i + 1].t - points[i].t;
      if (dur > 0 && totals[points[i].state] !== undefined) {
        totals[points[i].state] += dur;
      }
    }
    var grandMs = LANES.reduce(function (s, l) { return s + totals[l.key]; }, 0);
    return { totals: totals, grandMs: grandMs };
  }

  function fmtMins(ms) {
    var totalSec = Math.round(ms / 1000);
    var m = Math.floor(totalSec / 60);
    var s = totalSec % 60;
    return m + 'm ' + String(s).padStart(2, '0') + 's';
  }

  function clear(canvasEl) {
    if (!canvasEl) return;
    canvasEl.getContext('2d').clearRect(0, 0, canvasEl.width, canvasEl.height);
  }

  // "Exam window: start → end", or '' when there is nothing on the timeline.
  function windowCaption(points, opts) {
    opts = opts || {};
    if (!points.length) return '';
    var t0 = points[0].t;
    var t1 = points.length > 1 ? points[points.length - 1].t : t0 + 1;
    var fmt = function (v) {
      return typeof invigil !== 'undefined' ? invigil.datetime.str_to_user(v) : new Date(v).toLocaleString();
    };
    var startStr = opts.examStartedTime ? fmt(opts.examStartedTime) : new Date(t0).toLocaleString();
    var endStr = opts.examSubmittedTime ? fmt(opts.examSubmittedTime) : new Date(t1).toLocaleString();
    return 'Exam window: ' + startStr + ' → ' + endStr;
  }

  // The attention score and the figures behind it; null without any duration.
  function attentionScore(totals, grandMs, faceCountChanges) {
    if (grandMs <= 0) return null;
    var durationHrs = grandMs / 1000 / 3600;

    var awayPct = ((totals.away || 0) / grandMs) * 100;
    var distractedPct = ((totals.distracted || 0) / grandMs) * 100;
    var changesPerHr = durationHrs > 0 ? faceCountChanges / durationHrs : 0;

    var awayScore = Math.max(0, 100 - Math.max(0, awayPct - 5) * 5);
    var changesScore = Math.max(0, 100 - Math.max(0, changesPerHr - 3) * 15);
    var distractedScore = Math.max(0, 100 - Math.max(0, distractedPct - 20) * 2);

    var score = Math.round(awayScore * 0.45 + changesScore * 0.30 + distractedScore * 0.25);
    return {
      score: score,
      color: score >= 70 ? '#198754' : score >= 40 ? '#fd7e14' : '#dc3545',
      label: score >= 70 ? 'Good' : score >= 40 ? 'Moderate' : 'Poor',
      awayPct: awayPct.toFixed(1),
      distractedPct: distractedPct.toFixed(1),
      changesPerHr: changesPerHr.toFixed(1),
    };
  }

  // Everything shown beside the charts, as data.
  function summarize(points, opts) {
    opts = opts || {};
    var result = computeTotals(points);
    var grandMs = result.grandMs;
    return {
      caption: windowCaption(points, opts),
      grandMs: grandMs,
      total: fmtMins(grandMs),
      rows: grandMs > 0 ? LANES.map(function (l) {
        var ms = result.totals[l.key];
        return {
          key: l.key,
          label: l.label,
          color: l.color,
          duration: fmtMins(ms),
          percent: ((ms / grandMs) * 100).toFixed(1),
        };
      }) : [],
      attention: attentionScore(result.totals, grandMs, opts.faceCountChanges || 0),
    };
  }

  function drawTimeline(canvasEl, points, opts) {
    opts = opts || {};
    if (!canvasEl) return;

    var ctx = canvasEl.getContext('2d');
    var W = canvasEl.width, H = canvasEl.height;

    var laneIndex = {};
    LANES.forEach(function (l, i) { laneIndex[l.key] = i; });

    ctx.clearRect(0, 0, W, H);
    ctx.fillStyle = '#ffffff';
    ctx.fillRect(0, 0, W, H);

    if (points.length === 0) {
      ctx.fillStyle = '#999';
      ctx.font = '13px Arial';
      ctx.textAlign = 'center';
      ctx.fillText('No time-series proctoring data recorded.', W / 2, H / 2);
      return;
    }

    var padLeft = 110, padRight = 20, padTop = 16, padBottom = 34;
    var plotW = W - padLeft - padRight;
    var plotH = H - padTop - padBottom;
    var laneH = plotH / LANES.length;

    var t0 = points[0].t;
    var t1 = points.length > 1 ? points[points.length - 1].t : t0 + 1;
    var span = Math.max(1, t1 - t0);
    var X = function (t) { return padLeft + ((t - t0) / span) * plotW; };
    var laneCenterY = function (i) { return padTop + i * laneH + laneH / 2; };

    LANES.forEach(function (l, i) {
      var yTop = padTop + i * laneH;
      ctx.fillStyle = (i % 2 === 0) ? '#fafafa' : '#f2f2f2';
      ctx.fillRect(padLeft, yTop, plotW, laneH);
      ctx.fillStyle = '#333';
      ctx.font = '12px Arial';
      ctx.textAlign = 'right';
      ctx.textBaseline = 'middle';
      ctx.fillText(l.label, padLeft - 10, yTop + laneH / 2);
      ctx.fillStyle = l.color;
      ctx.fillRect(padLeft - 6, yTop + laneH / 2 - 1, 4, 2);
    });

    var ticks = 6;
    ctx.textAlign = 'center';
    ctx.textBaseline = 'top';
    for (var k = 0; k <= ticks; k++) {
      var tt = t0 + (span * k) / ticks;
      var x = X(tt);
      ctx.strokeStyle = '#eee';
      ctx.beginPath();
      ctx.moveTo(x, padTop);
      ctx.lineTo(x, padTop + plotH);
      ctx.stroke();
      var d = new Date(tt);
      var hh = String(d.getHours()).padStart(2, '0');
      var mm = String(d.getMinutes()).padStart(2, '0');
      var ss = String(d.getSeconds()).padStart(2, '0');
      ctx.fillStyle = '#666';
      ctx.font = '10px Arial';
      ctx.fillText(hh + ':' + mm + ':' + ss, x, padTop + plotH + 5);
    }

    for (var i = 0; i < points.length; i++) {
      var li = laneIndex[points[i].state];
      if (li === undefined) continue;
      var yC = laneCenterY(li);
      var x1 = X(points[i].t);
      var x2 = (i < points.length - 1) ? X(points[i + 1].t) : padLeft + plotW;

      ctx.strokeStyle = LANES[li].color;
      ctx.lineWidth = 3;
      ctx.lineCap = 'butt';
      ctx.beginPath();
      ctx.moveTo(x1, yC);
      ctx.lineTo(Math.max(x1 + 1, x2), yC);
      ctx.stroke();

      if (i < points.length - 1) {
        var lj = laneIndex[points[i + 1].state];
        if (lj !== undefined && lj !== li) {
          ctx.strokeStyle = '#bbb';
          ctx.lineWidth = 1.5;
          ctx.beginPath();
          ctx.moveTo(x2, yC);
          ctx.lineTo(x2, laneCenterY(lj));
          ctx.stroke();
        }
      }
    }

    ctx.strokeStyle = '#ddd';
    ctx.lineWidth = 1;
    ctx.strokeRect(padLeft, padTop, plotW, plotH);

  }

  function drawPie(canvasEl, points) {
    if (!canvasEl) return {};

    var result = computeTotals(points);
    var totals = result.totals;
    var grandMs = result.grandMs;

    var ctx = canvasEl.getContext('2d');
    var W = canvasEl.width, H = canvasEl.height;
    ctx.clearRect(0, 0, W, H);

    var cx = W / 2, cy = H / 2, r = Math.min(W, H) / 2 - 6;

    if (grandMs === 0) {
      ctx.fillStyle = '#eee';
      ctx.beginPath();
      ctx.arc(cx, cy, r, 0, 2 * Math.PI);
      ctx.fill();
      ctx.fillStyle = '#999';
      ctx.font = '12px Arial';
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText('No duration data', cx, cy);
      return { totals: totals, grandMs: grandMs };
    }

    var start = -Math.PI / 2;
    LANES.forEach(function (l) {
      var frac = totals[l.key] / grandMs;
      if (frac <= 0) return;
      var end = start + frac * 2 * Math.PI;
      ctx.beginPath();
      ctx.moveTo(cx, cy);
      ctx.arc(cx, cy, r, start, end);
      ctx.closePath();
      ctx.fillStyle = l.color;
      ctx.fill();
      ctx.strokeStyle = '#fff';
      ctx.lineWidth = 2;
      ctx.stroke();
      start = end;
    });

    return { totals: totals, grandMs: grandMs };
  }

  function renderAll(opts) {
    var points = parseRetinaLog(opts.retinaLog);
    drawTimeline(opts.timelineCanvas, points, {
      examStartedTime: opts.examStartedTime,
      examSubmittedTime: opts.examSubmittedTime,
    });
    drawPie(opts.pieCanvas, points);
    return summarize(points, opts);
  }

  return {
    LANES: LANES,
    parseRetinaLog: parseRetinaLog,
    computeTotals: computeTotals,
    summarize: summarize,
    clear: clear,
    drawTimeline: drawTimeline,
    drawPie: drawPie,
    renderAll: renderAll,
  };

})();
