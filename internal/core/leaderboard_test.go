package core_test

import (
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// answerAll sits the paper and answers n of its two questions correctly.
func answerAll(t *testing.T, c *core.Core, schedule, email string, right int) (*models.User, string) {
	t.Helper()
	u, id := enrol(t, c, schedule, email)
	_, err := c.StartExam(u, id)
	noErr(t, err)
	for seq := 1; seq <= 2; seq++ {
		q, err := c.PaperQuestion(u, id, seq)
		noErr(t, err)
		answer := "2"
		if seq <= right {
			answer = "1"
		}
		_, err = c.SubmitAnswer(u, id, q.Name, seq, answer, false)
		noErr(t, err)
	}
	clock.Advance(time.Minute)
	_, err = c.EndExam(u, id)
	noErr(t, err)
	return u, id
}

func board(t *testing.T, c *core.Core, level string, rows int) (*models.Exam, *models.Schedule, *models.Schedule) {
	t.Helper()
	e := paper(t, c, "Ranked", func(in *core.ExamInput) {
		in.Leaderboard, in.LeaderboardRows = sp(level), fi(rows)
		in.ShowResult = sp(models.ShowAfterSubmission)
	})
	s1 := mkSchedule(t, c, "morning", e.ID, 1)
	s2 := mkSchedule(t, c, "evening", e.ID, 1)
	clock.Advance(61 * time.Minute)
	return e, s1, s2
}

func TestLeaderboardRanking(t *testing.T) {
	c := setup(t)
	_, s1, s2 := board(t, c, core.LeaderboardExam, 10)
	top, topID := answerAll(t, c, s1.ID, "top@example.com", 2)
	mid, midID := answerAll(t, c, s1.ID, "mid@example.com", 1)
	_, _ = answerAll(t, c, s1.ID, "low@example.com", 0)
	_, _ = answerAll(t, c, s2.ID, "other@example.com", 2)

	lb, err := c.Leaderboard(mid, midID)
	noErr(t, err)
	if lb.Unavailable != "" || len(lb.Rows) != 3 || lb.MyRank != 3 || lb.TotalMarks != 1 || lb.Percentage != 50 ||
		lb.ResultStatus != models.ResultPassed || lb.ExamTotalMarks != 2 {
		t.Fatalf("mid: %+v", lb)
	}
	// Best first; of two equal scores the earlier paper leads; failed papers are not ranked.
	if lb.Rows[0].CandidateName != top.FullName || lb.Rows[0].Rank != 1 || lb.Rows[0].Percentage != 100 || lb.Rows[0].Me ||
		lb.Rows[0].Pill() != "status-passed" || lb.Rows[0].Time != "1m 0s" || !lb.Rows[2].Me || lb.Rows[2].Pill() != "status-failed" {
		t.Fatalf("rows: %+v", lb.Rows)
	}
	// The numbers cover every submitted paper, including the failed one.
	if lb.Stats.Participants != 4 || lb.Stats.Highest != 100 || lb.Stats.PassRate != 75 || lb.Stats.Average != 62.5 {
		t.Fatalf("stats: %+v", lb.Stats)
	}

	lb, err = c.Leaderboard(top, topID)
	noErr(t, err)
	if lb.MyRank != 1 || !lb.Rows[0].Me {
		t.Fatalf("top: %+v", lb)
	}

	// My exams shows the same place, with the marks.
	for _, x := range []struct {
		u    *models.User
		rank int
	}{{top, 1}, {mid, 3}} {
		d, err := c.CandidateDashboard(x.u)
		noErr(t, err)
		if len(d.Past) != 1 || d.Past[0].Rank != x.rank || d.Past[0].OutOf != 2 {
			t.Fatalf("%s's history: %+v", x.u.Email, d.Past)
		}
	}

	// Only one's own submission opens it; staff may look at any.
	_, err = c.Leaderboard(mid, topID)
	wantCode(t, err, 403)
	_, err = c.Leaderboard(nil, topID)
	wantCode(t, err, 403)
	_, err = c.Leaderboard(boss(t, c), topID)
	noErr(t, err)
	_, err = c.Leaderboard(top, "nope")
	wantCode(t, err, 404)
}

func TestLeaderboardScopeAndLimits(t *testing.T) {
	c := setup(t)
	_, s1, s2 := board(t, c, core.LeaderboardSchedule, 1)
	a, aID := answerAll(t, c, s1.ID, "a@example.com", 1)
	_, _ = answerAll(t, c, s1.ID, "b@example.com", 2)
	z, zID := answerAll(t, c, s2.ID, "z@example.com", 1)

	// One row only, and a is not on it.
	lb, err := c.Leaderboard(a, aID)
	noErr(t, err)
	if len(lb.Rows) != 1 || lb.Rows[0].Me || lb.MyRank != 0 || lb.Stats.Participants != 2 {
		t.Fatalf("schedule level: %+v", lb)
	}
	// The other schedule has its own board.
	lb, err = c.Leaderboard(z, zID)
	noErr(t, err)
	if len(lb.Rows) != 1 || !lb.Rows[0].Me || lb.MyRank != 1 || lb.Stats.Participants != 1 {
		t.Fatalf("other schedule: %+v", lb)
	}
}

func TestLeaderboardUnavailable(t *testing.T) {
	c := setup(t)
	// No leaderboard on the exam.
	plain := paper(t, c, "Plain", func(in *core.ExamInput) { in.ShowResult = sp(models.ShowAfterSubmission) })
	s := mkSchedule(t, c, "plain", plain.ID, 1)
	// A leaderboard, but scores are held back until the schedule is over.
	held := paper(t, c, "Held", func(in *core.ExamInput) { in.Leaderboard = sp(core.LeaderboardExam) })
	hs := mkSchedule(t, c, "held", held.ID, 1)
	clock.Advance(61 * time.Minute)
	u, id := answerAll(t, c, s.ID, "plain@example.com", 2)
	h, hid := answerAll(t, c, hs.ID, "held@example.com", 2)

	lb, err := c.Leaderboard(u, id)
	noErr(t, err)
	if lb.Unavailable == "" || len(lb.Rows) != 0 || lb.TotalMarks != 0 {
		t.Fatalf("no leaderboard: %+v", lb)
	}
	lb, err = c.Leaderboard(h, hid)
	noErr(t, err)
	if lb.Unavailable == "" || len(lb.Rows) != 0 || lb.TotalMarks != 0 || lb.Stats.Participants != 0 {
		t.Fatalf("held back: %+v", lb)
	}
	clock.Advance(2 * time.Hour)
	lb, err = c.Leaderboard(h, hid)
	noErr(t, err)
	if lb.Unavailable != "" || len(lb.Rows) != 1 || lb.MyRank != 1 {
		t.Fatalf("after the schedule: %+v", lb)
	}
}
