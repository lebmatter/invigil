package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"

	"github.com/lebmatter/invigil/models"
)

// GarageConfig describes the Garage cluster that holds proctoring
// recordings (and, with uploads.provider "garage", studio images). Garage
// speaks the S3 protocol, so the application talks to it with an S3 client;
// no AWS or Cloudflare service is involved. Garage stays on a private
// network: browsers never reach it, every recording passes through the
// application. The keys and token come from the config file,
// INVIGIL_STORAGE__* environment variables or Admin > Settings.
type GarageConfig struct {
	// Endpoint is Garage's S3 API on the private network, such as
	// http://garage:3900.
	Endpoint string `koanf:"endpoint"`
	// Region is Garage's s3_region. Empty means "garage", its default.
	Region    string `koanf:"region"`
	Bucket    string `koanf:"bucket"`
	AccessKey string `koanf:"access_key"`
	SecretKey string `koanf:"secret_key"`
	// AdminEndpoint is Garage's admin API, for disk usage and health.
	// Empty turns those reports off.
	AdminEndpoint string `koanf:"admin_endpoint"`
	// AdminToken is an admin API token. The application only reads with
	// it: give it a token scoped to GetClusterStatus, GetClusterHealth and
	// GetBucketInfo (see docs/deployment.md), never the full admin token.
	AdminToken string `koanf:"admin_token"`
	// MaxSize is the bucket's hard size limit, such as "500GiB", set by
	// setup. Empty gives a new bucket 90% of the smallest data disk and
	// leaves an existing limit alone.
	MaxSize string `koanf:"max_size"`
}

// DefaultRegion is Garage's default s3_region.
const DefaultRegion = "garage"

// Enabled reports whether a bucket is configured.
func (c GarageConfig) Enabled() bool { return c.Bucket != "" }

// HasAdmin reports whether the admin API is configured for usage reports.
func (c GarageConfig) HasAdmin() bool { return c.AdminEndpoint != "" && c.AdminToken != "" }

func (c GarageConfig) region() string {
	if c.Region == "" {
		return DefaultRegion
	}
	return c.Region
}

// Validate checks a configured bucket, keys included.
func (c GarageConfig) Validate() error {
	if c.Enabled() && (c.AccessKey == "" || c.SecretKey == "") {
		return errors.New("storage.access_key and storage.secret_key are required when storage.bucket is set")
	}
	if c.AdminEndpoint != "" && c.AdminToken == "" {
		return errors.New("storage.admin_token is required when storage.admin_endpoint is set")
	}
	return c.ValidateEndpoints()
}

// HasKeys reports whether the bucket's access key is set.
func (c GarageConfig) HasKeys() bool { return c.AccessKey != "" && c.SecretKey != "" }

// ValidateEndpoints checks everything but the access key and admin token,
// which may come later, from Admin > Settings or `invigil --install`.
//
// Garage's endpoints may use plain http only on a private network: this
// machine, a private IP address, or a one-word host name such as a
// container's ("garage"). Anywhere else they must be https.
func (c GarageConfig) ValidateEndpoints() error {
	if !c.Enabled() {
		if c.AdminEndpoint != "" || c.Endpoint != "" {
			return errors.New("storage.bucket is required when storage is configured")
		}
		return nil
	}
	if c.Endpoint == "" {
		return errors.New("storage.endpoint is required: the URL of Garage's S3 API")
	}
	if err := checkURL("storage.endpoint", c.Endpoint, true); err != nil {
		return err
	}
	if c.AdminEndpoint != "" {
		if err := checkURL("storage.admin_endpoint", c.AdminEndpoint, true); err != nil {
			return err
		}
	}
	if _, err := ParseSize(c.MaxSize); err != nil {
		return fmt.Errorf("storage.max_size: %w", err)
	}
	return nil
}

