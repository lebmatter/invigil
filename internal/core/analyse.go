package core

import (
	"math"
	"net/url"
	"sort"
	"time"

	"github.com/lebmatter/invigil/internal/analysis"
	"github.com/lebmatter/invigil/models"
)

// The analysis page (/analyse): every exam, one exam, one schedule of it
// or one candidate's attempt, as a set of cards. It is for admins,
// managers and partners, each held to the exams whose results they may
// read (Scope, kindResults).
//
// What a card shows is decided here, never in the page:
//
//   - admins alone get the site's load and the attempts by partner and
//     team;
//   - proctoring figures (warnings, attention, gaze, proctor and evaluator
//     names) are for staff, as in the live monitor; partners get none;
//   - the question cards follow the exam's question sharing, as the old
//     per-question analytics did.

// The levels of the page.
const (
	LevelAll       = 0 // every exam
	LevelExam      = 1 // one exam, all its schedules
	LevelSchedule  = 2 // one schedule, all its candidates
	LevelCandidate = 3 // one candidate's attempt
)

// How much the analysis reads and shows.
const (
	// attemptCap bounds the attempts read for one exam or schedule.
	attemptCap   = 20000
	pointCap     = 2000 // points of a scatter
	topN         = 8    // rows of a top list
	busiestExams = 8
	rateMin      = 5 // papers with a result before an exam's pass rate counts
	groupsShown  = 8
	daysAhead    = 14
	backlogSpan  = 14
	spreadBins   = 12
	defaultSpan  = "30d"
)

// AnalyseQuery is what the page asks for: ids from the picker, and the
// period of the all-exams level.
type AnalyseQuery struct {
	Exam, Schedule, Candidate, Period string
}

// AnalyseOption is one entry of a picker list.
type AnalyseOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Note  string `json:"note,omitempty"`
}

// AnalyseCard is one card: its kind says how the page draws Data.
type AnalyseCard struct {
	Kind string `json:"kind"`
	Data any    `json:"data"`
}

// Analysed is the page at one level: the picker's choices and lists, and
// the cards the caller may see there.
type Analysed struct {
	Level     int       `json:"level"`
	Period    string    `json:"period"`
	Now       time.Time `json:"now"`
	Exam      string    `json:"exam"`
	Schedule  string    `json:"schedule"`
	Candidate string    `json:"candidate"`
	// The chosen exam's title and marks, the schedule's and the
	// candidate's names, for the page's heading.
	ExamTitle      string  `json:"exam_title,omitempty"`
	ScheduleLabel  string  `json:"schedule_label,omitempty"`
	CandidateLabel string  `json:"candidate_label,omitempty"`
	TotalMarks     int     `json:"total_marks,omitempty"`
	PassMark       float64 `json:"pass_mark,omitempty"`
	Duration       int     `json:"duration,omitempty"`

	Exams      []AnalyseOption `json:"exams"`
	Schedules  []AnalyseOption `json:"schedules"`
	Candidates []AnalyseOption `json:"candidates"`
	Cards      []AnalyseCard   `json:"cards"`
}

// Has reports whether the page has a card of kind.
func (a *Analysed) Has(kind string) bool {
	for _, c := range a.Cards {
		if c.Kind == kind {
			return true
		}
	}
	return false
}

func (a *Analysed) add(kind string, data any) {
	a.Cards = append(a.Cards, AnalyseCard{Kind: kind, Data: data})
}

// analyser carries what the cards of one request are built from.
type analyser struct {
	c     *Core
	sc    Scope
	out   *Analysed
	staff bool
	now   time.Time

	exam     *models.Exam
	schedule *models.Schedule
	attempt  *analysis.Attempt
	// attempts are the chosen schedule's, read once for the picker.
	attempts []analysis.Attempt
	x        analysis.Exam
	// questions is whether the caller may see the exam's questions.
	questions bool
}

