// The candidate's exam page.
//
// examApp() is the page's one Alpine component (x-data="examApp()" on the page
// container): the question form, navigator, timer, chat, alerts, help panels
// and the proctoring banners are all its state, and the templates bind to it.
// examPageShell() in exam-index.js contributes the page-shell part.
//
// What stays plain JavaScript in this file is the media engine — the shared
// camera stream, the watermark canvas, RecordRTC chunk uploads — and the
// handles to it. Those handles (MediaStream, recorder, Gazer, detectors) are
// deliberately module variables rather than component state: Alpine would wrap
// them in reactive proxies, and a proxied MediaStream cannot be attached to a
// <video>.

// ---- Engine handles and flags (not reactive) ---------------------------------
var detector;
var gazer;
var lastWebcamErrorTime = 0;
var webcamErrorCooldown = 5000; // 5 seconds cooldown between webcam error alerts
var recordingInitialized = false; // Prevent multiple recording initializations
var submitAnswerTimeout; // Debounce timeout for textarea input
var isSubmittingAnswer = false; // Flag to prevent concurrent submissions
var pendingNavigation = false; // Set when a Next/Finish click arrives during an in-flight save
var faceCurrentlyVisible = false; // Updated by gazer onFaceDetected; gates exam start
var faceTrackingWorks = false; // Set once the face tracker has reported a frame
var faceTrackingStopped = false; // Set when it gives up after repeated failures
var faceLostAt = null; // When the face went out of view, while it is out
var faceTimer = null; // Ticks each second while the face is out of view
var faceWarnedAt = 0; // When the last "no face" warning was sent
var FACE_WARN_AFTER_SECONDS = 5; // A face out of view this long is reported
var FACE_WARN_COOLDOWN_MS = 30000; // and reported again no sooner than this
var webcamCountdown = null; // Ticks each second while the webcam is lost
var reloadingForCamera = false; // The page reloads itself for a camera plugged back in
var watchingDevices = false; // Listening for a camera plugged back in
var webcamConnected = true; // Set false when video track ends; gates question navigation
var helpShownFor = new Set(); // qs_no values where help has already been shown this session
var helpReadingTimer = null;
var helpContinueAction = null; // What the help panel's Continue does for the help on screen
var helpQuizRun = null; // The comprehension quiz in progress: { quiz, idx, totalSteps, onDone }
var fullscreenExitedIntentionally = false; // Set true during endExam to suppress the exit warning
var fullscreenEnforced = false; // Set once the exam is under way in a proctored mode
var screenCapture = null;
var screenCaptureActive = false;
var screenCaptureTerminationTimer = null;
var screenCaptureCountdownInterval = null;
var SCREEN_CAPTURE_GRACE_SECONDS = 60;
var TAB_CHANGE_GRACE_MS = 3 * 60 * 1000; // 3 minutes grace for tab change detection at exam start
var detectorActivatedAt = 0;
var examEnded = false;
var currentQsNo = 1;
var seenMessages = []; // `creation` of every chat message already handled
var alertAcknowledge = null; // What OK does on a critical alert
var summaryPending = false; // The summary's overview request is in flight
var summaryRestore = { form: true, help: false, helpQuiz: false, nav: true }; // Panels "Go back" brings back
var audioUnlocked = false;
var pendingWebcamPlay = null; // Retries <video>.play() on the next click or key press
var windowLoadHandled = false;
var toastSeq = 0;

// Initialize variables
let recorder;
let stream;
let recordingStream;
let recordingInterval;
// recordingFirstCut is the timer of the first, shorter chunk (see
// startRecording).
let recordingFirstCut;
// The webcam recording is cut into chunks this long. Its frame width, frames
// a second and bitrate come from a level in recordingQuality.js: at most
// 480 pixels, 10 frames a second and 100 kbps, about 12.5 KB a second (45 MB
// an hour), lower on a computer that cannot keep up. The server's
// per-attempt allowance is over four times the most (internal/core/media.go).
const RECORDING_CHUNK_MS = 10000;

function isInFullscreen() {
    return !!(document.fullscreenElement || document.webkitFullscreenElement || document.mozFullScreenElement || document.msFullscreenElement);
}

// Helper function to format image source (handles both URL and base64)
function getImageSrc(imageData) {
    if (!imageData) return null;

    try {
        // Check if it's already a data URL (base64)
        if (imageData.startsWith('data:')) {
            return imageData;
        }

        // Check if it's base64 without data URL prefix
        if (imageData.match(/^[A-Za-z0-9+/=]+$/)) {
            // Validate base64 by attempting to decode it
            atob(imageData);
            return `data:image/jpeg;base64,${imageData}`;
        }

        // Assume it's a regular URL
        return imageData;
    } catch (error) {
        console.warn('Invalid image data:', error);
        return null;
    }
}

// Join the parts of the component into one object, keeping each property as
// it was defined.
function examMergeParts() {
    var out = {};
    for (var i = 0; i < arguments.length; i++) {
        Object.defineProperties(out, Object.getOwnPropertyDescriptors(arguments[i]));
    }
    return out;
}

// Offset between server wall-clock and client wall-clock (server - client, ms).
// Captured from the `Date` header on the first chunk-upload mint response so the
// watermark cannot be skewed by a candidate manipulating their system clock.
let serverTimeOffsetMs = 0;

function formatWatermarkTimestamp(date) {
    // Render as YYYY-MM-DD HH:MM:SS <zone> in the site's time zone (Admin >
    // Settings > App) to keep the watermark legible and unambiguous across
    // viewer locales.
    try {
        const opts = {
            year: "numeric", month: "2-digit", day: "2-digit",
            hour: "2-digit", minute: "2-digit", second: "2-digit",
            hour12: false, timeZoneName: "short",
        };
        const tz = (window.invigilBoot || {}).timezone;
        if (tz) opts.timeZone = tz;
        const parts = new Intl.DateTimeFormat("en-GB", opts).formatToParts(date);
        const map = {};
        parts.forEach(p => { map[p.type] = p.value; });
        return `${map.year}-${map.month}-${map.day} ${map.hour}:${map.minute}:${map.second} ${map.timeZoneName || ""}`.trim();
    } catch (e) {
        return date.toISOString();
    }
}

