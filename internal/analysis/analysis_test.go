package analysis_test

import (
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/analysis"
	"github.com/lebmatter/invigil/internal/testutil"
)

var now = time.Date(2026, 1, 15, 10, 0, 0, 0, time.UTC)

// site is a small site written straight into the tables, so every number
// below can be counted by hand.
type site struct {
	a                  *analysis.Analysis
	proctor, evaluator int64
}

func newSite(t *testing.T) *site {
	t.Helper()
	db := testutil.NewDB(t)
	t.Cleanup(db.Close)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	n := 0
	user := func() int64 {
		t.Helper()
		n++
		var id int64
		if err := db.Get(&id, `INSERT INTO users (email) VALUES ($1) RETURNING id`, fmt.Sprintf("u%d@example.com", n)); err != nil {
			t.Fatal(err)
		}
		return id
	}
	s := &site{a: analysis.New(db.DB), proctor: user(), evaluator: user()}

	exec(`INSERT INTO partners (id) VALUES ('Acme')`)
	exec(`INSERT INTO exam_teams (id) VALUES ('Ops')`)
	// X: no one's; Y: Acme's; Z: the Ops team's. An hour each, out of 10.
	exec(`INSERT INTO exams (id, title, short_uuid, duration, total_marks, pass_percentage, partner_id, team_id) VALUES
	        ('X', 'Exam X', 'x', 60, 10, 50, NULL, NULL), ('Y', 'Exam Y', 'y', 60, 10, 60, 'Acme', NULL),
	        ('Z', 'Exam Z', 'z', 60, 10, 50, NULL, 'Ops')`)
	h := func(hours float64) time.Time { return now.Add(time.Duration(hours * float64(time.Hour))) }
	exec(`INSERT INTO schedules (id, exam_id, short_uuid, start_date_time) VALUES
	        ('sx', 'X', 'sx', $1), ('sy', 'Y', 'sy', $2), ('sz', 'Z', 'sz', $3), ('sx2', 'X', 'sx2', $4)`,
		h(-2), h(-72), h(24), h(48))

	type subm struct {
		id, sched, status, result, eval string
		started, submitted, evaluated   *time.Time
		marks                           float64
		proctor, evaluator              *int64
	}
	tp := func(hours float64) *time.Time { v := h(hours); return &v }
	p, e := &s.proctor, &s.evaluator
	for _, x := range []subm{
		// Two hours ago in sx: a pass, a fail, a termination, one still
		// sitting, one who never started and one who cancelled.
		{"s1", "sx", "Submitted", "Passed", "Finished", tp(-2), tp(-1), nil, 8, p, nil},
		{"s2", "sx", "Submitted", "Failed", "NA", tp(-2), tp(-1.5), nil, 3, p, nil},
		{"s3", "sx", "Terminated", "NA", "NA", tp(-2), nil, nil, 0, p, nil},
		{"s4", "sx", "Started", "NA", "NA", tp(-1), nil, nil, 0, nil, nil},
		{"s5", "sx", "Registered", "NA", "NA", nil, nil, nil, 0, nil, nil},
		{"s6", "sx", "Registration Cancelled", "NA", "NA", nil, nil, nil, 0, nil, nil},
		// Three days ago in sy: one paper waiting for E, one E marked a
		// day ago (full marks).
		{"y1", "sy", "Submitted", "NA", "Pending", tp(-72), tp(-71), nil, 0, nil, e},
		{"y2", "sy", "Submitted", "Passed", "Finished", tp(-72), tp(-71), tp(-24), 10, nil, e},
		// Ahead: one in sz tomorrow, two (and a cancelled one) in sx2.
		{"z1", "sz", "Registered", "NA", "NA", nil, nil, nil, 0, nil, nil},
		{"x1", "sx2", "Registered", "NA", "NA", nil, nil, nil, 0, nil, nil},
		{"x2", "sx2", "Registered", "NA", "NA", nil, nil, nil, 0, nil, nil},
		{"x3", "sx2", "Registration Cancelled", "NA", "NA", nil, nil, nil, 0, nil, nil},
	} {
		exam := map[string]string{"sx": "X", "sy": "Y", "sz": "Z", "sx2": "X"}[x.sched]
		exec(`INSERT INTO submissions (id, schedule_id, exam_id, candidate_id, short_uuid, status, result_status, evaluation_status,
		        exam_started_time, exam_submitted_time, evaluated_at, total_marks, assigned_proctor_id, assigned_evaluator_id)
		      VALUES ($1, $2, $3, $4, $1, $5, $6, $7, $8, $9, $10, $11, $12, $13)`,
			x.id, x.sched, exam, user(), x.status, x.result, x.eval, x.started, x.submitted, x.evaluated, x.marks, x.proctor, x.evaluator)
	}
	// Warnings: two tab changes for s1, a missing face for s3. A chat
	// message is not a warning.
	exec(`INSERT INTO messages (submission_id, sender, message, type_of_message, warning_type, created_at) VALUES
	        ('s1', 'System', 'tab', 'Warning', 'tabchange', $1), ('s1', 'System', 'tab', 'Warning', 'tabchange', $1),
	        ('s3', 'System', 'face', 'Critical', 'noface', $1), ('s2', 'Candidate', 'hi', 'General', 'other', $1)`, h(-1.5))
	return s
}

