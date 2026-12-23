package media

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/lebmatter/invigil/models"
)

// TestGarageLive runs against a real, empty Garage: the checks that a fake
// cannot make, such as that streamed uploads, Range reads, the size limit
// and the narrow permissions work as Garage implements them.
// It is skipped unless INVIGIL_TEST_GARAGE_S3 (the S3 API URL),
// INVIGIL_TEST_GARAGE_ADMIN (the admin API URL) and
// INVIGIL_TEST_GARAGE_TOKEN (a full admin token) are set, e.g.:
//
//	podman run -d --name garage-test -p 127.0.0.1:13900:3900 -p 127.0.0.1:13903:3903 \
//	  -e GARAGE_RPC_SECRET=$(openssl rand -hex 32) -e GARAGE_ADMIN_TOKEN=test-token \
//	  -v ./dev/garage.toml:/etc/garage.toml:ro,z docker.io/dxflrs/garage:v2.6.0
//	INVIGIL_TEST_GARAGE_S3=http://127.0.0.1:13900 INVIGIL_TEST_GARAGE_ADMIN=http://127.0.0.1:13903 \
//	  INVIGIL_TEST_GARAGE_TOKEN=test-token go test ./internal/media -run Live -v
//
// Mount the config with ":z", the shared SELinux label: ":Z" would take
// the file from the development stack's Garage, which could then not
// restart.
func TestGarageLive(t *testing.T) {
	s3URL, adminURL, token := os.Getenv("INVIGIL_TEST_GARAGE_S3"), os.Getenv("INVIGIL_TEST_GARAGE_ADMIN"), os.Getenv("INVIGIL_TEST_GARAGE_TOKEN")
	if s3URL == "" || adminURL == "" || token == "" {
		t.Skip("no Garage to test against (INVIGIL_TEST_GARAGE_*)")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const limit = 64 << 10
	admin := NewAdmin(adminURL, token)
	bucketName := "invigil-live-" + time.Now().Format("150405")

	setup := func(key string) *SetupResult {
		t.Helper()
		res, err := Setup(ctx, admin, SetupOptions{
			Bucket: bucketName, MaxSize: limit,
			AccessKeyID: key, MonitorTokenName: "invigil-live-monitor", NewMonitorToken: key == "",
			Logf: t.Logf,
		})
		if err != nil {
			t.Fatalf("setup: %v", err)
		}
		return res
	}
	res := setup("")
	if res.AccessKeyID == "" || res.SecretKey == "" || res.MonitorToken == "" {
		t.Fatalf("setup made %+v", res)
	}
	// Running it again keeps the key and makes nothing new.
	if again := setup(res.AccessKeyID); again.AccessKeyID != res.AccessKeyID || again.SecretKey != "" || again.MonitorToken != "" {
		t.Fatalf("second setup: %+v", again)
	}

	g, err := NewBucket(StorageConfig{
		Endpoint: s3URL, Bucket: bucketName, AccessKey: res.AccessKeyID, SecretKey: res.SecretKey,
		AdminEndpoint: adminURL, AdminToken: res.MonitorToken,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := g.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	// A stream of unknown origin goes in without being hashed first.
	if err := g.Put(ctx, "sub1/1-a.webm", "video/webm", 4, io.MultiReader(strings.NewReader("we"), strings.NewReader("bm"))); err != nil {
		t.Fatalf("streamed upload: %v", err)
	}
	// The bucket's size limit holds.
	big := strings.Repeat("x", limit+1)
	if err := g.Put(ctx, "sub1/2-a.webm", "video/webm", int64(len(big)), strings.NewReader(big)); err == nil {
		t.Fatal("an upload over the bucket's size limit was accepted")
	}

	// Playback seeks with Range.
	obj, err := g.Get(ctx, "sub1/1-a.webm", "bytes=1-2")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(obj.Body)
	obj.Body.Close()
	if string(body) != "eb" || obj.ContentRange != "bytes 1-2/4" || obj.ContentType != "video/webm" {
		t.Fatalf("range read: %q %+v", body, obj)
	}
	if _, err := g.Get(ctx, "sub1/1-a.webm", "bytes=10-20"); !errors.Is(err, models.ErrBadRange) {
		t.Fatalf("unsatisfiable range: %v", err)
	}
	if _, err := g.Get(ctx, "sub1/none.webm", ""); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing object: %v", err)
	}

	// Nobody reads without the key.
	r, err := http.Get(strings.TrimRight(s3URL, "/") + "/" + bucketName + "/sub1/1-a.webm")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode < 400 {
		t.Fatalf("anonymous read: %d", r.StatusCode)
	}

	// No browser may use the bucket: no CORS at all.
	req, _ := http.NewRequestWithContext(ctx, http.MethodOptions, strings.TrimRight(s3URL, "/")+"/"+bucketName+"/sub1/5-a.webm", nil)
	req.Header.Set("Origin", "https://exams.example.test")
	req.Header.Set("Access-Control-Request-Method", "PUT")
	r, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if r.StatusCode == http.StatusOK {
		t.Fatal("CORS preflight allowed")
	}

	// The application's key cannot change the bucket.
	_, err = g.client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(bucketName),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
			AllowedMethods: []string{"PUT"}, AllowedOrigins: []string{"*"},
		}}},
	})
	if err == nil {
		t.Fatal("the application's key changed the bucket's CORS")
	}

	// Usage, with the read-only token.
	u, err := g.Usage(ctx)
	if err != nil {
		t.Fatalf("usage: %v", err)
	}
	if u.Health == "" || u.BucketObjects != 1 || u.QuotaBytes == nil || *u.QuotaBytes != limit || len(u.Nodes) != 1 || u.FreeBytes <= 0 {
		t.Fatalf("usage: %+v", u)
	}
	// ... which can do nothing else.
	ro := NewAdmin(adminURL, res.MonitorToken)
	if err := ro.call(ctx, http.MethodPost, "CreateBucket", nil, map[string]any{"globalAlias": bucketName + "-x"}, nil); err == nil {
		t.Fatal("the read-only token made a bucket")
	}

	if n, err := g.DeletePrefix(ctx, "sub1/"); err != nil || n != 1 {
		t.Fatalf("delete: %d, %v", n, err)
	}
}
