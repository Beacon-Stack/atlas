package sources

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/beacon-stack/atlas/internal/core/pathguard"
)

// Library states. Only an "ok" library is ever scanned.
const (
	StateOK          = "ok"
	StateUnreachable = "unreachable"
	StateEmpty       = "empty"
	StateExcluded    = "excluded"
)

// Reach is what Atlas found when it looked for a library folder.
type Reach struct {
	State  string
	Detail string
}

// Checker decides whether Atlas can see a library folder.
type Checker struct {
	// Roots is the outer bound (media.roots); Exclude is media.exclude.
	Roots   []string
	Exclude []string
	// Timeout bounds the disk check. A network share that is down can
	// block a stat forever rather than fail.
	Timeout time.Duration
}

// Check looks for the folder at path, the path as the owning app sees it.
// Atlas has to see the same folder at the same path, which holds when
// every app mounts the media share the same way.
func (c Checker) Check(path string) Reach {
	if !filepath.IsAbs(path) {
		return Reach{StateUnreachable, "The library path is not an absolute path."}
	}
	path = filepath.Clean(path)
	if pathguard.Inside(path, c.Exclude) {
		return Reach{StateExcluded, "This folder is on Atlas's exclude list (ATLAS_MEDIA_EXCLUDE)."}
	}
	if !pathguard.Inside(path, c.Roots) {
		return Reach{StateUnreachable, "This folder is outside the folders Atlas may read (ATLAS_MEDIA_ROOTS)."}
	}

	timeout := c.Timeout
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	// The goroutine is left behind if the share never answers; it holds
	// nothing but a file descriptor and ends when the share comes back.
	done := make(chan Reach, 1)
	go func() { done <- c.look(path) }()
	select {
	case r := <-done:
		return r
	case <-time.After(timeout):
		return Reach{StateUnreachable, "The folder did not answer in time. The share it is on may be offline."}
	}
}

// ExcludeResolved returns the exclude list and, added to it, where each
// entry really is once symlinks are followed. A library reached through
// a symlink is walked at its real path, so a folder excluded by the name
// the apps use ("/data/tv/downloads") has to be known by its real path
// too. An entry that cannot be resolved (it does not exist) stays as
// written.
func (c Checker) ExcludeResolved() []string {
	out := append([]string{}, c.Exclude...)
	for _, e := range c.Exclude {
		if real, err := filepath.EvalSymlinks(e); err == nil && real != filepath.Clean(e) {
			out = append(out, real)
		}
	}
	return out
}

func (c Checker) look(path string) Reach {
	// A symlink must not lead out of the allowed folders.
	real, err := filepath.EvalSymlinks(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return Reach{StateUnreachable, "Atlas cannot find this folder. It must be mounted in Atlas at the same path the owning app uses."}
		}
		return Reach{StateUnreachable, "Atlas cannot open this folder: " + err.Error()}
	}
	if pathguard.Inside(real, c.ExcludeResolved()) {
		return Reach{StateExcluded, "This folder leads into Atlas's exclude list (ATLAS_MEDIA_EXCLUDE)."}
	}
	if !pathguard.Inside(real, c.Roots) {
		return Reach{StateUnreachable, "This folder leads outside the folders Atlas may read (ATLAS_MEDIA_ROOTS)."}
	}
	st, err := os.Stat(real)
	if err != nil {
		return Reach{StateUnreachable, "Atlas cannot open this folder: " + err.Error()}
	}
	if !st.IsDir() {
		return Reach{StateUnreachable, "This path is a file, not a folder."}
	}
	d, err := os.Open(real)
	if err != nil {
		return Reach{StateUnreachable, "Atlas is not allowed to list this folder: " + err.Error()}
	}
	defer d.Close()
	if _, err := d.Readdirnames(1); err != nil {
		if errors.Is(err, io.EOF) {
			// An unmounted share looks exactly like this, so an empty
			// folder is never treated as "everything was deleted".
			return Reach{StateEmpty, "The folder is empty. If it should not be, its share may not be mounted."}
		}
		return Reach{StateUnreachable, "Atlas is not allowed to list this folder: " + err.Error()}
	}
	return Reach{StateOK, ""}
}
