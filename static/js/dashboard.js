// Dashboard: when a fixed-time exam is waiting, send the candidate to it
// after a short countdown they can cancel.
(function () {
  var banner = document.getElementById("liveExamBanner");
  if (!banner) return;
  var seconds = 10;
  var el = document.getElementById("liveExamCountdown");
  var cancelBtn = document.getElementById("liveExamCancel");
  var redirectTimer = setTimeout(function () {
    window.location.href = "/exam";
  }, seconds * 1000);
  var tick = setInterval(function () {
    seconds -= 1;
    if (el) el.textContent = seconds;
    if (seconds <= 0) clearInterval(tick);
  }, 1000);
  if (cancelBtn) {
    cancelBtn.addEventListener("click", function () {
      clearTimeout(redirectTimer);
      clearInterval(tick);
      banner.style.display = "none";
    });
  }
})();
