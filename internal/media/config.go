package media

import (
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
)

// Where proctoring recordings are kept.
const (
	// ProviderFilesystem keeps them as files in a directory on this
	// server. It is the default.
	ProviderFilesystem = "filesystem"
	// ProviderGarage keeps them in a self-hosted Garage cluster, which
	// `invigil --install` can set up.
	ProviderGarage = "garage"
	// ProviderS3 keeps them in an S3 bucket: Amazon S3, or any service or
	// server that speaks the S3 API.
	ProviderS3 = "s3"
	// ProviderR2 keeps them in a Cloudflare R2 bucket.
	ProviderR2 = "r2"
	// ProviderNone turns recordings off.
	ProviderNone = "none"
)

// Providers lists every provider, in the order the settings page shows them.
var Providers = []string{ProviderFilesystem, ProviderGarage, ProviderS3, ProviderR2, ProviderNone}

// DefaultPath is the directory recordings go to with the filesystem
// provider when storage.path is not set.
const DefaultPath = "recordings"

// Default regions: Garage's default s3_region, R2's only region, and the
// region an S3 client signs for when none is given.
const (
	DefaultRegion   = "garage"
	R2Region        = "auto"
	DefaultS3Region = "us-east-1"
)

// StorageConfig says where proctoring recordings (webcam video and
// screenshots) are kept. Every recording passes through the application:
// browsers upload to and play from Invigil, never from the store, so a
// bucket stays private. The keys and token come from the config file,
// INVIGIL_STORAGE__* environment variables or Admin > Settings.
type StorageConfig struct {
	// Provider is "filesystem" (the default), "garage", "s3", "r2" or
	// "none". Left empty, a config with a bucket means "garage", as
	// before there was a choice, and one without means "filesystem".
	Provider string `koanf:"provider"`
	// Path is the filesystem provider's directory. Empty means
	// "recordings" (relative to the working directory).
	Path string `koanf:"path"`
	// Endpoint is the S3 API: Garage's on the private network (such as
	// http://garage:3900), R2's (https://<account id>.r2.cloudflarestorage.com),
	// or for S3 any S3 server's. Empty for s3 means Amazon S3 in Region.
	Endpoint string `koanf:"endpoint"`
	// Region is what requests are signed for. Empty means "garage" for
	// Garage, "auto" for R2 and "us-east-1" for S3.
	Region    string `koanf:"region"`
	Bucket    string `koanf:"bucket"`
	AccessKey string `koanf:"access_key"`
	SecretKey string `koanf:"secret_key"`
	// AdminEndpoint is Garage's admin API, for disk usage and health.
	// Garage only; empty turns those reports off.
	AdminEndpoint string `koanf:"admin_endpoint"`
	// AdminToken is a Garage admin API token. The application only reads
	// with it: give it a token scoped to GetClusterStatus, GetClusterHealth
	// and GetBucketInfo (see docs/deployment.md), never the full admin token.
	AdminToken string `koanf:"admin_token"`
	// MaxSize is how much recordings may take in all, such as "500GiB".
	// Garage enforces it on the bucket (set by setup; empty gives a new
	// bucket 90% of the smallest data disk). For the other providers
	// Invigil enforces it, and empty means no limit beyond the disk's.
	MaxSize string `koanf:"max_size"`
}

// Kind is the provider in effect, lower case, with the default applied.
func (c StorageConfig) Kind() string {
	p := strings.ToLower(strings.TrimSpace(c.Provider))
	if p == "" {
		if c.Bucket != "" {
			return ProviderGarage
		}
		return ProviderFilesystem
	}
	return p
}

// IsBucket reports whether the provider keeps recordings in an S3 bucket.
func (c StorageConfig) IsBucket() bool {
	switch c.Kind() {
	case ProviderGarage, ProviderS3, ProviderR2:
		return true
	}
	return false
}

// Enabled reports whether recordings are to be stored at all.
func (c StorageConfig) Enabled() bool {
	switch k := c.Kind(); {
	case k == ProviderFilesystem:
		return true
	case c.IsBucket():
		return c.Bucket != ""
	}
	return false
}

// Ready reports whether Open has all it needs: a bucket also needs its
// access key, which `invigil --install` may add later.
func (c StorageConfig) Ready() bool {
	return c.Enabled() && (!c.IsBucket() || c.HasKeys())
}

