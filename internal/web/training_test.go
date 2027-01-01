package web_test

import (
	"bytes"
	"mime/multipart"
	"net/http"
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/testutil"
)

func (b *browser) ts(fn string, body any) resp { return b.post("/api/trainingstudio/"+fn, body) }

var trainingStudioCalls = []string{"get_trainings", "get_training", "save_training", "duplicate_training"}

// trainingData is a published training of a text slide with a quiz and a
// video.
func trainingData(title string) map[string]any {
	return map[string]any{"title": title, "status": "Published", "quiz_gate": "Correct", "slides": []map[string]any{
		{"kind": "Text", "title": "Why", "body": "<p>Because</p>", "min_seconds": 5, "quiz": []map[string]any{
			{"question": "Why?", "option_1": "a", "option_2": "b", "is_correct_2": true, "explanation": "b, of course"},
		}},
		{"kind": "YouTube", "youtube_url": "https://www.youtube.com/watch?v=dQw4w9WgXcQ"},
	}}
}

func TestTrainingStudio(t *testing.T) {
	s := newStudioEnv(t)

	for _, fn := range trainingStudioCalls {
		if r := s.guest.ts(fn, map[string]any{}); r.code != 401 {
			t.Errorf("guest calls trainingstudio.%s: %d", fn, r.code)
		}
		for name, b := range map[string]*browser{"candidate": s.cand, "partner": s.acme} {
			if r := b.ts(fn, map[string]any{}); r.code != 403 {
				t.Errorf("%s calls trainingstudio.%s: %d", name, fn, r.code)
			}
		}
	}

	// The page: staff only.
	if r := s.mgr.get("/studio/trainings"); r.code != 200 || !strings.Contains(r.body, "trainingStudioApp") {
		t.Fatalf("manager's page: %d", r.code)
	}
	if r := s.acme.get("/studio/trainings"); r.code != 302 {
		t.Fatalf("partner's page: %d", r.code)
	}

	tr := obj(t, must(t, s.mgr.ts("save_training", map[string]any{"data": trainingData("Security basics")})))
	name := tr["name"].(string)
	slides := tr["slides"].([]any)
	if name != "security-basics" || tr["status"] != "Published" || len(slides) != 2 {
		t.Fatalf("saved: %v", tr)
	}
	video := obj(t, slides[1])
	if video["youtube_id"] != "dQw4w9WgXcQ" {
		t.Fatalf("video: %v", video)
	}
	quiz := obj(t, slides[0])["quiz"].([]any)
	if len(quiz) != 1 || obj(t, quiz[0])["is_correct_2"] != true || obj(t, quiz[0])["id"] == "" {
		t.Fatalf("quiz: %v", quiz)
	}

	// The page sends the data as a JSON string too.
	if r := s.mgr.ts("save_training", map[string]any{"data": jsonStr(map[string]any{"name": name, "title": "Security basics 2"})}); r.code != 200 {
		t.Fatalf("string data: %d %s", r.code, r.body)
	}
	if r := s.mgr.ts("save_training", map[string]any{"data": map[string]any{"title": "x", "status": "Published"}}); r.code != 400 {
		t.Fatalf("publishing an empty training: %d", r.code)
	}

	list := obj(t, must(t, s.mgr.ts("get_trainings", nil)))["trainings"].([]any)
	if len(list) != 1 || obj(t, list[0])["title"] != "Security basics 2" {
		t.Fatalf("list: %v", list)
	}
	got := obj(t, must(t, s.mgr.ts("get_training", map[string]any{"name": name})))
	if got["title"] != "Security basics 2" || len(got["slides"].([]any)) != 2 {
		t.Fatalf("detail: %v", got)
	}
	dup := obj(t, must(t, s.mgr.ts("duplicate_training", map[string]any{"name": name})))
	if dup["status"] != "Draft" || dup["name"] == name {
		t.Fatalf("duplicate: %v", dup)
	}

	// Archive and delete through the studio's calls.
	must(t, s.mgr.st("archive", map[string]any{"kind": "training", "name": name, "archived": true}))
	// The studio lists live trainings only: the archived one leaves it.
	list = obj(t, must(t, s.mgr.ts("get_trainings", nil)))["trainings"].([]any)
	if len(list) != 1 || obj(t, list[0])["name"] == name {
		t.Fatalf("after archive: %v", list)
	}
	// The admin's table lists it, archived; it is the admin's alone.
	if r := s.mgr.ad("get_trainings", nil); r.code != 403 {
		t.Fatalf("a manager reads the admin's trainings: %d", r.code)
	}
	found := false
	for _, row := range must(t, s.adm().ad("get_trainings", nil)).([]any) {
		if m := obj(t, row); m["name"] == name {
			found = m["archived"] == true
		}
	}
	if !found {
		t.Fatal("the admin's trainings do not list the archived training")
	}
	if r := s.acme.st("delete", map[string]any{"kind": "training", "name": name}); r.code != 403 {
		t.Fatalf("partner deletes: %d", r.code)
	}
	must(t, s.mgr.st("delete", map[string]any{"kind": "training", "name": name}))
	if r := s.mgr.ts("get_training", map[string]any{"name": name}); r.code != 404 {
		t.Fatalf("deleted training: %d", r.code)
	}
}

