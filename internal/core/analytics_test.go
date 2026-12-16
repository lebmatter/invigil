package core_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// analysed is an exam with two schedules: three papers in the first (2, 1
// and 0 right of two) and one perfect paper in the second.
func newAnalysed(t *testing.T) (*core.Core, *models.Exam, *models.Schedule, *models.Schedule) {
	t.Helper()
	c := setup(t)
	e, s1, s2 := board(t, c, core.LeaderboardNone, 10)
	answerAll(t, c, s1.ID, "top@example.com", 2)
	mid, midID := enrol(t, c, s1.ID, "mid@example.com")
	_, err := c.StartExam(mid, midID)
	noErr(t, err)
	// Two tab changes and a lost face before answering.
	for _, w := range []string{models.WarnTabChange, models.WarnTabChange, models.WarnNoFace} {
		noErr(t, c.PostMessage(mid, midID, "warning", models.MsgWarning, w))
	}
	q, err := c.PaperQuestion(mid, midID, 1)
	noErr(t, err)
	_, err = c.SubmitAnswer(mid, midID, q.Name, 1, "1", false)
	noErr(t, err)
	clock.Advance(3 * time.Minute)
	_, err = c.EndExam(mid, midID)
	noErr(t, err)
	answerAll(t, c, s1.ID, "low@example.com", 0)
	answerAll(t, c, s2.ID, "other@example.com", 2)
	return c, e, s1, s2
}

func TestAnalyticsSummaryAndComparison(t *testing.T) {
	c, e, s1, s2 := newAnalysed(t)

	meta, err := c.AnalyticsMeta(staff, e.ID)
	noErr(t, err)
	if meta.Title != "Ranked" || meta.TotalMarks != 2 || meta.PassPercentage != 50 {
		t.Fatalf("meta: %+v", meta)
	}
	scheds, err := c.AnalyticsSchedules(staff, e.ID)
	noErr(t, err)
	if len(scheds) != 2 || scheds[0].Status == "" {
		t.Fatalf("schedules: %+v", scheds)
	}

	s, err := c.AnalyticsSummary(staff, e.ID, "")
	noErr(t, err)
	if s.TotalSubmissions != 4 || s.Passed != 3 || s.Failed != 1 || s.PassRate != 75 || s.AvgScore != 1.25 ||
		s.MaxScore != 2 || s.MinScore != 0 || s.AvgCompletionTime <= 0 {
		t.Fatalf("summary: %+v", s)
	}
	// 0% in the first band, 50% in the third, 100% in the last.
	if s.ScoreDistribution != [5]int{1, 0, 1, 0, 2} {
		t.Fatalf("distribution: %v", s.ScoreDistribution)
	}
	s, err = c.AnalyticsSummary(staff, e.ID, s2.ID)
	noErr(t, err)
	if s.TotalSubmissions != 1 || s.PassRate != 100 {
		t.Fatalf("one schedule: %+v", s)
	}
	// A schedule of another exam matches nothing.
	s, err = c.AnalyticsSummary(staff, e.ID, "nope")
	noErr(t, err)
	if s.TotalSubmissions != 0 || s.PassRate != 0 || s.AvgScore != 0 {
		t.Fatalf("unknown schedule: %+v", s)
	}

	cmp, err := c.AnalyticsScheduleComparison(staff, e.ID)
	noErr(t, err)
	if len(cmp) != 2 {
		t.Fatalf("comparison: %+v", cmp)
	}
	by := map[string]core.ScheduleComparison{}
	for _, r := range cmp {
		by[r.ScheduleName] = r
	}
	if by[s1.ID].CandidateCount != 3 || by[s1.ID].Passed != 2 || by[s1.ID].PassRate != 66.7 || by[s1.ID].AvgScore != 1 ||
		by[s2.ID].CandidateCount != 1 || by[s2.ID].PassRate != 100 {
		t.Fatalf("comparison: %+v", cmp)
	}
}