// checkURL checks an endpoint: https, or http to this machine or a private
// address.
func checkURL(name, raw string, _ bool) error {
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

// maxListed bounds how many objects one List call returns.
const maxListed = 20000

// Garage is the recordings bucket. Recordings pass through the
// application on their way in (Put) and out (Get).
type Garage struct {
	bucket string
	client *s3.Client
	admin  *Admin
}

func newS3Client(endpoint, region, access, secret string) *s3.Client {
	return s3.New(s3.Options{
		Region:       region,
		Credentials:  credentials.NewStaticCredentialsProvider(access, secret, ""),
		UsePathStyle: true,
		// A recording streams for as long as the browser sends or reads
		// it; the request's context bounds it.
		HTTPClient:   &http.Client{Timeout: 10 * time.Minute, Transport: storageTransport()},
		BaseEndpoint: aws.String(strings.TrimRight(endpoint, "/")),
		// Checksums only where the API demands them: Garage does not need
		// the optional ones.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	})
}

// storageIdleConns is how many connections to Garage are kept open
// between requests. Go's default keeps 2 per host, so with hundreds of
// uploads streaming at once nearly every one would open a new connection
// and close it after; keeping as many as run at once lets them be reused.
const storageIdleConns = 2048

func storageTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = storageIdleConns
	t.MaxIdleConnsPerHost = storageIdleConns
	t.IdleConnTimeout = 90 * time.Second
	return t
}

// NewGarage returns a client for the configured bucket. It makes no request.
func NewGarage(cfg GarageConfig) (*Garage, error) {
	if !cfg.Enabled() {
		return nil, errors.New("media: storage bucket is not configured")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	g := &Garage{bucket: cfg.Bucket, client: newS3Client(cfg.Endpoint, cfg.region(), cfg.AccessKey, cfg.SecretKey)}
	if cfg.HasAdmin() {
		g.admin = NewAdmin(cfg.AdminEndpoint, cfg.AdminToken)
	}
	return g, nil
}

// Put streams one object of exactly size bytes into the bucket. The body
// is not hashed for the signature (it is a stream, read once); the
// application has checked its size and kind, and Garage is on a private
// network.
func (s *Garage) Put(ctx context.Context, key, contentType string, size int64, body io.Reader) error {
	_, err := s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		Body:          body,
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithAPIOptions(v4.SwapComputePayloadSHA256ForUnsignedPayloadMiddleware))
	if err != nil {
		return fmt.Errorf("media: storing %q: %w", key, err)
	}
	return nil
}

// Get opens one object, or the part of it that byteRange (an HTTP Range
// header, or empty) asks for. A missing object is fs.ErrNotExist. The
// caller closes the body.
func (s *Garage) Get(ctx context.Context, key, byteRange string) (*models.MediaObject, error) {
	in := &s3.GetObjectInput{Bucket: aws.String(s.bucket), Key: aws.String(key)}
	if byteRange != "" {
		in.Range = aws.String(byteRange)
	}
	res, err := s.client.GetObject(ctx, in)
	if err != nil {
		var missing *types.NoSuchKey
		var api smithy.APIError
		switch {
		case errors.As(err, &missing):
			return nil, fmt.Errorf("media: %q: %w", key, fs.ErrNotExist)
		case errors.As(err, &api) && api.ErrorCode() == "InvalidRange":
			return nil, models.ErrBadRange
		}
		return nil, fmt.Errorf("media: reading %q: %w", key, err)
	}
	return &models.MediaObject{
		Body:         res.Body,
		Length:       aws.ToInt64(res.ContentLength),
		ContentType:  aws.ToString(res.ContentType),
		ContentRange: aws.ToString(res.ContentRange),
		Modified:     aws.ToTime(res.LastModified),
	}, nil
}

// List returns the objects under a key prefix, in key order.
func (s *Garage) List(ctx context.Context, prefix string) ([]models.StoredObject, error) {
	var out []models.StoredObject
	p := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	for p.HasMorePages() && len(out) < maxListed {
		page, err := p.NextPage(ctx)
		if err != nil {
			return nil, fmt.Errorf("media: listing %q: %w", prefix, err)
		}
		for _, o := range page.Contents {
			out = append(out, models.StoredObject{
				Key:      aws.ToString(o.Key),
				Size:     aws.ToInt64(o.Size),
				Modified: aws.ToTime(o.LastModified),
			})
		}
	}
	return out, nil
}

// DeletePrefix removes every object under a key prefix and returns how
// many it removed. An empty prefix is refused: it would empty the bucket.
func (s *Garage) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	if strings.Trim(prefix, "/") == "" {
		return 0, errors.New("media: refusing to delete with an empty prefix")
	}
	deleted := 0
	for {
		objs, err := s.List(ctx, prefix)
		if err != nil || len(objs) == 0 {
			return deleted, err
		}
		for len(objs) > 0 {
			n := min(len(objs), 1000)
			ids := make([]types.ObjectIdentifier, n)
			for i, o := range objs[:n] {
				ids[i] = types.ObjectIdentifier{Key: aws.String(o.Key)}
			}
			res, err := s.client.DeleteObjects(ctx, &s3.DeleteObjectsInput{
				Bucket: aws.String(s.bucket),
				Delete: &types.Delete{Objects: ids, Quiet: aws.Bool(true)},
			})
			if err != nil {
				return deleted, fmt.Errorf("media: deleting under %q: %w", prefix, err)
			}
			if len(res.Errors) > 0 {
				return deleted, fmt.Errorf("media: deleting %q: %s", aws.ToString(res.Errors[0].Key), aws.ToString(res.Errors[0].Message))
			}
			deleted += n
			objs = objs[n:]
		}
	}
}

// Ping checks that the bucket is reachable with the configured keys.
func (s *Garage) Ping(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	if err != nil {
		return fmt.Errorf("media: bucket check failed: %w", err)
	}
	return nil
}

// uploadsPrefix keeps studio images apart from recordings in the bucket.
const uploadsPrefix = "uploads/"

// Uploads returns the bucket as a store for studio images.
func (s *Garage) Uploads() *GarageUploads { return &GarageUploads{s} }

// GarageUploads keeps uploaded images in the bucket, under uploads/. The
// application still serves them itself, so the bucket stays private.
type GarageUploads struct{ s *Garage }

// Provider implements core.UploadStore.
func (u *GarageUploads) Provider() string { return "garage" }

func uploadKey(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("media: invalid file name %q", name)
	}
	return uploadsPrefix + name, nil
}

