// recordingQuality.js — steps the webcam recording down on a computer that
// cannot keep up, and back up once it can.
//
// The exam page (examform.js) cuts the recording into 10-second chunks. At
// each cut it calls review() with what it saw during that chunk; review()
// answers the level to record the next chunk at. A level sets the frame
// width, frames a second and bitrate of the recording, and how often face
// tracking looks at the camera.
//
// What counts as strain, in one chunk:
//   cpu     the browser reports serious or critical CPU pressure
//           (PressureObserver; Chrome and Edge)
//   busy    long tasks blocked the page for a quarter of the time or more
//           (Chrome and Edge)
//   frames  the page drew under half of the camera's frames onto the
//           watermark canvas (requestVideoFrameCallback; not Firefox)
//   upload  six or more recordings are waiting to be uploaded
// While the page is hidden the browser slows it on purpose, so a chunk with
// a hidden moment does not count busy or frames.
//
// Two strained chunks in a row step down one level; five minutes without
// strain step back up one. Each time a raised level has to come down again,
// the wait to raise it doubles, up to 20 minutes, so a computer on the edge
// does not swing between two levels. A computer the browser reports as small (two
// cores or fewer, or 2 GB of memory or less) starts one level down.
(function () {
    var LEVELS = [
        { name: "normal", width: 480, fps: 10, bitsPerSecond: 100000, gazeFps: 10 },
        { name: "reduced", width: 360, fps: 6, bitsPerSecond: 60000, gazeFps: 7 },
        { name: "minimal", width: 320, fps: 4, bitsPerSecond: 40000, gazeFps: 5 },
    ];
    var STEP_DOWN_AFTER = 2;
    var STEP_UP_AFTER = 30;
    var STEP_UP_AFTER_MOST = 120;
    var LONG_TASK_SHARE = 0.25;
    var FRAME_SHARE = 0.5;
    var MIN_FRAMES = 10;
    var BACKLOG_FILES = 6;

    var REASONS = {
        cpu: "the computer reports heavy CPU load",
        busy: "the page is slow to respond",
        frames: "camera frames are being missed",
        upload: "uploads are falling behind",
        small: "the computer is small",
    };

    // startLevel picks the first level from what the browser says of the
    // computer. Browsers round these numbers or leave them out, so they only
    // decide where to start.
    function startLevel(nav) {
        var cores = (nav && nav.hardwareConcurrency) || 0;
        var memory = (nav && nav.deviceMemory) || 0;
        if ((cores && cores <= 2) || (memory && memory <= 2)) return 1;
        return 0;
    }

    // RecordingQuality: options.navigator and options.document stand in for
    // the page's (tests); options.onChange(level, from, reasons) is called
    // whenever review() moves to another level.
    function RecordingQuality(options) {
        options = options || {};
        this.nav = options.navigator || window.navigator;
        this.doc = options.document || window.document;
        this.onChange = options.onChange || function () {};
        this.level = startLevel(this.nav);
        this.strained = 0;
        this.calm = 0;
        this.upAfter = STEP_UP_AFTER;
        this.raised = false;
        this.pressure = null;
        this.longTaskMs = 0;
        this.hiddenSeen = !!this.doc.hidden;
        this.observers = [];
        this.onVisibility = null;
    }

    RecordingQuality.LEVELS = LEVELS;
    RecordingQuality.REASONS = REASONS;

    // current is the level to record at now.
    RecordingQuality.prototype.current = function () {
        return LEVELS[this.level];
    };

    // startReasons says why the first level is below normal, or nothing.
    RecordingQuality.prototype.startReasons = function () {
        return this.level > 0 ? ["small"] : [];
    };

    // start watches CPU pressure, long tasks and the page's visibility,
    // where the browser offers them.
    RecordingQuality.prototype.start = function () {
        var self = this;
        var win = this.doc.defaultView || window;
        if (typeof win.PressureObserver === "function") {
            try {
                var po = new win.PressureObserver(function (records) {
                    if (records.length) self.pressure = records[records.length - 1].state;
                });
                var p = po.observe("cpu", { sampleInterval: 2000 });
                if (p && p.catch) p.catch(function () {});
                this.observers.push(po);
            } catch (e) {}
        }
        try {
            var types = (win.PerformanceObserver && win.PerformanceObserver.supportedEntryTypes) || [];
            if (types.indexOf("longtask") >= 0) {
                var lo = new win.PerformanceObserver(function (list) {
                    list.getEntries().forEach(function (e) { self.longTaskMs += e.duration; });
                });
                lo.observe({ type: "longtask" });
                this.observers.push(lo);
            }
        } catch (e) {}
        this.onVisibility = function () {
            if (self.doc.hidden) self.hiddenSeen = true;
        };
        this.doc.addEventListener("visibilitychange", this.onVisibility);
    };

    RecordingQuality.prototype.stop = function () {
        this.observers.forEach(function (o) {
            try { o.disconnect(); } catch (e) {}
        });
        this.observers = [];
        if (this.onVisibility) this.doc.removeEventListener("visibilitychange", this.onVisibility);
        this.onVisibility = null;
    };

    // review takes what one chunk saw and returns the level for the next.
    //   ms         how long the chunk was
    //   presented  camera frames the watermark <video> showed (null: unknown)
    //   handled    of those, how many the page got to
    //   backlog    recordings waiting to be uploaded (null: unknown)
    RecordingQuality.prototype.review = function (seen) {
        seen = seen || {};
        var ms = seen.ms || 0;
        var reasons = [];
        var visible = !this.hiddenSeen && !this.doc.hidden;
        if (this.pressure === "serious" || this.pressure === "critical") reasons.push("cpu");
        if (visible && ms > 0 && this.longTaskMs >= ms * LONG_TASK_SHARE) reasons.push("busy");
        if (visible && seen.presented != null && seen.presented >= MIN_FRAMES &&
            seen.handled < seen.presented * FRAME_SHARE) reasons.push("frames");
        if (seen.backlog != null && seen.backlog >= BACKLOG_FILES) reasons.push("upload");

        this.longTaskMs = 0;
        this.hiddenSeen = !!this.doc.hidden;

        var from = this.level;
        if (reasons.length) {
            this.calm = 0;
            this.strained++;
            if (this.strained >= STEP_DOWN_AFTER && this.level < LEVELS.length - 1) {
                this.level++;
                this.strained = 0;
                if (this.raised) this.upAfter = Math.min(this.upAfter * 2, STEP_UP_AFTER_MOST);
                this.raised = false;
            }
        } else {
            this.strained = 0;
            this.calm++;
            if (this.calm >= this.upAfter && this.level > 0) {
                this.level--;
                this.calm = 0;
                this.raised = true;
            }
        }
        if (this.level !== from) this.onChange(this.level, from, reasons);
        return this.current();
    };

    // describe is the proctor's note for a move from one level to another.
    RecordingQuality.describe = function (level, from, reasons) {
        var l = LEVELS[level];
        var what = l.width + " pixels wide, " + l.fps + " frames a second";
        if (from != null && level < from) return "Recording quality raised to " + what + ".";
        var why = (reasons || []).map(function (r) { return REASONS[r] || r; }).join(", ");
        return "Recording quality lowered to " + what + (why ? ": " + why : "") + ".";
    };

    window.RecordingQuality = RecordingQuality;
})();
