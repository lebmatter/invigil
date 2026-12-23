//go:build !(linux || darwin || freebsd)

package media

import "errors"

// diskSpace is not known on this system.
func diskSpace(string) (free, total int64, err error) {
	return 0, 0, errors.New("media: free disk space is not known on this system")
}
