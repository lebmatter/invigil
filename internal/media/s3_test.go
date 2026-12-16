package media

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeS3 is a minimal in-memory, path-style S3 for one bucket: enough of
// the API for the calls this package makes.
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
	if r.Header.Get("Authorization") == "" && r.URL.Query().Get("X-Amz-Signature") == "" {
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
		_, _ = w.Write(data)

	case r.Method == http.MethodDelete:
		delete(f.objects, key)
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "unsupported", http.StatusNotImplemented)
	}
}

func testBucket(t *testing.T) (*S3, *fakeS3) {
	t.Helper()
	fake := newFakeS3()
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	s, err := NewS3(S3Config{Endpoint: srv.URL, Region: "auto", Bucket: "recordings",
		AccessKey: "test-access", SecretKey: "test-secret", PathStyle: true})
	if err != nil {
		t.Fatal(err)
	}
	return s, fake
}

func TestS3ConfigValidate(t *testing.T) {
	ok := S3Config{Endpoint: "https://account.r2.example.com", Region: "auto", Bucket: "b", AccessKey: "k", SecretKey: "s"}
	for _, tc := range []struct {
		name    string
		mutate  func(*S3Config)
		wantErr string
	}{
		{"complete", func(*S3Config) {}, ""},
		{"not configured at all", func(c *S3Config) { *c = S3Config{} }, ""},
		{"aws without endpoint", func(c *S3Config) { c.Endpoint, c.Region = "", "ap-south-1" }, ""},
		{"local minio over http", func(c *S3Config) { c.Endpoint = "http://127.0.0.1:9000" }, ""},
		{"localhost over http", func(c *S3Config) { c.Endpoint = "http://localhost:9000" }, ""},
		{"no keys", func(c *S3Config) { c.SecretKey = "" }, "access_key and storage.secret_key"},
		{"aws without region", func(c *S3Config) { c.Endpoint, c.Region = "", "" }, "region is required"},
		{"aws with auto region", func(c *S3Config) { c.Endpoint = "" }, "region is required"},
		{"plain http to a remote host", func(c *S3Config) { c.Endpoint = "http://storage.example.com" }, "must use https"},
		{"other scheme", func(c *S3Config) { c.Endpoint = "ftp://127.0.0.1" }, "must use https"},
		{"not a url", func(c *S3Config) { c.Endpoint = "storage" }, "is not a URL"},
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
	if (S3Config{}).Enabled() || !ok.Enabled() {
		t.Fatal("Enabled is wrong")
	}
	if _, err := NewS3(S3Config{}); err == nil {
		t.Fatal("NewS3 accepted an empty config")
	}
	bad := ok
	bad.Endpoint = "http://storage.example.com"
	if _, err := NewS3(bad); err == nil {
		t.Fatal("NewS3 accepted a plain-http remote endpoint")
	}
}

func TestPresign(t *testing.T) {
	s, fake := testBucket(t)
	ctx := context.Background()

	raw, err := s.PresignPut(ctx, "sub1/1700000000000-abcd.webm", "video/webm", 4, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Path != "/recordings/sub1/1700000000000-abcd.webm" || q.Get("X-Amz-Expires") != "60" || q.Get("X-Amz-Signature") == "" {
		t.Fatalf("presigned PUT: %s", raw)
	}
	// The size and type are signed, so the browser cannot send another.
	signed := q.Get("X-Amz-SignedHeaders")
	if !strings.Contains(signed, "content-length") || !strings.Contains(signed, "content-type") {
		t.Fatalf("signed headers = %q", signed)
	}
	// No optional checksum parameters ride along (R2 and MinIO reject them).
	for k := range q {
		if strings.Contains(strings.ToLower(k), "checksum") {
			t.Fatalf("checksum parameter %q in the signed URL", k)
		}
	}
	// The secret never appears in the URL.
	if strings.Contains(raw, "test-secret") {
		t.Fatal("secret key in the URL")
	}

	// The URL works as a plain browser upload.
	req, _ := http.NewRequest(http.MethodPut, raw, strings.NewReader("webm"))
	req.Header.Set("Content-Type", "video/webm")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 200 || string(fake.objects["sub1/1700000000000-abcd.webm"]) != "webm" {
		t.Fatalf("upload through the signed URL: %d", res.StatusCode)
	}

	get, err := s.PresignGet(ctx, "sub1/1700000000000-abcd.webm", 15*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if gu, _ := url.Parse(get); gu.Query().Get("X-Amz-Expires") != "900" {
		t.Fatalf("presigned GET: %s", get)
	}
	res, err = http.Get(get)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(body) != "webm" {
		t.Fatalf("download through the signed URL: %q", body)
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

func TestS3Errors(t *testing.T) {
	fake := newFakeS3()
	srv := httptest.NewServer(fake)
	defer srv.Close()
	s, err := NewS3(S3Config{Endpoint: srv.URL, Bucket: "missing", AccessKey: "k", SecretKey: "s", PathStyle: true})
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

func TestS3Uploads(t *testing.T) {
	s, fake := testBucket(t)
	up := s.Uploads()
	if up.Provider() != "s3" {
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
