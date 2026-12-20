package testutil

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Media is an in-memory recordings bucket for tests. Signed URLs are fake
// but carry what was signed, so tests can assert on it.
type Media struct {
	mu      sync.Mutex
	Objects map[string]int64
	// Puts records every upload that was signed, as "key type size ttl".
	Puts []string
	// Fail makes every call fail, to test error paths.
	Fail bool
	// Lists counts List calls; Gets counts signed downloads.
	Lists int
	Gets  int
	// ListDelay makes each List call take this long, outside the lock, so
	// tests can see listings run side by side; PeakLists is the most that
	// ran at once.
	ListDelay time.Duration
	PeakLists int
	listing   int
}

// NewMedia returns an empty bucket.
func NewMedia() *Media { return &Media{Objects: map[string]int64{}} }

// Counts returns Lists, Gets and PeakLists under the lock.
func (m *Media) Counts() (lists, gets, peak int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Lists, m.Gets, m.PeakLists
}

// Add puts an object in the bucket, as if the browser had uploaded it.
func (m *Media) Add(key string, size int64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Objects[key] = size
}

// PresignPut signs an upload.
func (m *Media) PresignPut(_ context.Context, key, contentType string, size int64, ttl time.Duration) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail {
		return "", fmt.Errorf("testutil: storage is down")
	}
	m.Puts = append(m.Puts, fmt.Sprintf("%s %s %d %s", key, contentType, size, ttl))
	return "https://bucket.test/" + key + "?put-signature", nil
}

// PresignGet signs a download.
func (m *Media) PresignGet(_ context.Context, key string, ttl time.Duration) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail {
		return "", fmt.Errorf("testutil: storage is down")
	}
	m.Gets++
	return fmt.Sprintf("https://bucket.test/%s?get-signature&ttl=%s", key, ttl), nil
}

// List returns the objects under a prefix, in key order.
func (m *Media) List(_ context.Context, prefix string) ([]models.StoredObject, error) {
	m.mu.Lock()
	if d := m.ListDelay; d > 0 {
		m.listing++
		m.PeakLists = max(m.PeakLists, m.listing)
		m.mu.Unlock()
		time.Sleep(d)
		m.mu.Lock()
		m.listing--
	}
	defer m.mu.Unlock()
	m.Lists++
	if m.Fail {
		return nil, fmt.Errorf("testutil: storage is down")
	}
	var out []models.StoredObject
	for k, size := range m.Objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, models.StoredObject{Key: k, Size: size})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// DeletePrefix removes the objects under a prefix.
func (m *Media) DeletePrefix(_ context.Context, prefix string) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.Fail {
		return 0, fmt.Errorf("testutil: storage is down")
	}
	n := 0
	for k := range m.Objects {
		if strings.HasPrefix(k, prefix) {
			delete(m.Objects, k)
			n++
		}
	}
	return n, nil
}
