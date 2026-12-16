// Certificate verification page. Everything the server returns is escaped
// before it goes into the page.
(function () {
  var form = document.getElementById("verify-form");
  if (!form) return;
  var input = document.getElementById("cert-id-input");
  var btn = document.getElementById("verify-btn");
  var resultEl = document.getElementById("verify-result");

  function esc(s) {
    return frappe.utils.escape_html(String(s == null ? "" : s));
  }

  function icons() {
    if (window.feather) window.feather.replace();
  }

  function setBusy(busy) {
    btn.disabled = busy;
    btn.innerHTML = busy ? '<i data-feather="loader"></i> Verifying...' : '<i data-feather="search"></i> Verify';
    icons();
  }

  function metaRow(label, valueHtml) {
    return '<div class="meta-row"><span class="meta-label">' + label + '</span><span class="meta-value">' + valueHtml + "</span></div>";
  }

  function renderNotFound(message) {
    return (
      '<div class="result-meta"><div class="meta-row" style="gap:0.5rem;">' +
      '<span class="meta-label" style="color:#dc3545;display:inline-flex;align-items:center;gap:0.4rem;flex-shrink:0;">' +
      '<i data-feather="x-circle" style="width:15px;height:15px;"></i> Not Found</span>' +
      '<span class="meta-value text-danger">' + esc(message || "Certificate not found.") + "</span>" +
      "</div></div>"
    );
  }

  // Only an uploaded image is shown as a partner logo.
  function logoHtml(c) {
    if (!c.partner_logo || !/^\/uploads\/[A-Za-z0-9._-]+$/.test(c.partner_logo)) return "";
    return (
      '<img src="' + esc(c.partner_logo) + '" alt="' + esc(c.partner_name || "") +
      '" style="max-height:36px;max-width:120px;object-fit:contain;">'
    );
  }

  function renderCard(c) {
    var rows = "";
    rows += metaRow("Certificate ID", '<span style="font-family:monospace;font-size:0.85rem;">' + esc(c.id) + "</span>");
    rows += metaRow("Candidate", esc(c.candidate_name || "—"));
    rows += metaRow("Exam", esc(c.exam_title || "—"));
    if (c.partner_name) rows += metaRow("Issued by", esc(c.partner_name));
    rows += metaRow("Issue Date", esc(c.issue_date || "—"));
    var expiry = '<span class="text-muted">No expiry</span>';
    if (c.expiry_date) {
      expiry = c.is_expired ? '<span class="text-danger">' + esc(c.expiry_date) + "</span>" : esc(c.expiry_date);
    }
    rows += metaRow("Expiry Date", expiry);
    return (
      '<div class="mb-3 d-flex align-items-center gap-3">' +
      '<span class="status-pill ' + (c.is_expired ? "status-failed" : "status-passed") + '">' +
      (c.is_expired ? "Expired" : "Valid Certificate") + "</span>" + logoHtml(c) +
      '</div><div class="result-meta">' + rows + "</div>"
    );
  }

  function verify() {
    var id = input.value.trim();
    if (!id) return;
    setBusy(true);
    resultEl.innerHTML = "";
    frappe.call({
      method: "certificate.verify_certificate",
      args: { cert_id: id },
      silent: true,
      callback: function (r) {
        var msg = r && r.message;
        resultEl.innerHTML = msg && msg.found ? renderCard(msg) : renderNotFound(msg && msg.error);
        setBusy(false);
      },
      error: function (xhr) {
        var msg = (xhr && xhr.responseJSON && xhr.responseJSON.message) || "Something went wrong. Please try again.";
        resultEl.innerHTML = renderNotFound(msg);
        setBusy(false);
      },
    });
  }

  form.addEventListener("submit", function (e) {
    e.preventDefault();
    verify();
  });
  if (input.value.trim()) verify();
})();
