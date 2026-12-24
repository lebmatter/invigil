package core

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// ProctorCandidate is one candidate on a proctor's live board.
type ProctorCandidate struct {
	Name                  string `db:"id" json:"name"`
	CandidateName         string `db:"candidate_name" json:"candidate_name"`
	Status                string `db:"status" json:"status"`
	EnableVideoProctoring bool   `db:"enable_video_proctoring" json:"enable_video_proctoring"`
	EnableChat            bool   `db:"enable_chat" json:"enable_chat"`
	AttentionScore        int    `db:"attention_score" json:"attention_score"`
	WarningMessageCount   int    `db:"warning_message_count" json:"warning_message_count"`
	LatestMessage         string `db:"latest_message" json:"latest_message"`

	ScheduleID           string          `db:"schedule_id" json:"-"`
	ExamTitle            string          `db:"exam_title" json:"-"`
	Badge                string          `db:"badge" json:"-"`
	StartDateTime        models.DateTime `db:"start_date_time" json:"-"`
	ScheduleType         string          `db:"schedule_type" json:"-"`
	ScheduleExpireInDays int             `db:"schedule_expire_in_days" json:"-"`
	Duration             int             `db:"duration" json:"-"`
	AdditionalTimeGiven  int             `db:"additional_time_given" json:"-"`
}

// schedule is the part of the candidate's schedule that decides its status.
func (p *ProctorCandidate) schedule() *models.Schedule {
	return &models.Schedule{StartDateTime: p.StartDateTime, ScheduleType: p.ScheduleType,
		ScheduleExpireInDays: p.ScheduleExpireInDays, Duration: p.Duration}
}

// ProctorBoard is what a proctor is watching now: candidates of ongoing
// schedules assigned to them, by state.
type ProctorBoard struct {
	Live       []ProctorCandidate `json:"live_submissions"`
	Pending    []ProctorCandidate `json:"pending_candidates"`
	Terminated []ProctorCandidate `json:"terminated_candidates"`
}

// Empty reports whether the proctor has nobody to watch.
func (b *ProctorBoard) Empty() bool { return len(b.Live)+len(b.Pending)+len(b.Terminated) == 0 }

func (c *Core) proctorCandidates(u *models.User) ([]ProctorCandidate, error) {
	var rows []ProctorCandidate
	err := c.q.QueryProctorSubmissions.Select(&rows, u.ID,
		pq.Array([]string{models.SubRegistered, models.SubStarted, models.SubTerminated}))
	return rows, err
}

// ProctorBoard returns the candidates assigned to the proctor whose
// schedule is running now. Submitted papers are left out: there is nothing
// more to watch.
func (c *Core) ProctorBoard(u *models.User) (*ProctorBoard, error) {
	rows, err := c.proctorCandidates(u)
	if err != nil {
		return nil, err
	}
	b := &ProctorBoard{Live: []ProctorCandidate{}, Pending: []ProctorCandidate{}, Terminated: []ProctorCandidate{}}
	now := c.now()
	for _, r := range rows {
		if r.schedule().StatusAt(now, r.AdditionalTimeGiven) != models.StatusOngoing {
			continue
		}
		switch r.Status {
		case models.SubStarted:
			b.Live = append(b.Live, r)
		case models.SubRegistered:
			b.Pending = append(b.Pending, r)
		default:
			b.Terminated = append(b.Terminated, r)
		}
	}
	return b, nil
}

// ProctorMessage is the last thing said in a live candidate's chat, for
// the board's message list.
type ProctorMessage struct {
	ExamSubmission        string `json:"exam_submission"`
	CandidateName         string `json:"candidate_name"`
	Message               string `json:"message"`
	Status                string `json:"status"`
	EnableVideoProctoring bool   `json:"enable_video_proctoring"`
	EnableChat            bool   `json:"enable_chat"`
	WarningMessageCount   int    `json:"warning_message_count"`
}

// LatestMessages lists the live candidates of a board with their latest
// chat message.
func (b *ProctorBoard) LatestMessages() []ProctorMessage {
	out := make([]ProctorMessage, 0, len(b.Live))
	for _, s := range b.Live {
		msg := s.LatestMessage
		if msg == "" {
			msg = "Exam started"
		}
		out = append(out, ProctorMessage{
			ExamSubmission: s.Name, CandidateName: s.CandidateName, Message: msg, Status: s.Status,
			EnableVideoProctoring: s.EnableVideoProctoring, EnableChat: s.EnableChat, WarningMessageCount: s.WarningMessageCount,
		})
	}
	return out
}