// Put implements core.UploadStore.
func (u *GarageUploads) Put(name string, data []byte, contentType string) error {
	key, err := uploadKey(name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = u.s.client.PutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(u.s.bucket),
		Key:           aws.String(key),
		Body:          bytes.NewReader(data),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(int64(len(data))),
	})
	if err != nil {
		return fmt.Errorf("media: storing %q: %w", name, err)
	}
	return nil
}

// maxUploadRead bounds what Get reads back; uploads are limited to far less.
const maxUploadRead = 32 << 20

// Get implements core.UploadStore. A missing file is reported as
// fs.ErrNotExist, as the filesystem store does.
func (u *GarageUploads) Get(name string) ([]byte, error) {
	key, err := uploadKey(name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	res, err := u.s.client.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(u.s.bucket), Key: aws.String(key)})
	if err != nil {
		var missing *types.NoSuchKey
		if errors.As(err, &missing) {
			return nil, fmt.Errorf("media: %q: %w", name, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("media: reading %q: %w", name, err)
	}
	defer res.Body.Close()
	return io.ReadAll(io.LimitReader(res.Body, maxUploadRead))
}

// Delete implements core.UploadStore. Deleting a missing file is not an error.
func (u *GarageUploads) Delete(name string) error {
	key, err := uploadKey(name)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_, err = u.s.client.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(u.s.bucket), Key: aws.String(key)})
	if err != nil {
		return fmt.Errorf("media: deleting %q: %w", name, err)
	}
	return nil
}