func TestAnalyticsQuestions(t *testing.T) {
	c, e, _, s2 := newAnalysed(t)

	qs, err := c.AnalyticsQuestions(staff, e.ID, "")
	noErr(t, err)
	if len(qs) != 2 {
		t.Fatalf("questions: %+v", qs)
	}
	attempts, right, dsum := 0, 0, 0.0
	for _, q := range qs {
		if q.Category != "Cat for Ranked" || q.QuestionType != models.TypeChoices || q.MaxMark != 1 || q.Question == "" ||
			q.SuccessRate == nil || q.DIndex == nil {
			t.Fatalf("question: %+v", q)
		}
		attempts += q.TotalAttempts
		right += q.CorrectCount
		dsum += *q.DIndex
	}
	// Of four papers the top two got everything right. In the bottom two,
	// the question mid answered was right once in two attempts (0.5) and
	// the other was attempted only by the paper that got it wrong (1).
	if dsum != 1.5 {
		t.Errorf("discrimination indexes sum to %v", dsum)
	}
	// Four papers answered both questions except mid, who answered one; five answers were right.
	if attempts != 7 || right != 5 {
		t.Fatalf("attempts %d, right %d", attempts, right)
	}

	qs, err = c.AnalyticsQuestions(staff, e.ID, s2.ID)
	noErr(t, err)
	for _, q := range qs {
		if q.TotalAttempts != 1 || *q.SuccessRate != 100 {
			t.Fatalf("one schedule: %+v", q)
		}
	}
}

func TestAnalyticsIncidents(t *testing.T) {
	c, e, s1, s2 := newAnalysed(t)

	st, err := c.AnalyticsIncidents(staff, e.ID, "")
	noErr(t, err)
	if st.Summary.TotalIncidents != 3 || st.Summary.CandidatesAffected != 1 || st.Summary.MostCommon != models.WarnTabChange ||
		st.Summary.ByType[models.WarnTabChange] != 2 || st.Summary.ByType[models.WarnNoFace] != 1 || len(st.Summary.ByType) != 8 {
		t.Fatalf("summary: %+v", st.Summary)
	}
	ic := st.Candidates[0]
	if ic.Candidate != "mid@example.com" || ic.Total != 3 || ic.Counts[models.WarnTabChange] != 2 ||
		(ic.Schedule != s1.Badge && ic.Schedule != s1.ID) || ic.WarningCount != 3 {
		t.Fatalf("candidate: %+v", ic)
	}
	// The page reads the counts as plain fields.
	raw, err := json.Marshal(ic)
	noErr(t, err)
	var flat map[string]any
	noErr(t, json.Unmarshal(raw, &flat))
	if flat["tabchange"] != float64(2) || flat["noface"] != float64(1) || flat["fullscreenexit"] != float64(0) || flat["total"] != float64(3) {
		t.Fatalf("json: %s", raw)
	}

	st, err = c.AnalyticsIncidents(staff, e.ID, s2.ID)
	noErr(t, err)
	if st.Summary.TotalIncidents != 0 || len(st.Candidates) != 0 || st.Summary.MostCommon != "" {
		t.Fatalf("quiet schedule: %+v", st)
	}

	rows, err := c.ExportIncidents(staff, e.ID, "")
	noErr(t, err)
	if len(rows) != 2 || len(rows[0]) != 14 || rows[0][5] != "Tab Changes" || rows[1][1] != "mid@example.com" ||
		rows[1][5] != "2" || rows[1][13] != "3" {
		t.Fatalf("export: %v", rows)
	}
}

func TestAnalyticsIsScoped(t *testing.T) {
	c, e, _, _ := newAnalysed(t)
	acme := mkPartner(t, c, "Acme")

	_, err := c.AnalyticsMeta(acme, e.ID)
	wantCode(t, err, 403)
	_, err = c.AnalyticsSchedules(acme, e.ID)
	wantCode(t, err, 403)
	_, err = c.AnalyticsSummary(acme, e.ID, "")
	wantCode(t, err, 403)
	_, err = c.AnalyticsQuestions(acme, e.ID, "")
	wantCode(t, err, 403)
	_, err = c.AnalyticsIncidents(acme, e.ID, "")
	wantCode(t, err, 403)
	_, err = c.ExportIncidents(acme, e.ID, "")
	wantCode(t, err, 403)
	_, err = c.AnalyticsScheduleComparison(acme, e.ID)
	wantCode(t, err, 403)
	_, err = c.AnalyticsMeta(staff, "nope")
	wantCode(t, err, 404)
}
