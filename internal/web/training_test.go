package web_test

import (
	"strings"
	"testing"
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
	list = obj(t, must(t, s.mgr.ts("get_trainings", nil)))["trainings"].([]any)
	archived := 0
	for _, row := range list {
		if obj(t, row)["archived"] == true {
			archived++
		}
	}
	if len(list) != 2 || archived != 1 {
		t.Fatalf("after archive: %v", list)
	}
	if r := s.acme.st("delete", map[string]any{"kind": "training", "name": name}); r.code != 403 {
		t.Fatalf("partner deletes: %d", r.code)
	}
	must(t, s.mgr.st("delete", map[string]any{"kind": "training", "name": name}))
	if r := s.mgr.ts("get_training", map[string]any{"name": name}); r.code != 404 {
		t.Fatalf("deleted training: %d", r.code)
	}
}
