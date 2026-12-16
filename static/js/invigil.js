// Invigil client runtime.
//
// The page scripts carried over from exampro talk to the server through a
// small set of `frappe.*` helpers. This file provides those helpers on top of
// Invigil's own API, so the page scripts run without Frappe:
//
//   frappe.call({method: "studio.save_exam", args})  ->  POST /api/studio/save_exam
//   frappe.realtime.on("exam_message", fn)           ->  Server-Sent Events
//
// Responses keep the `{message: ...}` envelope.
(function (window, $) {
  "use strict";

  var boot = window.invigilBoot || {};
  var frappe = (window.frappe = window.frappe || {});

  frappe.boot = {};
  frappe.csrf_token = boot.csrf || "";
  frappe.session = {
    user: boot.user || "Guest",
    user_fullname: boot.fullName || "",
  };

  // ---- utils ---------------------------------------------------------------

  var ESC = { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" };

  frappe.utils = {
    escape_html: function (s) {
      return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
        return ESC[c];
      });
    },
  };

  frappe.datetime = {
    // "2026-01-15 10:30:00" or an ISO string -> the user's locale format.
    str_to_user: function (s) {
      if (!s) return "";
      var d = new Date(String(s).replace(" ", "T"));
      return isNaN(d) ? String(s) : d.toLocaleString();
    },
  };

  frappe.ready = function (fn) {
    $(fn);
  };

  function icon(name) {
    if (window.feather && window.feather.icons[name]) {
      return window.feather.icons[name].toSvg({ width: 16, height: 16 });
    }
    return "";
  }

  // ---- alerts and dialogs --------------------------------------------------

  var INDICATOR_ICONS = {
    green: "check-circle",
    red: "alert-octagon",
    orange: "alert-triangle",
    yellow: "alert-triangle",
    blue: "info",
  };

  // frappe.show_alert("text") or frappe.show_alert({message, indicator}, seconds)
  frappe.show_alert = frappe.toast = function (message, seconds) {
    if (typeof message === "string") message = { message: message };
    seconds = seconds || 7;
    if (!$("#dialog-container").length) {
      $('<div id="dialog-container"><div id="alert-container"></div></div>').appendTo("body");
    }
    var indicator = (message.indicator || "blue").toLowerCase();
    var div = $(
      '<div class="alert desk-alert ' + frappe.utils.escape_html(indicator) + '" role="alert">' +
        '<div class="alert-message-container"><div class="alert-title-container">' +
        "<div>" + icon(INDICATOR_ICONS[indicator] || "info") + "</div>" +
        '<div class="alert-message"></div></div>' +
        '<div class="alert-subtitle"></div></div>' +
        '<a class="close" href="#" aria-label="Close">' + icon("x") + "</a></div>"
    );
    // Callers pass short HTML snippets here, as they did with Frappe.
    div.find(".alert-message").html(message.message);
    div.find(".alert-subtitle").text(message.subtitle || "");
    div.hide().appendTo("#alert-container").show();

    function close() {
      div.addClass("out");
      setTimeout(function () {
        div.remove();
      }, 800);
      return false;
    }
    div.find(".close").on("click", close);
    setTimeout(close, Math.max(seconds - 0.8, 1) * 1000);
    return div;
  };

  function modal(title, bodyHtml, buttons) {
    var el = $(
      '<div class="modal fade" tabindex="-1" role="dialog"><div class="modal-dialog"><div class="modal-content">' +
        '<div class="modal-header"><h5 class="modal-title"></h5>' +
        '<button type="button" class="btn-close" data-bs-dismiss="modal" aria-label="Close"></button></div>' +
        '<div class="modal-body msgprint"></div><div class="modal-footer"></div></div></div></div>'
    );
    el.find(".modal-title").text(title);
    el.find(".modal-body").html(bodyHtml);
    var footer = el.find(".modal-footer");
    (buttons || []).forEach(function (b) {
      $('<button type="button" class="btn btn-sm"></button>')
        .addClass(b.cls)
        .text(b.label)
        .on("click", function () {
          b.clicked = true;
          inst.hide();
          if (b.action) b.action();
        })
        .appendTo(footer);
    });
    if (!buttons || !buttons.length) footer.remove();
    el.appendTo("body");
    var inst = new window.bootstrap.Modal(el[0]);
    el.on("hidden.bs.modal", function () {
      inst.dispose();
      el.remove();
    });
    inst.show();
    return { el: el, inst: inst };
  }

  // frappe.msgprint("text") or frappe.msgprint({title, message, indicator})
  frappe.msgprint = function (msg, title) {
    if (typeof msg === "string") msg = { message: msg, title: title };
    msg = msg || {};
    return modal(msg.title || "Message", msg.message || "", []);
  };

  // frappe.confirm(message, onYes, onNo)
  frappe.confirm = function (message, onYes, onNo) {
    var yes = { label: "Yes", cls: "btn-primary", action: onYes };
    var no = { label: "No", cls: "btn-secondary", action: onNo };
    var m = modal("Confirm", message, [no, yes]);
    // Closing the dialog any other way counts as "No".
    m.el.on("hidden.bs.modal", function () {
      if (!yes.clicked && !no.clicked && onNo) onNo();
    });
    return m;
  };

  // ---- API calls -----------------------------------------------------------

  function methodURL(method) {
    if (method.charAt(0) === "/") return method;
    return "/api/" + method.replace(/\./g, "/");
  }

  function errorMessage(xhr) {
    var r = xhr.responseJSON;
    if (r && r.message) return String(r.message);
    if (xhr.status === 0) return "Could not reach the server. Check your connection.";
    return "Something went wrong (" + xhr.status + ").";
  }

  // frappe.call({method, args, callback, error, always, btn, type, silent})
  // Returns a jqXHR, so both `await` and .then/.fail/.always work. It resolves
  // with the `{message: ...}` envelope.
  frappe.call = function (opts) {
    if (typeof opts === "string") opts = { method: opts, args: arguments[1], callback: arguments[2] };
    var type = (opts.type || "POST").toUpperCase();
    var args = opts.args || {};
    var btn = opts.btn ? $(opts.btn) : null;
    if (btn) btn.prop("disabled", true);

    var req = {
      url: opts.url && opts.url.indexOf("/api/method/") !== 0 ? opts.url : methodURL(opts.method),
      type: type,
      dataType: "json",
      headers: { "X-CSRF-Token": frappe.csrf_token },
    };
    if (type === "GET") {
      req.data = args;
    } else {
      req.contentType = "application/json";
      req.data = JSON.stringify(args);
    }

    return $.ajax(req)
      .done(function (data) {
        if (opts.callback) opts.callback(data);
        if (opts.success) opts.success(data);
      })
      .fail(function (xhr) {
        if (xhr.status === 401 && !opts.silent && window.location.pathname !== "/login") {
          window.location.href =
            "/login?redirect-to=" + encodeURIComponent(window.location.pathname + window.location.search);
          return;
        }
        if (!opts.silent) frappe.msgprint({ title: "Error", message: frappe.utils.escape_html(errorMessage(xhr)) });
        if (opts.error) opts.error(xhr);
      })
      .always(function () {
        if (btn) btn.prop("disabled", false);
        if (opts.always) opts.always();
      });
  };

  // ---- realtime (Server-Sent Events) ---------------------------------------
  //
  // Mirrors the bits of Frappe's socket.io client the page scripts use:
  // frappe.realtime.on(event, fn), frappe.realtime.socket.connected and
  // socket.emit("task_subscribe", "quiz:<uuid>"). Delivery is best-effort; the
  // page scripts already poll as a fallback.

  var handlers = {};
  var sources = {};
  var socketHandlers = {};

  var socket = {
    connected: false,
    active: true,
    connect: function () {
      open("user", "/api/events");
    },
    on: function (ev, fn) {
      (socketHandlers[ev] = socketHandlers[ev] || []).push(fn);
      if (ev === "connect" && socket.connected) fn();
    },
    emit: function (ev, room) {
      // Rooms are opened as their own stream, e.g. "quiz:ab12cd34".
      if (ev === "task_subscribe" && typeof room === "string" && room.indexOf("quiz:") === 0) {
        open(room, "/api/events/quiz/" + encodeURIComponent(room.slice(5)));
      }
    },
  };

  function fire(ev) {
    (socketHandlers[ev] || []).forEach(function (fn) {
      fn();
    });
  }

  function open(key, url) {
    if (sources[key] || !window.EventSource) return;
    var es = (sources[key] = new EventSource(url));
    es.onopen = function () {
      socket.connected = true;
      fire("connect");
    };
    es.onerror = function () {
      // EventSource reconnects on its own. A closed stream (e.g. 401) stays closed.
      socket.connected = Object.keys(sources).some(function (k) {
        return sources[k].readyState === 1;
      });
      if (!socket.connected) fire("disconnect");
    };
    es.onmessage = function (e) {
      var msg;
      try {
        msg = JSON.parse(e.data);
      } catch (err) {
        return;
      }
      (handlers[msg.event] || []).forEach(function (fn) {
        fn(msg.data);
      });
    };
  }

  frappe.realtime = {
    socket: socket,
    on: function (event, fn) {
      (handlers[event] = handlers[event] || []).push(fn);
      if (frappe.session.user !== "Guest") socket.connect();
    },
    off: function (event, fn) {
      handlers[event] = (handlers[event] || []).filter(function (f) {
        return fn && f !== fn;
      });
    },
  };

  // ---- page chrome ---------------------------------------------------------

  $(function () {
    if (window.feather) window.feather.replace();

    // Highlight the current section in the navbar.
    var path = window.location.pathname;
    $(".navbar-nav .nav-link[href]").each(function () {
      var href = $(this).attr("href");
      if (href !== "#" && (path === href || path.indexOf(href + "/") === 0)) {
        $(this).closest(".nav-item").addClass("active");
      }
    });

    $("#navbarLogout").on("click", function (e) {
      e.preventDefault();
      frappe.call({
        method: "auth.logout",
        silent: true,
        always: function () {
          window.location.href = "/login";
        },
      });
    });
  });
})(window, window.jQuery);
