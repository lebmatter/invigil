package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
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

// maxListed bounds how many objects one List call returns.
const maxListed = 20000

// Bucket is a recordings bucket that speaks the S3 protocol: Garage,
// Amazon S3 or Cloudflare R2. Recordings pass through the application on
// their way in (Put) and out (Get); no browser reaches the bucket, so it
// needs no CORS rule, public access or presigned URL.
type Bucket struct {
	provider string
	bucket   string
	client   *s3.Client
	// admin is Garage's admin API, for usage reports; nil elsewhere.
	admin *Admin
	// limit is MaxSize for the providers whose size Invigil enforces
	// (Garage enforces its own); 0 is none.
	limit int64
}

func newS3Client(cfg StorageConfig) *s3.Client {
	o := s3.Options{
		Region:      cfg.SignRegion(),
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		// Path style (endpoint/bucket/key) for any endpoint given: Garage,
		// R2 and most S3 servers take it, and it needs no DNS name per
		// bucket. Amazon S3 itself gets the virtual-hosted style it wants.
		UsePathStyle: cfg.Endpoint != "",
		// A recording streams for as long as the browser sends or reads
		// it; the request's context bounds it.
		HTTPClient: &http.Client{Timeout: 10 * time.Minute, Transport: transportFor()},
		// Checksums only where the API demands them: the optional ones
		// cost a pass over every upload and not every S3 server knows them.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
	if cfg.Endpoint != "" {
		o.BaseEndpoint = aws.String(strings.TrimRight(cfg.Endpoint, "/"))
	}
	return s3.New(o)
}

// storageIdleConns is how many connections to the bucket are kept open
// between requests. Go's default keeps 2 per host, so with hundreds of
// uploads streaming at once nearly every one would open a new connection
// and close it after; keeping as many as run at once lets them be reused.
const storageIdleConns = 2048

// transportFor makes the connection pool of a bucket client; tests replace
// it to see the requests made.
var transportFor = func() http.RoundTripper { return storageTransport() }

func storageTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.MaxIdleConns = storageIdleConns
	t.MaxIdleConnsPerHost = storageIdleConns
	t.IdleConnTimeout = 90 * time.Second
	return t
}

// NewBucket returns a client for the configured bucket. It makes no request.
func NewBucket(cfg StorageConfig) (*Bucket, error) {
	if !cfg.IsBucket() || !cfg.Enabled() {
		return nil, errors.New("media: storage bucket is not configured")
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	b := &Bucket{provider: cfg.Kind(), bucket: cfg.Bucket, client: newS3Client(cfg)}
	if cfg.HasAdmin() {
		b.admin = NewAdmin(cfg.AdminEndpoint, cfg.AdminToken)
	}
	if b.provider != ProviderGarage {
		limit, err := cfg.Limit()
		if err != nil {
			return nil, err
		}
		b.limit = limit
	}
	return b, nil
}

// Provider is "garage", "s3" or "r2".
func (s *Bucket) Provider() string { return s.provider }

// SizeLimit is how much recordings may take in all, which Invigil
// enforces; 0 is no limit (Garage enforces its own quota).
func (s *Bucket) SizeLimit() int64 { return s.limit }

// ReportsUsage reports whether Usage can answer: only Garage, with its
// admin API configured, reports disks and the bucket's size.
func (s *Bucket) ReportsUsage() bool { return s.admin != nil }

// Put streams one object of exactly size bytes into the bucket. The body
// is not hashed for the signature (it is a stream, read once); the
// application has checked its size and kind, and the connection is https
// or on a private network.
func (s *Bucket) Put(ctx context.Context, key, contentType string, size int64, body io.Reader) error {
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
func (s *Bucket) Get(ctx context.Context, key, byteRange string) (*models.MediaObject, error) {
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
func (s *Bucket) List(ctx context.Context, prefix string) ([]models.StoredObject, error) {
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
func (s *Bucket) DeletePrefix(ctx context.Context, prefix string) (int, error) {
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
func (s *Bucket) Ping(ctx context.Context) error {
	_, err := s.client.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(s.bucket)})
	if err != nil {
		return fmt.Errorf("media: bucket check failed: %w", err)
	}
	return nil
}

// uploadsPrefix keeps studio images apart from recordings in the bucket.
const uploadsPrefix = "uploads/"

// Uploads returns the bucket as a store for studio images.
func (s *Bucket) Uploads() *BucketUploads { return &BucketUploads{s} }

// BucketUploads keeps uploaded images in the bucket, under uploads/. The
// application still serves them itself, so the bucket stays private.
type BucketUploads struct{ s *Bucket }

// Provider implements core.UploadStore.
func (u *BucketUploads) Provider() string { return u.s.provider }

func uploadKey(name string) (string, error) {
	if name == "" || strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("media: invalid file name %q", name)
	}
	return uploadsPrefix + name, nil
}

// Put implements core.UploadStore.
func (u *BucketUploads) Put(name string, data []byte, contentType string) error {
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
func (u *BucketUploads) Get(name string) ([]byte, error) {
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
func (u *BucketUploads) Delete(name string) error {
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
