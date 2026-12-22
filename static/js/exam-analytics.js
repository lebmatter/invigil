// The charts on the page, by canvas id. Kept out of the component: Alpine
// would wrap them in proxies, which Chart.js cannot work with.
const eaCharts = {};

// The value of a theme colour (a CSS custom property) as a plain colour a
// canvas can use, in the theme on show.
function eaColour(token) {
  const probe = document.createElement('span');
  probe.style.color = `var(${token})`;
  document.body.append(probe);
  const colour = getComputedStyle(probe).color;
  probe.remove();
  return colour;
}

function examAnalyticsApp() {
  const data = window.examAnalyticsData || {};

  return {
    examName: data.examName || '',
    scopeSchedule: data.scheduleName || '',

    // The pane on show: questions, summary, schedules or incidents.
    tab: 'questions',
    // Charts waiting for their pane to be shown, by pane.
    _pendingCharts: {},

    questionStats: [],
    questionStatsLoaded: false,

    summaryData: null,
    summaryLoaded: false,

    scheduleComparison: [],
    scheduleComparisonLoaded: false,

    incidentSummary: null,
    incidentCandidates: [],
    incidentsLoaded: false,

    questionSort: { key: '', asc: true },
    scheduleSort: { key: '', asc: true },
    incidentSort: { key: '', asc: true },

    get sortedQuestions() {
      return this._sortArr(this.questionStats, this.questionSort.key, this.questionSort.asc);
    },

    get sortedSchedules() {
      return this._sortArr(this.scheduleComparison, this.scheduleSort.key, this.scheduleSort.asc);
    },

    get sortedIncidents() {
      return this._sortArr(this.incidentCandidates, this.incidentSort.key, this.incidentSort.asc, (c, k) => {
        if (k === 'webcam') return (c.nowebcam || 0) + (c.nowebcamtimeout || 0);
        if (k === 'face') return (c.noface || 0) + (c.nofacetimeout || 0);
        return c[k] ?? '';
      });
    },

    _sortArr(arr, key, asc, valFn) {
      if (!key) return arr;
      const d = asc ? 1 : -1;
      return [...arr].sort((a, b) => {
        const av = valFn ? valFn(a, key) : (a[key] ?? '');
        const bv = valFn ? valFn(b, key) : (b[key] ?? '');
        if (typeof av === 'number' && typeof bv === 'number') return (av - bv) * d;
        return String(av).localeCompare(String(bv)) * d;
      });
    },

    setSort(sortObj, key) {
      if (sortObj.key === key) {
        sortObj.asc = !sortObj.asc;
      } else {
        sortObj.key = key;
        sortObj.asc = true;
      }
    },

    sortIcon(sortObj, key) {
      if (sortObj.key !== key) return '';
      return sortObj.asc ? ' ▲' : ' ▼';
    },

    init() {
      // Charts are painted in the theme's colours: again when it changes.
      this.$watch('$store.theme.dark', () => this.$nextTick(() => this.redrawCharts()));
      this.loadQuestionStats();
    },

    loadQuestionStats() {
      this.questionStatsLoaded = false;
      frappe.call({
        method: 'analytics.get_question_stats',
        args: { exam_name: this.examName, schedule_name: this.scopeSchedule || null },
        callback: (r) => {
          this.questionStats = (!r.exc && r.message) ? r.message : [];
          this.questionStatsLoaded = true;
        },
      });
    },

    loadSummary() {
      if (this.summaryLoaded) return;
      frappe.call({
        method: 'analytics.get_exam_summary',
        args: { exam_name: this.examName, schedule_name: this.scopeSchedule || null },
        callback: (r) => {
          if (!r.exc && r.message) {
            this.summaryData = r.message;
            this.$nextTick(() => {
              this.whenPaneShown('summary', () => this.renderSummaryCharts());
            });
          }
          this.summaryLoaded = true;
        },
      });
    },

    loadScheduleComparison() {
      if (this.scheduleComparisonLoaded) return;
      frappe.call({
        method: 'analytics.get_schedule_comparison',
        args: { exam_name: this.examName },
        callback: (r) => {
          if (!r.exc && r.message) {
            this.scheduleComparison = r.message;
            this.$nextTick(() => {
              this.whenPaneShown('schedules', () => this.renderScheduleChart());
            });
          }
          this.scheduleComparisonLoaded = true;
        },
      });
    },

    showTab(name) {
      this.tab = name;
      if (name === 'summary') this.loadSummary();
      if (name === 'schedules') this.loadScheduleComparison();
      if (name === 'incidents') this.loadIncidents();
      const draw = this._pendingCharts[name];
      if (draw) {
        delete this._pendingCharts[name];
        this.$nextTick(draw);
      }
    },

    // A chart drawn into a pane that is not on screen has no width, so draw
    // once the pane is showing.
    whenPaneShown(name, draw) {
      if (this.tab === name) this.$nextTick(draw);
      else this._pendingCharts[name] = draw;
    },

    // drawChart puts a Chart.js chart on a canvas, in place of the one there.
    // `config` is a function, so that a redraw reads the colours again.
    drawChart(canvas, config) {
      if (!canvas) return;
      if (!window.Chart) {
        // jsDelivr is blocked on this network; the figures are in the tables.
        canvas.parentNode.textContent = 'The chart could not be loaded.';
        return;
      }
      if (eaCharts[canvas.id]) eaCharts[canvas.id].chart.destroy();
      const { options, ...rest } = config();
      window.Chart.defaults.font.family = getComputedStyle(document.body).fontFamily;
      const text = eaColour('--muted-foreground');
      const grid = eaColour('--border');
      const axis = { ticks: { color: text, precision: 0 }, grid: { color: grid }, border: { color: grid } };
      const chart = new window.Chart(canvas, {
        ...rest,
        options: {
          maintainAspectRatio: false,
          animation: window.matchMedia('(prefers-reduced-motion: reduce)').matches ? false : { duration: 300 },
          color: text,
          ...(rest.type === 'pie' ? {} : { scales: { x: { ...axis, grid: { display: false } }, y: { ...axis, beginAtZero: true } } }),
          ...options,
        },
      });
      eaCharts[canvas.id] = { chart, canvas, config };
    },

    redrawCharts() {
      Object.values(eaCharts).forEach((c) => this.drawChart(c.canvas, c.config));
    },

    // A bar chart of one series.
    drawBars(canvas, name, labels, values, token) {
      this.drawChart(canvas, () => ({
        type: 'bar',
        data: { labels, datasets: [{ label: name, data: values, backgroundColor: eaColour(token), borderRadius: 4, maxBarThickness: 56 }] },
        options: { plugins: { legend: { display: false } } },
      }));
    },

    renderSummaryCharts() {
      const d = this.summaryData;
      if (!d) return;
      if (d.score_distribution) {
        this.drawBars(this.$refs.eaScoreDistChart, 'Candidates', ['0–20%', '20–40%', '40–60%', '60–80%', '80–100%'], [...d.score_distribution], '--primary');
      }
      const parts = [
        ['Passed', d.passed || 0, '--success'],
        ['Failed', d.failed || 0, '--danger'],
        ['Pending Eval', d.pending_eval || 0, '--warning'],
      ].filter(([, n]) => n > 0);
      if (!parts.length) return;
      this.drawChart(this.$refs.eaPassFailChart, () => ({
        type: 'pie',
        data: {
          labels: parts.map(([label, n]) => `${label}: ${n}`),
          datasets: [{ data: parts.map(([, n]) => n), backgroundColor: parts.map(([, , token]) => eaColour(token)), borderColor: eaColour('--card') }],
        },
        options: { plugins: { legend: { position: 'bottom' } } },
      }));
    },

    renderScheduleChart() {
      const list = this.scheduleComparison;
      if (list.length < 2) return;
      const line = (label, key, token) => ({ label, data: list.map((s) => s[key]), borderColor: eaColour(token), backgroundColor: eaColour(token), borderWidth: 2, tension: 0.2 });
      this.drawChart(this.$refs.eaScheduleTrendChart, () => ({
        type: 'line',
        data: {
          labels: list.map((s) => s.start_date_time.substring(0, 10)),
          datasets: [line('Pass Rate (%)', 'pass_rate', '--success'), line('Avg Score', 'avg_score', '--primary')],
        },
        options: { plugins: { legend: { position: 'bottom' } } },
      }));
    },

    loadIncidents() {
      if (this.incidentsLoaded) return;
      frappe.call({
        method: 'analytics.get_incident_stats',
        args: { exam_name: this.examName, schedule_name: this.scopeSchedule || null },
        callback: (r) => {
          if (!r.exc && r.message) {
            this.incidentSummary = r.message.summary;
            this.incidentCandidates = r.message.candidates;
            this.$nextTick(() => {
              this.whenPaneShown('incidents', () => this.renderIncidentChart());
            });
          }
          this.incidentsLoaded = true;
        },
      });
    },

    renderIncidentChart() {
      if (!this.incidentSummary) return;

      const labelMap = {
        tabchange: 'Tab Switch',
        monitorchange: 'Monitor',
        nowebcam: 'No Webcam',
        noface: 'No Face',
        nofacetimeout: 'Face Timeout',
        nowebcamtimeout: 'Webcam Timeout',
        fullscreenexit: 'Fullscreen',
        other: 'Other',
      };
      const byType = this.incidentSummary.by_type || {};
      const entries = Object.entries(byType).filter(([, v]) => v > 0);
      if (!entries.length) return;

      this.drawBars(this.$refs.eaIncidentTypeChart, 'Incidents', entries.map(([k]) => labelMap[k] || k), entries.map(([, v]) => v), '--warning');
    },

    exportIncidentsCsv() {
      const params = new URLSearchParams({ exam_name: this.examName });
      if (this.scopeSchedule) params.set('schedule_name', this.scopeSchedule);
      window.location.href = `/api/analytics/export_incidents_csv?${params}`;
    },

    incidentTypeLabel(type) {
      const labels = {
        tabchange: 'Tab Switch',
        monitorchange: 'Monitor Change',
        nowebcam: 'No Webcam',
        noface: 'No Face',
        nofacetimeout: 'Face Timeout',
        nowebcamtimeout: 'Webcam Timeout',
        fullscreenexit: 'Fullscreen Exit',
        other: 'Other',
      };
      return labels[type] || type;
    },

    difficultyVariant(level) {
      return { Simple: 'success', Medium: 'warning', Hard: 'danger' }[level] || 'secondary';
    },

    // The badge colour (data-variant) for a figure.
    attentionVariant(score) {
      if (score >= 80) return 'success';
      if (score >= 60) return 'warning';
      return 'danger';
    },

    successRateVariant(rate) {
      if (rate >= 70) return 'success';
      if (rate >= 40) return 'warning';
      return 'danger';
    },

    dIndexVariant(d) {
      if (d >= 0.3) return 'success';
      if (d >= 0.1) return 'warning';
      return 'danger';
    },

    dIndexTooltip(d) {
      if (d >= 0.3) return 'Good discriminator';
      if (d >= 0.1) return 'Fair discriminator';
      return 'Poor discriminator — consider reviewing this question';
    },
  };
}
