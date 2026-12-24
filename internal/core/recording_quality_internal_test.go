package core

import (
	"os"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

// The exam page (static/js/recordingQuality.js) and the server
// (RecordingLevels, recordingQualityReasons) must agree on the recording's
// levels and on the reasons the page may give: the server writes the
// proctor's note from the level number the page sends, and turns away a
// reason it does not know. This reads the page's script and compares.
func TestRecordingQualityMatchesThePage(t *testing.T) {
	src, err := os.ReadFile("../../static/js/recordingQuality.js")
	if err != nil {
		t.Fatal(err)
	}

	// var LEVELS = [ { name: "normal", width: 480, fps: 10, ... }, ... ];
	block := regexp.MustCompile(`(?s)var LEVELS = \[(.*?)\];`).FindSubmatch(src)
	if block == nil {
		t.Fatal("no LEVELS in recordingQuality.js")
	}
	level := regexp.MustCompile(`\{\s*name:\s*"\w+",\s*width:\s*(\d+),\s*fps:\s*(\d+),`)
	var page []struct{ Width, FPS int }
	for _, m := range level.FindAllSubmatch(block[1], -1) {
		w, _ := strconv.Atoi(string(m[1]))
		f, _ := strconv.Atoi(string(m[2]))
		page = append(page, struct{ Width, FPS int }{w, f})
	}
	if len(page) == 0 {
		t.Fatal("no levels read from LEVELS; has its shape changed?")
	}
	if !slices.Equal(page, RecordingLevels) {
		t.Fatalf("levels: page %v, server %v", page, RecordingLevels)
	}

	// Every reason the page gives: reasons.push("cpu"), and ["small"] for
	// the starting level.
	reason := regexp.MustCompile(`reasons\.push\("(\w+)"\)|\["(\w+)"\]`)
	var given []string
	for _, m := range reason.FindAllSubmatch(src, -1) {
		r := string(m[1]) + string(m[2])
		if !slices.Contains(given, r) {
			given = append(given, r)
		}
	}
	if len(given) == 0 {
		t.Fatal("no reasons read from recordingQuality.js; has its shape changed?")
	}
	for _, r := range given {
		if _, ok := recordingQualityReasons[r]; !ok {
			t.Errorf("the page gives reason %q, which the server turns away", r)
		}
	}
	for r := range recordingQualityReasons {
		if !slices.Contains(given, r) {
			t.Errorf("the server knows reason %q, which the page never gives", r)
		}
	}
}