// Analyse builds the analysis page for u. An exam, schedule or candidate
// the caller may not read is an error, as is a schedule of another exam or
// a candidate of another schedule.
func (c *Core) Analyse(u *models.User, q AnalyseQuery) (*Analysed, error) {
	sc, err := ScopeFor(u)
	if err != nil {
		return nil, err
	}
	period := q.Period
	if !oneOf(period, analysis.PeriodKeys...) {
		period = defaultSpan
	}
	an := &analyser{c: c, sc: sc, staff: sc.Staff(), now: c.now(),
		out: &Analysed{Period: period, Now: c.now(), Exams: []AnalyseOption{}, Schedules: []AnalyseOption{},
			Candidates: []AnalyseOption{}, Cards: []AnalyseCard{}}}
	if err := an.pick(q); err != nil {
		return nil, err
	}
	switch an.out.Level {
	case LevelAll:
		err = an.all()
	case LevelExam, LevelSchedule:
		err = an.group()
	default:
		err = an.one()
	}
	if err != nil {
		return nil, err
	}
	return an.out, nil
}

// pick checks the picker's choices in order and fills its lists.
func (an *analyser) pick(q AnalyseQuery) error {
	c, out := an.c, an.out
	exams, err := c.QueryExams(an.sc, "", 200, Live)
	if err != nil {
		return err
	}
	for _, e := range exams {
		out.Exams = append(out.Exams, AnalyseOption{ID: e.ID, Label: e.Title})
	}
	if q.Exam == "" {
		return nil
	}
	if an.exam, err = c.ViewExam(an.sc, q.Exam); err != nil {
		return err
	}
	e := an.exam
	out.Level, out.Exam, out.ExamTitle = LevelExam, e.ID, e.Title
	out.TotalMarks, out.PassMark, out.Duration = e.TotalMarks, e.PassPercentage, e.Duration
	an.x = analysis.Exam{Exam: e.ID}
	an.questions = an.sc.sees(kindQuestions, e.PartnerID, e.TeamID)
	// The exam may be shared with the caller while it is not in the
	// newest 200: it still shows as chosen.
	if !hasOption(out.Exams, e.ID) {
		out.Exams = append(out.Exams, AnalyseOption{ID: e.ID, Label: e.Title})
	}
	schedules, err := c.ViewSchedules(an.sc, e.ID)
	if err != nil {
		return err
	}
	loc := c.Location()
	for i := len(schedules) - 1; i >= 0; i-- {
		s := schedules[i]
		out.Schedules = append(out.Schedules, AnalyseOption{ID: s.ID, Label: scheduleLabel(&s, loc), Note: s.Status})
	}
	if q.Schedule == "" {
		return nil
	}
	if an.schedule, err = c.ViewSchedule(an.sc, q.Schedule); err != nil {
		return err
	}
	if an.schedule.ExamID != e.ID {
		return NotFound("Schedule")
	}
	out.Level, out.Schedule, out.ScheduleLabel = LevelSchedule, an.schedule.ID, scheduleLabel(an.schedule, loc)
	an.x.Schedule = an.schedule.ID
	if an.attempts, err = c.an.Attempts(an.x, attemptCap); err != nil {
		return err
	}
	for _, t := range an.attempts {
		label := t.Name
		if t.Name != t.Email {
			label += " (" + t.Email + ")"
		}
		out.Candidates = append(out.Candidates, AnalyseOption{ID: t.ID, Label: label, Note: t.Status})
		if t.ID == q.Candidate {
			t := t
			an.attempt = &t
		}
	}
	if q.Candidate == "" {
		return nil
	}
	if an.attempt == nil {
		return NotFound("Candidate")
	}
	out.Level, out.Candidate, out.CandidateLabel = LevelCandidate, an.attempt.ID, an.attempt.Name
	return nil
}

func hasOption(list []AnalyseOption, id string) bool {
	for _, o := range list {
		if o.ID == id {
			return true
		}
	}
	return false
}

// scheduleLabel names a schedule by its name and start.
func scheduleLabel(s *models.Schedule, loc *time.Location) string {
	return s.ID + " · " + s.StartDateTime.Time.In(loc).Format("02 Jan 2006, 15:04")
}

// ---- every exam ----------------------------------------------------------

// The all-exams cards' data.
type (
	allStats struct {
		Held       int `json:"held"`
		Candidates int `json:"candidates"`
		Done       int `json:"done"`
		Passed     int `json:"passed"`
		Failed     int `json:"failed"`
		Waiting    int `json:"waiting"`
	}
	outcomeCard struct {
		Period string         `json:"period"`
		Bars   []analysis.Bar `json:"bars"`
	}
	ratesCard struct {
		Hardest []analysis.ExamRate `json:"hardest"`
		Easiest []analysis.ExamRate `json:"easiest"`
		Min     int                 `json:"min"`
	}
)

