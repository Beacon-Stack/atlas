// Package scan keeps Atlas's inventory of the files in each library in
// step with the disk.
//
// The rule every change here must keep: a scan that could not see the
// disk properly records nothing as gone. A share that is not mounted, or
// stops answering half-way, looks exactly like a library whose files
// were all deleted.
package scan

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/beacon-stack/atlas/internal/core/classify"
	"github.com/beacon-stack/atlas/internal/core/pathguard"
	"github.com/beacon-stack/atlas/internal/core/sources"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

// batchSize is how many rows one transaction writes. The database has a
// single connection, so short transactions let the API answer in between.
const batchSize = 200

// Mass disappearance: when at least massMin known files and more than
// massShare of them are not found, the scan records nothing as missing.
const (
	massMin   = 10
	massShare = 0.2
)

// Status is the state of one library's scan, for the API.
type Status struct {
	LibraryID string
	Running   bool
	// Stage is StageFiles while the folders are walked, StageDetails
	// while ffprobe reads the videos and StageFingerprints while their
	// bytes are sampled. Empty when nothing runs.
	Stage string
	// Found is how many files the walk has seen so far.
	Found int
	// ProbeDone of ProbeTotal videos are done, in the two later stages.
	ProbeDone, ProbeTotal int
}

// Stages of a scan.
const (
	StageFiles   = "files"
	StageDetails = "details"
)

// Outcome is what one scan of one library did.
type Outcome struct {
	Found, Added, Changed, Missing, Removed int
	// HeldBack: too many files were not found, so none was marked missing.
	HeldBack bool
}

// Scanner walks libraries and stores what it finds.
type Scanner struct {
	db      *sql.DB
	q       *dbgen.Queries
	checker sources.Checker
	stall   time.Duration
	logger  *slog.Logger
	now     func() time.Time

	// runMu lets one pass run at a time.
	runMu sync.Mutex

	// scanning is true while a pass runs.
	scanning atomic.Bool

	mu     sync.Mutex
	status map[string]Status
	runs   map[string]Run

	wake chan struct{}

	// afterWalk runs once the folders are listed, before track details.
	afterWalk func(context.Context)

	// prober reads track details; nil leaves that stage out.
	prober       Prober
	probeWorkers int

	metrics *scanMetrics // nil when not instrumented
}

// New builds a scanner. stall is how long the disk may stay silent
// before a walk is abandoned.
func New(db *sql.DB, checker sources.Checker, stall time.Duration, logger *slog.Logger) *Scanner {
	if stall <= 0 {
		stall = time.Minute
	}
	return &Scanner{
		db: db, q: dbgen.New(db), checker: checker, stall: stall,
		logger: logger, now: time.Now, status: map[string]Status{}, runs: map[string]Run{}, wake: make(chan struct{}, 1),
	}
}

// SetAfterWalk sets a step to run in each pass once every library's
// files are listed (comparing them with what the owning apps track).
// Call it before Run.
func (s *Scanner) SetAfterWalk(fn func(context.Context)) { s.afterWalk = fn }

// Wake asks the background loop to scan every library now.
func (s *Scanner) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Statuses returns the scan state per library id.
func (s *Scanner) Statuses() map[string]Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]Status, len(s.status))
	for k, v := range s.status {
		out[k] = v
	}
	return out
}

// Scanning reports whether a pass over the libraries is running.
func (s *Scanner) Scanning() bool { return s.scanning.Load() }

// Runs returns, per library id, how its last finished scan went. A
// library not scanned since Atlas started is not in it.
func (s *Scanner) Runs() map[string]Run {
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.runs)
}

func (s *Scanner) setStatus(st Status) {
	s.mu.Lock()
	s.status[st.LibraryID] = st
	s.mu.Unlock()
}

