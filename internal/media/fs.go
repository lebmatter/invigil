// Package media holds the storage backends for uploaded files.
package media

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FS stores uploads as files in one directory.
type FS struct{ dir string }

// NewFS returns a filesystem store rooted at dir, creating it if needed.
func NewFS(dir string) (*FS, error) {
	if dir == "" {
		return nil, errors.New("media: upload directory is not set")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("media: creating upload directory: %w", err)
	}
	return &FS{dir: abs}, nil
}

// Provider implements core.UploadStore.
func (f *FS) Provider() string { return "filesystem" }

// path maps a file name to a path inside the directory. Names with a
// directory part are refused, so a name can never escape the directory.
func (f *FS) path(name string) (string, error) {
	if name == "" || name != filepath.Base(name) || strings.HasPrefix(name, ".") {
		return "", fmt.Errorf("media: invalid file name %q", name)
	}
	return filepath.Join(f.dir, name), nil
}

// Put writes a file. It is written under a temporary name and renamed, so
// a reader never sees a partial file.
func (f *FS) Put(name string, data []byte, _ string) error {
	p, err := f.path(name)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(f.dir, ".upload-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), 0o640); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

// Get reads a file.
func (f *FS) Get(name string) ([]byte, error) {
	p, err := f.path(name)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(p)
}

// Delete removes a file. A missing file is not an error.
func (f *FS) Delete(name string) error {
	p, err := f.path(name)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
