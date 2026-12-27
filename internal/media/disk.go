package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/lebmatter/invigil/models"
)

// Disk keeps recordings as files in one directory on this server, a key
// such as "<submission>/screenshots/<name>.jpg" being its path below it.
// Every file operation goes through an os.Root, so no key can reach
// outside the directory, whatever it holds.
//
// The directory belongs to one server: with several Invigil servers, give
// each the same shared directory (NFS, EFS) or use a bucket.
type Disk struct {
	dir   string
	root  *os.Root
	limit int64
}

// NewDisk returns a filesystem store rooted at dir, creating it if needed.
// limit is how much recordings may take in all; 0 is none.
func NewDisk(dir string, limit int64) (*Disk, error) {
	if dir == "" {
		return nil, errors.New("media: storage.path is not set")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("media: creating the recordings directory: %w", err)
	}
	root, err := os.OpenRoot(abs)
	if err != nil {
		return nil, fmt.Errorf("media: opening the recordings directory: %w", err)
	}
	return &Disk{dir: abs, root: root, limit: limit}, nil
}

// Provider is "filesystem".
func (d *Disk) Provider() string { return ProviderFilesystem }

// Dir is the directory, as an absolute path.
func (d *Disk) Dir() string { return d.dir }

// SizeLimit is how much recordings may take in all; 0 is no limit.
func (d *Disk) SizeLimit() int64 { return d.limit }

// Close releases the directory.
func (d *Disk) Close() error { return d.root.Close() }

// maxKeyLen bounds a key; the application's are under 100 bytes.
const maxKeyLen = 512

