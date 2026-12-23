package web_test

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/internal/media"
)

// Admin > Settings > Storage chooses where recordings are kept: the
// filesystem (the config file's directory), Garage, S3, R2 or nowhere.
// Each choice is checked before it is saved and takes effect at once.
func TestStorageProviderSettings(t *testing.T) {
	e := newAdminEnv(t)
	save := func(st map[string]any) resp {
		t.Helper()
		return e.admin.ad("save_settings", map[string]any{"allowed_email_domains": "", "storage": st})
	}
	settings := func() map[string]any {
		t.Helper()
		return obj(t, must(t, e.admin.ad("get_settings", map[string]any{})))
	}

	// With nothing saved, the config file's choice: the filesystem, in
	// its directory, which the page shows but cannot change.
	r := settings()
	st := obj(t, obj(t, r["settings"])["storage"])
	if st["provider"] != "filesystem" || r["storage_path"] != e.storageDir || obj(t, r["configured"])["storage"] != true {
		t.Fatalf("defaults: %v %v", st, r["storage_path"])
	}

	// The filesystem: the directory is made and written to.
	must(t, save(map[string]any{"provider": "filesystem", "max_size": "10GiB", "path": "/etc"}))
	if c := obj(t, must(t, e.admin.ad("test_storage", map[string]any{}))); c["ok"] != true {
		t.Fatalf("storage check on the filesystem: %v", c)
	}
	if _, err := os.Stat(e.storageDir); err != nil {
		t.Fatalf("the recordings directory was not made: %v", err)
	}
	// A path sent from the page is ignored: the directory is the config's.
	if _, err := os.Stat(filepath.Join("/etc", ".put-")); err == nil {
		t.Fatal("wrote to /etc")
	}
	if rep := obj(t, must(t, e.admin.ad("get_storage_report", map[string]any{}))); rep["provider"] != "filesystem" {
		t.Fatalf("report: %v", rep)
	}

	// R2: an https endpoint and keys; the region is R2's own.
	r2 := map[string]any{"provider": "r2", "endpoint": "https://0123abcd.r2.cloudflarestorage.com", "bucket": "invigil-rec",
		"access_key": "r2-access", "secret_key": "r2-secret-value", "max_size": "1TiB"}
	r = obj(t, must(t, save(r2)))
	st = obj(t, obj(t, r["settings"])["storage"])
	if st["provider"] != "r2" || st["region"] != "auto" || st["max_size"] != "1TiB" || obj(t, r["configured"])["storage"] != true {
		t.Fatalf("r2 saved as %v", st)
	}
	if body := e.admin.ad("get_settings", map[string]any{}).body; strings.Contains(body, "r2-secret-value") || strings.Contains(body, "r2-access") {
		t.Fatal("the R2 keys reached the page")
	}
	stored, err := e.core.GetSettings()
	if err != nil || stored.Storage.Provider != "r2" || stored.Storage.SecretKey != "r2-secret-value" {
		t.Fatalf("stored %+v %v", stored.Storage, err)
	}
	// Saved again with the keys left blank, they are kept.
	r2b := map[string]any{"provider": "r2", "endpoint": r2["endpoint"], "bucket": "invigil-rec", "access_key": "", "secret_key": ""}
	must(t, save(r2b))
	if stored, _ := e.core.GetSettings(); stored.Storage.SecretKey != "r2-secret-value" {
		t.Fatal("blank keys cleared the saved R2 keys")
	}
	// Keys saved for R2 are not handed to another provider.
	s3 := map[string]any{"provider": "s3", "region": "ap-south-1", "bucket": "invigil-rec", "endpoint": "", "access_key": "", "secret_key": ""}
	if r := save(s3); r.code != 400 || !strings.Contains(r.body, "access_key") {
		t.Fatalf("s3 took R2's keys: %d %s", r.code, r.body)
	}
	s3["access_key"], s3["secret_key"] = "aws-access", "aws-secret"
	r = obj(t, must(t, save(s3)))
	if st := obj(t, obj(t, r["settings"])["storage"]); st["provider"] != "s3" || st["region"] != "ap-south-1" {
		t.Fatalf("s3 saved as %v", st)
	}

	// Refused: an unknown provider, a bucket provider without its bucket
	// or endpoint, Garage's admin API on another provider, a bad limit.
	for name, body := range map[string]map[string]any{
		"unknown provider":        {"provider": "dropbox"},
		"s3 without bucket":       {"provider": "s3", "access_key": "a", "secret_key": "b"},
		"r2 without endpoint":     {"provider": "r2", "bucket": "b", "access_key": "a", "secret_key": "b"},
		"r2 over plain http":      {"provider": "r2", "bucket": "b", "endpoint": "http://r2.example.com", "access_key": "a", "secret_key": "b"},
		"admin api on s3":         {"provider": "s3", "bucket": "b", "access_key": "a", "secret_key": "b", "admin_endpoint": "http://garage:3903", "admin_token": "t"},
		"bad size limit":          {"provider": "filesystem", "max_size": "a lot"},
		"garage without endpoint": {"provider": "garage", "bucket": "b", "access_key": "a", "secret_key": "b"},
	} {
		if r := save(body); r.code != 400 {
			t.Errorf("%s: %d %s", name, r.code, r.body)
		}
	}

	// None: recordings are off.
	r = obj(t, must(t, save(map[string]any{"provider": "none"})))
	if obj(t, r["configured"])["storage"] != false {
		t.Fatalf("configured with recordings off: %v", r["configured"])
	}
	if r := e.admin.ad("test_storage", map[string]any{}); r.code != 400 || !strings.Contains(r.body, "Recording storage is off") {
		t.Fatalf("storage check with recordings off: %d %s", r.code, r.body)
	}
	if rep := obj(t, must(t, e.admin.ad("get_storage_report", map[string]any{}))); rep["usage_error"] != "Recording storage is off." {
		t.Fatalf("report with recordings off: %v", rep)
	}

	// Settings saved before providers existed (a bucket, no provider)
	// are Garage's.
	stored, _ = e.core.GetSettings()
	stored.Storage.Provider, stored.Storage.Bucket, stored.Storage.Endpoint = "", "old-bucket", "http://garage:3900"
	if err := e.core.SaveSettings(stored); err != nil {
		t.Fatal(err)
	}
	if st := obj(t, obj(t, settings()["settings"])["storage"]); st["provider"] != "garage" || st["region"] != "garage" {
		t.Fatalf("older settings read as %v", st)
	}
}

