// My exams (templates/pages/my_exams.html): the upcoming and finished exams
// in one table, in pages, with no search, filters or column menu. The rows
// come with the page.
(function () {
  "use strict";

  const el = document.querySelector("[data-my-exams-table]");
  const data = document.getElementById("myExamRows");
  if (!el || !data) return;
  const rows = JSON.parse(data.textContent || "[]");

  const columns = [
    { key: "exam", label: "Exam", type: "text", ops: [], sub: (r) => (r.flexible ? "Flexible" : "") },
    { key: "when", label: "When", type: "date", time: true, ops: [] },
    { key: "status", label: "Status", type: "text", ops: [], variant: (r) => r.variant },
    {
      key: "open", label: "", type: "text",
      links: (r) => [
        { label: "Result", href: r.result },
        { label: "Certificate", href: r.certificate },
        { label: "Leaderboard", href: r.leaderboard },
      ],
      empty: "",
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