// Build a MediaStream that mirrors the webcam through a canvas with a
// server-time timestamp burned into each frame, at a level of
// recordingQuality.js (its width and frames a second). Returns the canvas
// stream; setLevel(level), which swaps it for one at another level (call it
// between chunks: the old stream ends); takeFrameStats(), the camera frames
// seen since the last call and how many the page got to; and stop(), used
// at stopRecording time.
//
// `sourceVideo` and `canvas` are the page's hidden watermark surfaces (the
// component passes its x-refs).
function buildWatermarkedStream(rawStream, sourceVideo, canvas, level) {
    if (!sourceVideo || !canvas) {
        console.warn("Watermark DOM elements missing; recording without watermark");
        const plain = rawStream.clone();
        return {
            stream: plain,
            setLevel: function () { return plain; },
            takeFrameStats: function () { return { presented: null, handled: 0 }; },
            stop: function () {},
        };
    }

    const track = rawStream.getVideoTracks()[0];
    const settings = track ? track.getSettings() : {};
    const srcWidth = settings.width || sourceVideo.videoWidth || 640;
    const srcHeight = settings.height || sourceVideo.videoHeight || 480;

    sourceVideo.srcObject = rawStream;
    // play() can reject if the page hasn't seen user interaction; the
    // watermark <video> is muted+playsinline so autoplay is permitted.
    sourceVideo.play().catch(err => console.warn("watermark source play:", err));

    const ctx = canvas.getContext("2d");
    let fontSize, legendFontSize, legendSwatch, frameEveryMs;
    // size draws the recording at most level.width pixels wide: a proctor
    // needs the face and the room, and smaller frames keep the upload small.
    function size(lvl) {
        const scale = Math.min(1, lvl.width / srcWidth);
        canvas.width = Math.round(srcWidth * scale);
        canvas.height = Math.round(srcHeight * scale);
        fontSize = Math.max(14, Math.round(canvas.height / 28));
        legendFontSize = Math.max(11, Math.round(canvas.height / 36));
        legendSwatch = Math.round(legendFontSize * 0.9);
        // A frame is drawn only as often as the recording takes one.
        frameEveryMs = 1000 / lvl.fps;
        ctx.font = `${fontSize}px monospace`;
        ctx.textBaseline = "bottom";
    }
    size(level);

    // Static reference legend burned into the top-left of every frame. Colours
    // match the gaze pie chart in exam_submission.js so reviewers can cross-
    // reference the recording against the submission's gaze telemetry.
    const legendItems = [
        { key: "screen",     color: "#27ae60", label: "Screen" },
        { key: "distracted", color: "#f1c40f", label: "Distracted" },
        { key: "away",       color: "#e74c3c", label: "Away" },
        { key: "noface",     color: "#000000", label: "No Face" },
    ];

    let cancelled = false;
    let rafId = null;
    const useRVFC = typeof sourceVideo.requestVideoFrameCallback === "function";
    // nextDraw paces the drawing to the recording's frames a second, on
    // average, whatever the camera's own rate.
    let nextDraw = 0;
    // The camera frames shown (presentedFrames of requestVideoFrameCallback)
    // and how many of them reached drawFrame: a page too busy to keep up
    // misses frames.
    let firstPresented = null;
    let lastPresented = null;
    let handled = 0;

    function drawFrame(now, metadata) {
        if (cancelled) return;
        if (metadata && typeof metadata.presentedFrames === "number") {
            if (firstPresented === null) firstPresented = metadata.presentedFrames - 1;
            lastPresented = metadata.presentedFrames;
            handled++;
        }
        const t = performance.now();
        if (sourceVideo.readyState >= 2 && t >= nextDraw) {
            nextDraw = Math.max(nextDraw + frameEveryMs, t - frameEveryMs);
            ctx.drawImage(sourceVideo, 0, 0, canvas.width, canvas.height);
            const text = formatWatermarkTimestamp(new Date(Date.now() + serverTimeOffsetMs));
            const padding = Math.round(fontSize * 0.4);
            const textMetrics = ctx.measureText(text);
            const stripWidth = textMetrics.width + padding * 2;
            const stripHeight = fontSize + padding * 2;
            const x = canvas.width - stripWidth - padding;
            const y = canvas.height - padding;
            ctx.fillStyle = "rgba(0, 0, 0, 0.55)";
            ctx.fillRect(x, y - stripHeight + padding, stripWidth, stripHeight);
            ctx.fillStyle = "#ffffff";
            ctx.fillText(text, x + padding, y);

            // Current-gaze pill — top-left. Shows only the active state (color
            // swatch + label) instead of a full static legend.
            ctx.font = `${legendFontSize}px monospace`;
            const currentState = (typeof gazer !== "undefined" && gazer && gazer.lastRecordedState) || null;
            const currentItem = legendItems.find(it => it.key === currentState);
            const pillColor = currentItem ? currentItem.color : "#888888";
            const pillLabel = currentItem ? currentItem.label : "—";
            const legendPad = Math.round(legendFontSize * 0.5);
            ctx.textBaseline = "top";
            const labelW = ctx.measureText(pillLabel).width;
            const pillW = legendSwatch + legendPad + labelW + legendPad * 2;
            const pillH = legendSwatch + legendPad * 2;
            ctx.fillStyle = "rgba(0, 0, 0, 0.55)";
            ctx.fillRect(legendPad, legendPad, pillW, pillH);
            ctx.fillStyle = pillColor;
            ctx.fillRect(legendPad + legendPad, legendPad + legendPad, legendSwatch, legendSwatch);
            ctx.strokeStyle = "rgba(255,255,255,0.85)";
            ctx.lineWidth = 1;
            ctx.strokeRect(legendPad + legendPad + 0.5, legendPad + legendPad + 0.5, legendSwatch - 1, legendSwatch - 1);
            ctx.fillStyle = "#ffffff";
            ctx.fillText(pillLabel, legendPad + legendPad + legendSwatch + legendPad, legendPad + legendPad);
            // Restore for the timestamp draw on the next iteration.
            ctx.font = `${fontSize}px monospace`;
            ctx.textBaseline = "bottom";
        }
        if (useRVFC) {
            sourceVideo.requestVideoFrameCallback(drawFrame);
        } else {
            rafId = requestAnimationFrame(drawFrame);
        }
    }

    if (useRVFC) {
        sourceVideo.requestVideoFrameCallback(drawFrame);
    } else {
        rafId = requestAnimationFrame(drawFrame);
    }

    let watermarkedStream = canvas.captureStream(level.fps);

    return {
        stream: watermarkedStream,
        setLevel: function (lvl) {
            size(lvl);
            watermarkedStream.getTracks().forEach(t => t.stop());
            watermarkedStream = canvas.captureStream(lvl.fps);
            this.stream = watermarkedStream;
            return watermarkedStream;
        },
        takeFrameStats: function () {
            const out = {
                presented: useRVFC && firstPresented !== null ? lastPresented - firstPresented : null,
                handled: handled,
            };
            firstPresented = lastPresented;
            handled = 0;
            return out;
        },
        stop: function () {
            cancelled = true;
            if (rafId) cancelAnimationFrame(rafId);
            try { sourceVideo.pause(); } catch (e) {}
            sourceVideo.srcObject = null;
            watermarkedStream.getTracks().forEach(t => t.stop());
        },
    };
}
let watermarkHandle = null;
// recordingQuality steps the recording down on a computer that cannot keep
// up (recordingQuality.js).
let recordingQuality = null;

// Read the server's wall-clock via the HTTP Date header on any same-origin
// response. Updates `serverTimeOffsetMs` so the watermark text reflects server
// time even when the candidate's system clock is wrong.
async function refreshServerTimeOffset() {
    try {
        const sentAt = Date.now();
        const resp = await fetch("/api/ping", {
            method: "GET",
            credentials: "same-origin",
            cache: "no-store",
        });
        const headerDate = resp.headers.get("Date");
        if (!headerDate) return;
        const parsed = Date.parse(headerDate);
        if (isNaN(parsed)) return;
        // Subtract half the RTT so the offset is measured at the midpoint
        // between request and response — closer to what the server thought
        // "now" was at the moment we asked.
        const rtt = Date.now() - sentAt;
        serverTimeOffsetMs = parsed + Math.round(rtt / 2) - Date.now();
    } catch (err) {
        console.warn("Failed to refresh server time offset:", err);
    }
}

// sendVideoBlob hands a recorded webcam chunk to the recording queue
// (recordingQueue.js), which keeps it in the browser until the server has
// stored it, retrying through dropped connections and a busy server.
function sendVideoBlob(blob) {
    if (!window.recordingQueue || !blob) return;
    // The queue tells the server the chunk's format from its type; a
    // recorder that leaves the type out recorded what was asked for.
    if (!blob.type) blob = new Blob([blob], { type: RECORDING_TYPE });
    window.recordingQueue.add("video", blob);
}

// recordingType is what the webcam is recorded as: WebM where the browser
// can, else MP4 (Safari before 18.4 records only MP4). The server takes
// both; without this, RecordRTC asked such a browser for WebM, got MP4
// under its default, and every chunk was refused as not WebM.
function recordingType() {
    const tries = ["video/webm", "video/mp4;codecs=avc1", "video/mp4"];
    if (typeof MediaRecorder === "undefined" || typeof MediaRecorder.isTypeSupported !== "function") {
        return tries[0];
    }
    return tries.find((t) => MediaRecorder.isTypeSupported(t)) || tries[0];
}
const RECORDING_TYPE = recordingType();

// Single, shared webcam acquisition.
//
// The camera must be opened exactly once and the resulting MediaStream shared
// across every consumer (permission pre-check, the proctoring recorder, and the
// Gazer face tracker). Opening it more than once made later getUserMedia/Camera
// calls steal the device from earlier ones, firing spurious `track.ended`
// events that instantly terminated exams and leaving the face tracker with no
// frames. This memoises one acquisition: concurrent callers share the in-flight
// promise, and later callers get the already-live stream.
var sharedCameraStream = null;
var sharedCameraPromise = null;

function acquireCameraStream() {
    // Reuse a live stream if we already have one.
    if (sharedCameraStream &&
        sharedCameraStream.getVideoTracks().some(function (t) { return t.readyState === 'live'; })) {
        return Promise.resolve(sharedCameraStream);
    }
    // Join the in-flight acquisition if one is already running.
    if (sharedCameraPromise) {
        return sharedCameraPromise;
    }
    sharedCameraPromise = navigator.mediaDevices
        .getUserMedia({ video: true, audio: true })
        .then(function (s) {
            sharedCameraStream = s;
            sharedCameraPromise = null;
            return s;
        })
        .catch(function (err) {
            sharedCameraPromise = null;
            throw err;
        });
    return sharedCameraPromise;
}

// Expose for exam-index.js (loaded after this file) so the permission pre-check
// reuses the same acquisition rather than opening a second camera.
if (typeof window !== 'undefined') {
    window.acquireCameraStream = acquireCameraStream;
}

// ---- The page component -------------------------------------------------------

function examApp() {
    return examMergeParts(examPageShell(), examCore());
}

