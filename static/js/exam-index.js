// The exam page's shell: accessibility controls, the collapsible cards, the
// pre-exam permissions modal and the camera permission check.
//
// examPageShell() is one part of the page's single Alpine component; examApp()
// in examform.js merges it with the exam itself, so everything here is used
// from the template as plain examApp state (fontScale, timerVisible, ...).

// The permission pre-check's stream. Kept out of Alpine state: a reactive
// proxy around a MediaStream cannot be given to a <video>.
let mediaPermissionsGranted = false;
let mediaStream = null;

function examPageShell() {
  return {
    // ── Accessibility: font size + high contrast ──────────────────
    fontScale: parseInt(localStorage.getItem('examFontScale'), 10) || 100,
    highContrast: localStorage.getItem('examHighContrast') === 'true',

    // ── Side column tabs, collapsible cards, the timer toggle ─────
    sideTab: 'messages', // messages | calculator
    timerVisible: true,
    videoVisible: true,
    instructionsCollapsed: true,
    navGridCollapsed: false,
    preExamDone: false,

    initShell() {
      this.applyFontScale();
      this.applyHighContrast();
    },

    increaseFontSize() {
      this.fontScale = Math.min(150, this.fontScale + 10);
      this.applyFontScale();
      localStorage.setItem('examFontScale', this.fontScale);
    },

    decreaseFontSize() {
      this.fontScale = Math.max(80, this.fontScale - 10);
      this.applyFontScale();
      localStorage.setItem('examFontScale', this.fontScale);
    },

    toggleHighContrast() {
      this.highContrast = !this.highContrast;
      this.applyHighContrast();
      localStorage.setItem('examHighContrast', this.highContrast);
    },

    // Both settings are read by CSS from <html>, which is the layout's
    // element and outside this component, so they are set on it directly.
    applyFontScale() {
      document.documentElement.style.setProperty('--exam-font-scale', (this.fontScale / 100).toString());
    },

    applyHighContrast() {
      document.documentElement.setAttribute('data-high-contrast', this.highContrast ? 'true' : 'false');
    },

    // ── Pre-exam permissions ──────────────────────────────────────
    // Show the pre-exam permissions modal for Registered candidates, then
    // request media access after the user clicks Continue. If no features
    // need permissions (no video proctoring, no screen recording), skip the
    // modal entirely. Runs on window load.
    onWindowLoad() {
      var modalEl = this.$refs.preExamModal;
      if (modalEl && exam.submission_status === "Registered") {
        var needsPermissions = exam.enable_video_proctoring || exam.enable_screen_recording;
        if (needsPermissions) {
          modalEl.showModal();
          return;
        }
      }
      // No modal needed — request media access directly
      if (exam.enable_video_proctoring) {
        this.requestMediaAccess();
      }
    },

    continuePreExam() {
      this.preExamDone = true;
      this.$refs.preExamModal.close();
      if (exam.enable_video_proctoring) {
        this.requestMediaAccess();
      }
    },

    async requestMediaAccess() {
      try {
        // Reuse the single shared camera acquisition (defined in examform.js)
        // so the permission pre-check, the recorder, and the face tracker all
        // share one MediaStream. Opening the camera here independently would
        // steal the device from the recorder and fire spurious track-ended
        // terminations.
        mediaStream = await acquireCameraStream();

        console.log("Media permissions granted");
        mediaPermissionsGranted = true;

        // Set up the video stream (this is only called when video proctoring
        // is enabled). Only attach if nothing is attached yet —
        // startRecording() also binds this element.
        const videoElement = this.$refs.webcamStream;
        if (videoElement && !videoElement.srcObject) {
          videoElement.srcObject = mediaStream;
        }
      } catch (error) {
        console.error("Error accessing media devices:", error);
        mediaPermissionsGranted = false;

        // Show error message to user
        this.showMediaPermissionError();
      }
    },

    showMediaPermissionError() {
      invigil.show_alert({
        message:
          "Camera and microphone access is required to start the exam. Please allow access and refresh the page.",
        indicator: "red",
      });

      // Show modal with more detailed instructions (its body is in the page).
      this.alertBox.title = "Media Access Required";
      this.alertBox.text = "";
      this.alertBox.mediaHelp = true;
      this.showAlertModal();
    },

    checkMediaPermissionsBeforeStart() {
      // Only check permissions if video proctoring is enabled
      if (!exam.enable_video_proctoring) return true;

      if (!mediaPermissionsGranted) {
        invigil.show_alert({
          message:
            "Please grant camera and microphone permissions before starting the exam.",
          indicator: "red",
        });
        return false;
      }

      return true;
    },
  };
}
