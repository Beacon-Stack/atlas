package scan

import (
	"context"
	"errors"
	"io/fs"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/beacon-stack/atlas/internal/core/classify"
	"github.com/beacon-stack/atlas/internal/core/pathguard"
)

// found is one file as the disk describes it.
type found struct {
	path    string
	relPath string
	size    int64
	mtimeNs int64
	dev     int64
	inode   int64
	nlink   int64
}

// errStalled is returned when the disk stopped answering mid-walk.
var errStalled = errors.New("the folder stopped answering; its share may be offline")

// walk lists every regular file under root. Symlinks are not followed
// and not recorded: a link is another name, not another file, and one
// that points at its own parent would never end. Folders in exclude,
// system folders and disc copies (classify.SkipDir, SkipFile) are left
// out.
//
// progress is called with the running count. If no entry arrives for
// stall, walk gives up with errStalled and leaves its goroutine behind:
// a hard network mount that is down blocks rather than fails, and there
// is no way to interrupt the call.
func walk(ctx context.Context, root string, exclude []string, stall time.Duration, progress func(int)) ([]found, error) {
	type result struct {
		files []found
		err   error
	}
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	var count atomic.Int64
	done := make(chan result, 1)

	go func() {
		var files []found
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			last.Store(time.Now().UnixNano())
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if err != nil {
				if path == root {
					return err
				}
				// One unreadable folder does not end the scan; its
				// files simply are not seen this time.
				if d != nil && d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if d.IsDir() {
				if path != root && (classify.SkipDir(d.Name()) || pathguard.Inside(path, exclude)) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || classify.SkipFile(d.Name()) {
				return nil
			}
			// A file that vanished between the listing and the stat, or
			// whose path cannot be made relative, is simply not seen.
			info, infoErr := d.Info()
			rel, relErr := filepath.Rel(root, path)
			if infoErr != nil || relErr != nil {
				return nil //nolint:nilerr // one unreadable entry must not end the scan
			}
			dev, inode, nlink := ids(info)
			files = append(files, found{
				path: path, relPath: rel, size: info.Size(), mtimeNs: info.ModTime().UnixNano(),
				dev: dev, inode: inode, nlink: nlink,
			})
			count.Add(1)
			return nil
		})
		done <- result{files, err}
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case r := <-done:
			return r.files, r.err
		case <-tick.C:
			if progress != nil {
				progress(int(count.Load()))
			}
			if time.Since(time.Unix(0, last.Load())) > stall {
				return nil, errStalled
			}
		}
	}
}
