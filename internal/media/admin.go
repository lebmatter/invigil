package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Admin is a client for Garage's admin API (v2). The running application
// only reads with it (cluster status and health, bucket usage); the calls
// that change the cluster are made by setup (`invigil --install`) alone, with
// a token that never reaches the running server.
type Admin struct {
	base  string
	token string
	http  *http.Client
}

// NewAdmin returns a client for the admin API at endpoint.
func NewAdmin(endpoint, token string) *Admin {
	return &Admin{
		base:  strings.TrimRight(endpoint, "/"),
		token: token,
		http:  &http.Client{Timeout: 15 * time.Second},
	}
}

// AdminError is an error answer from the admin API.
type AdminError struct {
	Status  int
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *AdminError) Error() string {
	return fmt.Sprintf("garage admin API: %d %s: %s", e.Status, e.Code, e.Message)
}

// isNotFound reports whether err is the admin API saying something does not
// exist.
func isNotFound(err error) bool {
	var ae *AdminError
	return errors.As(err, &ae) && ae.Status == http.StatusNotFound
}

// maxAdminResponse bounds what one admin API answer may be.
const maxAdminResponse = 8 << 20

// call makes one admin API request: fn is the function name ("GetClusterStatus"),
// query its URL parameters, body its JSON body (nil for none) and out what
// the answer is decoded into (nil to ignore it).
func (a *Admin) call(ctx context.Context, method, fn string, query url.Values, body, out any) error {
	u := a.base + "/v2/" + fn
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+a.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := a.http.Do(req)
	if err != nil {
		// The URL holds no secret; the token is in a header.
		return fmt.Errorf("garage admin API %s: %w", fn, err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxAdminResponse))
	if err != nil {
		return fmt.Errorf("garage admin API %s: %w", fn, err)
	}
	if res.StatusCode != http.StatusOK {
		ae := &AdminError{Status: res.StatusCode}
		if json.Unmarshal(data, ae) != nil || ae.Message == "" {
			ae.Message = strings.TrimSpace(string(data))
			if len(ae.Message) > 200 {
				ae.Message = ae.Message[:200]
			}
		}
		return fmt.Errorf("%s: %w", fn, ae)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("garage admin API %s: decoding: %w", fn, err)
	}
	return nil
}

// Space is free and total bytes on a partition.
type Space struct {
	Available int64 `json:"available"`
	Total     int64 `json:"total"`
}

// NodeRole is a node's place in the cluster layout.
type NodeRole struct {
	Zone     string   `json:"zone"`
	Capacity *int64   `json:"capacity"`
	Tags     []string `json:"tags"`
}

// Node is one Garage node as GetClusterStatus reports it.
type Node struct {
	ID                string    `json:"id"`
	Hostname          *string   `json:"hostname"`
	IsUp              bool      `json:"isUp"`
	Draining          bool      `json:"draining"`
	Role              *NodeRole `json:"role"`
	DataPartition     *Space    `json:"dataPartition"`
	MetadataPartition *Space    `json:"metadataPartition"`
}

// ClusterStatus is GetClusterStatus's answer.
type ClusterStatus struct {
	LayoutVersion int64  `json:"layoutVersion"`
	Nodes         []Node `json:"nodes"`
}

// ClusterStatus returns the nodes and their disks.
func (a *Admin) ClusterStatus(ctx context.Context) (*ClusterStatus, error) {
	var out ClusterStatus
	return &out, a.call(ctx, http.MethodGet, "GetClusterStatus", nil, nil, &out)
}

// ClusterHealth is GetClusterHealth's answer.
type ClusterHealth struct {
	// Status is "healthy", "degraded" or "unavailable".
	Status         string `json:"status"`
	StorageNodes   int    `json:"storageNodes"`
	StorageNodesUp int    `json:"storageNodesUp"`
}

// ClusterHealth returns whether the cluster can serve reads and writes.
func (a *Admin) ClusterHealth(ctx context.Context) (*ClusterHealth, error) {
	var out ClusterHealth
	return &out, a.call(ctx, http.MethodGet, "GetClusterHealth", nil, nil, &out)
}

// Quotas are a bucket's hard limits; nil is no limit.
type Quotas struct {
	MaxSize    *int64 `json:"maxSize"`
	MaxObjects *int64 `json:"maxObjects"`
}

// BucketKey is an access key's permissions on a bucket.
type BucketKey struct {
	AccessKeyID string `json:"accessKeyId"`
	Permissions Perms  `json:"permissions"`
}

// Perms are what an access key may do in a bucket.
type Perms struct {
	Read  bool `json:"read"`
	Write bool `json:"write"`
	Owner bool `json:"owner"`
}

// CORSRule is one bucket CORS rule, in the admin API's spelling.
type CORSRule struct {
	AllowedOrigin []string `json:"AllowedOrigin"`
	AllowedMethod []string `json:"AllowedMethod"`
	AllowedHeader []string `json:"AllowedHeader"`
	ExposeHeader  []string `json:"ExposeHeader"`
	MaxAgeSeconds *int     `json:"MaxAgeSeconds,omitempty"`
}

// BucketInfo is GetBucketInfo's answer.
type BucketInfo struct {
	ID            string      `json:"id"`
	GlobalAliases []string    `json:"globalAliases"`
	Objects       int64       `json:"objects"`
	Bytes         int64       `json:"bytes"`
	Quotas        Quotas      `json:"quotas"`
	Keys          []BucketKey `json:"keys"`
	CORSRules     []CORSRule  `json:"corsRules"`
}

// BucketInfo returns a bucket by its name (global alias).
func (a *Admin) BucketInfo(ctx context.Context, name string) (*BucketInfo, error) {
	var out BucketInfo
	return &out, a.call(ctx, http.MethodGet, "GetBucketInfo", url.Values{"globalAlias": {name}}, nil, &out)
}