// A recording goes through the server onto its disk and back, with
// ranges, when recordings are kept on the filesystem.
func TestRecordingsOnDiskOverHTTP(t *testing.T) {
	s := newSitting(t)
	disk, err := media.NewDisk(s.storageDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { disk.Close() })
	s.core.SetMedia(disk)
	clock.Advance(61 * time.Minute)
	must(t, s.cand.sub("start_exam", map[string]any{"exam_submission": s.sub}))

	chunk := append([]byte{0x1A, 0x45, 0xDF, 0xA3}, bytes.Repeat([]byte{9}, 996)...)
	tk := obj(t, must(t, s.cand.sub("get_video_upload_url", map[string]any{"exam_submission": s.sub, "chunk_size": len(chunk)})))
	req, _ := http.NewRequest(http.MethodPut, s.cand.e.srv.URL+tk["url"].(string), bytes.NewReader(chunk))
	req.Header.Set("Content-Type", "video/webm")
	req.Header.Set("X-CSRF-Token", s.cand.csrf())
	if r := s.cand.do(req); r.code != 204 {
		t.Fatalf("upload: %d %s", r.code, r.body)
	}
	key := tk["key"].(string)
	if b, err := os.ReadFile(filepath.Join(s.storageDir, filepath.FromSlash(key))); err != nil || !bytes.Equal(b, chunk) {
		t.Fatalf("on disk: %v", err)
	}

	get := func(rng string) resp {
		req, _ := http.NewRequest(http.MethodGet, s.proctor.e.srv.URL+"/api/media/recording/"+key, nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		return s.proctor.do(req)
	}
	if r := get(""); r.code != 200 || r.body != string(chunk) || r.hdr.Get("Content-Type") != "video/webm" || r.hdr.Get("Content-Length") != "1000" {
		t.Fatalf("playback: %d %v", r.code, r.hdr)
	}
	if r := get("bytes=996-"); r.code != 206 || r.body != string(chunk[996:]) || r.hdr.Get("Content-Range") != "bytes 996-999/1000" {
		t.Fatalf("range: %d %q %v", r.code, r.body, r.hdr)
	}
	if r := get("bytes=1000-"); r.code != 416 {
		t.Fatalf("range past the end: %d", r.code)
	}
	if r := s.cand.get("/api/media/recording/" + key); r.code != 403 {
		t.Fatalf("the candidate played it: %d", r.code)
	}
}
