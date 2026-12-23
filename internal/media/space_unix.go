//go:build linux || darwin || freebsd

package media

import "syscall"

// diskSpace reports the bytes free to an unprivileged user and the total
// bytes of the filesystem dir is on.
func diskSpace(dir string) (free, total int64, err error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, 0, err
	}
	bsize := int64(st.Bsize)
	return int64(st.Bavail) * bsize, int64(st.Blocks) * bsize, nil
}
