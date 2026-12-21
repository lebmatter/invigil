package media

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"time"
)

// MonitorScope is all the running application may do with its admin API
// token: read the cluster's status and health and the bucket's size.
var MonitorScope = []string{"GetClusterStatus", "GetClusterHealth", "GetBucketInfo"}

// SetupOptions says what setup (`invigil --install`, `--upgrade` or
// `--setup-storage`) makes sure of.
type SetupOptions struct {
	// Bucket is the bucket's name (its global alias).
	Bucket string
	// MaxSize is the bucket's hard size limit in bytes, which Garage
	// enforces on every upload. 0 sets DefaultQuotaShare of the smallest
	// data disk when the bucket has no limit yet, and otherwise leaves the
	// limit as it is.
	MaxSize int64
	// AccessKeyID is the key the application already has. It is kept if
	// Garage still knows it; otherwise a new key is made.
	AccessKeyID string
	// MonitorTokenName names the application's read-only admin token.
	MonitorTokenName string
	// NewMonitorToken makes a fresh read-only admin token, replacing any
	// earlier one of that name.
	NewMonitorToken bool
	// Logf reports each step.
	Logf func(format string, args ...any)
}

// SetupResult is what setup made. Secrets are only set when new.
type SetupResult struct {
	BucketID     string
	AccessKeyID  string
	SecretKey    string
	MonitorToken string
}

// keyName names the application's access key in Garage.
const keyName = "invigil"

// abortUploadsAfterDays removes multipart uploads left unfinished. The
// application never starts one, so any is someone else's doing.
const abortUploadsAfterDays = 1

// DefaultQuotaShare is the share of the smallest storage node's data disk a
// new bucket may fill, unless told otherwise: room is left for Garage's
// own files and for the disk filling unevenly.
const DefaultQuotaShare = 0.9

// Setup makes the cluster ready for Invigil, with a full admin token: a
// layout (for a cluster of one node that has none), the bucket, an access key that may read and
// write it but not change it, no CORS (browsers never reach Garage), the
// size quota, and a read-only admin token for usage reports. It can run again:
// what is already right is left as it is.
func Setup(ctx context.Context, a *Admin, o SetupOptions) (*SetupResult, error) {
	logf := o.Logf
	if logf == nil {
		logf = func(string, ...any) {}
	}
	if o.Bucket == "" {
		return nil, errors.New("setup: no bucket name")
	}
	if err := ensureLayout(ctx, a, logf); err != nil {
		return nil, err
	}

	bucket, err := a.BucketInfo(ctx, o.Bucket)
	if isNotFound(err) {
		bucket = &BucketInfo{}
		if err := a.call(ctx, http.MethodPost, "CreateBucket", nil, map[string]any{"globalAlias": o.Bucket}, bucket); err != nil {
			return nil, err
		}
		logf("storage setup: created bucket %s", o.Bucket)
	} else if err != nil {
		return nil, err
	}
	res := &SetupResult{BucketID: bucket.ID}

	// The access key: the one we have, if Garage still knows it.
	if o.AccessKeyID != "" {
		err := a.call(ctx, http.MethodGet, "GetKeyInfo", url.Values{"id": {o.AccessKeyID}}, nil, nil)
		switch {
		case err == nil:
			res.AccessKeyID = o.AccessKeyID
		case isNotFound(err):
			logf("storage setup: access key %s is unknown to Garage; making a new one", o.AccessKeyID)
		default:
			return nil, err
		}
	}
	if res.AccessKeyID == "" {
		var key struct {
			AccessKeyID     string `json:"accessKeyId"`
			SecretAccessKey string `json:"secretAccessKey"`
		}
		if err := a.call(ctx, http.MethodPost, "CreateKey", nil, map[string]any{"name": keyName}, &key); err != nil {
			return nil, err
		}
		if key.AccessKeyID == "" || key.SecretAccessKey == "" {
			return nil, errors.New("setup: Garage made a key without a secret")
		}
		res.AccessKeyID, res.SecretKey = key.AccessKeyID, key.SecretAccessKey
		logf("storage setup: created access key %s", key.AccessKeyID)
	}

	// Read and write only. Owner would let the key delete the bucket or
	// change its CORS, quota or website settings.
	if err := a.call(ctx, http.MethodPost, "AllowBucketKey", nil, map[string]any{
		"bucketId": bucket.ID, "accessKeyId": res.AccessKeyID,
		"permissions": Perms{Read: true, Write: true},
	}, nil); err != nil {
		return nil, err
	}
	if err := a.call(ctx, http.MethodPost, "DenyBucketKey", nil, map[string]any{
		"bucketId": bucket.ID, "accessKeyId": res.AccessKeyID,
		"permissions": Perms{Owner: true},
	}, nil); err != nil {
		return nil, err
	}

	update := map[string]any{
		// No CORS rule: no browser talks to Garage. Recordings pass
		// through the application.
		"corsRules": []CORSRule{},
		"lifecycleRules": []map[string]any{{
			"ID":                             "abort-unfinished-uploads",
			"Status":                         "Enabled",
			"Filter":                         map[string]any{"Prefix": ""},
			"AbortIncompleteMultipartUpload": map[string]any{"DaysAfterInitiation": abortUploadsAfterDays},
		}},
	}
	limit := o.MaxSize
	if limit <= 0 && bucket.Quotas.MaxSize == nil {
		// A bucket without a limit gets one, so recordings can never fill
		// the disks.
		if limit, err = defaultQuota(ctx, a); err != nil {
			return nil, err
		}
	}
	if limit > 0 {
		update["quotas"] = Quotas{MaxSize: &limit}
	}
	if err := a.call(ctx, http.MethodPost, "UpdateBucket", url.Values{"id": {bucket.ID}}, update, nil); err != nil {
		return nil, err
	}
	switch {
	case limit > 0:
		logf("storage setup: bucket %s: no browser access, size limit %d bytes", o.Bucket, limit)
	case bucket.Quotas.MaxSize != nil:
		logf("storage setup: bucket %s: no browser access, size limit %d bytes (kept)", o.Bucket, *bucket.Quotas.MaxSize)
	}

	if o.NewMonitorToken {
		tok, err := newMonitorToken(ctx, a, o.MonitorTokenName)
		if err != nil {
			return nil, err
		}
		res.MonitorToken = tok
		logf("storage setup: created read-only admin token %q (%v)", o.MonitorTokenName, MonitorScope)
	}
	return res, nil
}

