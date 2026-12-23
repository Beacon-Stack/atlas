package findings

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"github.com/beacon-stack/atlas/internal/core/classify"
	"github.com/beacon-stack/atlas/internal/testutil"
)

const at = "2026-01-01T00:00:00Z"

type env struct {
	t  *testing.T
	db *sql.DB
}

// newEnv is Prism's library and Pilot's, both scanned and with their
// file lists read.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, db: testutil.DB(t)}
	for _, s := range [][3]string{{"prism", "movies", "/data/movies"}, {"pilot", "tv", "/data/tv"}} {
		e.exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, records_synced_at, created_at, updated_at) VALUES (?, ?, ?, ?, 'http://x', ?, ?, ?)`,
			s[0], "pulse-"+s[0], s[0], s[1], at, at, at)
		e.exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, last_scan_at, created_at, updated_at) VALUES (?, ?, 'o', ?, ?, ?, ?, ?)`,
			"lib-"+s[0], s[0], s[0], s[2], at, at, at)
	}
	return e
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

// add puts a file row in Prism's library (or Pilot's, for a path that
// begins with "tv:"), with the class its name gives it.
func (e *env) add(id, rel string, size int, set string, args ...any) {
	e.t.Helper()
	lib, root := "lib-prism", "/data/movies/"
	if strings.HasPrefix(rel, "tv:") {
		lib, root, rel = "lib-pilot", "/data/tv/", strings.TrimPrefix(rel, "tv:")
	}
	p := root + rel
	e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, nlink, mtime_ns, probe_state, first_seen_at, last_seen_at)
	        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 1, 1, 'ok', ?, ?)`,
		id, lib, p, rel, p[:strings.LastIndex(p, "/")], p[strings.LastIndex(p, "/")+1:], classify.Ext(p), classify.Class(rel), size, at, at)
	if set != "" {
		e.exec(`UPDATE files SET `+set+` WHERE id = ?`, append(args, id)...)
	}
}

func (e *env) record(source, path, title string) {
	e.t.Helper()
	e.exec(`INSERT INTO owner_records (source_id, owner_file_id, path, title_id, title, year) VALUES (?, ?, ?, 't', ?, 1995)`, source, "o-"+path, path, title)
}

func (e *env) list(libraryID string) Report {
	e.t.Helper()
	rep, err := List(context.Background(), e.db, libraryID)
	if err != nil {
		e.t.Fatal(err)
	}
	return rep
}

// say puts a report in one line: "kind: file[detail] file | kind: ...".
func say(rep Report) string {
	var groups []string
	for _, g := range rep.Groups {
		var items []string
		for _, f := range g.Items {
			item := f.Path
			if f.FileID != "" {
				item = f.FileID
			}
			if f.Detail != "" {
				item += "[" + f.Detail + "]"
			}
			items = append(items, item)
		}
		groups = append(groups, g.Kind+": "+strings.Join(items, " "))
	}
	return strings.Join(groups, " | ")
}

func TestList_FindsWhatTheRowsSay(t *testing.T) {
	e := newEnv(t)
	e.add("fine", "Heat (1995)/Heat (1995).mkv", 700, "")
	e.add("broken", "Ronin (1998)/ronin.mkv", 700, "probe_state = 'failed', probe_error = 'Invalid data'")
	e.add("empty", "Tenet (2020)/tenet.mkv", 0, "probe_state = 'failed', probe_error = 'empty'")
	e.add("gone", "Alien (1979)/alien.mkv", 700, "missing_since = ?, probe_state = 'failed'", at)
	e.add("unread", "Jaws (1975)/jaws.mkv", 700, "probe_state = ''")
	e.add("tv-broken", "tv:The Wire/s01e01.mkv", 700, "probe_state = 'failed', probe_error = 'moov atom not found'")
	// Not videos: an empty text file or a missing subtitle is no finding.
	e.add("sub", "Heat (1995)/Heat (1995).en.srt", 0, "missing_since = ?", at)

	rep := e.list("")
	want := "unreadable: broken[Invalid data] tv-broken[moov atom not found] | zero_length: empty | missing: gone[" + at + "]"
	if got := say(rep); got != want || rep.Total != 4 {
		t.Errorf("findings (%d) = %s\nwant %s", rep.Total, got, want)
	}
	if got := say(e.list("lib-pilot")); got != "unreadable: tv-broken[moov atom not found]" {
		t.Errorf("Pilot's library alone = %s", got)
	}
}

// "The app tracks it and it is not on disk" is said only when the
// library was scanned without error and the app's list was read.
func TestList_RecordWithoutFileOnlyWhenSure(t *testing.T) {
	e := newEnv(t)
	e.add("heat", "Heat (1995)/Heat (1995).mkv", 700, "")
	e.record("prism", "/data/movies/Heat (1995)/Heat (1995).mkv", "Heat")
	e.record("prism", "/data/movies/Ronin (1998)/ronin.mkv", "Ronin")
	e.add("gone", "Alien (1979)/alien.mkv", 700, "missing_since = ?", at)
	e.record("prism", "/data/movies/Alien (1979)/alien.mkv", "Alien")
	e.record("prism", "/somewhere/else/x.mkv", "Outside")

	rep := e.list("")
	want := "missing: gone[" + at + "] | record_without_file: /data/movies/Alien (1979)/alien.mkv[Alien (1995)] /data/movies/Ronin (1998)/ronin.mkv[Ronin (1995)]"
	if got := say(rep); got != want || len(rep.Unsure) != 0 {
		t.Errorf("findings = %s (unsure %v)\nwant %s", got, rep.Unsure, want)
	}
	if got := say(e.list("lib-pilot")); got != "" {
		t.Errorf("Pilot's library = %s; want nothing", got)
	}

	for name, sql := range map[string]string{
		"the scan failed":            `UPDATE libraries SET last_scan_error = 'held back' WHERE id = 'lib-prism'`,
		"never scanned":              `UPDATE libraries SET last_scan_at = NULL WHERE id = 'lib-prism'`,
		"the file list was not read": `UPDATE sources SET records_synced_at = NULL WHERE id = 'prism'`,
		"the last list fetch failed": `UPDATE sources SET records_error = 'connection refused' WHERE id = 'prism'`,
	} {
		e.exec(sql)
		rep := e.list("")
		if strings.Contains(say(rep), RecordWithoutFile) || fmt.Sprint(rep.Unsure) != "[prism]" {
			t.Errorf("%s: findings = %s, unsure %v; want no lost records and prism named", name, say(rep), rep.Unsure)
		}
		e.exec(`UPDATE libraries SET last_scan_error = '', last_scan_at = ? WHERE id = 'lib-prism'`, at)
		e.exec(`UPDATE sources SET records_synced_at = ?, records_error = '' WHERE id = 'prism'`, at)
	}
}

// Clutter is counted per folder directly in the library, by the same
// rule as the clean-up, with a tracked video to ask it from.
func TestList_LeftoversPerFolder(t *testing.T) {
	e := newEnv(t)
	e.add("heat", "Heat.1995/heat.mkv", 700, "owner_state = 'tracked'")
	e.add("a", "Heat.1995/RARBG.txt", 30, "")
	e.add("b", "Heat.1995/Sample/sample.mkv", 5000, "")
	e.add("c", "Heat.1995/heat.rar", 9000, "nlink = 2")
	e.add("sub", "Heat.1995/heat.en.srt", 50, "")
	e.add("extra", "Heat.1995/Extras/making.mkv", 8000, "")
	// A folder whose video no app tracks: listed, with no file to open.
	e.add("loose", "Loose.2001/loose.mkv", 700, "owner_state = 'untracked'")
	e.add("d", "Loose.2001/info.nfo", 10, "")
	// A tracked video nested deeper cannot be cleaned up from.
	e.add("deep", "Nolan/Tenet/tenet.mkv", 700, "owner_state = 'tracked'")
	e.add("e", "Nolan/Tenet/poster.jpg", 99999, "")
	// Loose in the library, missing, or tracked: not clutter.
	e.add("f", "notes.txt", 10, "")
	e.add("g", "Heat.1995/gone.txt", 10, "missing_since = ?", at)
	e.add("h", "Heat.1995/tracked-sample.mkv", 10, "owner_state = 'tracked'")

	var got []string
	for _, g := range e.list("").Groups {
		if g.Kind != Leftovers {
			t.Fatalf("unexpected group %s", g.Kind)
		}
		for _, f := range g.Items {
			got = append(got, fmt.Sprintf("%s:%s:%d:%d", f.Path, f.FileID, f.Files, f.Bytes))
		}
	}
	// Largest first. The linked archive is counted but frees nothing.
	want := "Nolan::1:99999 Heat.1995:heat:3:5030 Loose.2001::1:10"
	if strings.Join(got, " ") != want {
		t.Errorf("leftovers = %v\nwant %s", got, want)
	}
}

func TestList_CarriesAtMostLimitOfAKind(t *testing.T) {
	e := newEnv(t)
	for i := 0; i < Limit+3; i++ {
		e.add(fmt.Sprint("f", i), fmt.Sprintf("M%04d/m.mkv", i), 700, "probe_state = 'failed'")
	}
	rep := e.list("")
	if rep.Total != Limit+3 || len(rep.Groups) != 1 || rep.Groups[0].Total != Limit+3 || len(rep.Groups[0].Items) != Limit {
		t.Errorf("total %d, groups %d; want %d findings and %d carried", rep.Total, len(rep.Groups), Limit+3, Limit)
	}
}
