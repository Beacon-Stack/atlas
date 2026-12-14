package ownership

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

	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/testutil"
)

func serve(t *testing.T, routes map[string]any) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "key" {
			http.Error(w, "no key", http.StatusUnauthorized)
			return
		}
		key := r.URL.Path
		if p := r.URL.Query().Get("page"); p != "" {
			key += "?page=" + p
		}
		body, ok := routes[key]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

type m = map[string]any

func TestClient_Movies(t *testing.T) {
	srv := serve(t, map[string]any{
		// Two pages: the list must be read to its end.
		"/api/v1/movies?page=1": m{"total": 2, "movies": []m{{"id": "m1", "title": "Heat", "year": 1995}}},
		"/api/v1/movies?page=2": m{"total": 2, "movies": []m{{"id": "m2", "title": "Ronin", "year": 1998}}},
		"/api/v1/movies/m1/files": []m{
			{"id": "f1", "path": "/data/movies/Heat (1995)/Heat.mkv", "size_bytes": 10, "quality": m{"name": "Bluray-1080p"}},
		},
		"/api/v1/movies/m2/files": []m{},
	})
	got, err := NewClient(nil).Records(context.Background(), "movies", srv.URL+"/", "key")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("got %d records; want 1", len(got))
	}
	r := got[0]
	if r.FileID != "f1" || r.TitleID != "m1" || r.Title != "Heat" || r.Year != 1995 || r.Size != 10 ||
		r.Quality != "Bluray-1080p" || r.Season != nil || r.Path != "/data/movies/Heat (1995)/Heat.mkv" {
		t.Errorf("record = %+v", r)
	}
}

func TestClient_Episodes(t *testing.T) {
	srv := serve(t, map[string]any{
		"/api/v1/series?page=1": m{"total": 2, "series": []m{
			{"id": "s1", "title": "The Wire", "year": 2002, "episode_file_count": 2},
			// Pilot's count says no files, but the series has one. The
			// count is not trusted: the series is asked all the same.
			{"id": "s2", "title": "Miscounted", "year": 2020, "episode_file_count": 0},
		}},
		"/api/v1/series/s2/files":   []m{{"id": "f3", "episode_id": "x", "path": "/data/tv/Miscounted/S01E01.mkv"}},
		"/api/v1/series/s2/seasons": []m{},
		"/api/v1/series/s1/files": []m{
			{"id": "f1", "episode_id": "e2", "path": "/data/tv/The Wire/S01E02.mkv", "size_bytes": 5},
			{"id": "f2", "episode_id": "gone", "path": "/data/tv/The Wire/orphan.mkv"},
		},
		"/api/v1/series/s1/seasons":            []m{{"season_number": 0}, {"season_number": 1}},
		"/api/v1/series/s1/seasons/0/episodes": []m{},
		"/api/v1/series/s1/seasons/1/episodes": []m{
			{"id": "e1", "season_number": 1, "episode_number": 1, "title": "The Target"},
			{"id": "e2", "season_number": 1, "episode_number": 2, "title": "The Detail"},
		},
	})
	got, err := NewClient(nil).Records(context.Background(), "tv", srv.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d records; want 3", len(got))
	}
	if r := got[2]; r.Title != "Miscounted" || r.Path != "/data/tv/Miscounted/S01E01.mkv" {
		t.Errorf("the series Pilot miscounted: record = %+v", r)
	}
	if r := got[0]; r.Title != "The Wire" || r.Season == nil || *r.Season != 1 || *r.Episode != 2 || r.EpisodeTitle != "The Detail" {
		t.Errorf("episode record = %+v", r)
	}
	if r := got[1]; r.Season != nil || r.Episode != nil {
		t.Errorf("a file whose episode is not listed has no numbers: %+v", r)
	}
}

// One failed request fails the whole list: half a list would make
// tracked files look untracked.
func TestClient_AnyFailureFailsTheWholeList(t *testing.T) {
	srv := serve(t, map[string]any{
		"/api/v1/movies?page=1":   m{"total": 2, "movies": []m{{"id": "m1", "title": "Heat"}, {"id": "m2", "title": "Ronin"}}},
		"/api/v1/movies/m1/files": []m{{"id": "f1", "path": "/x"}},
		// m2's files are missing: 404.
	})
	if got, err := NewClient(nil).Records(context.Background(), "movies", srv.URL, "key"); err == nil {
		t.Fatalf("got %d records and no error", len(got))
	}
	if _, err := NewClient(nil).Records(context.Background(), "movies", srv.URL, "wrong"); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("wrong key: err = %v", err)
	}
	if _, err := NewClient(nil).Records(context.Background(), "music", srv.URL, "key"); err == nil {
		t.Error("unknown kind must fail")
	}
}