func (an *analyser) all() error {
	c, sc, out, now := an.c, an.sc, an.out, an.now
	f := analysis.Filter{Partner: sc.filter()}
	var teams []string
	f.Narrow, teams = sc.teamFilter(kindResults)
	f.Teams = teams
	opt := analysis.Options{Exams: busiestExams}
	if sc.All {
		opt.Groups = groupsShown
	}
	p, err := c.an.OnePeriod(f, now, out.Period, opt)
	if err != nil {
		return err
	}
	backlog, err := c.an.Backlog(f, now, backlogSpan)
	if err != nil {
		return err
	}
	out.add("stats", allStats{Held: p.Held, Candidates: p.Candidates, Done: p.Done, Passed: p.Passed, Failed: p.Failed, Waiting: backlog.Waiting})
	out.add("outcome", outcomeCard{Period: p.Key, Bars: p.Bars})
	out.add("funnel", p.Funnel)
	out.add("busiest", p.TopExams)

	from := analysis.Since(out.Period, now)
	rates, err := c.an.PassRates(f, from, now, rateMin)
	if err != nil {
		return err
	}
	rc := ratesCard{Hardest: []analysis.ExamRate{}, Easiest: []analysis.ExamRate{}, Min: rateMin}
	for i := 0; i < len(rates) && i < topN/2; i++ {
		rc.Hardest = append(rc.Hardest, rates[i])
	}
	// The easiest are the other end, best first, without repeating one.
	for i := len(rates) - 1; i >= len(rc.Hardest) && len(rc.Easiest) < topN/2; i-- {
		rc.Easiest = append(rc.Easiest, rates[i])
	}
	out.add("rates", rc)

	ahead, err := c.an.Upcoming(f, now, daysAhead)
	if err != nil {
		return err
	}
	out.add("ahead", ahead)
	out.add("backlog", backlog)

	if an.staff {
		alerts, err := c.an.Alerts(f, from, now)
		if err != nil {
			return err
		}
		out.add("alerts", alerts)
		noisy, err := c.an.Noisy(f, from, now, topN)
		if err != nil {
			return err
		}
		out.add("noisy", noisy)
	}
	if sc.All {
		load, err := c.an.Load(f, now)
		if err != nil {
			return err
		}
		out.add("load", load[:])
		out.add("groups", p.Groups)
	}
	return nil
}

// ---- one exam, or one schedule -------------------------------------------

// The exam and schedule cards' data.
type (
	summaryCard struct {
		analysis.Statuses
		Started    int     `json:"started"`
		PassRate   float64 `json:"pass_rate"`
		Marked     int     `json:"marked"`
		AvgScore   float64 `json:"avg_score"`
		MaxScore   float64 `json:"max_score"`
		MinScore   float64 `json:"min_score"`
		AvgMinutes float64 `json:"avg_minutes"`
		TotalMarks int     `json:"total_marks"`
	}
	scoresCard struct {
		Bins     [10]int `json:"bins"`
		PassMark float64 `json:"pass_mark"`
		Marked   int     `json:"marked"`
		// Mark is the chosen candidate's score as a percentage of the
		// total (candidate level only).
		Mark *float64 `json:"mark,omitempty"`
	}
	resultsCard struct {
		Passed     int `json:"passed"`
		Failed     int `json:"failed"`
		Pending    int `json:"pending"`
		Terminated int `json:"terminated"`
		Sitting    int `json:"sitting"`
	}
	funnelCard struct {
		Registered int `json:"registered"`
		Started    int `json:"started"`
		Submitted  int `json:"submitted"`
		Passed     int `json:"passed"`
	}
	groupRate struct {
		Label     string  `json:"label"`
		Questions int     `json:"questions"`
		Attempts  int     `json:"attempts"`
		Rate      float64 `json:"rate"`
	}
	durationsCard struct {
		// Bins are papers by minutes taken, in tenths of the exam's
		// duration; the last bin is over the duration (extra time).
		Bins     [11]int `json:"bins"`
		Duration int     `json:"duration"`
		Papers   int     `json:"papers"`
	}
	point struct {
		ID        string  `json:"id"`
		Name      string  `json:"name"`
		Attention int     `json:"attention"`
		Marks     float64 `json:"marks"`
		Warnings  int     `json:"warnings"`
	}
	scatterCard struct {
		Points     []point `json:"points"`
		TotalMarks int     `json:"total_marks"`
		Truncated  bool    `json:"truncated"`
	}
	rankRow struct {
		ID         string  `json:"id"`
		Name       string  `json:"name"`
		Email      string  `json:"email"`
		Status     string  `json:"status"`
		Result     string  `json:"result"`
		Evaluation string  `json:"evaluation"`
		Marks      float64 `json:"marks"`
		Minutes    float64 `json:"minutes"`
		Warnings   *int    `json:"warnings,omitempty"`
		Attention  *int    `json:"attention,omitempty"`
	}
	spreadCard struct {
		From      time.Time `json:"from"`
		Step      float64   `json:"step"` // seconds
		Started   []int     `json:"started"`
		Submitted []int     `json:"submitted"`
	}
	timelineCard struct {
		From   time.Time         `json:"from"`
		Step   float64           `json:"step"` // seconds
		Totals []int             `json:"totals"`
		Detail []analysis.Bucket `json:"detail"`
	}
)

