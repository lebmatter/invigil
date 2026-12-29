// The exam page of an exam taken in Safe Exam Browser, outside SEB
// (templates/pages/exam_seb.html). Outside SEB it explains SEB, links to the
// download for the candidate's device and opens the exam in SEB through a
// one-time seb:// link. Inside SEB on macOS and iPad, where SEB sends no
// header, it proves itself with SEB's JavaScript API and reloads.

(function () {
  "use strict";

  var SEB_DOWNLOADS = "https://safeexambrowser.org/download_en.html";
  var SEB_APP_STORE = "https://apps.apple.com/app/safe-exam-browser/id1155002964";

  var platforms = {
    windows: { name: "Windows", supported: true, href: SEB_DOWNLOADS, label: "Download for Windows", note: "Windows 10 or 11." },
    mac: { name: "macOS", supported: true, href: SEB_DOWNLOADS, label: "Download for macOS", note: "A recent version of macOS." },
    ipad: { name: "iPad", supported: true, href: SEB_APP_STORE, label: "Get it on the App Store", note: "Free on the App Store." },
    android: { name: "Android", supported: false },
    chromeos: { name: "a Chromebook", supported: false },
    linux: { name: "Linux", supported: false },
    other: { name: "this device", supported: false },
  };

  // detectOS names the candidate's platform: windows, mac, ipad (iPhone
  // too: the iOS app runs on both), android, chromeos, linux or other.
  function detectOS() {
    var ua = navigator.userAgent || "";
    var p = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
    // iPadOS asks for desktop sites as a Mac, but has a touch screen.
    if (/iPad|iPhone|iPod/.test(ua) || (/Mac/.test(p + ua) && navigator.maxTouchPoints > 1)) return "ipad";
    if (/Android/i.test(ua)) return "android";
    if (/CrOS/.test(ua) || /Chrome OS/i.test(p)) return "chromeos";
    if (/Win/i.test(p) || /Windows/.test(ua)) return "windows";
    if (/Mac/i.test(p) || /Mac OS X/.test(ua)) return "mac";
    if (/Linux/i.test(p + ua)) return "linux";
    return "other";
  }

  window.sebDetectOS = detectOS;

  window.sebPage = function (submission, verify) {
    var key = detectOS();
    var os = Object.assign({ key: key }, platforms[key]);
    if (key === "ipad" && /iPhone|iPod/.test(navigator.userAgent)) os.name = "iPhone";
    var others = ["windows", "mac", "ipad"]
      .filter(function (k) { return k !== key; })
      .map(function (k) { return Object.assign({ key: k }, platforms[k]); });

    return {
      os: os,
      others: others,
      // inSEB: this page is open in Safe Exam Browser (its session came
      // from a launch, or SEB's API is there).
      inSEB: !!verify || !!window.SafeExamBrowser,
      verifying: !!verify || !!window.SafeExamBrowser,
      launching: false,
      hint: false,

      init: function () {
        if (this.verifying) this.verify();
      },

      openDialog: function () {
        this.$refs.dlg.showModal();
      },

      launch: function () {
        var self = this;
        self.launching = true;
        self.hint = false;
        invigil
          .call({ method: "seb.launch", args: { exam_submission: submission } })
          .then(function (r) {
            window.location.href = r.message.url;
            setTimeout(function () { self.hint = true; }, 3000);
          })
          .finally(function () { self.launching = false; });
      },

      // verify sends the hash SEB's JavaScript API gives for this page.
      verify: function () {
        var self = this;
        var seb = window.SafeExamBrowser;
        var fail = function () { self.verifying = false; };
        if (!seb || !seb.security) return fail();
        var send = function () {
          var hash = seb.security.configKey;
          if (!hash) return fail();
          invigil
            .call({ method: "seb.verify", args: { url: window.location.href.split("#")[0], hash: hash }, silent: true })
            .then(function () { window.location.reload(); }, fail);
        };
        // SEB 3.0 for macOS and iOS fills the keys only when asked.
        if (seb.security.configKey) send();
        else if (typeof seb.security.updateKeys === "function") seb.security.updateKeys(send);
        else fail();
      },
    };
  };
})();