// ProctorEvent is a schedule coming up in which the proctor has candidates.
type ProctorEvent struct {
	ScheduleID     string          `db:"schedule_id" json:"schedule_name"`
	ExamTitle      string          `db:"exam_title" json:"exam_title"`
	Badge          string          `db:"badge" json:"badge"`
	StartTime      models.DateTime `db:"start_date_time" json:"start_time"`
	Duration       int             `db:"duration" json:"duration"`
	CandidateCount int             `db:"candidate_count" json:"candidate_count"`
}

// ProctorUpcoming lists the proctor's sessions starting within the window.
func (c *Core) ProctorUpcoming(u *models.User, within time.Duration) ([]ProctorEvent, error) {
	out := []ProctorEvent{}
	now := c.now()
	err := c.q.QueryProctorUpcoming.Select(&out, u.ID, now, now.Add(within))
	return out, err
}

// ProctorCards are the proctor's dashboard cards: one per schedule being
// proctored now, and one per session in the next seven days.
func (c *Core) ProctorCards(u *models.User) (live, upcoming []DashCard, err error) {
	rows, err := c.proctorCandidates(u)
	if err != nil {
		return nil, nil, err
	}
	now := c.now()
	card := func(badge, title, desc string, start time.Time, sType string, duration int, action string) DashCard {
		if badge == "" {
			badge = "Exam"
		}
		return DashCard{
			Kind: "proctor", BadgeLabel: badge, RoleLabel: "Proctoring", RoleClass: "badge-proctor", Title: title,
			Description: desc, StartTime: start, StartDisplay: start.In(c.Location()).Format(displayTime), ScheduleType: sType,
			Duration: fmt.Sprintf("%d min", duration), ActionLink: "/proctor", ActionText: action,
		}
	}
	at := map[string]int{}
	counts := []int{}
	for _, r := range rows {
		if r.Status == models.SubTerminated || r.schedule().StatusAt(now, r.AdditionalTimeGiven) != models.StatusOngoing {
			continue
		}
		i, ok := at[r.ScheduleID]
		if !ok {
			live = append(live, card(r.Badge, r.ExamTitle, "", r.StartDateTime.Time, r.ScheduleType, r.Duration, "Open Proctor View"))
			counts = append(counts, 0)
			i = len(live) - 1
			at[r.ScheduleID] = i
		}
		counts[i]++
	}
	for i := range live {
		live[i].Description = plural(counts[i], "candidate") + " to proctor."
	}
	events, err := c.ProctorUpcoming(u, 7*24*time.Hour)
	if err != nil {
		return nil, nil, err
	}
	for _, ev := range events {
		upcoming = append(upcoming, card(ev.Badge, ev.ExamTitle, plural(ev.CandidateCount, "candidate")+" assigned.",
			ev.StartTime.Time, models.ScheduleFixed, ev.Duration, "View Schedule"))
	}
	return live, upcoming, nil
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// VideosBatch returns the webcam recordings of several submissions at
// once, for the proctor board: per submission, signed playback URLs keyed
// by chunk name ("<unix ms>-<suffix>", which the player sorts on).
// Submissions the caller may not watch, and unknown ids, are left out; a
// tile whose bucket cannot be read comes back empty.
//
// since maps a submission to the newest chunk the page already has. Then
// only chunks newer than that, less videoSinceOverlap, are signed, so a
// poll costs a few signatures per tile however long the exam has run.
// Without it (or when it cannot be read) every chunk is signed, with fresh
// URLs; the page does that on first load and before its URLs expire.
func (c *Core) VideosBatch(ctx context.Context, u *models.User, ids []string, since map[string]string) map[string]map[string]map[string]string {
	out := map[string]map[string]map[string]string{}
	uniq, seen := []string{}, map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		// The board shows a few dozen tiles at most.
		if uniq = append(uniq, id); len(uniq) == maxVideoBatch {
			break
		}
	}
	if u == nil || len(uniq) == 0 {
		return out
	}
	var tiles []videoTile
	if err := c.q.GetVideoTiles.Select(&tiles, pq.Array(uniq)); err != nil {
		return out
	}

	store := c.mediaStore()
	type job struct {
		id     string
		cutoff int64
		videos map[string]string
	}
	var jobs []*job
	for i := range tiles {
		t := &tiles[i]
		if rel := c.relation(u, &t.Submission); rel != asProctor && rel != asStaff {
			continue
		}
		if !t.VideoOn || store == nil {
			out[t.ID] = map[string]map[string]string{"videos": {}}
			continue
		}
		jobs = append(jobs, &job{id: t.ID, cutoff: sinceCutoff(since[t.ID])})
	}

	slots := make(chan struct{}, max(1, videoListers))
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			v, err := listVideos(ctx, store, j.id, j.cutoff)
			if err != nil {
				// Shows as "no recordings yet" on that tile.
				v = map[string]string{}
			}
			j.videos = v
		}()
	}
	wg.Wait()
	for _, j := range jobs {
		out[j.id] = map[string]map[string]string{"videos": j.videos}
	}
	return out
}

