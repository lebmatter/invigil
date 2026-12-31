package web_test

import (
	"strings"
	"testing"

	"github.com/lebmatter/invigil/internal/testutil"
)

// The settings that used to be reachable only in the old desk are part
// of the studio now.
func TestStudioDeskGapsClosed(t *testing.T) {
	s := newStudioEnv(t)
	seed(t, s.mgr, "Networking", 3)
	s.user("p1@example.com", "")

	page := s.mgr.get("/studio/exams").body
	for _, want := range []string{
		"/static/js/exam-studio-extra.js",
		`examModalTab === 'results'`, `x-model="examForm.show_result"`, `x-model="examForm.show_result_after_date"`,
		`x-model="examForm.leaderboard"`, `x-model.number="examForm.leaderboard_rows"`,
		`x-model.number="examForm.evaluation_ends_in_days"`, `x-model="examForm.disable_copy_paste"`,
		`uploadExamImage($event)`, `openImport('exam')`, `id="examImportModal"`, `id="questionImportModal"`, `id="batchImportModal"`, `/api/studio/export_exam?name=`,
		`scheduleExaminers`, `searchExaminers()`, `toggleScheduleBatch(b.name)`, `x-model="scheduleAutoAssign"`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("studio page is missing %q", want)
		}
	}
	extra := s.mgr.get("/static/js/exam-studio-extra.js")
	if extra.code != 200 || !strings.Contains(extra.body, "studio.set_schedule_examiners") || !strings.Contains(extra.body, "onImportDone") {
		t.Fatalf("extra script: %d", extra.code)
	}

	// The exam form's new fields, as the page sends them.
	img := obj(t, must(t, s.mgr.upload("file", "cover.png", testutil.PNG, s.mgr.csrf())))["file_url"].(string)
	payload := map[string]any{
		"title": "Finals", "duration": 60, "description": "<p>d</p>",
		"instructions":     `<p>Stay <b>calm</b></p><script>alert(1)</script><img src=x onerror=alert(2)>`,
		"select_questions": []map[string]any{{"question_category": "Networking", "no_of_questions": 2, "mark_per_question": 1}},
		"image":            img, "show_result": "After Specific Date", "show_result_after_date": "2026-03-01T09:30",
		"evaluation_ends_in_days": 5, "exam_mode": "Training", "disable_copy_paste": false, "leaderboard": "Schedule Level", "leaderboard_rows": 25,
	}
	saved := obj(t, must(t, s.mgr.st("save_exam", map[string]any{"data": jsonStr(payload)})))
	d := obj(t, must(t, s.mgr.st("get_exam_detail", map[string]any{"name": saved["name"]})))
	if d["image"] != img || d["show_result"] != "After Specific Date" || d["show_result_after_date"] != "2026-03-01 09:30:00" ||
		d["evaluation_ends_in_days"].(float64) != 5 || d["disable_copy_paste"] != false ||
		d["leaderboard"] != "Schedule Level" || d["leaderboard_rows"].(float64) != 25 {
		t.Fatalf("new exam fields did not round-trip: %v", d)
	}
	// Instructions are rich text typed into the page: stored sanitised.
	ins := d["instructions"].(string)
	if !strings.Contains(ins, "<b>calm</b>") || strings.Contains(ins, "script") || strings.Contains(ins, "onerror") {
		t.Fatalf("instructions not sanitised: %q", ins)
	}

	// Switching the policy clears the date, as the page sends "" for it.
	up := obj(t, must(t, s.mgr.st("save_exam", map[string]any{"data": map[string]any{
		"name": saved["name"], "show_result": "After Exam Submission", "show_result_after_date": ""}})))
	if up["show_result_after_date"] != nil {
		t.Fatalf("result date kept: %v", up["show_result_after_date"])
	}
	if r := s.mgr.st("save_exam", map[string]any{"data": map[string]any{"name": saved["name"], "show_result": "After Specific Date", "show_result_after_date": ""}}); r.code != 400 {
		t.Fatalf("date policy without a date: %d", r.code)
	}

	// Schedule staffing: saved right after the schedule, as the page does.
	sched := s.mkSchedule("Sitting", saved["name"].(string), 3)
	must(t, s.mgr.st("create_batch", map[string]any{"batch_name": "Cohort"}))
	must(t, s.mgr.st("set_schedule_examiners", map[string]any{"schedule": sched,
		"examiners": []map[string]any{{"examiner": "p1@example.com", "full_name": "Test User", "can_proctor": true, "can_evaluate": false}}}))
	must(t, s.mgr.st("set_schedule_batches", map[string]any{"schedule": sched, "batches": []string{"Cohort"}}))
	must(t, s.mgr.st("save_schedule", map[string]any{"data": map[string]any{"name": sched, "auto_assign_batch_users": true}}))

	list := arr(t, must(t, s.mgr.st("get_exam_schedules", map[string]any{"exam": saved["name"]})))
	if list[0].(map[string]any)["auto_assign_batch_users"] != true {
		t.Fatalf("auto-assign flag not returned: %v", list[0])
	}
	// A user created into the batch afterwards is registered automatically.
	must(t, s.mgr.st("create_users_and_add_to_batch", map[string]any{"batch_name": "Cohort",
		"users_data": []map[string]string{{"email": "late@example.com", "first_name": "Late"}}}))
	cands := arr(t, must(t, s.mgr.st("get_schedule_candidates", map[string]any{"schedule": sched})))
	if len(cands) != 1 || cands[0].(map[string]any)["candidate"] != "late@example.com" || cands[0].(map[string]any)["assigned_proctor"] != "p1@example.com" {
		t.Fatalf("auto-registered candidate: %v", cands)
	}
}
