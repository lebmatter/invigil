package media

import (
	"context"
	"fmt"
	"io"

	"github.com/lebmatter/invigil/models"
)

// Store is a recordings store: Disk or Bucket.
type Store interface {
	// Provider is "filesystem", "garage", "s3" or "r2".
	Provider() string
	Put(ctx context.Context, key, contentType string, size int64, body io.Reader) error
	Get(ctx context.Context, key, byteRange string) (*models.MediaObject, error)
	List(ctx context.Context, prefix string) ([]models.StoredObject, error)
	DeletePrefix(ctx context.Context, prefix string) (int, error)
	// Ping makes one real call, to check that the store can be reached
	// and written.
	Ping(ctx context.Context) error
}

var (
	_ Store = (*Disk)(nil)
	_ Store = (*Bucket)(nil)
)

// Open returns the store the configuration names, or nil for "none". A
// bucket needs its access key (Ready); Open makes no request to it.
func Open(cfg StorageConfig) (Store, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	switch cfg.Kind() {
	case ProviderNone:
		return nil, nil
	case ProviderFilesystem:
		limit, err := cfg.Limit()
		if err != nil {
			return nil, err
		}
		d, err := NewDisk(cfg.DiskPath(), limit)
		if err != nil {
			return nil, err
		}
		return d, nil
	case ProviderGarage, ProviderS3, ProviderR2:
		b, err := NewBucket(cfg)
		if err != nil {
			return nil, err
		}
		return b, nil
	}
	return nil, fmt.Errorf("storage.provider %q is not supported", cfg.Provider)
}
