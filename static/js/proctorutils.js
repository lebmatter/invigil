/**
 * Proctor dashboard: the Alpine component behind templates/pages/proctor.html.
 *
 * Everything the page shows is state on this component and the template binds
 * to it. What is left as plain JS, because it is not Alpine's job: driving the
 * <video> elements (VideoPlayer, handed elements by x-init / x-ref), drawing
 * the gaze charts on <canvas> (GazeCharts), timers, and scrolling the chat.
 */
function proctorApp() {
  // Kept out of the reactive state on purpose: nothing renders from these.
  const videoEls = {};   // submission -> its card's <video>, registered by x-init
  const players = {};    // submission -> VideoPlayer on that element
  const videoStore = {}; // submission -> chunk URLs, oldest first
  const videoChunks = {}; // submission -> { chunk name: playback URL }
  const videoFullAt = {}; // submission -> when its chunks were last all re-signed
  // Signed URLs last 15 minutes; re-sign every chunk of a tile before then.
  const VIDEO_FULL_EVERY = 10 * 60 * 1000;
  // No new chunk for this long (chunks are 10 s) marks a candidate offline.
  const VIDEO_OFFLINE_AFTER = 30 * 1000;
  // chunkTime reads the unix ms a chunk name ("<ms>-<suffix>") starts with.
  const chunkTime = (name) => parseInt(name, 10) || 0;
  let modalPlayer = null;
  let chatTimer = null;
  let gazeData = null;
  let gazeLoad = null;
  let gazeRendered = false;

  return {
    // Candidates
    submissions: window.proctorData?.submissions || [],
    latestMessages: window.proctorData?.latestMessages || [],
    pendingCandidates: window.proctorData?.pendingCandidates || [],
    terminatedCandidates: window.proctorData?.terminatedCandidates || [],
    liveCandidatesCount: window.proctorData?.submissions?.length || 0,
    pendingCandidatesCount: window.proctorData?.pendingCandidates?.length || 0,
    terminatedCandidatesCount: window.proctorData?.terminatedCandidates?.length || 0,
    fullWidth: false,

    // Video grid
    offlineStatus: {},        // submission -> true (offline) / false (live)
    hoveredSubmission: '',    // message card under the pointer; highlights its video card

    // Chat modal
    showChatModal: false,
    currentChatSubmission: '',
    currentChatCandidate: '',
    currentChatAttentionScore: null,
    chatMessage: '',
    chatMessages: [],         // {creation, time, text, from}
    boardTab: 'live',         // live | pending | terminated
    modalTab: 'video',        // video | screenshots | gaze
    modalPlayerIndex: '0/0',
    screenshots: [],
    screenshotIndex: 0,
    gaze: null,               // GazeCharts.renderAll() result
    gazeEmpty: false,

    get currentScreenshot() {
      return this.screenshots[this.screenshotIndex] || null;
    },

    get screenshotCaption() {
      const ss = this.currentScreenshot;
      if (!ss) return '';
      const m = String(ss.filename).match(/^(\d+)/);
      return m ? new Date(Number(m[1])).toLocaleString() : ss.filename;
    },

    // Alpine calls init() once when the component starts.
    async init() {
      console.log('Initializing Proctor Dashboard');
      console.log('Initial submissions:', this.submissions);
      console.log('Initial latestMessages:', this.latestMessages);

      // Set the timestamp for when we started
      window.dashboardStartTime = new Date();

      this.startUpdateIntervals();
      this.setupRealtime();

      // Initial data load
      await this.updateVideoList();
      await this.updateSidebarMessages();
    },

    // API call wrapper using authApiCall
    async apiCall(options) {
      try {
        return await authApiCall(options);
      } catch (error) {
        console.error('API call failed:', error);
        if (typeof invigil !== 'undefined' && invigil.show_alert) {
          invigil.show_alert({
            message: 'API call failed: ' + error.message,
            indicator: 'red'
          });
        }
        throw error;
      }
    },

    // Update video list from server (single batch call)
    async updateVideoList() {
      const names = this.submissions
        .filter(s => s.enable_video_proctoring)
        .map(s => s.name);

      if (names.length === 0) return;

      try {
        await this.loadVideoBatch(names);
      } catch (error) {
        console.error('Failed to batch load videos:', error);
      }
    },

    // Asks only for chunks newer than the newest each tile has (since),
    // except on a tile's first load and every VIDEO_FULL_EVERY, when every
    // chunk comes back with a fresh URL.
    async loadVideoBatch(names) {
      const now = Date.now();
      const since = {};
      for (const name of names) {
        const have = Object.keys(videoChunks[name] || {});
        if (have.length && now - (videoFullAt[name] || 0) < VIDEO_FULL_EVERY) {
          since[name] = have.reduce((a, b) => (chunkTime(b) > chunkTime(a) ? b : a));
        }
      }
      const data = await this.apiCall({
        method: "proctor.proctor_video_list_batch",
        args: { exam_submissions: JSON.stringify(names), since: JSON.stringify(since) }
      });

      const msg = data.message;
      if (msg && msg.results) {
        for (const [name, result] of Object.entries(msg.results)) {
          if (!result.videos) continue;
          if (since[name]) {
            videoChunks[name] = Object.assign(videoChunks[name] || {}, result.videos);
          } else {
            videoChunks[name] = result.videos;
            videoFullAt[name] = now;
          }
          this.processVideoData(name, videoChunks[name], msg.now);
        }
      }
    },

    // Process video data
    // serverNow is the server's clock (unix ms), which names the chunks.
    processVideoData(examSubmission, videos, serverNow) {
      try {
        if (!videos || typeof videos !== 'object') {
          console.log('No videos data available for', examSubmission);
          return;
        }

        // Convert API response to an array of objects
        let videoList = Object.entries(videos).map(([name, videourl]) => {
          return { unixtimestamp: chunkTime(name), videourl };
        });

        // Sort them by timestamp
        videoList.sort((a, b) => a.unixtimestamp - b.unixtimestamp);
        const chunks = videoList.map((video) => video.videourl);
        videoStore[examSubmission] = chunks;

        // Push the chunk list into the per-submission VideoPlayer (does not
        // disturb current playback; just keeps the array in sync).
        const player = this.getPlayer(examSubmission);
        if (player) {
          player.setChunks(chunks);
        }

        if (modalPlayer && this.currentChatSubmission === examSubmission) {
          modalPlayer.setChunks(chunks);
        }

        console.log(`Processed ${videoList.length} videos for ${examSubmission}`);

        // Offline when the newest chunk is older than VIDEO_OFFLINE_AFTER,
        // both times in ms on the server's clock (the browser's may be off).
        const currentTime = serverNow || Date.now();
        const wasOffline = this.offlineStatus[examSubmission] || false;
        let isOffline = false;

        if (videoList.length > 0) {
          const latestVideoTimestamp = videoList[videoList.length - 1].unixtimestamp;
          isOffline = currentTime - latestVideoTimestamp > VIDEO_OFFLINE_AFTER;
        } else {
          isOffline = true; // No videos means offline
        }

        // The template shows the offline overlay and data-islive from this.
        this.offlineStatus[examSubmission] = isOffline;

        if (isOffline) {
          if (player) player.pause();
          console.log(`${examSubmission} is offline - no new video for ${VIDEO_OFFLINE_AFTER / 1000} seconds`);
        } else if (chunks.length > 0) {
          if (wasOffline) {
            // Was previously offline and now online: play the latest video
            console.log(`${examSubmission} came back online - playing latest video`);
            this.playVideoAtIndex(examSubmission, chunks.length - 1);
          } else if (player && player.isIdle()) {
            // Only auto-play if the video is not currently playing something
            this.playVideoAtIndex(examSubmission, chunks.length - 1);
          }
        }
      } catch (error) {
        console.error('Error processing video data for', examSubmission, error);
      }
    },

    // Update sidebar messages
    async updateSidebarMessages() {
      try {
        const data = await this.apiCall({
          method: "proctor.get_latest_messages"
        });

        if (data.message) {
          this.latestMessages = data.message;
        }
      } catch (error) {
        console.error('Failed to update sidebar messages:', error);
      }
    },

    async updateCandidateLists() {
      try {
        const data = await this.apiCall({
          method: "proctor.get_proctor_candidates",
        });
        if (!data.message) return;

        const live = data.message.live_submissions || [];
        const pending = data.message.pending_candidates || [];
        const terminated = data.message.terminated_candidates || [];

        // Detect newly live candidates (were pending, now started)
        const currentNames = new Set(this.submissions.map(s => s.name));
        const newLive = live.filter(s => !currentNames.has(s.name));

        // Cards about to leave the grid: stop their video with them.
        const liveNames = new Set(live.map(s => s.name));
        currentNames.forEach(name => {
          if (!liveNames.has(name)) this.dropPlayer(name);
        });

        this.submissions = live;
        this.pendingCandidates = pending;
        this.terminatedCandidates = terminated;

        this.liveCandidatesCount = live.length;
        this.pendingCandidatesCount = pending.length;
        this.terminatedCandidatesCount = terminated.length;

        if (this.currentChatSubmission) {
          const current = live.find(s => s.name === this.currentChatSubmission);
          if (current) this.currentChatAttentionScore = current.attention_score ?? null;
        }

        // Kick off video loading for any newly appeared submissions
        const newVideoNames = newLive
          .filter(s => s.enable_video_proctoring)
          .map(s => s.name);
        if (newVideoNames.length > 0) {
          try {
            await this.loadVideoBatch(newVideoNames);
          } catch (e) {
            console.error('Failed to batch load videos for new submissions:', e);
          }
        }
      } catch (error) {
        console.error('Failed to update candidate lists:', error);
      }
    },

    // Each card's <video> hands itself over with x-init.
    registerVideo(examSubmission, el) {
      if (videoEls[examSubmission] === el) return;
      // A player left over from an earlier element for this submission.
      this.dropPlayer(examSubmission);
      videoEls[examSubmission] = el;
    },

    dropPlayer(examSubmission) {
      if (players[examSubmission]) {
        players[examSubmission].destroy();
        delete players[examSubmission];
      }
      delete videoEls[examSubmission];
    },

    // Lazily create a VideoPlayer for the given submission, bound to its
    // card's <video>. Returns null if video proctoring is disabled or the
    // video element isn't rendered yet.
    getPlayer(examSubmission) {
      const submission = this.submissions.find(s => s.name === examSubmission);
      if (submission && !submission.enable_video_proctoring) {
        return null;
      }
      if (players[examSubmission]) {
        return players[examSubmission];
      }
      const videoEl = videoEls[examSubmission];
      if (!videoEl || typeof VideoPlayer === 'undefined') {
        return null;
      }
      const player = new VideoPlayer({ videoEl });
      players[examSubmission] = player;
      return player;
    },

    notifyProctoringDisabled() {
      if (typeof invigil !== 'undefined' && invigil.show_alert) {
        invigil.show_alert({
          message: 'Video proctoring is disabled for this exam',
          indicator: 'orange'
        });
      } else {
        alert('Video proctoring is disabled for this exam');
      }
    },

    // Video control methods
    togglePlay(examSubmission) {
      const submission = this.submissions.find(s => s.name === examSubmission);
      if (submission && !submission.enable_video_proctoring) {
        this.notifyProctoringDisabled();
        return;
      }
      const player = this.getPlayer(examSubmission);
      if (player) player.togglePlay();
    },

    playVideoAtIndex(examSubmission, index) {
      const player = this.getPlayer(examSubmission);
      if (player) player.playAt(index);
    },

    // The card's Next / Previous buttons step a chunk; at the newest / oldest
    // chunk they skip 10 seconds inside it instead.
    playNextVideo(examSubmission) {
      const player = this.getPlayer(examSubmission);
      if (player && !player.next()) player.seekRelative(10);
    },

    playPreviousVideo(examSubmission) {
      const player = this.getPlayer(examSubmission);
      if (player && !player.prev()) player.seekRelative(-10);
    },

    // A chunk finished: roll on to the next one.
    videoEnded(examSubmission) {
      const player = this.getPlayer(examSubmission);
      if (player) player.next();
    },

    playLastVideo(examSubmission) {
      const player = this.getPlayer(examSubmission);
      if (player) player.goLive();
    },

    toggleOfflineStatus(examSubmission) {
      const chunks = videoStore[examSubmission];
      if (this.offlineStatus[examSubmission]) {
        // Bring back online
        this.offlineStatus[examSubmission] = false;

        // Play latest video if available
        if (chunks && chunks.length > 0) {
          this.playVideoAtIndex(examSubmission, chunks.length - 1);
        }
      } else {
        // Mark as offline
        this.offlineStatus[examSubmission] = true;
        const player = this.getPlayer(examSubmission);
        if (player) player.pause();
      }
    },

    // Check if a candidate is currently offline
    isOffline(examSubmission) {
      return this.offlineStatus[examSubmission] || false;
    },

    // Chat methods
    openChatModal(submission) {
      console.log('Opening chat modal for:', submission);

      // Check if chat is enabled for this submission
      if (!submission.enable_chat) {
        console.log('Chat is disabled for this submission');
        if (typeof invigil !== 'undefined' && invigil.show_alert) {
          invigil.show_alert({
            message: 'Chat is disabled for this exam',
            indicator: 'orange'
          });
        } else {
          alert('Chat is disabled for this exam');
        }
        return;
      }

      this.currentChatSubmission = submission.name;
      this.currentChatCandidate = submission.candidate_name;
      this.currentChatAttentionScore = submission.attention_score ?? null;
      this.chatMessage = '';
      this.chatMessages = [];
      this.modalTab = 'video';
      this.screenshots = [];
      this.screenshotIndex = 0;
      this.resetGaze();

      // Chat messages arrive via the `exam_message` realtime push (see
      // setupRealtime). This poll is the fallback: every 15s while the socket
      // is up, every 1s (the original rate) while it is down.
      this.stopChatPolling();
      let lastChatFetch = 0;
      chatTimer = setInterval(() => {
        if (this.currentChatSubmission !== submission.name) return;
        const interval = examRealtimeConnected() ? 15000 : 1000;
        if (Date.now() - lastChatFetch >= interval - 200) {
          lastChatFetch = Date.now();
          this.updateChatMessages(submission.name);
        }
      }, 1000);

      // Initialize modal VideoPlayer with current chunks
      this.initModalVideoPlayer(submission.name);

      // Load screenshots and gaze data into the modal
      this.loadModalScreenshots(submission.name);
      gazeLoad = this.loadGazeData(submission.name);

      if (this.$refs.chatModal) {
        if (!this.$refs.chatModal.open) this.$refs.chatModal.showModal();
        this.showChatModal = true;
        this.$nextTick(() => this.scrollChat());
      }

      // Load initial messages
      this.updateChatMessages(submission.name);
    },

    closeChatModal() {
      if (this.$refs.chatModal) this.$refs.chatModal.close();
    },

    // Runs on the dialog's close event, so Esc ends the session the same way
    // the close button does.
    chatModalClosed() {
      this.showChatModal = false;
      this.currentChatSubmission = '';
      this.currentChatCandidate = '';

      this.stopChatPolling();
      this.destroyModalPlayer();
    },

    stopChatPolling() {
      if (chatTimer) {
        clearInterval(chatTimer);
        chatTimer = null;
      }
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

      modalPlayer = new VideoPlayer({
        videoEl: this.$refs.modalVideo,
        onChange: (shown, total) => { this.modalPlayerIndex = shown + '/' + total; },
      });

      const chunks = videoStore[examSubmission] || [];
      if (chunks.length > 0) {
        modalPlayer.loadChunks(chunks);
        modalPlayer.goLive();
      }
    },

    // The modal player's buttons and its <video>'s ended event:
    // modalPlayerDo('next'), modalPlayerDo('seekRelative', -10), ...
    modalPlayerDo(action, arg) {
      if (modalPlayer) modalPlayer[action](arg);
    },

    async loadModalScreenshots(examSubmission) {
      try {
        const data = await this.apiCall({
          method: 'submission.get_screenshot_list',
          args: { exam_submission: examSubmission },
        });
        // The modal has moved on to someone else, or was closed.
        if (this.currentChatSubmission !== examSubmission) return;
        this.screenshots = (data.message && data.message.screenshots) || [];
        this.screenshotIndex = 0;
      } catch (error) {
        console.error('Failed to load screenshots for modal:', error);
      }
    },

    showScreenshot(idx) {
      if (idx >= 0 && idx < this.screenshots.length) this.screenshotIndex = idx;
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
      let loaded = null;
      try {
        const data = await this.apiCall({
          method: "proctor.get_submission_gaze_data",
          args: { exam_submission: examSubmission }
        });
        loaded = data.message || null;
      } catch (error) {
        console.error('Failed to load gaze data:', error);
      }
      if (this.currentChatSubmission === examSubmission) gazeData = loaded;
    },

    // The Gaze Metrics tab. The charts are drawn the first time it is opened
    // for a candidate: the canvas takes its width from the visible pane.
    async showGazeTab() {
      this.modalTab = 'gaze';
      if (gazeRendered) return;

      const examSubmission = this.currentChatSubmission;
      await gazeLoad;
      // Let Alpine show the pane before it is measured.
      await this.$nextTick();
      if (gazeRendered || this.currentChatSubmission !== examSubmission || this.modalTab !== 'gaze') return;

      if (!gazeData || !gazeData.retina_location_log || !gazeData.retina_location_log.length) {
        this.gazeEmpty = true;
        return;
      }
      this.gazeEmpty = false;
      await this.$nextTick();

      const canvas = this.$refs.gazeTimeline;
      if (canvas) {
        const pane = this.$refs.gazePane;
        const w = pane ? pane.clientWidth : 600;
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

    async updateChatMessages(examSubmission) {
      try {
        const data = await this.apiCall({
          method: "submission.exam_messages",
          args: { exam_submission: examSubmission }
        });
        // The modal has moved on to someone else, or was closed.
        if (this.currentChatSubmission !== examSubmission) return;

        if (data.message && data.message.messages) {
          let added = false;
          data.message.messages.forEach(chatmsg => {
            if (this.chatMessages.some(m => m.creation === chatmsg.creation)) return;
            this.chatMessages.push({
              creation: chatmsg.creation,
              time: timeAgo(chatmsg.creation),
              text: chatmsg.message,
              from: chatmsg.from,
            });
            added = true;
          });
          if (added) this.$nextTick(() => this.scrollChat());
        }
      } catch (error) {
        console.error('Failed to update chat messages:', error);
      }
    },

    // Keep the newest message in view.
    scrollChat() {
      const list = this.$refs.chatMessages;
      if (list) list.scrollTop = list.scrollHeight;
    },

    async sendMessage() {
      if (!this.chatMessage.trim()) return;

      const message = this.chatMessage.trim();
      this.chatMessage = '';

      try {
        await this.apiCall({
          method: "submission.post_exam_message",
          type: "POST",
          args: {
            exam_submission: this.currentChatSubmission,
            message: message,
            type_of_message: "General",
            from: "Proctor"
          }
        });

        // Fetch immediately so the message appears without waiting for the next poll
        await this.updateChatMessages(this.currentChatSubmission);
      } catch (error) {
        console.error('Failed to send message:', error);
      }
    },

    async terminateExam() {
      const result = prompt(
        "Do you want to terminate this candidate's exam? Confirm by typing `Terminate Exam`. This step is irreversible."
      );

      if (result === "Terminate Exam") {
        try {
          await this.apiCall({
            method: "submission.terminate_exam",
            type: "POST",
            args: { exam_submission: this.currentChatSubmission }
          });

          const confrm = confirm("Exam terminated!");
          if (confrm) {
            window.location.reload();
          }
        } catch (error) {
          console.error('Failed to terminate exam:', error);
          alert('Failed to terminate exam: ' + error.message);
        }
      } else {
        alert("Invalid input given.");
      }
    },

    // Realtime pushes from the server. These only shorten the wait; the
    // intervals in startUpdateIntervals() remain as the fallback.
    setupRealtime() {
      // Many candidates can raise warnings at once, so coalesce refreshes.
      const throttle = (fn, ms) => {
        let timer = null;
        return () => {
          if (timer) return;
          timer = setTimeout(() => { timer = null; fn(); }, ms);
        };
      };
      const refreshSidebar = throttle(() => this.updateSidebarMessages(), 1000);
      const refreshCandidates = throttle(() => this.updateCandidateLists(), 1000);

      const attach = () => {
        examRealtimeOn("exam_message", (data) => {
          refreshSidebar();
          if (data && data.exam_submission === this.currentChatSubmission) {
            this.updateChatMessages(data.exam_submission);
          }
        }, () => {
          // (re)connected: catch up on anything missed while offline
          refreshSidebar();
          refreshCandidates();
        });
        examRealtimeOn("exam_submission_status", () => {
          refreshCandidates();
          refreshSidebar();
        });
      };
      // invigil.realtime is initialised in a invigil.ready callback, which may
      // run after Alpine's init.
      if (typeof invigil !== "undefined" && invigil.ready) invigil.ready(attach);
      else attach();
    },

    startUpdateIntervals() {
      setInterval(async () => {
        await this.updateVideoList();
        await this.updateSidebarMessages();
      }, 15000);

      setInterval(async () => {
        await this.updateCandidateLists();
      }, 30000);
    }
  };
}

// Make the proctorApp function globally available
window.proctorApp = proctorApp;