function examCore() {
    return {
        // Which of the main column's panels are on screen. They are switched
        // one by one, as the page always did, rather than as one "view".
        show: { summary: false, help: false, helpQuiz: false, form: false, nav: true },
        startVisible: false,

        // Countdown
        timerText: '--:--',
        timerAriaLive: 'off',

        // The question on screen and the answer being given to it
        q: null,
        descriptionImageSrc: '',
        options: [],        // [{ key, id, html, imageSrc, alt }]
        selected: [],       // keys of the ticked options
        textAnswer: '',
        markedForLater: false,
        imgFailed: {},

        // Overview: the navigator grid, counters and footer buttons
        overview: null,
        answeredCount: '00',
        markedCount: '00',
        gridButtons: [],    // [{ no, cls, label, current }]
        navButtons: { prev: false, next: false, finish: false },
        summary: { total: '', answered: '', marked: '' },

        // Help text and its comprehension quiz
        helpLocked: false,
        help: {
            title: 'Read before next question',
            step: '',
            html: '',
            imageSrc: '',
            imageFailed: false,
            embedUrl: '',
            embedTitle: '',
            timerText: '',
            canContinue: false,
        },
        hq: { step: '', question: '', correct: '', choices: [], picked: '', feedback: '', feedbackClass: '', answered: false },

        // Chat with the proctor
        chatMessages: [],   // [{ creation, message, type, from }]
        msgCount: '',
        chatInput: '',
        chatTick: 0,

        // The alert modal and the corner notifications
        alertBox: { title: '', text: '', critical: false, mediaHelp: false },
        toasts: [],         // [{ id, message, type }]

        // Proctoring banners and overlays
        banners: { webcam: false, screenCapture: false, face: false },
        // Seconds left before a lost webcam or face ends the exam, while
        // one is counting down (null otherwise).
        webcamRemaining: null,
        faceRemaining: null,
        fullscreenOverlay: false,
        screenCaptureOverlay: false,
        screenCaptureRemaining: SCREEN_CAPTURE_GRACE_SECONDS,
        screenCaptureError: '',

        init() {
            this.initShell();
            invigil.ready(() => this.boot());
            // Alpine normally starts before the window's load event; if it
            // has somehow already fired, do its work now.
            if (document.readyState === 'complete') this.windowLoaded();
        },

        windowLoaded() {
            if (windowLoadHandled) return;
            windowLoadHandled = true;
            this.onWindowLoad();
        },

        boot() {
            this.updateOverviewMap();

            // check if exam is already started
            if (exam["submission_status"] === "Registered") {
                this.startVisible = true;
            } else {
                this.show.form = true;
                // on first load, show the last question loaded
                this.getQuestion(exam["current_qs"]);
            }

            if (exam.submission_status === "Started" || exam.submission_status === "Registered") {
                if (exam.enable_video_proctoring) {
                    this.startRecording();
                }
            }
            if (exam.submission_status === "Started" && !exam.no_recording && window.recordingQueue &&
                (exam.enable_video_proctoring || exam.enable_screen_recording)) {
                // Also sends what an earlier load of this page left waiting,
                // and deletes what other users left on this computer.
                window.recordingQueue.start(exam.exam_submission, (window.invigilBoot || {}).user);
            }
            if (exam.submission_status === "Started") {
                // The site navbar is hidden for a started exam by the page's
                // own stylesheet (templates/pages/exam.html).
                this.updateTimer();
                if (exam.exam_mode !== "Training") {
                    this.activateDetector();
                    // Safe Exam Browser is a fullscreen kiosk already.
                    if (!exam.in_seb) this.activateFullscreenEnforcement();
                }
                if (exam.enable_screen_recording && !screenCaptureActive) {
                    this.startScreenCapture();
                }
            }

            // Messages arrive via a realtime push; polling is only the fallback
            // (30s while the socket is up, 3s while it is down).
            this.startMessageSync();

            // Chat bubble timestamps ("2 minutes ago") are refreshed every minute.
            setInterval(() => { this.chatTick++; }, 60000);
        },

        // ---- Page-wide events (bound on the component root) -------------------

        // The first click or key press unlocks the WebAudio alarm (browsers
        // keep the AudioContext suspended until a gesture) and retries the
        // webcam preview if autoplay was refused.
        onUserGesture() {
            if (!audioUnlocked) {
                audioUnlocked = true;
                if (typeof unlockExamAudio === 'function') unlockExamAudio();
            }
            if (pendingWebcamPlay) {
                const play = pendingWebcamPlay;
                pendingWebcamPlay = null;
                play();
            }
        },

        onDocumentKeydown(e) {
            this.onUserGesture();

            // Disable "Print Screen" (PrtSc)
            if (e.key === 'PrintScreen') {
                e.preventDefault();
                alert('Screenshots are disabled!');
            }

            // Disable Ctrl+Shift+S (Windows Snipping Tool shortcut)
            if (e.ctrlKey && e.shiftKey && e.key === 'S') {
                e.preventDefault();
                alert('Screenshots are disabled!');
            }

            // Disable Cmd+Shift+4 (MacOS screenshot shortcut)
            if (e.metaKey && e.shiftKey && e.key === '4') {
                e.preventDefault();
                alert('Screenshots are disabled!');
            }

            // Disable Ctrl+P (Print command)
            if (e.ctrlKey && e.key === 'P') {
                e.preventDefault();
                alert('Printing is disabled!');
            }
        },

        // Paste, cut and dropped text are refused in the answer box on every
        // exam; only a Training exam may allow them.
        onPasteCut(e) {
            if (exam.exam_mode !== "Training" || exam.disable_copy_paste) e.preventDefault();
        },

        onBeforeUnload() {
            if (exam.submission_status !== "Started" || exam.exam_mode === "Training") return;
            if (examEnded || reloadingForCamera) return;
            if (!isInFullscreen()) return;
            this.sendMessage("Window closed", "Warning", "tabchange");
        },

        // ---- Notifications ---------------------------------------------------

        // A corner notification, on screen for 20 seconds.
        showNotification(message, type = 'info') {
            // Audible cue for anything that needs the candidate's attention.
            if ((type === 'warning' || type === 'error') && typeof playAlarm === 'function') {
                playAlarm(type === 'error');
            }
            console.log(`[${type.toUpperCase()}] ${message}`);

            const id = ++toastSeq;
            this.toasts.push({ id: id, message: message, type: type });
            setTimeout(() => {
                this.toasts = this.toasts.filter((t) => t.id !== id);
            }, 20000);
        },

        showAlertModal() {
            const el = this.$refs.examAlert;
            if (el && !el.open) el.showModal();
        },

        examAlert(alertTitle, alertText) {
            this.alertBox.title = alertTitle;
            this.alertBox.text = alertText == null ? '' : alertText;
            this.alertBox.mediaHelp = false;
            this.showAlertModal();
        },

        // Blocking termination/critical alert. Reuses the alert modal but
        // makes it non-dismissible: the header close (X) goes and the footer
        // button becomes an acknowledge action that navigates away — so the
        // notice is not wiped before the candidate has read it.
        criticalExamAlert(message, onAcknowledge) {
            this.alertBox.title = 'Exam Ended';
            this.alertBox.text = message;
            this.alertBox.mediaHelp = false;
            this.alertBox.critical = true;
            alertAcknowledge = onAcknowledge;

            this.showAlertModal();

            playAlarm(true);
        },

        acknowledgeAlert() {
            if (!this.alertBox.critical) { // an ordinary alert just closes
                this.$refs.examAlert.close();
                return;
            }
            if (typeof alertAcknowledge === 'function') {
                alertAcknowledge();
            } else {
                window.location.reload();
            }
        },

        // ---- Fullscreen ------------------------------------------------------

        enterFullscreen() {
            var el = document.documentElement;
            var rfs = el.requestFullscreen || el.webkitRequestFullscreen || el.mozRequestFullScreen || el.msRequestFullscreen;
            if (rfs) {
                rfs.call(el).then(() => {
                    this.fullscreenOverlay = false;
                }).catch((err) => {
                    console.warn('Fullscreen request denied:', err);
                    this.fullscreenOverlay = true;
                });
            }
        },

        handleFullscreenChange() {
            if (!fullscreenEnforced) return;
            if (!isInFullscreen() && !examEnded && !fullscreenExitedIntentionally && !reloadingForCamera && exam.submission_status === "Started") {
                this.fullscreenOverlay = true;
                this.sendMessage('Candidate exited fullscreen mode', 'Warning', 'fullscreenexit');
            } else if (isInFullscreen()) {
                this.fullscreenOverlay = false;
            }
        },

        activateFullscreenEnforcement() {
            fullscreenEnforced = true;
            if (!isInFullscreen()) {
                this.fullscreenOverlay = true;
            }
        },

        // ---- Timer -----------------------------------------------------------

        // Function to update the countdown timer
        updateTimer() {
            if (!examEnded) {
                var remainingTime = new Date(exam.end_time) - new Date().getTime();
                if (remainingTime <= 0) {
                    // Display "00:00" when time is up
                    this.timerText = "00:00";

                    // Show exam alert when time is up
                    this.examAlert("Time's Up!", "Your exam time has expired. Click OK to proceed.");

                    this.endExam(true);
                    return; // Stop the timer from updating further
                }
                // Calculate minutes and seconds
                var minutes = Math.floor((remainingTime % (1000 * 60 * 60)) / (1000 * 60));
                var seconds = Math.floor((remainingTime % (1000 * 60)) / 1000);
                if (remainingTime > (1000 * 60 * 60)) { // 1000 milliseconds * 60 seconds * 60 minutes = 1 hour
                    // Calculate hours, minutes, and seconds
                    var hours = Math.floor(remainingTime / (1000 * 60 * 60));
                    this.timerText = `${hours.toString().padStart(2, '0')}:${minutes.toString().padStart(2, '0')}:${seconds.toString().padStart(2, '0')}`;
                } else {
                    this.timerText = `${minutes.toString().padStart(2, '0')}:${seconds.toString().padStart(2, '0')}`;
                }
                // Escalate aria-live as time runs low so screen readers announce urgency
                if (remainingTime <= 60000) {
                    this.timerAriaLive = "assertive";
                } else if (remainingTime <= 300000) {
                    this.timerAriaLive = "polite";
                }

                // Update the timer every second
                setTimeout(() => this.updateTimer(), 1000);
            }
        },

        // ---- Webcam recording ------------------------------------------------

        // Function to start recording
        startRecording() {
            // Prevent multiple initializations
            if (recordingInitialized) {
                console.log('Recording already initialized');
                return;
            }

            recordingInitialized = true;

            // Fire-and-forget; ok if it lands a beat after recording starts.
            refreshServerTimeOffset();

            // Reuse the single shared camera stream rather than opening the device
            // again — a second open would end the first stream's tracks.
            acquireCameraStream()
                .then((mediaStream) => {
                    stream = mediaStream;

                    // The proctor gets a note when the recording changes
                    // level, and why; the candidate does not see it.
                    recordingQuality = new RecordingQuality({
                        onChange: (level, from, reasons) => {
                            this.reportRecordingQuality(level, from, reasons);
                        },
                    });

                    // Feed RecordRTC a canvas-derived stream so every frame carries a
                    // server-time watermark burned into the pixels (survives download).
                    watermarkHandle = buildWatermarkedStream(stream, this.$refs.watermarkSource, this.$refs.watermarkCanvas, recordingQuality.current());
                    recordingStream = watermarkHandle.stream;

                    // Watch only the VIDEO track for disconnection. The shared stream
                    // also carries an (unused) audio track from the permission check;
                    // a mic ending must not be treated as a webcam disconnect.
                    stream.getVideoTracks().forEach(track => {
                        track.addEventListener('ended', () => {
                            if (examEnded) return;
                            const currentTime = Date.now();
                            if (currentTime - lastWebcamErrorTime > webcamErrorCooldown) {
                                console.error('Webcam was disabled or stopped');
                                this.sendMessage('Webcam was disabled or stopped', 'Warning', 'nowebcam');
                                lastWebcamErrorTime = currentTime;
                            }
                            this.webcamLost();
                        });
                    });

                    // Attach the original stream to the video element
                    const videoElement = this.$refs.webcamStream;
                    videoElement.srcObject = stream;

                    // Set video properties to prevent autoplay issues
                    videoElement.muted = true;
                    videoElement.playsInline = true;

                    // Handle video play with user interaction requirement
                    const playVideo = () => {
                        videoElement.play().catch(error => {
                            console.warn('Video autoplay prevented:', error);
                            // Video will start playing when user interacts with the page
                        });
                    };

                    // Try to play immediately (will work if user has already interacted)
                    playVideo();

                    // Play again on the next click or key press (onUserGesture),
                    // in case autoplay was refused.
                    pendingWebcamPlay = playVideo;

                    // Initialize gazer after the stream is attached to the video element.
                    // Use the main webcam video element for gazer (better tracking with original stream)
                    if (exam.enable_video_proctoring && !gazer) {
                        try {
                            gazer = new Gazer(videoElement, {
                                postTrackingDataInterval: 15,

                                // Display options
                                showFaceRectangle: false,
                                showGazeVector: false,
                                showEyePoints: false,
                                enableLogs: false,
                                // Called on the first frame and whenever the
                                // number of faces changes.
                                onFaceDetected: (faces) => {
                                    faceTrackingWorks = true;
                                    faceCurrentlyVisible = faces.length > 0;
                                    if (faceCurrentlyVisible) this.faceFound();
                                    else this.faceLost();
                                },
                                // Callback functions
                                onPostTrackingData: (trackingData) => {
                                    // Don't post tracking data before the exam has started
                                    if (exam.submission_status !== "Started") {
                                        return;
                                    }
                                    // Send tracking data to server
                                    examCall({
                                        method: "submission.post_tracking_info",
                                        type: "POST",
                                        args: {
                                            'info': JSON.stringify({
                                                'exam_submission': exam["exam_submission"],
                                                'faceCountChanges': trackingData.faceCountChanges,
                                                'totalAwayTime': trackingData.totalAwayTime,
                                                'totalDistractedTime': trackingData.totalDistractedTime,
                                                'retinaLocations': trackingData.retinaLocations || []
                                            })
                                        },
                                        callback: (data) => {
                                        },
                                        error: (error) => {
                                            console.error("Failed to send tracking data:", error);
                                        }
                                    });
                                },
                                onError: (error) => {
                                    console.error("Gazer error:", error);
                                    // Don't show alert for gazer errors to prevent loops.
                                    // Tracking that gave up reports no faces: nothing
                                    // is timed on it.
                                    if (/face tracking stopped/.test(String(error && error.message))) {
                                        faceTrackingStopped = true;
                                        this.faceFound();
                                    }
                                }
                            });

                            // Apply low performance preset
                            gazer.setPerformanceMode('low');

                            // Apply relaxed sensitivity preset
                            gazer.setSensitivityMode('relaxed');

                            // Face tracking slows down with the recording.
                            gazer.setFrameRate(recordingQuality.current().gazeFps);

                            // Start gazer for the candidate's session — Registered (so we can verify
                            // a face is visible before allowing Start) or Started (during the exam).
                            // Feed it the shared stream so it does NOT open the camera a second
                            // time via MediaPipe's Camera helper.
                            if (exam.submission_status === "Started" || exam.submission_status === "Registered") {
                                gazer.startWithStream(stream);
                            }
                        } catch (error) {
                            console.error("Failed to initialize gazer:", error);
                            // Continue without gazer if it fails to initialize
                            gazer = null;
                        }
                    }

                    // A demo site shows the camera but records nothing.
                    if (exam["submission_status"] === "Started" && !exam.no_recording) {
                        // At the normal level, 100 kbps at 480 pixels and 10
                        // frames a second keeps the watermark text legible after
                        // VP8 encoding (8 kbps smeared it to noise).
                        const level = recordingQuality.current();
                        const recorderOptions = {
                            type: 'video',
                            mimeType: RECORDING_TYPE,
                            // Always the browser's MediaRecorder: RecordRTC
                            // otherwise guesses from the browser's name and
                            // WebM support, and a browser without WebM got
                            // an older recorder of its own.
                            recorderType: MediaStreamRecorder,
                            videoBitsPerSecond: level.bitsPerSecond,
                            frameRate: level.fps,
                            disableLogs: true,
                        };
                        recordingQuality.start();
                        if (gazer) gazer.setFrameRate(level.gazeFps);
                        if (recordingQuality.level > 0) {
                            this.reportRecordingQuality(recordingQuality.level, -1, recordingQuality.startReasons());
                        }
                        // What the chunk being recorded has seen, for
                        // recordingQuality.review at its cut.
                        let chunkStarted = Date.now();
                        let backlog = null;

                        recorder = RecordRTC(recordingStream, recorderOptions);

                        // Start recording
                        recorder.startRecording();

                        // Cut a chunk every 10 seconds and queue it for upload. The
                        // first chunk is 2 to 10 seconds long, at random, so the
                        // candidates of one exam, who start together, do not all
                        // upload in the same second.
                        const cutChunk = function () {
                            const r = recorder;
                            if (!r) return;
                            r.stopRecording(function () {
                                sendVideoBlob(r.getBlob());
                                // stopRecording may have run meanwhile: then
                                // record no more.
                                if (recorder !== r) return;
                                // Between chunks the recording may change level.
                                const before = recordingQuality.level;
                                const frames = watermarkHandle.takeFrameStats();
                                const next = recordingQuality.review({
                                    ms: Date.now() - chunkStarted,
                                    presented: frames.presented,
                                    handled: frames.handled,
                                    backlog: backlog,
                                });
                                if (recordingQuality.level !== before) {
                                    recordingStream = watermarkHandle.setLevel(next);
                                    recorderOptions.videoBitsPerSecond = next.bitsPerSecond;
                                    recorderOptions.frameRate = next.fps;
                                    if (gazer) gazer.setFrameRate(next.gazeFps);
                                }
                                chunkStarted = Date.now();
                                recorder = RecordRTC(recordingStream, recorderOptions);
                                recorder.startRecording();
                                if (window.recordingQueue) {
                                    window.recordingQueue.pending().then(function (n) { backlog = n; }, function () {});
                                }
                            });
                        };
                        recordingFirstCut = setTimeout(function () {
                            recordingFirstCut = null;
                            cutChunk();
                            recordingInterval = setInterval(cutChunk, RECORDING_CHUNK_MS);
                        }, 2000 + Math.random() * (RECORDING_CHUNK_MS - 2000));
                    }
                })
                .catch((error) => {
                    console.error('Webcam detection error:', error);
                    const currentTime = Date.now();
                    if (currentTime - lastWebcamErrorTime > webcamErrorCooldown) {
                        this.sendMessage('Webcam was not detected', 'Warning', 'nowebcam');
                        lastWebcamErrorTime = currentTime;
                    }
                    this.webcamLost();

                    // Reset recording flag if initialization failed
                    recordingInitialized = false;
                });
        },

        // stopRecording stops the webcam recording, queues its last chunk and
        // releases the camera. The promise settles once the chunk is queued.
        stopRecording() {
            clearTimeout(recordingFirstCut);
            clearInterval(recordingInterval);
            if (recordingQuality) recordingQuality.stop();

            const releaseStreams = function () {
                if (watermarkHandle) {
                    try { watermarkHandle.stop(); } catch (e) {}
                    watermarkHandle = null;
                }
                if (stream) {
                    stream.getTracks().forEach(function (track) { track.stop(); });
                }
                if (recordingStream) {
                    recordingStream.getTracks().forEach(function (track) { track.stop(); });
                }
            };

            let stopped = Promise.resolve();
            if (recorder) {
                const r = recorder;
                recorder = null;
                stopped = new Promise(function (resolve) {
                    let done = false;
                    const finish = function () {
                        if (done) return;
                        done = true;
                        releaseStreams();
                        resolve();
                    };
                    // A recorder caught cutting a chunk does not call back;
                    // that chunk is queued by the cut itself.
                    setTimeout(finish, 3000);
                    try {
                        r.stopRecording(function () {
                            sendVideoBlob(r.getBlob());
                            finish();
                        });
                    } catch (e) {
                        finish();
                    }
                });
            } else {
                releaseStreams();
            }

            // Reset recording flag so it can be reinitialized if needed
            recordingInitialized = false;
            return stopped;
        },

        // leaveAfterRecordings waits for the recording to stop, sends what is
        // still waiting to be uploaded (for up to 20 seconds; the server takes
        // an ended attempt's recordings for 10 minutes), then opens url.
        async leaveAfterRecordings(url, stopped) {
            try { await stopped; } catch (e) {}
            const q = window.recordingQueue;
            if (q && q.submission) {
                if (await q.pending() > 0) {
                    this.showNotification('Saving your recording. This takes a few seconds.', 'info');
                    await q.flush(20000);
                }
                // No page sends an ended attempt's files later: what is
                // left is deleted, not kept on a computer someone else
                // may use next.
                await q.forget();
            }
            window.location.href = url;
        },

        // ---- Screen capture --------------------------------------------------

        newScreenCapture(onScreenLost) {
            return new ScreenCapture({
                examSubmission: exam.exam_submission,
                getServerTimeOffsetMs: function () { return serverTimeOffsetMs; },
                onScreenLost: onScreenLost,
            });
        },

        // Puts up the "Share Screen" overlay; its button calls attemptScreenCapture.
        startScreenCapture() {
            if (screenCaptureActive || !exam.enable_screen_recording) return;

            screenCapture = this.newScreenCapture(() => {
                if (examEnded) return;
                screenCaptureActive = false;
                this.banners.screenCapture = true;
                this.sendMessage('Screen recording stopped by candidate', 'Critical', 'screencapturelost');
                if (typeof playAlarm === 'function') playAlarm(true);
                this.startScreenCaptureCountdown();
            });

            this.screenCaptureOverlay = true;
        },

        attemptScreenCapture() {
            if (!screenCapture) return;
            this.screenCaptureError = '';

            var onScreenLostFn = screenCapture.onScreenLost;
            screenCapture.requestDisplayMedia().then(() => {
                var result = screenCapture.validateSelection();
                if (!result.valid) {
                    screenCapture.destroy();
                    screenCapture = this.newScreenCapture(onScreenLostFn);
                    this.screenCaptureError = result.reason;
                    return;
                }
                screenCaptureActive = true;
                this.screenCaptureOverlay = false;
                this.banners.screenCapture = false;
                this.cancelScreenCaptureCountdown();
                setTimeout(function () { screenCapture.captureScreenshot("Exam started"); }, 1500);
                screenCapture.startRandomCaptures();
            }).catch((err) => {
                console.warn('getDisplayMedia failed:', err);
                this.screenCaptureError = err.name === 'NotAllowedError'
                    ? 'Screen sharing was denied. Please click "Share Screen" and select your entire monitor.'
                    : 'Failed to start screen recording: ' + err.message;
            });
        },

        stopScreenCapture() {
            this.cancelScreenCaptureCountdown();
            if (screenCapture) {
                screenCapture.destroy();
                screenCapture = null;
            }
            screenCaptureActive = false;
        },

        startScreenCaptureCountdown() {
            var remaining = SCREEN_CAPTURE_GRACE_SECONDS;
            this.screenCaptureRemaining = remaining;

            screenCaptureCountdownInterval = setInterval(() => {
                remaining--;
                this.screenCaptureRemaining = remaining;
                if (remaining <= 0) {
                    this.terminateForNoScreenCapture();
                }
            }, 1000);

            this.screenCaptureOverlay = true;
        },

        cancelScreenCaptureCountdown() {
            if (screenCaptureCountdownInterval) {
                clearInterval(screenCaptureCountdownInterval);
                screenCaptureCountdownInterval = null;
            }
            if (screenCaptureTerminationTimer) {
                clearTimeout(screenCaptureTerminationTimer);
                screenCaptureTerminationTimer = null;
            }
        },

        terminateForNoScreenCapture() {
            this.terminateFor('noscreencapturetimeout', 'Exam terminated: screen recording not restored within 60 seconds.');
        },

        // terminateFor ends the exam from the page for a device or face lost
        // past its time: it tells the server, which ends the attempt and
        // records why, then leaves for the result page.
        terminateFor(warningType, message) {
            if (examEnded) return;
            examEnded = true;
            fullscreenExitedIntentionally = true;
            this.cancelScreenCaptureCountdown();
            this.cancelWebcamCountdown();
            this.faceFound();

            examCall({
                method: "submission.post_exam_message",
                type: "POST",
                args: {
                    'exam_submission': exam["exam_submission"],
                    'message': message,
                    'type_of_message': 'Critical',
                    'warning_type': warningType,
                },
                callback: () => {
                    if (detector) detector.destroy();
                    if (gazer) {
                        try { gazer.stop(); } catch (e) {}
                    }
                    const stopped = this.stopRecording();
                    this.stopScreenCapture();
                    this.leaveAfterRecordings("/exam/" + exam.exam_submission, stopped);
                },
                error: (error) => {
                    console.error("Failed to post " + warningType + ":", error);
                    window.location.href = "/exam/" + exam.exam_submission;
                }
            });
        },

        // ---- Lost webcam -----------------------------------------------------

        // webcamLost blocks the questions and, when the exam's rule says so,
        // counts down to ending the exam. A camera plugged back in reloads
        // the page, which opens it again.
        webcamLost() {
            webcamConnected = false;
            this.banners.webcam = true;
            // No camera, no face to look for: the webcam's rule applies.
            this.faceFound();
            if (exam.submission_status !== "Started" || examEnded) return;
            if (!webcamCountdown && exam.enable_video_proctoring && exam.no_webcam_terminate) {
                const lostAt = Date.now();
                const tick = () => {
                    const left = Math.max(0, Math.ceil(exam.no_webcam_seconds - (Date.now() - lostAt) / 1000));
                    this.webcamRemaining = left;
                    if (left <= 0) {
                        this.terminateFor('nowebcamtimeout', 'Exam terminated: the webcam was disconnected for ' + exam.no_webcam_seconds + ' seconds.');
                    }
                };
                tick();
                webcamCountdown = setInterval(tick, 1000);
                if (typeof playAlarm === 'function') playAlarm(true);
            }
            if (navigator.mediaDevices && navigator.mediaDevices.addEventListener && !watchingDevices) {
                watchingDevices = true;
                navigator.mediaDevices.addEventListener('devicechange', () => {
                    if (!webcamConnected) this.reconnectWebcam(false);
                });
            }
        },

        cancelWebcamCountdown() {
            if (webcamCountdown) {
                clearInterval(webcamCountdown);
                webcamCountdown = null;
            }
            this.webcamRemaining = null;
        },

        // reconnectWebcam opens the camera again and, when it answers,
        // reloads the page to start the recording and face tracking on it.
        // asked: the candidate pressed the banner's button, so a failure is
        // explained to them.
        reconnectWebcam(asked) {
            if (examEnded) return;
            acquireCameraStream().then(() => {
                reloadingForCamera = true;
                window.location.reload();
            }).catch((err) => {
                console.warn('Camera still unavailable:', err);
                if (asked) this.showNotification('The camera is still not available. Check that it is plugged in and allowed for this site.', 'error');
            });
        },

        // ---- Face out of view ------------------------------------------------

        // faceLost starts timing a face out of view: after a few seconds the
        // proctor is warned and the candidate told, and when the exam's rule
        // says so the exam ends once the face has been gone for its time. A
        // covered camera shows no face, and is timed the same way.
        faceLost() {
            if (faceLostAt !== null || faceTrackingStopped || !webcamConnected) return;
            if (exam.submission_status !== "Started" || examEnded) return;
            faceLostAt = Date.now();
            const tick = () => {
                if (faceLostAt === null) return;
                const gone = (Date.now() - faceLostAt) / 1000;
                if (gone < FACE_WARN_AFTER_SECONDS) return;
                if (!this.banners.face) {
                    this.banners.face = true;
                    if (Date.now() - faceWarnedAt > FACE_WARN_COOLDOWN_MS) {
                        faceWarnedAt = Date.now();
                        this.sendMessage('No face visible to the camera', 'Warning', 'noface');
                    }
                    if (typeof playAlarm === 'function') playAlarm(true);
                }
                if (exam.no_face_terminate) {
                    const left = Math.max(0, Math.ceil(exam.no_face_seconds - gone));
                    this.faceRemaining = left;
                    if (left <= 0) {
                        this.terminateFor('nofacetimeout', 'Exam terminated: no face was visible to the camera for ' + exam.no_face_seconds + ' seconds.');
                    }
                }
            };
            faceTimer = setInterval(tick, 1000);
        },

        // faceFound stops timing: the face is back, or is no longer looked for.
        faceFound() {
            if (faceTimer) {
                clearInterval(faceTimer);
                faceTimer = null;
            }
            faceLostAt = null;
            this.banners.face = false;
            this.faceRemaining = null;
        },

        // ---- Tab-change and monitor detection --------------------------------

        activateDetector() {
            if (!detector) {
                detectorActivatedAt = Date.now();
                detector = new InactivityDetector({
                    warningThreshold: 1,
                    onInactive: (inactiveStr, secondsInactive) => {
                        if (Date.now() - detectorActivatedAt < TAB_CHANGE_GRACE_MS) return;
                        if (!isInFullscreen()) return;
                        const tabChangeStr = `Tab changed detected for ${secondsInactive} seconds.`;
                        console.log(tabChangeStr);
                        this.sendMessage(tabChangeStr, "Warning", "tabchange");
                        if (typeof playAlarm === 'function') playAlarm(true);
                        this.examAlert(tabChangeStr, "Return to the window immediately!");
                    },
                    onActive: () => {
                        console.log("User active again");
                    },
                    onMonitorChange: (lastScreens, currentScreens) => {
                        const monitorChangeStr = `Monitor changed from ${lastScreens} to ${currentScreens}`;
                        this.sendMessage(monitorChangeStr, "Warning", "monitorchange");
                        if (typeof playAlarm === 'function') playAlarm(true);
                        this.examAlert(monitorChangeStr);
                    },
                    onScreenshot: (eventText) => {
                        if (Date.now() - detectorActivatedAt < TAB_CHANGE_GRACE_MS) return;
                        if (screenCapture && screenCaptureActive) {
                            screenCapture.captureEventScreenshot(eventText);
                        }
                    }
                });
                detector.init();
            }
        },

        // ---- Overview and navigation -----------------------------------------

        updateOverviewMap() {
            examCall({
                method: "submission.exam_overview",
                args: {
                    "exam_submission": exam.exam_submission,
                },
                success: (data) => {
                    const overview = data.message;
                    this.overview = overview;
                    const q = this.q;
                    // if this is the lastQs, change button
                    if (q) {
                        const last = q["no"] === overview["total_questions"];
                        this.navButtons.next = !last;
                        this.navButtons.finish = last;

                        // Show Previous on every question except the first.
                        this.navButtons.prev = q["no"] > 1;

                        this.answeredCount = overview.total_answered.toString().padStart(2, '0');
                        this.markedCount = overview.total_marked_for_later.toString().padStart(2, '0');
                    }

                    // populate buttons
                    if (overview.total_questions != 0) {
                        const buttons = [];
                        for (let i = 1; i <= overview.total_questions; i++) {
                            const submitted = overview.submitted[i];
                            const current = !!q && i === q["no"];
                            let cls = "";
                            // Status text for accessibility
                            let statusText = "not answered";
                            if (submitted && submitted.marked_for_later) {
                                cls = "q-review";
                                statusText = "marked for review";
                            } else if (submitted && submitted.answer) {
                                cls = "q-answered";
                                statusText = "answered";
                            }
                            if (current) cls += " current-question-btn";

                            buttons.push({
                                no: i,
                                cls: cls,
                                label: "Question " + i + " - " + statusText,
                                current: current,
                            });
                        }
                        this.gridButtons = buttons;
                    }
                },
            });
        },

        // Function to handle navigation to a specific question via navigation cards
        navigateToQuestion(qsno) {
            // Clear any pending textarea submission timeout
            clearTimeout(submitAnswerTimeout);

            const q = this.q;
            // Check if we're currently on a question and it's a subjective question
            if (q && q["type"] !== "Choices") {
                // For subjective questions, check if there's content in the textarea
                let textContent = this.textAnswer;
                let mrkForLtr = this.markedForLater;

                // Submit if there's meaningful content or if marked for later
                if ((textContent && textContent.trim() !== "") || mrkForLtr) {
                    // Submit the current subjective answer before navigating
                    examCall({
                        method: "submission.submit_question_response",
                        type: "POST",
                        // Async: navigation happens in the callback below, which already
                        // guarantees the save completes first — without freezing the UI
                        // thread the way a synchronous request did.
                        args: {
                            'exam_submission': exam["exam_submission"],
                            'qs_name': q["name"],
                            'qs_no': q["no"],
                            'answer': textContent,
                            'markdflater': mrkForLtr ? 1 : 0,
                        },
                        callback: (data) => {
                            console.log("Submitted subjective answer before navigation.");
                            // Now navigate to the new question
                            this.getQuestion(qsno);
                        },
                        error: (error) => {
                            console.error("Error submitting answer before navigation:", error);
                            // Still navigate even if submission failed
                            this.getQuestion(qsno);
                        }
                    });
                } else {
                    // No content to submit, just navigate
                    this.getQuestion(qsno);
                }
            } else if (q && q["type"] == "Choices") {
                // For multiple choice questions, use the existing auto-submit logic
                this.submitAnswer(false);
                this.getQuestion(qsno);
            } else {
                // No current question, just navigate
                this.getQuestion(qsno);
            }
        },

        // Previous: save the current answer (navigateToQuestion handles both
        // question types) then move back. Post-answer help is not triggered
        // when navigating backwards.
        previousQuestion() {
            if (this.q && this.q["no"] > 1) {
                this.navigateToQuestion(this.q["no"] - 1);
            }
        },

        // ---- The question ----------------------------------------------------

        displayQuestion(current_qs) {
            const q = {
                "exam": exam.name,
                "no": current_qs.qs_no,
                "name": current_qs.name,
                "key": exam.name + "_question_" + current_qs.qs_no,
                "multiple": current_qs.multiple,
                "type": current_qs.type,
                "question": current_qs.question,
                "description_image": current_qs.description_image,
                "option_1": current_qs.option_1,
                "option_2": current_qs.option_2,
                "option_3": current_qs.option_3,
                "option_4": current_qs.option_4,
                "option_1_image": current_qs.option_1_image,
                "option_2_image": current_qs.option_2_image,
                "option_3_image": current_qs.option_3_image,
                "option_4_image": current_qs.option_4_image,
                "answer": current_qs.answer || '',
                "marked_for_later": current_qs.marked_for_later,
                "help_show": current_qs.help_show || "Do not show",
                "help_text": current_qs.help_text || "",
                "helper_text_image": current_qs.helper_text_image || "",
                "help_minimum_reading_time": current_qs.help_minimum_reading_time || 0,
                "help_quiz": current_qs.help_quiz || []
            };

            // The answer state always belongs to the question in `q`: it is
            // loaded from the saved answer here, before any help is shown.
            this.q = q;
            this.loadAnswerState(q);

            // Reset help-shown tracking for this question on every visit so navigating
            // away and back (or clicking the question in the navigator) replays the help.
            helpShownFor.delete(q.no);

            // Pre-question help: show before revealing the question.
            if (q.help_show === "Before question" && q.help_text) {
                this.showHelpFlow(this.q, () => {
                    this.renderCurrentQuestion();
                });
                return;
            }

            this.renderCurrentQuestion();
        },

        // Fill the option list, the ticks, the text box and "Review later"
        // from the question's saved answer.
        loadAnswerState(q) {
            this.imgFailed = {};
            this.descriptionImageSrc = q["description_image"] ? (getImageSrc(q["description_image"]) || '') : '';

            if (q["type"] === "Choices") {
                const valuesToMatch = q["answer"].split(','); // Extract numeric part
                const options = [];
                ["option_1", "option_2", "option_3", "option_4"].forEach((key) => {
                    if (!q[key]) return;
                    const optImg = q[key + "_image"];
                    options.push({
                        key: key,
                        id: `option_${q["key"]}_${key}`,
                        html: q[key],
                        imageSrc: optImg ? (getImageSrc(optImg) || '') : '',
                        alt: `Image for ${key.replace('_', ' ')}`,
                        // Options that have been un-ticked keep a faint shadow.
                    });
                });
                this.options = options;
                this.selected = options
                    .filter((o) => valuesToMatch.includes(o.key.split("_")[1]))
                    .map((o) => o.key);
            } else {
                this.options = [];
                this.selected = [];
                this.textAnswer = q["answer"];
            }

            // Restore marked for later state
            this.markedForLater = !!q["marked_for_later"];
        },

        // Reveal the question form (after any pre-question help).
        renderCurrentQuestion() {
            // Hide help panels in case they were visible.
            this.show.help = false;
            this.show.helpQuiz = false;

            this.show.form = true;
        },

        questionInstruction() {
            const q = this.q;
            if (!q) return '';
            if (q["type"] == "Choices" && q["multiple"]) return "Choose all answers that apply";
            if (q["type"] == "Choices") return "Choose one answer";
            return "Enter the correct answer";
        },

        isSelected(key) {
            return this.selected.includes(key);
        },

        // An option was ticked or un-ticked: record it, then auto-save.
        toggleOption(opt, checked) {
            if (this.q["multiple"]) {
                // For checkboxes (multiple choice)
                if (checked) {
                    if (!this.selected.includes(opt.key)) this.selected.push(opt.key);
                } else {
                    this.selected = this.selected.filter((k) => k !== opt.key);
                }
            } else {
                // For radio buttons (single choice)
                this.selected = [opt.key];
            }
            this.submitAnswer();
        },

        imageFailed(key, what) {
            this.imgFailed[key] = true;
            console.warn('Failed to load ' + what + ' image');
        },

        // "Review later" was switched.
        onMarkedChange() {
            // Only auto-submit for multiple choice questions
            if (this.q && this.q["type"] == "Choices") {
                this.submitAnswer();
            }
        },

        // ---- Proctor messages ------------------------------------------------

        // A proctoring event, posted to the proctor.
        sendMessage(message, messageType, warningType) {
            // Nothing is reported before the exam is started.
            if (exam.submission_status === "Started") {
                examCall({
                    method: "submission.post_exam_message",
                    type: "POST",
                    args: {
                        'exam_submission': exam["exam_submission"],
                        'message': message,
                        'type_of_message': messageType,
                        'warning_type': warningType,
                        'from': "Candidate"
                    },
                    callback: (data) => {
                        console.log(data);
                    },
                });
            }
        },

        // reportRecordingQuality tells the server the webcam recording moved
        // from one level to another (from -1: it started at level), for
        // the reasons of recordingQuality.js. The server writes the
        // proctor's note.
        reportRecordingQuality(level, from, reasons) {
            if (exam.submission_status !== "Started") return;
            examCall({
                method: "submission.post_recording_quality",
                type: "POST",
                args: {
                    'exam_submission': exam["exam_submission"],
                    'level': level,
                    'from': from,
                    'reasons': (reasons || []).join(","),
                },
                callback: () => {},
                error: (error) => {
                    console.warn("Failed to report the recording quality:", error);
                },
            });
        },

        // What the candidate typed in the chat box.
        sendChatMessage() {
            var message = this.chatInput.trim();
            if (message) {
                examCall({
                    method: "submission.post_exam_message",
                    type: "POST",
                    args: {
                        'exam_submission': exam["exam_submission"],
                        'message': message,
                        'type_of_message': 'General',
                        'warning_type': '',
                    },
                    callback: (data) => {
                        this.chatInput = '';
                        this.updateMessages();
                    },
                });
            }
        },

        // Candidate/proctor message sync: fetch on the `exam_message` push,
        // on reconnect, and on the adaptive poll.
        startMessageSync() {
            const examSubmission = exam["exam_submission"];
            const poll = examAdaptivePoll(() => { this.updateMessages(); }, 3000, 30000);
            examRealtimeOn("exam_message", function (data) {
                if (data && data.exam_submission === examSubmission) poll.now();
            }, poll.now);
            return poll;
        },

        updateMessages() {
            examCall({
                method: "submission.exam_messages",
                args: {
                    'exam_submission': exam["exam_submission"],
                },
                callback: (data) => {
                    const msgData = data.message["messages"];
                    this.msgCount = msgData.length;
                    // Add the messages not seen yet.
                    msgData.forEach(chatmsg => {
                        // check msg already processed
                        if (seenMessages.includes(chatmsg.creation)) {
                            return;
                        }

                        if (chatmsg.type_of_message === "Critical") {
                            // Blocking, acknowledged alert with an audible alarm. The
                            // page navigates only when the candidate clicks OK — no
                            // silent auto-reload that wipes the notice before it's read.
                            this.criticalExamAlert(chatmsg.message, function () {
                                window.location.reload();
                            });
                        } else {
                            // Shown with x-text: a message is another person's
                            // text and is never inserted as HTML.
                            this.chatMessages.push({
                                creation: chatmsg.creation,
                                message: chatmsg.message,
                                type: chatmsg.type_of_message,
                                from: chatmsg.from,
                            });
                        }

                        seenMessages.push(chatmsg.creation);
                    });
                },
            });
        },

        // "2 minutes ago" for a chat bubble; re-read on every chatTick.
        chatAgo(timestamp) {
            this.chatTick;
            return timeAgo(timestamp);
        },

        // Clicking into the chat box brings the latest messages into view.
        scrollChatToBottom() {
            const el = this.$refs.chatMessages;
            if (el) el.scrollTop = el.scrollHeight;
        },

        // ---- Start, fetch, submit, end ---------------------------------------

        isWebcamGated() {
            if (!exam.enable_video_proctoring) return false;
            if (webcamConnected) return false;
            this.showNotification('Webcam disconnected. Please reconnect your camera to continue.', 'error');
            return true;
        },

        endExam(isAutoSubmit) {
            if (!examEnded) {
                fullscreenExitedIntentionally = true;
                examCall({
                    method: "submission.end_exam",
                    type: "POST",
                    args: {
                        "exam_submission": exam["exam_submission"],
                    },
                    callback: (data) => {
                        examEnded = true;
                        // Stop all proctoring emitters before tearing down recording so
                        // none of them post a warning during the normal-finish teardown.
                        if (detector) {
                            detector.destroy();
                        }
                        if (gazer) {
                            try { gazer.stop(); } catch (e) {}
                        }
                        const stopped = this.stopRecording();
                        this.stopScreenCapture();
                        this.leaveAfterRecordings(isAutoSubmit
                            ? "/exam?auto_submitted=1&submission=" + encodeURIComponent(exam.exam_submission)
                            : "/exam/" + exam.exam_submission, stopped);
                    }
                });
            }
        },

        startExam() {
            // Check if media permissions are granted before starting exam (only if video proctoring is enabled)
            if (!this.checkMediaPermissionsBeforeStart()) {
                return; // Don't start exam if permissions not granted
            }
            // The camera must see the candidate. Only once face tracking
            // runs: a computer that cannot run it may still start.
            if (exam.enable_video_proctoring && faceTrackingWorks && !faceTrackingStopped && !faceCurrentlyVisible) {
                this.showNotification('Your face is not visible to the camera. Uncover the camera and face the screen, then start the exam.', 'error');
                return;
            }

            if (exam.exam_mode !== "Training" && !exam.in_seb) {
                this.enterFullscreen();
            }
            if (exam.enable_screen_recording) {
                this.startScreenCapture();
            }

            examCall({
                method: "submission.start_exam",
                type: "POST",
                args: {
                    "exam_submission": exam["exam_submission"],
                },
                callback: (data) => {
                    // Update the exam end_time with the value returned from the server
                    if (data.message && data.message.end_time) {
                        exam.end_time = data.message.end_time;
                    }

                    this.show.form = true;
                    location.reload();
                }
            });
        },

        getQuestion(qsno) {
            if (this.isWebcamGated()) return;
            // Clear any pending textarea submission timeout
            clearTimeout(submitAnswerTimeout);
            // Callers (Next click, navigateToQuestion, subjective branches) save the
            // current answer before invoking getQuestion, so no save is done here.
            examCall({
                method: "submission.get_question",
                type: "POST",
                args: {
                    "exam_submission": exam["exam_submission"],
                    "qsno": qsno,
                },
                callback: (data) => {
                    // Hide exam summary and show quiz form
                    this.show.summary = false;
                    this.show.form = true;
                    this.displayQuestion(data.message);
                    currentQsNo = data.message.qs_no;
                    this.updateOverviewMap();
                }
            });
        },

        // The "are you sure" page before submitting the exam.
        showSubmitConfirmPage() {
            // A second click while the summary loads or is up would record the
            // panels as already hidden, and "Go back" would then restore nothing.
            if (summaryPending || this.show.summary) return;
            summaryPending = true;

            // Clear any pending textarea submission timeout
            clearTimeout(submitAnswerTimeout);

            // Submit the current answer before showing the summary only for multiple choice questions
            if (this.q && this.q["type"] == "Choices") {
                this.submitAnswer(false);
            }

            // Remember which panels were visible so "Go back" restores exactly
            // those: with help on screen the question form is hidden.
            const visibleBefore = {
                form: this.show.form,
                help: this.show.help,
                helpQuiz: this.show.helpQuiz,
                nav: this.show.nav,
            };
            this.show.help = false;
            this.show.helpQuiz = false;
            this.show.nav = false;

            // user wants to end the exam
            // Need to fetch the latest overview data to reflect changes from the last question
            examCall({
                method: "submission.exam_overview",
                args: {
                    "exam_submission": exam.exam_submission,
                },
                // Async: the summary is rendered in the success handler below, which
                // already runs after the data arrives — no need to freeze the UI.
                success: (data) => {
                    this.overview = data.message;
                    this.summary = {
                        total: data.message.total_questions,
                        answered: data.message.total_answered,
                        marked: data.message.total_marked_for_later,
                    };
                    summaryRestore = visibleBefore;

                    this.show.summary = true;
                    this.show.form = false;
                },
                error: () => {
                    // No summary: put back what was on screen.
                    this.show.help = visibleBefore.help;
                    this.show.helpQuiz = visibleBefore.helpQuiz;
                    this.show.nav = visibleBefore.nav;
                },
                always: () => {
                    summaryPending = false;
                }
            });
        },

        // "Go back" on the summary page.
        closeSubmitConfirmPage() {
            this.show.summary = false;
            this.show.form = summaryRestore.form;
            this.show.help = summaryRestore.help;
            this.show.helpQuiz = summaryRestore.helpQuiz;
            this.show.nav = summaryRestore.nav;
        },

        // Save the answer on screen. With loadNext (Next/Submit), move on
        // afterwards; without it this is the auto-save of a choice.
        submitAnswer(loadNext) {
            // If a save is already in flight, drop this call. If the dropped call was a
            // Next/Finish click, remember it so the in-flight callback navigates after
            // the save resolves — preserves ordering without using deprecated sync XHR.
            if (isSubmittingAnswer) {
                if (loadNext) {
                    pendingNavigation = true;
                }
                return;
            }

            const q = this.q;
            if (!q) return;

            let answer;
            var mrkForLtr = this.markedForLater ? 1 : 0;
            if (q["type"] == "Choices") {
                // The ticked options, in the order they are listed.
                answer = this.options
                    .filter((o) => this.selected.includes(o.key))
                    .map((o) => o.key.split("_")[1])
                    .join(",");
            } else {
                answer = this.textAnswer;
                // For subjective questions, only submit when explicitly navigating (loadNext = true)
                // or when marked for later, but not for auto-save
                if (!loadNext && !mrkForLtr) {
                    // Don't auto-save subjective answers unless marked for later
                    return;
                }

                // When navigating (loadNext = true), handle empty subjective answers
                if (loadNext && !mrkForLtr && (!answer || answer.trim() === "")) {
                    // Don't submit empty subjective answers when navigating, just load next question
                    if (q["no"] < this.overview["total_questions"]) {
                        let nextQs = q["no"] + 1;
                        // getQuestion's callback refreshes the overview map.
                        this.getQuestion(nextQs);
                    } else {
                        this.showSubmitConfirmPage();
                    }
                    return;
                }
            }

            isSubmittingAnswer = true;
            examCall({
                method: "submission.submit_question_response",
                type: "POST",
                args: {
                    'exam_submission': exam["exam_submission"],
                    'qs_name': q["name"],
                    'qs_no': q["no"],
                    'answer': answer,
                    'markdflater': mrkForLtr,
                },
                callback: (data) => {
                    isSubmittingAnswer = false;

                    const shouldNavigate = loadNext || pendingNavigation;
                    pendingNavigation = false;

                    // If the user has manually moved to a different question while this save
                    // was in flight (e.g. clicked a question button), don't override their
                    // choice with a forced "next".
                    const currentQuestion = this.q;
                    const userStillOnSavedQs = currentQuestion && currentQuestion["no"] === data.message.qs_no;

                    if (shouldNavigate && userStillOnSavedQs) {
                        const advance = () => {
                            if (data.message.qs_no < this.overview["total_questions"]) {
                                let nextQs = data.message.qs_no + 1;
                                // getQuestion's callback refreshes the overview map, so
                                // we don't issue a second (redundant) updateOverviewMap.
                                this.getQuestion(nextQs);
                            } else {
                                this.showSubmitConfirmPage();
                            }
                        };

                        const helpShow = currentQuestion.help_show;
                        const isMCQ = currentQuestion.type === "Choices";
                        const isWrong = isMCQ && data.message.is_correct === 0;
                        const notMarkedForLater = mrkForLtr !== 1;
                        const triggerPostHelp =
                            notMarkedForLater &&
                            !!currentQuestion.help_text &&
                            !helpShownFor.has(currentQuestion.no) &&
                            (helpShow === "After any answer" ||
                                (helpShow === "After wrong answer" && isWrong));

                        if (triggerPostHelp) {
                            this.showHelpFlow(currentQuestion, advance);
                        } else {
                            advance();
                        }
                    }
                },
                error: (error) => {
                    console.error("Error submitting answer:", error);
                    isSubmittingAnswer = false;
                    if (loadNext || pendingNavigation) {
                        pendingNavigation = false;
                        this.showNotification("Could not save your answer. Please try again.", "error");
                    }
                }
            });
        },

        // ---- Help text and quick quiz ----------------------------------------

        // Lock the question navigator and Previous/Next while help is on screen.
        setHelpNavigationLock(locked) {
            this.helpLocked = locked;
        },

        showHelpFlow(qs, onDone) {
            const qsNo = qs.no != null ? qs.no : qs.qs_no;
            helpShownFor.add(qsNo);
            this.setHelpNavigationLock(true);
            this.show.form = false;
            this.show.helpQuiz = false;

            const helpType = qs.help_type || "Text";

            const help = {
                title: qs.help_show === "Before question"
                    ? "Read before next question"
                    : "Learn more about previous question",
                step: '',
                html: '',
                imageSrc: '',
                imageFailed: false,
                embedUrl: '',
                embedTitle: '',
                timerText: '',
                canContinue: false,
            };

            if (helpType === "Text") {
                help.html = qs.help_text || "";
                if (qs.helper_text_image) {
                    help.imageSrc = getImageSrc(qs.helper_text_image) || '';
                }
            } else if (qs.help_embed_url) {
                help.embedUrl = qs.help_embed_url;
                help.embedTitle = helpType === "YouTube Video" ? "YouTube video" : "Google Slides presentation";
            }

            const quiz = qs.help_quiz || [];
            const totalSteps = 1 + quiz.length;
            help.step = `1/${totalSteps}`;
            this.help = help;
            this.show.help = true;

            // Continue stays disabled until the minimum reading time is over.
            helpContinueAction = () => {
                if (quiz.length === 0) {
                    this.show.help = false;
                    this.setHelpNavigationLock(false);
                    onDone();
                } else {
                    this.showHelpQuiz(quiz, totalSteps, onDone);
                }
            };

            this.startHelpReadingTimer(qs.help_minimum_reading_time || 0, () => {
                this.help.canContinue = true;
            });
        },

        helpContinue() {
            if (helpContinueAction) helpContinueAction();
        },

        startHelpReadingTimer(seconds, onComplete) {
            if (helpReadingTimer) {
                clearInterval(helpReadingTimer);
                helpReadingTimer = null;
            }
            const total = Math.max(0, Math.floor(seconds));
            if (total === 0) {
                this.help.timerText = "";
                onComplete();
                return;
            }
            let remaining = total;
            this.help.timerText = `Please read for ${remaining}s before continuing`;
            helpReadingTimer = setInterval(() => {
                remaining -= 1;
                if (remaining <= 0) {
                    clearInterval(helpReadingTimer);
                    helpReadingTimer = null;
                    this.help.timerText = "";
                    onComplete();
                } else {
                    this.help.timerText = `Please read for ${remaining}s before continuing`;
                }
            }, 1000);
        },

        showHelpQuiz(quiz, totalSteps, onDone) {
            this.show.help = false;
            this.show.helpQuiz = true;

            helpQuizRun = { quiz: quiz, idx: 0, totalSteps: totalSteps, onDone: onDone };
            this.renderHelpQuizRow();
        },

        // Put the quiz's current row on screen, unanswered.
        renderHelpQuizRow() {
            const run = helpQuizRun;
            const row = run.quiz[run.idx];
            const choices = [];
            ["1", "2", "3"].forEach(function (n) {
                const choice = row["choice_" + n];
                if (!choice) return;
                choices.push({ n: n, text: choice });
            });
            this.hq = {
                step: `${run.idx + 2}/${run.totalSteps}`,
                question: row.quiz_question,
                correct: String(row.correct_choice),
                choices: choices,
                picked: '',
                feedback: '',
                feedbackClass: '',
                answered: false,
            };
        },

        helpQuizSubmit() {
            const hq = this.hq;
            const correct = hq.correct;
            const picked = hq.picked;
            if (!picked) {
                hq.feedback = "No answer selected.";
                hq.feedbackClass = "incorrect";
                return;
            }
            if (picked === correct) {
                hq.feedback = "Correct.";
                hq.feedbackClass = "correct";
            } else {
                hq.feedback = `Incorrect. Correct answer: ${correct}.`;
                hq.feedbackClass = "incorrect";
            }
            hq.answered = true;
        },

        helpQuizContinue() {
            const run = helpQuizRun;
            if (!run) return;
            run.idx += 1;
            if (run.idx >= run.quiz.length) {
                this.show.helpQuiz = false;
                this.setHelpNavigationLock(false);
                helpQuizRun = null;
                run.onDone();
            } else {
                this.renderHelpQuizRow();
            }
        },
    };
}
