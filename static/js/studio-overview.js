// The studio overview (templates/pages/studio_overview.html): the
// Analysis stat strip, switched between periods in the page, and the
// evaluator's queue. The numbers come from the analysis package as
// window.overviewData. The charts are on the analysis page (/analyse).
(function (window) {
  "use strict";

  function fmt(n) {
    return Number(n || 0).toLocaleString("en-IN");
  }

  document.addEventListener("alpine:init", function () {
    window.Alpine.data("studioOverview", function () {
      var d = window.overviewData || {};
      return {
        period: "7d",
        fmt: fmt,

        act: function () {
          return (d.activity || []).find(function (a) { return a.key === this.period; }, this) || {};
        },
        passRate: function () {
          var a = this.act(), n = (a.passed || 0) + (a.failed || 0);
          return n ? Math.round((a.passed * 100) / n) : -1;
        },
        evaluated: function () {
          var a = this.act();
          return (a.passed || 0) + (a.failed || 0);
        },
        evals: function () {
          return d.eval || { queue: [] };
        },
      };
    });
  });
})(window);
