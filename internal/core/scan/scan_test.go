package scan

import (
	"context"
	"database/sql"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/beacon-stack/atlas/internal/core/sources"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/testutil"
)

type env struct {
	t    *testing.T
	db   *sql.DB
	q    *dbgen.Queries
	s    *Scanner
	root string // media root
	lib  string // library folder
}

// newEnv makes a media root holding a "movies" library with n movies.
func newEnv(t *testing.T, n int) *env {
	t.Helper()
	root := testutil.MediaRoot(t)
	lib := filepath.Join(root, "movies")
	for i := range n {
		testutil.WriteFile(t, filepath.Join(lib, fmt.Sprintf("Movie %02d (2020)", i), fmt.Sprintf("Movie %02d.mkv", i)), "video")
	}
	db := testutil.DB(t)
	q := dbgen.New(db)
	const now = "2026-01-01T00:00:00Z"
	ctx := context.Background()
	if _, err := q.UpsertSource(ctx, dbgen.UpsertSourceParams{ID: "s1", PulseServiceID: "p1", Name: "prism", Kind: "movies", ApiUrl: "http://prism", Status: "online", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.UpsertLibrary(ctx, dbgen.UpsertLibraryParams{ID: "l1", SourceID: "s1", OwnerLibraryID: "o1", Name: "Movies", RootPath: lib, State: "ok", CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	checker := sources.Checker{Roots: []string{root}, Exclude: []string{filepath.Join(root, "torrents")}, Timeout: 5 * time.Second}
	s := New(db, checker, 5*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return &env{t: t, db: db, q: q, s: s, root: root, lib: lib}
}

func (e *env) scan() {
	e.t.Helper()
	e.s.ScanAll(context.Background())
}

// rows returns class and missing mark by path relative to the library.
func (e *env) rows() map[string]dbgen.File {
	e.t.Helper()
	rs, err := e.db.Query(`SELECT id FROM files`)
	if err != nil {
		e.t.Fatal(err)
	}
	var ids []string
	for rs.Next() {
		var id string
		if err := rs.Scan(&id); err != nil {
			e.t.Fatal(err)
		}
		ids = append(ids, id)
	}
	_ = rs.Close()
	out := map[string]dbgen.File{}
	for _, id := range ids {
		f, err := e.q.GetFile(context.Background(), id)
		if err != nil {
			e.t.Fatal(err)
		}
		out[f.RelPath] = f
	}
	return out
}

func (e *env) library() dbgen.Library {
	e.t.Helper()
	l, err := e.q.GetLibrary(context.Background(), "l1")
	if err != nil {
		e.t.Fatal(err)
	}
	return l
}

func (e *env) missing() int {
	n := 0
	for _, f := range e.rows() {
		if f.MissingSince != nil {
			n++
		}
	}
	return n
}

func TestScan_RecordsEveryFileAndLeavesOutWhatItShould(t *testing.T) {
	e := newEnv(t, 2)
	movie := filepath.Join(e.lib, "Movie 00 (2020)")
	testutil.WriteFile(t, filepath.Join(movie, "Movie 00.en.srt"), "sub")
	testutil.WriteFile(t, filepath.Join(movie, "Sample", "sample.mkv"), "s")
	testutil.WriteFile(t, filepath.Join(movie, "poster.jpg"), "img")
	// Left out: system folders, hidden folders, symlinks.
	testutil.WriteFile(t, filepath.Join(e.lib, "#recycle", "old.mkv"), "x")
	testutil.WriteFile(t, filepath.Join(e.lib, "@eaDir", "thumb.jpg"), "x")
	testutil.WriteFile(t, filepath.Join(e.lib, ".hidden", "x.mkv"), "x")
	if err := os.Symlink(e.lib, filepath.Join(e.lib, "loop")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(movie, "Movie 00.mkv"), filepath.Join(movie, "link.mkv")); err != nil {
		t.Fatal(err)
	}
	// A hardlink is recorded, with a link count that shows it.
	if err := os.Link(filepath.Join(movie, "Movie 00.mkv"), filepath.Join(e.root, "seeding.mkv")); err != nil {
		t.Fatal(err)
	}

	e.scan()
	rows := e.rows()
	want := map[string]string{
		"Movie 00 (2020)/Movie 00.mkv":      "video",
		"Movie 00 (2020)/Movie 00.en.srt":   "subtitle",
		"Movie 00 (2020)/Sample/sample.mkv": "sample",
		"Movie 00 (2020)/poster.jpg":        "image",
		"Movie 01 (2020)/Movie 01.mkv":      "video",
	}
	if len(rows) != len(want) {
		var got []string
		for p := range rows {
			got = append(got, p)
		}
		t.Fatalf("recorded %v; want exactly %d files", got, len(want))
	}
	for p, class := range want {
		if rows[p].Class != class {
			t.Errorf("%s: class = %q; want %q", p, rows[p].Class, class)
		}
	}
	f := rows["Movie 00 (2020)/Movie 00.mkv"]
	if f.Nlink != 2 || f.Inode == 0 {
		t.Errorf("hard-linked file: nlink = %d, inode = %d; want 2 and a real inode", f.Nlink, f.Inode)
	}
	if f.Path != filepath.Join(e.lib, "Movie 00 (2020)", "Movie 00.mkv") || f.Name != "Movie 00.mkv" || f.Ext != ".mkv" || f.SizeBytes != 5 {
		t.Errorf("file row = %+v", f)
	}
	l := e.library()
	if l.FileCount != 5 || l.VideoCount != 2 || l.TotalBytes != 5+3+1+3+5 || l.LastScanAt == nil || l.LastScanError != "" {
		t.Errorf("library totals = %d files, %d videos, %d bytes, at %v, error %q", l.FileCount, l.VideoCount, l.TotalBytes, l.LastScanAt, l.LastScanError)
	}
}

// Whole-disc copies are left out. Rows recorded before that rule existed
// are dropped at once, without tripping the mass-disappearance guard and
// without hiding a real disappearance behind it.
func TestScan_DiscCopiesAreLeftOutAndOldRowsDropped(t *testing.T) {
	e := newEnv(t, 12)
	disc := filepath.Join(e.lib, "Green.Book.2018.COMPLETE.UHD.BLURAY")
	for i := range 20 {
		testutil.WriteFile(t, filepath.Join(disc, "BDMV", "STREAM", fmt.Sprintf("%05d.m2ts", i)), "x")
	}
	testutil.WriteFile(t, filepath.Join(disc, "CERTIFICATE", "id.bdmv"), "x")
	testutil.WriteFile(t, filepath.Join(e.lib, "LIVE_AID", "VIDEO_TS", "VTS_01_1.VOB"), "x")
	testutil.WriteFile(t, filepath.Join(e.lib, "Old (1999)", "Old.iso"), "x")
	testutil.WriteFile(t, filepath.Join(disc, "readme.txt"), "x")

	e.scan()
	rows := e.rows()
	if len(rows) != 13 {
		t.Fatalf("recorded %d files; want the 12 movies and readme.txt", len(rows))
	}
	if _, ok := rows["Green.Book.2018.COMPLETE.UHD.BLURAY/readme.txt"]; !ok {
		t.Error("a loose file beside the disc folders must still be recorded")
	}

	// Rows from before the rule: more than a fifth of the library.
	const now = "2026-01-01T00:00:00Z"
	for i := range 20 {
		rel := fmt.Sprintf("Green.Book.2018.COMPLETE.UHD.BLURAY/BDMV/STREAM/%05d.m2ts", i)
		if _, err := e.db.Exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
			VALUES (?, 'l1', ?, ?, ?, ?, '.m2ts', 'video', 1, 0, ?, ?)`, fmt.Sprintf("old%d", i), filepath.Join(e.lib, rel), rel, filepath.Dir(filepath.Join(e.lib, rel)), filepath.Base(rel), now, now); err != nil {
			t.Fatal(err)
		}
	}
	// One real file goes at the same time.
	if err := os.Remove(filepath.Join(e.lib, "Movie 00 (2020)", "Movie 00.mkv")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	rows = e.rows()
	if len(rows) != 13 {
		t.Fatalf("after the scan: %d rows; want 13 (old disc rows dropped, the vanished movie kept and marked)", len(rows))
	}
	if rows["Movie 00 (2020)/Movie 00.mkv"].MissingSince == nil {
		t.Error("the movie that really disappeared must be marked missing")
	}
	if l := e.library(); l.LastScanError != "" {
		t.Errorf("scan error = %q; dropping disc rows must not look like a mass disappearance", l.LastScanError)
	}
}

func TestScan_FolderInsideTheExcludeListIsNeverRead(t *testing.T) {
	root := testutil.MediaRoot(t)
	// A library that contains the download folder.
	testutil.WriteFile(t, filepath.Join(root, "a.mkv"), "x")
	testutil.WriteFile(t, filepath.Join(root, "torrents", "seeding.mkv"), "x")
	db := testutil.DB(t)
	q := dbgen.New(db)
	const now = "2026-01-01T00:00:00Z"
	ctx := context.Background()
	_, _ = q.UpsertSource(ctx, dbgen.UpsertSourceParams{ID: "s1", PulseServiceID: "p1", Name: "prism", Kind: "movies", ApiUrl: "u", Status: "online", CreatedAt: now, UpdatedAt: now})
	_, _ = q.UpsertLibrary(ctx, dbgen.UpsertLibraryParams{ID: "l1", SourceID: "s1", OwnerLibraryID: "o1", Name: "All", RootPath: root, State: "ok", CreatedAt: now, UpdatedAt: now})
	s := New(db, sources.Checker{Roots: []string{root}, Exclude: []string{filepath.Join(root, "torrents")}, Timeout: 5 * time.Second}, 5*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil)))
	s.ScanAll(ctx)
	var n int
	var path string
	if err := db.QueryRow(`SELECT COUNT(*), MIN(rel_path) FROM files`).Scan(&n, &path); err != nil {
		t.Fatal(err)
	}
	if n != 1 || path != "a.mkv" {
		t.Fatalf("recorded %d files (first %q); want only a.mkv", n, path)
	}
}

func TestScan_ChangedFileIsUpdatedAndUnchangedOnesAreLeftAlone(t *testing.T) {
	e := newEnv(t, 3)
	e.scan()
	before := e.rows()
	path := filepath.Join(e.lib, "Movie 00 (2020)", "Movie 00.mkv")
	if err := os.WriteFile(path, []byte("a longer video"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.scan()
	after := e.rows()
	if got := after["Movie 00 (2020)/Movie 00.mkv"]; got.SizeBytes != 14 || got.ID != before["Movie 00 (2020)/Movie 00.mkv"].ID {
		t.Errorf("changed file = %+v; want size 14 and the same id", got)
	}
	if e.library().TotalBytes != 14+5+5 {
		t.Errorf("total bytes = %d; want 24", e.library().TotalBytes)
	}
}

// A file that is not found is first marked, and removed only when the
// next scan does not find it either. One that comes back is unmarked.
func TestScan_MissingIsTwoSteps(t *testing.T) {
	e := newEnv(t, 12)
	e.scan()
	gone := filepath.Join(e.lib, "Movie 00 (2020)", "Movie 00.mkv")
	back := filepath.Join(e.lib, "Movie 01 (2020)", "Movie 01.mkv")
	for _, p := range []string{gone, back} {
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()
	rows := e.rows()
	if len(rows) != 12 || rows["Movie 00 (2020)/Movie 00.mkv"].MissingSince == nil || rows["Movie 01 (2020)/Movie 01.mkv"].MissingSince == nil {
		t.Fatalf("after the first scan without them: %d rows, want 12 with both marked missing", len(rows))
	}
	if l := e.library(); l.FileCount != 10 {
		t.Errorf("file count = %d; want 10 (missing files are not counted)", l.FileCount)
	}

	testutil.WriteFile(t, back, "video")
	e.scan()
	rows = e.rows()
	if _, still := rows["Movie 00 (2020)/Movie 00.mkv"]; still {
		t.Error("a file missing in two scans in a row must be removed")
	}
	if f, ok := rows["Movie 01 (2020)/Movie 01.mkv"]; !ok || f.MissingSince != nil {
		t.Errorf("a file that came back must be kept and unmarked; got %+v (present %v)", f, ok)
	}
}

// An unmounted or half-mounted share looks like a library that lost
// most of its files. Nothing is recorded as gone on that evidence.
func TestScan_MassDisappearanceMarksNothing(t *testing.T) {
	e := newEnv(t, 12)
	e.scan()
	for i := range 5 {
		if err := os.RemoveAll(filepath.Join(e.lib, fmt.Sprintf("Movie %02d (2020)", i))); err != nil {
			t.Fatal(err)
		}
	}
	e.scan()
	e.scan()
	if n := len(e.rows()); n != 12 {
		t.Fatalf("rows = %d; want all 12 kept", n)
	}
	if n := e.missing(); n != 0 {
		t.Fatalf("%d files marked missing; want none", n)
	}
	if l := e.library(); !strings.Contains(l.LastScanError, "5 of 12") {
		t.Errorf("scan error = %q; want it to say 5 of 12 were not found", l.LastScanError)
	}
}

func TestScan_UnreachableOrEmptyLibraryMarksNothing(t *testing.T) {
	for _, tc := range []struct {
		name   string
		damage func(e *env)
	}{
		{"the folder is gone", func(e *env) { _ = os.RemoveAll(e.lib) }},
		{"the folder is empty", func(e *env) {
			_ = os.RemoveAll(e.lib)
			_ = os.Mkdir(e.lib, 0o755)
		}},
		{"only empty folders are left", func(e *env) {
			_ = os.RemoveAll(e.lib)
			_ = os.MkdirAll(filepath.Join(e.lib, "Movie 00 (2020)"), 0o755)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, 3)
			e.scan()
			tc.damage(e)
			e.scan()
			e.scan()
			if n := len(e.rows()); n != 3 {
				t.Fatalf("rows = %d; want all 3 kept", n)
			}
			if n := e.missing(); n != 0 {
				t.Fatalf("%d files marked missing; want none", n)
			}
			if e.library().LastScanError == "" {
				t.Error("the failed scan was not recorded on the library")
			}
		})
	}
}

// A library folder that is a symlink (a short name for a share) is
// walked at its real path. The exclude list must hold whichever of the
// two names it was written with.
func TestScan_ExcludeHoldsWhenTheLibraryFolderIsASymlink(t *testing.T) {
	for _, tc := range []struct {
		name    string
		exclude func(link, realDir string) string
	}{
		{"excluded by the name the apps use", func(link, _ string) string { return filepath.Join(link, "torrents") }},
		{"excluded by the real path", func(_, realDir string) string { return filepath.Join(realDir, "torrents") }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := testutil.MediaRoot(t)
			realDir := filepath.Join(root, "shares", "nas", "movies")
			testutil.WriteFile(t, filepath.Join(realDir, "A (2020)", "A.mkv"), "x")
			testutil.WriteFile(t, filepath.Join(realDir, "torrents", "seeding.mkv"), "x")
			link := filepath.Join(root, "movies")
			if err := os.Symlink(realDir, link); err != nil {
				t.Fatal(err)
			}
			db := testutil.DB(t)
			q := dbgen.New(db)
			const now = "2026-01-01T00:00:00Z"
			ctx := context.Background()
			_, _ = q.UpsertSource(ctx, dbgen.UpsertSourceParams{ID: "s1", PulseServiceID: "p1", Name: "prism", Kind: "movies", ApiUrl: "u", Status: "online", CreatedAt: now, UpdatedAt: now})
			_, _ = q.UpsertLibrary(ctx, dbgen.UpsertLibraryParams{ID: "l1", SourceID: "s1", OwnerLibraryID: "o1", Name: "Movies", RootPath: link, State: "ok", CreatedAt: now, UpdatedAt: now})
			checker := sources.Checker{Roots: []string{root}, Exclude: []string{tc.exclude(link, realDir)}, Timeout: 5 * time.Second}
			New(db, checker, 5*time.Second, slog.New(slog.NewTextHandler(io.Discard, nil))).ScanAll(ctx)

			var n int
			var path string
			if err := db.QueryRow(`SELECT COUNT(*), COALESCE(MIN(path), '') FROM files`).Scan(&n, &path); err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(link, "A (2020)", "A.mkv"); n != 1 || path != want {
				t.Fatalf("recorded %d files (first %q); want only %q", n, path, want)
			}
		})
	}
}

func (e *env) unreadable() []dbgen.UnreadableFolder {
	e.t.Helper()
	fs, err := e.q.ListUnreadableFolders(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	return fs
}

// A folder that cannot be read says nothing about its files: it is
// reported, and what Atlas knew of them stays as it was.
func TestScan_UnreadableFolderIsReportedAndItsFilesAreKept(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root can read every folder")
	}
	e := newEnv(t, 12)
	e.scan()
	locked := filepath.Join(e.lib, "Movie 00 (2020)")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) }) //nolint:gosec // restores a test folder

	e.scan()
	e.scan()
	if n := len(e.rows()); n != 12 {
		t.Fatalf("rows = %d; want all 12 kept", n)
	}
	if n := e.missing(); n != 0 {
		t.Fatalf("%d files marked missing; want none", n)
	}
	got := e.unreadable()
	if len(got) != 1 || got[0].Path != locked || got[0].LibraryID != "l1" || !strings.Contains(got[0].Detail, "permission denied") {
		t.Fatalf("unreadable folders = %+v; want %s, permission denied", got, locked)
	}
	if l := e.library(); l.LastScanError != "" {
		t.Errorf("scan error = %q; an unreadable folder is not a failed scan", l.LastScanError)
	}

	// A file elsewhere that really went is still noticed.
	if err := os.RemoveAll(filepath.Join(e.lib, "Movie 01 (2020)")); err != nil {
		t.Fatal(err)
	}
	e.scan()
	if n := e.missing(); n != 1 {
		t.Fatalf("%d files marked missing; want the one that was deleted", n)
	}

	// Readable again: the folder leaves the list.
	if err := os.Chmod(locked, 0o755); err != nil { //nolint:gosec // a test folder
		t.Fatal(err)
	}
	e.scan()
	if got := e.unreadable(); len(got) != 0 {
		t.Fatalf("unreadable folders = %+v; want none once it can be read", got)
	}
}

// When the rules that sort files by name change, rows written under the
// old rules are put right by the next scan, without reading the file again.
func TestScan_ClassIsCorrectedWhenTheRulesChange(t *testing.T) {
	e := newEnv(t, 1)
	e.scan()
	const rel = "Movie 00 (2020)/Movie 00.mkv"
	if _, err := e.db.Exec(`UPDATE files SET class = 'extra', probe_state = 'ok', sample_hash = 'h' WHERE rel_path = ?`, rel); err != nil {
		t.Fatal(err)
	}
	e.scan()
	f := e.rows()[rel]
	if f.Class != "video" {
		t.Errorf("class = %q; want video", f.Class)
	}
	if f.ProbeState != "ok" || f.SampleHash != "h" {
		t.Errorf("probe_state = %q, sample_hash = %q; a new class must not throw away what was read", f.ProbeState, f.SampleHash)
	}
}

// Where "a large part of the library is gone" begins: more than a fifth
// of at least ten files. At the line and below it the files are marked;
// a small library is always believed.
func TestScan_MassDisappearanceBoundaries(t *testing.T) {
	for _, tc := range []struct {
		files, gone int
		held        bool
	}{
		{10, 2, false}, // exactly a fifth
		{10, 3, true},
		{15, 3, false}, // exactly a fifth
		{15, 4, true},
		{9, 5, false}, // fewer than ten files
	} {
		t.Run(fmt.Sprintf("%d of %d", tc.gone, tc.files), func(t *testing.T) {
			e := newEnv(t, tc.files)
			e.scan()
			for i := range tc.gone {
				if err := os.RemoveAll(filepath.Join(e.lib, fmt.Sprintf("Movie %02d (2020)", i))); err != nil {
					t.Fatal(err)
				}
			}
			e.scan()
			want := tc.gone
			if tc.held {
				want = 0
			}
			if n := e.missing(); n != want {
				t.Errorf("%d files marked missing; want %d", n, want)
			}
			if msg := e.library().LastScanError; (msg != "") != tc.held {
				t.Errorf("scan error = %q; held back = %v", msg, tc.held)
			}
		})
	}
}

// A share that goes offline half-way does not fail: the listing just
// stops. What was listed before that is not a full picture and must not
// be stored.
func TestScan_WalkThatStallsRecordsNothing(t *testing.T) {
	e := newEnv(t, 12)
	e.scan()
	before := e.library()

	// The disk answers for the first few entries, then hangs: far longer
	// than the scan waits, but not for ever, so a scan that does wait
	// fails this test instead of blocking it.
	hang := make(chan struct{})
	walkDir = func(root string, fn fs.WalkDirFunc) error {
		n := 0
		return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if n++; n > 6 {
				select {
				case <-hang:
				case <-time.After(5 * time.Second):
				}
				return fs.SkipAll
			}
			return fn(path, d, err)
		})
	}
	t.Cleanup(func() {
		close(hang)
		walkDir = filepath.WalkDir
	})
	e.s.stall = 50 * time.Millisecond

	e.scan()
	e.scan()
	if n := len(e.rows()); n != 12 {
		t.Fatalf("rows = %d; want all 12 kept", n)
	}
	if n := e.missing(); n != 0 {
		t.Fatalf("%d files marked missing; want none", n)
	}
	l := e.library()
	if !strings.Contains(l.LastScanError, "stopped answering") {
		t.Errorf("scan error = %q; want it to say the folder stopped answering", l.LastScanError)
	}
	if l.FileCount != before.FileCount || l.TotalBytes != before.TotalBytes {
		t.Errorf("library totals = %d files, %d bytes; want them as they were (%d, %d)",
			l.FileCount, l.TotalBytes, before.FileCount, before.TotalBytes)
	}
}

// A read from a dead share blocks for ever. The fingerprint of one file
// gives up after the limit, and the stage stops there: every further
// file would leave another blocked read behind.
func TestFingerprint_FileThatDoesNotAnswerStopsTheStage(t *testing.T) {
	// Opening a named pipe nobody writes to blocks like a dead share.
	pipe := filepath.Join(t.TempDir(), "dead.mkv")
	if err := syscall.Mkfifo(pipe, 0o644); err != nil {
		t.Skip("no named pipes here:", err)
	}
	t.Cleanup(func() {
		// Let the read that was left behind finish.
		if w, err := os.OpenFile(pipe, os.O_WRONLY|syscall.O_NONBLOCK, 0); err == nil {
			_ = w.Close()
		}
	})
	if _, err := sampleWithin(context.Background(), pipe, 50*time.Millisecond); err != errSlow {
		t.Fatalf("sampleWithin = %v; want errSlow", err)
	}

	e := newEnv(t, 3)
	ctx := context.Background()
	if _, err := e.s.scanLibrary(ctx, e.library()); err != nil {
		t.Fatal(err)
	}
	// The first video to be fingerprinted now hangs.
	first := filepath.Join(e.lib, "Movie 00 (2020)", "Movie 00.mkv")
	if err := os.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(pipe, first); err != nil {
		t.Fatal(err)
	}
	e.s.stall = 50 * time.Millisecond
	done, err := e.s.fingerprintLibrary(ctx, e.library())
	if err == nil || !strings.Contains(err.Error(), "did not answer in time") {
		t.Fatalf("fingerprintLibrary = %d, %v; want it to stop at the file that did not answer", done, err)
	}
	var hashed int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM files WHERE sample_hash <> ''`).Scan(&hashed); err != nil {
		t.Fatal(err)
	}
	if hashed != done {
		t.Errorf("%d files have a fingerprint but the stage reported %d", hashed, done)
	}
	if hashed == 3 {
		t.Error("the stage went on past the file that did not answer")
	}
}

// noInfo is a directory entry whose file cannot be examined.
type noInfo struct {
	fs.DirEntry
	err error
}

func (n noInfo) Info() (fs.FileInfo, error) { return nil, n.err }

// A file that is listed but cannot be examined is not gone. Its folder
// is reported and nothing known beneath it changes. One that vanished
// between the listing and the look is simply not there.
func TestScan_FileThatCannotBeExaminedIsNotTakenForGone(t *testing.T) {
	for _, tc := range []struct {
		name      string
		err       error
		wantBlind bool
	}{
		{"the disk fails", syscall.EIO, true},
		{"the file went away", fs.ErrNotExist, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t, 12)
			e.scan()
			walkDir = func(root string, fn fs.WalkDirFunc) error {
				return filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
					if d != nil && d.Name() == "Movie 00.mkv" {
						d = noInfo{d, tc.err}
					}
					return fn(path, d, err)
				})
			}
			t.Cleanup(func() { walkDir = filepath.WalkDir })
			e.scan()

			row := e.rows()["Movie 00 (2020)/Movie 00.mkv"]
			blind := e.unreadable()
			if tc.wantBlind {
				if row.MissingSince != nil {
					t.Error("a file that could not be examined was marked missing")
				}
				if len(blind) != 1 || blind[0].Path != filepath.Join(e.lib, "Movie 00 (2020)") {
					t.Errorf("unreadable folders = %+v; want the file's folder", blind)
				}
				return
			}
			if row.MissingSince == nil {
				t.Error("a file that went away was not marked missing")
			}
			if len(blind) != 0 {
				t.Errorf("unreadable folders = %+v; want none", blind)
			}
		})
	}
}

// The background loop waits for the libraries to be known, scans, and
// scans again when woken.
func TestRun_ScansWhenReadyAndWhenWoken(t *testing.T) {
	e := newEnv(t, 3)
	var compared atomic.Int32
	e.s.SetAfterWalk(func(context.Context) { compared.Add(1) })
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		e.s.Run(ctx, ready, time.Hour)
		close(stopped)
	}()
	until := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s", what)
			}
		}
	}

	time.Sleep(50 * time.Millisecond)
	if n := len(e.rows()); n != 0 {
		t.Fatalf("%d files recorded before the libraries were known; want none", n)
	}
	close(ready)
	until("the first scan", func() bool { return compared.Load() == 1 })
	if n := len(e.rows()); n != 3 {
		t.Fatalf("first scan recorded %d files; want 3", n)
	}

	testutil.WriteFile(t, filepath.Join(e.lib, "New (2021)", "New.mkv"), "video")
	e.s.Wake()
	until("the scan after Wake", func() bool { return compared.Load() == 2 })
	if n := len(e.rows()); n != 4 {
		t.Errorf("scan after Wake recorded %d files; want 4", n)
	}
	if st := e.s.Statuses()["l1"]; st.Running {
		t.Errorf("status = %+v; want nothing running once the scan is over", st)
	}

	cancel()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop when its context ended")
	}
}