// The title list is read in pages cut by position. When it changes
// during the read a title can be skipped, so such a list is refused.
func TestClient_ListThatChangedWhileReadIsRefused(t *testing.T) {
	files := []m{}
	for name, routes := range map[string]map[string]any{
		"a title was removed: the total fell and one was skipped": {
			"/api/v1/movies?page=1": m{"total": 3, "movies": []m{{"id": "m1"}}},
			"/api/v1/movies?page=2": m{"total": 2, "movies": []m{{"id": "m3"}}},
		},
		"a title was added: one came twice": {
			"/api/v1/movies?page=1": m{"total": 2, "movies": []m{{"id": "m1"}}},
			"/api/v1/movies?page=2": m{"total": 2, "movies": []m{{"id": "m1"}}},
			"/api/v1/movies?page=3": m{"total": 2, "movies": []m{}},
		},
		"the list ended short of its total": {
			"/api/v1/movies?page=1": m{"total": 2, "movies": []m{{"id": "m1"}}},
			"/api/v1/movies?page=2": m{"total": 2, "movies": []m{}},
		},
		"no total in the answer": {
			"/api/v1/movies?page=1": m{"movies": []m{{"id": "m1"}}},
		},
	} {
		for _, id := range []string{"m1", "m2", "m3"} {
			routes["/api/v1/movies/"+id+"/files"] = files
		}
		srv := serve(t, routes)
		if got, err := NewClient(nil).Records(context.Background(), "movies", srv.URL, "key"); err == nil {
			t.Errorf("%s: got %d records and no error", name, len(got))
		}
	}
}

// ── Service ────────────────────────────────────────────────────────────

type fakeDiscoverer struct {
	peers []pulse.Peer
	err   error
}

func (f *fakeDiscoverer) MediaManagers(context.Context) ([]pulse.Peer, error) { return f.peers, f.err }

type fakeLister struct {
	records map[string][]Record // by base URL
	err     map[string]error
}

func (f *fakeLister) Records(_ context.Context, _, baseURL, _ string) ([]Record, error) {
	if err := f.err[baseURL]; err != nil {
		return nil, err
	}
	return f.records[baseURL], nil
}

type env struct {
	t    *testing.T
	db   *sql.DB
	disc *fakeDiscoverer
	list *fakeLister
	svc  *Service
}

func i64(n int64) *int64 { return &n }

func newEnv(t *testing.T) *env {
	t.Helper()
	db := testutil.DB(t)
	const now = "2026-01-01T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range [][3]string{{"prism", "movies", "/data/movies"}, {"pilot", "tv", "/data/tv"}} {
		exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			s[0], "pulse-"+s[0], s[0], s[1], "http://"+s[0], now, now)
		exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES (?, ?, 'o', ?, ?, ?, ?)`,
			"lib-"+s[0], s[0], s[0], s[2], now, now)
	}
	add := func(lib, path, class string) {
		exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
		      VALUES (?, ?, ?, ?, '/', ?, '.mkv', ?, 1, 0, ?, ?)`, path, lib, path, path, path, class, now, now)
	}
	add("lib-prism", "/data/movies/Heat/Heat.mkv", "video")
	add("lib-prism", "/data/movies/Heat/Heat.en.srt", "subtitle")
	add("lib-prism", "/data/movies/Loose/Loose.mkv", "video")
	add("lib-pilot", "/data/tv/The Wire/S01E02.mkv", "video")
	add("lib-pilot", "/data/tv/Stray/Stray.mkv", "video")

	e := &env{t: t, db: db}
	e.disc = &fakeDiscoverer{peers: []pulse.Peer{
		{ID: "pulse-prism", URL: "http://prism", APIKey: "k"}, {ID: "pulse-pilot", URL: "http://pilot", APIKey: "k"},
	}}
	e.list = &fakeLister{err: map[string]error{}, records: map[string][]Record{
		"http://prism": {
			{FileID: "pf1", Path: "/data/movies/Heat/Heat.mkv", TitleID: "m1", Title: "Heat", Year: 1995},
			// A record whose file is not on disk.
			{FileID: "pf2", Path: "/data/movies/Gone/Gone.mkv", TitleID: "m2", Title: "Gone", Year: 2000},
		},
		"http://pilot": {
			{FileID: "ef1", Path: "/data/tv/The Wire/S01E02.mkv", TitleID: "s1", Title: "The Wire", Year: 2002,
				Season: i64(1), Episode: i64(2), EpisodeTitle: "The Detail"},
		},
	}}
	e.svc = New(db, e.disc, e.list, slog.New(slog.NewTextHandler(io.Discard, nil)))
	return e
}

