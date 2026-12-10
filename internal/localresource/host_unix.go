//go:build linux || darwin

package localresource

import "golang.org/x/sys/unix"

func diskFree(dir string) (uint64, bool) {
	var st unix.Statfs_t
	if unix.Statfs(dir, &st) != nil {
		return 0, false
	}
	// Bavail is what an unprivileged user may still write.
	return uint64(st.Bavail) * uint64(st.Bsize), true
}
