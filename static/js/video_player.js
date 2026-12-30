/**
 * Chunked-video player used by the proctor dashboard and the proctor archive.
 * It drives one `<video>` element through a list of chunk URLs and knows
 * nothing else about the page: the Alpine component that owns it passes the
 * element (an x-ref or `$el`), calls these methods from `@click` / `@ended`
 * handlers in the template, and keeps what it wants to display (the "3/12"
 * counter) in its own state through `onChange`.
 *
 * Usage:
 *   const player = new VideoPlayer({
 *       videoEl: this.$refs.video,
 *       onChange: (shown, total) => { this.index = shown + '/' + total; },
 *   });
 *   player.loadChunks([url1, url2, ...]);  // sorted oldest-first
 *
 * The template is expected to forward the element's `ended` event to
 * `player.next()` so playback rolls on to the following chunk.
 */
(function (root) {
    function handlePlayError(error) {
        if (error && error.name === 'AbortError') {
            console.log('Video play aborted (normal when switching chunks quickly)');
        } else if (error && error.name === 'NotAllowedError') {
            console.log('Video autoplay not allowed; user interaction required');
        } else if (error) {
            console.error('Error playing video:', error);
        }
    }

    function VideoPlayer(opts) {
        this.videoEl = opts && opts.videoEl;
        if (!this.videoEl) {
            throw new Error('VideoPlayer: videoEl is required');
        }
        // onChange(shown, total): shown is the 1-based chunk number, 0 when
        // there are no chunks.
        this.onChange = opts.onChange || null;

        this.chunks = [];
        this.currentIndex = 0;

        this._notify();
    }

    // Update the chunk list without changing playback. Clamps currentIndex so
    // the caller doesn't have to. Use this for poll-driven updates.
    VideoPlayer.prototype.setChunks = function (chunks) {
        this.chunks = Array.isArray(chunks) ? chunks.slice() : [];
        if (this.chunks.length === 0) {
            this.currentIndex = 0;
            this.videoEl.removeAttribute('src');
            this.videoEl.load();
        } else if (this.currentIndex >= this.chunks.length) {
            this.currentIndex = this.chunks.length - 1;
        }
        this._notify();
    };

    // Convenience: set the chunk list and start playback from the first chunk.
    VideoPlayer.prototype.loadChunks = function (chunks) {
        this.setChunks(chunks);
        if (this.chunks.length > 0) {
            this.playAt(0);
        }
    };

    // Load a chunk without playing it: its first frame shows, play waits for
    // the user.
    VideoPlayer.prototype.cue = function (index) {
        if (index < 0 || index >= this.chunks.length) return false;
        this.currentIndex = index;
        const newSrc = this.chunks[index];
        if (this.videoEl.src !== newSrc) {
            this.videoEl.pause();
            this.videoEl.src = newSrc;
            this.videoEl.load();
        }
        this._notify();
        return true;
    };

    VideoPlayer.prototype.playAt = function (index) {
        if (!this.cue(index)) return;
        this.videoEl.play().catch(handlePlayError);
    };

    // next() and prev() report whether there was another chunk to move to.
    VideoPlayer.prototype.next = function () {
        if (this.currentIndex + 1 < this.chunks.length) {
            this.playAt(this.currentIndex + 1);
            return true;
        }
        return false;
    };

    VideoPlayer.prototype.prev = function () {
        if (this.currentIndex > 0) {
            this.playAt(this.currentIndex - 1);
            return true;
        }
        return false;
    };

    VideoPlayer.prototype.togglePlay = function () {
        if (!this.chunks.length) return;
        if (this.videoEl.paused || this.videoEl.ended) {
            this.videoEl.play().catch(handlePlayError);
        } else {
            this.videoEl.pause();
        }
    };

    VideoPlayer.prototype.pause = function () {
        this.videoEl.pause();
    };

    // Nothing is playing: never started, paused, or ran out of chunks.
    VideoPlayer.prototype.isIdle = function () {
        return this.videoEl.paused || this.videoEl.ended || !this.videoEl.src;
    };

    VideoPlayer.prototype.seekRelative = function (seconds) {
        // Seek within the current chunk; crossing chunk boundaries is handled
        // by next/prev because each chunk is an independent file.
        if (!isFinite(this.videoEl.duration)) return;
        const target = (this.videoEl.currentTime || 0) + seconds;
        this.videoEl.currentTime = Math.max(0, Math.min(target, this.videoEl.duration));
    };

    VideoPlayer.prototype.goLive = function () {
        if (this.chunks.length > 0) {
            this.playAt(this.chunks.length - 1);
        }
    };

    VideoPlayer.prototype._notify = function () {
        if (!this.onChange) return;
        const total = this.chunks.length;
        this.onChange(total === 0 ? 0 : this.currentIndex + 1, total);
    };

    VideoPlayer.prototype.destroy = function () {
        this.onChange = null;
        this.videoEl.pause();
        this.videoEl.removeAttribute('src');
        this.videoEl.load();
    };

    root.VideoPlayer = VideoPlayer;
})(typeof window !== 'undefined' ? window : this);