func period(t *testing.T, ps []analysis.Period, key string) analysis.Period {
	t.Helper()
	for _, p := range ps {
		if p.Key == key {
			return p
		}
	}
	t.Fatalf("no period %s", key)
	return analysis.Period{}
}

func same(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s:\n got %+v\nwant %+v", what, got, want)
	}
}

func TestQueriesCompile(t *testing.T) {
	s := newSite(t)
	if err := s.a.Check(); err != nil {
		t.Fatal(err)
	}
}

func TestActivity(t *testing.T) {
	s := newSite(t)
	all := analysis.Filter{}
	ps, err := s.a.Activity(all, now, analysis.Options{Exams: 5, Groups: 5})
	if err != nil {
		t.Fatal(err)
	}

	day := period(t, ps, "24h")
	if day.Candidates != 4 || day.Done != 3 || day.Passed != 1 || day.Failed != 1 || day.PassRate() != 50 {
		t.Fatalf("24h counts: %+v", day)
	}
	// The bar of 08:00 has s1-s3, that of 09:00 s4 (still sitting).
	same(t, "24h bars at 08:00 and 09:00", day.Bars[21:23], []analysis.Bar{
		{Label: "08:00", Started: 3, Passed: 1, Failed: 1, Terminated: 1},
		{Started: 1, Other: 1},
	})
	if len(day.Bars) != 24 || day.BarsMax != 3 {
		t.Fatalf("24h chart: %d bars, max %d", len(day.Bars), day.BarsMax)
	}
	same(t, "24h top exams", day.TopExams, []analysis.ExamRow{
		{ID: "X", Title: "Exam X", PassMark: 50, Candidates: 4, Passed: 1, Failed: 1, Terminated: 1, Bins: [10]int{3: 1, 8: 1}},
	})
	// Of sx (the schedule that started in the day): six signed up, one cancelled.
	same(t, "24h funnel", *day.Funnel, analysis.Funnel{Registered: 5, Started: 4, Submitted: 2, Passed: 1})
	same(t, "24h groups", day.Groups, []analysis.Group{{Kind: "", Label: "", N: 4}})

	week := period(t, ps, "7d")
	if len(week.Bars) != 7 || week.Bars[3].Started != 2 || week.Bars[3].Passed != 1 || week.Bars[3].Awaiting != 1 || week.Bars[6].Started != 4 {
		t.Fatalf("7d bars: %+v", week.Bars)
	}
	same(t, "7d top exams", week.TopExams, []analysis.ExamRow{
		{ID: "X", Title: "Exam X", PassMark: 50, Candidates: 4, Passed: 1, Failed: 1, Terminated: 1, Bins: [10]int{3: 1, 8: 1}},
		// Full marks count in the top tenth; the waiting paper has no score yet.
		{ID: "Y", Title: "Exam Y", PassMark: 60, Candidates: 2, Passed: 1, Waiting: 1, Bins: [10]int{9: 1}},
	})
	same(t, "7d groups", week.Groups, []analysis.Group{{Kind: "", Label: "", N: 4}, {Kind: "partner", Label: "Acme", N: 2}})

	// Without options, only the counts and the chart.
	ps, err = s.a.Activity(all, now, analysis.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if w := period(t, ps, "7d"); w.TopExams != nil || w.Funnel != nil || w.Groups != nil {
		t.Fatalf("no options: %+v", w)
	}

	// Cut to a partner, a team, an evaluator.
	for name, tc := range map[string]struct {
		f          analysis.Filter
		candidates int
		top        []string
	}{
		"partner":   {analysis.Filter{Partner: "Acme"}, 2, []string{"Y"}},
		"team":      {analysis.Filter{Narrow: true, Teams: []string{"Ops"}}, 0, nil},
		"no team":   {analysis.Filter{Narrow: true, Teams: []string{""}}, 6, []string{"X", "Y"}},
		"evaluator": {analysis.Filter{Assigned: s.evaluator}, 2, []string{"Y"}},
		"proctor":   {analysis.Filter{Assigned: s.proctor}, 3, []string{"X"}},
	} {
		ps, err := s.a.Activity(tc.f, now, analysis.Options{Exams: 5})
		if err != nil {
			t.Fatal(err)
		}
		w := period(t, ps, "7d")
		ids := []string(nil)
		for _, e := range w.TopExams {
			ids = append(ids, e.ID)
		}
		if w.Candidates != tc.candidates || !reflect.DeepEqual(ids, tc.top) {
			t.Fatalf("%s: %d candidates, top %v", name, w.Candidates, ids)
		}
	}
}

func TestUpcomingLoadBacklog(t *testing.T) {
	s := newSite(t)
	all := analysis.Filter{}

	days, err := s.a.Upcoming(all, now, 3)
	if err != nil {
		t.Fatal(err)
	}
	d := func(day int) time.Time { return time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC) }
	same(t, "upcoming", days, []analysis.Day{
		{Day: d(15)}, {Day: d(16), Schedules: 1, Candidates: 1}, {Day: d(17), Schedules: 1, Candidates: 2},
	})
	days, err = s.a.Upcoming(analysis.Filter{Partner: "Acme"}, now, 3)
	if err != nil {
		t.Fatal(err)
	}
	if days[1].Candidates+days[2].Candidates != 0 {
		t.Fatalf("Acme upcoming: %+v", days)
	}

	// 08:00: s1-s3; 09:00: s4 (s1 and s3 end on the hour); 10:00 three
	// days ago: y1 and y2.
	load, err := s.a.Load(all, now)
	if err != nil {
		t.Fatal(err)
	}
	if load[8] != 3 || load[9] != 1 || load[10] != 2 || load[11] != 0 {
		t.Fatalf("load: %v", load)
	}

	b, err := s.a.Backlog(all, now, 4)
	if err != nil {
		t.Fatal(err)
	}
	// y1 waits from 71 hours ago; y2 waited until a day ago.
	if b.Waiting != 1 || b.Oldest == nil || !b.Oldest.Equal(now.Add(-71*time.Hour)) {
		t.Fatalf("backlog now: %+v", b)
	}
	same(t, "backlog trend", b.Trend, []int{0, 2, 1, 1})
	b, err = s.a.Backlog(analysis.Filter{Partner: "Nobody"}, now, 4)
	if err != nil {
		t.Fatal(err)
	}
	if b.Waiting != 0 || b.Oldest != nil {
		t.Fatalf("empty backlog: %+v", b)
	}
}

