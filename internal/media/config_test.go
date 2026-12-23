package media

import (
	"strings"
	"testing"
)

func TestStorageConfigKind(t *testing.T) {
	for _, tc := range []struct {
		cfg                    StorageConfig
		kind                   string
		bucket, enabled, ready bool
		region                 string
	}{
		// Nothing chosen: files on this server.
		{StorageConfig{}, ProviderFilesystem, false, true, true, DefaultS3Region},
		// A bucket and no provider: Garage, as before providers existed.
		{StorageConfig{Bucket: "b"}, ProviderGarage, true, true, false, DefaultRegion},
		{StorageConfig{Bucket: "b", AccessKey: "k", SecretKey: "s"}, ProviderGarage, true, true, true, DefaultRegion},
		{StorageConfig{Provider: " S3 ", Bucket: "b", AccessKey: "k", SecretKey: "s"}, ProviderS3, true, true, true, DefaultS3Region},
		{StorageConfig{Provider: "s3", Region: "ap-south-1", Bucket: "b"}, ProviderS3, true, true, false, "ap-south-1"},
		{StorageConfig{Provider: "r2", Bucket: "b"}, ProviderR2, true, true, false, R2Region},
		{StorageConfig{Provider: "r2"}, ProviderR2, true, false, false, R2Region},
		{StorageConfig{Provider: "none", Bucket: "b"}, ProviderNone, false, false, false, DefaultS3Region},
		{StorageConfig{Provider: "filesystem", Bucket: "b"}, ProviderFilesystem, false, true, true, DefaultS3Region},
	} {
		c := tc.cfg
		if c.Kind() != tc.kind || c.IsBucket() != tc.bucket || c.Enabled() != tc.enabled || c.Ready() != tc.ready || c.SignRegion() != tc.region {
			t.Errorf("%+v: kind %q bucket %v enabled %v ready %v region %q; want %q %v %v %v %q",
				c, c.Kind(), c.IsBucket(), c.Enabled(), c.Ready(), c.SignRegion(), tc.kind, tc.bucket, tc.enabled, tc.ready, tc.region)
		}
	}
	if (StorageConfig{}).DiskPath() != DefaultPath || (StorageConfig{Path: "/srv/rec"}).DiskPath() != "/srv/rec" {
		t.Fatal("DiskPath is wrong")
	}
	if !(StorageConfig{Bucket: "b", AdminEndpoint: "http://g:3903", AdminToken: "t"}).HasAdmin() ||
		(StorageConfig{Provider: "s3", Bucket: "b", AdminEndpoint: "http://g:3903", AdminToken: "t"}).HasAdmin() {
		t.Fatal("HasAdmin is wrong")
	}
}

