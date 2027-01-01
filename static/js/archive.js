// Archive and delete, for the admin page and the studio.
//
//   invigil.records.archive(area, kind, name, archived) -> Promise of
//     "archived", "unarchived" or "" (nothing was done)
//   invigil.records.remove(area, kind, name) -> Promise of "deleted",
//     "archived" or "" (nothing was done)
//   invigil.records.archiveMany(area, kind, names, archived) -> Promise,
//     as archive
//   invigil.records.removeMany(area, kind, names) -> Promise, as remove
//     (questions and question categories: the server's bulk_ calls)
//
// area is the API the page calls ("admin" or "studio"); kind is one of the
// kinds the server knows (exam, schedule, submission, partner, team,
// certificate_template, category, question, quiz) and name the record's id.
//
// Each asks first, in a dialog that says how many records it is for and
// what goes with them, from the server's counts (delete_impact, or
// bulk_delete_impact for many).
//
// remove's dialog has three ways out: Cancel, Archive instead (unless it
// is archived already) and Delete. Deleting an exam or schedule that has
// attempts needs its name typed first. A record that cannot be deleted
// (candidates paid for it, someone is taking it, it is still in use) says
// why, and only archiving is offered.
//
// archive's says what is hidden with the record (an exam's schedules and
// attempts, a category's questions), what stays linked to it unchanged,
// and that nothing is deleted. Unarchive says what comes back with it. A
// record a candidate is taking now cannot be archived: the dialog says so.
(function (window, document) {
  "use strict";

  var esc = function (s) { return invigil.utils.escape_html(String(s == null ? "" : s)); };

  var NOUNS = {
    exam: "exam", schedule: "schedule", submission: "submission", partner: "partner", team: "team",
    certificate_template: "certificate template", category: "question category", question: "question", quiz: "quiz",
    training: "training",
  };
  var PLURALS = { category: "question categories", quiz: "quizzes" };

  function call(area, method, args) {
    return apiCall({ method: area + "." + method, args: args }).then(function (r) { return r.message; });
  }

  function count(n, one, many) {
    return n.toLocaleString("en-IN") + " " + (n === 1 ? one : many);
  }

  // records is "1 exam", "3 question categories".
  function records(kind, n) {
    return count(n, NOUNS[kind] || kind, PLURALS[kind] || (NOUNS[kind] || kind) + "s");
  }

  function list(items) {
    return "<ul>" + items.map(function (l) { return "<li>" + esc(l) + "</li>"; }).join("") + "</ul>";
  }

  // What goes with the record, one line each. im.many: it is for several.
  function losses(kind, im) {
    var its = im.many ? "their" : "its", out = [];
    if (im.schedules) out.push(count(im.schedules, "schedule", "schedules"));
    if (im.submissions) out.push(count(im.submissions, "submission", "submissions") + " with their answers and proctoring logs");
    if (kind === "submission") out.push("the candidate's answers, messages and proctoring logs");
    if (im.recordings) out.push("the webcam and screen recordings of " + count(im.recordings, "attempt", "attempts"));
    if (im.certificates) out.push(count(im.certificates, "issued certificate", "issued certificates") + ", which will no longer verify");
    if (kind === "category" && im.questions) out.push(count(im.questions, "question", "questions"));
    if (kind === "category" && im.exams) out.push(its + " place in " + count(im.exams, "exam", "exams") + " that draw questions from " + (im.many ? "them" : "it"));
    if (kind === "question" && im.exams) out.push(its + " place in " + count(im.exams, "exam", "exams"));
    if (kind === "quiz" && im.participants) out.push("the results of " + count(im.participants, "participant", "participants"));
    if (kind === "training" && im.participants) out.push("the progress and acknowledgements of " + count(im.participants, "learner", "learners"));
    return out;
  }

  // What archiving hides along with the record: what is archived with it,
  // and comes back with it.
  function hidden(kind, im) {
    var out = [];
    if (im.schedules) out.push(count(im.schedules, "schedule", "schedules"));
    if ((kind === "exam" || kind === "schedule") && im.submissions) out.push(count(im.submissions, "submission", "submissions"));
    if (kind === "category" && im.questions) out.push(count(im.questions, "question", "questions"));
    return out;
  }

  // What stays linked to an archived record, unchanged.
  function linked(kind, im) {
    var them = im.many ? "them" : "it", out = [];
    if (im.certificates) out.push(count(im.certificates, "issued certificate", "issued certificates") + ", which still verify");
    if (kind === "partner" && im.exams) out.push(count(im.exams, "exam", "exams") + " of the partner's, not archived");
    if (kind === "team" && im.exams) out.push(count(im.exams, "exam", "exams") + " the team owns, not archived");
    if (kind === "team" && im.questions) out.push(count(im.questions, "question category", "question categories") + " the team owns, not archived");
    if (kind === "certificate_template" && im.exams) out.push(count(im.exams, "exam", "exams") + " that use " + them);
    if (kind === "certificate_template" && im.trainings) out.push(count(im.trainings, "training", "trainings") + " that use " + them);
    if (kind === "category" && im.exams) out.push(count(im.exams, "exam", "exams") + " that draw questions from " + them);
    if (kind === "question" && im.exams) out.push(count(im.exams, "exam", "exams") + " that have " + them + " in their question set");
    if (kind === "quiz" && im.participants) out.push("the results of " + count(im.participants, "participant", "participants"));
    if (kind === "training" && im.participants) out.push("the progress of " + count(im.participants, "learner", "learners") + ", kept as it was");
    return out;
  }

  // needsTyping: a delete that takes candidates' attempts, or learners'
  // training records, is typed out.
  function needsTyping(kind, im) {
    return ((kind === "exam" || kind === "schedule") && im.submissions > 0) || (kind === "training" && im.participants > 0);
  }

  // ask shows a dialog and resolves with the data-r of the button that
  // closed it ("" for Cancel, Close or Escape). o: cls, title, body (HTML),
  // buttons [{ r, label, variant }], and typed, the text to type before
  // the button whose r is "delete" is enabled.
  function ask(o) {
    return new Promise(function (resolve) {
      var d = document.createElement("dialog");
      d.className = "rec-confirm " + o.cls;
      d.setAttribute("aria-labelledby", "rec-dlg-title");
      d.innerHTML = '<div class="dlg-head"><h3 id="rec-dlg-title"></h3>' +
        '<button type="button" class="ghost small icon" aria-label="Close" data-r="">&times;</button></div>' +
        '<div class="dlg-body">' + o.body + "</div>" +
        '<div class="dlg-foot"><button type="button" class="outline push" data-r="">Cancel</button>' +
        o.buttons.map(function (b) {
          return '<button type="button" data-r="' + b.r + '"' + (b.variant === "outline" ? ' class="outline"' : b.variant ? ' data-variant="' + b.variant + '"' : "") + ">" + esc(b.label) + "</button>";
        }).join("") + "</div>";
      d.querySelector("h3").textContent = o.title;
      document.body.appendChild(d);

      var del = d.querySelector('[data-r="delete"]');
      var input = d.querySelector("#rec-del-confirm");
      if (del && input) {
        del.disabled = true;
        input.addEventListener("input", function () { del.disabled = input.value.trim() !== o.typed; });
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
      // The focus starts on the typed name, else the safest button: Archive
      // instead in a delete, the action itself in an archive.
      (input || d.querySelector('[data-r="archive"]') || d.querySelector(".dlg-foot [data-r]")).focus();
    });
  }

  // deleteDialog asks before a delete. many is how many records it is for,
  // when it is for several: im is then the bulk impact, as bulkImpact
  // gives it.
  function deleteDialog(kind, im, many) {
    var noun = NOUNS[kind] || kind;
    var it = many ? "them" : "it";
    var losing = losses(kind, Object.assign({}, im, { many: !!many }));
    var body = "";
    if (im.blocked) {
      body += '<div role="alert" data-variant="warning">' + esc(im.blocked) + "</div>";
    } else {
      body += losing.length ? "<p>This removes " + it + " for good, with:</p>" + list(losing) : "<p>This removes " + it + " for good.</p>";
      body += "<p>It cannot be undone." + (im.archived ? "" : " Archive " + it + " instead to hide " + it + " and keep everything.") + "</p>";
      if (needsTyping(kind, im)) {
        body += '<div data-field><label for="rec-del-confirm">Type <code>' + esc(im.name) + "</code> to delete</label>" +
          '<input id="rec-del-confirm" autocomplete="off" spellcheck="false"></div>';
      }
    }
    var buttons = [];
    if (!im.archived) buttons.push({ r: "archive", label: "Archive instead", variant: "outline" });
    if (!im.blocked) buttons.push({ r: "delete", label: "Delete", variant: "danger" });
    return ask({
      cls: "rec-delete",
      title: many ? "Delete " + records(kind, many) : (im.blocked ? "Cannot delete this " : "Delete this ") + noun + (im.label ? ": " + im.label : ""),
      body: body,
      buttons: buttons,
      typed: im.name,
    });
  }

  // archiveDialog asks before archiving (archived) or bringing back
  // records; many as deleteDialog's.
  function archiveDialog(kind, im, archived, many) {
    var noun = NOUNS[kind] || kind;
    var it = many ? "them" : "it", verb = archived ? "Archive" : "Unarchive";
    var going = hidden(kind, im), staying = linked(kind, Object.assign({}, im, { many: !!many }));
    var body = "", buttons = [], blocked = archived && im.running > 0;
    if (blocked) {
      body = '<div role="alert" data-variant="warning">' + esc(count(im.running, "candidate is", "candidates are")) +
        " taking this now. End the attempts first, or wait until they are over.</div>";
    } else if (archived) {
      body = going.length ? "<p>This hides " + it + " from lists and pickers, with:</p>" + list(going) : "<p>This hides " + it + " from lists and pickers.</p>";
      if (staying.length) body += "<p>Still linked, and unchanged:</p>" + list(staying);
      body += "<p>Nothing is deleted: unarchive " + it + " to bring " + (going.length ? "it all" : it) + " back.</p>";
      buttons.push({ r: "archive", label: verb });
    } else {
      body = going.length ? "<p>This brings " + it + " back to lists and pickers, with:</p>" + list(going) +
        "<p>Any of those archived on their own stay archived.</p>" : "<p>This brings " + it + " back to lists and pickers.</p>";
      if (staying.length) body += "<p>Linked to " + it + ":</p>" + list(staying);
      buttons.push({ r: "archive", label: verb });
    }
    return ask({
      cls: "rec-archive",
      title: many ? verb + " " + records(kind, many) : (blocked ? "Cannot archive this " : verb + " this ") + noun + (im.label ? ": " + im.label : ""),
      body: body,
      buttons: buttons,
    });
  }

  // bulkImpact is a bulk impact ({count, questions, exams, archived}) in
  // the words of one record's: a category's questions are its own; for
  // questions, they are the records themselves.
  function bulkImpact(kind, b) {
    return {
      questions: kind === "category" ? b.questions : 0,
      exams: b.exams,
      archived: b.archived === b.count,
    };
  }

  function archivedAlert(archived, what) {
    invigil.show_alert({ message: (archived ? "Archived " : "Unarchived ") + what, indicator: "green" }, 4);
    return archived ? "archived" : "unarchived";
  }

  var api = {
    archive: function (area, kind, name, archived) {
      archived = archived !== false;
      return call(area, "delete_impact", { kind: kind, name: name }).then(function (im) {
        return archiveDialog(kind, im, archived).then(function (answer) {
          return answer === "archive" ? api.archiveNow(area, kind, name, archived) : "";
        });
      });
    },

    // archiveNow archives without asking: for Archive instead, asked already.
    archiveNow: function (area, kind, name, archived) {
      archived = archived !== false;
      return call(area, "archive", { kind: kind, name: name, archived: archived }).then(function () {
        return archivedAlert(archived, NOUNS[kind] || kind);
      });
    },

    remove: function (area, kind, name) {
      return call(area, "delete_impact", { kind: kind, name: name }).then(function (im) {
        return deleteDialog(kind, im).then(function (answer) {
          if (answer === "archive") return api.archiveNow(area, kind, name, true);
          if (answer !== "delete") return "";
          return call(area, "delete", { kind: kind, name: name }).then(function () {
            invigil.show_alert({ message: "Deleted " + (NOUNS[kind] || kind), indicator: "green" }, 4);
            return "deleted";
          });
        });
      });
    },

    archiveMany: function (area, kind, names, archived) {
      archived = archived !== false;
      return call(area, "bulk_delete_impact", { kind: kind, names: names }).then(function (b) {
        return archiveDialog(kind, bulkImpact(kind, b), archived, b.count).then(function (answer) {
          return answer === "archive" ? api.archiveManyNow(area, kind, names, archived) : "";
        });
      });
    },

    archiveManyNow: function (area, kind, names, archived) {
      return call(area, "bulk_archive", { kind: kind, names: names, archived: archived }).then(function (r) {
        return archivedAlert(archived, records(kind, r.count));
      });
    },

    removeMany: function (area, kind, names) {
      return call(area, "bulk_delete_impact", { kind: kind, names: names }).then(function (b) {
        return deleteDialog(kind, bulkImpact(kind, b), b.count).then(function (answer) {
          if (answer === "archive") return api.archiveManyNow(area, kind, names, true);
          if (answer !== "delete") return "";
          return call(area, "bulk_delete", { kind: kind, names: names }).then(function (r) {
            invigil.show_alert({ message: "Deleted " + records(kind, r.count), indicator: "green" }, 4);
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
  window.invigil.records = api;
})(window, document);