// videoTile is a submission on the proctor board, with whether its exam
// records webcam video.
type videoTile struct {
	models.Submission
	VideoOn bool `db:"video_on"`
}

// sinceCutoff turns the page's newest chunk name into the earliest chunk
// time (unix ms) to sign, or -1 for every chunk.
func sinceCutoff(name string) int64 {
	ms, ok := chunkTime(name)
	if !ok {
		return -1
	}
	return ms - videoSinceOverlap.Milliseconds()
}

// chunkTime reads the unix ms a chunk name starts with.
func chunkTime(name string) (int64, bool) {
	head, _, _ := strings.Cut(name, "-")
	ms, err := strconv.ParseInt(head, 10, 64)
	return ms, err == nil && ms > 0
}

// listVideos lists the webcam chunks of a submission from cutoff (unix ms;
// -1 for all) on, with the application URLs they play from. Chunks sit directly under the submission; screenshots
// are deeper.
func listVideos(ctx context.Context, store MediaStore, id string, cutoff int64) (map[string]string, error) {
	objs, err := store.List(ctx, id+"/")
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, o := range objs {
		name := strings.TrimPrefix(o.Key, id+"/")
		if strings.Contains(name, "/") || path.Ext(name) != ".webm" {
			continue
		}
		name = strings.TrimSuffix(name, ".webm")
		if ms, ok := chunkTime(name); ok && ms < cutoff {
			continue
		}
		out[name] = RecordingURL(o.Key)
	}
	return out, nil
}

const maxVideoBatch = 100

var (
	// videoSinceOverlap is how far before the page's newest chunk a listing
	// with since reaches back. A chunk is named when its upload URL is
	// made and may land up to uploadURLTTL later, after newer ones.
	videoSinceOverlap = uploadURLTTL + 10*time.Second
	// videoListers is how many bucket listings one batch runs at once.
	videoListers = 8
)

// GazeData is a submission's attention record, for the proctor's charts.
type GazeData struct {
	RetinaLocationLog   []json.RawMessage `json:"retina_location_log"`
	FaceCountChanges    int               `json:"face_count_changes"`
	TotalAwayTime       float64           `json:"total_away_time"`
	TotalDistractedTime float64           `json:"total_distracted_time"`
	AttentionScore      int               `json:"attention_score"`
	ExamStartedTime     *models.DateTime  `json:"exam_started_time"`
	ExamSubmittedTime   *models.DateTime  `json:"exam_submitted_time"`
}

// GazeData returns the gaze samples and counters recorded for a
// submission, to its proctor or staff.
func (c *Core) GazeData(u *models.User, id string) (*GazeData, error) {
	sub, err := c.watchable(u, id)
	if err != nil {
		return nil, err
	}
	return c.gazeOf(sub)
}

// gazeOf is sub's attention record; the caller has checked who may see it.
func (c *Core) gazeOf(sub *models.Submission) (*GazeData, error) {
	g := &GazeData{
		RetinaLocationLog: []json.RawMessage{}, FaceCountChanges: sub.FaceCountChanges, TotalAwayTime: sub.TotalAwayTime,
		TotalDistractedTime: sub.TotalDistractedTime, AttentionScore: sub.AttentionScore,
	}
	if sub.ExamStartedTime != nil {
		g.ExamStartedTime = &models.DateTime{Time: *sub.ExamStartedTime}
	}
	if sub.ExamSubmittedTime != nil {
		g.ExamSubmittedTime = &models.DateTime{Time: *sub.ExamSubmittedTime}
	}
	var batches [][]byte
	if err := c.q.QueryGazeSamples.Select(&batches, sub.ID); err != nil {
		return nil, err
	}
	for _, b := range batches {
		var points []json.RawMessage
		if json.Unmarshal(b, &points) == nil {
			g.RetinaLocationLog = append(g.RetinaLocationLog, points...)
		}
	}
	return g, nil
}

// --- archive ---------------------------------------------------------------