func TestStorageConfigValidate(t *testing.T) {
	garage := StorageConfig{Endpoint: "https://s3.garage.example.com", Bucket: "b", AccessKey: "k", SecretKey: "s"}
	s3 := StorageConfig{Provider: "s3", Region: "ap-south-1", Bucket: "b", AccessKey: "k", SecretKey: "s"}
	r2 := StorageConfig{Provider: "r2", Endpoint: "https://0123abcd.r2.cloudflarestorage.com", Bucket: "b", AccessKey: "k", SecretKey: "s"}
	for _, tc := range []struct {
		name    string
		base    StorageConfig
		mutate  func(*StorageConfig)
		wantErr string
	}{
		{"filesystem by default", StorageConfig{}, func(*StorageConfig) {}, ""},
		{"filesystem with a limit", StorageConfig{Provider: "filesystem", Path: "/srv/rec", MaxSize: "20GiB"}, func(*StorageConfig) {}, ""},
		{"filesystem with a bad limit", StorageConfig{MaxSize: "lots"}, func(*StorageConfig) {}, "storage.max_size"},
		{"filesystem keeps bucket settings it does not use", StorageConfig{Provider: "filesystem", Endpoint: "http://garage:3900"}, func(*StorageConfig) {}, ""},
		{"none", StorageConfig{Provider: "none", Endpoint: "nonsense"}, func(*StorageConfig) {}, ""},
		{"unknown provider", StorageConfig{Provider: "ftp"}, func(*StorageConfig) {}, `storage.provider "ftp" is not supported`},

		{"garage complete", garage, func(*StorageConfig) {}, ""},
		{"garage local over http", garage, func(c *StorageConfig) { c.Endpoint = "http://127.0.0.1:3900" }, ""},
		{"garage localhost over http", garage, func(c *StorageConfig) { c.Endpoint = "http://localhost:3900" }, ""},
		{"garage container over http", garage, func(c *StorageConfig) { c.Endpoint = "http://garage:3900" }, ""},
		{"garage private ip over http", garage, func(c *StorageConfig) { c.Endpoint = "http://10.0.0.5:3900" }, ""},
		{"garage private network name over http", garage, func(c *StorageConfig) { c.Endpoint = "http://garage.railway.internal:3900" }, ""},
		{"garage private ipv6 over http", garage, func(c *StorageConfig) { c.Endpoint = "http://[fd12::5]:3900" }, ""},
		{"internal only as a suffix", garage, func(c *StorageConfig) { c.Endpoint = "http://internal.example.com" }, "must use https"},
		{"lookalike suffix", garage, func(c *StorageConfig) { c.Endpoint = "http://garage.notinternal" }, "must use https"},
		{"garage without keys", garage, func(c *StorageConfig) { c.SecretKey = "" }, "access_key and storage.secret_key"},
		{"garage without endpoint", garage, func(c *StorageConfig) { c.Endpoint = "" }, "endpoint is required"},
		{"endpoint without bucket or provider", garage, func(c *StorageConfig) { c.Bucket = "" }, "bucket is required"},
		{"garage named, no bucket", garage, func(c *StorageConfig) { c.Provider, c.Bucket = "garage", "" }, "bucket is required"},
		{"plain http to a remote host", garage, func(c *StorageConfig) { c.Endpoint = "http://storage.example.com" }, "must use https"},
		{"credentials in the url", garage, func(c *StorageConfig) { c.Endpoint = "https://u:p@storage.example.com" }, "is not a URL"},
		{"other scheme", garage, func(c *StorageConfig) { c.Endpoint = "ftp://127.0.0.1" }, "must use https"},
		{"not a url", garage, func(c *StorageConfig) { c.Endpoint = "storage" }, "is not a URL"},
		{"garage admin api", garage, func(c *StorageConfig) { c.AdminEndpoint, c.AdminToken = "http://garage:3903", "t" }, ""},
		{"garage admin api without token", garage, func(c *StorageConfig) { c.AdminEndpoint = "http://garage:3903" }, "admin_token is required"},
		{"garage admin api over the internet", garage, func(c *StorageConfig) { c.AdminEndpoint, c.AdminToken = "http://admin.example.com", "t" }, "admin_endpoint must use https"},

		{"s3 on amazon", s3, func(*StorageConfig) {}, ""},
		{"s3 without a region signs for us-east-1", s3, func(c *StorageConfig) { c.Region = "" }, ""},
		{"s3-compatible server", s3, func(c *StorageConfig) { c.Endpoint = "https://minio.example.com" }, ""},
		{"s3 server on the private network", s3, func(c *StorageConfig) { c.Endpoint = "http://minio:9000" }, ""},
		{"s3 over plain http to the internet", s3, func(c *StorageConfig) { c.Endpoint = "http://s3.example.com" }, "must use https"},
		{"s3 without bucket", s3, func(c *StorageConfig) { c.Bucket = "" }, `bucket is required for storage.provider "s3"`},
		{"s3 without keys", s3, func(c *StorageConfig) { c.AccessKey = "" }, "access_key"},
		{"s3 with a garage admin api", s3, func(c *StorageConfig) { c.AdminEndpoint = "http://garage:3903" }, "for Garage only"},
		{"s3 with a limit", s3, func(c *StorageConfig) { c.MaxSize = "2TiB" }, ""},

		{"r2", r2, func(*StorageConfig) {}, ""},
		{"r2 without endpoint", r2, func(c *StorageConfig) { c.Endpoint = "" }, "r2.cloudflarestorage.com"},
		{"r2 with a garage token", r2, func(c *StorageConfig) { c.AdminToken = "t" }, "for Garage only"},
	} {
		cfg := tc.base
		tc.mutate(&cfg)
		err := cfg.Validate()
		switch {
		case tc.wantErr == "" && err != nil:
			t.Errorf("%s: unexpected error %v", tc.name, err)
		case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
			t.Errorf("%s: error %v, want one mentioning %q", tc.name, err, tc.wantErr)
		}
	}

	// The keys may come later, from setup or the settings page.
	noKeys := garage
	noKeys.AccessKey, noKeys.SecretKey = "", ""
	if err := noKeys.ValidateEndpoints(); err != nil || noKeys.HasKeys() {
		t.Fatalf("ValidateEndpoints without keys: %v", err)
	}
	if _, err := NewBucket(StorageConfig{}); err == nil {
		t.Fatal("NewBucket accepted the filesystem provider")
	}
	if _, err := NewBucket(noKeys); err == nil {
		t.Fatal("NewBucket accepted a config without keys")
	}
	bad := garage
	bad.Endpoint = "http://storage.example.com"
	if _, err := NewBucket(bad); err == nil {
		t.Fatal("NewBucket accepted a plain-http remote endpoint")
	}
}

