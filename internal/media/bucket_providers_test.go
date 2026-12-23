package media

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
)

// recorder wraps a handler and keeps what each request was sent as.
type recorder struct {
	mu   sync.Mutex
	reqs []*http.Request
	next http.Handler
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	r.mu.Lock()
	r.reqs = append(r.reqs, req.Clone(context.Background()))
	r.mu.Unlock()
	r.next.ServeHTTP(w, req)
}

// S3 and R2 buckets do all a recordings store does, through the same S3
// calls as Garage, signed for their own region and addressed path style.
func TestBucketProviders(t *testing.T) {
	for _, tc := range []struct {
		provider, region, wantScope string
	}{
		{"garage", "", "/garage/s3/aws4_request"},
		{"s3", "eu-west-1", "/eu-west-1/s3/aws4_request"},
		{"s3", "", "/us-east-1/s3/aws4_request"},
		{"r2", "", "/auto/s3/aws4_request"},
	} {
		t.Run(tc.provider+"-"+tc.region, func(t *testing.T) {
			fake := newFakeS3()
			rec := &recorder{next: fake}
			srv := httptest.NewServer(rec)
			t.Cleanup(srv.Close)
			b, err := NewBucket(StorageConfig{Provider: tc.provider, Endpoint: srv.URL, Region: tc.region,
				Bucket: "recordings", AccessKey: "test-access", SecretKey: "test-secret"})
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			if err := b.Ping(ctx); err != nil {
				t.Fatal(err)
			}
			if err := b.Put(ctx, "sub1/1-a.webm", "video/webm", 6, strings.NewReader("webm!!")); err != nil {
				t.Fatal(err)
			}
			obj, err := b.Get(ctx, "sub1/1-a.webm", "bytes=1-3")
			if err != nil {
				t.Fatal(err)
			}
			got, _ := io.ReadAll(obj.Body)
			obj.Body.Close()
			if string(got) != "ebm" || obj.ContentRange != "bytes 1-3/6" {
				t.Fatalf("range read %q %q", got, obj.ContentRange)
			}
			objs, err := b.List(ctx, "sub1/")
			if err != nil || len(objs) != 1 || objs[0].Size != 6 {
				t.Fatalf("list: %v %+v", err, objs)
			}
			if n, err := b.DeletePrefix(ctx, "sub1/"); err != nil || n != 1 {
				t.Fatalf("delete: %d %v", n, err)
			}
			if err := b.Uploads().Put("abc.png", []byte("png"), "image/png"); err != nil {
				t.Fatal(err)
			}
			if _, ok := fake.objects["uploads/abc.png"]; !ok {
				t.Fatal("upload not under uploads/")
			}

			rec.mu.Lock()
			defer rec.mu.Unlock()
			for _, r := range rec.reqs {
				if !strings.HasPrefix(r.URL.Path, "/recordings") {
					t.Errorf("%s %s is not path style", r.Method, r.URL.Path)
				}
				if a := r.Header.Get("Authorization"); !strings.Contains(a, tc.wantScope) || !strings.Contains(a, "Credential=test-access/") {
					t.Errorf("%s %s signed as %q, want scope %s", r.Method, r.URL.Path, a, tc.wantScope)
				}
				// Recordings stream: their bytes are not hashed for the
				// signature (the connection is https or private).
				if r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, ".webm") && r.Header.Get("X-Amz-Content-Sha256") != "UNSIGNED-PAYLOAD" {
					t.Errorf("recording upload payload %q", r.Header.Get("X-Amz-Content-Sha256"))
				}
			}
		})
	}
}

// Amazon S3 without an endpoint is reached at its regional endpoint,
// virtual-hosted style, over https.
func TestBucketAmazonEndpoint(t *testing.T) {
	var mu sync.Mutex
	var seen []*url.URL
	old := transportFor
	transportFor = func() http.RoundTripper {
		return roundTripFunc(func(r *http.Request) (*http.Response, error) {
			mu.Lock()
			seen = append(seen, r.URL)
			mu.Unlock()
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}, Request: r}, nil
		})
	}
	t.Cleanup(func() { transportFor = old })
	b, err := NewBucket(StorageConfig{Provider: "s3", Region: "ap-south-1", Bucket: "invigil-rec", AccessKey: "k", SecretKey: "s"})
	if err != nil {
		t.Fatal(err)
	}
	if err := b.Put(context.Background(), "s/1.webm", "video/webm", 3, strings.NewReader("abc")); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0].Scheme != "https" || seen[0].Host != "invigil-rec.s3.ap-south-1.amazonaws.com" || seen[0].Path != "/s/1.webm" {
		t.Fatalf("requests %v", seen)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
