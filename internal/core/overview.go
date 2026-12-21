package core

import (
	"sort"
	"strings"
	"time"

	"github.com/lib/pq"

	"github.com/lebmatter/invigil/models"
)

// StudioHome is the studio's landing page: what is live, a section per role
// the user holds, and activity over a few periods. Every number is cut to
// what the user may see:
//
//   - an admin sees the whole site;
//   - a manager the exams of their teams (and of no team);
//   - a partner user their partner's exams;
//   - a proctor or evaluator who has none of those only the submissions
//     assigned to them.
//
// Someone who holds none of these roles has no overview.
type StudioHome struct {
	// ScopeLabel says whose numbers these are; empty for the whole site.
	ScopeLabel string

	// The sections, one per role held.
	Admin      bool
	Authoring  bool
	Proctoring bool
	Evaluation bool
	// Assigned is true when the numbers are only the user's own
	// assignments (a proctor or evaluator with no content scope).
	Assigned bool

	Live     []LiveSchedule
	Activity []ActivityPeriod

	// Counts for the section cards: Exams, Questions and Upcoming for
	// those who author exams. (Admins' site-wide counts are in the
	// sidebar: AdminCounts.)
	Pending   int
	Exams     int
	Questions int
	Upcoming  int

	// The proctor's sessions (live, then the next seven days) and the
	// evaluator's papers, as cards.
	ProctorCards []DashCard
	EvalCards    []DashCard
	EvalPending  int
}

// LiveSchedule is a schedule open now and how its candidates are doing.
// For a proctor without a content scope the counts are of their own
// candidates only.
type LiveSchedule struct {
	models.Schedule
	Registered, NotStarted, Sitting, Submitted, Terminated, Warnings int
}

// Left is how long until the schedule closes, roughly.
func (l LiveSchedule) Left(now time.Time) string {
	d := l.End().Sub(now)
	switch {
	case d <= 0:
		return "closing"
	case d < time.Hour:
		return plural(int(d.Minutes())+1, "min") + " left"
	case d < 48*time.Hour:
		h := int(d.Hours())
		return plural(h, "hour") + " left"
	}
	return plural(int(d.Hours()/24), "day") + " left"
}

// ActivityPeriod is the activity of one period of the overview.
type ActivityPeriod struct {
	Key        string `db:"key"`
	Held       int    `db:"held"`
	Candidates int    `db:"candidates"`
	Done       int    `db:"done"`
	Passed     int    `db:"passed"`
	Failed     int    `db:"failed"`

	// Bars is the chart: exams started per hour, day or month.
	Bars    []Bar `db:"-"`
	BarsMax int   `db:"-"`
}

// PassRate is the share passed among attempts with a result, in percent;
// -1 when none has one.
func (a ActivityPeriod) PassRate() int {
	if a.Passed+a.Failed == 0 {
		return -1
	}
	return (a.Passed*100 + (a.Passed+a.Failed)/2) / (a.Passed + a.Failed)
}

// Bar is one bar of an activity chart.
type Bar struct {
	Label   string
	Started int
}

// activityCharts says how each period's chart is cut: the unit, how many
// bars, and how to label them (every nth).
var activityCharts = map[string]struct {
	unit  string
	n     int
	every int
	label string
}{
	"24h": {"hour", 24, 3, "15:04"},
	"7d":  {"day", 7, 1, "2 Jan"},
	"30d": {"day", 30, 5, "2 Jan"},
	"all": {"month", 12, 1, "Jan"},
}

// overviewScope is the scope arguments of the overview queries.
type overviewScope struct {
	partner  string
	narrow   bool
	teams    pq.StringArray
	assigned int64
}

func (s overviewScope) args() []any { return []any{s.partner, s.narrow, s.teams, s.assigned} }