// ensureLayout checks that the cluster has a layout, and gives a cluster
// of one node without one a layout with all of that node's data disk. A
// cluster of several nodes is laid out by its operator, who decides zones
// and capacities.
func ensureLayout(ctx context.Context, a *Admin, logf func(string, ...any)) error {
	var layout struct {
		Version int64 `json:"version"`
		Roles   []struct {
			ID string `json:"id"`
		} `json:"roles"`
	}
	if err := a.call(ctx, http.MethodGet, "GetClusterLayout", nil, nil, &layout); err != nil {
		return err
	}
	if len(layout.Roles) > 0 {
		return nil
	}
	status, err := a.ClusterStatus(ctx)
	if err != nil {
		return err
	}
	if len(status.Nodes) != 1 {
		return fmt.Errorf("setup: the Garage cluster of %d nodes has no layout yet: assign its nodes with `garage layout assign` and `garage layout apply`, then run this again", len(status.Nodes))
	}
	n := status.Nodes[0]
	if n.DataPartition == nil || n.DataPartition.Total <= 0 {
		return errors.New("setup: Garage did not report the node's data disk size")
	}
	if err := a.call(ctx, http.MethodPost, "UpdateClusterLayout", nil, map[string]any{
		"roles": []map[string]any{{"id": n.ID, "zone": "dc1", "capacity": n.DataPartition.Total, "tags": []string{}}},
	}, nil); err != nil {
		return err
	}
	if err := a.call(ctx, http.MethodPost, "ApplyClusterLayout", nil, map[string]any{"version": layout.Version + 1}, nil); err != nil {
		return err
	}
	logf("storage setup: laid out the one-node cluster on node %s with %d bytes", shortID(n.ID), n.DataPartition.Total)
	return nil
}

// defaultQuota is DefaultQuotaShare of the smallest data disk among the
// nodes that store data. With every node holding a copy (one node, or
// three with replication factor 3) that is what fits.
func defaultQuota(ctx context.Context, a *Admin) (int64, error) {
	status, err := a.ClusterStatus(ctx)
	if err != nil {
		return 0, err
	}
	var smallest int64
	for _, n := range status.Nodes {
		if n.Role == nil || n.Role.Capacity == nil || n.DataPartition == nil || n.DataPartition.Total <= 0 {
			continue
		}
		if smallest == 0 || n.DataPartition.Total < smallest {
			smallest = n.DataPartition.Total
		}
	}
	if smallest == 0 {
		return 0, errors.New("setup: Garage reported no data disk to size the bucket by: set storage.max_size")
	}
	return int64(float64(smallest) * DefaultQuotaShare), nil
}

// waitStep is how often WaitReady asks.
var waitStep = 2 * time.Second

// WaitReady waits until Garage's admin API answers, for a Garage that is
// still starting. A token Garage refuses ends the wait at once.
func WaitReady(ctx context.Context, a *Admin, logf func(string, ...any)) error {
	for first := true; ; first = false {
		_, err := a.ClusterHealth(ctx)
		var ae *AdminError
		switch {
		case err == nil:
			return nil
		case errors.As(err, &ae) && (ae.Status == http.StatusUnauthorized || ae.Status == http.StatusForbidden):
			return errors.New("setup: Garage refused the admin token: give the admin_token from Garage's config")
		}
		if first && logf != nil {
			logf("storage setup: waiting for Garage's admin API (%v)", err)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("setup: Garage's admin API did not answer: %w", err)
		case <-time.After(waitStep):
		}
	}
}

// newMonitorToken replaces the read-only admin token called name.
func newMonitorToken(ctx context.Context, a *Admin, name string) (string, error) {
	if name == "" {
		return "", errors.New("setup: no name for the monitor token")
	}
	var tokens []struct {
		ID   *string `json:"id"`
		Name string  `json:"name"`
	}
	if err := a.call(ctx, http.MethodGet, "ListAdminTokens", nil, nil, &tokens); err != nil {
		return "", err
	}
	for _, t := range tokens {
		// The token from the config file has no ID and is never removed.
		if t.Name == name && t.ID != nil {
			if err := a.call(ctx, http.MethodPost, "DeleteAdminToken", url.Values{"id": {*t.ID}}, nil, nil); err != nil {
				return "", err
			}
		}
	}
	var created struct {
		SecretToken string `json:"secretToken"`
	}
	if err := a.call(ctx, http.MethodPost, "CreateAdminToken", nil, map[string]any{
		"name": name, "scope": MonitorScope, "neverExpires": true,
	}, &created); err != nil {
		return "", err
	}
	if created.SecretToken == "" {
		return "", errors.New("setup: Garage made an admin token without a secret")
	}
	return created.SecretToken, nil
}
