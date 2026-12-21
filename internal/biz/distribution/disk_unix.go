//go:build unix

package distribution

import "syscall"

// diskSpace reports the free and total bytes of the file system holding path.
// Free counts only space an unprivileged user may use.
func diskSpace(path string) (free, total int64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, false
	}
	size := int64(st.Bsize) // uint32 on some systems
	return int64(st.Bavail) * size, int64(st.Blocks) * size, true
}
