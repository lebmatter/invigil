/**
 * Shared gaze / attention-score charts.
 *
 * Used by the live proctor modal, the proctor archive modal and the admin
 * submission detail.
 *
 * The two charts are drawn on <canvas> elements, in the page's own font and
 * ink (read from its CSS custom properties, so light or dark as the page
 * is), sized to the width the canvas is laid out at and sharp on dense
 * screens. The lanes keep their own colours. Everything around them (the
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
    { key: 'noface',     label: 'No Face',         color: '#000000', ink: '--gaze-noface' },
  ];

  // paint is a lane's colour for HTML and SVG: its CSS variable when it has
  // one (No Face lightens in dark mode), else the colour itself.
  function paint(l) {
    return l.ink ? 'var(' + l.ink + ', ' + l.color + ')' : l.color;
  }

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

  // ---- drawing --------------------------------------------------------

  // theme reads the page's own ink for a canvas: CSS custom properties
  // resolved to colours (light or dark, as the page is) and its font.
  function theme(canvasEl) {
    var probe = document.createElement('span');
    probe.style.display = 'none';
    (canvasEl.parentNode || document.body).appendChild(probe);
    var color = function (name, fallback) {
      probe.style.color = '';
      probe.style.color = 'var(' + name + ', ' + fallback + ')';
      return getComputedStyle(probe).color || fallback;
    };
    var t = {
      fg: color('--foreground', '#1B1A3A'),
      muted: color('--muted-foreground', '#5D5C7A'),
      faint: color('--faint-foreground', '#9A99B5'),
      track: color('--muted', '#F1F1F8'),
      line: color('--border', '#E3E2F0'),
      family: getComputedStyle(canvasEl).fontFamily || 'Inter, system-ui, sans-serif',
      lane: {},
    };
    LANES.forEach(function (l) { t.lane[l.key] = l.ink ? color(l.ink, l.color) : l.color; });
    probe.remove();
    t.font = function (px, weight) { return (weight || 400) + ' ' + px + 'px ' + t.family; };
    return t;
  }

  // prepare sizes a canvas's backing store for the screen's pixel density
  // and returns its context, drawing in CSS pixels.
  function prepare(canvasEl, w, h) {
    var dpr = window.devicePixelRatio || 1;
    canvasEl.width = Math.round(w * dpr);
    canvasEl.height = Math.round(h * dpr);
    var ctx = canvasEl.getContext('2d');
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, w, h);
    return ctx;
  }

  // cssWidth is the width the canvas is laid out at, or its parent's when
  // it is not on screen yet.
  function cssWidth(canvasEl, fallback) {
    return canvasEl.clientWidth || (canvasEl.parentNode && canvasEl.parentNode.clientWidth) || fallback;
  }

  // follow redraws a timeline when the width it is laid out at changes: it
  // may be drawn before its pane is on screen, and the window may be resized.
  function follow(canvasEl, points, opts) {
    canvasEl._gazeData = { points: points, opts: opts };
    if (canvasEl._gazeObserver || typeof ResizeObserver === 'undefined') return;
    canvasEl._gazeObserver = new ResizeObserver(function () {
      var w = canvasEl.clientWidth;
      if (!w || w === canvasEl._gazeW || !canvasEl._gazeData) return;
      drawTimeline(canvasEl, canvasEl._gazeData.points, canvasEl._gazeData.opts);
    });
    canvasEl._gazeObserver.observe(canvasEl);
  }

  // A switch between light and dark (console.js sets color-scheme on the
  // root) redraws every chart on the page in the new ink.
  var drawn = [];
  function remember(canvasEl, redraw) {
    canvasEl._gazeRedraw = redraw;
    if (drawn.indexOf(canvasEl) < 0) drawn.push(canvasEl);
  }
  if (typeof MutationObserver !== 'undefined' && typeof document !== 'undefined') {
    var scheme = document.documentElement.style.colorScheme;
    new MutationObserver(function () {
      var now = document.documentElement.style.colorScheme;
      if (now === scheme) return;
      scheme = now;
      drawn.forEach(function (c) { if (c.isConnected && c._gazeRedraw) c._gazeRedraw(); });
    }).observe(document.documentElement, { attributes: true, attributeFilter: ['style'] });
  }

  function roundRect(ctx, x, y, w, h, r) {
    ctx.beginPath();
    if (ctx.roundRect) { ctx.roundRect(x, y, w, h, r); return; }
    ctx.rect(x, y, w, h);
  }

  function clear(canvasEl) {
    if (!canvasEl) return;
    canvasEl._gazeData = null;
    canvasEl._gazePoints = null;
    var ctx = canvasEl.getContext('2d');
    ctx.save();
    ctx.setTransform(1, 0, 0, 1, 0, 0);
    ctx.clearRect(0, 0, canvasEl.width, canvasEl.height);
    ctx.restore();
  }

  // runs joins consecutive points in one state: [{state, t0, t1}].
  function runs(points) {
    var out = [];
    for (var i = 0; i < points.length - 1; i++) {
      var p = points[i], last = out[out.length - 1];
      if (last && last.state === p.state && last.t1 === p.t) last.t1 = points[i + 1].t;
      else out.push({ state: p.state, t0: p.t, t1: points[i + 1].t });
    }
    return out;
  }

  // clock is a tick's time of day: with seconds when the span is short.
  function clock(t, withSeconds) {
    var d = new Date(t);
    var s = String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0');
    return withSeconds ? s + ':' + String(d.getSeconds()).padStart(2, '0') : s;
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
          color: paint(l),
          duration: fmtMins(ms),
          percent: ((ms / grandMs) * 100).toFixed(1),
        };
      }) : [],
      attention: attentionScore(result.totals, grandMs, opts.faceCountChanges || 0),
    };
  }

  // drawTimeline draws one lane per state, each a rounded track with the
  // stretches spent in that state filled in its colour, the share of the
  // exam at its end and the time of day beneath.
  function drawTimeline(canvasEl, points, opts) {
    if (!canvasEl) return;
    follow(canvasEl, points, opts);
    remember(canvasEl, function () {
      if (canvasEl._gazeData) drawTimeline(canvasEl, canvasEl._gazeData.points, canvasEl._gazeData.opts);
    });
    var t = theme(canvasEl);

    var laneH = 34, barH = 14, axisH = 24, padTop = 2;
    var W = cssWidth(canvasEl, 600);
    canvasEl._gazeW = canvasEl.clientWidth;
    var H = padTop + LANES.length * laneH + axisH;
    var ctx = prepare(canvasEl, W, H);

    if (points.length === 0) {
      ctx.fillStyle = t.muted;
      ctx.font = t.font(13);
      ctx.textAlign = 'center';
      ctx.textBaseline = 'middle';
      ctx.fillText('No time-series proctoring data recorded.', W / 2, H / 2);
      return;
    }

    // Labels on the left, as wide as the longest; shares on the right.
    ctx.font = t.font(12, 500);
    var labelW = LANES.reduce(function (m, l) { return Math.max(m, ctx.measureText(l.label).width); }, 0);
    var padLeft = Math.ceil(labelW) + 26, padRight = 52;
    var plotW = Math.max(40, W - padLeft - padRight);

    var t0 = points[0].t;
    var t1 = points.length > 1 ? points[points.length - 1].t : t0 + 1;
    var span = Math.max(1, t1 - t0);
    var X = function (v) { return padLeft + ((v - t0) / span) * plotW; };
    var plotTop = padTop, plotBottom = padTop + LANES.length * laneH;

    // Ticks: about one per 96px, the outer ones held inside the plot.
    var ticks = Math.max(2, Math.min(8, Math.floor(plotW / 96)));
    ctx.font = t.font(11);
    ctx.textBaseline = 'top';
    for (var k = 0; k <= ticks; k++) {
      var tt = t0 + (span * k) / ticks;
      var x = Math.round(X(tt)) + 0.5;
      ctx.strokeStyle = t.line;
      ctx.lineWidth = 1;
      ctx.setLineDash([2, 3]);
      ctx.beginPath();
      ctx.moveTo(x, plotTop);
      ctx.lineTo(x, plotBottom);
      ctx.stroke();
      ctx.setLineDash([]);
      ctx.fillStyle = t.muted;
      ctx.textAlign = k === 0 ? 'left' : k === ticks ? 'right' : 'center';
      ctx.fillText(clock(tt, span < 10 * 60 * 1000), k === 0 ? padLeft : k === ticks ? padLeft + plotW : x, plotBottom + 8);
    }

    var totals = computeTotals(points);
    var laneRuns = {};
    LANES.forEach(function (l) { laneRuns[l.key] = []; });
    runs(points).forEach(function (r) { if (laneRuns[r.state]) laneRuns[r.state].push(r); });

    LANES.forEach(function (l, i) {
      var yC = padTop + i * laneH + laneH / 2;
      var yTop = yC - barH / 2;

      // The lane's name, after a swatch of its colour.
      ctx.fillStyle = t.lane[l.key];
      roundRect(ctx, 0, yC - 5, 10, 10, 3);
      ctx.fill();
      ctx.fillStyle = t.fg;
      ctx.font = t.font(12, 500);
      ctx.textAlign = 'left';
      ctx.textBaseline = 'middle';
      ctx.fillText(l.label, 16, yC);

      // The track, then the stretches in this state, clipped to it.
      ctx.fillStyle = t.track;
      roundRect(ctx, padLeft, yTop, plotW, barH, 4);
      ctx.fill();
      ctx.save();
      roundRect(ctx, padLeft, yTop, plotW, barH, 4);
      ctx.clip();
      ctx.fillStyle = t.lane[l.key];
      laneRuns[l.key].forEach(function (r) {
        var x1 = X(r.t0), x2 = X(r.t1);
        ctx.fillRect(x1, yTop, Math.max(1, x2 - x1), barH);
      });
      ctx.restore();

      // The lane's share of the exam.
      var pct = totals.grandMs > 0 ? (totals.totals[l.key] / totals.grandMs) * 100 : 0;
      ctx.fillStyle = pct > 0 ? t.fg : t.faint;
      ctx.font = t.font(12, 600);
      ctx.textAlign = 'right';
      ctx.fillText(pct.toFixed(1) + '%', W, yC);
    });
  }

  // drawPie draws the time in each state round a ring, the exam's length in
  // the middle.
  function drawPie(canvasEl, points) {
    if (!canvasEl) return {};
    canvasEl._gazePoints = points;
    remember(canvasEl, function () { if (canvasEl._gazePoints) drawPie(canvasEl, canvasEl._gazePoints); });

    var result = computeTotals(points);
    var totals = result.totals;
    var grandMs = result.grandMs;

    var t = theme(canvasEl);
    var S = canvasEl.clientWidth || 168;
    var ctx = prepare(canvasEl, S, S);
    var cx = S / 2, cy = S / 2, sw = Math.max(12, Math.round(S * 0.11)), r = S / 2 - sw / 2 - 1;

    ctx.lineWidth = sw;
    ctx.strokeStyle = t.track;
    ctx.beginPath();
    ctx.arc(cx, cy, r, 0, 2 * Math.PI);
    ctx.stroke();

    ctx.textAlign = 'center';
    ctx.textBaseline = 'middle';
    if (grandMs === 0) {
      ctx.fillStyle = t.muted;
      ctx.font = t.font(12);
      ctx.fillText('No duration data', cx, cy);
      return { totals: totals, grandMs: grandMs };
    }

    // A hairline gap between parts, when there is more than one.
    var parts = LANES.filter(function (l) { return totals[l.key] > 0; });
    var gap = parts.length > 1 ? 0.02 : 0;
    var start = -Math.PI / 2;
    parts.forEach(function (l) {
      var sweep = (totals[l.key] / grandMs) * 2 * Math.PI;
      ctx.strokeStyle = t.lane[l.key];
      ctx.beginPath();
      ctx.arc(cx, cy, r, start + gap / 2, start + Math.max(gap / 2 + 0.004, sweep - gap / 2));
      ctx.stroke();
      start += sweep;
    });

    ctx.fillStyle = t.fg;
    ctx.font = t.font(Math.round(S * 0.105), 700);
    ctx.fillText(fmtMins(grandMs), cx, cy - 6);
    ctx.fillStyle = t.muted;
    ctx.font = t.font(11);
    ctx.fillText('in total', cx, cy + 13);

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
    paint: paint,
    parseRetinaLog: parseRetinaLog,
    computeTotals: computeTotals,
    summarize: summarize,
    clear: clear,
    drawTimeline: drawTimeline,
    drawPie: drawPie,
    renderAll: renderAll,
  };

})();