func (an *analyser) group() error {
	c, out, e := an.c, an.out, an.exam
	st, err := c.an.Statuses(an.x)
	if err != nil {
		return err
	}
	attempts, err := an.allAttempts()
	if err != nil {
		return err
	}
	out.add("summary", an.summary(st, attempts))
	out.add("results", resultsCard{Passed: st.Passed, Failed: st.Failed, Pending: st.Pending, Terminated: st.Terminated, Sitting: st.Sitting})
	out.add("funnel", funnelCard{Registered: st.Registered, Started: st.Started(), Submitted: st.Submitted, Passed: st.Passed})
	out.add("scores", an.scores(attempts, nil))

	if out.Level == LevelExam {
		cmp, err := c.AnalyticsScheduleComparison(an.sc, e.ID)
		if err != nil {
			return err
		}
		out.add("schedules", cmp)
		out.add("durations", an.durations(attempts))
	} else {
		out.add("ranking", an.ranking(attempts))
		out.add("spread", an.spread(attempts))
	}

	if an.questions {
		qs, err := c.AnalyticsQuestions(an.sc, e.ID, an.x.Schedule)
		if err != nil {
			return err
		}
		out.add("hardest", hardest(qs))
		out.add("review", review(qs))
		out.add("questions", qs)
		if out.Level == LevelExam {
			out.add("categories", byCategory(qs))
			out.add("difficulty", byDifficulty(qs))
		}
	}

	if !an.staff {
		return nil
	}
	inc, err := c.AnalyticsIncidents(an.sc, e.ID, an.x.Schedule)
	if err != nil {
		return err
	}
	if out.Level == LevelSchedule {
		tl, err := an.timeline("", an.schedule.StartDateTime.Time, an.schedule.End(), 5*time.Minute, 24)
		if err != nil {
			return err
		}
		out.add("timeline", tl)
	}
	out.add("alerts", alertCounts(inc.Summary.ByType))
	if out.Level == LevelExam {
		out.add("flagged", flagged(inc.Candidates))
	} else {
		pr, err := c.an.Proctors(an.x)
		if err != nil {
			return err
		}
		out.add("proctors", pr)
		ev, err := c.an.Evaluators(an.x)
		if err != nil {
			return err
		}
		out.add("evaluators", ev)
	}
	out.add("attention", an.scatter(attempts))
	return nil
}

// allAttempts are the attempts of the exam, or of the chosen schedule.
func (an *analyser) allAttempts() ([]analysis.Attempt, error) {
	if an.x.Schedule != "" {
		return an.attempts, nil
	}
	return an.c.an.Attempts(an.x, attemptCap)
}

func (an *analyser) summary(st *analysis.Statuses, attempts []analysis.Attempt) summaryCard {
	s := summaryCard{Statuses: *st, Started: st.Started(), TotalMarks: an.exam.TotalMarks}
	if n := st.Passed + st.Failed; n > 0 {
		s.PassRate = round(float64(st.Passed)*100/float64(n), 1)
	}
	sum, secs, timed := 0.0, 0.0, 0
	for _, t := range attempts {
		if d := t.Seconds(); d > 0 {
			secs += d
			timed++
		}
		if !t.Marked() {
			continue
		}
		if s.Marked == 0 || t.Marks > s.MaxScore {
			s.MaxScore = t.Marks
		}
		if s.Marked == 0 || t.Marks < s.MinScore {
			s.MinScore = t.Marks
		}
		s.Marked++
		sum += t.Marks
	}
	if s.Marked > 0 {
		s.AvgScore = round(sum/float64(s.Marked), 2)
	}
	if timed > 0 {
		s.AvgMinutes = round(secs/float64(timed)/60, 1)
	}
	return s
}

