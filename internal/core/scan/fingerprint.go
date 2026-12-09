package scan

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/beacon-stack/atlas/internal/core/fingerprint"
	"github.com/beacon-stack/atlas/internal/core/sources"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

// StageFingerprints is the stage that samples each video's bytes.
const StageFingerprints = "fingerprints"

// errSlow is returned when one file's samples took longer than the
// stall timeout to read.
var errSlow = errors.New("the file did not answer in time")

// sampleWithin runs fingerprint.Sample but gives up after limit. A read
// from a dead network share can block for ever; the goroutine is then
// left behind, and the caller stops the stage so no more pile up.
func sampleWithin(ctx context.Context, path string, limit time.Duration) (string, error) {
	type result struct {
		hash string
		err  error
	}
	ch := make(chan result, 1)
	go func() {
		h, err := fingerprint.Sample(path)
		ch <- result{h, err}
	}()
	t := time.NewTimer(limit)
	defer t.Stop()
	select {
	case r := <-ch:
		return r.hash, r.err
	case <-t.C:
		return "", errSlow
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// fingerprintLibrary samples every video that has no fingerprint since
// it last changed. A file that cannot be read is left without one and
// tried again in the next pass; nothing is recorded about the failure.
func (s *Scanner) fingerprintLibrary(ctx context.Context, lib dbgen.Library) (done int, err error) {
	if reach := s.checker.Check(lib.RootPath); reach.State != sources.StateOK {
		return 0, nil
	}
	todo, err := s.q.ListFilesToFingerprint(ctx, lib.ID)
	if err != nil || len(todo) == 0 {
		return 0, err
	}
	status := Status{LibraryID: lib.ID, Running: true, Stage: StageFingerprints, ProbeTotal: len(todo)}
	s.setStatus(status)
	defer s.setStatus(Status{LibraryID: lib.ID})

	for i, f := range todo {
		if err := ctx.Err(); err != nil {
			return done, err
		}
		hash, err := sampleWithin(ctx, f.Path, s.stall)
		switch {
		case errors.Is(err, errSlow):
			return done, fmt.Errorf("stopped at %s: %w", f.Path, err)
		case err != nil:
			if ctx.Err() != nil {
				return done, ctx.Err()
			}
			// The file, or the whole share? Do not walk on through a
			// library that has gone away.
			if reach := s.checker.Check(lib.RootPath); reach.State != sources.StateOK {
				return done, fmt.Errorf("the library folder stopped answering: %s", reach.Detail)
			}
		default:
			if err := s.q.SetFileSampleHash(ctx, dbgen.SetFileSampleHashParams{SampleHash: hash, ID: f.ID}); err != nil {
				return done, err
			}
			done++
		}
		status.ProbeDone = i + 1
		s.setStatus(status)
	}
	return done, nil
}
