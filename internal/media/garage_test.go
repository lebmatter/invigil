package media

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/lebmatter/invigil/models"
)

// fakeS3 is a minimal in-memory, path-style S3 API (as Garage speaks it)
// for one bucket: enough of it for the calls this package makes.
type fakeS3 struct {
	mu      sync.Mutex
	objects map[string][]byte
	types   map[string]string
	// pageSize forces List pagination when > 0.
	pageSize int
	lists    int
}

func newFakeS3() *fakeS3 { return &fakeS3{objects: map[string][]byte{}, types: map[string]string{}} }

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") == "" {
		http.Error(w, "unsigned", http.StatusForbidden)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/")
	bucket, key, _ := strings.Cut(path, "/")
	if bucket != "recordings" {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `<Error><Code>NoSuchBucket</Code><Message>no bucket</Message></Error>`)
		return
	}
	q := r.URL.Query()

	switch {
	case r.Method == http.MethodHead && key == "":
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodGet && key == "" && q.Get("list-type") == "2":
		f.lists++
		var keys []string
		for k := range f.objects {
			if strings.HasPrefix(k, q.Get("prefix")) && k > q.Get("continuation-token") {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		type content struct {
			Key          string
			Size         int
			LastModified string
		}
		res := struct {
			XMLName               xml.Name `xml:"ListBucketResult"`
			IsTruncated           bool
			NextContinuationToken string `xml:",omitempty"`
			Contents              []content
		}{}
		if f.pageSize > 0 && len(keys) > f.pageSize {
			keys = keys[:f.pageSize]
			res.IsTruncated, res.NextContinuationToken = true, keys[len(keys)-1]
		}
		for _, k := range keys {
			res.Contents = append(res.Contents, content{k, len(f.objects[k]), "2026-01-15T10:00:00Z"})
		}
		w.Header().Set("Content-Type", "application/xml")
		_ = xml.NewEncoder(w).Encode(res)

	case r.Method == http.MethodPost && key == "" && q.Has("delete"):
		var req struct {
			Objects []struct{ Key string } `xml:"Object"`
		}
		if err := xml.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, o := range req.Objects {
			delete(f.objects, o.Key)
		}
		w.Header().Set("Content-Type", "application/xml")
		fmt.Fprint(w, `<DeleteResult></DeleteResult>`)

	case r.Method == http.MethodPut:
		body, _ := io.ReadAll(r.Body)
		f.objects[key], f.types[key] = body, r.Header.Get("Content-Type")
		w.WriteHeader(http.StatusOK)

	case r.Method == http.MethodGet:
		data, ok := f.objects[key]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `<Error><Code>NoSuchKey</Code><Message>no such key</Message></Error>`)
			return
		}
		w.Header().Set("Content-Type", f.types[key])
		if rng := r.Header.Get("Range"); rng != "" {
			var from, to int
			if _, err := fmt.Sscanf(rng, "bytes=%d-%d", &from, &to); err != nil || from >= len(data) || to < from {
				w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
				fmt.Fprint(w, `<Error><Code>InvalidRange</Code><Message>bad range</Message></Error>`)
				return
			}
			to = min(to, len(data)-1)
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", from, to, len(data)))
			w.Header().Set("Content-Length", fmt.Sprint(to-from+1))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(data[from : to+1])
			return
		}
		_, _ = w.Write(data)

	case r.Method == http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "unsupported", http.StatusNotImplemented)
	}
}

func testBucket(t *testing.T) (*Garage, *fakeS3) {
	t.Helper()
	fake := newFakeS3()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	s, err := NewGarage(GarageConfig{Endpoint: srv.URL, Bucket: "recordings",
		AccessKey: "test-access", SecretKey: "test-secret"})
	if err != nil {
		t.Fatal(err)
	}
	return s, fake
}