// ArchivedSubmission is a finished submission in the proctor archive.
type ArchivedSubmission struct {
	Name                  string           `db:"id" json:"name"`
	CandidateName         string           `db:"candidate_name" json:"candidate_name"`
	Status                string           `db:"status" json:"status"`
	AttentionScore        int              `db:"attention_score" json:"attention_score"`
	ExamStartedTime       *models.DateTime `db:"exam_started_time" json:"exam_started_time"`
	ExamSubmittedTime     *models.DateTime `db:"exam_submitted_time" json:"exam_submitted_time"`
	AssignedProctor       string           `db:"assigned_proctor" json:"assigned_proctor"`
	EnableVideoProctoring bool             `db:"enable_video_proctoring" json:"enable_video_proctoring"`
	EnableChat            bool             `db:"enable_chat" json:"enable_chat"`
	WarningMessageCount   int              `db:"warning_message_count" json:"warning_message_count"`
	LatestMessage         string           `db:"latest_message" json:"-"`
}

// ProctorArchive is a completed schedule with its recordings to review.
type ProctorArchive struct {
	Schedule    *models.Schedule
	Submissions []ArchivedSubmission
	Messages    []ProctorMessage
}

// ProctorArchive returns a completed schedule's finished submissions for
// review. Staff see all of them; a proctor sees the candidates that were
// assigned to them.
func (c *Core) ProctorArchive(u *models.User, schedule string) (*ProctorArchive, error) {
	if u == nil || !u.HasRole(models.RoleProctor, models.RoleManager, models.RoleAdmin) {
		return nil, Forbidden("You are not authorized to access this page.")
	}
	s, err := c.getSchedule(schedule)
	if err != nil {
		return nil, err
	}
	if s.Status != models.StatusCompleted {
		return nil, Invalid("Archive is only available for completed schedules.")
	}
	// Papers whose time ran out are closed before they are listed, in case
	// the background sweep has not reached them yet.
	c.sweepBeforeShowing()
	only := u.ID
	if staffOf(u, s.TeamID) {
		only = 0
	}
	a := &ProctorArchive{Schedule: s, Submissions: []ArchivedSubmission{}, Messages: []ProctorMessage{}}
	if err := c.q.QueryArchiveSubmissions.Select(&a.Submissions, s.ID, only); err != nil {
		return nil, err
	}
	for _, sub := range a.Submissions {
		msg := sub.LatestMessage
		if msg == "" {
			msg = "No messages"
		}
		a.Messages = append(a.Messages, ProctorMessage{
			ExamSubmission: sub.Name, CandidateName: sub.CandidateName, Message: msg, Status: sub.Status,
			EnableVideoProctoring: sub.EnableVideoProctoring, EnableChat: sub.EnableChat, WarningMessageCount: sub.WarningMessageCount,
		})
	}
	return a, nil
}

// --- reassignment ----------------------------------------------------------

// Reassign gives a submission to another proctor and/or evaluator of its
// schedule. An empty email leaves that role as it is. Only staff and the
// schedule's own partner may do this.
func (c *Core) Reassign(sc Scope, id, proctor, evaluator string) (*models.Submission, error) {
	sub, err := c.getSubmission(id)
	if err != nil {
		return nil, err
	}
	s, err := c.GetSchedule(sc, sub.ScheduleID)
	if err != nil {
		return nil, err
	}
	var ex []models.Examiner
	if err := c.q.GetScheduleExaminers.Select(&ex, s.ID); err != nil {
		return nil, err
	}
	find := func(email string, can func(models.Examiner) bool, what string) (int64, error) {
		for _, e := range ex {
			if strings.EqualFold(e.Email, strings.TrimSpace(email)) && can(e) {
				return e.UserID, nil
			}
		}
		return 0, Invalid("%s is not %s of this schedule", email, what)
	}
	t := c.track("submission", "reassign_submission", sub.ID)
	defer t.done(nil)
	if proctor != "" {
		uid, err := find(proctor, func(e models.Examiner) bool { return e.CanProctor }, "a proctor")
		if err != nil {
			return nil, err
		}
		if _, err := c.q.SetSubmissionProctor.Exec(sub.ID, uid); err != nil {
			return nil, err
		}
	}
	if evaluator != "" {
		uid, err := find(evaluator, func(e models.Examiner) bool { return e.CanEvaluate }, "an evaluator")
		if err != nil {
			return nil, err
		}
		if _, err := c.q.SetSubmissionEvaluator.Exec(sub.ID, uid); err != nil {
			return nil, err
		}
	}
	return c.getSubmission(id)
}
