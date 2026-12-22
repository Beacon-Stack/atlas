package cleanup

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/beacon-stack/atlas/internal/core/classify"
	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/testutil"
)

const at = "2026-01-01T00:00:00Z"

type fakeDiscoverer struct {
	peers []pulse.Peer
	err   error
}

func (f *fakeDiscoverer) MediaManagers(context.Context) ([]pulse.Peer, error) { return f.peers, f.err }

// fakeAsker records what it was asked and answers that it removed
// everything, unless told otherwise.
type fakeAsker struct {
	asked   [][]string
	titles  []string
	removed []string // nil: everything asked for
	failed  []Failure
	err     error
}

func (f *fakeAsker) Cleanup(_ context.Context, _, _, titleID string, paths []string) ([]string, []Failure, error) {
	f.asked = append(f.asked, paths)
	f.titles = append(f.titles, titleID)
	if f.err != nil {
		return nil, nil, f.err
	}
	if f.removed != nil {
		return f.removed, f.failed, nil
	}
	return paths, f.failed, nil
}

type env struct {
	t     *testing.T
	db    *sql.DB
	asker *fakeAsker
	disc  *fakeDiscoverer
	svc   *Service
	scans int
}

// newEnv is Heat in a release folder of Prism's library with clutter
// around it, and an episode in Pilot's.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, db: testutil.DB(t), asker: &fakeAsker{}}
	for _, s := range [][3]string{{"prism", "movies", "/data/movies"}, {"pilot", "tv", "/data/tv"}} {
		e.exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, records_synced_at, record_count, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 4, ?, ?)`,
			s[0], "pulse-"+s[0], s[0], s[1], "http://"+s[0], at, at, at)
		e.exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES (?, ?, 'o', ?, ?, ?, ?)`,
			"lib-"+s[0], s[0], s[0], s[2], at, at)
	}
	e.track("heat", "prism", "Heat.1995/heat.mkv", "m-heat")
	e.add("txt", "prism", "Heat.1995/RARBG.txt", 30, 1)
	e.add("nfo", "prism", "Heat.1995/heat.nfo", 700, 1)
	e.add("sample", "prism", "Heat.1995/Sample/sample.mkv", 5000, 1)
	e.add("rar", "prism", "Heat.1995/heat.rar", 9000, 2)
	e.add("shot", "prism", "Heat.1995/Proof/shot.jpg", 400, 1)
	// Not clutter.
	e.add("sub", "prism", "Heat.1995/heat.en.srt", 50, 1)
	e.add("extra", "prism", "Heat.1995/Extras/making.mkv", 8000, 1)
	e.add("odd", "prism", "Heat.1995/notes.rtf", 10, 1)
	// Elsewhere.
	e.add("other-txt", "prism", "Ronin (1998)/info.txt", 10, 1)
	e.track("wire", "pilot", "The Wire/s01e02.mkv", "s-wire")
	e.add("wire-txt", "pilot", "The Wire/info.txt", 10, 1)

	e.disc = &fakeDiscoverer{peers: []pulse.Peer{{ID: "pulse-prism", URL: "http://prism"}, {ID: "pulse-pilot", URL: "http://pilot"}}}
	e.svc = New(e.db, e.disc, e.asker, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.svc.SetAfterRemove(func() { e.scans++ })
	return e
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func root(source string) string {
	if source == "pilot" {
		return "/data/tv/"
	}
	return "/data/movies/"
}

// add puts a file row in a library, with the class its name gives it.
func (e *env) add(id, source, rel string, size, nlink int) {
	e.t.Helper()
	p := root(source) + rel
	e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, nlink, mtime_ns, first_seen_at, last_seen_at)
	        VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?)`,
		id, "lib-"+source, p, rel, p[:strings.LastIndex(p, "/")], p[strings.LastIndex(p, "/")+1:], classify.Ext(p), classify.Class(rel), size, nlink, at, at)
}

// track adds a video its app has a record of.
func (e *env) track(id, source, rel, titleID string) {
	e.t.Helper()
	e.add(id, source, rel, 70000, 1)
	e.exec(`UPDATE files SET owner_state = 'tracked' WHERE id = ?`, id)
	e.exec(`INSERT INTO owner_records (source_id, owner_file_id, path, title_id, title) VALUES (?, ?, ?, ?, 'T')`, source, "o-"+id, root(source)+rel, titleID)
}

func (e *env) rows(where string) int {
	e.t.Helper()
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM files WHERE ` + where).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func kinds(c Candidates) string {
	var out []string
	for _, j := range c.Files {
		out = append(out, j.FileID+"="+j.Kind)
	}
	return strings.Join(out, " ")
}

