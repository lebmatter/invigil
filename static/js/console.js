// Shell of the studio and admin pages (templates/console.html): the
// light/dark switch, sidebar navigation and a helper the sections share.
(function (window, document) {
  "use strict";

  var root = document.documentElement;

  document.addEventListener("alpine:init", function () {
    var Alpine = window.Alpine;

    // ---- light / dark ------------------------------------------------------
    // Oat's colours are light-dark(), so color-scheme is all it takes. The
    // page starts light (set in the layout's head) whatever the system uses.
    Alpine.store("theme", {
      dark: root.style.colorScheme === "dark",
      toggle: function () {
        this.dark = !this.dark;
        root.style.colorScheme = this.dark ? "dark" : "light";
        try {
          localStorage.setItem("invigil-theme", root.style.colorScheme);
        } catch (err) {}
      },
    });

    // ---- section navigation -------------------------------------------------
    //
    // The admin page's sections are links in the sidebar, the studio's are the
    // tabs on its page. Each link is a real URL. A link into the app that is
    // already open switches section in place instead, so unsaved
    // work in another section survives: the app hears a `console-nav` event,
    // and sets `section` here to have its link highlighted.
    Alpine.store("nav", {
      app: document.body.dataset.app,
      section: "",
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
          // Oat keeps the open state of the sidebar (small screens) here.
          document.body.removeAttribute("data-sidebar-open");
        },
      };
    });
  });

  // ---- badges --------------------------------------------------------------

  var VARIANTS = {
    success: ["ongoing", "started", "passed", "paid", "published", "active", "valid", "configured", "simple"],
    warning: ["upcoming", "registered", "created", "draft", "pending", "result pending", "medium"],
    danger: ["failed", "terminated", "disabled", "invalid", "not found", "registration cancelled", "not attempted", "hard"],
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
})(window, document);
