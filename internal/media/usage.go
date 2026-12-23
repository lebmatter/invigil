package media

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/lebmatter/invigil/models"
)

// ErrNoAdmin says the admin API is not configured, so there is no usage
// report.
var ErrNoAdmin = errors.New("media: storage.admin_endpoint and storage.admin_token are not configured")

// Usage reports the bucket's size and every storage node's data disk.
// It needs the admin API; without it the answer is ErrNoAdmin.
func (s *Bucket) Usage(ctx context.Context) (*models.StorageUsage, error) {
	if s.admin == nil {
		return nil, ErrNoAdmin
	}
	health, err := s.admin.ClusterHealth(ctx)
	if err != nil {
		return nil, err
	}
	status, err := s.admin.ClusterStatus(ctx)
	if err != nil {
		return nil, err
	}
	bucket, err := s.admin.BucketInfo(ctx, s.bucket)
	if err != nil {
		return nil, err
	}
	return buildUsage(health, status, bucket), nil
}

func buildUsage(health *ClusterHealth, status *ClusterStatus, bucket *BucketInfo) *models.StorageUsage {
	u := &models.StorageUsage{
		Health:         health.Status,
		StorageNodes:   health.StorageNodes,
		StorageNodesUp: health.StorageNodesUp,
		BucketBytes:    bucket.Bytes,
		BucketObjects:  bucket.Objects,
		QuotaBytes:     bucket.Quotas.MaxSize,
		QuotaObjects:   bucket.Quotas.MaxObjects,
		FreeBytes:      -1,
	}
	for _, n := range status.Nodes {
		// Gateway nodes have a role without capacity and store nothing.
		if n.Role == nil || n.Role.Capacity == nil {
			continue
		}
		d := models.NodeDisk{ID: shortID(n.ID), Up: n.IsUp, Zone: n.Role.Zone}
		if n.Hostname != nil {
			d.Hostname = *n.Hostname
		}
		if n.DataPartition != nil {
			d.Available, d.Total = n.DataPartition.Available, n.DataPartition.Total
			// Every copy of an object needs room, so the fullest disk is
			// what limits new writes.
			if n.IsUp && (u.FreeBytes < 0 || d.Available < u.FreeBytes) {
				u.FreeBytes = d.Available
			}
		}
		if n.MetadataPartition != nil {
			d.MetaAvailable, d.MetaTotal = n.MetadataPartition.Available, n.MetadataPartition.Total
		}
		u.Nodes = append(u.Nodes, d)
	}
	return u
}

// shortID is the 16-character form of a node ID that Garage's CLI prints.
func shortID(id string) string {
	if len(id) > 16 {
		return id[:16]
	}
	return id
}

// ParseSize reads a size such as "500GiB", "2TB", "750MiB" or a plain
// number of bytes. Empty is 0.
func ParseSize(s string) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	units := []struct {
		suffix string
		mult   int64
	}{
		{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1},
	}
	mult := int64(1)
	for _, u := range units {
		if strings.HasSuffix(s, u.suffix) {
			s, mult = strings.TrimSpace(strings.TrimSuffix(s, u.suffix)), u.mult
			break
		}
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 || n > math.MaxInt64/mult {
		return 0, fmt.Errorf("size %q is not a positive size such as 500GiB", s)
	}
	return n * mult, nil
}