func TestCandidates_ListsOnlyClutterInTheTitlesFolder(t *testing.T) {
	e := newEnv(t)
	c, err := e.svc.Candidates(context.Background(), "heat")
	if err != nil {
		t.Fatal(err)
	}
	// By path below the folder; the subtitle, the extra, the unknown
	// kind, the movie and the other title's file are not there.
	want := "shot=image txt=text sample=sample nfo=text rar=archive"
	if c.WhyNot != "" || c.Folder != "Heat.1995" || kinds(c) != want {
		t.Fatalf("folder %q, why not %q, files %q; want %q", c.Folder, c.WhyNot, kinds(c), want)
	}
	for _, j := range c.Files {
		switch j.FileID {
		case "rar":
			if !j.Linked {
				t.Error("heat.rar has two names; want it marked as linked")
			}
		case "sample":
			if j.Name != "Sample/sample.mkv" || j.SizeBytes != 5000 || j.Linked {
				t.Errorf("sample = %+v", j)
			}
		}
	}

	// A file the last scan did not find, and one an app tracks, are
	// never offered.
	e.exec(`UPDATE files SET missing_since = ? WHERE id = 'txt'`, at)
	e.exec(`UPDATE files SET owner_state = 'tracked' WHERE id = 'sample'`)
	c, _ = e.svc.Candidates(context.Background(), "heat")
	if got := kinds(c); got != "shot=image nfo=text rar=archive" {
		t.Errorf("files = %q; want the missing and the tracked one left out", got)
	}
}

func TestCandidates_SaysWhyThereIsNothingToCleanUp(t *testing.T) {
	cases := map[string]struct {
		setup func(e *env) string
		want  string
	}{
		"a series": {func(*env) string { return "wire" }, "pilot cannot clean up"},
		"a file no app tracks": {func(e *env) string {
			e.add("loose", "prism", "Loose.2001/loose.mkv", 1, 1)
			return "loose"
		}, "does not track"},
		"a file loose in the library": {func(e *env) string {
			e.track("conan", "prism", "conan.mkv", "m-conan")
			return "conan"
		}, "folder of its own"},
		"a file nested deeper": {func(e *env) string {
			e.track("deep", "prism", "Nolan/Tenet/tenet.mkv", "m-tenet")
			return "deep"
		}, "folder of its own"},
		"a folder shared with another title": {func(e *env) string {
			e.track("ronin", "prism", "Heat.1995/ronin.mkv", "m-ronin")
			return "heat"
		}, "another title"},
		"a file the last scan did not find": {func(e *env) string {
			e.exec(`UPDATE files SET missing_since = ? WHERE id = 'heat'`, at)
			return "heat"
		}, "did not find"},
		"a file list never read": {func(e *env) string {
			e.exec(`UPDATE sources SET records_synced_at = NULL WHERE id = 'prism'`)
			return "heat"
		}, "has not been read"},
	}
	for name, c := range cases {
		e := newEnv(t)
		id := c.setup(e)
		got, err := e.svc.Candidates(context.Background(), id)
		if err != nil || !strings.Contains(got.WhyNot, c.want) || len(got.Files) != 0 {
			t.Errorf("%s: why not %q, %d files, err %v; want %q and no files", name, got.WhyNot, len(got.Files), err, c.want)
		}
		// And asking for a removal there reaches no app.
		if _, err := e.svc.Remove(context.Background(), id, []string{"txt"}); !isRefusal(err) || len(e.asker.asked) != 0 {
			t.Errorf("%s: Remove err = %v, asked %v; want a refusal and no request", name, err, e.asker.asked)
		}
	}
	e := newEnv(t)
	if _, err := e.svc.Candidates(context.Background(), "nope"); !errors.Is(err, ErrFileNotFound) {
		t.Errorf("unknown file: err = %v; want ErrFileNotFound", err)
	}
}

func isRefusal(err error) bool {
	var r *RefusedError
	return errors.As(err, &r)
}

// The app is asked once, for the movie, with the chosen paths. Rows of
// what it removed are dropped; a linked file frees no space.
func TestRemove_AsksTheAppAndDropsTheRowsItRemoved(t *testing.T) {
	e := newEnv(t)
	got, err := e.svc.Remove(context.Background(), "heat", []string{"txt", "rar", "sample", "txt"})
	if err != nil {
		t.Fatal(err)
	}
	wantAsked := "[[/data/movies/Heat.1995/RARBG.txt /data/movies/Heat.1995/heat.rar /data/movies/Heat.1995/Sample/sample.mkv]]"
	if fmt.Sprint(e.asker.asked) != wantAsked || fmt.Sprint(e.asker.titles) != "[m-heat]" {
		t.Errorf("asked %v for %v; want %s for m-heat", e.asker.asked, e.asker.titles, wantAsked)
	}
	if got.App != "prism" || got.Files != 3 || got.Bytes != 5030 {
		t.Errorf("removed = %+v; want 3 files and 5030 bytes (the archive is linked)", got)
	}
	if n := e.rows(`id IN ('txt', 'rar', 'sample')`); n != 0 {
		t.Errorf("%d removed rows are still there", n)
	}
	if n := e.rows(`id IN ('heat', 'nfo', 'shot', 'sub', 'extra')`); n != 5 {
		t.Errorf("%d of the 5 files not asked for are left", n)
	}
	if e.scans != 1 {
		t.Errorf("%d scans started; want 1", e.scans)
	}
}

