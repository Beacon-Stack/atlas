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

// unreadable is a folder the walk could not list, or could not read
// every entry of. relPath is its path below the library folder.
type unreadable struct {
	relPath string
	detail  string
}

// why returns the cause of a file-system error without the path, which
// is shown beside it: "permission denied".
func why(err error) string {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err.Error()
	}
	return err.Error()
}

// errStalled is returned when the disk stopped answering mid-walk.
var errStalled = errors.New("the folder stopped answering; its share may be offline")

// walkDir lists a folder tree. A test puts a disk that stops answering
// in its place.
var walkDir = filepath.WalkDir

// walk lists every regular file under root. Symlinks are not followed
// and not recorded: a link is another name, not another file, and one
// that points at its own parent would never end. Folders in exclude,
// system folders and disc copies (classify.SkipDir, SkipFile) are left
// out.
//
// root is the library folder with symlinks followed; libRoot is the same
// folder as the owning app names it. A folder is excluded when either of
// its two names is in exclude, so the exclude list works whichever way
// it was written.
//
// A folder that cannot be listed, or holds a file that cannot be
// examined, is returned in the second result and nothing beneath it is
// trusted: the caller must not take its files for gone.
//
// progress is called with the running count. If no entry arrives for
// stall, walk gives up with errStalled and leaves its goroutine behind:
// a hard network mount that is down blocks rather than fails, and there
// is no way to interrupt the call.
func walk(ctx context.Context, root, libRoot string, exclude []string, stall time.Duration, progress func(int)) ([]found, []unreadable, error) {
	type result struct {
		files []found
		blind []unreadable
		err   error
	}
	var last atomic.Int64
	last.Store(time.Now().UnixNano())
	var count atomic.Int64
	done := make(chan result, 1)

	go func() {
		var files []found
		var blind []unreadable
		blindSeen := map[string]bool{}
		markBlind := func(dir string, cause error) {
			rel, err := filepath.Rel(root, dir)
			if err != nil || blindSeen[rel] {
				return
			}
			blindSeen[rel] = true
			blind = append(blind, unreadable{relPath: rel, detail: why(cause)})
		}
		err := walkDir(root, func(path string, d fs.DirEntry, err error) error {
			last.Store(time.Now().UnixNano())
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			if err != nil {
				if path == root {
					return err
				}
				// One unreadable folder does not end the scan. It is
				// reported, and whatever was listed of it is not used.
				if d != nil && d.IsDir() {
					markBlind(path, err)
					return fs.SkipDir
				}
				markBlind(filepath.Dir(path), err)
				return nil
			}
			if d.IsDir() {
				if path == root {
					return nil
				}
				if classify.SkipDir(d.Name()) || pathguard.Inside(path, exclude) {
					return fs.SkipDir
				}
				if rel, err := filepath.Rel(root, path); err == nil && pathguard.Inside(filepath.Join(libRoot, rel), exclude) {
					return fs.SkipDir
				}
				return nil
			}
			if !d.Type().IsRegular() || classify.SkipFile(d.Name()) {
				return nil
			}
			// A file that vanished between the listing and the stat, or
			// whose path cannot be made relative, is simply not seen.
			// One that is there but cannot be examined makes its
			// folder unreadable: it must not be taken for gone.
			info, infoErr := d.Info()
			rel, relErr := filepath.Rel(root, path)
			if infoErr != nil || relErr != nil {
				if infoErr != nil && !errors.Is(infoErr, fs.ErrNotExist) {
					markBlind(filepath.Dir(path), infoErr)
				}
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
		done <- result{files, blind, err}
	}()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case r := <-done:
			return r.files, r.blind, r.err
		case <-tick.C:
			if progress != nil {
				progress(int(count.Load()))
			}
			if time.Since(time.Unix(0, last.Load())) > stall {
				return nil, nil, errStalled
			}
		}
	}
}