// state returns "state|title|SxE" for a path.
func (e *env) state(path string) string {
	e.t.Helper()
	var state, title string
	var season, episode sql.NullInt64
	if err := e.db.QueryRow(`SELECT owner_state, owner_title, season, episode FROM files WHERE path = ?`, path).
		Scan(&state, &title, &season, &episode); err != nil {
		e.t.Fatal(err)
	}
	out := state + "|" + title
	if season.Valid {
		out += fmt.Sprintf("|%dx%d", season.Int64, episode.Int64)
	}
	return out
}

func (e *env) check(want map[string]string) {
	e.t.Helper()
	for path, w := range want {
		if got := e.state(path); got != w {
			e.t.Errorf("%s = %q; want %q", path, got, w)
		}
	}
}

func (e *env) recordsError(source string) string {
	e.t.Helper()
	var msg string
	if err := e.db.QueryRow(`SELECT records_error FROM sources WHERE id = ?`, source).Scan(&msg); err != nil {
		e.t.Fatal(err)
	}
	return msg
}

var matched = map[string]string{
	"/data/movies/Heat/Heat.mkv":    "tracked|Heat",
	"/data/movies/Loose/Loose.mkv":  "untracked|",
	"/data/movies/Heat/Heat.en.srt": "|", // not a video: no state
	"/data/tv/The Wire/S01E02.mkv":  "tracked|The Wire|1x2",
	"/data/tv/Stray/Stray.mkv":      "untracked|",
}

func TestSync_LabelsVideosTrackedOrUntracked(t *testing.T) {
	e := newEnv(t)
	e.svc.Sync(context.Background())
	e.check(matched)

	var n int
	if err := e.db.QueryRow(`SELECT record_count FROM sources WHERE id = 'prism'`).Scan(&n); err != nil || n != 2 {
		t.Errorf("prism record_count = %d, %v; want 2", n, err)
	}

	// The app stops tracking a file: it becomes untracked and loses its title.
	e.list.records["http://prism"] = nil
	e.svc.Sync(context.Background())
	e.check(map[string]string{"/data/movies/Heat/Heat.mkv": "untracked|", "/data/tv/The Wire/S01E02.mkv": "tracked|The Wire|1x2"})
}

