package analysis

import (
	"fmt"
	"time"

	"github.com/lib/pq"
)

// Period is the activity of one period: its counts, a chart of attempts
// started by outcome, and (with Options) the busiest exams, drop-off and
// who the attempts belong to.
type Period struct {
	Key        string `db:"key" json:"key"`
	Held       int    `db:"held" json:"held"`
	Candidates int    `db:"candidates" json:"candidates"`
	Done       int    `db:"done" json:"done"`
	Passed     int    `db:"passed" json:"passed"`
	Failed     int    `db:"failed" json:"failed"`

	Bars    []Bar `db:"-" json:"bars"`
	BarsMax int   `db:"-" json:"max"`

	TopExams []ExamRow `db:"-" json:"top"`
	Funnel   *Funnel   `db:"-" json:"funnel"`
	Groups   []Group   `db:"-" json:"groups"`
}

// PassRate is the share passed among attempts with a result, in percent;
// -1 when none has one.
func (p Period) PassRate() int {
	if p.Passed+p.Failed == 0 {
		return -1
	}
	return (p.Passed*100 + (p.Passed+p.Failed)/2) / (p.Passed + p.Failed)
}

// Bar is one bar of a period's chart: the attempts started in that hour,
// day or month, by what became of them. Other is the rest: still sitting,
// or submitted without a result.
type Bar struct {
	Label      string `json:"l"`
	Started    int    `json:"v"`
	Passed     int    `json:"passed"`
	Failed     int    `json:"failed"`
	Awaiting   int    `json:"awaiting"`
	Terminated int    `json:"terminated"`
	Other      int    `json:"other"`
}

// ExamRow is one of the busiest exams of a period. Bins are its marked
// papers' scores in tenths of the total.
type ExamRow struct {
	ID         string  `db:"id" json:"id"`
	Title      string  `db:"title" json:"title"`
	PassMark   float64 `db:"pass_percentage" json:"pass_mark"`
	Candidates int     `db:"candidates" json:"candidates"`
	Passed     int     `db:"passed" json:"passed"`
	Failed     int     `db:"failed" json:"failed"`
	Waiting    int     `db:"waiting" json:"waiting"`
	Terminated int     `db:"terminated" json:"terminated"`
	Bins       [10]int `db:"-" json:"bins"`
}

// Funnel is how far the candidates of the period's schedules got.
type Funnel struct {
	Registered int `db:"registered" json:"registered"`
	Started    int `db:"started" json:"started"`
	Submitted  int `db:"submitted" json:"submitted"`
	Passed     int `db:"passed" json:"passed"`
}

// Group is the attempts of a partner's exams, a team's, or (Kind "") of
// exams of no one.
type Group struct {
	Kind  string `db:"kind" json:"kind"`
	Label string `db:"label" json:"label"`
	N     int    `db:"n" json:"n"`
}

// Options says what Activity adds to each period beyond its counts and
// chart.
type Options struct {
	// Exams adds the busiest exams (with their scores) and the drop-off.
	Exams int
	// Groups adds the attempts by partner and team.
	Groups int
}

