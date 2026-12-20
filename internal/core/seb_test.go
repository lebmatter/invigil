package core_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/core"
)

func TestSEBHash(t *testing.T) {
	// SHA-256 of the URL, without its fragment, then the Config Key.
	if core.SEBHash("https://x.test/exam#top", "k") != core.SEBHash("https://x.test/exam", "k") {
		t.Fatal("the fragment is not part of the hash")
	}
	if core.SEBHash("https://x.test/exam", "k") == core.SEBHash("https://x.test/exam?a=1", "k") {
		t.Fatal("the query is part of the hash")
	}
	l := &core.SEBLaunch{ConfigKey: "k"}
	h := core.SEBHash("https://x.test/exam", "k")
	if !l.SEBHashOK("https://x.test/exam", strings.ToUpper(h)) || l.SEBHashOK("https://x.test/exam", h[1:]) ||
		l.SEBHashOK("https://x.test/other", h) {
		t.Fatal("SEBHashOK")
	}
}

func TestSEBLaunch(t *testing.T) {
	c := setup(t)
	plain := paper(t, c, "Plain", nil)
	e := paper(t, c, "Locked", func(in *core.ExamInput) {
		in.RequireSEB, in.EnableVideoProctoring = fb(true), fb(true)
	})
	s := mkSchedule(t, c, "seb", e.ID, 1)
	ps := mkSchedule(t, c, "plain", plain.ID, 1)
	u, id := enrol(t, c, s.ID, "a@example.com")
	other, _ := enrol(t, c, s.ID, "b@example.com")
	_, err := c.AddCandidates(staff, ps.ID, []string{"a@example.com"}, "")
	noErr(t, err)
	list, err := c.ScheduleCandidates(staff, ps.ID)
	noErr(t, err)
	plainID := list[0].ID

	// Only the candidate, and only for an SEB exam.
	_, err = c.NewSEBLaunch(other, id)
	wantCode(t, err, 403)
	_, err = c.NewSEBLaunch(u, plainID)
	wantMsg(t, err, 400, "does not use Safe Exam Browser")

	req, err := c.SubmissionRequiresSEB(u, id)
	noErr(t, err)
	if !req {
		t.Fatal("the candidate must sit an SEB exam in SEB")
	}
	if req, _ := c.SubmissionRequiresSEB(u, plainID); req {
		t.Fatal("a plain exam needs no SEB")
	}
	if req, _ := c.SubmissionRequiresSEB(other, id); req {
		t.Fatal("only the submission's candidate is held to SEB")
	}

	token, err := c.NewSEBLaunch(u, id)
	noErr(t, err)
	if _, err := url.PathUnescape(token); err != nil || strings.ContainsAny(token, "/?#") {
		t.Fatalf("token not path-safe: %q", token)
	}
	plist, err := c.SEBConfig(token)
	noErr(t, err)
	for _, part := range []string{"http://invigil.test/seb/" + token + "/start", "<key>allowVideoCapture</key>\n\t<true/>"} {
		if !strings.Contains(string(plist), part) {
			t.Fatalf("config lacks %q:\n%s", part, plist)
		}
	}
	_, err = c.SEBConfig("nope")
	wantCode(t, err, 410)

	// Used once; then neither the config nor the start works.
	l, err := c.UseSEBLaunch(token)
	noErr(t, err)
	if l.UserID != u.ID || l.SubmissionID != id || len(l.ConfigKey) != 64 {
		t.Fatalf("launch %+v", l)
	}
	_, err = c.UseSEBLaunch(token)
	wantCode(t, err, 410)
	_, err = c.SEBConfig(token)
	wantCode(t, err, 410)

	// The session finds it again by hash, for its own user only.
	got, err := c.SEBLaunchByHash(u, core.HashToken(token))
	noErr(t, err)
	if got.ConfigKey != l.ConfigKey {
		t.Fatal("launch by hash")
	}
	_, err = c.SEBLaunchByHash(other, core.HashToken(token))
	wantCode(t, err, 404)

	// A link not opened in time is dead.
	late, err := c.NewSEBLaunch(u, id)
	noErr(t, err)
	_, err = c.SEBLaunchByHash(u, core.HashToken(late))
	wantCode(t, err, 404) // not used yet
	clock.Advance(core.SEBLaunchTTL + time.Second)
	_, err = c.UseSEBLaunch(late)
	wantCode(t, err, 410)
	_, err = c.SEBConfig(late)
	wantCode(t, err, 410)

	// Pruned a day after expiry.
	clock.Advance(25 * time.Hour)
	noErr(t, c.PruneSEBLaunches())
	_, err = c.SEBLaunchByHash(u, core.HashToken(token))
	wantCode(t, err, 404)
}