// Only rows of files the app says it removed, and that were asked for,
// are dropped.
func TestRemove_DropsOnlyWhatTheAppRemoved(t *testing.T) {
	e := newEnv(t)
	e.asker.removed = []string{"/data/movies/Heat.1995/RARBG.txt", "/data/movies/Heat.1995/heat.mkv", "/data/movies/Ronin (1998)/info.txt"}
	e.asker.failed = []Failure{{Path: "/data/movies/Heat.1995/heat.nfo", Reason: "disk full"}}
	got, err := e.svc.Remove(context.Background(), "heat", []string{"txt", "nfo"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Files != 1 || len(got.Failed) != 1 {
		t.Errorf("removed = %+v; want 1 file and 1 failure", got)
	}
	if n := e.rows(`id IN ('heat', 'nfo', 'other-txt')`); n != 3 {
		t.Errorf("%d of 3 rows left; an answer naming files that were not asked for dropped a row", n)
	}
}

func TestRemove_RefusedWithoutAskingTheApp(t *testing.T) {
	for name, ids := range map[string][]string{
		"nothing chosen":            {},
		"a subtitle":                {"txt", "sub"},
		"the movie itself":          {"heat"},
		"another title's file":      {"other-txt"},
		"a file that is not there":  {"nope"},
		"an extra":                  {"extra"},
		"a kind that is not listed": {"odd"},
	} {
		e := newEnv(t)
		if _, err := e.svc.Remove(context.Background(), "heat", ids); !isRefusal(err) {
			t.Errorf("%s: err = %v; want a refusal", name, err)
		}
		if len(e.asker.asked) != 0 || e.rows("1=1") != 12 {
			t.Errorf("%s: the app was asked %v or a row was dropped", name, e.asker.asked)
		}
	}
}

func TestRemove_AppThatRefusesOrCannotBeReached(t *testing.T) {
	ctx := context.Background()
	e := newEnv(t)
	e.asker.err = &AppRefusedError{Detail: "no recycle bin folder is set"}
	if _, err := e.svc.Remove(ctx, "heat", []string{"txt"}); !isRefusal(err) || !strings.Contains(err.Error(), "no recycle bin") {
		t.Errorf("refusing app: err = %v; want its reason passed on", err)
	}
	if e.rows("id = 'txt'") != 1 || e.scans != 0 {
		t.Error("a refusal dropped a row or started a scan")
	}

	// An answer that got lost: the app may have removed files.
	e = newEnv(t)
	e.asker.err = errors.New("connection reset")
	var unreachable *UnreachableError
	if _, err := e.svc.Remove(ctx, "heat", []string{"txt"}); !errors.As(err, &unreachable) || !strings.Contains(err.Error(), "may have removed") {
		t.Errorf("lost answer: err = %v; want it said that files may be gone", err)
	}
	if e.rows("id = 'txt'") != 1 || e.scans != 1 {
		t.Errorf("lost answer: row dropped or %d scans; want the row kept and a scan", e.scans)
	}

	e = newEnv(t)
	e.disc.peers = nil
	if _, err := e.svc.Remove(ctx, "heat", []string{"txt"}); !errors.As(err, &unreachable) || len(e.asker.asked) != 0 {
		t.Errorf("app not in Pulse: err = %v; want unreachable and no request", err)
	}
}

func TestClient_AsksForTheMoviesCleanup(t *testing.T) {
	var gotPath, gotKey string
	var gotBody map[string][]string
	answer, status := `{"removed":["/a/b.txt"],"failed":[{"path":"/a/c.txt","reason":"disk full"}]}`, 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey = r.Method+" "+r.URL.Path, r.Header.Get("X-Api-Key")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	c := NewClient(nil)
	removed, failed, err := c.Cleanup(context.Background(), srv.URL, "key", "m1", []string{"/a/b.txt", "/a/c.txt"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "POST /api/v1/movies/m1/cleanup" || gotKey != "key" || len(gotBody["paths"]) != 2 {
		t.Errorf("request = %s, key %q, body %v", gotPath, gotKey, gotBody)
	}
	if len(removed) != 1 || len(failed) != 1 || failed[0].Reason != "disk full" {
		t.Errorf("removed %v, failed %v", removed, failed)
	}

	var refused *AppRefusedError
	answer, status = `{"detail":"nothing was removed: /a/b.txt: subtitles are not removed by a clean-up"}`, 422
	if _, _, err := c.Cleanup(context.Background(), srv.URL, "key", "m1", []string{"/a/b.txt"}); !errors.As(err, &refused) || !strings.Contains(refused.Detail, "subtitles") {
		t.Errorf("422: err = %v; want the app's reason", err)
	}
	answer, status = `{}`, 404
	if _, _, err := c.Cleanup(context.Background(), srv.URL, "key", "m1", []string{"/a/b.txt"}); !errors.As(err, &refused) || !strings.Contains(refused.Detail, "before clean-up") {
		t.Errorf("404: err = %v; want it said the app may be too old", err)
	}
	answer, status = `oops`, 500
	if _, _, err := c.Cleanup(context.Background(), srv.URL, "key", "m1", []string{"/a/b.txt"}); err == nil || errors.As(err, &refused) {
		t.Errorf("500: err = %v; want a failure that is not a refusal", err)
	}
}