// scores are the marked papers in tenths of the total; mine marks the
// chosen candidate's paper.
func (an *analyser) scores(attempts []analysis.Attempt, mine *analysis.Attempt) scoresCard {
	total := float64(max(an.exam.TotalMarks, 1))
	out := scoresCard{PassMark: an.exam.PassPercentage}
	for _, t := range attempts {
		if !t.Marked() {
			continue
		}
		out.Bins[min(9, max(0, int(math.Floor(t.Marks*10/total))))]++
		out.Marked++
	}
	if mine != nil && mine.Marked() {
		pct := round(mine.Marks*100/total, 1)
		out.Mark = &pct
	}
	return out
}

func (an *analyser) durations(attempts []analysis.Attempt) durationsCard {
	out := durationsCard{Duration: an.exam.Duration}
	limit := float64(max(an.exam.Duration, 1)) * 60
	for _, t := range attempts {
		d := t.Seconds()
		if d <= 0 {
			continue
		}
		out.Papers++
		out.Bins[min(10, int(d*10/limit))]++
	}
	return out
}

func (an *analyser) ranking(attempts []analysis.Attempt) []rankRow {
	out := make([]rankRow, 0, len(attempts))
	for _, t := range attempts {
		r := rankRow{ID: t.ID, Name: t.Name, Email: t.Email, Status: t.Status, Result: t.Result, Evaluation: t.Evaluation,
			Marks: t.Marks, Minutes: round(t.Seconds()/60, 1)}
		if an.staff {
			w, a := t.Warnings, t.Attention
			r.Warnings, r.Attention = &w, &a
		}
		out = append(out, r)
	}
	return out
}

// spread is when the schedule's candidates started and submitted, over the
// schedule's window.
func (an *analyser) spread(attempts []analysis.Attempt) spreadCard {
	from, to := an.schedule.StartDateTime.Time, an.schedule.End()
	step := max(to.Sub(from)/spreadBins, time.Minute)
	out := spreadCard{From: from, Step: step.Seconds(), Started: make([]int, spreadBins), Submitted: make([]int, spreadBins)}
	at := func(t time.Time) int { return min(spreadBins-1, max(0, int(t.Sub(from)/step))) }
	for _, t := range attempts {
		if t.Started != nil {
			out.Started[at(*t.Started)]++
		}
		if t.Submitted != nil && t.Status == models.SubSubmitted {
			out.Submitted[at(*t.Submitted)]++
		}
	}
	return out
}

// timeline is the warnings from from to to (of the attempt sub alone, if
// not ""), in about n buckets of at least least.
func (an *analyser) timeline(sub string, from, to time.Time, least time.Duration, n int) (timelineCard, error) {
	step := max(least, (to.Sub(from)/time.Duration(n) + time.Minute - 1).Truncate(time.Minute))
	buckets, err := an.c.an.WarningTimes(an.x, sub, from, step)
	if err != nil {
		return timelineCard{}, err
	}
	size := int(math.Ceil(float64(to.Sub(from)) / float64(step)))
	for _, b := range buckets {
		size = max(size, b.At+1)
	}
	out := timelineCard{From: from, Step: step.Seconds(), Totals: make([]int, max(size, 1)), Detail: buckets}
	for _, b := range buckets {
		out.Totals[b.At] += b.N
	}
	return out, nil
}

func (an *analyser) scatter(attempts []analysis.Attempt) scatterCard {
	out := scatterCard{Points: []point{}, TotalMarks: an.exam.TotalMarks}
	for _, t := range attempts {
		if !t.Marked() {
			continue
		}
		if len(out.Points) == pointCap {
			out.Truncated = true
			break
		}
		out.Points = append(out.Points, point{ID: t.ID, Name: t.Name, Attention: t.Attention, Marks: t.Marks, Warnings: t.Warnings})
	}
	return out
}

// hardest are the attempted questions with the lowest success rate.
func hardest(qs []QuestionStat) []QuestionStat {
	out := []QuestionStat{}
	for _, q := range qs {
		if q.SuccessRate != nil {
			out = append(out, q)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return *out[i].SuccessRate < *out[j].SuccessRate })
	return out[:min(len(out), topN)]
}

