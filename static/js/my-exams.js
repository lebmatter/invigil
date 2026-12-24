// My exams (templates/pages/my_exams.html): the upcoming and finished exams
// in one table, in pages, with no search, filters or column menu. The rows
// come with the page.
(function () {
  "use strict";

  const el = document.querySelector("[data-my-exams-table]");
  const data = document.getElementById("myExamRows");
  if (!el || !data) return;
  const rows = JSON.parse(data.textContent || "[]");
  const fmt = (n) => new Intl.NumberFormat("en-IN", { maximumFractionDigits: 2 }).format(n);

  const columns = [
    { key: "exam", label: "Exam", type: "text", ops: [], sub: (r) => (r.flexible ? "Flexible" : "") },
    { key: "when", label: "When", type: "date", time: true, ops: [] },
    { key: "status", label: "Status", type: "text", ops: [], variant: (r) => r.variant },
    {
      // The marks, linked to the scorecard; a paper with no published score
      // may still have a scorecard to open.
      key: "marks", label: "Marks", type: "number", ops: [],
      text: (r) => (r.marks != null ? `${fmt(r.marks)} / ${r.out_of}` : r.result ? "View" : ""),
      href: (r) => r.result,
    },
    {
      key: "rank", label: "Leaderboard", type: "number", ops: [],
      value: (r) => r.rank || null,
      text: (r) => (r.rank ? "#" + r.rank : r.leaderboard ? "Not ranked" : ""),
      href: (r) => r.leaderboard,
    },
    {
      key: "certificate", label: "Certificate", type: "text", empty: "",
      links: (r) => [{ label: "Certificate", href: r.certificate, button: true, icon: "certificate" }],
    },
  ];

  DataTable(el, {
    columns,
    source: DataTable.client(rows, columns),
    search: false,
    view: false,
    sizes: [10, 25, 50],
    url: true,
    nothing: "No upcoming or finished exams yet.",
  });
})();
