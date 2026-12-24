// Small SVG charts, drawn as strings for x-html. Every label put into an
// SVG string is escaped. Charts are about as wide as a card (W units), and
// scale with it. Used by the analysis page (static/js/analyse.js).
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
  function grid(max, w, h, pad, unit) {
    var s = "";
    for (var i = 0; i <= 3; i++) {
      var y = pad + (h - pad * 2) * (1 - i / 3);
      s += '<line class="grid" x1="30" x2="' + w + '" y1="' + y + '" y2="' + y + '"/>';
      s += '<text x="24" y="' + (y + 4) + '" text-anchor="end">' + fmt(Math.round((max * i) / 3)) + (unit || "") + "</text>";
    }
    return s;
  }

  function svg(w, h, label, body) {
    return '<svg class="chart" viewBox="0 0 ' + w + " " + h + '" role="img" aria-label="' + esc(label) + '">' + body + "</svg>";
  }

  // bars draws vertical bars: each item is {label, parts: [[value, class]], title}.
  function bars(items, w, h, label) {
    var pad = 12;
    var total = function (it) {
      return it.parts.reduce(function (a, p) { return a + p[0]; }, 0);
    };
    var max = niceMax(Math.max.apply(null, items.map(total).concat([1])));
    var cw = (w - 34) / Math.max(1, items.length);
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

  // hbars draws labelled horizontal bars of [label, value, text?] rows; text
  // replaces the value printed after the bar. max fixes the scale.
  function hbars(rows, cls, label, max) {
    var rowH = 24, lw = 130;
    max = max || Math.max.apply(null, rows.map(function (r) { return r[1]; }).concat([1]));
    var s = "";
    rows.forEach(function (r, i) {
      var w = ((W - lw - 56) * r[1]) / max, y = i * rowH;
      s += '<text class="label" x="' + (lw - 8) + '" y="' + (y + rowH / 2 + 4) + '" text-anchor="end">' + esc(clip(r[0], 20)) + "<title>" + esc(r[0]) + "</title></text>";
      s += '<rect class="' + cls + '" x="' + lw + '" y="' + (y + 6) + '" width="' + Math.max(2, w) + '" height="' + (rowH - 12) + '" rx="4"/>';
      s += '<text class="val" x="' + (lw + Math.max(2, w) + 6) + '" y="' + (y + rowH / 2 + 4) + '">' + esc(r[2] != null ? r[2] : fmt(r[1])) + "</text>";
    });
    return svg(W, Math.max(rowH, rows.length * rowH), label, s);
  }

  // pairs draws two bars per row, [label, a, b], on a 0-100 scale: a in
  // clsA above, b in clsB below.
  function pairs(rows, clsA, clsB, label) {
    var rowH = 34, lw = 130, span = W - lw - 50;
    var s = "";
    rows.forEach(function (r, i) {
      var y = i * rowH;
      s += '<text class="label" x="' + (lw - 8) + '" y="' + (y + rowH / 2 + 4) + '" text-anchor="end">' + esc(clip(r[0], 20)) + "<title>" + esc(r[0]) + "</title></text>";
      [[r[1], clsA, 5], [r[2], clsB, 18]].forEach(function (b) {
        if (b[0] == null) return;
        var w = Math.max(2, (span * b[0]) / 100);
        s += '<rect class="' + b[1] + '" x="' + lw + '" y="' + (y + b[2]) + '" width="' + w + '" height="10" rx="3"/>';
        s += '<text class="val small" x="' + (lw + w + 5) + '" y="' + (y + b[2] + 9) + '">' + esc(Math.round(b[0])) + "%</text>";
      });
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
      if (se.dots) {
        se.data.forEach(function (v, i) {
          s += '<circle class="' + se.cls + '" cx="' + x(i) + '" cy="' + y(v) + '" r="3"><title>' + esc((se.titles || [])[i] || v) + "</title></circle>";
        });
      }
    });
    labels.forEach(function (l, i) {
      if (l) s += '<text x="' + x(i) + '" y="' + (h + 12) + '" text-anchor="middle">' + esc(l) + "</text>";
    });
    return { svg: svg(W, h + 16, label, s), x: x, y: y, max: max };
  }

  // donut draws parts [[value, class, name]] round a ring, with a number in
  // the middle.
  function donut(parts, middle, note, label) {
    var total = parts.reduce(function (a, p) { return a + p[0]; }, 0);
    var r = 46, cx = 60, cy = 60, sw = 18, c = 2 * Math.PI * r, at = 0, s = "";
    s += '<circle class="ring" cx="' + cx + '" cy="' + cy + '" r="' + r + '" stroke-width="' + sw + '" fill="none"/>';
    if (total) {
      parts.forEach(function (p) {
        if (!p[0]) return;
        var len = (p[0] / total) * c;
        s += '<circle class="arc ' + p[1] + '" cx="' + cx + '" cy="' + cy + '" r="' + r + '" stroke-width="' + sw + '" fill="none"' +
          ' stroke-dasharray="' + len + " " + (c - len) + '" stroke-dashoffset="' + -at + '" transform="rotate(-90 ' + cx + " " + cy + ')">' +
          "<title>" + esc(p[2] + ": " + fmt(p[0])) + "</title></circle>";
        at += len;
      });
    }
    s += '<text class="big" x="' + cx + '" y="' + (cy + 4) + '" text-anchor="middle">' + esc(middle) + "</text>";
    s += '<text x="' + cx + '" y="' + (cy + 20) + '" text-anchor="middle">' + esc(note) + "</text>";
    var ly = 18;
    parts.forEach(function (p, i) {
      var y = ly + i * 20;
      s += '<rect class="' + p[1] + '" x="140" y="' + (y - 9) + '" width="10" height="10" rx="3"/>';
      s += '<text class="label" x="156" y="' + y + '">' + esc(p[2]) + '</text><text class="val" x="' + (W - 6) + '" y="' + y + '" text-anchor="end">' + fmt(p[0]) +
        (total ? " · " + Math.round((p[0] * 100) / total) + "%" : "") + "</text>";
    });
    return svg(W, Math.max(120, ly + parts.length * 20), label, s);
  }

  // hist draws ten bins of scores in tenths of the total, passed bins in
  // c-pass, with the pass mark dashed and, if given, one candidate's mark.
  function hist(bins, passMark, mark, label) {
    var h = 110, pad = 12, cw = (W - 34) / 10;
    var max = niceMax(Math.max.apply(null, bins.concat([1])));
    var y = function (v) { return pad + (h - pad * 2) * (1 - v / max); };
    var s = grid(max, W, h, pad);
    bins.forEach(function (v, i) {
      var x = 34 + i * cw + 1, pass = i * 10 >= passMark;
      s += '<g class="bar-slot"><title>' + i * 10 + "–" + (i * 10 + 10) + "%: " + v + "</title>";
      s += '<rect class="hit" x="' + (34 + i * cw) + '" y="0" width="' + cw + '" height="' + h + '"/>';
      if (v) s += '<rect class="' + (pass ? "c-pass" : "c-fail") + '" x="' + x + '" y="' + y(v) + '" width="' + (cw - 2) + '" height="' + (y(0) - y(v)) + '" rx="3"/>';
      s += '<text x="' + (x + cw / 2) + '" y="' + (h + 12) + '" text-anchor="middle">' + i * 10 + "</text></g>";
    });
    var px = 34 + (passMark / 10) * cw;
    s += '<line class="mark" x1="' + px + '" x2="' + px + '" y1="' + (pad - 6) + '" y2="' + y(0) + '"/>';
    s += '<text class="val" x="' + (px + 4) + '" y="' + pad + '">Pass ' + esc(Math.round(passMark)) + "%</text>";
    if (mark != null) {
      var mx = 34 + (Math.min(mark, 100) / 10) * cw;
      s += '<line class="you" x1="' + mx + '" x2="' + mx + '" y1="' + (pad + 8) + '" y2="' + y(0) + '"/>';
      s += '<circle class="you" cx="' + mx + '" cy="' + (pad + 8) + '" r="4"/>';
      s += '<text class="val you" x="' + mx + '" y="' + (pad + 26) + '" text-anchor="' + (mark > 70 ? "end" : "start") + '" dx="' + (mark > 70 ? -6 : 6) + '">' + esc(mark) + "%</text>";
    }
    return svg(W, h + 16, label, s);
  }

  // scatter draws points {x, y, title, cls} on 0..xMax by 0..yMax.
  function scatter(points, xMax, yMax, xName, yName, label) {
    var h = 170, pl = 34, pb = 26, pt = 8;
    var x = function (v) { return pl + ((W - pl - 8) * v) / (xMax || 1); };
    var y = function (v) { return pt + (h - pt - pb) * (1 - v / (yMax || 1)); };
    var s = grid(yMax, W, h - pb + pt, pt);
    points.forEach(function (p) {
      s += '<circle class="dot ' + (p.cls || "c-primary") + '" cx="' + x(p.x) + '" cy="' + y(p.y) + '" r="4"><title>' + esc(p.title) + "</title></circle>";
    });
    for (var i = 0; i <= 4; i++) {
      var v = (xMax * i) / 4;
      s += '<text x="' + x(v) + '" y="' + (h - 8) + '" text-anchor="middle">' + fmt(Math.round(v)) + "</text>";
    }
    s += '<text class="small" x="' + (W - 4) + '" y="' + (h - pb + 4) + '" text-anchor="end">' + esc(xName) + " →</text>";
    s += '<text class="small" x="34" y="' + (pt - 1) + '">↑ ' + esc(yName) + "</text>";
    return svg(W, h, label, s);
  }

  // funnel draws steps [[name, n]], each bar as wide as its share of the
  // first, with the share kept from the step before.
  function funnel(steps, label) {
    var rowH = 32, s = "";
    steps.forEach(function (st, i) {
      var bw = Math.max(70, ((W - 10) * st[1]) / Math.max(1, steps[0][1])), x = (W - bw) / 2, y = i * rowH;
      s += '<rect class="c-primary step' + i + '" x="' + x + '" y="' + (y + 4) + '" width="' + bw + '" height="' + (rowH - 12) + '" rx="6"/>';
      s += '<text class="on-bar" x="' + W / 2 + '" y="' + (y + rowH / 2 + 2) + '" text-anchor="middle">' + esc(st[0]) + " · " + fmt(st[1]) + "</text>";
      if (i) {
        var prev = steps[i - 1][1];
        s += '<text x="' + W + '" y="' + (y + 2) + '" text-anchor="end" class="small">' + (prev ? Math.round((st[1] * 100) / prev) : 0) + "% of previous</text>";
      }
    });
    return svg(W, steps.length * rowH, label, s);
  }

  // stack draws one bar of parts [[value, class, name]] across the width.
  function stack(parts, label) {
    var total = parts.reduce(function (a, p) { return a + p[0]; }, 0) || 1, at = 0, s = "";
    parts.forEach(function (p) {
      if (!p[0]) return;
      var w = ((W - 2) * p[0]) / total;
      s += '<rect class="' + p[1] + '" x="' + (1 + at) + '" y="2" width="' + Math.max(1, w - 2) + '" height="22" rx="4"><title>' + esc(p[2]) + "</title></rect>";
      at += w;
    });
    return svg(W, 26, label, s);
  }

  function clip(s, n) {
    s = String(s == null ? "" : s);
    return s.length > n ? s.slice(0, n - 1) + "…" : s;
  }

  window.Charts = {
    W: W, esc: esc, fmt: fmt, clip: clip, niceMax: niceMax, grid: grid, svg: svg,
    bars: bars, hbars: hbars, pairs: pairs, lines: lines, donut: donut, hist: hist,
    scatter: scatter, funnel: funnel, stack: stack,
  };
})(window);
