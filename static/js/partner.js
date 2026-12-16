// Partner pages: an exam's questions (/partner/exam/<name>) and a schedule's
// candidates (/partner/schedule/<name>). Everything the server sends is put
// on the page as text, never as markup.
document.addEventListener("DOMContentLoaded", function () {
  // ---- exam questions --------------------------------------------------------
  var examEl = document.getElementById("partner-exam");
  if (examEl) {
    var examName = examEl.dataset.exam;
    var catSelect = document.getElementById("question-category");
    var qSelect = document.getElementById("question-select");
    var addBtn = document.getElementById("btn-add-question");

    function setOptions(label, questions) {
      qSelect.textContent = "";
      var first = document.createElement("option");
      first.value = "";
      first.textContent = label;
      qSelect.appendChild(first);
      (questions || []).forEach(function (q) {
        var opt = document.createElement("option");
        opt.value = q.name;
        opt.textContent = q.question + " (" + q.mark + (q.mark === 1 ? " mark)" : " marks)");
        qSelect.appendChild(opt);
      });
    }

    catSelect.addEventListener("change", function () {
      var cat = this.value;
      qSelect.disabled = true;
      addBtn.disabled = true;
      if (!cat) {
        setOptions("— Select question —");
        return;
      }
      setOptions("— loading —");
      frappe.call({
        method: "partner.get_questions_by_category",
        args: { exam_name: examName, category: cat },
        callback: function (r) {
          var list = r.message || [];
          setOptions(list.length ? "— Select question —" : "— No questions to add —", list);
          qSelect.disabled = !list.length;
        },
        error: function () {
          setOptions("— Select question —");
        },
      });
    });

    qSelect.addEventListener("change", function () {
      addBtn.disabled = !this.value;
    });

    addBtn.addEventListener("click", function () {
      if (!qSelect.value) return;
      addBtn.disabled = true;
      frappe.call({
        method: "partner.add_question_to_exam",
        args: { exam_name: examName, question_name: qSelect.value },
        callback: function () {
          frappe.show_alert({ message: "Question added.", indicator: "green" });
          setTimeout(function () {
            location.reload();
          }, 800);
        },
        error: function () {
          addBtn.disabled = false;
        },
      });
    });

    document.querySelectorAll(".btn-remove-question").forEach(function (btn) {
      btn.addEventListener("click", function () {
        if (!confirm("Remove this question from the exam?")) return;
        btn.disabled = true;
        frappe.call({
          method: "partner.remove_question_from_exam",
          args: { exam_name: examName, question_name: btn.dataset.name },
          callback: function (r) {
            var row = btn.closest("tr");
            if (row) row.remove();
            var total = document.getElementById("question-total");
            if (total && r.message) total.textContent = r.message.total;
            frappe.show_alert({ message: "Question removed.", indicator: "orange" });
          },
          error: function () {
            btn.disabled = false;
          },
        });
      });
    });
  }

  // ---- schedule ---------------------------------------------------------------
  var schedEl = document.getElementById("partner-schedule");
  if (schedEl) {
    var scheduleName = schedEl.dataset.schedule;

    var addCands = document.getElementById("btn-add-candidates");
    if (addCands) {
      addCands.addEventListener("click", function () {
        var emailList = document.getElementById("email-list").value;
        if (!emailList.trim()) return;
        addCands.disabled = true;
        frappe.call({
          method: "partner.add_candidates",
          args: { schedule_name: scheduleName, email_list: emailList },
          callback: function (r) {
            addCands.disabled = false;
            var res = r.message || {};
            var parts = [(res.added || 0) + " added"];
            if (res.duplicates) parts.push(res.duplicates + " already registered");
            var unknown = res.invalid_users || [];
            if (unknown.length) parts.push("no account for: " + unknown.join(", "));

            var note = document.createElement("div");
            note.className = "alert " + (unknown.length ? "alert-warning" : "alert-success");
            note.textContent = parts.join(" · ");
            var box = document.getElementById("add-result");
            box.textContent = "";
            box.appendChild(note);
            if (res.added && !unknown.length) {
              setTimeout(function () {
                location.reload();
              }, 1200);
            }
          },
          error: function () {
            addCands.disabled = false;
          },
        });
      });
    }

    var certBtn = document.getElementById("btn-send-certs");
    if (certBtn) {
      certBtn.addEventListener("click", function () {
        if (!confirm("Send certificates to all passing candidates?")) return;
        certBtn.disabled = true;
        frappe.call({
          method: "partner.send_certificates",
          args: { schedule_name: scheduleName },
          callback: function (r) {
            certBtn.disabled = false;
            var res = r.message || {};
            frappe.msgprint({
              title: "Certificates",
              message: (res.issued || 0) + " issued, " + (res.emailed || 0) + " emailed.",
            });
          },
          error: function () {
            certBtn.disabled = false;
          },
        });
      });
    }
  }
});