// chart says how each period's chart is cut: the unit, how many bars,
// how to label them, and every how many bars a label goes.
var chart = map[string]struct {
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

// since is when a period starts ("all": the beginning of time).
func since(key string, now time.Time) time.Time {
	switch key {
	case "24h":
		return now.Add(-24 * time.Hour)
	case "7d":
		return now.AddDate(0, 0, -7)
	case "30d":
		return now.AddDate(0, 0, -30)
	}
	return time.Time{}
}

// Activity is the last 24 hours, 7 days, 30 days and all time, as of now.
func (a *Analysis) Activity(f Filter, now time.Time, o Options) ([]Period, error) {
	periods := []Period{}
	if err := a.sel(&periods, "activity-stats", f.args(now)...); err != nil {
		return nil, err
	}
	for i := range periods {
		if err := a.fill(&periods[i], f, now, o); err != nil {
			return nil, err
		}
	}
	return periods, nil
}

// PeriodKeys are the periods Activity covers, shortest first.
var PeriodKeys = []string{"24h", "7d", "30d", "all"}

// OnePeriod is the period key of Activity alone, as of now.
func (a *Analysis) OnePeriod(f Filter, now time.Time, key string, o Options) (*Period, error) {
	if _, ok := chart[key]; !ok {
		return nil, fmt.Errorf("analysis: no period %q", key)
	}
	periods := []Period{}
	if err := a.sel(&periods, "activity-stats", f.args(now)...); err != nil {
		return nil, err
	}
	for i := range periods {
		if periods[i].Key == key {
			p := &periods[i]
			return p, a.fill(p, f, now, o)
		}
	}
	return nil, fmt.Errorf("analysis: period %q not counted", key)
}

// Since is when the period key starts, as of now ("all": the beginning
// of time).
func Since(key string, now time.Time) time.Time { return since(key, now) }

// fill adds a period's chart and what o asks for to its counts.
func (a *Analysis) fill(p *Period, f Filter, now time.Time, o Options) error {
	if err := a.bars(p, f, now); err != nil {
		return err
	}
	from := since(p.Key, now)
	if o.Exams > 0 {
		var err error
		if p.TopExams, err = a.topExams(f, from, now, o.Exams); err != nil {
			return err
		}
		p.Funnel = &Funnel{}
		if err := a.get(p.Funnel, "funnel", f.args(from, now)...); err != nil {
			return err
		}
	}
	if o.Groups > 0 {
		p.Groups = []Group{}
		if err := a.sel(&p.Groups, "groups", f.args(from, now, o.Groups)...); err != nil {
			return err
		}
	}
	return nil
}

// bars draws a period's chart, which ends with the current unit.
func (a *Analysis) bars(p *Period, f Filter, now time.Time) error {
	ch := chart[p.Key]
	utc := now.UTC()
	var first time.Time
	var step func(t time.Time, n int) time.Time
	switch ch.unit {
	case "hour":
		first = utc.Truncate(time.Hour).Add(-time.Duration(ch.n-1) * time.Hour)
		step = func(t time.Time, n int) time.Time { return t.Add(time.Duration(n) * time.Hour) }
	case "day":
		first = utcDay(utc).AddDate(0, 0, -(ch.n - 1))
		step = func(t time.Time, n int) time.Time { return t.AddDate(0, 0, n) }
	default:
		first = time.Date(utc.Year(), utc.Month()-time.Month(ch.n-1), 1, 0, 0, 0, 0, time.UTC)
		step = func(t time.Time, n int) time.Time { return t.AddDate(0, n, 0) }
	}
	var rows []struct {
		At         time.Time `db:"at"`
		Started    int       `db:"started"`
		Passed     int       `db:"passed"`
		Failed     int       `db:"failed"`
		Awaiting   int       `db:"awaiting"`
		Terminated int       `db:"terminated"`
	}
	if err := a.sel(&rows, "outcome-buckets", f.args(first, ch.unit)...); err != nil {
		return err
	}
	by := map[string]Bar{}
	for _, r := range rows {
		by[slot(r.At)] = Bar{Started: r.Started, Passed: r.Passed, Failed: r.Failed, Awaiting: r.Awaiting, Terminated: r.Terminated,
			Other: max(0, r.Started-r.Passed-r.Failed-r.Awaiting-r.Terminated)}
	}
	p.Bars = make([]Bar, 0, ch.n)
	for k := 0; k < ch.n; k++ {
		t := step(first, k)
		b := by[slot(t)]
		if k%ch.every == 0 {
			b.Label = t.Format(ch.label)
		}
		p.Bars = append(p.Bars, b)
		p.BarsMax = max(p.BarsMax, b.Started)
	}
	return nil
}

// topExams are the n exams with the most attempts started in [from, to],
// with the score bins of each.
func (a *Analysis) topExams(f Filter, from, to time.Time, n int) ([]ExamRow, error) {
	out := []ExamRow{}
	if err := a.sel(&out, "top-exams", f.args(from, to, n)...); err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return out, nil
	}
	ids := make([]string, len(out))
	at := map[string]int{}
	for i, e := range out {
		ids[i], at[e.ID] = e.ID, i
	}
	var bins []struct {
		Exam string `db:"exam_id"`
		Bin  int    `db:"bin"`
		N    int    `db:"n"`
	}
	if err := a.sel(&bins, "score-bins", f.args(pq.StringArray(ids), from, to)...); err != nil {
		return nil, err
	}
	for _, b := range bins {
		if i, ok := at[b.Exam]; ok && b.Bin >= 0 && b.Bin < 10 {
			out[i].Bins[b.Bin] = b.N
		}
	}
	return out, nil
}
