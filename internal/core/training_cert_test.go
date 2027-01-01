package core_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
	"github.com/lebmatter/invigil/models"
)

// complete takes u through every slide of tr.
func complete(t *testing.T, c *core.Core, u *models.User, tr *core.Training) *core.TrainingEventResult {
	t.Helper()
	var r *core.TrainingEventResult
	for _, s := range tr.Slides {
		r = record(t, c, u, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "beat"})
		for _, q := range s.Quiz {
			r = record(t, c, u, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "answer", Quiz: q.ID, Answer: []int{2}})
		}
		switch s.Kind {
		case core.SlideYouTube:
			r = record(t, c, u, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "video"})
		case core.SlideAcknowledge:
			r = record(t, c, u, tr.ShortUUID, core.TrainingEvent{Slide: s.ID, Kind: "ack"})
		}
	}
	return r
}

func TestTrainingCertificate(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	noErr(t, c.InstallDefaultCertificateTemplate())
	redMgr := mkTeam(t, c, "red")
	red := scopeOf(t, c, redMgr)
	ann := learner(t, c, "ann@example.com")
	admin := mkUser(t, c, "root@example.com", models.RoleAdmin)
	stock, _ := core.StockCertificates()
	_, err := c.SaveCertificateTemplate(context.Background(), admin, "Fire badge", stock["Modern Landscape"], true)
	noErr(t, err)
	tr := mkTraining(t, c, red, "Fire safety", func(in *core.TrainingInput) {
		in.EnableCertificate, in.ValidForDays, in.SelfEnroll = fb(true), fi(365), fb(true)
		in.CertificateTemplate = sp("Fire badge")
	})

	r := complete(t, c, ann, tr)
	if r.Status != core.TrainingCompleted || !strings.HasPrefix(r.Certificate, "CERT-") {
		t.Fatalf("completed: %+v", r)
	}
	ct, err := c.ViewCertificate(ann, r.Certificate)
	noErr(t, err)
	if ct.TrainingID != tr.ID || ct.ExamID != "" || ct.SubmissionID != "" || ct.ExamTitle != "Fire safety" ||
		ct.ExpiryDate == nil || ct.TemplateID == nil || *ct.TemplateID != "Fire badge" || ct.TeamID == nil || *ct.TeamID != "red" {
		t.Fatalf("certificate: %+v", ct)
	}
	if !strings.Contains(string(ct.SavedParams), `"kind": "training"`) || !strings.Contains(string(ct.SavedParams), `"score": ""`) {
		t.Fatalf("values: %s", ct.SavedParams)
	}
	mails := outboxTo(t, c, "ann@example.com")
	if len(mails) != 1 || mails[0].Subject != "Your certificate for Fire safety" || !strings.Contains(mails[0].Body, "completing") {
		t.Fatalf("mail: %+v", mails)
	}
	// Staff of the team see it; the list and verification know it.
	_, err = c.ViewCertificate(redMgr, r.Certificate)
	noErr(t, err)
	list, _, err := c.QueryCertificates(boss(t, c), "Fire", core.Sort{}, 0, 10)
	noErr(t, err)
	if len(list) != 1 || list[0].ID != r.Certificate {
		t.Fatalf("list: %+v", list)
	}
	v, err := c.VerifyCertificate(ann, r.Certificate, "10.0.0.1")
	noErr(t, err)
	if !v.Found || v.ExamTitle != "Fire safety" || !v.Training {
		t.Fatalf("verify: %+v", v)
	}
	mine, err := c.MyTrainings(ann)
	noErr(t, err)
	if mine[0].Certificate == nil || *mine[0].Certificate != r.Certificate {
		t.Fatalf("my trainings: %+v", mine[0])
	}
	// The candidate's exam dashboard is not upset by it.
	_, err = c.CandidateDashboard(ann)
	noErr(t, err)

	// Reopened: the same attempt, the same certificate; no second one.
	view, err := c.OpenTraining(ann, tr.ShortUUID)
	noErr(t, err)
	if view.Certificate != r.Certificate {
		t.Fatalf("reopened: %q", view.Certificate)
	}

	// A year on it runs out; the second completion earns a new one.
	clock.Advance(366 * 24 * time.Hour)
	r2 := complete(t, c, ann, tr)
	if r2.Certificate == "" || r2.Certificate == r.Certificate {
		t.Fatalf("second certificate: %q", r2.Certificate)
	}

	// The template is used: it cannot be deleted.
	im, err := c.DeleteImpact(staff, core.KindCertificateTemplate, "Fire badge")
	noErr(t, err)
	if im.Trainings != 1 || !strings.Contains(im.Blocked, "1 training uses this template") {
		t.Fatalf("template impact: %+v", im)
	}
	// Deleting the training says what goes, and takes its certificates.
	im, err = c.DeleteImpact(red, core.KindTraining, tr.ID)
	noErr(t, err)
	if im.Participants != 1 || im.Certificates != 2 {
		t.Fatalf("training impact: %+v", im)
	}
	noErr(t, c.Delete(context.Background(), red, core.KindTraining, tr.ID))
	_, err = c.ViewCertificate(ann, r.Certificate)
	wantCode(t, err, 404)
}

func TestTrainingDueAgain(t *testing.T) {
	c := setup(t)
	noErr(t, c.InstallDefaultEmailTemplates())
	red := scopeOf(t, c, mkTeam(t, c, "red"))
	ann := learner(t, c, "ann@example.com")
	tr := mkTraining(t, c, red, "Fire safety", func(in *core.TrainingInput) { in.ValidForDays = fi(30) })
	_, err := c.AssignTraining(red, core.AssignInput{Training: tr.ID, Emails: []string{"ann@example.com"}, Due: "2026-01-20"})
	noErr(t, err)
	sendNotices(t, c)
	complete(t, c, ann, tr)

	// Past the due date, completed: no overdue notice.
	clock.Set(time.Date(2026, 1, 22, 9, 0, 0, 0, time.UTC))
	if n := sendNotices(t, c); n != 0 {
		t.Fatalf("after completing: %d", n)
	}
	// The completion runs out: one email to take it again, and the old
	// due date does not make it overdue.
	clock.Set(time.Date(2026, 2, 20, 9, 0, 0, 0, time.UTC))
	sendNotices(t, c)
	sendNotices(t, c)
	s := subjects(t, c, "ann@example.com")
	if len(s) != 2 || s[0] != "Time to take Fire safety again" {
		t.Fatalf("subjects: %v", s)
	}
	mine, err := c.MyTrainings(ann)
	noErr(t, err)
	if !mine[0].Expired || mine[0].Overdue {
		t.Fatalf("my trainings: %+v", mine[0])
	}
	view, err := c.OpenTraining(ann, tr.ShortUUID)
	noErr(t, err)
	if view.Attempt != 2 || view.DueAt != nil {
		t.Fatalf("second attempt: %+v", view)
	}
	mine, _ = c.MyTrainings(ann)
	if mine[0].Overdue {
		t.Fatalf("second attempt overdue: %+v", mine[0])
	}
	if n := sendNotices(t, c); n != 0 {
		t.Fatalf("during the second attempt: %d", n)
	}
}