func TestWarningsAndPassRates(t *testing.T) {
	s := newSite(t)
	from := now.AddDate(0, 0, -30)

	alerts, err := s.a.Alerts(analysis.Filter{}, from, now)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "alerts", alerts, []analysis.Count{{Label: "tabchange", N: 2}, {Label: "noface", N: 1}})
	noisy, err := s.a.Noisy(analysis.Filter{}, from, now, 5)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "noisy", noisy, []analysis.Session{
		{ScheduleID: "sx", ExamID: "X", Title: "Exam X", Start: now.Add(-2 * time.Hour), Candidates: 4, Terminated: 1, Alerts: 3},
	})
	// Cut to the proctor's candidates, s4 (no proctor) drops out.
	noisy, err = s.a.Noisy(analysis.Filter{Assigned: s.proctor}, from, now, 5)
	if err != nil || len(noisy) != 1 || noisy[0].Candidates != 3 {
		t.Fatalf("proctor's noisy sessions: %+v %v", noisy, err)
	}
	// Acme's exam had no warnings.
	alerts, err = s.a.Alerts(analysis.Filter{Partner: "Acme"}, from, now)
	if err != nil || len(alerts) != 0 {
		t.Fatalf("Acme's alerts: %+v %v", alerts, err)
	}
	noisy, err = s.a.Noisy(analysis.Filter{Partner: "Acme"}, from, now, 5)
	if err != nil || len(noisy) != 0 {
		t.Fatalf("Acme's noisy sessions: %+v %v", noisy, err)
	}

	// X: s1 passed, s2 failed (50%); Y: y2 passed (y1 waits).
	rates, err := s.a.PassRates(analysis.Filter{}, from, now, 1)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "pass rates", rates, []analysis.ExamRate{
		{ID: "X", Title: "Exam X", Decided: 2, Passed: 1, Rate: 50},
		{ID: "Y", Title: "Exam Y", Decided: 1, Passed: 1, Rate: 100},
	})
	if rates, err = s.a.PassRates(analysis.Filter{}, from, now, 2); err != nil || len(rates) != 1 || rates[0].ID != "X" {
		t.Fatalf("pass rates of 2 or more: %+v %v", rates, err)
	}

	p, err := s.a.OnePeriod(analysis.Filter{}, now, "24h", analysis.Options{Exams: 3})
	if err != nil || p.Key != "24h" || p.Candidates != 4 || len(p.Bars) != 24 || p.Funnel == nil || len(p.TopExams) != 1 {
		t.Fatalf("one period: %+v %v", p, err)
	}
	if _, err := s.a.OnePeriod(analysis.Filter{}, now, "1y", analysis.Options{}); err == nil {
		t.Fatal("an unknown period is counted")
	}
}