// review are the questions that tell strong papers from weak ones poorly:
// a discrimination index under 0.1, the worst first.
func review(qs []QuestionStat) []QuestionStat {
	out := []QuestionStat{}
	for _, q := range qs {
		if q.DIndex != nil && *q.DIndex < 0.1 {
			out = append(out, q)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return *out[i].DIndex < *out[j].DIndex })
	return out
}

// rollUp adds questions up into groups: attempts, right answers and the
// share right.
func rollUp(qs []QuestionStat, key func(QuestionStat) string, order []string) []groupRate {
	type acc struct{ questions, attempts, right int }
	by := map[string]*acc{}
	seen := []string{}
	for _, q := range qs {
		k := key(q)
		a := by[k]
		if a == nil {
			a = &acc{}
			by[k] = a
			seen = append(seen, k)
		}
		a.questions++
		a.attempts += q.TotalAttempts
		a.right += q.CorrectCount
	}
	if order == nil {
		sort.Strings(seen)
		order = seen
	}
	out := []groupRate{}
	for _, k := range order {
		a := by[k]
		if a == nil {
			continue
		}
		g := groupRate{Label: k, Questions: a.questions, Attempts: a.attempts}
		if a.attempts > 0 {
			g.Rate = round(float64(a.right)*100/float64(a.attempts), 1)
		}
		out = append(out, g)
	}
	return out
}

func byCategory(qs []QuestionStat) []groupRate {
	return rollUp(qs, func(q QuestionStat) string { return q.Category }, nil)
}

// untagged labels questions with no difficulty.
const untagged = "Untagged"

func byDifficulty(qs []QuestionStat) []groupRate {
	return rollUp(qs, func(q QuestionStat) string {
		if q.Difficulty == "" {
			return untagged
		}
		return q.Difficulty
	}, []string{"Simple", "Medium", "Hard", untagged})
}

// alertCounts are warnings by type, most first, without the empty ones.
func alertCounts(by map[string]int) []analysis.Count {
	out := []analysis.Count{}
	for k, n := range by {
		if n > 0 {
			out = append(out, analysis.Count{Label: k, N: n})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Label < out[j].Label
	})
	return out
}

// flagged are the candidates with the most warnings.
func flagged(cands []IncidentCandidate) []IncidentCandidate {
	out := append([]IncidentCandidate{}, cands...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].Total > out[j].Total })
	return out[:min(len(out), topN)]
}

// ---- one candidate -------------------------------------------------------

// The candidate cards' data.
type (
	resultCard struct {
		Status     string  `json:"status"`
		Result     string  `json:"result"`
		Evaluation string  `json:"evaluation"`
		Marks      float64 `json:"marks"`
		TotalMarks int     `json:"total_marks"`
		Percent    float64 `json:"percent"`
		PassMark   float64 `json:"pass_mark"`
		// Rank among the schedule's marked papers (ties share one), and
		// the share of them scoring lower; 0 when this paper has no marks.
		Rank       int     `json:"rank"`
		Of         int     `json:"of"`
		Percentile float64 `json:"percentile"`
	}
	answerCell struct {
		analysis.AttemptAnswer
		Outcome string `json:"outcome"`
	}
	cohortRow struct {
		Label  string   `json:"label"`
		You    *float64 `json:"you"`
		Cohort float64  `json:"cohort"`
		Count  int      `json:"questions"`
	}
	timingCard struct {
		Started      *time.Time `json:"started"`
		Submitted    *time.Time `json:"submitted"`
		Minutes      float64    `json:"minutes"`
		Median       float64    `json:"median"`
		ExtraMinutes int        `json:"extra_minutes"`
		Duration     int        `json:"duration"`
	}
	attentionCard struct {
		Score       int     `json:"score"`
		Away        float64 `json:"away"`
		Distracted  float64 `json:"distracted"`
		FaceChanges int     `json:"face_changes"`
		Warnings    int     `json:"warnings"`
	}
	logCard struct {
		Counts []analysis.Count `json:"counts"`
		Href   string           `json:"href"`
	}
)