// Concurrent uploads reuse their connections to Garage instead of opening
// one each time.
func TestPutReusesConnections(t *testing.T) {
	fake := newFakeS3()
	srv := httptest.NewUnstartedServer(fake)
	var mu sync.Mutex
	opened := 0
	srv.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			mu.Lock()
			opened++
			mu.Unlock()
		}
	}
	srv.Start()
	t.Cleanup(srv.Close)
	s, err := NewGarage(GarageConfig{Endpoint: srv.URL, Bucket: "recordings", AccessKey: "a", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	round := func(n int) {
		var wg sync.WaitGroup
		for i := 0; i < 50; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				key := fmt.Sprintf("sub/%d-%02d.webm", n, i)
				if err := s.Put(context.Background(), key, "video/webm", 4, strings.NewReader("webm")); err != nil {
					t.Error(err)
				}
			}(i)
		}
		wg.Wait()
	}
	for n := 1; n <= 3; n++ {
		round(n)
	}
	// No more than 50 uploads ever run at once, so a pool that keeps its
	// connections needs at most about 50 over all three rounds; Go's
	// default pool opens a new one for most uploads (100 or more here).
	mu.Lock()
	defer mu.Unlock()
	if opened > 60 {
		t.Fatalf("opened %d connections for 150 uploads, at most 50 at once", opened)
	}
}

func TestGarageConfigValidate(t *testing.T) {
	ok := GarageConfig{Endpoint: "https://s3.garage.example.com", Bucket: "b", AccessKey: "k", SecretKey: "s"}
	for _, tc := range []struct {
		name    string
		mutate  func(*GarageConfig)
		wantErr string
	}{
		{"complete", func(*GarageConfig) {}, ""},
		{"not configured at all", func(c *GarageConfig) { *c = GarageConfig{} }, ""},
		{"local garage over http", func(c *GarageConfig) { c.Endpoint = "http://127.0.0.1:3900" }, ""},
		{"localhost over http", func(c *GarageConfig) { c.Endpoint = "http://localhost:3900" }, ""},
		{"container over http", func(c *GarageConfig) { c.Endpoint = "http://garage:3900" }, ""},
		{"private ip over http", func(c *GarageConfig) { c.Endpoint = "http://10.0.0.5:3900" }, ""},
		{"private network name over http", func(c *GarageConfig) { c.Endpoint = "http://garage.railway.internal:3900" }, ""},
		{"private ipv6 over http", func(c *GarageConfig) { c.Endpoint = "http://[fd12::5]:3900" }, ""},
		{"internal only as a suffix", func(c *GarageConfig) { c.Endpoint = "http://internal.example.com" }, "must use https"},
		{"lookalike suffix", func(c *GarageConfig) { c.Endpoint = "http://garage.notinternal" }, "must use https"},
		{"no keys", func(c *GarageConfig) { c.SecretKey = "" }, "access_key and storage.secret_key"},
		{"no endpoint", func(c *GarageConfig) { c.Endpoint = "" }, "endpoint is required"},
		{"endpoint without bucket", func(c *GarageConfig) { c.Bucket = "" }, "bucket is required"},
		{"plain http to a remote host", func(c *GarageConfig) { c.Endpoint = "http://storage.example.com" }, "must use https"},
		{"credentials in the url", func(c *GarageConfig) { c.Endpoint = "https://u:p@storage.example.com" }, "is not a URL"},
		{"other scheme", func(c *GarageConfig) { c.Endpoint = "ftp://127.0.0.1" }, "must use https"},
		{"not a url", func(c *GarageConfig) { c.Endpoint = "storage" }, "is not a URL"},
		{"admin api", func(c *GarageConfig) { c.AdminEndpoint, c.AdminToken = "http://garage:3903", "t" }, ""},
		{"admin api without token", func(c *GarageConfig) { c.AdminEndpoint = "http://garage:3903" }, "admin_token is required"},
		{"admin api over the internet", func(c *GarageConfig) { c.AdminEndpoint, c.AdminToken = "http://admin.example.com", "t" }, "admin_endpoint must use https"},
	} {
		cfg := ok
		tc.mutate(&cfg)
		err := cfg.Validate()
		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", tc.name, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("%s: error %v, want one mentioning %q", tc.name, err, tc.wantErr)
		}
	}
	if (GarageConfig{}).Enabled() || !ok.Enabled() {
		t.Fatal("Enabled is wrong")
	}
	// The keys may come later, from setup.
	noKeys := ok
	noKeys.AccessKey, noKeys.SecretKey = "", ""
	if err := noKeys.ValidateEndpoints(); err != nil || noKeys.HasKeys() {
		t.Fatalf("ValidateEndpoints without keys: %v", err)
	}
	if _, err := NewGarage(GarageConfig{}); err == nil {
		t.Fatal("NewGarage accepted an empty config")
	}
	if _, err := NewGarage(noKeys); err == nil {
		t.Fatal("NewGarage accepted a config without keys")
	}
	bad := ok
	bad.Endpoint = "http://storage.example.com"
	if _, err := NewGarage(bad); err == nil {
		t.Fatal("NewGarage accepted a plain-http remote endpoint")
	}
}