// StudioOverview builds the overview for u.
func (c *Core) StudioOverview(u *models.User) (*StudioHome, error) {
	if u == nil {
		return nil, Forbidden("")
	}
	o := &StudioHome{
		Admin:      u.HasRole(models.RoleAdmin),
		Proctoring: u.HasRole(models.RoleProctor),
		Evaluation: u.HasRole(models.RoleEvaluator),
		Live:       []LiveSchedule{},
	}
	now := c.now()
	var sc overviewScope
	content, err := ScopeFor(u)
	switch {
	case err == nil:
		o.Authoring = true
		sc.partner = content.filter()
		sc.narrow, sc.teams = content.teamFilter("")
		switch {
		case content.All:
			// The whole site: nothing to say.
		case content.Manager && len(content.Teams) > 0:
			o.ScopeLabel = "In your teams: " + strings.Join(content.Teams, ", ")
		case content.Manager:
			o.ScopeLabel = "Exams that belong to no team"
		default:
			o.ScopeLabel = "For " + content.Partner
		}
	case o.Proctoring || o.Evaluation:
		// No content scope: only what is assigned to them.
		o.Assigned = true
		sc.assigned = u.ID
		o.ScopeLabel = "Your assigned candidates"
	default:
		// ScopeFor's reason (an unlinked partner account, say).
		return nil, err
	}

	if o.Authoring {
		var counts struct {
			Pending   int `db:"pending_evaluation"`
			Upcoming  int `db:"upcoming_schedules"`
			Exams     int `db:"exams"`
			Questions int `db:"questions"`
		}
		qNarrow, qTeams := content.teamFilter(kindQuestions)
		eNarrow, eTeams := content.teamFilter(kindResults)
		if err := c.q.GetOverviewCounts.Get(&counts, now, sc.partner, sc.narrow, sc.teams, qNarrow, qTeams, eNarrow, eTeams); err != nil {
			return nil, err
		}
		o.Pending, o.Upcoming, o.Exams, o.Questions = counts.Pending, counts.Upcoming, counts.Exams, counts.Questions
		if o.Live, err = c.liveSchedules(content, 0); err != nil {
			return nil, err
		}
	} else if o.Proctoring {
		if o.Live, err = c.proctorLive(u); err != nil {
			return nil, err
		}
	}

	if o.Proctoring {
		live, upcoming, err := c.ProctorCards(u)
		if err != nil {
			return nil, err
		}
		o.ProctorCards = append(live, upcoming...)
	}
	if o.Evaluation {
		items, err := c.EvaluatorPending(u)
		if err != nil {
			return nil, err
		}
		o.EvalPending = len(items)
		if o.EvalCards, err = c.EvaluatorCards(u); err != nil {
			return nil, err
		}
	}
	if o.Assigned {
		// Their own papers are what waits for them.
		o.Pending = o.EvalPending
	}

	if o.Activity, err = c.activity(now, sc); err != nil {
		return nil, err
	}
	return o, nil
}

