// Archive and delete, for the admin page and the studio.
//
//   invigil.records.archive(area, kind, name, archived) -> Promise
//   invigil.records.remove(area, kind, name) -> Promise of "deleted",
//     "archived" or "" (nothing was done)
//   invigil.records.archiveMany(area, kind, names, archived) -> Promise
//   invigil.records.removeMany(area, kind, names) -> Promise, as remove
//     (questions only: the server's bulk_ calls)
//
// area is the API the page calls ("admin" or "studio"); kind is one of the
// kinds the server knows (exam, schedule, submission, partner, team,
// certificate_template, category, question, quiz) and name the record's id.
//
// remove asks the server what deleting the record takes with it and shows
// that in a dialog with three ways out: Cancel, Archive instead (unless it
// is archived already) and Delete. Deleting an exam or schedule that has
// attempts needs its name typed first. A record that cannot be deleted
// (candidates paid for it, someone is taking it, it is still in use) says
// why, and only archiving is offered.
(function (window, document) {
  "use strict";

  var esc = function (s) { return invigil.utils.escape_html(String(s == null ? "" : s)); };

  var PLURALS = { question: "questions" };

  var NOUNS = {
    exam: "exam", schedule: "schedule", submission: "submission", partner: "partner", team: "team",
    certificate_template: "certificate template", category: "question category", question: "question", quiz: "quiz",
  };

  function call(area, method, args) {
    return apiCall({ method: area + "." + method, args: args }).then(function (r) { return r.message; });
  }

  function count(n, one, many) {
    return n.toLocaleString("en-IN") + " " + (n === 1 ? one : many);
  }

  // What goes with the record, one line each.
  function losses(kind, im) {
    var out = [];
    if (im.schedules) out.push(count(im.schedules, "schedule", "schedules"));
    if (im.submissions) out.push(count(im.submissions, "submission", "submissions") + " with their answers and proctoring logs");
    if (kind === "submission") out.push("the candidate's answers, messages and proctoring logs");
    if (im.recordings) out.push("the webcam and screen recordings of " + count(im.recordings, "attempt", "attempts"));
    if (im.certificates) out.push(count(im.certificates, "issued certificate", "issued certificates") + ", which will no longer verify");
    if (kind === "category" && im.questions) out.push(count(im.questions, "question", "questions"));
    if (kind === "category" && im.exams) out.push("its place in " + count(im.exams, "exam", "exams") + " that draw questions from it");
    if (kind === "question" && im.exams) out.push((im.many ? "their places in " : "its place in ") + count(im.exams, "exam", "exams"));
    if (kind === "quiz" && im.participants) out.push("the results of " + count(im.participants, "participant", "participants"));
    return out;
  }

  // needsTyping: a delete that takes candidates' attempts is typed out.
  function needsTyping(kind, im) {
    return (kind === "exam" || kind === "schedule") && im.submissions > 0;
  }

  // dialog asks before a delete. many is how many records it is for, when
  // more than one: im is then the bulk impact ({questions, exams,
  // archived}) and the wording is plural.
  function dialog(kind, im, many) {
    return new Promise(function (resolve) {
      var noun = many ? count(many, NOUNS[kind] || kind, PLURALS[kind] || kind + "s") : NOUNS[kind] || kind;
      var typed = needsTyping(kind, im);
      var list = losses(kind, Object.assign({ many: !!many }, im));
      var body = "";
      if (im.blocked) {
        body += '<div role="alert" data-variant="warning">' + esc(im.blocked) + "</div>";
      } else {
        body += list.length
          ? "<p>This removes " + (many ? "them" : "it") + " for good, with:</p><ul>" + list.map(function (l) { return "<li>" + esc(l) + "</li>"; }).join("") + "</ul>"
          : "<p>This removes " + (many ? "them" : "it") + " for good.</p>";
        body += "<p>It cannot be undone." + (im.archived ? "" : many ? " Archive them instead to hide them and keep everything." : " Archive it instead to hide it and keep everything.") + "</p>";
        if (typed) {
          body += '<div data-field><label for="rec-del-confirm">Type <code>' + esc(im.name) + "</code> to delete</label>" +
            '<input id="rec-del-confirm" autocomplete="off" spellcheck="false"></div>';
        }
      }
      var d = document.createElement("dialog");
      d.className = "rec-delete";
      d.setAttribute("aria-labelledby", "rec-del-title");
      d.innerHTML = '<div class="dlg-head"><h3 id="rec-del-title"></h3>' +
        '<button type="button" class="ghost small icon" aria-label="Close" data-r="">&times;</button></div>' +
        '<div class="dlg-body">' + body + "</div>" +
        '<div class="dlg-foot"><button type="button" class="outline push" data-r="">Cancel</button>' +
        (im.archived ? "" : '<button type="button" class="outline" data-r="archive">Archive instead</button>') +
        (im.blocked ? "" : '<button type="button" data-variant="danger" data-r="delete">Delete</button>') + "</div>";
      d.querySelector("h3").textContent = many
        ? "Delete " + noun
        : (im.blocked ? "Cannot delete this " : "Delete this ") + noun + (im.label ? ": " + im.label : "");
      document.body.appendChild(d);

      var del = d.querySelector('[data-r="delete"]');
      var input = d.querySelector("#rec-del-confirm");
      if (del && input) {
        del.disabled = true;
        input.addEventListener("input", function () { del.disabled = input.value.trim() !== im.name; });
        input.addEventListener("keydown", function (e) {
          if (e.key === "Enter" && !del.disabled) { e.preventDefault(); del.click(); }
        });
      }
      var answer = "";
      d.addEventListener("click", function (e) {
        var b = e.target.closest("[data-r]");
        if (!b || b.disabled) return;
        answer = b.dataset.r;
        d.close();
      });
      d.addEventListener("close", function () {
        d.remove();
        resolve(answer);
      });
      d.showModal();
      (input || d.querySelector('[data-r="archive"]') || d.querySelector(".dlg-foot [data-r]")).focus();
    });
  }

  var records = {
    archive: function (area, kind, name, archived) {
      return call(area, "archive", { kind: kind, name: name, archived: archived !== false }).then(function () {
        invigil.show_alert({ message: (archived !== false ? "Archived" : "Unarchived") + " " + (NOUNS[kind] || kind), indicator: "green" }, 4);
      });
    },

    remove: function (area, kind, name) {
      return call(area, "delete_impact", { kind: kind, name: name }).then(function (im) {
        return dialog(kind, im).then(function (answer) {
          if (answer === "archive") return records.archive(area, kind, name, true).then(function () { return "archived"; });
          if (answer !== "delete") return "";
          return call(area, "delete", { kind: kind, name: name }).then(function () {
            invigil.show_alert({ message: "Deleted " + (NOUNS[kind] || kind), indicator: "green" }, 4);
            return "deleted";
          });
        });
      });
    },

    archiveMany: function (area, kind, names, archived) {
      return call(area, "bulk_archive", { kind: kind, names: names, archived: archived !== false }).then(function (r) {
        var plural = count(r.count, NOUNS[kind] || kind, PLURALS[kind] || kind + "s");
        invigil.show_alert({ message: (archived !== false ? "Archived " : "Unarchived ") + plural, indicator: "green" }, 4);
      });
    },

    removeMany: function (area, kind, names) {
      return call(area, "bulk_delete_impact", { kind: kind, names: names }).then(function (b) {
        // What goes with them, in the words of one record's impact: their
        // places in exams; archived only when every one of them is.
        var im = { exams: b.exams, archived: b.archived === b.questions };
        return dialog(kind, im, b.questions).then(function (answer) {
          if (answer === "archive") return records.archiveMany(area, kind, names, true).then(function () { return "archived"; });
          if (answer !== "delete") return "";
          return call(area, "bulk_delete", { kind: kind, names: names }).then(function (r) {
            invigil.show_alert({ message: "Deleted " + count(r.count, NOUNS[kind] || kind, PLURALS[kind] || kind + "s"), indicator: "green" }, 4);
            return "deleted";
          });
        });
      });
    },

    // label is the badge an archived row carries.
    label: function (r) {
      return r && r.archived_via ? "Archived with " + (NOUNS[r.archived_via] || r.archived_via) : "Archived";
    },
  };

  window.invigil = window.invigil || {};
  window.invigil.records = records;
})(window, document);