// uploadPDF posts a PDF to the training editor's upload call.
func (b *browser) uploadPDF(data []byte) resp {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fw, _ := w.CreateFormFile("file", "deck.pdf")
	fw.Write(data)
	w.Close()
	req, _ := http.NewRequest("POST", b.e.srv.URL+"/api/trainingstudio/upload_pdf", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	req.Header.Set("X-CSRF-Token", b.csrf())
	return b.do(req)
}

func TestTrainingPDFUpload(t *testing.T) {
	s := newStudioEnv(t)
	pdf := testutil.PDF(t, 2)

	if r := s.guest.uploadPDF(pdf); r.code != 401 {
		t.Fatalf("guest: %d", r.code)
	}
	if r := s.acme.uploadPDF(pdf); r.code != 403 {
		t.Fatalf("partner: %d", r.code)
	}
	if r := s.mgr.uploadPDF(testutil.PNG); r.code != 400 {
		t.Fatalf("a PNG: %d", r.code)
	}
	m := obj(t, must(t, s.mgr.uploadPDF(pdf)))
	pages := m["pages"].([]any)
	if len(pages) != 2 || !strings.HasSuffix(m["pdf_file"].(string), ".pdf") {
		t.Fatalf("upload: %v", m)
	}
	page := pages[0].(string)

	// The page goes to the uploader as a private image, not to others or
	// through the public uploads route.
	r := s.mgr.get("/api/trainingstudio/file/" + page)
	if r.code != 200 || r.hdr.Get("Content-Type") != "image/jpeg" || !strings.Contains(r.hdr.Get("Cache-Control"), "private") ||
		!strings.Contains(r.hdr.Get("Content-Security-Policy"), "sandbox") {
		t.Fatalf("page: %d %v", r.code, r.hdr)
	}
	for name, b := range map[string]*browser{"guest": s.guest, "candidate": s.cand, "partner": s.acme} {
		if r := b.get("/api/trainingstudio/file/" + page); r.code == 200 {
			t.Errorf("%s got the page", name)
		}
	}
	if r := s.guest.get("/uploads/" + page); r.code != 404 {
		t.Fatalf("public route: %d", r.code)
	}
	if r := s.adm().get("/api/trainingstudio/file/" + page); r.code != 404 {
		t.Fatalf("an admin sees a page no training shows yet: %d", r.code)
	}

	// Once a slide shows it, whoever may change the training sees it.
	data := map[string]any{"title": "Deck", "status": "Published", "slides": []map[string]any{
		{"kind": "PDF", "pdf_file": m["pdf_file"], "pdf_pages": pages}}}
	must(t, s.mgr.ts("save_training", map[string]any{"data": data}))
	if r := s.adm().get("/api/trainingstudio/file/" + page); r.code != 200 {
		t.Fatalf("admin: %d %s", r.code, r.body)
	}
}

func (b *browser) lr(fn string, body any) resp { return b.post("/api/training/"+fn, body) }

func TestTrainingLearner(t *testing.T) {
	s := newStudioEnv(t)
	tr := obj(t, must(t, s.mgr.ts("save_training", map[string]any{"data": trainingData("Security basics")})))
	name, uuid := tr["name"].(string), tr["short_uuid"].(string)
	slides := tr["slides"].([]any)
	text := obj(t, slides[0])
	quiz := obj(t, text["quiz"].([]any)[0])

	// Not assigned: the candidate is refused, the page and the calls.
	if r := s.cand.get("/training/" + uuid); r.code != 403 {
		t.Fatalf("unassigned page: %d", r.code)
	}
	if r := s.cand.lr("open", map[string]any{"uuid": uuid}); r.code != 403 {
		t.Fatalf("unassigned open: %d", r.code)
	}
	if r := s.guest.get("/training/" + uuid); r.code != 302 {
		t.Fatalf("guest page: %d", r.code)
	}
	if r := s.guest.lr("open", map[string]any{"uuid": uuid}); r.code != 401 {
		t.Fatalf("guest open: %d", r.code)
	}

	// Assign: studio calls are staff only.
	for _, fn := range []string{"get_assignments", "assign", "unassign"} {
		if r := s.cand.ts(fn, map[string]any{"name": name}); r.code != 403 {
			t.Errorf("candidate calls trainingstudio.%s: %d", fn, r.code)
		}
	}
	res := obj(t, must(t, s.mgr.ts("assign", map[string]any{"name": name, "emails": []string{"cand@example.com", "who@example.com"}})))
	if res["assigned"] != 1.0 || len(res["unknown"].([]any)) != 1 {
		t.Fatalf("assign: %v", res)
	}
	list := must(t, s.mgr.ts("get_assignments", map[string]any{"name": name})).([]any)
	if len(list) != 1 || obj(t, list[0])["user_email"] != "cand@example.com" {
		t.Fatalf("assignments: %v", list)
	}

	// The candidate takes it: the list, the page, the calls.
	wantPage(t, "my trainings", s.cand.get("/my-trainings"), "<h1>My trainings</h1>", "Security basics", `href="/training/`+uuid+`"`, "Start")
	wantPage(t, "player", s.cand.get("/training/"+uuid), "trainingPlayer()", "Security basics", `id="trainingData"`)
	if strings.Contains(s.cand.get("/training/"+uuid).body, "b, of course") {
		t.Fatal("the page gives away the explanation")
	}
	wantPage(t, "menu", s.cand.get("/my-exams"), `<a role="menuitem" href="/my-trainings">My trainings</a>`)
	mine := must(t, s.cand.lr("my_trainings", nil)).([]any)
	if len(mine) != 1 || obj(t, mine[0])["status"] != "In progress" {
		t.Fatalf("my trainings: %v", mine)
	}

	r := obj(t, must(t, s.cand.lr("record", map[string]any{"uuid": uuid, "event": map[string]any{
		"slide": text["id"], "kind": "answer", "quiz": quiz["id"], "answer": []int{2}}})))
	got := obj(t, obj(t, r["slide"])["quiz"].([]any)[0])
	if got["correct"] != true || got["explanation"] != "b, of course" {
		t.Fatalf("answer: %v", got)
	}
	if rr := s.cand.lr("record", map[string]any{"uuid": uuid, "event": map[string]any{"slide": obj(t, slides[1])["id"], "kind": "beat"}}); rr.code != 409 {
		t.Fatalf("out of order: %d", rr.code)
	}
	if rr := s.cand.lr("record", map[string]any{"uuid": uuid, "event": map[string]any{"slide": text["id"], "kind": "dance"}}); rr.code != 400 {
		t.Fatalf("unknown event: %d", rr.code)
	}

	// The manager previews from the studio; nothing is kept.
	wantPage(t, "preview", s.mgr.get("/training/"+uuid), "trainingPlayer()")
	open := obj(t, must(t, s.mgr.lr("open", map[string]any{"uuid": uuid})))
	if open["preview"] != true {
		t.Fatalf("manager open: %v", open)
	}

	// Unassigned, the candidate keeps the training they started.
	id := obj(t, list[0])["id"]
	must(t, s.mgr.ts("unassign", map[string]any{"name": name, "id": id}))
	if rr := s.cand.lr("open", map[string]any{"uuid": uuid}); rr.code != 200 {
		t.Fatalf("started, then unassigned: %d", rr.code)
	}
}

func TestTrainingLearnerPages(t *testing.T) {
	s := newStudioEnv(t)
	pdf := obj(t, must(t, s.mgr.uploadPDF(testutil.PDF(t, 2))))
	data := trainingData("Deck")
	data["self_enroll"] = true
	data["slides"] = []map[string]any{{"kind": "PDF", "pdf_file": pdf["pdf_file"], "pdf_pages": pdf["pages"]}}
	tr := obj(t, must(t, s.mgr.ts("save_training", map[string]any{"data": data})))
	uuid, slide := tr["short_uuid"].(string), obj(t, tr["slides"].([]any)[0])["id"].(string)

	// Self enrolment: the candidate opens it, and its pages, with no
	// assignment; others' page images are refused at the studio route.
	r := s.cand.get("/training/" + uuid + "/page/" + slide + "/1")
	if r.code != 200 || r.hdr.Get("Content-Type") != "image/jpeg" || !strings.Contains(r.hdr.Get("Cache-Control"), "private") {
		t.Fatalf("page: %d %v", r.code, r.hdr)
	}
	for _, bad := range []string{"/2", "/x", "/-1"} {
		if r := s.cand.get("/training/" + uuid + "/page/" + slide + bad); r.code != 404 {
			t.Errorf("page %s: %d", bad, r.code)
		}
	}
	if r := s.guest.get("/training/" + uuid + "/page/" + slide + "/0"); r.code != 302 {
		t.Fatalf("guest page: %d", r.code)
	}
	pages := pdf["pages"].([]any)
	if r := s.cand.get("/api/trainingstudio/file/" + pages[0].(string)); r.code != 403 {
		t.Fatalf("studio file to a candidate: %d", r.code)
	}
}

func TestTrainingProgressExport(t *testing.T) {
	s := newStudioEnv(t)
	tr := obj(t, must(t, s.mgr.ts("save_training", map[string]any{"data": trainingData("Security basics")})))
	name := tr["name"].(string)
	must(t, s.mgr.ts("assign", map[string]any{"name": name, "emails": []string{"cand@example.com"}}))

	if r := s.cand.ts("get_progress", map[string]any{"name": name}); r.code != 403 {
		t.Fatalf("candidate progress: %d", r.code)
	}
	if r := s.cand.get("/api/trainingstudio/export_progress?name=" + name); r.code != 403 {
		t.Fatalf("candidate export: %d", r.code)
	}
	p := obj(t, must(t, s.mgr.ts("get_progress", map[string]any{"name": name})))
	if obj(t, p["counts"])["learners"] != 1.0 || len(p["learners"].([]any)) != 1 {
		t.Fatalf("progress: %v", p)
	}
	r := s.mgr.get("/api/trainingstudio/export_progress?name=" + name)
	if r.code != 200 || !strings.HasPrefix(r.hdr.Get("Content-Type"), "text/csv") ||
		!strings.Contains(r.hdr.Get("Content-Disposition"), `filename="training-security-basics.csv"`) ||
		!strings.HasPrefix(r.body, "Name,Email,Assigned") || !strings.Contains(r.body, "cand@example.com") {
		t.Fatalf("export: %d %v %q", r.code, r.hdr, r.body)
	}
}
