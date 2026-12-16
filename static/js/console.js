// Shell of the studio and admin pages (templates/console.html): the
// light/dark switch, sidebar navigation and a few helpers the sections share.
(function (window, document) {
  "use strict";

  var root = document.documentElement;

  // ---- light / dark --------------------------------------------------------
  // Oat's colours are light-dark(), so color-scheme is all it takes.

  // The page starts light (set in the layout's head) whatever the system uses.
  function isDark() {
    return root.style.colorScheme === "dark";
  }

  // The switch is an item of the account menu, named after the mode it turns on.
  function labelThemeToggle() {
    document.querySelectorAll("[data-theme-toggle]").forEach(function (b) {
      b.textContent = isDark() ? "Light mode" : "Dark mode";
    });
  }

  document.addEventListener("click", function (e) {
    if (!e.target.closest("[data-theme-toggle]")) return;
    var next = isDark() ? "light" : "dark";
    root.style.colorScheme = next;
    try {
      localStorage.setItem("invigil-theme", next);
    } catch (err) {}
    labelThemeToggle();
  });
  document.addEventListener("DOMContentLoaded", labelThemeToggle);

  // ---- dialogs -------------------------------------------------------------

  // <button data-dialog-close> closes the dialog it sits in.
  document.addEventListener("click", function (e) {
    var btn = e.target.closest("[data-dialog-close]");
    if (!btn) return;
    var dlg = btn.closest("dialog");
    if (dlg) dlg.close();
  });

  // ---- sidebar navigation --------------------------------------------------
  //
  // Each link is a real URL. A link into the app that is already open (the
  // studio or the admin page) switches section in place instead, so unsaved
  // work in another section survives: the app hears a `console-nav` event.

  var nav = (window.consoleNav = {
    // mark highlights the open section's link.
    mark: function (section) {
      var app = document.body.dataset.app;
      document.querySelectorAll("a[data-nav]").forEach(function (a) {
        if (a.dataset.nav === app && a.dataset.section === section) a.setAttribute("aria-current", "page");
        else a.removeAttribute("aria-current");
      });
    },
  });

  // The dashboard is a page of its own, with one link.
  document.addEventListener("DOMContentLoaded", function () {
    if (document.body.dataset.app !== "dashboard") return;
    document.querySelectorAll("a[data-home]").forEach(function (a) {
      a.setAttribute("aria-current", "page");
    });
  });

  document.addEventListener("click", function (e) {
    var a = e.target.closest("a[data-nav]");
    if (!a || e.defaultPrevented || e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey) return;
    if (a.dataset.nav !== document.body.dataset.app) return;
    e.preventDefault();
    nav.mark(a.dataset.section);
    window.dispatchEvent(new CustomEvent("console-nav", { detail: a.dataset.section }));
    document.body.removeAttribute("data-sidebar-open");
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
