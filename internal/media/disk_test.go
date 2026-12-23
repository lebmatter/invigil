package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/lebmatter/invigil/models"
)

func newDisk(t *testing.T, limit int64) (*Disk, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "recordings")
	d, err := NewDisk(dir, limit)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	return d, dir
}

func put(t *testing.T, d *Disk, key, data string) {
	t.Helper()
	if err := d.Put(context.Background(), key, "video/webm", int64(len(data)), strings.NewReader(data)); err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
}

func read(t *testing.T, d *Disk, key, rng string) (string, *models.MediaObject) {
	t.Helper()
	obj, err := d.Get(context.Background(), key, rng)
	if err != nil {
		t.Fatalf("get %s %q: %v", key, rng, err)
	}
	defer obj.Body.Close()
	b, err := io.ReadAll(obj.Body)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(b)) != obj.Length {
		t.Fatalf("get %s: %d bytes, Length %d", key, len(b), obj.Length)
	}
	return string(b), obj
}

func TestDiskPutGet(t *testing.T) {
	d, dir := newDisk(t, 0)
	ctx := context.Background()
	put(t, d, "sub1/1700000000000-ab12cd34.webm", "0123456789")
	put(t, d, "sub1/screenshots/1700000000000-ab12cd34.jpg", "jpeg")

	// The key is the path below the directory, readable only by the
	// application's user and group.
	st, err := os.Stat(filepath.Join(dir, "sub1", "1700000000000-ab12cd34.webm"))
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o640 {
		t.Fatalf("file mode %v", st.Mode().Perm())
	}
	if st, _ := os.Stat(filepath.Join(dir, "sub1")); st.Mode().Perm() != 0o750 {
		t.Fatalf("dir mode %v", st.Mode().Perm())
	}

	got, obj := read(t, d, "sub1/1700000000000-ab12cd34.webm", "")
	if got != "0123456789" || obj.ContentType != "video/webm" || obj.ContentRange != "" || obj.Modified.IsZero() {
		t.Fatalf("whole read %q %+v", got, obj)
	}
	if _, obj := read(t, d, "sub1/screenshots/1700000000000-ab12cd34.jpg", ""); obj.ContentType != "image/jpeg" {
		t.Fatalf("screenshot type %q", obj.ContentType)
	}

	for _, tc := range []struct{ rng, want, contentRange string }{
		{"bytes=2-5", "2345", "bytes 2-5/10"},
		{"bytes=7-", "789", "bytes 7-9/10"},
		{"bytes=8-100", "89", "bytes 8-9/10"},
		{"bytes=-3", "789", "bytes 7-9/10"},
		{"bytes=-30", "0123456789", "bytes 0-9/10"},
		{"bytes=0-0", "0", "bytes 0-0/10"},
		// Not one plain range: ignored, the whole file is sent.
		{"bytes=0-1,4-5", "0123456789", ""},
		{"items=0-1", "0123456789", ""},
		{"bytes=x-1", "0123456789", ""},
		{"bytes=5-2", "0123456789", ""},
	} {
		got, obj := read(t, d, "sub1/1700000000000-ab12cd34.webm", tc.rng)
		if got != tc.want || obj.ContentRange != tc.contentRange {
			t.Errorf("range %q: %q %q, want %q %q", tc.rng, got, obj.ContentRange, tc.want, tc.contentRange)
		}
	}
	for _, rng := range []string{"bytes=10-", "bytes=10-12", "bytes=-0"} {
		if _, err := d.Get(ctx, "sub1/1700000000000-ab12cd34.webm", rng); !errors.Is(err, models.ErrBadRange) {
			t.Errorf("range %q: %v, want ErrBadRange", rng, err)
		}
	}

	// Missing files, directories and keys that are not valid names are
	// all simply not there.
	for _, key := range []string{"sub1/nothing.webm", "sub1", "sub1/screenshots", "../x", ".hidden", "sub1//x", "/etc/passwd"} {
		if _, err := d.Get(ctx, key, ""); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("get %q: %v, want not found", key, err)
		}
	}

	// Writing again replaces the file whole.
	put(t, d, "sub1/1700000000000-ab12cd34.webm", "new")
	if got, _ := read(t, d, "sub1/1700000000000-ab12cd34.webm", ""); got != "new" {
		t.Fatalf("overwritten file %q", got)
	}
}