func TestExam(t *testing.T) {
	s := newSite(t)
	x := analysis.Exam{Exam: "X", Schedule: "sx"}

	st, err := s.a.Statuses(x)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "statuses", *st, analysis.Statuses{Registered: 5, NotStarted: 1, Sitting: 1, Submitted: 2, Terminated: 1, Passed: 1, Failed: 1})
	if st.Started() != 4 {
		t.Fatalf("started: %d", st.Started())
	}
	// Every schedule of X adds sx2's two registrations.
	if st, err = s.a.Statuses(analysis.Exam{Exam: "X"}); err != nil || st.Registered != 7 || st.NotStarted != 3 {
		t.Fatalf("statuses of X: %+v %v", st, err)
	}

	at, err := s.a.Attempts(x, 100)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, a := range at {
		ids = append(ids, a.ID)
	}
	// Submitted papers first, best first; the cancelled s6 is left out.
	if len(ids) != 5 || ids[0] != "s1" || ids[1] != "s2" {
		t.Fatalf("attempts: %v", ids)
	}
	if !at[0].Marked() || at[0].Seconds() != 3600 || at[2].Seconds() != 0 {
		t.Fatalf("s1: marked %v, %v seconds", at[0].Marked(), at[0].Seconds())
	}
	if at, err = s.a.Attempts(x, 1); err != nil || len(at) != 1 {
		t.Fatalf("one attempt: %v %v", at, err)
	}

	// The warnings were 30 minutes after sx started.
	start := now.Add(-2 * time.Hour)
	b, err := s.a.WarningTimes(x, "", start, 5*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "warning times", b, []analysis.Bucket{{At: 6, Type: "noface", N: 1}, {At: 6, Type: "tabchange", N: 2}})
	if b, err = s.a.WarningTimes(x, "s3", start, time.Minute); err != nil || len(b) != 1 || b[0].At != 30 || b[0].N != 1 {
		t.Fatalf("s3's warning times: %+v %v", b, err)
	}

	pr, err := s.a.Proctors(x)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "proctors", pr, []analysis.Person{{Name: "u1@example.com", Candidates: 3, Terminated: 1, Warnings: 0}, {Name: "", Candidates: 1}})
	ev, err := s.a.Evaluators(analysis.Exam{Exam: "Y"})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "evaluators", ev, []analysis.Person{{Name: "u2@example.com", Marked: 1, Pending: 1}})

	m, err := s.a.Messages("s1")
	if err != nil {
		t.Fatal(err)
	}
	same(t, "s1's messages", m, []analysis.Count{{Label: "Warning", N: 2}})
	if m, err = s.a.Messages("s2"); err != nil || len(m) != 1 || m[0].Label != "Candidate" {
		t.Fatalf("s2's messages: %+v %v", m, err)
	}
	if ans, err := s.a.Answers("s1"); err != nil || len(ans) != 0 {
		t.Fatalf("answers: %+v %v", ans, err)
	}
}

