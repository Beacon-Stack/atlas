//go:build !unix

package scan

import "io/fs"

// ids is not available here; every file counts as its own.
func ids(fs.FileInfo) (dev, inode, nlink int64) { return 0, 0, 1 }
