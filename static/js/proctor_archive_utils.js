/**
 * Proctor archive: the Alpine component behind
 * templates/pages/proctor_archive.html.
 *
 * Everything the page shows is state on this component and the template binds
 * to it. What is left as plain JS, because it is not Alpine's job: driving the
 * <video> elements (VideoPlayer, handed elements by x-init / x-ref), drawing
 * the gaze charts on <canvas> (GazeCharts), and scrolling the chat history.
 */
function proctorArchiveApp() {
  // Kept out of the reactive state on purpose: nothing renders from these.
  var videoEls = {};   // submission -> its card's <video>, registered by x-init
  var players = {};    // submission -> VideoPlayer on that element
  var videoStore = {}; // submission -> chunk URLs, oldest first
  var modalPlayer = null;
  var gazeData = null;
  var gazeLoad = null;
  var gazeRendered = false;

  return {
    submissions: window.archiveData?.submissions || [],
    latestMessages: window.archiveData?.latestMessages || [],
    fullWidth: false,

    currentPage: 1,
    pageSize: 12,

    hoveredSubmission: '',    // message card under the pointer; highlights its video card

    // Review modal
    currentSubmission: '',
    currentCandidate: '',
    currentAttentionScore: null,
    currentStatus: '',
    chatMessages: [],         // {creation, time, text, from}
    modalTab: 'video',        // video | screenshots | gaze
    modalPlayerIndex: '0/0',
    screenshots: [],
    screenshotIndex: 0,
    gaze: null,               // GazeCharts.renderAll() result
    gazeEmpty: false,

    get totalPages() {
      return Math.max(1, Math.ceil(this.submissions.length / this.pageSize));
    },

    get paginatedSubmissions() {
      var start = (this.currentPage - 1) * this.pageSize;
      return this.submissions.slice(start, start + this.pageSize);
    },

    get currentScreenshot() {
      return this.screenshots[this.screenshotIndex] || null;
    },

    get screenshotCaption() {
      var ss = this.currentScreenshot;
      if (!ss) return '';
      var m = String(ss.filename).match(/^(\d+)/);
      return m ? new Date(Number(m[1])).toLocaleString() : ss.filename;
    },

    // Alpine calls init() once when the component starts.
    async init() {
      await this.updateVideoList(this.paginatedSubmissions);
    },

    async goToPage(page) {
      if (page < 1 || page > this.totalPages) return;
      // The cards of the page being left are removed: stop their videos.
      var self = this;
      this.paginatedSubmissions.forEach(function (s) { self.dropPlayer(s.name); });
      this.currentPage = page;
      await this.updateVideoList(this.paginatedSubmissions);
    },

    nextPage() {
      this.goToPage(this.currentPage + 1);
    },

    prevPage() {
      this.goToPage(this.currentPage - 1);
    },

    async apiCall(options) {
      try {
        return await authApiCall(options);
      } catch (error) {
        console.error('API call failed:', error);
        throw error;
      }
    },

    getSubmissionScore(name) {
      var sub = this.submissions.find(function (s) { return s.name === name; });
      return sub ? sub.attention_score : null;
    },

    async updateVideoList(submissionList) {
      var list = submissionList || this.paginatedSubmissions;
      for (var i = 0; i < list.length; i++) {
        var submission = list[i];
        if (!submission.enable_video_proctoring) continue;
        if (videoStore[submission.name]) continue;

        try {
          var data = await this.apiCall({
            method: "submission.exam_video_list",
            args: { exam_submission: submission.name }
          });

          if (data.message && data.message.videos) {
            this.processVideoData(submission.name, data.message.videos);
          }
        } catch (error) {
          console.error('Failed to load videos for ' + submission.name + ':', error);
        }
      }
    },

    processVideoData(examSubmission, videos) {
      if (!videos || typeof videos !== 'object') return;

      var videoList = Object.entries(videos).map(function (entry) {
        return { unixtimestamp: parseInt(entry[0], 10), videourl: entry[1] };
      });
      videoList.sort(function (a, b) { return a.unixtimestamp - b.unixtimestamp; });
      videoStore[examSubmission] = videoList.map(function (v) { return v.videourl; });

      if (modalPlayer && this.currentSubmission === examSubmission) {
        modalPlayer.setChunks(videoStore[examSubmission]);
      }

      this.startCardVideo(examSubmission);
    },

    // Give the card's player its chunks and, unless it is already playing,
    // start from the first one.
    startCardVideo(examSubmission) {
      var chunks = videoStore[examSubmission];
      if (!chunks) return;
      var player = this.getPlayer(examSubmission);
      if (!player) return;
      player.setChunks(chunks);
      if (player.isIdle() && chunks.length > 0) {
        player.playAt(0);
      }
    },

    // Each card's <video> hands itself over with x-init. A card that comes
    // back (returning to a page) is a new element: its recordings are already
    // loaded, so it starts over like the first time.
    registerVideo(examSubmission, el) {
      if (videoEls[examSubmission] === el) return;
      this.dropPlayer(examSubmission);
      videoEls[examSubmission] = el;
      this.startCardVideo(examSubmission);
    },

    dropPlayer(examSubmission) {
      if (players[examSubmission]) {
        players[examSubmission].destroy();
        delete players[examSubmission];
      }
      delete videoEls[examSubmission];
    },

    getPlayer(examSubmission) {
      var submission = this.submissions.find(function (s) { return s.name === examSubmission; });
      if (submission && !submission.enable_video_proctoring) return null;
      if (players[examSubmission]) return players[examSubmission];

      var videoEl = videoEls[examSubmission];
      if (!videoEl || typeof VideoPlayer === 'undefined') return null;

      var player = new VideoPlayer({ videoEl: videoEl });
      players[examSubmission] = player;
      return player;
    },

    togglePlay(examSubmission) {
      var submission = this.submissions.find(function (s) { return s.name === examSubmission; });
      if (submission && !submission.enable_video_proctoring) return;
      var player = this.getPlayer(examSubmission);
      if (player) player.togglePlay();
    },

    playVideoAtIndex(examSubmission, index) {
      var player = this.getPlayer(examSubmission);
      if (player) player.playAt(index);
    },

    // The card's Next / Previous buttons step a chunk; at the last / first
    // chunk they skip 10 seconds inside it instead.
    playNextVideo(examSubmission) {
      var player = this.getPlayer(examSubmission);
      if (player && !player.next()) player.seekRelative(10);
    },

    playPreviousVideo(examSubmission) {
      var player = this.getPlayer(examSubmission);
      if (player && !player.prev()) player.seekRelative(-10);
    },

    // A chunk finished: roll on to the next one.
    videoEnded(examSubmission) {
      var player = this.getPlayer(examSubmission);
      if (player) player.next();
    },

    async openModal(submission) {
      this.currentSubmission = submission.name;
      this.currentCandidate = submission.candidate_name;
      this.currentAttentionScore = submission.attention_score ?? null;
      this.currentStatus = submission.status || '';

      this.chatMessages = [];
      this.modalTab = 'video';
      this.screenshots = [];
      this.screenshotIndex = 0;
      this.resetGaze();

      if (submission.enable_video_proctoring && !videoStore[submission.name]) {
        try {
          var data = await this.apiCall({
            method: "submission.exam_video_list",
            args: { exam_submission: submission.name }
          });
          if (data.message && data.message.videos) {
            this.processVideoData(submission.name, data.message.videos);
          }
        } catch (e) { console.error('Failed to load videos for modal:', e); }
      }

      this.initModalVideoPlayer(submission.name);
      this.loadModalScreenshots(submission.name);
      this.loadChatMessages(submission.name);
      gazeLoad = this.loadGazeData(submission.name);

      if (this.$refs.archiveModal) {
        bootstrap.Modal.getOrCreateInstance(this.$refs.archiveModal).show();
      }
    },

    closeModal() {
      if (this.$refs.archiveModal) {
        bootstrap.Modal.getOrCreateInstance(this.$refs.archiveModal).hide();
      }
      this.modalClosed();
    },

    // Also runs on Bootstrap's hidden.bs.modal, so Esc and a click on the
    // backdrop end the review the same way the close button does.
    modalClosed() {
      this.currentSubmission = '';
      this.currentCandidate = '';
      gazeData = null;
      gazeLoad = null;
      gazeRendered = false;

      this.destroyModalPlayer();
    },

    destroyModalPlayer() {
      if (modalPlayer) {
        modalPlayer.destroy();
        modalPlayer = null;
      }
    },

    initModalVideoPlayer(examSubmission) {
      this.destroyModalPlayer();
      this.modalPlayerIndex = '0/0';
      if (typeof VideoPlayer === 'undefined' || !this.$refs.modalVideo) return;

      var self = this;
      modalPlayer = new VideoPlayer({
        videoEl: this.$refs.modalVideo,
        onChange: function (shown, total) { self.modalPlayerIndex = shown + '/' + total; },
      });

      var chunks = videoStore[examSubmission] || [];
      if (chunks.length > 0) {
        modalPlayer.loadChunks(chunks);
        modalPlayer.playAt(0);
      }
    },

    // The modal player's buttons and its <video>'s ended event:
    // modalPlayerDo('next'), modalPlayerDo('seekRelative', -10), ...
    modalPlayerDo(action, arg) {
      if (modalPlayer) modalPlayer[action](arg);
    },

    async loadModalScreenshots(examSubmission) {
      try {
        var data = await this.apiCall({
          method: 'submission.get_screenshot_list',
          args: { exam_submission: examSubmission },
        });
        // The modal has moved on to someone else, or was closed.
        if (this.currentSubmission !== examSubmission) return;
        this.screenshots = (data.message && data.message.screenshots) || [];
        this.screenshotIndex = 0;
      } catch (error) {
        console.error('Failed to load screenshots:', error);
      }
    },

    showScreenshot(idx) {
      if (idx >= 0 && idx < this.screenshots.length) this.screenshotIndex = idx;
    },

    async loadChatMessages(examSubmission) {
      try {
        var data = await this.apiCall({
          method: "submission.exam_messages",
          args: { exam_submission: examSubmission }
        });
        // The modal has moved on to someone else, or was closed.
        if (this.currentSubmission !== examSubmission) return;

        if (data.message && data.message.messages) {
          var self = this;
          data.message.messages.forEach(function (chatmsg) {
            if (self.chatMessages.some(function (m) { return m.creation === chatmsg.creation; })) return;
            self.chatMessages.push({
              creation: chatmsg.creation,
              time: timeAgo(chatmsg.creation),
              text: chatmsg.message,
              from: chatmsg.from,
            });
          });
          this.$nextTick(function () { self.scrollChat(); });
        }
      } catch (error) {
        console.error('Failed to load chat messages:', error);
      }
    },

    // Keep the newest message in view.
    scrollChat() {
      var list = this.$refs.chatMessages;
      if (list) list.scrollTop = list.scrollHeight;
    },

    resetGaze() {
      gazeData = null;
      gazeLoad = null;
      gazeRendered = false;
      this.gaze = null;
      this.gazeEmpty = false;
      if (typeof GazeCharts !== 'undefined') {
        GazeCharts.clear(this.$refs.gazeTimeline);
        GazeCharts.clear(this.$refs.gazePie);
      }
    },

    async loadGazeData(examSubmission) {
      var loaded = null;
      try {
        var data = await this.apiCall({
          method: "proctor.get_submission_gaze_data",
          args: { exam_submission: examSubmission }
        });
        loaded = data.message || null;
      } catch (error) {
        console.error('Failed to load gaze data:', error);
      }
      if (this.currentSubmission === examSubmission) gazeData = loaded;
    },

    // The Gaze Metrics tab. The charts are drawn the first time it is opened
    // for a candidate: the canvas takes its width from the visible pane.
    async showGazeTab() {
      this.modalTab = 'gaze';
      if (gazeRendered) return;

      var examSubmission = this.currentSubmission;
      await gazeLoad;
      // Let Alpine show the pane before it is measured.
      await this.$nextTick();
      if (gazeRendered || this.currentSubmission !== examSubmission || this.modalTab !== 'gaze') return;

      if (!gazeData || !gazeData.retina_location_log || !gazeData.retina_location_log.length) {
        this.gazeEmpty = true;
        return;
      }
      this.gazeEmpty = false;
      await this.$nextTick();

      var canvas = this.$refs.gazeTimeline;
      if (canvas) {
        var pane = this.$refs.gazePane;
        var w = pane ? pane.clientWidth : 600;
        canvas.width = Math.max(400, w - 30);
        canvas.height = 420;
      }

      if (typeof GazeCharts !== 'undefined') {
        this.gaze = GazeCharts.renderAll({
          retinaLog: gazeData.retina_location_log,
          timelineCanvas: canvas,
          pieCanvas: this.$refs.gazePie,
          faceCountChanges: gazeData.face_count_changes || 0,
          examStartedTime: gazeData.exam_started_time,
          examSubmittedTime: gazeData.exam_submitted_time,
        });
      }

      gazeRendered = true;
    },
  };
}

window.proctorArchiveApp = proctorArchiveApp;