func TestAnswerOutcome(t *testing.T) {
	for _, c := range []struct {
		a    analysis.AttemptAnswer
		want string
	}{
		{analysis.AttemptAnswer{Answered: true, Correct: true, Evaluation: "Auto"}, "right"},
		{analysis.AttemptAnswer{Answered: true, Evaluation: "Auto"}, "wrong"},
		{analysis.AttemptAnswer{Evaluation: "Not Attempted"}, "skipped"},
		{analysis.AttemptAnswer{Evaluation: "Auto"}, "skipped"},
		{analysis.AttemptAnswer{Answered: true, Evaluation: "Pending"}, "pending"},
		{analysis.AttemptAnswer{Answered: true, Evaluation: "Done", Mark: 2}, "right"},
		{analysis.AttemptAnswer{Answered: true, Evaluation: "Done"}, "wrong"},
	} {
		if got := c.a.Outcome(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.a, got, c.want)
		}
	}
}

func TestEvaluating(t *testing.T) {
	s := newSite(t)

	e, err := s.a.Evaluating(s.evaluator, now, 4)
	if err != nil {
		t.Fatal(err)
	}
	same(t, "queue", e.Queue, []analysis.QueueRow{{ExamID: "Y", Title: "Exam Y", Mid: 1}})
	// y2: submitted 71 hours ago, marked a day ago.
	if e.Marked != 1 || e.Median != (47*time.Hour).Seconds() || e.PrevMarked != 0 || e.PrevMedian != 0 {
		t.Fatalf("turnaround: %+v", e)
	}
	got := []string{}
	for _, d := range e.Throughput {
		got = append(got, fmt.Sprintf("%s %d/%d", d.Day.UTC().Format("2 Jan"), d.Done, d.Arrived))
	}
	same(t, "throughput", got, []string{"12 Jan 0/2", "13 Jan 0/0", "14 Jan 1/0", "15 Jan 0/0"})
}
