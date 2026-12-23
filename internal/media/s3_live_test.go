package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/lebmatter/invigil/models"
)

// TestS3Live runs the recordings store's calls against a real bucket you
// made for it: Amazon S3, Cloudflare R2, or any S3 server (a Garage bucket
// as "s3" too). It writes and then deletes objects under a fresh prefix,
// and is skipped unless the bucket is named:
//
//	INVIGIL_TEST_S3_PROVIDER    s3 or r2 (default s3)
//	INVIGIL_TEST_S3_ENDPOINT    empty for Amazon S3; https://<account>.r2.cloudflarestorage.com for R2
//	INVIGIL_TEST_S3_REGION      e.g. ap-south-1 (Amazon S3)
//	INVIGIL_TEST_S3_BUCKET
//	INVIGIL_TEST_S3_ACCESS_KEY
//	INVIGIL_TEST_S3_SECRET_KEY
//
//	go test ./internal/media -run S3Live -v
//
// Give it a key that can only read, write and delete in that bucket, as
// Invigil's should be (docs/deployment.md).
func TestS3Live(t *testing.T) {
	cfg := StorageConfig{
		Provider:  os.Getenv("INVIGIL_TEST_S3_PROVIDER"),
		Endpoint:  os.Getenv("INVIGIL_TEST_S3_ENDPOINT"),
		Region:    os.Getenv("INVIGIL_TEST_S3_REGION"),
		Bucket:    os.Getenv("INVIGIL_TEST_S3_BUCKET"),
		AccessKey: os.Getenv("INVIGIL_TEST_S3_ACCESS_KEY"),
		SecretKey: os.Getenv("INVIGIL_TEST_S3_SECRET_KEY"),
	}
	if cfg.Bucket == "" {
		t.Skip("no bucket to test against (INVIGIL_TEST_S3_*)")
	}
	if cfg.Provider == "" {
		cfg.Provider = ProviderS3
	}
	st, err := Open(cfg)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	prefix := fmt.Sprintf("invigil-live-%d/", time.Now().UnixNano())
	t.Cleanup(func() {
		if n, err := st.DeletePrefix(context.Background(), prefix); err != nil {
			t.Errorf("cleanup of %s: %v (%d deleted)", prefix, err, n)
		}
	})

	if err := st.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}
	// A recording streams in, a piece at a time, from a reader that can
	// be neither measured nor rewound, as the upload's request body is.
	// (Not an io.Pipe: the S3 client sends those chunked, without a
	// length, which S3 servers refuse.)
	video := strings.Repeat("0123456789", 20000)
	if err := st.Put(ctx, prefix+"1700000000000-aa.webm", "video/webm", int64(len(video)), &pieces{s: video}); err != nil {
		t.Fatalf("streamed put: %v", err)
	}
	if err := st.Put(ctx, prefix+"screenshots/1700000000001-bb.jpg", "image/jpeg", 4, strings.NewReader("jpeg")); err != nil {
		t.Fatal(err)
	}

	obj, err := st.Get(ctx, prefix+"1700000000000-aa.webm", "bytes=100-109")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(obj.Body)
	obj.Body.Close()
	if string(got) != "0123456789" || obj.ContentRange != fmt.Sprintf("bytes 100-109/%d", len(video)) || obj.ContentType != "video/webm" {
		t.Fatalf("range read %q %q %q", got, obj.ContentRange, obj.ContentType)
	}
	if _, err := st.Get(ctx, prefix+"1700000000000-aa.webm", fmt.Sprintf("bytes=%d-", len(video)+10)); !errors.Is(err, models.ErrBadRange) {
		t.Fatalf("range past the end: %v", err)
	}
	if _, err := st.Get(ctx, prefix+"missing.webm", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing object: %v", err)
	}

	objs, err := st.List(ctx, prefix)
	if err != nil || len(objs) != 2 || objs[0].Key != prefix+"1700000000000-aa.webm" || objs[0].Size != int64(len(video)) {
		t.Fatalf("list: %v %+v", err, objs)
	}
	if objs, err := st.List(ctx, prefix+"screenshots/"); err != nil || len(objs) != 1 {
		t.Fatalf("list screenshots: %v %+v", err, objs)
	}

	if b, ok := st.(*Bucket); ok {
		up := b.Uploads()
		name := strings.TrimSuffix(strings.TrimPrefix(prefix, "invigil-live-"), "/") + ".png"
		if err := up.Put(name, []byte("png"), "image/png"); err != nil {
			t.Fatal(err)
		}
		if data, err := up.Get(name); err != nil || string(data) != "png" {
			t.Fatalf("upload read %q %v", data, err)
		}
		if err := up.Delete(name); err != nil {
			t.Fatal(err)
		}
		if _, err := up.Get(name); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("deleted upload: %v", err)
		}
	}

	if n, err := st.DeletePrefix(ctx, prefix); err != nil || n != 2 {
		t.Fatalf("delete: %d %v", n, err)
	}
	if objs, err := st.List(ctx, prefix); err != nil || len(objs) != 0 {
		t.Fatalf("after delete: %v %+v", err, objs)
	}
}

// pieces reads a string at most 4 KiB at a time.
type pieces struct{ s string }

func (p *pieces) Read(b []byte) (int, error) {
	if p.s == "" {
		return 0, io.EOF
	}
	n := copy(b[:min(len(b), 4096)], p.s)
	p.s = p.s[n:]
	return n, nil
}