func TestOpen(t *testing.T) {
	dir := t.TempDir() + "/rec"
	st, err := Open(StorageConfig{Path: dir, MaxSize: "1GiB"})
	if err != nil {
		t.Fatal(err)
	}
	d, ok := st.(*Disk)
	if !ok || d.Dir() != dir || d.SizeLimit() != 1<<30 || d.Provider() != "filesystem" {
		t.Fatalf("Open made %#v", st)
	}
	if st, err := Open(StorageConfig{Provider: "none"}); st != nil || err != nil {
		t.Fatalf("none: %v, %v", st, err)
	}
	for _, tc := range []struct {
		cfg      StorageConfig
		provider string
		limit    int64
	}{
		{StorageConfig{Bucket: "b", Endpoint: "http://garage:3900", AccessKey: "k", SecretKey: "s", MaxSize: "5GiB"}, "garage", 0},
		{StorageConfig{Provider: "s3", Bucket: "b", AccessKey: "k", SecretKey: "s", MaxSize: "5GiB"}, "s3", 5 << 30},
		{StorageConfig{Provider: "r2", Endpoint: "https://a.r2.cloudflarestorage.com", Bucket: "b", AccessKey: "k", SecretKey: "s"}, "r2", 0},
	} {
		st, err := Open(tc.cfg)
		if err != nil {
			t.Fatalf("%s: %v", tc.provider, err)
		}
		b, ok := st.(*Bucket)
		// Garage enforces its own quota; Invigil keeps to the others'.
		if !ok || b.Provider() != tc.provider || b.SizeLimit() != tc.limit || b.ReportsUsage() {
			t.Fatalf("%s: Open made %#v", tc.provider, st)
		}
		if b.Uploads().Provider() != tc.provider {
			t.Fatalf("%s: uploads provider %q", tc.provider, b.Uploads().Provider())
		}
	}
	if _, err := Open(StorageConfig{Provider: "s3"}); err == nil {
		t.Fatal("Open accepted s3 without a bucket")
	}
	if st, err := Open(StorageConfig{Provider: "ftp"}); err == nil || st != nil {
		t.Fatal("Open accepted an unknown provider")
	}
}
