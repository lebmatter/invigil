package core

import (
	"net/http"
	"sync"
	"time"

	"github.com/lebmatter/invigil/models"
)

// Room for recordings. Garage refuses uploads past its bucket's quota by
// itself; for the other stores Invigil keeps to the size limit
// (storage.max_size) and, on a local disk, leaves free space for the
// database and the system. A ticket that would not fit is answered 503,
// so the exam page keeps the file and tries again later, once an admin
// has made room.

// sizeLimiter is a store whose size limit Invigil enforces (media.Disk,
// and media.Bucket for S3 and R2). 0 is no limit.
type sizeLimiter interface{ SizeLimit() int64 }

// spaceReporter is a store on a local disk (media.Disk).
type spaceReporter interface {
	Space() (free, total int64, err error)
}

// providerNamer names a store's provider.
type providerNamer interface{ Provider() string }

// usageMaybe is a store that can report usage only when so configured
// (media.Bucket: Garage with its admin API).
type usageMaybe interface{ ReportsUsage() bool }

const (
	// minFreeBytes and minFreeShare are the free space a local disk keeps,
	// whichever is larger: recordings stop there.
	minFreeBytes = 1 << 30
	minFreeShare = 0.05
	// storedFor is how long the total from the database is trusted.
	// Tickets made in between are added to it as they are made.
	storedFor = 30 * time.Second
)

// errStorageFull is what the exam page gets when there is no room: it
// keeps the file and tries again.
func errStorageFull() error {
	return Errorf(http.StatusServiceUnavailable, "Recording storage is full. The recording is kept in the browser and sent later.")
}

// diskReserve is the free space a disk of total bytes keeps.
func diskReserve(total int64) int64 {
	return max(int64(minFreeBytes), int64(float64(total)*minFreeShare))
}

// storedBytes caches the total of what attempts have uploaded.
type storedBytes struct {
	mu    sync.Mutex
	bytes int64
	at    time.Time
}

// storedTotal is what recordings take, as counted when their tickets
// were made, cached for storedFor; add is counted in at once.
func (c *Core) storedTotal(add int64) (int64, error) {
	s := &c.stored
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.at.IsZero() || c.now().Sub(s.at) >= storedFor || c.now().Before(s.at) {
		var n int64
		if err := c.q.StoredRecordingBytes.Get(&n); err != nil {
			return 0, err
		}
		s.bytes, s.at = n, c.now()
	}
	s.bytes += add
	return s.bytes, nil
}

// forgetStored makes the next check read the total again, after recordings
// were deleted.
func (c *Core) forgetStored() {
	c.stored.mu.Lock()
	c.stored.at = time.Time{}
	c.stored.mu.Unlock()
}

// roomFor checks that size more bytes fit the store, and if so counts
// them in.
func (c *Core) roomFor(store MediaStore, size int64) error {
	if s, ok := store.(spaceReporter); ok {
		// A disk that cannot be measured is not held against the upload:
		// writing to it will fail if it is really full.
		if free, total, err := s.Space(); err == nil && free-size < diskReserve(total) {
			return errStorageFull()
		}
	}
	l, ok := store.(sizeLimiter)
	if !ok || l.SizeLimit() <= 0 {
		return nil
	}
	used, err := c.storedTotal(0)
	if err != nil {
		return err
	}
	if used+size > l.SizeLimit() {
		return errStorageFull()
	}
	_, err = c.storedTotal(size)
	return err
}

// storedUsage is the usage report of a store that reports none of its
// own (S3, R2, Garage without its admin API): what attempts have
// uploaded, against the size limit.
func (c *Core) storedUsage(store MediaStore) (*models.StorageUsage, error) {
	c.forgetStored()
	used, err := c.storedTotal(0)
	if err != nil {
		return nil, err
	}
	u := &models.StorageUsage{BucketBytes: used, BucketObjects: -1, FreeBytes: -1}
	if l, ok := store.(sizeLimiter); ok && l.SizeLimit() > 0 {
		limit := l.SizeLimit()
		u.QuotaBytes = &limit
	}
	return u, nil
}

// reportsOwnUsage reports whether a store's Usage is to be asked.
func reportsOwnUsage(store MediaStore) (usageReporter, bool) {
	ur, ok := store.(usageReporter)
	if !ok {
		return nil, false
	}
	if m, ok := store.(usageMaybe); ok && !m.ReportsUsage() {
		return nil, false
	}
	return ur, true
}

// storeProvider names a store's provider, "" when it does not say.
func storeProvider(store MediaStore) string {
	if p, ok := store.(providerNamer); ok {
		return p.Provider()
	}
	return ""
}