// DiskPath is the filesystem provider's directory.
func (c StorageConfig) DiskPath() string {
	if c.Path == "" {
		return DefaultPath
	}
	return c.Path
}

// HasAdmin reports whether Garage's admin API is configured for usage reports.
func (c StorageConfig) HasAdmin() bool {
	return c.Kind() == ProviderGarage && c.AdminEndpoint != "" && c.AdminToken != ""
}

// HasKeys reports whether the bucket's access key is set.
func (c StorageConfig) HasKeys() bool { return c.AccessKey != "" && c.SecretKey != "" }

// SignRegion is the region requests are signed for.
func (c StorageConfig) SignRegion() string {
	if c.Region != "" {
		return c.Region
	}
	switch c.Kind() {
	case ProviderGarage:
		return DefaultRegion
	case ProviderR2:
		return R2Region
	}
	return DefaultS3Region
}

// Limit is MaxSize in bytes, 0 for none.
func (c StorageConfig) Limit() (int64, error) { return ParseSize(c.MaxSize) }

// Validate checks the configuration, keys included.
func (c StorageConfig) Validate() error {
	if err := c.ValidateEndpoints(); err != nil {
		return err
	}
	if c.Enabled() && c.IsBucket() && !c.HasKeys() {
		return errors.New("storage.access_key and storage.secret_key are required when storage.bucket is set")
	}
	if c.Kind() == ProviderGarage && c.AdminEndpoint != "" && c.AdminToken == "" {
		return errors.New("storage.admin_token is required when storage.admin_endpoint is set")
	}
	return nil
}

// ValidateEndpoints checks everything but the access key and admin token,
// which may come later, from Admin > Settings or `invigil --install`.
//
// An endpoint may use plain http only on a private network: this machine,
// a private IP address, or a one-word host name such as a container's
// ("garage"). Anywhere else it must be https.
func (c StorageConfig) ValidateEndpoints() error {
	if _, err := ParseSize(c.MaxSize); err != nil {
		return fmt.Errorf("storage.max_size: %w", err)
	}
	kind := c.Kind()
	switch kind {
	case ProviderNone:
		return nil
	case ProviderFilesystem:
		// A bucket's settings without a bucket name, and no provider
		// chosen, is a bucket half configured rather than a wish for
		// files on disk.
		if c.Provider == "" && (c.Endpoint != "" || c.AdminEndpoint != "") {
			return errors.New("storage.bucket is required when storage is configured")
		}
		return nil
	case ProviderGarage, ProviderS3, ProviderR2:
	default:
		return fmt.Errorf("storage.provider %q is not supported (use %s)", c.Provider, strings.Join(Providers, ", "))
	}
	if c.Bucket == "" {
		return fmt.Errorf("storage.bucket is required for storage.provider %q", kind)
	}
	switch {
	case c.Endpoint != "":
		if err := checkURL("storage.endpoint", c.Endpoint); err != nil {
			return err
		}
	case kind == ProviderGarage:
		return errors.New("storage.endpoint is required: the URL of Garage's S3 API")
	case kind == ProviderR2:
		return errors.New("storage.endpoint is required: https://<account id>.r2.cloudflarestorage.com")
	}
	if kind != ProviderGarage {
		if c.AdminEndpoint != "" || c.AdminToken != "" {
			return errors.New("storage.admin_endpoint and storage.admin_token are for Garage only")
		}
		return nil
	}
	if c.AdminEndpoint != "" {
		if err := checkURL("storage.admin_endpoint", c.AdminEndpoint); err != nil {
			return err
		}
	}
	return nil
}

// checkURL checks an endpoint: https, or http to this machine or a private
// address.
func checkURL(name, raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		return fmt.Errorf("%s %q is not a URL", name, raw)
	}
	if u.Scheme == "https" {
		return nil
	}
	if u.Scheme == "http" {
		host := u.Hostname()
		ip := net.ParseIP(host)
		if host == "localhost" || ip != nil && ip.IsLoopback() {
			return nil
		}
		// A private address, a single-label name (a container), or a name
		// under .internal, the suffix reserved for private networks
		// (garage.railway.internal, ip-10-0-0-5.ec2.internal).
		if ip != nil && ip.IsPrivate() || ip == nil && (!strings.Contains(host, ".") || strings.HasSuffix(strings.ToLower(host), ".internal")) {
			return nil
		}
	}
	return fmt.Errorf("%s must use https, or http only to this machine or a private address", name)
}