// "The app did not answer" must never become "the app tracks nothing".
func TestSync_FailedFetchKeepsThePreviousState(t *testing.T) {
	e := newEnv(t)
	e.svc.Sync(context.Background())

	e.list.err["http://prism"] = errors.New("connection refused")
	e.list.records["http://pilot"] = nil // Pilot answers, and now tracks nothing
	e.svc.Sync(context.Background())
	e.check(map[string]string{
		"/data/movies/Heat/Heat.mkv":   "tracked|Heat", // kept
		"/data/tv/The Wire/S01E02.mkv": "untracked|",   // Pilot's answer applied
	})
	if msg := e.recordsError("prism"); !strings.Contains(msg, "connection refused") {
		t.Errorf("prism records_error = %q", msg)
	}
	if msg := e.recordsError("pilot"); msg != "" {
		t.Errorf("pilot records_error = %q; want none", msg)
	}
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM owner_records WHERE source_id = 'prism'`).Scan(&n); err != nil || n != 2 {
		t.Errorf("prism's previous list has %d records, %v; want the 2 it had", n, err)
	}

	// It recovers: the error clears.
	delete(e.list.err, "http://prism")
	e.svc.Sync(context.Background())
	if msg := e.recordsError("prism"); msg != "" {
		t.Errorf("after recovery records_error = %q", msg)
	}
}

func TestSync_PulseDownOrAppUnregisteredKeepsThePreviousState(t *testing.T) {
	e := newEnv(t)
	e.svc.Sync(context.Background())

	e.disc.err = errors.New("pulse offline")
	e.svc.Sync(context.Background())
	e.check(matched)
	if e.recordsError("prism") == "" || e.recordsError("pilot") == "" {
		t.Error("both sources should say why they were not compared")
	}

	e.disc.err = nil
	e.disc.peers = e.disc.peers[1:] // Prism gone from Pulse
	e.svc.Sync(context.Background())
	e.check(matched)
	if msg := e.recordsError("prism"); !strings.Contains(msg, "not registered") {
		t.Errorf("prism records_error = %q", msg)
	}
}

// An app answering from an empty or reset database would untrack
// everything at once. The first such list is held back; the same answer
// again is believed.
func TestSync_SuddenDropIsHeldBackOnce(t *testing.T) {
	e := newEnv(t)
	var recs []Record
	for i := range 12 {
		path := fmt.Sprintf("/data/movies/M%02d/M%02d.mkv", i, i)
		if _, err := e.db.Exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
		      VALUES (?, 'lib-prism', ?, ?, '/', ?, '.mkv', 'video', 1, 0, 'x', 'x')`, path, path, path, path); err != nil {
			t.Fatal(err)
		}
		recs = append(recs, Record{FileID: fmt.Sprintf("f%d", i), Path: path, TitleID: "m", Title: "M", Year: 2000})
	}
	e.list.records["http://prism"] = recs
	ctx := context.Background()
	e.svc.Sync(ctx)
	e.check(map[string]string{"/data/movies/M00/M00.mkv": "tracked|M"})

	// Prism answers with nothing.
	e.list.records["http://prism"] = nil
	e.svc.Sync(ctx)
	e.check(map[string]string{"/data/movies/M00/M00.mkv": "tracked|M", "/data/movies/M11/M11.mkv": "tracked|M"})
	if msg := e.recordsError("prism"); !strings.Contains(msg, "0 of the 12") {
		t.Errorf("records_error = %q; want it to say 0 of the 12", msg)
	}

	// A smaller loss in between is applied as usual and ends the doubt.
	e.list.records["http://prism"] = recs[:11]
	e.svc.Sync(ctx)
	e.check(map[string]string{"/data/movies/M00/M00.mkv": "tracked|M", "/data/movies/M11/M11.mkv": "untracked|"})
	if msg := e.recordsError("prism"); msg != "" {
		t.Errorf("records_error = %q; want none", msg)
	}

	// Nothing, twice in a row: the second time it is true.
	e.list.records["http://prism"] = nil
	e.svc.Sync(ctx)
	e.check(map[string]string{"/data/movies/M00/M00.mkv": "tracked|M"})
	e.svc.Sync(ctx)
	e.check(map[string]string{"/data/movies/M00/M00.mkv": "untracked|"})
	if msg := e.recordsError("prism"); msg != "" {
		t.Errorf("records_error = %q; want none once the list is accepted", msg)
	}
}

// Where a sudden drop begins: fewer than half of at least ten tracked
// files left. Exactly half is applied, and so is any loss in a source
// that tracked fewer than ten.
func TestSync_SuddenDropBoundaries(t *testing.T) {
	for _, tc := range []struct {
		before, after int
		held          bool
	}{
		{12, 6, false}, // exactly half
		{12, 5, true},
		{10, 4, true}, // the fewest files the rule covers
		{10, 5, false},
		{9, 0, false}, // fewer than ten tracked
	} {
		t.Run(fmt.Sprintf("%d to %d", tc.before, tc.after), func(t *testing.T) {
			e := newEnv(t)
			var recs []Record
			var last string
			for i := range tc.before {
				last = fmt.Sprintf("/data/movies/M%02d/M%02d.mkv", i, i)
				if _, err := e.db.Exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
				      VALUES (?, 'lib-prism', ?, ?, '/', ?, '.mkv', 'video', 1, 0, 'x', 'x')`, last, last, last, last); err != nil {
					t.Fatal(err)
				}
				recs = append(recs, Record{FileID: fmt.Sprintf("f%d", i), Path: last, TitleID: "m", Title: "M", Year: 2000})
			}
			e.list.records["http://prism"] = recs
			ctx := context.Background()
			e.svc.Sync(ctx)
			e.check(map[string]string{last: "tracked|M"})

			e.list.records["http://prism"] = recs[:tc.after]
			e.svc.Sync(ctx)
			want := "untracked|"
			if tc.held {
				want = "tracked|M"
			}
			e.check(map[string]string{last: want})
			if msg := e.recordsError("prism"); (msg != "") != tc.held {
				t.Errorf("records_error = %q; held back = %v", msg, tc.held)
			}
		})
	}
}