// No key can reach outside the directory: not by its name, and not
// through a link someone placed inside it.
func TestDiskStaysInside(t *testing.T) {
	d, dir := newDisk(t, 0)
	ctx := context.Background()
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret.webm"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, key := range []string{"", "../x.webm", "a/../../x.webm", "/abs.webm", "a//b.webm", "a/./b.webm", ".x.webm",
		"a/.put-1", `a\b.webm`, "a b.webm", "a/b.webm/", strings.Repeat("a", 600)} {
		if err := d.Put(ctx, key, "video/webm", 1, strings.NewReader("x")); err == nil {
			t.Errorf("put %q was accepted", key)
		}
	}

	// A link inside the directory to a file or directory outside it.
	if err := os.Symlink(filepath.Join(outside, "secret.webm"), filepath.Join(dir, "link.webm")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Get(ctx, "link.webm", ""); err == nil {
		t.Fatal("read through a link to outside")
	}
	if _, err := d.Get(ctx, "linkdir/secret.webm", ""); err == nil {
		t.Fatal("read through a linked directory to outside")
	}
	if err := d.Put(ctx, "linkdir/new.webm", "video/webm", 1, strings.NewReader("x")); err == nil {
		t.Fatal("wrote through a linked directory to outside")
	}
	if _, err := os.Stat(filepath.Join(outside, "new.webm")); err == nil {
		t.Fatal("a file appeared outside the directory")
	}
	objs, err := d.List(ctx, "linkdir/")
	if err == nil && len(objs) > 0 {
		t.Fatalf("listed outside the directory: %+v", objs)
	}
	if _, err := d.DeletePrefix(ctx, "linkdir/"); err != nil {
		t.Logf("delete through link: %v", err)
	}
	if _, err := os.Stat(filepath.Join(outside, "secret.webm")); err != nil {
		t.Fatalf("a file outside the directory was deleted: %v", err)
	}
}