// validName reports whether one part of a key is a plain file or
// directory name: letters, digits, '.', '_' and '-', not starting with a
// dot (so never "." or "..", and never a temporary file of Put's).
func validName(s string) bool {
	if s == "" || s[0] == '.' {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

// checkKey refuses a key that is not a plain relative path of valid names.
func checkKey(key string) error {
	if len(key) > maxKeyLen {
		return fmt.Errorf("media: key too long")
	}
	for _, part := range strings.Split(key, "/") {
		if !validName(part) {
			return fmt.Errorf("media: invalid key %q", key)
		}
	}
	return nil
}

func tempName(dir string) string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return path.Join(dir, ".put-"+hex.EncodeToString(b))
}

// Put writes one file of exactly size bytes. It is written under a
// temporary name, flushed to disk and renamed, so a reader never sees a
// partial file and a crash leaves no half recording under its name.
func (d *Disk) Put(ctx context.Context, key, _ string, size int64, body io.Reader) (err error) {
	if err := checkKey(key); err != nil {
		return err
	}
	dir := path.Dir(key)
	if dir != "." {
		if err := d.root.MkdirAll(dir, 0o750); err != nil {
			return fmt.Errorf("media: storing %q: %w", key, err)
		}
	}
	tmp := tempName(dir)
	f, err := d.root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o640)
	if err != nil {
		return fmt.Errorf("media: storing %q: %w", key, err)
	}
	defer func() {
		if err != nil {
			f.Close()
			_ = d.root.Remove(tmp)
		}
	}()
	n, err := io.CopyN(f, body, size)
	if err != nil {
		if errors.Is(err, io.EOF) {
			err = fmt.Errorf("got %d of %d bytes", n, size)
		}
		return fmt.Errorf("media: storing %q: %w", key, err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return fmt.Errorf("media: storing %q: %w", key, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("media: storing %q: %w", key, err)
	}
	if err := d.root.Rename(tmp, key); err != nil {
		return fmt.Errorf("media: storing %q: %w", key, err)
	}
	return nil
}

// Get opens one file, or the part of it that byteRange (an HTTP Range
// header, or empty) asks for. A missing file is fs.ErrNotExist; a range
// past its end is models.ErrBadRange. A Range header that is not one
// plain byte range is ignored, as HTTP allows, and the whole file sent.
// The caller closes the body.
func (d *Disk) Get(_ context.Context, key, byteRange string) (*models.MediaObject, error) {
	if checkKey(key) != nil {
		return nil, fmt.Errorf("media: %q: %w", key, fs.ErrNotExist)
	}
	f, err := d.root.Open(key)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, fmt.Errorf("media: %q: %w", key, fs.ErrNotExist)
		}
		return nil, fmt.Errorf("media: reading %q: %w", key, err)
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() {
		f.Close()
		if err == nil {
			err = fs.ErrNotExist
		}
		return nil, fmt.Errorf("media: %q: %w", key, err)
	}
	size := st.Size()
	obj := &models.MediaObject{Body: f, Length: size, ContentType: contentTypeOf(key), Modified: st.ModTime()}
	if byteRange == "" {
		return obj, nil
	}
	start, end, ok, valid := parseRange(byteRange, size)
	if !valid {
		return obj, nil
	}
	if !ok {
		f.Close()
		return nil, models.ErrBadRange
	}
	if _, err := f.Seek(start, io.SeekStart); err != nil {
		f.Close()
		return nil, fmt.Errorf("media: reading %q: %w", key, err)
	}
	obj.Length = end - start + 1
	obj.Body = readCloser{io.LimitReader(f, obj.Length), f}
	obj.ContentRange = fmt.Sprintf("bytes %d-%d/%d", start, end, size)
	return obj, nil
}

type readCloser struct {
	io.Reader
	io.Closer
}

// parseRange reads a "bytes=a-b", "bytes=a-" or "bytes=-n" header against
// a file of size bytes. valid is false for a header of another form,
// which is ignored; ok is false for a range the file cannot satisfy.
func parseRange(h string, size int64) (start, end int64, ok, valid bool) {
	spec, found := strings.CutPrefix(strings.TrimSpace(h), "bytes=")
	if !found || strings.Contains(spec, ",") {
		return 0, 0, false, false
	}
	a, b, found := strings.Cut(strings.TrimSpace(spec), "-")
	if !found {
		return 0, 0, false, false
	}
	num := func(s string) (int64, bool) {
		n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
		return n, err == nil && n >= 0
	}
	if strings.TrimSpace(a) == "" {
		n, isNum := num(b)
		if !isNum {
			return 0, 0, false, false
		}
		if n == 0 || size == 0 {
			return 0, 0, false, true
		}
		return max(size-n, 0), size - 1, true, true
	}
	start, isNum := num(a)
	if !isNum {
		return 0, 0, false, false
	}
	end = size - 1
	if strings.TrimSpace(b) != "" {
		if end, isNum = num(b); !isNum || end < start {
			return 0, 0, false, false
		}
		end = min(end, size-1)
	}
	if start >= size {
		return 0, 0, false, true
	}
	return start, end, true, true
}

// contentTypeOf is a recording's type, by its name: what the application
// stored under it, since it picks the name from the type.
func contentTypeOf(key string) string {
	switch strings.ToLower(path.Ext(key)) {
	case ".webm":
		return "video/webm"
	case ".mp4":
		return "video/mp4"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	}
	return "application/octet-stream"
}

// splitPrefix parts a key prefix into the directory to look in and the
// start of the names wanted there: "s/screenshots/" is ("s/screenshots",
// ""), "s/17" is ("s", "17"). ok is false for a prefix no valid key can
// have.
func splitPrefix(prefix string) (dir string, ok bool) {
	i := strings.LastIndex(prefix, "/")
	if i < 0 {
		return ".", prefix == "" || !strings.HasPrefix(prefix, ".")
	}
	dir = prefix[:i]
	return dir, checkKey(dir) == nil
}

// List returns the files under a key prefix, in key order.
func (d *Disk) List(ctx context.Context, prefix string) ([]models.StoredObject, error) {
	dir, ok := splitPrefix(prefix)
	if !ok {
		return nil, nil
	}
	var out []models.StoredObject
	err := fs.WalkDir(d.root.FS(), dir, func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			if p == dir && errors.Is(err, fs.ErrNotExist) {
				return fs.SkipAll
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == dir {
			return nil
		}
		if strings.HasPrefix(de.Name(), ".") {
			if de.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if de.IsDir() {
			// Only directories whose files can start with the prefix.
			if !strings.HasPrefix(p+"/", prefix) {
				return fs.SkipDir
			}
			return nil
		}
		if !de.Type().IsRegular() || !strings.HasPrefix(p, prefix) {
			return nil
		}
		info, err := de.Info()
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		out = append(out, models.StoredObject{Key: p, Size: info.Size(), Modified: info.ModTime()})
		if len(out) >= maxListed {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("media: listing %q: %w", prefix, err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out, nil
}

// DeletePrefix removes every file under a key prefix, and the directories
// it leaves empty, and returns how many files it removed. An empty prefix
// is refused: it would delete every recording.
func (d *Disk) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	if strings.Trim(prefix, "/") == "" {
		return 0, errors.New("media: refusing to delete with an empty prefix")
	}
	deleted := 0
	for {
		objs, err := d.List(ctx, prefix)
		if err != nil || len(objs) == 0 {
			if err == nil && strings.HasSuffix(prefix, "/") {
				// A whole directory: what Put left behind in it too.
				err = d.root.RemoveAll(strings.TrimSuffix(prefix, "/"))
				d.removeEmpty(path.Dir(strings.TrimSuffix(prefix, "/")))
			}
			return deleted, err
		}
		dirs := map[string]bool{}
		for _, o := range objs {
			if err := d.root.Remove(o.Key); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return deleted, fmt.Errorf("media: deleting %q: %w", o.Key, err)
			}
			deleted++
			dirs[path.Dir(o.Key)] = true
		}
		for dir := range dirs {
			d.removeEmpty(dir)
		}
	}
}

// removeEmpty removes dir and its parents while they are empty.
func (d *Disk) removeEmpty(dir string) {
	for ; dir != "." && dir != "/" && dir != ""; dir = path.Dir(dir) {
		if d.root.Remove(dir) != nil {
			return
		}
	}
}

// Ping checks that a file can be written in the directory.
func (d *Disk) Ping(context.Context) error {
	name := tempName(".")
	if err := d.root.WriteFile(name, []byte("ok"), 0o640); err != nil {
		return fmt.Errorf("media: the recordings directory %s is not writable: %w", d.dir, err)
	}
	return d.root.Remove(name)
}

// Space reports the free and total bytes of the disk the directory is on.
func (d *Disk) Space() (free, total int64, err error) { return diskSpace(d.dir) }

// Usage reports what the recordings take and the disk's free space. It
// walks every file, so it is for the admin's report, not for each upload.
func (d *Disk) Usage(ctx context.Context) (*models.StorageUsage, error) {
	u := &models.StorageUsage{FreeBytes: -1}
	err := fs.WalkDir(d.root.FS(), ".", func(p string, de fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p != "." && strings.HasPrefix(de.Name(), ".") {
			if de.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if de.Type().IsRegular() {
			if info, err := de.Info(); err == nil {
				u.BucketBytes += info.Size()
				u.BucketObjects++
			}
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("media: measuring %s: %w", d.dir, err)
	}
	if d.limit > 0 {
		limit := d.limit
		u.QuotaBytes = &limit
	}
	node := models.NodeDisk{ID: "local", Hostname: d.dir, Up: true}
	if free, total, err := d.Space(); err == nil {
		u.FreeBytes, node.Available, node.Total = free, free, total
	}
	u.Nodes = []models.NodeDisk{node}
	return u, nil
}
