// Package pathguard decides whether a path lies inside a set of folders.
// Atlas uses it to stay inside media.roots and out of media.exclude,
// whatever path another app reports.
package pathguard

import (
	"path/filepath"
	"strings"
)

// Inside reports whether path is one of dirs or lies beneath one. The
// comparison is on cleaned absolute paths and whole path elements, so
// /data/tv-old is not inside /data/tv. It does not touch the disk and so
// does not follow symlinks; resolve the path first where that matters.
func Inside(path string, dirs []string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	p := filepath.Clean(path)
	for _, d := range dirs {
		d = filepath.Clean(d)
		if p == d {
			return true
		}
		prefix := d
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if strings.HasPrefix(p, prefix) {
			return true
		}
	}
	return false
}