func (an *analyser) one() error {
	c, out, me := an.c, an.out, an.attempt
	attempts, err := an.allAttempts()
	if err != nil {
		return err
	}
	out.add("result", an.result(attempts))
	out.add("scores", an.scores(attempts, me))

	if an.questions {
		answers, err := c.an.Answers(me.ID)
		if err != nil {
			return err
		}
		cells := make([]answerCell, 0, len(answers))
		for _, a := range answers {
			cells = append(cells, answerCell{AttemptAnswer: a, Outcome: a.Outcome()})
		}
		out.add("answers", cells)
		qs, err := c.AnalyticsQuestions(an.sc, an.exam.ID, an.x.Schedule)
		if err != nil {
			return err
		}
		out.add("cohort", cohort(cells, qs))
	}
	out.add("timing", an.timing(attempts))

	if !an.staff {
		return nil
	}
	if me.Started != nil {
		to := an.now
		if me.Submitted != nil {
			to = *me.Submitted
		}
		to = minTime(to, me.Started.Add(time.Duration(an.exam.Duration+me.ExtraMinutes)*time.Minute))
		tl, err := an.timeline(me.ID, *me.Started, maxTime(to, me.Started.Add(time.Minute)), time.Minute, 30)
		if err != nil {
			return err
		}
		out.add("timeline", tl)
	}
	out.add("attention1", attentionCard{Score: me.Attention, Away: me.Away, Distracted: me.Distracted, FaceChanges: me.FaceChanges, Warnings: me.Warnings})
	sub, err := c.getSubmission(me.ID)
	if err != nil {
		return err
	}
	g, err := c.gazeOf(sub)
	if err != nil {
		return err
	}
	out.add("gaze", g)
	counts, err := c.an.Messages(me.ID)
	if err != nil {
		return err
	}
	out.add("log", logCard{Counts: counts, Href: "/proctor-archive?exam_schedule=" + url.QueryEscape(an.schedule.ID)})
	return nil
}

func (an *analyser) result(attempts []analysis.Attempt) resultCard {
	me := an.attempt
	r := resultCard{Status: me.Status, Result: me.Result, Evaluation: me.Evaluation, Marks: me.Marks,
		TotalMarks: an.exam.TotalMarks, PassMark: an.exam.PassPercentage}
	if an.exam.TotalMarks > 0 {
		r.Percent = round(me.Marks*100/float64(an.exam.TotalMarks), 1)
	}
	if !me.Marked() {
		return r
	}
	higher, lower := 0, 0
	for _, t := range attempts {
		if !t.Marked() {
			continue
		}
		r.Of++
		switch {
		case t.Marks > me.Marks:
			higher++
		case t.Marks < me.Marks:
			lower++
		}
	}
	r.Rank = higher + 1
	r.Percentile = round(float64(lower)*100/float64(r.Of), 1)
	return r
}

// cohort sets the candidate's share right in each category beside the
// schedule's.
func cohort(cells []answerCell, qs []QuestionStat) []cohortRow {
	type acc struct{ tried, right int }
	mine := map[string]*acc{}
	for _, a := range cells {
		m := mine[a.Category]
		if m == nil {
			m = &acc{}
			mine[a.Category] = m
		}
		switch a.Outcome {
		case "right":
			m.tried++
			m.right++
		case "wrong":
			m.tried++
		}
	}
	out := []cohortRow{}
	for _, g := range byCategory(qs) {
		m := mine[g.Label]
		if m == nil {
			continue
		}
		row := cohortRow{Label: g.Label, Cohort: g.Rate, Count: g.Questions}
		if m.tried > 0 {
			v := round(float64(m.right)*100/float64(m.tried), 1)
			row.You = &v
		}
		out = append(out, row)
	}
	return out
}

func (an *analyser) timing(attempts []analysis.Attempt) timingCard {
	me := an.attempt
	t := timingCard{Started: me.Started, Submitted: me.Submitted, Minutes: round(me.Seconds()/60, 1),
		ExtraMinutes: me.ExtraMinutes, Duration: an.exam.Duration}
	var secs []float64
	for _, a := range attempts {
		if d := a.Seconds(); d > 0 {
			secs = append(secs, d)
		}
	}
	if len(secs) > 0 {
		sort.Float64s(secs)
		mid := len(secs) / 2
		m := secs[mid]
		if len(secs)%2 == 0 {
			m = (secs[mid-1] + secs[mid]) / 2
		}
		t.Median = round(m/60, 1)
	}
	return t
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
