package analysis

import (
	"time"
)

// Day is one day ahead: the schedules starting that (UTC) day and their
// candidates.
type Day struct {
	Day        time.Time `json:"day"`
	Schedules  int       `json:"schedules"`
	Candidates int       `json:"candidates"`
}

// Upcoming is the next n days, today first.
func (a *Analysis) Upcoming(f Filter, now time.Time, n int) ([]Day, error) {
	from := utcDay(now)
	var rows []struct {
		At         time.Time `db:"at"`
		Schedules  int       `db:"schedules"`
		Candidates int       `db:"candidates"`
	}
	if err := a.sel(&rows, "upcoming", f.args(now, from.AddDate(0, 0, n))...); err != nil {
		return nil, err
	}
	by := map[string]Day{}
	for _, r := range rows {
		by[slot(r.At)] = Day{Schedules: r.Schedules, Candidates: r.Candidates}
	}
	out := make([]Day, n)
	for i := range out {
		d := from.AddDate(0, 0, i)
		out[i] = by[slot(d)]
		out[i].Day = d
	}
	return out, nil
}

// Load is, for each hour of the (UTC) day, the most candidates in an exam
// at once during that hour over the last 7 days.
func (a *Analysis) Load(f Filter, now time.Time) ([24]int, error) {
	var out [24]int
	var rows []struct {
		At time.Time `db:"at"`
		N  int       `db:"n"`
	}
	if err := a.sel(&rows, "load", f.args(now)...); err != nil {
		return out, err
	}
	for _, r := range rows {
		h := r.At.UTC().Hour()
		out[h] = max(out[h], r.N)
	}
	return out, nil
}

// Backlog is the papers waiting for an evaluator: how many now, since when
// the oldest has waited, and how many at this time of day on each of the
// last days (the last being now).
type Backlog struct {
	Waiting int        `db:"waiting" json:"waiting"`
	Oldest  *time.Time `db:"oldest" json:"oldest"`
	Trend   []int      `db:"-" json:"trend"`
}

// Backlog is the backlog now and over the last n days.
func (a *Analysis) Backlog(f Filter, now time.Time, n int) (*Backlog, error) {
	b := &Backlog{}
	if err := a.get(b, "backlog-now", f.args()...); err != nil {
		return nil, err
	}
	var rows []struct {
		At time.Time `db:"at"`
		N  int       `db:"n"`
	}
	if err := a.sel(&rows, "backlog-trend", f.args(now, n)...); err != nil {
		return nil, err
	}
	b.Trend = make([]int, 0, len(rows))
	for _, r := range rows {
		b.Trend = append(b.Trend, r.N)
	}
	return b, nil
}

// Session is a schedule and how it went for its candidates who started:
// how many, how many were terminated, and the warnings they had.
type Session struct {
	ScheduleID string    `db:"schedule_id" json:"schedule"`
	ExamID     string    `db:"exam_id" json:"exam"`
	Title      string    `db:"title" json:"title"`
	Start      time.Time `db:"start" json:"start"`
	Candidates int       `db:"candidates" json:"candidates"`
	Terminated int       `db:"terminated" json:"terminated"`
	Alerts     int       `db:"alerts" json:"alerts"`
}

// Alerts are the warnings raised in [from, to] in the exams of f, by
// type, most first.
func (a *Analysis) Alerts(f Filter, from, to time.Time) ([]Count, error) {
	out := []Count{}
	return out, a.sel(&out, "alert-types", f.args(from, to)...)
}

// Noisy are the n schedules of f that started in [from, to] with the most
// warnings.
func (a *Analysis) Noisy(f Filter, from, to time.Time, n int) ([]Session, error) {
	out := []Session{}
	return out, a.sel(&out, "noisy-sessions", f.args(from, to, n)...)
}

// ExamRate is an exam's pass rate over the papers with a result.
type ExamRate struct {
	ID      string  `db:"id" json:"id"`
	Title   string  `db:"title" json:"title"`
	Decided int     `db:"decided" json:"decided"`
	Passed  int     `db:"passed" json:"passed"`
	Rate    float64 `db:"rate" json:"rate"`
}

// PassRates are the exams of f with at least min papers that got a result
// among the attempts started in [from, to], lowest pass rate first.
func (a *Analysis) PassRates(f Filter, from, to time.Time, min int) ([]ExamRate, error) {
	out := []ExamRate{}
	return out, a.sel(&out, "pass-rates", f.args(from, to, min)...)
}

// Evaluating is an evaluator's own work.
type Evaluating struct {
	// Queue is their waiting papers by exam, oldest first.
	Queue []QueueRow `json:"queue"`
	// Median time from submission to marked, in seconds, of the papers
	// they finished in the last 30 days (Marked of them) and in the 30
	// days before (PrevMarked).
	Median     float64 `json:"median"`
	Marked     int     `json:"marked"`
	PrevMedian float64 `json:"prev_median"`
	PrevMarked int     `json:"prev_marked"`
	// Throughput is the last days: papers they marked and papers that
	// reached them, each day.
	Throughput []Throughput `json:"throughput"`
}

// QueueRow is an exam's papers waiting for an evaluator, by how long they
// have waited: under a day, one to three days, longer.
type QueueRow struct {
	ExamID string `db:"exam_id" json:"exam"`
	Title  string `db:"title" json:"title"`
	Fresh  int    `db:"fresh" json:"fresh"`
	Mid    int    `db:"mid" json:"mid"`
	Old    int    `db:"old" json:"old"`
}

// Throughput is one day of an evaluator's work.
type Throughput struct {
	Day     time.Time `db:"at" json:"day"`
	Done    int       `db:"done" json:"done"`
	Arrived int       `db:"arrived" json:"arrived"`
}

// Evaluating is evaluator's queue now, turnaround, and the last days days
// of throughput.
func (a *Analysis) Evaluating(evaluator int64, now time.Time, days int) (*Evaluating, error) {
	e := &Evaluating{Queue: []QueueRow{}, Throughput: []Throughput{}}
	if err := a.sel(&e.Queue, "eval-queue", evaluator, now); err != nil {
		return nil, err
	}
	var t struct {
		N      int     `db:"n"`
		Median float64 `db:"median"`
	}
	month := now.AddDate(0, 0, -30)
	if err := a.get(&t, "turnaround", evaluator, month, now); err != nil {
		return nil, err
	}
	e.Marked, e.Median = t.N, t.Median
	if err := a.get(&t, "turnaround", evaluator, month.AddDate(0, 0, -30), month); err != nil {
		return nil, err
	}
	e.PrevMarked, e.PrevMedian = t.N, t.Median
	if err := a.sel(&e.Throughput, "throughput", evaluator, utcDay(now).AddDate(0, 0, -(days-1)), days); err != nil {
		return nil, err
	}
	return e, nil
}