// Run scans every library once ready is closed (the libraries are
// known), then every interval and whenever Wake is called.
func (s *Scanner) Run(ctx context.Context, ready <-chan struct{}, interval time.Duration) {
	select {
	case <-ready:
	case <-ctx.Done():
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		s.ScanAll(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// ScanAll scans each library in turn. A failure in one is recorded on
// that library and does not stop the others.
func (s *Scanner) ScanAll(ctx context.Context) {
	s.runMu.Lock()
	defer s.runMu.Unlock()
	s.scanning.Store(true)
	defer s.scanning.Store(false)
	began := s.now()
	libs, err := s.q.ListLibraries(ctx)
	if err != nil {
		s.logger.Warn("scan: could not list the libraries", "error", err)
		return
	}
	for _, lib := range libs {
		if ctx.Err() != nil {
			return
		}
		started := s.now()
		out, err := s.scanLibrary(ctx, lib)
		if !errors.Is(err, context.Canceled) {
			s.metrics.scanned(lib.ID, out, err)
			s.mu.Lock()
			s.runs[lib.ID] = Run{Started: started, Finished: s.now(), Found: out.Found}
			s.mu.Unlock()
		}
		switch {
		case errors.Is(err, context.Canceled):
			return
		case err != nil:
			s.logger.Warn("scan failed", "library", lib.Name, "error", err)
			_ = s.q.SetLibraryScanError(ctx, dbgen.SetLibraryScanErrorParams{LastScanError: err.Error(), ID: lib.ID})
		default:
			s.logger.Info("scan finished", "library", lib.Name, "found", out.Found, "added", out.Added,
				"changed", out.Changed, "missing", out.Missing, "removed", out.Removed)
		}
	}
	if s.afterWalk != nil && ctx.Err() == nil {
		s.afterWalk(ctx)
	}
	// Track details come after every library is listed, so the lists
	// appear without waiting for ffprobe.
	for _, lib := range libs {
		if ctx.Err() != nil {
			return
		}
		if s.prober == nil || !s.prober.Available() {
			break
		}
		ok, failed, err := s.probeLibrary(ctx, lib)
		if ctx.Err() == nil {
			s.metrics.details(lib.ID, ok, failed, err)
		}
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			s.logger.Warn("reading track details stopped", "library", lib.Name, "read", ok, "failed", failed, "error", err)
		case ok+failed > 0:
			s.logger.Info("track details read", "library", lib.Name, "read", ok, "failed", failed)
		}
	}
	for _, lib := range libs {
		if ctx.Err() != nil {
			return
		}
		s.fingerprint(ctx, lib)
	}
	if ctx.Err() == nil {
		s.metrics.pass(s.now().Sub(began))
	}
}

func (s *Scanner) fingerprint(ctx context.Context, lib dbgen.Library) {
	done, err := s.fingerprintLibrary(ctx, lib)
	if ctx.Err() == nil {
		s.metrics.fingerprints(lib.ID, done, err)
	}
	switch {
	case ctx.Err() != nil:
	case err != nil:
		s.logger.Warn("fingerprinting stopped", "library", lib.Name, "done", done, "error", err)
	case done > 0:
		s.logger.Info("videos fingerprinted", "library", lib.Name, "done", done)
	}
}

func (s *Scanner) scanLibrary(ctx context.Context, lib dbgen.Library) (Outcome, error) {
	// Look again right now: the state in the database may be minutes old.
	if reach := s.checker.Check(lib.RootPath); reach.State != sources.StateOK {
		return Outcome{}, fmt.Errorf("not scanned: %s", reach.Detail)
	}
	root, err := filepath.EvalSymlinks(lib.RootPath)
	if err != nil {
		return Outcome{}, fmt.Errorf("not scanned: %w", err)
	}

	s.setStatus(Status{LibraryID: lib.ID, Running: true, Stage: StageFiles})
	defer s.setStatus(Status{LibraryID: lib.ID})

	files, blind, err := walk(ctx, root, lib.RootPath, s.checker.ExcludeResolved(), s.stall, func(n int) {
		s.setStatus(Status{LibraryID: lib.ID, Running: true, Stage: StageFiles, Found: n})
	})
	if err != nil {
		return Outcome{}, err
	}
	// The folder was not empty a moment ago. Finding nothing in it now
	// means it went away during the walk.
	if len(files) == 0 {
		return Outcome{}, errors.New("not recorded: the folder had no files in it; its share may have gone offline")
	}
	return s.store(ctx, lib, files, blind)
}

type change struct {
	kind  int // 0 insert, 1 update, 2 mark missing, 3 delete, 4 new class only
	id    string
	found found
}

func (s *Scanner) store(ctx context.Context, lib dbgen.Library, files []found, blind []unreadable) (Outcome, error) {
	known, err := s.q.ListFileStatsByLibrary(ctx, lib.ID)
	if err != nil {
		return Outcome{}, err
	}
	byPath := make(map[string]dbgen.ListFileStatsByLibraryRow, len(known))
	present := 0
	for _, k := range known {
		byPath[k.Path] = k
		if k.MissingSince == nil {
			present++
		}
	}

	var out Outcome
	out.Found = len(files)
	var changes []change
	seen := make(map[string]bool, len(files))
	for _, f := range files {
		// Rows keep the path as the owning app writes it, under the
		// library's own root, even when that root is a symlink.
		f.path = filepath.Join(lib.RootPath, f.relPath)
		seen[f.path] = true
		k, ok := byPath[f.path]
		switch {
		case !ok:
			changes = append(changes, change{kind: 0, found: f})
			out.Added++
		case k.MissingSince != nil || k.SizeBytes != f.size || k.MtimeNs != f.mtimeNs || k.Inode != f.inode || k.Nlink != f.nlink:
			changes = append(changes, change{kind: 1, id: k.ID, found: f})
			out.Changed++
		case k.Class != classify.Class(f.relPath):
			// The file is as it was; the rules that sort files by name
			// are not. What was read from it stays good.
			changes = append(changes, change{kind: 4, id: k.ID, found: f})
		}
	}

	// Folders the walk could not read, by the path their files are
	// recorded under.
	blindPaths := make([]string, len(blind))
	for i, b := range blind {
		blindPaths[i] = filepath.Join(lib.RootPath, b.relPath)
	}

	var gone []dbgen.ListFileStatsByLibraryRow
	newlyGone := 0
	for _, k := range known {
		if seen[k.Path] {
			continue
		}
		// Nothing is known this time about a file under a folder that
		// could not be read. Its row stays exactly as it is.
		if pathguard.Inside(k.Path, blindPaths) {
			continue
		}
		// A file the scan no longer records (the rules for what to leave
		// out changed) has not disappeared. Its row goes at once and it
		// does not count towards a mass disappearance.
		if rel, err := filepath.Rel(lib.RootPath, k.Path); err == nil && classify.Skipped(rel) {
			changes = append(changes, change{kind: 3, id: k.ID})
			out.Removed++
			if k.MissingSince == nil {
				present--
			}
			continue
		}
		gone = append(gone, k)
		if k.MissingSince == nil {
			newlyGone++
		}
	}
	massGone := present >= massMin && float64(newlyGone) > massShare*float64(present)
	if !massGone {
		for _, k := range gone {
			if k.MissingSince == nil {
				changes = append(changes, change{kind: 2, id: k.ID})
				out.Missing++
			} else {
				// Not found twice in a row: it is gone.
				changes = append(changes, change{kind: 3, id: k.ID})
				out.Removed++
			}
		}
	}

	now := s.now().UTC().Format(time.RFC3339)
	for start := 0; start < len(changes); start += batchSize {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		end := min(start+batchSize, len(changes))
		if err := s.apply(ctx, lib.ID, changes[start:end], now); err != nil {
			return out, err
		}
	}

	if err := s.storeUnreadable(ctx, lib.ID, blind, blindPaths, now); err != nil {
		return out, err
	}

	scanErr := ""
	if massGone {
		out.HeldBack = true
		scanErr = fmt.Sprintf("%d of %d files were not found. That is too many to be believed at once, so none was marked missing. If they really are gone, Atlas goes on listing them for now.", newlyGone, present)
	}
	if err := s.q.SetLibraryScanResult(ctx, dbgen.SetLibraryScanResultParams{At: &now, Error: scanErr, ID: lib.ID}); err != nil {
		return out, err
	}
	return out, nil
}

// storeUnreadable brings the library's list of folders that could not be
// read in step with what this walk found: new ones are added, and ones
// the walk could read again (or no longer found) are dropped.
func (s *Scanner) storeUnreadable(ctx context.Context, libraryID string, blind []unreadable, paths []string, now string) error {
	before, err := s.q.ListUnreadableFoldersByLibrary(ctx, libraryID)
	if err != nil || (len(before) == 0 && len(blind) == 0) {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	still := make(map[string]bool, len(blind))
	for i, b := range blind {
		still[paths[i]] = true
		if err := q.UpsertUnreadableFolder(ctx, dbgen.UpsertUnreadableFolderParams{
			LibraryID: libraryID, Path: paths[i], Detail: b.detail, Since: now,
		}); err != nil {
			return err
		}
	}
	for _, f := range before {
		if still[f.Path] {
			continue
		}
		if err := q.DeleteUnreadableFolder(ctx, dbgen.DeleteUnreadableFolderParams{LibraryID: libraryID, Path: f.Path}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// apply writes one batch in a transaction. Only the transaction's
// queries are used inside it: the database has one connection.
func (s *Scanner) apply(ctx context.Context, libraryID string, batch []change, now string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	for _, c := range batch {
		f := c.found
		switch c.kind {
		case 0:
			name := filepath.Base(f.path)
			err = q.InsertFile(ctx, dbgen.InsertFileParams{
				ID: uuid.NewString(), LibraryID: libraryID, Path: f.path, RelPath: f.relPath,
				Dir: filepath.Dir(f.path), Name: name, Ext: classify.Ext(name), Class: classify.Class(f.relPath),
				SizeBytes: f.size, MtimeNs: f.mtimeNs, Dev: f.dev, Inode: f.inode, Nlink: f.nlink,
				FirstSeenAt: now, LastSeenAt: now,
			})
		case 1:
			err = q.UpdateFileSeen(ctx, dbgen.UpdateFileSeenParams{
				Class: classify.Class(f.relPath), SizeBytes: f.size, MtimeNs: f.mtimeNs,
				Dev: f.dev, Inode: f.inode, Nlink: f.nlink, LastSeenAt: now, ID: c.id,
			})
		case 2:
			err = q.MarkFileMissing(ctx, dbgen.MarkFileMissingParams{MissingSince: &now, ID: c.id})
		case 3:
			err = q.DeleteFile(ctx, c.id)
		case 4:
			err = q.SetFileClass(ctx, dbgen.SetFileClassParams{Class: classify.Class(f.relPath), ID: c.id})
		}
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}