// An upload that ends early or is cancelled leaves nothing under its name
// and no temporary file.
func TestDiskPartialUpload(t *testing.T) {
	d, dir := newDisk(t, 0)
	err := d.Put(context.Background(), "sub/a.webm", "video/webm", 10, strings.NewReader("short"))
	if err == nil || !strings.Contains(err.Error(), "got 5 of 10 bytes") {
		t.Fatalf("short upload: %v", err)
	}
	failing := io.MultiReader(strings.NewReader("abc"), errReader{})
	if err := d.Put(context.Background(), "sub/b.webm", "video/webm", 10, failing); err == nil {
		t.Fatal("failed body was stored")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := d.Put(ctx, "sub/c.webm", "video/webm", 3, strings.NewReader("abc")); err == nil {
		t.Fatal("cancelled upload was stored")
	}
	entries, _ := os.ReadDir(filepath.Join(dir, "sub"))
	if len(entries) != 0 {
		t.Fatalf("left behind %v", entries)
	}
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errors.New("connection reset") }

func TestDiskListAndDelete(t *testing.T) {
	d, dir := newDisk(t, 0)
	ctx := context.Background()
	for _, k := range []string{
		"s1/1700000000001-aa.webm", "s1/1700000000002-bb.webm", "s1/screenshots/1700000000003-cc.jpg",
		"s10/1700000000004-dd.webm", "s2/1700000000005-ee.webm",
	} {
		put(t, d, k, "data")
	}
	// A temporary file of an upload under way is not listed.
	if err := os.WriteFile(filepath.Join(dir, "s1", ".put-123"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}

	keys := func(prefix string) string {
		objs, err := d.List(ctx, prefix)
		if err != nil {
			t.Fatalf("list %q: %v", prefix, err)
		}
		var out []string
		for _, o := range objs {
			if o.Size != 4 || o.Modified.IsZero() {
				t.Fatalf("list %q: %+v", prefix, o)
			}
			out = append(out, o.Key)
		}
		return strings.Join(out, " ")
	}
	for prefix, want := range map[string]string{
		"s1/":              "s1/1700000000001-aa.webm s1/1700000000002-bb.webm s1/screenshots/1700000000003-cc.jpg",
		"s1/screenshots/":  "s1/screenshots/1700000000003-cc.jpg",
		"s1/1700000000002": "s1/1700000000002-bb.webm",
		"s1":               "s1/1700000000001-aa.webm s1/1700000000002-bb.webm s1/screenshots/1700000000003-cc.jpg s10/1700000000004-dd.webm",
		"":                 "s1/1700000000001-aa.webm s1/1700000000002-bb.webm s1/screenshots/1700000000003-cc.jpg s10/1700000000004-dd.webm s2/1700000000005-ee.webm",
		"nothing/":         "",
		"../":              "",
		"s1/../s2/":        "",
	} {
		if got := keys(prefix); got != want {
			t.Errorf("list %q:\n got %s\nwant %s", prefix, got, want)
		}
	}

	if _, err := d.DeletePrefix(ctx, ""); err == nil {
		t.Fatal("deleted everything")
	}
	if _, err := d.DeletePrefix(ctx, "/"); err == nil {
		t.Fatal("deleted everything with /")
	}
	n, err := d.DeletePrefix(ctx, "s1/")
	if err != nil || n != 3 {
		t.Fatalf("delete s1/: %d %v", n, err)
	}
	// The attempt's directory goes too, temporary files and all; the
	// attempt whose id starts the same is kept.
	if _, err := os.Stat(filepath.Join(dir, "s1")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("s1 is still there: %v", err)
	}
	if got := keys(""); got != "s10/1700000000004-dd.webm s2/1700000000005-ee.webm" {
		t.Fatalf("after delete: %s", got)
	}
	// Deleting part of a directory removes it once it is empty.
	if n, err := d.DeletePrefix(ctx, "s2/1700"); err != nil || n != 1 {
		t.Fatalf("delete s2/1700: %d %v", n, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "s2")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("empty s2 is still there")
	}
	if n, err := d.DeletePrefix(ctx, "gone/"); err != nil || n != 0 {
		t.Fatalf("delete missing: %d %v", n, err)
	}
	// The directory itself stays.
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
}

func TestDiskConcurrentPuts(t *testing.T) {
	d, _ := newDisk(t, 0)
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			key := fmt.Sprintf("s%d/17000000000%02d-x.webm", i%4, i)
			data := strings.Repeat(string(rune('a'+i%26)), 1000+i)
			if err := d.Put(context.Background(), key, "video/webm", int64(len(data)), strings.NewReader(data)); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	objs, err := d.List(context.Background(), "")
	if err != nil || len(objs) != 40 {
		t.Fatalf("%d files, %v", len(objs), err)
	}
}

func TestDiskPingSpaceUsage(t *testing.T) {
	d, dir := newDisk(t, 5<<30)
	ctx := context.Background()
	if err := d.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 0 {
		t.Fatalf("ping left %v", entries)
	}
	put(t, d, "s1/a.webm", "12345")
	put(t, d, "s1/screenshots/b.jpg", "123")
	put(t, d, "s2/c.webm", "1")

	free, total, err := d.Space()
	if err != nil || free <= 0 || total < free {
		t.Fatalf("space %d of %d: %v", free, total, err)
	}
	u, err := d.Usage(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if u.BucketBytes != 9 || u.BucketObjects != 3 || u.QuotaBytes == nil || *u.QuotaBytes != 5<<30 ||
		u.FreeBytes <= 0 || len(u.Nodes) != 1 || u.Nodes[0].ID != "local" || u.Nodes[0].Total <= 0 || u.Health != "" {
		t.Fatalf("usage %+v", u)
	}

	if os.Getuid() != 0 {
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o750)
		if err := d.Ping(ctx); err == nil {
			t.Fatal("ping on a read-only directory")
		}
	}
}

func TestNewDisk(t *testing.T) {
	if _, err := NewDisk("", 0); err == nil {
		t.Fatal("empty path accepted")
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDisk(filepath.Join(file, "rec"), 0); err == nil {
		t.Fatal("a directory under a file was accepted")
	}
}
