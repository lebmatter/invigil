package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeAdmin answers Garage's admin API with canned JSON.
func fakeAdmin(t *testing.T, answers map[string]string) *Admin {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer read-token" {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"code":"Forbidden","message":"bad token"}`))
			return
		}
		fn := strings.TrimPrefix(r.URL.Path, "/v2/")
		body, ok := answers[fn]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"code":"NoSuchBucket","message":"no such bucket"}`))
			return
		}
		if fn == "GetBucketInfo" && r.URL.Query().Get("globalAlias") != "recordings" {
			t.Errorf("bucket asked for: %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return NewAdmin(srv.URL+"/", "read-token")
}

func TestUsage(t *testing.T) {
	a := fakeAdmin(t, map[string]string{
		"GetClusterHealth": `{"status":"degraded","storageNodes":3,"storageNodesUp":2}`,
		"GetClusterStatus": `{"layoutVersion":2,"nodes":[
			{"id":"aaaaaaaaaaaaaaaaaaaaaaaa","hostname":"g1","isUp":true,"role":{"zone":"z1","capacity":100,"tags":[]},
			 "dataPartition":{"available":40,"total":100},"metadataPartition":{"available":9,"total":10}},
			{"id":"bbbbbbbbbbbbbbbbbbbbbbbb","hostname":"g2","isUp":true,"role":{"zone":"z2","capacity":100,"tags":[]},
			 "dataPartition":{"available":25,"total":100}},
			{"id":"cccccccccccccccccccccccc","isUp":false,"role":{"zone":"z3","capacity":100,"tags":[]},
			 "dataPartition":{"available":1,"total":100}},
			{"id":"dddddddddddddddddddddddd","isUp":true,"role":{"zone":"z1","capacity":null,"tags":[]}},
			{"id":"eeeeeeeeeeeeeeeeeeeeeeee","isUp":true,"role":null}]}`,
		"GetBucketInfo": `{"id":"b1","globalAliases":["recordings"],"objects":12,"bytes":3456,"quotas":{"maxSize":1000000,"maxObjects":null}}`,
	})
	g := &Bucket{bucket: "recordings", admin: a}
	u, err := g.Usage(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	// Gateway nodes and nodes without a role store nothing; a node that is
	// down does not count for free space.
	if u.Health != "degraded" || u.StorageNodesUp != 2 || u.BucketBytes != 3456 || u.BucketObjects != 12 ||
		u.QuotaBytes == nil || *u.QuotaBytes != 1000000 || u.QuotaObjects != nil || u.FreeBytes != 25 || len(u.Nodes) != 3 {
		b, _ := json.Marshal(u)
		t.Fatalf("usage: %s", b)
	}
	if n := u.Nodes[0]; n.ID != "aaaaaaaaaaaaaaaa" || n.Hostname != "g1" || n.Zone != "z1" || n.MetaAvailable != 9 {
		t.Fatalf("node: %+v", n)
	}
	if u.Nodes[2].Up {
		t.Fatal("a node that is down is reported up")
	}

	// Without the admin API there is no report.
	if _, err := (&Bucket{bucket: "recordings"}).Usage(context.Background()); err != ErrNoAdmin {
		t.Fatalf("usage without admin API: %v", err)
	}
	// Errors carry Garage's message, and not-found is told apart.
	_, err = (&Bucket{bucket: "other", admin: fakeAdmin(t, map[string]string{
		"GetClusterHealth": `{"status":"healthy"}`, "GetClusterStatus": `{"nodes":[]}`,
	})}).Usage(context.Background())
	if !isNotFound(err) || !strings.Contains(err.Error(), "no such bucket") {
		t.Fatalf("missing bucket: %v", err)
	}
	bad := NewAdmin(strings.TrimSuffix(a.base, "/"), "wrong-token")
	if _, err := bad.ClusterHealth(context.Background()); err == nil || isNotFound(err) || !strings.Contains(err.Error(), "403") {
		t.Fatalf("wrong token: %v", err)
	}
	// The token never appears in an error.
	if _, err := NewAdmin("http://127.0.0.1:1", "secret-token-x").ClusterHealth(context.Background()); err == nil || strings.Contains(err.Error(), "secret-token-x") {
		t.Fatalf("unreachable admin API: %v", err)
	}
}