func TestParseSize(t *testing.T) {
	for in, want := range map[string]int64{
		"": 0, "1024": 1024, "5GiB": 5 << 30, "750 MiB": 750 << 20, "2TB": 2e12, "10KB": 10e3, "1TiB": 1 << 40,
	} {
		if got, err := ParseSize(in); err != nil || got != want {
			t.Errorf("ParseSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"x", "-5GiB", "0", "1.5GiB", "9999999999TiB", "GiB"} {
		if _, err := ParseSize(in); err == nil {
			t.Errorf("ParseSize(%q) was accepted", in)
		}
	}
}

func TestPutAndGet(t *testing.T) {
	s, fake := testBucket(t)
	ctx := context.Background()

	if err := s.Put(ctx, "sub1/1700000000000-abcd.webm", "video/webm", 4, strings.NewReader("webm")); err != nil {
		t.Fatal(err)
	}
	if string(fake.objects["sub1/1700000000000-abcd.webm"]) != "webm" || fake.types["sub1/1700000000000-abcd.webm"] != "video/webm" {
		t.Fatalf("stored: %q %q", fake.objects["sub1/1700000000000-abcd.webm"], fake.types["sub1/1700000000000-abcd.webm"])
	}

	read := func(rng string) (*models.MediaObject, string) {
		t.Helper()
		obj, err := s.Get(ctx, "sub1/1700000000000-abcd.webm", rng)
		if err != nil {
			t.Fatal(err)
		}
		defer obj.Body.Close()
		b, _ := io.ReadAll(obj.Body)
		return obj, string(b)
	}
	if obj, body := read(""); body != "webm" || obj.Length != 4 || obj.ContentRange != "" || obj.ContentType != "video/webm" {
		t.Fatalf("whole read: %q %+v", body, obj)
	}
	if obj, body := read("bytes=1-2"); body != "eb" || obj.Length != 2 || obj.ContentRange != "bytes 1-2/4" {
		t.Fatalf("range read: %q %+v", body, obj)
	}
	if _, err := s.Get(ctx, "sub1/1700000000000-abcd.webm", "bytes=9-10"); !errors.Is(err, models.ErrBadRange) {
		t.Fatalf("bad range: %v", err)
	}
	if _, err := s.Get(ctx, "sub1/missing.webm", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing object: %v", err)
	}
}

func TestListAndDeletePrefix(t *testing.T) {
	s, fake := testBucket(t)
	ctx := context.Background()
	for i := 0; i < 5; i++ {
		fake.objects[fmt.Sprintf("sub1/%d.webm", i)] = []byte("v")
	}
	fake.objects["sub1/screenshots/1.jpg"] = []byte("jpeg")
	fake.objects["sub2/0.webm"] = []byte("other")
	fake.pageSize = 2 // force several pages

	objs, err := s.List(ctx, "sub1/")
	if err != nil {
		t.Fatal(err)
	}
	if len(objs) != 6 || objs[0].Key != "sub1/0.webm" || objs[5].Key != "sub1/screenshots/1.jpg" || objs[5].Size != 4 || objs[0].Modified.IsZero() {
		t.Fatalf("list: %+v", objs)
	}
	if fake.lists < 3 {
		t.Fatalf("list did not paginate: %d requests", fake.lists)
	}
	if objs, err := s.List(ctx, "nobody/"); err != nil || len(objs) != 0 {
		t.Fatalf("empty list: %v, %v", objs, err)
	}

	// An empty prefix would empty the bucket.
	for _, p := range []string{"", "/", "//"} {
		if _, err := s.DeletePrefix(ctx, p); err == nil {
			t.Fatalf("DeletePrefix(%q) was allowed", p)
		}
	}
	n, err := s.DeletePrefix(ctx, "sub1/")
	if err != nil || n != 6 {
		t.Fatalf("DeletePrefix = %d, %v", n, err)
	}
	if len(fake.objects) != 1 || fake.objects["sub2/0.webm"] == nil {
		t.Fatalf("wrong objects deleted: %v", fake.objects)
	}
	if n, err := s.DeletePrefix(ctx, "sub1/"); err != nil || n != 0 {
		t.Fatalf("second DeletePrefix = %d, %v", n, err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
}

func TestGarageErrors(t *testing.T) {
	fake := newFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, err := NewGarage(GarageConfig{Endpoint: srv.URL, Bucket: "missing", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if _, err := s.List(ctx, "x/"); err == nil {
		t.Fatal("list of a missing bucket succeeded")
	}
	if _, err := s.DeletePrefix(ctx, "x/"); err == nil {
		t.Fatal("delete in a missing bucket succeeded")
	}
	if err := s.Ping(ctx); err == nil {
		t.Fatal("ping of a missing bucket succeeded")
	}
	up := s.Uploads()
	if err := up.Put("a.png", []byte("x"), "image/png"); err == nil {
		t.Fatal("put into a missing bucket succeeded")
	}
}

func TestGarageUploads(t *testing.T) {
	s, fake := testBucket(t)
	up := s.Uploads()
	if up.Provider() != "garage" {
		t.Fatalf("provider = %s", up.Provider())
	}
	if err := up.Put("abc.png", []byte("png-bytes"), "image/png"); err != nil {
		t.Fatal(err)
	}
	// Images live under uploads/, apart from recordings.
	if string(fake.objects["uploads/abc.png"]) != "png-bytes" || fake.types["uploads/abc.png"] != "image/png" {
		t.Fatalf("stored: %v", fake.objects)
	}
	got, err := up.Get("abc.png")
	if err != nil || string(got) != "png-bytes" {
		t.Fatalf("Get = %q, %v", got, err)
	}
	if _, err := up.Get("gone.png"); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing file error = %v, want fs.ErrNotExist", err)
	}
	if err := up.Delete("abc.png"); err != nil {
		t.Fatal(err)
	}
	if err := up.Delete("abc.png"); err != nil {
		t.Fatalf("deleting a missing file: %v", err)
	}
	if len(fake.objects) != 0 {
		t.Fatal("object not deleted")
	}
	// A name can never address another part of the bucket.
	for _, name := range []string{"", "../sub1/0.webm", "a/b.png", `a\b.png`, ".hidden"} {
		if err := up.Put(name, []byte("x"), "image/png"); err == nil {
			t.Errorf("Put(%q) was allowed", name)
		}
		if _, err := up.Get(name); err == nil {
			t.Errorf("Get(%q) was allowed", name)
		}
		if err := up.Delete(name); err == nil {
			t.Errorf("Delete(%q) was allowed", name)
		}
	}
}
