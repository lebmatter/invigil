// Invigil client runtime.
//
// The page scripts carried over from exampro talk to the server through a
// small set of `frappe.*` helpers. This file provides those helpers on top of
// Invigil's own API, so the page scripts run without Frappe:
//
//   frappe.call({method: "studio.save_exam", args})  ->  POST /api/studio/save_exam
//   frappe.realtime.on("exam_message", fn)           ->  Server-Sent Events
//
// Responses keep the `{message: ...}` envelope. Nothing here writes to the
// page: alerts, dialogs and the navbar are Alpine (store "ui", data "siteNav").
(function (window, document) {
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
    if (document.readyState === "loading") document.addEventListener("DOMContentLoaded", fn);
    else fn();
  };

  function icon(name) {
    if (window.feather && window.feather.icons[name]) {
      return window.feather.icons[name].toSvg({ width: 16, height: 16 });
    }
    return "";
  }

  // ---- alerts and dialogs --------------------------------------------------
  //
  // Alerts and dialogs are state, not markup: they sit in the Alpine store
  // "ui" and the layouts draw them (the "ui" templates in base.html and
  // console.html).

  var INDICATOR_ICONS = {
    green: "check-circle",
    red: "alert-octagon",
    orange: "alert-triangle",
    yellow: "alert-triangle",
    blue: "info",
  };

  var TOAST_VARIANTS = { green: "success", red: "danger", orange: "warning", yellow: "warning" };

  var seq = 0;

  var ui = {
    alerts: [],
    dialogs: [],
    closeIcon: "",

    closeAlert: function (a) {
      var self = this;
      a.out = true;
      setTimeout(function () {
        self.alerts = self.alerts.filter(function (x) {
          return x.id !== a.id;
        });
      }, 800);
    },

    // open runs when a dialog's element is drawn.
    open: function (el) {
      if (el.showModal) el.showModal();
      else new window.bootstrap.Modal(el).show();
    },

    // hide closes a dialog's element; closed() follows from its event.
    hide: function (el) {
      if (el.close) el.close();
      else window.bootstrap.Modal.getInstance(el).hide();
    },

    pick: function (d, b, el) {
      b.clicked = true;
      this.hide(el);
      if (b.action) b.action();
    },

    closed: function (d, el) {
      var inst = !el.close && window.bootstrap.Modal.getInstance(el);
      if (inst) inst.dispose();
      this.dialogs = this.dialogs.filter(function (x) {
        return x.id !== d.id;
      });
      if (d.onClose) d.onClose();
    },
  };

  // On the Oat pages (studio, admin) an alert is an Oat toast. Callers may
  // pass a short HTML snippet; a toast shows its text only.
  function toast(message, seconds) {
    var doc = new DOMParser().parseFromString(String(message.message || ""), "text/html");
    var text = doc.body.textContent || "";
    var variant = TOAST_VARIANTS[(message.indicator || "").toLowerCase()];
    var opts = { duration: seconds * 1000, placement: "bottom-right" };
    if (variant) opts.variant = variant;
    return window.ot.toast(message.subtitle || "", text, opts);
  }

  // frappe.show_alert("text") or frappe.show_alert({message, indicator}, seconds)
  frappe.show_alert = frappe.toast = function (message, seconds) {
    if (typeof message === "string") message = { message: message };
    seconds = seconds || 7;
    if (window.ot && window.ot.toast) return toast(message, seconds);
    var indicator = (message.indicator || "blue").toLowerCase();
    ui.alerts.push({
      id: ++seq,
      indicator: indicator,
      icon: icon(INDICATOR_ICONS[indicator] || "info"),
      // Callers pass short HTML snippets here, as they did with Frappe.
      message: message.message,
      subtitle: message.subtitle || "",
      out: false,
    });
    var a = ui.alerts[ui.alerts.length - 1];
    setTimeout(function () {
      ui.closeAlert(a);
    }, Math.max(seconds - 0.8, 1) * 1000);
    return a;
  };

  // modal shows a message with optional buttons. onClose runs once it is
  // gone, however it was closed.
  function modal(title, bodyHtml, buttons, onClose) {
    ui.dialogs.push({ id: ++seq, title: title, body: bodyHtml, buttons: buttons || [], onClose: onClose });
    return ui.dialogs[ui.dialogs.length - 1];
  }

  // frappe.msgprint("text") or frappe.msgprint({title, message, indicator})
  frappe.msgprint = function (msg, title) {
    if (typeof msg === "string") msg = { message: msg, title: title };
    msg = msg || {};
    return modal(msg.title || "Message", msg.message || "", []);
  };

  // frappe.confirm(message, onYes, onNo)
  frappe.confirm = function (message, onYes, onNo) {
    var yes = { label: "Yes", primary: true, action: onYes };
    var no = { label: "No", action: onNo };
    // Closing the dialog any other way counts as "No".
    return modal("Confirm", message, [no, yes], function () {
      if (!yes.clicked && !no.clicked && onNo) onNo();
    });
  };

  // ---- API calls -----------------------------------------------------------

  function methodURL(method) {
    if (method.charAt(0) === "/") return method;
    return "/api/" + method.replace(/\./g, "/");
  }

  function errorMessage(err) {
    var r = err.responseJSON;
    if (r && r.message) return String(r.message);
    if (err.status === 0) return "Could not reach the server. Check your connection.";
    return "Something went wrong (" + err.status + ").";
  }

  // A failed request, shaped like the old XHR: {status, responseJSON}.
  function failure(status, body) {
    var err = new Error("request failed");
    err.status = status;
    err.responseJSON = body;
    err.message = errorMessage(err);
    return err;
  }

  function query(args) {
    var q = new URLSearchParams();
    Object.keys(args).forEach(function (k) {
      if (args[k] !== undefined) q.append(k, args[k] == null ? "" : args[k]);
    });
    q = q.toString();
    return q ? "?" + q : "";
  }

  // frappe.call({method, args, callback, error, always, btn, type, silent})
  // Returns a Promise of the `{message: ...}` envelope. A failed request
  // rejects with an Error carrying `status` and `responseJSON`; callers that
  // only pass callbacks need no catch.
  frappe.call = function (opts) {
    if (typeof opts === "string") opts = { method: opts, args: arguments[1], callback: arguments[2] };
    var type = (opts.type || "POST").toUpperCase();
    var args = opts.args || {};
    var btn = typeof opts.btn === "string" ? document.querySelector(opts.btn) : opts.btn;
    if (btn) btn.disabled = true;

    var url = opts.url && opts.url.indexOf("/api/method/") !== 0 ? opts.url : methodURL(opts.method);
    var req = {
      method: type,
      credentials: "same-origin",
      headers: { Accept: "application/json", "X-CSRF-Token": frappe.csrf_token },
    };
    if (type === "GET") {
      url += query(args);
    } else {
      req.headers["Content-Type"] = "application/json";
      req.body = JSON.stringify(args);
    }

    var p = window
      .fetch(url, req)
      .then(
        function (res) {
          return res.text().then(function (text) {
            var data;
            try {
              data = JSON.parse(text);
            } catch (e) {
              throw failure(res.status, null);
            }
            if (!res.ok) throw failure(res.status, data);
            return data;
          });
        },
        function () {
          throw failure(0, null);
        }
      )
      .then(
        function (data) {
          if (opts.callback) opts.callback(data);
          if (opts.success) opts.success(data);
          return data;
        },
        function (err) {
          if (err.status === 401 && !opts.silent && window.location.pathname !== "/login") {
            window.location.href =
              "/login?redirect-to=" + encodeURIComponent(window.location.pathname + window.location.search);
            throw err;
          }
          if (!opts.silent) frappe.msgprint({ title: "Error", message: frappe.utils.escape_html(err.message) });
          if (opts.error) opts.error(err);
          throw err;
        }
      )
      .finally(function () {
        if (btn) btn.disabled = false;
        if (opts.always) opts.always();
      });
    p.catch(function () {});
    return p;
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

  // ---- Alpine ---------------------------------------------------------------

  document.addEventListener("alpine:init", function () {
    var Alpine = window.Alpine;

    ui.closeIcon = icon("x");
    Alpine.store("ui", ui);
    ui = Alpine.store("ui");

    // x-feather="expr" draws the Feather icon the expression names, and
    // again when it changes. On an <svg> the element becomes the icon; on
    // anything else (<i x-feather>) the icon goes inside, with the element's
    // class and style.
    Alpine.directive("feather", function (el, directive, utils) {
      var name = utils.evaluateLater(directive.expression);
      var inPlace = el instanceof window.SVGElement;
      var attrs = {};
      if (!inPlace) {
        if (el.getAttribute("class")) attrs.class = el.getAttribute("class");
        if (el.getAttribute("style")) attrs.style = el.getAttribute("style");
        el.removeAttribute("class");
        el.style.cssText = "display:contents";
      }
      utils.effect(function () {
        name(function (n) {
          var ic = window.feather && window.feather.icons[n];
          if (!inPlace) {
            el.innerHTML = ic ? ic.toSvg(attrs) : "";
            return;
          }
          if (!ic) return;
          Object.keys(ic.attrs).forEach(function (k) {
            if (k !== "class" && !el.hasAttribute(k)) el.setAttribute(k, ic.attrs[k]);
          });
          el.classList.add("feather");
          el.innerHTML = ic.contents;
        });
      });
    });

    // The navbar and the account menu.
    Alpine.data("siteNav", function () {
      return {
        // current says whether the page is at, or under, a link's address.
        current: function (href) {
          var path = window.location.pathname;
          return path === href || path.indexOf(href + "/") === 0;
        },
        logout: function () {
          frappe.call({
            method: "auth.logout",
            silent: true,
            always: function () {
              window.location.href = "/login";
            },
          });
        },
      };
    });
  });

  // Icons written into the page as <i data-feather>.
  frappe.ready(function () {
    if (window.feather) window.feather.replace();
  });
})(window, document);
