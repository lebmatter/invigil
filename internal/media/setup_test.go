package media

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGarage is a Garage admin API that keeps state, enough for Setup.
type fakeGarage struct {
	mu      sync.Mutex
	disks   []int64 // each node's data disk
	laidOut bool
	bucket  *BucketInfo
	keys    map[string]Perms
	tokens  []string
	calls   []string
	// down answers every call 503 this many times first.
	down int
}

func (f *fakeGarage) status() ClusterStatus {
	var st ClusterStatus
	for i, d := range f.disks {
		n := Node{ID: strings.Repeat(string(rune('a'+i)), 32), IsUp: true, DataPartition: &Space{Available: d, Total: d}}
		if f.laidOut {
			c := d
			n.Role = &NodeRole{Zone: "dc1", Capacity: &c}
		}
		st.Nodes = append(st.Nodes, n)
	}
	return st
}

func (f *fakeGarage) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer full-token" {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"code":"Forbidden","message":"bad token"}`))
		return
	}
	if f.down > 0 {
		f.down--
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	fn := strings.TrimPrefix(r.URL.Path, "/v2/")
	f.calls = append(f.calls, fn)
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	reply := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	missing := func(code string) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"code":"` + code + `","message":"not found"}`))
	}
	switch fn {
	case "GetClusterHealth":
		reply(map[string]any{"status": "healthy"})
	case "GetClusterStatus":
		reply(f.status())
	case "GetClusterLayout":
		roles := []map[string]any{}
		if f.laidOut {
			for _, n := range f.status().Nodes {
				roles = append(roles, map[string]any{"id": n.ID})
			}
		}
		reply(map[string]any{"version": 1, "roles": roles})
	case "UpdateClusterLayout":
		reply(map[string]any{})
	case "ApplyClusterLayout":
		f.laidOut = true
		reply(map[string]any{})
	case "GetBucketInfo":
		if f.bucket == nil {
			missing("NoSuchBucket")
			return
		}
		reply(f.bucket)
	case "CreateBucket":
		f.bucket = &BucketInfo{ID: "bucket-1", GlobalAliases: []string{body["globalAlias"].(string)}}
		reply(f.bucket)
	case "GetKeyInfo":
		if _, ok := f.keys[r.URL.Query().Get("id")]; !ok {
			missing("NoSuchAccessKey")
			return
		}
		reply(map[string]any{})
	case "CreateKey":
		id := "GK" + strings.Repeat("1", len(f.keys)+1)
		f.keys[id] = Perms{}
		reply(map[string]any{"accessKeyId": id, "secretAccessKey": "secret-" + id})
	case "AllowBucketKey", "DenyBucketKey":
		id := body["accessKeyId"].(string)
		p := body["permissions"].(map[string]any)
		k := f.keys[id]
		on := fn == "AllowBucketKey"
		if p["read"] == true {
			k.Read = on
		}
		if p["write"] == true {
			k.Write = on
		}
		if p["owner"] == true {
			k.Owner = on
		}
		f.keys[id] = k
		reply(map[string]any{})
	case "UpdateBucket":
		if q, ok := body["quotas"].(map[string]any); ok {
			n := int64(q["maxSize"].(float64))
			f.bucket.Quotas.MaxSize = &n
		}
		reply(f.bucket)
	case "ListAdminTokens":
		list := []map[string]any{}
		for i, n := range f.tokens {
			list = append(list, map[string]any{"id": string(rune('0' + i)), "name": n})
		}
		reply(list)
	case "DeleteAdminToken":
		f.tokens = nil
		reply(map[string]any{})
	case "CreateAdminToken":
		f.tokens = append(f.tokens, body["name"].(string))
		reply(map[string]any{"secretToken": "monitor-secret"})
	default:
		w.WriteHeader(http.StatusNotImplemented)
	}
}

func newFakeGarage(t *testing.T, disks ...int64) (*fakeGarage, *Admin) {
	t.Helper()
	f := &fakeGarage{disks: disks, keys: map[string]Perms{}}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, NewAdmin(srv.URL, "full-token")
}

// A fresh one-node Garage is made ready with no options: laid out, a
// bucket with 90% of the disk as its limit, a read-write key, a monitor
// token. Running again changes nothing that is right.
func TestSetupOneNode(t *testing.T) {
	f, a := newFakeGarage(t, 1000)
	ctx := context.Background()
	res, err := Setup(ctx, a, SetupOptions{Bucket: "recordings", MonitorTokenName: "invigil-monitor", NewMonitorToken: true})
	if err != nil {
		t.Fatal(err)
	}
	if !f.laidOut || f.bucket == nil || f.bucket.Quotas.MaxSize == nil || *f.bucket.Quotas.MaxSize != 900 {
		t.Fatalf("layout %v, bucket %+v", f.laidOut, f.bucket)
	}
	if res.AccessKeyID == "" || res.SecretKey == "" || res.MonitorToken != "monitor-secret" {
		t.Fatalf("result: %+v", res)
	}
	if k := f.keys[res.AccessKeyID]; !k.Read || !k.Write || k.Owner {
		t.Fatalf("key permissions: %+v", k)
	}

	// An admin raises the limit; setup again keeps it and the key.
	big := int64(950)
	f.bucket.Quotas.MaxSize = &big
	again, err := Setup(ctx, a, SetupOptions{Bucket: "recordings", AccessKeyID: res.AccessKeyID, MonitorTokenName: "invigil-monitor"})
	if err != nil {
		t.Fatal(err)
	}
	if again.SecretKey != "" || again.AccessKeyID != res.AccessKeyID || len(f.keys) != 1 || *f.bucket.Quotas.MaxSize != 950 {
		t.Fatalf("second run: %+v, keys %v, limit %d", again, f.keys, *f.bucket.Quotas.MaxSize)
	}
	// A limit given in the config wins.
	if _, err := Setup(ctx, a, SetupOptions{Bucket: "recordings", AccessKeyID: res.AccessKeyID, MaxSize: 500}); err != nil {
		t.Fatal(err)
	}
	if *f.bucket.Quotas.MaxSize != 500 {
		t.Fatalf("limit %d", *f.bucket.Quotas.MaxSize)
	}
}

// A cluster of several nodes is laid out by its operator; once it is, the
// default limit follows the smallest disk.
func TestSetupSeveralNodes(t *testing.T) {
	f, a := newFakeGarage(t, 1000, 600, 800)
	ctx := context.Background()
	_, err := Setup(ctx, a, SetupOptions{Bucket: "recordings"})
	if err == nil || !strings.Contains(err.Error(), "garage layout assign") || f.bucket != nil {
		t.Fatalf("unlaid cluster: %v, bucket %+v", err, f.bucket)
	}
	f.laidOut = true
	if _, err := Setup(ctx, a, SetupOptions{Bucket: "recordings"}); err != nil {
		t.Fatal(err)
	}
	if *f.bucket.Quotas.MaxSize != 540 {
		t.Fatalf("limit %d", *f.bucket.Quotas.MaxSize)
	}
}

func TestWaitReady(t *testing.T) {
	waitStep = 10 * time.Millisecond
	t.Cleanup(func() { waitStep = 2 * time.Second })

	// Still starting: answers after a few tries.
	f, a := newFakeGarage(t, 1000)
	f.down = 3
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := WaitReady(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	// A wrong token ends the wait at once.
	start := time.Now()
	err := WaitReady(ctx, NewAdmin(a.base, "wrong"), nil)
	if err == nil || !strings.Contains(err.Error(), "refused the admin token") || time.Since(start) > time.Second {
		t.Fatalf("wrong token: %v after %v", err, time.Since(start))
	}
	// Never up: gives up when the context ends.
	f.down = 1 << 30
	short, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	if err := WaitReady(short, a, nil); err == nil || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("never up: %v", err)
	}
}
