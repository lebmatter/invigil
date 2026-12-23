package testutil

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Media is an in-memory recordings store for tests.
type Media struct {
	mu      sync.Mutex
	// Limit is the size limit Invigil is to enforce (SizeLimit); 0 is none.
	Limit int64
	// DiskFree and DiskTotal are the disk's space (Space), as a store on a
	// local disk reports it; with DiskTotal 0 it is not known.
	DiskFree, DiskTotal int64
	// Name is the provider's name; "memory" when empty.
	Name string
	// NoUsage makes ReportsUsage false, as for S3 and R2.
	NoUsage bool
	Objects map[string]int64
	// Data holds what was uploaded with Put.
	Data map[string][]byte
	// Puts records every upload stored, as "key type size".
	Puts []string
	// Fail makes every call fail, to test error paths.
	Fail bool
	// Lists counts List calls; Gets counts reads.
	Lists int
	Gets  int
	// ListDelay makes each List call take this long, outside the lock, so
	// tests can see listings run side by side; PeakLists is the most that
	// ran at once.
	ListDelay time.Duration
	PeakLists int
	listing   int
	// UsageReport is what Usage answers; UsageErr makes it fail.
	UsageReport *models.StorageUsage
	UsageErr    error
}

// Provider names the store.
func (m *Media) Provider() string {
	if m.Name == "" {
		return "memory"
	}
	return m.Name
}

// SizeLimit is Limit.
func (m *Media) SizeLimit() int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.Limit
}

// Space reports DiskFree and DiskTotal.
func (m *Media) Space() (free, total int64, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.DiskTotal == 0 {
		return 0, 0, fmt.Errorf("testutil: no disk")
	}
	return m.DiskFree, m.DiskTotal, nil
}

// ReportsUsage is false with NoUsage.
func (m *Media) ReportsUsage() bool { return !m.NoUsage }

// Usage reports disk usage, as Garage's admin API would.
func (m *Media) Usage(context.Context) (*models.StorageUsage, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.UsageErr != nil {
		return nil, m.UsageErr
	}
	if m.UsageReport == nil {
		return nil, fmt.Errorf("testutil: no usage report set")
	}
	u := *m.UsageReport
	return &u, nil
}

// Keys returns the keys in the bucket under a prefix.
func (m *Media) Keys(prefix string) []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for k := range m.Objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// NewMedia returns an empty bucket.
func NewMedia() *Media { return &Media{Objects: map[string]int64{}, Data: map[string][]byte{}} }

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

// Put stores an upload, as Garage would, after reading all of it.
func (m *Media) Put(_ context.Context, key, contentType string, size int64, body io.Reader) error {
	data, err := io.ReadAll(body)
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		return err
	}
	if m.Fail {
		return fmt.Errorf("testutil: storage is down")
	}
	if int64(len(data)) != size {
		return fmt.Errorf("testutil: got %d bytes for %d", len(data), size)
	}
	m.Puts = append(m.Puts, fmt.Sprintf("%s %s %d", key, contentType, size))
	m.Objects[key] = size
	m.Data[key] = data
	return nil
}

// Get reads an object, or the "bytes=a-b" part of it.
func (m *Media) Get(_ context.Context, key, byteRange string) (*models.MediaObject, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.Gets++
	if m.Fail {
		return nil, fmt.Errorf("testutil: storage is down")
	}
	size, ok := m.Objects[key]
	if !ok {
		return nil, fmt.Errorf("testutil: %s: %w", key, fs.ErrNotExist)
	}
	data := m.Data[key]
	if data == nil {
		data = make([]byte, size)
	}
	obj := &models.MediaObject{ContentType: "application/octet-stream"}
	if byteRange != "" {
		var from, to int64
		if _, err := fmt.Sscanf(byteRange, "bytes=%d-%d", &from, &to); err != nil || from > to || from >= size {
			return nil, models.ErrBadRange
		}
		to = min(to, size-1)
		obj.ContentRange = fmt.Sprintf("bytes %d-%d/%d", from, to, size)
		data = data[from : to+1]
	}
	obj.Body, obj.Length = io.NopCloser(bytes.NewReader(data)), int64(len(data))
	return obj, nil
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
