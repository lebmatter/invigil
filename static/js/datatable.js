// DataTable is every list of the console: a search box, filters on its
// columns (text, number, date, choice, yes or no), match all or any, sorting,
// hidden columns and pages. Rows come from a source, so one component serves
// lists the server pages and lists loaded whole.
//
//   const t = DataTable(el, { columns, source, state, onChange, onRow, url })
//
// column: { key, label, type, ... }
//   type     "text" | "number" | "date" | "enum" | "bool"
//   value    row => the cell's value (default row[key]); an array for an enum
//            column holding several (drawn as one badge each)
//   text     row => what the cell shows, in place of the formatted value
//   variant  row => draws the cell as a badge of that Oat variant ("" for
//            the plain badge), for a colour that depends on the row
//   sub      row => a second, quieter line under the value
//   href     row => makes the cell a link (a path on this site or http(s))
//   links    row => [{ label, href, button, icon }]: the cell is a row of
//            links (those with no href are left out), drawn as small
//            outline buttons when button is set, with one of the
//            component's icons (such as "certificate") before the label;
//            such a column is not sorted or filtered
//   options  enum: [{ value, label, variant }] or strings, or a function
//            returning them; variant is an Oat badge variant
//   choices  enum: what a filter picks from, when not the options
//   format   number: Intl.NumberFormat options
//   time     date: show the time as well as the day
//   empty    what an empty cell shows (default "—")
//   mono, hidden, quick (a one-click filter button), cls
//   sort     false: the column cannot be sorted
//   ops      the operators a filter on the column may use; [] for none
//
// source: async query => { rows, total } for numbered pages, or
//   { rows, next } for a list read on with "Older" (next is a cursor, empty
//   on the last page). query is { search, match, filters: [{ column, op,
//   value }], sort: { column, dir } | null, page, size, cursor }.
//   source.facets(key, query) may count the rows of each choice;
//   source.single: one filter per column; source.any === false: no match any.
//
// empty is what an empty table says when filtered or searched; nothing,
//   when it is not.
// search: false leaves the search box out, for a source that cannot search.
// view: false leaves out the View menu, and with it hiding columns.
// onRow(row) opens a row: a click, Enter or Space on it.
// rowHref(row) is the address a row opens at: its first cell links there,
//   so a click with Ctrl or Cmd, a middle click or "Copy link" work as on
//   any link, while a plain click still goes through onRow. A row it
//   gives no address ("") has no link and opens only through onRow.
// archive: { is(row), label(row) } gives the table archived rows: they
//   are left out until its "Archived N" button (beside View) is pressed,
//   which shows them alone, each with a badge (label(row), "Archived" by
//   default). The query then carries archived: true. A source says how
//   many rows are archived in its answer's archived; a client source
//   given the same archive works it out. With toggle: false the rows only
//   carry the badge: the list holds archived and live rows together.
// rowMenu(row) => [{ label, danger, run(row) }] puts a "..." button at the
//   end of each row, opening a menu of those actions; danger ones last,
//   after a line. A row given none has no button.
// select: { key(row), actions(rows) } lets rows be ticked: a box at the
//   start of each row and one in the head for every row of the page. While
//   any is ticked a bar above the table says how many, with a button for
//   each of actions(rows) => [{ label, danger, run(rows) }] and Clear. The
//   ticks are of the page shown: a new page, search or filter drops them,
//   as does reload.
// url: true (or a prefix for its parameter names) keeps the search,
//   filters, sort and page in the address while the table is on screen,
//   so a view can be shared and Back returns to the one before.
//
// Everything a row or a filter holds is escaped before it is drawn.
(function (window, document) {
  "use strict";

  // NOFILL keeps browsers and password managers (Chrome, Bitwarden,
  // 1Password, LastPass) out of the list's own inputs: a page with a
  // password field elsewhere (the admin's settings) has them take the search
  // box for a username and fill in an email.
  const NOFILL = 'autocomplete="off" data-bwignore data-1p-ignore data-lpignore="true"';
  const esc = (s) => String(s ?? "").replace(/[&<>"']/g, (c) => "&#" + c.charCodeAt(0) + ";");
  const low = (s) => String(s ?? "").toLowerCase();
  const nil = (v) => v === null || v === undefined || v === "" || (Array.isArray(v) && v.length === 0);
  const list = (v) => (Array.isArray(v) ? v : [v]);

  // The site's time zone: days and times are the site's, not the browser's.
  const zone = () => (window.invigilBoot || {}).timezone || undefined;
  const ISO_DAY = /^\d{4}-\d{2}-\d{2}$/;
  function asDate(v) {
    if (v instanceof Date) return v;
    const s = String(v);
    if (ISO_DAY.test(s)) return null;
    const d = new Date(s.replace(" ", "T"));
    return isNaN(d) ? null : d;
  }
  // dayOf is the site's day (YYYY-MM-DD) of a date or a time.
  function dayOf(v) {
    if (nil(v)) return "";
    const s = String(v);
    if (ISO_DAY.test(s)) return s;
    const d = asDate(v);
    if (!d) return s.slice(0, 10);
    try {
      return new Intl.DateTimeFormat("en-CA", { timeZone: zone(), year: "numeric", month: "2-digit", day: "2-digit" }).format(d);
    } catch (e) {
      return d.toISOString().slice(0, 10);
    }
  }
  const daysAgo = (n) => dayOf(new Date(Date.now() - n * 86400000));

  const range = (cast) => (c, [a, b]) => !nil(c) && (a === "" || cast(c) >= cast(a)) && (b === "" || cast(c) <= cast(b));
  const empty = { empty: ["is empty", "none", (c) => nil(c)], filled: ["is not empty", "none", (c) => !nil(c)] };
  const anyOf = (c, v) => list(c).some((x) => v.includes(String(x)));

  // op: [label, input kind, test(cell, value)]. A date cell is tested as its
  // site day. "does not ..." takes in empty cells.
  const OPS = {
    text: {
      contains: ["contains", "one", (c, v) => low(c).includes(low(v))],
      excludes: ["does not contain", "one", (c, v) => !low(c).includes(low(v))],
      eq: ["is", "one", (c, v) => low(c) === low(v)],
      starts: ["starts with", "one", (c, v) => low(c).startsWith(low(v))],
      ...empty,
    },
    number: {
      between: ["is between", "two", range(Number)],
      gte: ["is at least", "one", (c, v) => !nil(c) && +c >= +v],
      lte: ["is at most", "one", (c, v) => !nil(c) && +c <= +v],
      eq: ["equals", "one", (c, v) => !nil(c) && +c === +v],
      neq: ["does not equal", "one", (c, v) => nil(c) || +c !== +v],
      ...empty,
    },
    date: {
      last: ["in the last", "days", (c, v) => !nil(c) && c > daysAgo(+v) && c <= daysAgo(0)],
      between: ["is between", "two", range(String)],
      eq: ["is on", "one", (c, v) => c === v],
      before: ["is before", "one", (c, v) => !nil(c) && c < v],
      after: ["is after", "one", (c, v) => !nil(c) && c > v],
      ...empty,
    },
    enum: {
      in: ["is any of", "set", (c, v) => !nil(c) && anyOf(c, v)],
      nin: ["is none of", "set", (c, v) => nil(c) || !anyOf(c, v)],
      // One choice, for a list the server filters by a single value.
      is: ["is", "pick", (c, v) => !nil(c) && list(c).map(String).includes(v)],
    },
  };
  OPS.bool = OPS.enum;
  const DEFAULT_OPS = { text: Object.keys(OPS.text), number: Object.keys(OPS.number), date: Object.keys(OPS.date), enum: ["in", "nin"], bool: ["in", "nin"] };
  const TYPE_NAMES = { text: "Text", number: "Number", date: "Date", enum: "Choice", bool: "Yes or no" };
  const blank = (k) => ({ set: [], two: ["", ""], one: "", pick: "", days: "7", none: null })[k];

  const options = (v) => (typeof v === "function" ? v() : v || []).map((o) => (typeof o === "object" ? o : { value: String(o), label: String(o) }));

  function norm(c) {
    const n = { ...c };
    if (n.type === "bool" && !n.options) n.options = [{ value: "true", label: "Yes", variant: "success" }, { value: "false", label: "No" }];
    n.get = c.value || ((r) => r[c.key]);
    n.ops = (c.ops || DEFAULT_OPS[n.type]).filter((o) => OPS[n.type][o]);
    n.sortable = c.sort !== false && !c.links;
    if (c.links) n.ops = [];
    return n;
  }
  const opts = (c) => options(c.options);
  const picks = (c) => (c.choices ? options(c.choices) : opts(c));
  const kind = (c, f) => OPS[c.type][f.op][1];
  const active = (c, f) => {
    if (!c || !OPS[c.type][f.op]) return false;
    const k = kind(c, f), v = f.value;
    if (k === "none") return true;
    if (k === "set") return Array.isArray(v) && v.length > 0;
    if (k === "two") return Array.isArray(v) && v.some((x) => x !== "");
    return v !== "" && v !== null && v !== undefined;
  };

  // A cell's value as a filter or a sort sees it: a date as its site day.
  const cellOf = (c, r) => {
    const v = c.get(r);
    return c.type === "date" ? dayOf(v) : v;
  };

  const DAY_FMT = { day: "numeric", month: "short", year: "numeric" };
  function fmt(c, v) {
    if (nil(v)) return c.empty ?? "—";
    if (c.type === "number") return new Intl.NumberFormat("en-IN", c.format).format(v);
    if (c.type === "date") {
      const d = asDate(v);
      try {
        if (!d) {
          const [y, m, dd] = String(v).split("-");
          return new Date(y, m - 1, dd).toLocaleDateString("en-GB", DAY_FMT);
        }
        const o = c.time ? { ...DAY_FMT, hour: "numeric", minute: "2-digit" } : DAY_FMT;
        return d.toLocaleString("en-GB", { ...o, timeZone: zone() });
      } catch (e) {
        return String(v);
      }
    }
    if (c.options || c.choices) {
      const o = opts(c).concat(picks(c)).find((o) => o.value === String(v));
      if (o) return o.label;
    }
    return String(v);
  }
  function tag(c, v) {
    const o = opts(c).find((o) => o.value === String(v));
    const variant = o?.variant ?? (o ? "" : "secondary");
    return `<span class="badge${variant ? "" : " outline"}"${variant ? ` data-variant="${esc(variant)}"` : ""}>${esc(fmt(c, v))}</span>`;
  }
  // A choice as a filter names it: in the filter's words, where it has its own.
  const choiceLabel = (c, x) => picks(c).find((o) => o.value === String(x))?.label ?? fmt(c, x);
  function said(c, f) {
    const v = f.value, k = kind(c, f);
    if (k === "set") return v.length > 2 ? v.length + " selected" : v.map((x) => choiceLabel(c, x)).join(", ");
    if (k === "pick") return choiceLabel(c, v);
    if (k === "two") return v[0] === "" ? "up to " + fmt(c, v[1]) : v[1] === "" ? "from " + fmt(c, v[0]) : fmt(c, v[0]) + " to " + fmt(c, v[1]);
    if (k === "days") return v + " days";
    if (k === "none") return "";
    return fmt(c, v);
  }
  // safeHref keeps a link on this site or on http(s).
  const safeHref = (h) => (h && /^(\/(?!\/)|https?:\/\/|#)/i.test(String(h)) ? String(h) : "");

  // client is a source over rows already in the browser: rows, or a
  // function that returns them.
  // With archive, the rows are those archived or those not, as q.archived
  // says.
  function client(rows, columns, archive) {
    const cols = columns.map(norm), by = Object.fromEntries(cols.map((c) => [c.key, c]));
    const every = () => (typeof rows === "function" ? rows() : rows) || [];
    const isArch = (r) => !!(archive && archive.is(r));
    const split = archive && archive.toggle !== false;
    let wantArch = false;
    const all = () => (split ? every().filter((r) => isArch(r) === wantArch) : every());
    const text = (c, r) => [c.text ? c.text(r) : list(c.get(r)).map((x) => fmt(c, x)).join(" "), c.sub ? c.sub(r) : ""].join(" ");
    const run = (q, skip) => {
      const s = low(q.search.trim());
      const tests = q.filters.filter((f) => f.column !== skip && by[f.column]).map((f) => {
        const c = by[f.column];
        return (r) => OPS[c.type][f.op][2](cellOf(c, r), f.value);
      });
      return all().filter((r) =>
        (!s || cols.some((c) => low(text(c, r)).includes(s))) &&
        (!tests.length || (q.match === "any" ? tests.some((t) => t(r)) : tests.every((t) => t(r)))));
    };
    const src = async (q) => {
      wantArch = !!q.archived;
      const out = run(q);
      if (q.sort && by[q.sort.column]) {
        const c = by[q.sort.column], m = q.sort.dir === "desc" ? -1 : 1, num = c.type === "number";
        const v = (r) => {
          const x = c.type === "date" ? c.get(r) : cellOf(c, r);
          return Array.isArray(x) ? x.join(", ") : x;
        };
        // Empty cells go last whichever way it is sorted.
        out.sort((a, b) => {
          const x = v(a), y = v(b);
          if (nil(x)) return nil(y) ? 0 : 1;
          if (nil(y)) return -1;
          return m * (num ? x - y : String(x).localeCompare(String(y), undefined, { numeric: true, sensitivity: "base" }));
        });
      }
      const res = { rows: out.slice((q.page - 1) * q.size, q.page * q.size), total: out.length };
      if (split) res.archived = every().filter(isArch).length;
      return res;
    };
    // How many rows have each choice, given the other filters.
    src.facets = async (key, q) => (wantArch = !!q.archived, run(q, key)).reduce((a, r) => {
      list(by[key].get(r)).forEach((x) => { a[x] = (a[x] || 0) + 1; });
      return a;
    }, {});
    return src;
  }

  const P = {
    plus: "M5 12h14M12 5v14", x: "M18 6 6 18M6 6l12 12", filter: "M3 6h18M7 12h10M10 18h4",
    up: "m5 12 7-7 7 7M12 19V5", down: "M12 5v14M19 12l-7 7-7-7", both: "m7 15 5 5 5-5M7 9l5-5 5 5",
    cols: "M4 4h16v16H4zM10 4v16M15 4v16", prev: "m15 18-6-6 6-6", next: "m9 18 6-6-6-6",
    archive: "M3 4h18v4H3zM5 8v11a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8M10 12h4",
    hide: "M3 3l18 18M10.6 5.1A10 10 0 0 1 22 12a13 13 0 0 1-2 2.9M6.6 6.6A13 13 0 0 0 2 12a10 10 0 0 0 15.4 5.4",
    certificate: "M12 15a3 3 0 1 0 6 0a3 3 0 1 0-6 0M13 17.5V22l2-1.5 2 1.5v-4.5M10 19H5a2 2 0 0 1-2-2V7c0-1.1.9-2 2-2h14a2 2 0 0 1 2 2v10a2 2 0 0 1-1 1.73M6 9h12M6 12h3M6 15h2",
  };
  const ic = (n) => `<svg viewBox="0 0 24 24" aria-hidden="true"><path d="${P[n]}"/></svg>`;
  let uid = 0;

  // ---- the address ------------------------------------------------------
  // A filter is column.op.value[,value...], each part escaped, so that a
  // dot or a comma in a value cannot be read as a separator.
  const part = (s) => encodeURIComponent(String(s)).replace(/\./g, "%2E").replace(/,/g, "%2C");
  function parseQuery(search) {
    const out = [];
    String(search).replace(/^\?/, "").split("&").forEach((kv) => {
      if (!kv) return;
      const i = kv.indexOf("=");
      const k = decodeURIComponent((i < 0 ? kv : kv.slice(0, i)).replace(/\+/g, " "));
      out.push([k, i < 0 ? "" : kv.slice(i + 1)]);
    });
    return out;
  }
  const dec = (s) => {
    try {
      return decodeURIComponent(s.replace(/\+/g, " "));
    } catch (e) {
      return "";
    }
  };

  function create(el, { columns, source, state, onChange, onRow, rowHref, url, archive = null, rowMenu = null, select = null, sizes = [20, 50, 100], search = true, view: viewable = true, searchLabel = "Search", empty = "No rows match these filters.", nothing = "Nothing to show yet." }) {
    const id = "dt" + ++uid, cols = columns.map(norm), col = (k) => cols.find((c) => c.key === k);
    const toggle = !!archive && archive.toggle !== false;
    const filterable = cols.filter((c) => c.ops.length);
    const pre = typeof url === "string" ? url : "";
    const base = { search: "", match: "all", filters: [], sort: null, page: 1, size: sizes[0], archived: false, hidden: cols.filter((c) => c.hidden).map((c) => c.key) };
    const S = { ...base, ...state };
    const initial = { ...base, ...state };
    S.filters = (S.filters || []).map((f, i) => ({ ...f, id: f.id || i + 1 }));
    let rows = [], total = 0, next = "", seq = 0, wait, busy, trig = "", shut = ["", 0], cur, failed = false, gone = false;
    // How many rows are archived, as the source last said; the open row
    // menu's row and actions.
    let archivedCount = 0, menuRow = null, menuItems = [];
    // The ticked rows (select), by key, and the actions their bar offers.
    let picked = new Map(), selItems = [];

    el.classList.add("dt", "vstack");
    el.classList.toggle("dt-selectable", !!select);
    const tools = search || filterable.length || viewable || toggle;
    el.innerHTML = `<div class="dt-tools hstack gap-2"${tools ? "" : " hidden"}><input class="find" type="search" id="${id}-q" name="${id}-q" ${NOFILL} placeholder="${esc(searchLabel)}" aria-label="${esc(searchLabel)}"${search ? "" : " hidden"}>
      ${filterable.length ? `<button type="button" class="outline" data-a="add" data-k="add">${ic("filter")}Add filter</button>` : ""}${viewable ? `<button type="button" class="outline" data-a="view" data-k="view">${ic("cols")}View</button>` : ""}${toggle ? `<button type="button" class="outline dt-archived" data-a="archived" aria-pressed="false"></button>` : ""}</div>
      <div class="dt-bar hstack gap-2"></div>${select ? `<div class="dt-selbar hstack gap-2" role="region" aria-label="Selected rows" hidden></div>` : ""}<div class="table" data-spinner="overlay"><table><thead></thead><tbody></tbody></table></div><div class="dt-foot hstack"></div><ot-dropdown><div class="dt-pop" popover></div></ot-dropdown>`;
    const $ = (s) => el.querySelector(s);
    const pop = $(".dt-pop");
    const shown = () => cols.filter((c) => !S.hidden.includes(c.key));
    const live = () => S.filters.filter((f) => active(col(f.column), f));
    const query = () => ({
      search: S.search, match: S.match,
      filters: live().map(({ column, op, value }) => ({ column, op, value })),
      sort: S.sort, page: S.page, size: S.size, archived: !!(toggle && S.archived),
    });
    const anyAllowed = source.any !== false;

    // ---- the address --------------------------------------------------
    const visible = () => el.isConnected && el.getClientRects().length > 0;
    const key = (k) => pre + k;
    function encodeState() {
      const out = [];
      if (S.search) out.push([key("q"), encodeURIComponent(S.search)]);
      live().forEach((f) => {
        const c = col(f.column), k = kind(c, f);
        const vals = k === "none" ? [] : k === "set" || k === "two" ? f.value : [f.value];
        out.push([key("f"), [f.column, f.op].concat(vals).map(part).join(".")]);
      });
      if (S.match === "any" && live().length > 1) out.push([key("any"), "1"]);
      if (S.sort) out.push([key("sort"), part(S.sort.column) + "." + S.sort.dir]);
      if (S.page > 1) out.push([key("page"), String(S.page)]);
      if (S.size !== sizes[0]) out.push([key("size"), String(S.size)]);
      if (toggle && S.archived) out.push([key("archived"), "1"]);
      return out;
    }
    const ours = (k) => ["q", "f", "any", "sort", "page", "size", "archived"].some((x) => key(x) === k);
    function readState(search) {
      const st = { search: "", match: "all", filters: [], sort: initial.sort, page: 1, size: sizes[0], archived: false };
      let mine = false;
      parseQuery(search).forEach(([k, v]) => {
        if (!ours(k)) return;
        mine = true;
        if (k === key("q")) st.search = dec(v).slice(0, 200);
        if (k === key("any")) st.match = "any";
        if (k === key("archived")) st.archived = toggle && v === "1";
        if (k === key("page")) st.page = Math.max(1, parseInt(v, 10) || 1);
        if (k === key("size")) {
          const n = parseInt(v, 10);
          if (sizes.includes(n)) st.size = n;
        }
        if (k === key("sort")) {
          const [c, d] = v.split(".").map(dec);
          st.sort = col(c)?.sortable && (d === "asc" || d === "desc") ? { column: c, dir: d } : null;
        }
        if (k === key("f") && st.filters.length < 20) {
          const p = v.split(".").map(dec), c = col(p[0]);
          if (!c || !c.ops.includes(p[1])) return;
          const kd = OPS[c.type][p[1]][1], vals = p.slice(2);
          const value = kd === "set" ? vals : kd === "two" ? [vals[0] || "", vals[1] || ""] : kd === "none" ? null : vals[0] || "";
          const f = { id: st.filters.length + 1, column: c.key, op: p[1], value };
          if (active(c, f) && !(source.single && st.filters.some((x) => x.column === c.key))) st.filters.push(f);
        }
      });
      // An address with none of ours keeps the table's own starting view.
      if (!mine) return { ...st, filters: initial.filters.map((f) => ({ ...f })), match: initial.match, search: initial.search };
      return st;
    }
    function writeURL(push) {
      if (!url || !visible()) return;
      const keep = parseQuery(location.search).filter(([k]) => !ours(k)).map(([k, v]) => [encodeURIComponent(k), v]);
      const qs = keep.concat(encodeState()).map(([k, v]) => k + "=" + v).join("&");
      const to = location.pathname + (qs ? "?" + qs : "") + location.hash;
      if (to === location.pathname + location.search + location.hash) return;
      history[push ? "pushState" : "replaceState"](history.state, "", to);
    }
    function onPop() {
      if (!url || !visible()) return;
      Object.assign(S, readState(location.search));
      $(`#${id}-q`).value = S.search;
      if (pop.matches(":popover-open")) pop.hidePopover();
      load(true, null);
    }
    if (url && visible()) Object.assign(S, readState(location.search));
    $(`#${id}-q`).value = S.search;

    // ---- drawing ------------------------------------------------------
    // archivedButton shows how many rows are archived, and whether they are
    // what the table shows.
    function archivedButton() {
      const b = toggle && $(".dt-archived");
      if (!b) return;
      b.setAttribute("aria-pressed", S.archived ? "true" : "false");
      b.classList.toggle("on", !!S.archived);
      b.disabled = !S.archived && !archivedCount;
      b.innerHTML = `${ic("archive")}Archived <span class="dt-count">${archivedCount.toLocaleString("en-IN")}</span>`;
      b.title = S.archived ? "Back to the rows in use" : "Show the archived rows";
    }
    function bar() {
      const fs = live(), q = filterable.filter((c) => c.quick && !fs.some((f) => f.column === c.key));
      $(".dt-bar").innerHTML = fs.map((f) => {
        const c = col(f.column), k = kind(c, f);
        const verb = k === "two" && f.value.includes("") ? "is" : OPS[c.type][f.op][0];
        return `<menu class="buttons"><li><button type="button" class="outline" data-a="edit" data-id="${f.id}" data-col="${esc(f.column)}" data-k="f${f.id}"><span>${esc(c.label)} <span class="text-light">${esc(verb)}</span> ${k === "none" ? "" : esc(said(c, f))}</span></button></li><li><button type="button" class="outline icon" data-a="del" data-id="${f.id}" aria-label="Remove ${esc(c.label)} filter">${ic("x")}</button></li></menu>`;
      }).join("")
        + q.map((c) => `<button type="button" class="outline add" data-a="new" data-col="${esc(c.key)}" data-k="q${esc(c.key)}">${ic("plus")}${esc(c.label)}</button>`).join("")
        + (fs.length > 1 && anyAllowed ? `<label><input type="checkbox" role="switch" data-a="match" id="${id}-any"${S.match === "any" ? " checked" : ""}>Match any</label>` : "")
        + (fs.length || S.search ? `<button type="button" class="ghost" data-a="reset">Reset</button>` : "");
    }
    function cell(c, r, open, first) {
      const v = c.get(r);
      let html;
      if (c.links) {
        const ls = c.links(r).map((l) => ({ ...l, href: safeHref(l.href) })).filter((l) => l.href);
        const a = (l) => `<a href="${esc(l.href)}"${l.button ? ` class="button outline small"` : ""}>${P[l.icon] ? ic(l.icon) : ""}${esc(l.label)}</a>`;
        return ls.length ? `<span class="dt-links">${ls.map(a).join("")}</span>` : esc(c.empty ?? "—");
      }
      if (c.variant) {
        const vr = c.variant(r);
        const t = c.text ? c.text(r) : fmt(c, v);
        html = nil(t) ? esc(c.empty ?? "—") : `<span class="badge"${vr ? ` data-variant="${esc(vr)}"` : ""}>${esc(t)}</span>`;
      } else if (c.text) html = esc(c.text(r) || (c.empty ?? "—"));
      else if (nil(v)) html = esc(c.empty ?? "—");
      else if (c.options && (c.type === "enum" || c.type === "bool")) html = `<span class="badges">${list(v).map((x) => tag(c, x)).join("")}</span>`;
      else if (c.mono) html = `<code>${esc(fmt(c, v))}</code>`;
      else html = esc(fmt(c, v));
      const h = c.href ? safeHref(c.href(r)) : "";
      if (h) html = `<a href="${esc(h)}">${html}</a>`;
      // The row's own link; the row, not the link, takes keyboard focus.
      const o = !h && open ? safeHref(open) : "";
      if (o) html = `<a class="dt-open" href="${esc(o)}" tabindex="-1">${html}</a>`;
      if (first && archive && archive.is(r)) {
        html += ` <span class="badge outline dt-arch" data-variant="warning">${esc((archive.label && archive.label(r)) || "Archived")}</span>`;
      }
      const sub = c.sub ? c.sub(r) : "";
      if (!nil(sub)) html = `<span class="dt-main">${html}</span><span class="sub">${esc(sub)}</span>`;
      return html;
    }
    // rowName is what a row's box is called: its first column, as shown.
    const rowName = (cs, r) => {
      const c = cs[0];
      if (!c) return "row";
      return String((c.text ? c.text(r) : fmt(c, c.get(r))) || "row").slice(0, 80);
    };
    // selbar shows how many rows are ticked and what can be done to them,
    // and keeps the head's box in step (ticked, part ticked or not).
    function selbar() {
      if (!select) return;
      const b = $(".dt-selbar"), n = picked.size, all = $("[data-a=pickall]");
      if (all) {
        all.checked = n > 0 && n === rows.length;
        all.indeterminate = n > 0 && n < rows.length;
      }
      b.hidden = !n;
      if (!n) {
        b.innerHTML = "";
        return;
      }
      const rs = [...picked.values()];
      selItems = (select.actions(rs) || []).slice().sort((x, y) => !!x.danger - !!y.danger);
      b.innerHTML = `<strong role="status">${n.toLocaleString("en-IN")} selected</strong>`
        + selItems.map((m, j) => `<button type="button" class="outline small" data-a="selact" data-j="${j}"${m.danger ? ' data-variant="danger"' : ""}>${esc(m.label)}</button>`).join("")
        + `<button type="button" class="ghost small push" data-a="selclear">Clear selection</button>`;
    }
    function grid() {
      const cs = shown(), fs = live(), span = cs.length + (rowMenu ? 1 : 0) + (select ? 1 : 0);
      $("thead").innerHTML = `<tr>${select ? `<th class="dt-sel"><input type="checkbox" data-a="pickall" aria-label="Select every row of this page"${rows.length ? "" : " disabled"}></th>` : ""}${cs.map((c) => {
        const s = S.sort?.column === c.key ? S.sort.dir : "";
        const on = s || fs.some((f) => f.column === c.key);
        const cls = [c.type === "number" ? "num" : "", c.cls || "", on ? "on" : ""].filter(Boolean).join(" ");
        const menu = c.sortable || c.ops.length || (viewable && cs.length > 1);
        return `<th${cls ? ` class="${esc(cls)}"` : ""}${s ? ` aria-sort="${s}ending"` : ""}>${menu ? `<button type="button" class="ghost" data-a="head" data-col="${esc(c.key)}" data-k="h${esc(c.key)}">${esc(c.label)}${c.sortable ? ic(s === "asc" ? "up" : s === "desc" ? "down" : "both") : ""}</button>` : esc(c.label)}</th>`;
      }).join("")}${rowMenu ? `<th class="dt-act"><span class="visually-hidden">Actions</span></th>` : ""}</tr>`;
      const none = (msg, btn) => `<tr><td class="none" colspan="${span}"><p class="text-light">${esc(msg)}</p>${btn}</td></tr>`;
      $("tbody").innerHTML = failed
        ? none("Could not load the data.", `<button type="button" class="outline" data-a="retry">Try again</button>`)
        : rows.map((r, i) => `<tr data-i="${i}"${onRow ? ` class="dt-row" tabindex="0"` : ""}${select && picked.has(select.key(r)) ? ' aria-selected="true"' : ""}>${select ? `<td class="dt-sel"><input type="checkbox" data-a="pick" data-i="${i}" aria-label="Select ${esc(rowName(cs, r))}"${picked.has(select.key(r)) ? " checked" : ""}></td>` : ""}${cs.map((c, j) => {
          const cls = [c.type === "number" ? "num" : "", c.cls || ""].filter(Boolean).join(" ");
          return `<td data-l="${esc(c.label)}"${cls ? ` class="${esc(cls)}"` : ""}>${cell(c, r, j === 0 && rowHref ? rowHref(r) : "", j === 0)}</td>`;
        }).join("")}${rowMenu ? `<td class="dt-act">${(rowMenu(r) || []).length ? `<button type="button" class="ghost small icon" data-a="rowmenu" data-i="${i}" data-k="r${i}" aria-haspopup="menu" aria-label="Actions" title="Actions">&hellip;</button>` : ""}</td>` : ""}</tr>`).join("")
          || none(live().length || S.search ? empty : S.archived ? "Nothing is archived." : nothing, live().length || S.search ? `<button type="button" class="outline" data-a="reset">Reset filters</button>` : "");
      foot();
      archivedButton();
      selbar();
    }
    function foot() {
      const sz = `<label class="hstack gap-2 push">Rows per page<select id="${id}-size" data-a="size">${sizes.map((x) => `<option${x === S.size ? " selected" : ""}>${x}</option>`).join("")}</select></label>`;
      if (mode === "more") {
        $(".dt-foot").innerHTML = `<small class="text-light" role="status">${rows.length.toLocaleString("en-IN")}${next ? "+" : ""} ${rows.length === 1 && !next ? "row" : "rows"}</small>${sz}${next ? `<button type="button" class="outline" data-a="more">Older</button>` : ""}`;
        return;
      }
      const n = Math.max(1, Math.ceil(total / S.size));
      $(".dt-foot").innerHTML = `<small class="text-light" role="status">${total.toLocaleString("en-IN")} ${total === 1 ? "row" : "rows"}</small>${sz}<small>Page ${S.page} of ${n}</small><menu class="buttons"><li><button type="button" class="outline icon" data-a="page" data-v="-1" aria-label="Previous page"${S.page < 2 ? " disabled" : ""}>${ic("prev")}</button></li><li><button type="button" class="outline icon" data-a="page" data-v="1" aria-label="Next page"${S.page >= n ? " disabled" : ""}>${ic("next")}</button></li></menu>`;
    }

    // ---- loading ------------------------------------------------------
    let mode = "pages";
    // load asks the source again. keep stays on the page; how is "push"
    // (a step Back can undo), "replace" or null (the address is left alone).
    async function load(keep, how = "replace", more = false) {
      if (gone) return;
      if (!keep) S.page = 1;
      picked = new Map();
      bar();
      if (how) writeURL(how === "push");
      const n = ++seq, q = query();
      if (more) q.cursor = next;
      onChange?.(q);
      clearTimeout(busy);
      busy = setTimeout(() => $(".table").setAttribute("aria-busy", "true"), 200);
      try {
        const r = await source(q);
        if (n !== seq || gone) return;
        failed = false;
        if (typeof r.archived === "number") archivedCount = r.archived;
        if (r.total === undefined) {
          mode = "more";
          rows = more ? rows.concat(r.rows || []) : r.rows || [];
          next = r.next || "";
          total = rows.length;
        } else {
          mode = "pages";
          rows = r.rows || [];
          total = r.total;
          const last = Math.max(1, Math.ceil(total / S.size));
          if (S.page > last) {
            S.page = last;
            return load(true, how ? "replace" : null);
          }
        }
        grid();
      } catch (e) {
        if (n === seq && !gone) {
          console.error(e);
          failed = true;
          rows = [];
          total = 0;
          grid();
        }
      }
      if (n === seq && !gone) {
        clearTimeout(busy);
        $(".table").removeAttribute("aria-busy");
      }
    }

    // ---- popovers -----------------------------------------------------
    const trigger = () => [...el.querySelectorAll("[data-k]")].find((x) => x.dataset.k === trig);
    function place() {
      const t = trigger();
      if (!t) return;
      const r = t.getBoundingClientRect(), w = pop.offsetWidth, h = pop.offsetHeight;
      pop.style.left = Math.max(8, Math.min(r.left, innerWidth - w - 8)) + "px";
      pop.style.top = (r.bottom + 4 + h <= innerHeight - 8 ? r.bottom + 4 : Math.max(8, r.top - h - 4 > 8 ? r.top - h - 4 : innerHeight - h - 8)) + "px";
    }
    function open(k, html, role = "dialog") {
      if (shut[0] === k && performance.now() - shut[1] < 250) {
        shut = ["", 0];
        return false;
      }
      trig = k;
      pop.setAttribute("role", role);
      pop.setAttribute("aria-label", role === "menu" ? "Column actions" : "Table options");
      S.filters = S.filters.filter((f) => active(col(f.column), f));
      pop.innerHTML = html;
      if (!pop.matches(":popover-open")) pop.showPopover();
      place();
      pop.querySelector("input,select,button")?.focus();
      return true;
    }
    // A press on the button that opened the popover closes it (the browser
    // does, by light dismiss); the click that follows must not open it again.
    const onPress = (e) => {
      const t = e.target.closest?.("[data-k]");
      if (t && el.contains(t) && t.dataset.k === trig && pop.matches(":popover-open")) shut = [trig, performance.now()];
    };
    const onBeforeToggle = (e) => {
      if (e.newState === "closed") {
        // A filter left without a value is dropped, and the address says so.
        const before = S.filters.length;
        S.filters = S.filters.filter((f) => active(col(f.column), f));
        if (S.filters.length !== before) bar();
      }
    };
    const onToggle = (e) => {
      if (e.newState === "closed" && (document.activeElement === document.body || pop.contains(document.activeElement))) trigger()?.focus();
    };
    const onScroll = (e) => {
      if (!pop.contains(e.target) && pop.matches(":popover-open")) place();
    };
    pop.addEventListener("beforetoggle", onBeforeToggle);
    pop.addEventListener("toggle", onToggle);
    window.addEventListener("scroll", onScroll, true);
    window.addEventListener("popstate", onPop);

    const item = (a, d, t, i = "") => `<button type="button" class="ghost" role="menuitem" data-a="${a}" ${d}>${i}${t}</button>`;
    function make(k) {
      const c = col(k);
      // A list the server filters has one filter per column: open that one.
      if (source.single) {
        const had = S.filters.find((f) => f.column === k);
        if (had) return had;
      }
      const op = c.ops[0];
      const f = { id: Math.max(0, ...S.filters.map((f) => f.id)) + 1, column: k, op, value: blank(OPS[c.type][op][1]) };
      S.filters.push(f);
      return f;
    }
    function editor(f) {
      cur = f;
      const c = col(f.column), k = kind(c, f), t = c.type === "text" ? "text" : c.type;
      const field = (i, v, l, after) => {
        const x = `<input id="${id}-v${i}" name="${id}-v${i}" ${NOFILL} data-v="${i}" type="${k === "days" ? "number" : t}"${k === "days" ? ' min="1"' : t === "number" ? ' step="any"' : ""} value="${esc(v)}"${l ? "" : ' aria-label="Value"'}>`;
        const b = l ? `<label for="${id}-v${i}">${l}</label>` : "";
        return l ? `<fieldset class="group">${after ? x + b : b + x}</fieldset>` : x;
      };
      const choice = picks(c);
      const opSelect = c.ops.length > 1
        ? `<label>${esc(c.label)}<select id="${id}-op" data-a="op">${c.ops.map((o) => `<option value="${o}"${o === f.op ? " selected" : ""}>${esc(OPS[c.type][o][0])}</option>`).join("")}</select></label>`
        : `<strong>${esc(c.label)} <span class="text-light">${esc(OPS[c.type][f.op][0])}</span></strong>`;
      pop.innerHTML = `<div class="vstack gap-2">${opSelect}${k === "one" ? field(0, f.value) : k === "days" ? field(0, f.value, "days", 1) : k === "two" ? field(0, f.value[0], "From") + field(1, f.value[1], "To") : ""}${(k === "set" || k === "pick") && choice.length > 7 ? `<input id="${id}-o" name="${id}-o" ${NOFILL} type="search" placeholder="Find" aria-label="Find a choice">` : ""}</div>`
        + (k === "set" ? choice.map((o) => `<label class="item"><input type="checkbox" data-o="${esc(o.value)}"${f.value.includes(o.value) ? " checked" : ""}>${esc(o.label)}<small data-n="${esc(o.value)}"></small></label>`).join("") : "")
        + (k === "pick" ? choice.map((o) => `<label class="item"><input type="radio" name="${id}-pick" data-o="${esc(o.value)}"${f.value === o.value ? " checked" : ""}>${esc(o.label)}<small data-n="${esc(o.value)}"></small></label>`).join("") : "")
        + `<hr><button type="button" class="ghost w-100" data-variant="danger" data-a="del" data-id="${f.id}">Remove filter</button>`;
      place();
      if ((k === "set" || k === "pick") && source.facets) {
        source.facets(c.key, query()).then((n) => pop.querySelectorAll("[data-n]").forEach((x) => { x.textContent = n[x.dataset.n] || 0; })).catch(() => {});
      }
    }
    function edit(k, f) {
      if (!open(k, " ")) return;
      if (!S.filters.includes(f)) S.filters.push(f);
      editor(f);
      (pop.querySelector("[data-v]") || pop.querySelector("input,select")).focus();
      if (active(col(f.column), f)) load(false, "push");
    }
    function view() {
      const s = S.sort, sortable = cols.filter((c) => c.sortable);
      return `${sortable.length ? `<div class="vstack"><label>Sort by<select id="${id}-sort" data-a="sortby"><option value="">Default order</option>${sortable.flatMap((c) => ["asc", "desc"].map((d) => `<option value="${d} ${esc(c.key)}"${s?.column === c.key && s.dir === d ? " selected" : ""}>${esc(c.label)}, ${d}ending</option>`)).join("")}</select></label></div><hr>` : ""}${cols.map((c) => `<label class="item"><input type="checkbox" data-a="col" data-col="${esc(c.key)}"${S.hidden.includes(c.key) ? "" : " checked"}>${esc(c.label)}</label>`).join("")}`;
    }
    function hide(k, on) {
      S.hidden = S.hidden.filter((x) => x !== k);
      if (on && shown().length > 1) S.hidden.push(k);
      grid();
    }

    const act = {
      add() {
        open("add", filterable.map((c) => item("new", `data-col="${esc(c.key)}"`, `${esc(c.label)}<small>${TYPE_NAMES[c.type]}</small>`)).join(""), "menu");
      },
      new(b) {
        const inside = pop.contains(b);
        if (inside) shut = ["", 0];
        const k = inside ? trig : b.dataset.k;
        if (!inside && shut[0] === k && performance.now() - shut[1] < 250) {
          shut = ["", 0];
          return;
        }
        edit(k, make(b.dataset.col));
      },
      edit(b) {
        edit(b.dataset.k, S.filters.find((f) => f.id == b.dataset.id));
      },
      del(b) {
        S.filters = S.filters.filter((f) => f.id != b.dataset.id);
        if (pop.matches(":popover-open")) pop.hidePopover();
        load(false, "push");
      },
      head(b) {
        const k = b.dataset.col, c = col(k), d = `data-col="${esc(k)}"`;
        const sort = c.sortable ? item("sort", d + ' data-v="asc"', "Sort ascending", ic("up")) + item("sort", d + ' data-v="desc"', "Sort descending", ic("down")) + (S.sort?.column === k ? item("sort", d + ' data-v=""', "Clear sort", ic("x")) : "") : "";
        const rest = (c.ops.length ? item("new", d, "Filter this column", ic("filter")) : "") + (viewable && shown().length > 1 ? item("hide", d, "Hide column", ic("hide")) : "");
        open(b.dataset.k, sort + (sort && rest ? "<hr>" : "") + rest, "menu");
      },
      sort(b) {
        S.sort = b.dataset.v ? { column: b.dataset.col, dir: b.dataset.v } : null;
        pop.hidePopover();
        load(false, "push");
      },
      hide(b) {
        pop.hidePopover();
        hide(b.dataset.col, true);
      },
      view() {
        open("view", view());
      },
      archived() {
        S.archived = !S.archived;
        load(false, "push");
      },
      rowmenu(b) {
        menuRow = rows[+b.dataset.i];
        menuItems = (rowMenu(menuRow) || []).slice().sort((x, y) => !!x.danger - !!y.danger);
        const safe = menuItems.filter((m) => !m.danger), danger = menuItems.filter((m) => m.danger);
        const it = (m) => `<button type="button" class="ghost" role="menuitem" data-a="rowact" data-j="${menuItems.indexOf(m)}"${m.danger ? ' data-variant="danger"' : ""}>${esc(m.label)}</button>`;
        open(b.dataset.k, safe.map(it).join("") + (safe.length && danger.length ? "<hr>" : "") + danger.map(it).join(""), "menu");
      },
      selact(b) {
        const m = selItems[+b.dataset.j];
        if (m) m.run([...picked.values()]);
      },
      selclear() {
        picked = new Map();
        grid();
      },
      rowact(b) {
        const m = menuItems[+b.dataset.j], r = menuRow;
        pop.hidePopover();
        if (m && r) m.run(r);
      },
      reset() {
        S.filters = [];
        S.search = "";
        S.match = "all";
        $(`#${id}-q`).value = "";
        load(false, "push");
      },
      retry() {
        load(true, null);
      },
      page(b) {
        S.page += +b.dataset.v;
        load(true, "push");
      },
      more() {
        load(true, null, true);
      },
    };
    const change = {
      pick(t) {
        const r = rows[+t.dataset.i], k = select.key(r);
        if (t.checked) picked.set(k, r);
        else picked.delete(k);
        t.closest("tr").toggleAttribute("aria-selected", t.checked);
        selbar();
      },
      pickall(t) {
        picked = new Map(t.checked ? rows.map((r) => [select.key(r), r]) : []);
        el.querySelectorAll("tbody [data-a=pick]").forEach((x) => {
          x.checked = t.checked;
          x.closest("tr").toggleAttribute("aria-selected", t.checked);
        });
        selbar();
      },
      match(t) {
        S.match = t.checked ? "any" : "all";
        load(false, "push");
        $("[data-a=match]")?.focus();
      },
      op(t) {
        const c = col(cur.column), was = kind(c, cur);
        cur.op = t.value;
        const now = kind(c, cur);
        if (now !== was) cur.value = blank(now);
        editor(cur);
        (pop.querySelector("[data-v]") || $(`#${id}-op`) || pop.querySelector("select")).focus();
        load(false, "replace");
      },
      sortby(t) {
        const [dir, ...k] = t.value.split(" ");
        S.sort = dir ? { column: k.join(" "), dir } : null;
        load(false, "push");
      },
      col(t) {
        hide(t.dataset.col, !t.checked);
        t.checked = !S.hidden.includes(t.dataset.col);
      },
      size(t) {
        S.size = +t.value;
        load(false, "push");
      },
    };
    const later = () => {
      clearTimeout(wait);
      wait = setTimeout(() => load(false, "replace"), 250);
    };
    const onClick = (e) => {
      const b = e.target.closest("button[data-a]");
      if (b && el.contains(b)) return act[b.dataset.a]?.(b);
      if (!onRow) return;
      const tr = e.target.closest("tbody tr[data-i]");
      if (!tr) return;
      const sel = e.target.closest("td.dt-sel");
      if (sel) {
        if (e.target === sel) sel.querySelector("input").click();
        return;
      }
      const row = rows[+tr.dataset.i];
      const mod = e.metaKey || e.ctrlKey || e.shiftKey || e.altKey;
      // The row's link: with a modifier the browser opens it its own way.
      if (e.target.closest("a.dt-open")) {
        if (mod) return;
        e.preventDefault();
        return onRow(row);
      }
      if (e.target.closest("a,button,input,select,label")) return;
      if (mod && rowHref && rowHref(row)) return openNew(rowHref(row));
      onRow(row);
    };
    // A middle click anywhere on a row opens it in a new browser tab.
    const onAux = (e) => {
      if (e.button !== 1 || !rowHref || e.target.closest("a,button,input,select,label,td.dt-sel")) return;
      const tr = e.target.closest("tbody tr[data-i]");
      const href = tr && rowHref(rows[+tr.dataset.i]);
      if (href) openNew(href);
    };
    const openNew = (href) => {
      const h = safeHref(href);
      if (h) window.open(h, "_blank", "noopener");
    };
    const onKey = (e) => {
      if (!onRow || (e.key !== "Enter" && e.key !== " ")) return;
      const tr = e.target.closest?.("tbody tr[data-i]");
      if (!tr || e.target !== tr) return;
      e.preventDefault();
      onRow(rows[+tr.dataset.i]);
    };
    const onChangeEv = (e) => change[e.target.dataset.a]?.(e.target);
    const onInput = (e) => {
      const t = e.target, d = t.dataset;
      if (t.id === id + "-q") {
        S.search = t.value.slice(0, 200);
        later();
      } else if (t.id === id + "-o") {
        pop.querySelectorAll("label.item").forEach((l) => { l.hidden = !low(l.textContent).includes(low(t.value)); });
      } else if (d.o !== undefined && cur) {
        if (kind(col(cur.column), cur) === "pick") cur.value = d.o;
        else cur.value = t.checked ? [...cur.value, d.o] : cur.value.filter((x) => x !== d.o);
        load(false, "replace");
      } else if (d.v !== undefined && pop.contains(t) && cur) {
        if (Array.isArray(cur.value)) cur.value[d.v] = t.value;
        else cur.value = t.value;
        later();
      }
    };
    const onPopKey = (e) => {
      const n = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (e.key === "Enter" && e.target.dataset.v !== undefined) pop.hidePopover();
      if (n && !/select|number|date|radio/.test(e.target.type)) {
        const a = [...pop.querySelectorAll("button,input,select")].filter((x) => x.offsetParent);
        e.preventDefault();
        a[(a.indexOf(e.target) + n + a.length) % a.length]?.focus();
      }
    };
    el.addEventListener("pointerdown", onPress, true);
    el.addEventListener("click", onClick);
    el.addEventListener("auxclick", onAux);
    el.addEventListener("keydown", onKey);
    el.addEventListener("change", onChangeEv);
    el.addEventListener("input", onInput);
    pop.addEventListener("keydown", onPopKey);

    load(true, null);

    return {
      state: S,
      query,
      // selected is the rows ticked; clearSelection unticks them.
      selected: () => [...picked.values()],
      clearSelection() {
        picked = new Map();
        grid();
      },
      // reload asks the source again and stays on the page.
      reload: () => load(true, null),
      // setState replaces the view (search, filters, sort, page) and loads it.
      setState(st) {
        Object.assign(S, { search: "", match: "all", filters: [], page: 1, archived: false }, st);
        S.filters = S.filters.map((f, i) => ({ ...f, id: f.id || i + 1 }));
        $(`#${id}-q`).value = S.search;
        load(true, "replace");
      },
      // sync writes the view into the address, for a table shown again.
      sync: () => writeURL(false),
      destroy() {
        gone = true;
        clearTimeout(wait);
        clearTimeout(busy);
        window.removeEventListener("scroll", onScroll, true);
        window.removeEventListener("popstate", onPop);
        if (pop.matches(":popover-open")) pop.hidePopover();
        el.removeEventListener("pointerdown", onPress, true);
        el.removeEventListener("click", onClick);
        el.removeEventListener("auxclick", onAux);
        el.removeEventListener("keydown", onKey);
        el.removeEventListener("change", onChangeEv);
        el.removeEventListener("input", onInput);
        el.innerHTML = "";
        el.classList.remove("dt", "vstack", "dt-selectable");
      },
    };
  }

  create.client = client;
  create.OPS = OPS;
  create.dayOf = dayOf;
  window.DataTable = create;
  // DataTable.date writes a date (or, with time, a date and time) as the
  // tables do, in the site's time zone, for pages that show the same rows.
  create.date = (v, time) => fmt({ type: "date", time: !!time, empty: "" }, v);
})(window, document);
