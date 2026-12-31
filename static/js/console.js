// Shell of the studio and admin pages (templates/console.html): the
// light/dark switch, section navigation and a helper the sections share.
(function (window, document) {
  "use strict";

  var root = document.documentElement;

  document.addEventListener("alpine:init", function () {
    var Alpine = window.Alpine;

    // ---- light / dark ------------------------------------------------------
    // Oat's colours are light-dark(), so color-scheme is all it takes. The
    // page starts in the visitor's choice or the site's default theme (set
    // in the layout's head); data-theme picks the logo for it.
    Alpine.store("theme", {
      dark: root.style.colorScheme === "dark",
      toggle: function () {
        this.dark = !this.dark;
        root.style.colorScheme = this.dark ? "dark" : "light";
        root.dataset.theme = root.style.colorScheme;
        try {
          localStorage.setItem("invigil-theme", root.style.colorScheme);
        } catch (err) {}
      },
    });

    // ---- section navigation -------------------------------------------------
    //
    // The admin page's sections are links in the header's Admin menu, the studio's are the
    // tabs on its page. Each link is a real URL. A link into the app that is
    // already open switches section in place instead, so unsaved
    // work in another section survives: the app hears a `console-nav` event,
    // and sets `section` here to have its link highlighted.
    Alpine.store("nav", {
      app: document.body.dataset.app,
      section: "",
    });

    // Keep the current link in view on a narrow tab strip, including deep links.
    Alpine.effect(function () {
      var section = Alpine.store("nav")?.section;
      if (!section) return;
      Alpine.nextTick(function () {
        var tabs = document.querySelector(".studio-tabs");
        var link = tabs && tabs.querySelector("[aria-current=page]");
        if (!link || tabs.scrollWidth <= tabs.clientWidth) return;
        var item = link.getBoundingClientRect();
        var strip = tabs.getBoundingClientRect();
        if (item.left < strip.left) tabs.scrollLeft += item.left - strip.left;
        if (item.right > strip.right) tabs.scrollLeft += item.right - strip.right;
      });
    });

    // <a data-nav="studio" data-section="exams" x-bind="navLink">
    Alpine.bind("navLink", function () {
      return {
        ":aria-current": function () {
          var nav = this.$store.nav;
          var d = this.$el.dataset;
          return d.nav === nav.app && d.section === nav.section && "page";
        },
        "@click": function (e) {
          var d = this.$el.dataset;
          if (e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
          if (d.nav !== this.$store.nav.app) return;
          e.preventDefault();
          this.$store.nav.section = d.section;
          this.$dispatch("console-nav", d.section);
          // A link in the header's menu closes the menu.
          var menu = this.$el.closest("[popover]");
          if (menu && menu.matches(":popover-open")) menu.hidePopover();
        },
      };
    });
  });

  // Both exam editors use the same required fields. The footer points to
  // the first missing field even if another tab is currently visible.
  window.examRequirement = function (form) {
    if (!String(form.title || "").trim()) return "title";
    if (!(form.duration >= 1)) return "duration";
    if (!String(form.description || "").replace(/<[^>]*>|&nbsp;/gi, "").trim()) return "description";
    return "";
  };

  window.focusExamField = function (dialog, form) {
    var field = dialog.querySelector('[data-required="' + window.examRequirement(form) + '"]');
    if (!field) return;
    // Alpine can defer x-show until after the DOM update. Wait for the
    // details panel to have a layout box before moving focus into it.
    if (field.getClientRects().length) {
      field.focus();
      return;
    }
    var observer = new ResizeObserver(function () {
      if (field.getClientRects().length) {
        observer.disconnect();
        field.focus();
      }
    });
    observer.observe(field);
    dialog.addEventListener("close", function () { observer.disconnect(); }, { once: true });
  };

  // ---- badges --------------------------------------------------------------

  var VARIANTS = {
    success: ["ongoing", "started", "passed", "paid", "published", "active", "valid", "configured", "sent"],
    info: ["upcoming", "registered"],
    warning: ["created", "draft", "pending", "result pending"],
    danger: ["failed", "terminated", "disabled", "invalid", "not found", "registration cancelled", "not attempted"],
  };

  // statusVariant picks the badge colour for a status word; anything it does
  // not know is shown in the neutral style.
  window.statusVariant = function (status) {
    var s = String(status || "").toLowerCase();
    for (var v in VARIANTS) {
      if (VARIANTS[v].indexOf(s) !== -1) return v;
    }
    return "secondary";
  };

  // examRules gives an exam form its auto-termination rules
  // (models.ProctorRules): src's where it has them, else the defaults.
  var EXAM_RULE_DEFAULTS = {
    monitor_change_terminate: false, max_monitor_changes: 3,
    fullscreen_exit_terminate: false, max_fullscreen_exits: 5,
    no_webcam_terminate: true, no_webcam_seconds: 60,
    no_face_terminate: true, no_face_seconds: 60,
  };
  window.examRules = function (src) {
    var out = {};
    Object.keys(EXAM_RULE_DEFAULTS).forEach(function (k) {
      out[k] = src && src[k] !== undefined && src[k] !== null ? src[k] : EXAM_RULE_DEFAULTS[k];
    });
    return out;
  };

  // An exam form's paper: how many of the exam's questions each candidate
  // gets (question_subset, 0 = all). examPoolOf(src) remembers what a saved
  // exam holds, as examForm._pool; examPaper's methods, mixed into a page
  // that has an examForm, work out the rest. Saving draws the questions
  // again when the categories change, so until then the exam will hold what
  // the categories ask for.
  function categoryKey(rows) {
    return JSON.stringify((rows || []).filter(function (r) { return r.question_category; }).map(function (r) {
      return [r.question_category, Number(r.no_of_questions) || 0, Number(r.mark_per_question) || 0];
    }));
  }
  window.examPoolOf = function (src) {
    return { settings: categoryKey(src.select_questions), added: src.added_questions || 0 };
  };
  window.examPaper = {
    // examPool is how many questions the exam holds, or will once saved.
    examPool: function () {
      var f = this.examForm, p = f._pool;
      if (p && p.settings === categoryKey(f.select_questions)) return p.added;
      return f.select_questions.reduce(function (sum, r) {
        return sum + (r.question_category ? Number(r.no_of_questions) || 0 : 0);
      }, 0);
    },
    // examSubsetOn says each candidate gets only some of the questions.
    examSubsetOn: function () {
      var f = this.examForm;
      return f.randomize_questions && f.question_subset > 0 && f.question_subset < this.examPool();
    },
    examSubsetValue: function () {
      return this.examSubsetOn() ? this.examForm.question_subset : this.examPool();
    },
    setExamSubset: function (input) {
      var n = parseInt(input.value, 10), pool = this.examPool();
      this.examForm.question_subset = n > 0 && n < pool ? n : 0;
      input.value = this.examSubsetValue();
    },
    // examMarksDiffer says the categories ask for questions of more than
    // one mark, which a subset does not allow.
    examMarksDiffer: function () {
      var marks = {};
      this.examForm.select_questions.forEach(function (r) {
        if (r.question_category) marks[Number(r.mark_per_question) || 0] = true;
      });
      return Object.keys(marks).length > 1;
    },
    // examPaperMarks is what one paper is worth when the categories say.
    examPaperMarks: function () {
      var rows = this.examForm.select_questions.filter(function (r) { return r.question_category; });
      if (!this.examSubsetOn()) {
        return rows.reduce(function (sum, r) { return sum + (Number(r.no_of_questions) || 0) * (Number(r.mark_per_question) || 0); }, 0);
      }
      return rows.length ? this.examForm.question_subset * (Number(rows[0].mark_per_question) || 0) : 0;
    },
  };
})(window, document);
