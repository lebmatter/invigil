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
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/lebmatter/invigil/models"
)

// S3Config describes an S3-compatible bucket (AWS S3, Cloudflare R2, MinIO).
// The keys come from the config file or INVIGIL_STORAGE__* environment
// variables and are never stored in the database.
type S3Config struct {
	// Endpoint is the service URL. Empty means AWS S3 in Region.
	Endpoint string `koanf:"endpoint"`
	// Region is the AWS region, or "auto" for R2.
	Region    string `koanf:"region"`
	Bucket    string `koanf:"bucket"`
	AccessKey string `koanf:"access_key"`
	SecretKey string `koanf:"secret_key"`
	// PathStyle addresses the bucket in the path (MinIO) instead of the host.
	PathStyle bool `koanf:"path_style"`
}

// Enabled reports whether a bucket is configured.
func (c S3Config) Enabled() bool { return c.Bucket != "" }

// Validate checks a configured bucket. The endpoint must be HTTPS unless it
// is on this machine (a local MinIO for development).
func (c S3Config) Validate() error {
	if !c.Enabled() {
		return nil
	}
	if c.AccessKey == "" || c.SecretKey == "" {
		return errors.New("storage.access_key and storage.secret_key are required when storage.bucket is set")
	}
	if c.Endpoint == "" {
		if c.Region == "" || c.Region == "auto" {
			return errors.New("storage.region is required when storage.endpoint is not set")
		}
		return nil
	}
	u, err := url.Parse(c.Endpoint)
	if err != nil || u.Host == "" {
		return fmt.Errorf("storage.endpoint %q is not a URL", c.Endpoint)
	}
	if u.Scheme == "https" {
		return nil
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); u.Scheme == "http" && (host == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return errors.New("storage.endpoint must use https")
}

// maxListed bounds how many objects one List call returns.
const maxListed = 20000

// S3 is a bucket. The application only signs URLs and lists and deletes
// objects; recordings travel straight between the browser and the bucket.
type S3 struct {
	bucket  string
	client  *s3.Client
	presign *s3.PresignClient
}

// NewS3 returns a client for the configured bucket. It makes no request.
func NewS3(cfg S3Config) (*S3, error) {
	if !cfg.Enabled() {
		return nil, errors.New("media: storage bucket is not configured")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	region := cfg.Region
	if region == "" {
		region = "auto"
	}
	opts := s3.Options{
		Region:       region,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		UsePathStyle: cfg.PathStyle,
		HTTPClient:   &http.Client{Timeout: 30 * time.Second},
		// Checksums only where the API demands them: R2 and MinIO do not
		// take the optional ones, and they must not leak into signed URLs.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if cfg.Endpoint != "" {
		opts.BaseEndpoint = aws.String(strings.TrimRight(cfg.Endpoint, "/"))
	}
	client := s3.New(opts)
	return &S3{bucket: cfg.Bucket, client: client, presign: s3.NewPresignClient(client)}, nil
}

// PresignPut returns a URL the browser can PUT exactly one object to. The
// key, content type and size are part of the signature: the upload fails if
// the browser sends anything else.
func (s *S3) PresignPut(ctx context.Context, key, contentType string, size int64, ttl time.Duration) (string, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(contentType),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("media: signing upload: %w", err)
	}
	return req.URL, nil
}

// PresignGet returns a URL that reads one object for a limited time.
func (s *S3) PresignGet(ctx context.Context, key string, ttl time.Duration) (string, error) {
	req, err := s.presign.PresignGetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", fmt.Errorf("media: signing download: %w", err)
	}
	return req.URL, nil
}

// List returns the objects under a key prefix, in key order.
func (s *S3) List(ctx context.Context, prefix string) ([]models.StoredObject, error) {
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
func (s *S3) DeletePrefix(ctx context.Context, prefix string) (int, error) {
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
func (s *S3) Ping(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	if err != nil {
		return fmt.Errorf("media: bucket check failed: %w", err)
	}
	return nil
}

// uploadsPrefix keeps studio images apart from recordings in the bucket.
const uploadsPrefix = "uploads/"

// Uploads returns the bucket as a store for studio images.
func (s *S3) Uploads() *S3Uploads { return &S3Uploads{s} }

// S3Uploads keeps uploaded images in the bucket, under uploads/. The
// application still serves them itself, so the bucket stays private.
type S3Uploads struct{ s *S3 }

// Provider implements core.UploadStore.
func (u *S3Uploads) Provider() string { return "s3" }

func uploadKey(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("media: invalid file name %q", name)
	}
	return uploadsPrefix + name, nil
}

// Put implements core.UploadStore.
func (u *S3Uploads) Put(name string, data []byte, contentType string) error {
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
func (u *S3Uploads) Get(name string) ([]byte, error) {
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
func (u *S3Uploads) Delete(name string) error {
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