// liveSchedules are the schedules open now in scope, with their counts;
// proctor > 0 counts only that proctor's candidates.
func (c *Core) liveSchedules(sc Scope, proctor int64) ([]LiveSchedule, error) {
	ongoing, err := c.OngoingSchedules(sc)
	if err != nil {
		return nil, err
	}
	out := []LiveSchedule{}
	for _, s := range ongoing {
		l, err := c.liveCounts(s, proctor)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// proctorLive are the open schedules where the proctor has candidates,
// counted over those candidates only.
func (c *Core) proctorLive(u *models.User) ([]LiveSchedule, error) {
	// Every candidate of theirs, the submitted too: the schedule is still
	// running when all of them are done.
	var rows []ProctorCandidate
	if err := c.q.QueryProctorSubmissions.Select(&rows, u.ID, pq.Array([]string{
		models.SubRegistered, models.SubStarted, models.SubSubmitted, models.SubTerminated})); err != nil {
		return nil, err
	}
	now := c.now()
	seen := map[string]bool{}
	out := []LiveSchedule{}
	for _, r := range rows {
		if seen[r.ScheduleID] || r.schedule().StatusAt(now, 0) != models.StatusOngoing {
			continue
		}
		seen[r.ScheduleID] = true
		s, err := c.getSchedule(r.ScheduleID)
		if err != nil {
			return nil, err
		}
		l, err := c.liveCounts(*s, u.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].End().Before(out[j].End()) })
	return out, nil
}

func (c *Core) liveCounts(s models.Schedule, proctor int64) (LiveSchedule, error) {
	var counts []struct {
		Status   string `db:"status"`
		Count    int    `db:"count"`
		Warnings int    `db:"warnings"`
	}
	l := LiveSchedule{Schedule: s}
	if err := c.q.QueryLiveCounts.Select(&counts, s.ID, proctor); err != nil {
		return l, err
	}
	for _, n := range counts {
		l.Registered += n.Count
		l.Warnings += n.Warnings
		switch n.Status {
		case models.SubRegistered:
			l.NotStarted = n.Count
		case models.SubStarted:
			l.Sitting = n.Count
		case models.SubSubmitted:
			l.Submitted = n.Count
		case models.SubTerminated:
			l.Terminated = n.Count
		}
	}
	return l, nil
}

// activity counts each period and draws its chart.
func (c *Core) activity(now time.Time, sc overviewScope) ([]ActivityPeriod, error) {
	periods := []ActivityPeriod{}
	if err := c.q.QueryActivityStats.Select(&periods, append([]any{now}, sc.args()...)...); err != nil {
		return nil, err
	}
	utc := now.UTC()
	for i := range periods {
		p := &periods[i]
		ch := activityCharts[p.Key]
		// The bars end with the current unit.
		var first time.Time
		var step func(t time.Time, n int) time.Time
		switch ch.unit {
		case "hour":
			first = utc.Truncate(time.Hour).Add(-time.Duration(ch.n-1) * time.Hour)
			step = func(t time.Time, n int) time.Time { return t.Add(time.Duration(n) * time.Hour) }
		case "day":
			first = time.Date(utc.Year(), utc.Month(), utc.Day()-(ch.n-1), 0, 0, 0, 0, time.UTC)
			step = func(t time.Time, n int) time.Time { return t.AddDate(0, 0, n) }
		case "month":
			first = time.Date(utc.Year(), utc.Month()-time.Month(ch.n-1), 1, 0, 0, 0, 0, time.UTC)
			step = func(t time.Time, n int) time.Time { return t.AddDate(0, n, 0) }
		}
		var rows []struct {
			At      time.Time `db:"at"`
			Started int       `db:"started"`
		}
		if err := c.q.QueryActivityBuckets.Select(&rows, append([]any{first, ch.unit}, sc.args()...)...); err != nil {
			return nil, err
		}
		by := map[string]int{}
		for _, r := range rows {
			at := time.Date(r.At.Year(), r.At.Month(), r.At.Day(), r.At.Hour(), 0, 0, 0, time.UTC)
			by[at.Format(time.RFC3339)] = r.Started
		}
		for k := 0; k < ch.n; k++ {
			t := step(first, k)
			// DATE_TRUNC of a UTC timestamp comes back without a zone.
			n := by[time.Date(t.Year(), t.Month(), t.Day(), t.Hour(), 0, 0, 0, time.UTC).Format(time.RFC3339)]
			b := Bar{Started: n}
			if k%ch.every == 0 {
				b.Label = t.Format(ch.label)
			}
			p.Bars = append(p.Bars, b)
			p.BarsMax = max(p.BarsMax, n)
		}
	}
	return periods, nil
}

// AdminCounts are the site-wide counters shown beside the admin links of
// the sidebar.
type AdminCounts struct {
	Exams    int `db:"exams"`
	Upcoming int `db:"upcoming_schedules"`
	Pending  int `db:"pending_evaluation"`
	Partners int `db:"partners"`
	Teams    int `db:"teams"`
	Users    int `db:"users"`
}

// AdminCounts counts the whole site; for admins only.
func (c *Core) AdminCounts(u *models.User) (*AdminCounts, error) {
	if !u.HasRole(models.RoleAdmin) {
		return nil, Forbidden("")
	}
	var n AdminCounts
	if err := c.q.GetAdminCounts.Get(&n, c.now()); err != nil {
		return nil, err
	}
	return &n, nil
}
