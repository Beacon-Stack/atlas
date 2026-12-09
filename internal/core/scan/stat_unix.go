//go:build unix

package scan

import (
	"io/fs"
	"syscall"
)

// ids returns the device, inode and link count of a file. Two paths with
// the same inode on one mount are the same file (hardlinks).
func ids(info fs.FileInfo) (dev, inode, nlink int64) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, 1
	}
	//nolint:gosec,unconvert // field widths differ per platform; the values are identifiers, not quantities
	return int64(st.Dev), int64(st.Ino), int64(st.Nlink)
}
