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

    _summaryChartRendered: false,
    _schedulesChartRendered: false,

    incidentSummary: null,
    incidentCandidates: [],
    incidentsLoaded: false,
    _incidentChartRendered: false,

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

    // The chart library swaps its svg for a copy for the 250ms of an
    // animation. A redraw in that time (its ResizeObserver, when the pane
    // changes size) tries to remove the svg that is not there and throws.
    // This clears whatever is on show first, so the redraw starts clean.
    makeChart(el, options) {
      const chart = new window["frappe-charts"].Chart(el, options);
      const makeChartArea = chart.makeChartArea;
      chart.makeChartArea = function () {
        if (this.svg && this.svg.parentNode !== this.container) {
          this.container.querySelectorAll('svg.frappe-chart').forEach((svg) => svg.remove());
          this.svg = null;
        }
        return makeChartArea.call(this);
      };
      return chart;
    },

    renderSummaryCharts() {
      if (this._summaryChartRendered || !this.summaryData) return;
      this._summaryChartRendered = true;

      const distEl = this.$refs.eaScoreDistChart;
      if (distEl && this.summaryData.score_distribution) {
        distEl.innerHTML = '';
        this.makeChart(distEl, {
          data: {
            labels: ['0–20%', '20–40%', '40–60%', '60–80%', '80–100%'],
            datasets: [{ name: 'Candidates', values: this.summaryData.score_distribution }],
          },
          type: 'bar',
          colors: ['#f5c344'],
          height: 220,
        });
      }

      const pfEl = this.$refs.eaPassFailChart;
      if (pfEl) {
        const allLabels = ['Passed', 'Failed', 'Pending Eval'];
        const allValues = [
          this.summaryData.passed || 0,
          this.summaryData.failed || 0,
          this.summaryData.pending_eval || 0,
        ];
        const labels = allLabels.filter((_, i) => allValues[i] > 0);
        const values = allValues.filter(v => v > 0);
        if (values.length > 0) {
          pfEl.innerHTML = '';
          this.makeChart(pfEl, {
            data: { labels, datasets: [{ values }] },
            type: 'pie',
            colors: ['#1b5e20', '#b71c1c', '#e67700'],
            height: 220,
          });
        }
      }
    },

    renderScheduleChart() {
      if (this._schedulesChartRendered || this.scheduleComparison.length < 2) return;
      this._schedulesChartRendered = true;

      const el = this.$refs.eaScheduleTrendChart;
      if (!el) return;

      el.innerHTML = '';
      this.makeChart(el, {
        data: {
          labels: this.scheduleComparison.map(s => s.start_date_time.substring(0, 10)),
          datasets: [
            { name: 'Pass Rate (%)', values: this.scheduleComparison.map(s => s.pass_rate) },
            { name: 'Avg Score', values: this.scheduleComparison.map(s => s.avg_score) },
          ],
        },
        type: 'line',
        colors: ['#1b5e20', '#0c63e4'],
        height: 240,
      });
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
      if (this._incidentChartRendered || !this.incidentSummary) return;
      this._incidentChartRendered = true;

      const el = this.$refs.eaIncidentTypeChart;
      if (!el) return;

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

      el.innerHTML = '';
      this.makeChart(el, {
        data: {
          labels: entries.map(([k]) => labelMap[k] || k),
          datasets: [{ name: 'Incidents', values: entries.map(([, v]) => v) }],
        },
        type: 'bar',
        colors: ['#e67700'],
        height: 220,
      });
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
