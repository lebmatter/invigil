// recordingQueue.js — keeps webcam chunks and screenshots until the server
// has them.
//
// Each file is saved in the browser (IndexedDB) as soon as it is recorded,
// then uploaded oldest first: an upload ticket from the server, then a PUT
// of the file to the URL it names. A file leaves the queue only once the
// server has stored it, or when the server says it never will (the attempt
// is over, its upload allowance is used up, the file is refused). A dropped
// connection, a busy server (503) or a reload only delays it: the queue
// tries again after growing, randomised waits, and a reloaded exam page
// carries on where the last one stopped.
//
// Videos and screenshots drain in separate lanes, each no faster than the
// server issues their tickets (one video ticket per 5 s, one screenshot
// ticket per 2 s, per attempt). Where IndexedDB is not available (some
// private windows) the queue keeps files in memory instead.
//
// A computer may be shared: an exam hall's, a library's. Each file is kept
// with whose it is, and a page that opens the queue deletes every other
// user's files at once (they are recordings of someone else, and only
// their own page could send them), the same user's files of another
// attempt after OTHER_ATTEMPT_MS (the server takes an ended attempt's files
// for 10 minutes). An attempt that ends deletes what it could not send
// (forget), and logging out deletes the whole store (invigil.js, by
// DB_NAME).
//
// Usage: recordingQueue.start(submission, user); recordingQueue.add("video",
// blob); await recordingQueue.flush(ms) and recordingQueue.forget() before
// leaving the page.
(function () {
    "use strict";

    // Logging out deletes this database by name (invigil.js).
    var DB_NAME = "invigil-recordings";
    var STORE = "files";
    // The most kept waiting in the browser; past it the oldest go.
    var MAX_BYTES = 200 * 1024 * 1024;
    // The same user's files of another attempt are kept this long, for its
    // own page: a little over the 10 minutes the server takes them for.
    var OTHER_ATTEMPT_MS = 15 * 60 * 1000;
    // A ticket is used again after a failed PUT while it has this long left.
    var TICKET_MARGIN_MS = 10000;

    var LANES = {
        video: {
            method: "submission.get_video_upload_url",
            sizeArg: "chunk_size",
            every: 5200,
        },
        screenshot: {
            method: "submission.get_screenshot_upload_url",
            sizeArg: "file_size",
            type: "image/jpeg",
            every: 2200,
        },
    };

    // videoFormat is the format of a webcam chunk, by its type: "mp4" from
    // a browser that cannot record WebM (Safari before 18.4), else "webm".
    function videoFormat(blob) {
        return /^video\/mp4\b/i.test((blob && blob.type) || "") ? "mp4" : "webm";
    }

    // typeOf is the Content-Type a waiting file is sent with.
    function typeOf(kind, item) {
        return LANES[kind].type || "video/" + videoFormat(item.blob);
    }

    // backoff is the wait before try n+1 after n failures: 1 s, 2 s, 4 s ...
    // up to 30 s, plus up to 2 s at random so pages do not retry together.
    function backoff(failures) {
        var base = Math.min(30000, 1000 * Math.pow(2, Math.max(0, failures - 1)));
        return base + Math.random() * 2000;
    }

    // ---- storage: IndexedDB, or memory -------------------------------------

    function openDB() {
        return new Promise(function (resolve) {
            var req;
            try {
                if (!window.indexedDB) return resolve(null);
                req = window.indexedDB.open(DB_NAME, 1);
            } catch (e) {
                return resolve(null);
            }
            req.onupgradeneeded = function () {
                var s = req.result.createObjectStore(STORE, { keyPath: "id", autoIncrement: true });
                s.createIndex("lane", ["submission", "kind"]);
            };
            req.onsuccess = function () { resolve(req.result); };
            req.onerror = function () { resolve(null); };
            req.onblocked = function () { resolve(null); };
        });
    }

    function Store(db) {
        this.db = db;
        this.mem = [];
        this.seq = 0;
    }

    Store.prototype._tx = function (mode, fn) {
        var db = this.db;
        return new Promise(function (resolve, reject) {
            var t = db.transaction(STORE, mode);
            var out;
            fn(t.objectStore(STORE), function (v) { out = v; });
            t.oncomplete = function () { resolve(out); };
            t.onerror = t.onabort = function () { reject(t.error); };
        });
    };

    // add keeps a file; it falls back to memory if the browser will not
    // store it (no room, private window).
    Store.prototype.add = function (item) {
        var self = this;
        var inMemory = function () {
            item.id = "m" + (++self.seq);
            self.mem.push(item);
            return item.id;
        };
        if (!this.db) return Promise.resolve(inMemory());
        return this._tx("readwrite", function (s, set) {
            var r = s.add(item);
            r.onsuccess = function () { set(r.result); };
        }).catch(inMemory);
    };

    // list returns an attempt's waiting files of one kind, oldest first.
    Store.prototype.list = function (submission, kind) {
        var mem = this.mem.filter(function (it) { return it.submission === submission && it.kind === kind; });
        if (!this.db) return Promise.resolve(mem);
        return this._tx("readonly", function (s, set) {
            var r = s.index("lane").getAll(window.IDBKeyRange.only([submission, kind]));
            r.onsuccess = function () { set(r.result); };
        }).then(function (stored) {
            return stored.concat(mem).sort(function (a, b) { return a.at - b.at; });
        }, function () { return mem; });
    };

    // all returns every waiting file, of any attempt.
    Store.prototype.all = function () {
        var mem = this.mem.slice();
        if (!this.db) return Promise.resolve(mem);
        return this._tx("readonly", function (s, set) {
            var r = s.getAll();
            r.onsuccess = function () { set(r.result); };
        }).then(function (stored) { return stored.concat(mem); }, function () { return mem; });
    };

    Store.prototype.remove = function (id) {
        if (typeof id === "string" && id.charAt(0) === "m") {
            this.mem = this.mem.filter(function (it) { return it.id !== id; });
            return Promise.resolve();
        }
        if (!this.db) return Promise.resolve();
        return this._tx("readwrite", function (s) { s.delete(id); }).catch(function () {});
    };

    // ---- the queue ----------------------------------------------------------

    function RecordingQueue() {
        this.submission = null;
        this.owner = null;
        this.store = null;
        this.ready = null;
        this.hurry = false;
        this.lanes = {};
        var self = this;
        Object.keys(LANES).forEach(function (kind) {
            self.lanes[kind] = { running: false, again: false, failures: 0, lastTicket: 0, tickets: {}, wake: null };
        });
        window.addEventListener("online", function () { self._wakeAll(); });
    }

    // start opens the queue for an attempt of a user (who it is to the
    // site: their email) and sends anything a previous page of it left
    // behind.
    RecordingQueue.prototype.start = function (submission, owner) {
        if (this.submission === submission && this.ready) return this.ready;
        this.submission = submission;
        this.owner = owner || null;
        var self = this;
        this.ready = openDB().then(function (db) {
            self.store = new Store(db);
            return self._prune();
        }).then(function () {
            Object.keys(LANES).forEach(function (kind) { self._kick(kind); });
        });
        return this.ready;
    };

    // add keeps a recorded file ("video" or "screenshot") and sends it.
    RecordingQueue.prototype.add = function (kind, blob) {
        if (!LANES[kind] || !blob || !blob.size || !this.submission) return Promise.resolve();
        var self = this;
        var item = { submission: this.submission, owner: this.owner, kind: kind, blob: blob, size: blob.size, at: Date.now() };
        return this.ready.then(function () {
            return self.store.add(item);
        }).then(function () {
            return self._prune();
        }).then(function () {
            self._kick(kind);
        });
    };

    // pending is how many of this attempt's files are still waiting.
    RecordingQueue.prototype.pending = function () {
        if (!this.store) return Promise.resolve(0);
        var sub = this.submission;
        return this.store.all().then(function (items) {
            return items.filter(function (it) { return it.submission === sub; }).length;
        });
    };

    // flush sends what is waiting, retrying quickly, and resolves with how
    // many files are left when they are all sent or after ms.
    RecordingQueue.prototype.flush = function (ms) {
        var self = this;
        var deadline = Date.now() + ms;
        if (!this.ready) return Promise.resolve(0);
        this.hurry = true;
        this._wakeAll();
        return this.ready.then(function check() {
            return self.pending().then(function (n) {
                if (n === 0 || Date.now() >= deadline) {
                    self.hurry = false;
                    return n;
                }
                return new Promise(function (r) { setTimeout(r, 250); }).then(check);
            });
        });
    };

    // forget deletes what is left of this attempt's files. Call it once the
    // attempt has ended and flush has sent what it could.
    RecordingQueue.prototype.forget = function () {
        var self = this;
        var sub = this.submission;
        if (!this.store || !sub) return Promise.resolve();
        return this.store.all().then(function (items) {
            return Promise.all(items.filter(function (it) { return it.submission === sub; })
                .map(function (it) { return self.store.remove(it.id); }));
        });
    };

    // _prune drops other users' files, files of the user's other attempts
    // after a while, and the oldest files when too much is waiting. A file
    // kept before files had an owner counts as someone else's.
    RecordingQueue.prototype._prune = function () {
        var self = this;
        return this.store.all().then(function (items) {
            var now = Date.now();
            var drop = [];
            var keep = [];
            items.forEach(function (it) {
                if (it.submission === self.submission && it.owner === self.owner) keep.push(it);
                else if (!self.owner || it.owner !== self.owner) drop.push(it);
                else if (now - it.at > OTHER_ATTEMPT_MS) drop.push(it);
                else keep.push(it);
            });
            keep.sort(function (a, b) { return a.at - b.at; });
            var total = keep.reduce(function (n, it) { return n + it.size; }, 0);
            while (total > MAX_BYTES && keep.length > 1) {
                var old = keep.shift();
                total -= old.size;
                drop.push(old);
                console.warn("Recording queue full; dropping the oldest file");
            }
            return Promise.all(drop.map(function (it) { return self.store.remove(it.id); }));
        });
    };

    RecordingQueue.prototype._wakeAll = function () {
        var self = this;
        Object.keys(this.lanes).forEach(function (kind) {
            var lane = self.lanes[kind];
            if (lane.wake) lane.wake();
            else self._kick(kind);
        });
    };

    // _sleep waits, or less if the lane is woken (back online, flush).
    RecordingQueue.prototype._sleep = function (lane, ms) {
        return new Promise(function (resolve) {
            var t = setTimeout(done, ms);
            function done() {
                clearTimeout(t);
                lane.wake = null;
                resolve();
            }
            lane.wake = done;
        });
    };

    RecordingQueue.prototype._kick = function (kind) {
        var lane = this.lanes[kind];
        if (!this.store || !this.submission) return;
        if (lane.running) {
            lane.again = true;
            return;
        }
        lane.running = true;
        var self = this;
        this._run(kind).catch(function (err) {
            console.error("Recording queue:", err);
        }).then(function () {
            lane.running = false;
            if (lane.again) {
                lane.again = false;
                self._kick(kind);
            }
        });
    };

    RecordingQueue.prototype._run = async function (kind) {
        var lane = this.lanes[kind];
        var sub = this.submission;
        for (;;) {
            lane.again = false;
            var items = await this.store.list(sub, kind);
            if (!items.length || sub !== this.submission) return;
            var item = items[0];
            var outcome = await this._send(kind, item);
            if (outcome === "done" || outcome === "drop") {
                delete lane.tickets[item.id];
                lane.failures = 0;
                await this.store.remove(item.id);
                continue;
            }
            if (outcome === "over") {
                // The server takes nothing more of this attempt.
                for (var i = 0; i < items.length; i++) {
                    delete lane.tickets[items[i].id];
                    await this.store.remove(items[i].id);
                }
                return;
            }
            // "retry"
            lane.failures++;
            await this._sleep(lane, this.hurry ? 500 + Math.random() * 1000 : backoff(lane.failures));
        }
    };

    // _ticket gets an upload ticket for a file, or says why not.
    RecordingQueue.prototype._ticket = async function (kind, item) {
        var lane = this.lanes[kind];
        var cfg = LANES[kind];
        var held = lane.tickets[item.id];
        if (held && held.until - Date.now() > TICKET_MARGIN_MS) return { ticket: held };
        delete lane.tickets[item.id];

        // Space tickets out as the server does.
        var wait = lane.lastTicket + cfg.every - Date.now();
        if (wait > 0) await this._sleep(lane, wait);
        lane.lastTicket = Date.now();

        var args = { exam_submission: item.submission };
        args[cfg.sizeArg] = item.size;
        if (kind === "video") args.format = videoFormat(item.blob);
        var r;
        try {
            r = await examCall({ method: cfg.method, type: "POST", args: args, silent: true });
        } catch (err) {
            var status = (err && err.status) || 0;
            var msg = (err && err.message) || "";
            if (status === 429 && /allowance/i.test(msg)) return { outcome: "drop" };
            if (status === 400) return { outcome: "drop" };
            if (status === 403 || status === 404) return { outcome: "over" };
            return { outcome: "retry" }; // offline, 401, 429, 5xx
        }
        var t = r && r.message;
        if (!t || !t.url) return { outcome: "retry" };
        t.until = Date.now() + (t.expires_in || 60) * 1000;
        lane.tickets[item.id] = t;
        return { ticket: t };
    };

    // _send uploads one file: "done", "drop" (never will be taken),
    // "over" (the attempt takes no more) or "retry".
    RecordingQueue.prototype._send = async function (kind, item) {
        var lane = this.lanes[kind];
        var got = await this._ticket(kind, item);
        if (!got.ticket) return got.outcome;
        var t = got.ticket;
        var res;
        try {
            res = await fetch(t.url, {
                method: t.method || "PUT",
                body: item.blob,
                headers: { "Content-Type": typeOf(kind, item), "X-CSRF-Token": invigil.csrf_token },
                credentials: "same-origin",
            });
        } catch (e) {
            return "retry"; // the same ticket is tried again while it lasts
        }
        if (res.ok) return "done";
        if (res.status === 410 || res.status === 404) {
            delete lane.tickets[item.id];
            return "retry";
        }
        if (res.status === 403) return "over";
        if (res.status === 400 || res.status === 413) {
            console.warn("Recording refused by the server", res.status);
            return "drop";
        }
        return "retry"; // 401, 408, 429, 5xx
    };

    window.RecordingQueue = RecordingQueue;
    window.recordingQueue = new RecordingQueue();
})();
