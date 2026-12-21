package web

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"

	"github.com/knadh/stuffbin"
)

// Static files are linked as /static/<path>?v=<assetVersion>. A request
// for the current version may be cached for good (immutable); any other
// (none, or an old page's) only for an hour.
const (
	cacheVersioned   = "public, max-age=31536000, immutable"
	cacheUnversioned = "public, max-age=3600"
)

// assetVersion is a short hash of every file under /static/, paths and
// contents, so it changes exactly when a release changes a static file and
// is the same across restarts and across servers running one build.
func assetVersion(fs stuffbin.FileSystem) (string, error) {
	var paths []string
	for _, p := range fs.List() {
		if strings.HasPrefix(p, "/static/") {
			paths = append(paths, p)
		}
	}
	slices.Sort(paths)
	h := sha256.New()
	for _, p := range paths {
		b, err := fs.Read(p)
		if err != nil {
			return "", err
		}
		h.Write([]byte(p))
		h.Write([]byte{0})
		h.Write(b)
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}
