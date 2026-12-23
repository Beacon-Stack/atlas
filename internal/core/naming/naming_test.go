package naming

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/testutil"
)

// app stands in for Pilot or Prism: it records every request and
// answers each rename path with what answers holds for it.
type app struct {
	srv      *httptest.Server
	requests []*http.Request
	answers  map[string]string // path -> body; a missing path is a 404
	codes    map[string]int
}

func newApp(t *testing.T) *app {
	a := &app{answers: map[string]string{}, codes: map[string]int{}}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.requests = append(a.requests, r)
		w.Header().Set("Content-Type", "application/json")
		body, ok := a.answers[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if code := a.codes[r.URL.Path]; code != 0 {
			w.WriteHeader(code)
		}
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(a.srv.Close)
	return a
}

const nothing = `{"dry_run":true,"renamed":[]}`

// The apps' rename endpoints rename for real unless dry_run=true is in
// the address. Every request this package makes must carry it.
func TestClient_EveryRequestIsADryRun(t *testing.T) {
	a := newApp(t)
	a.answers["/api/v1/movies/m1/rename"] = nothing
	a.answers["/api/v1/movies/m 2/rename"] = nothing
	a.answers["/api/v1/series/s1/rename"] = nothing
	c := NewClient(nil)
	ctx := context.Background()
	if _, err := c.Proposals(ctx, "movies", a.srv.URL+"/", "key", []string{"m1", "m 2", "gone"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Proposals(ctx, "tv", a.srv.URL, "key", []string{"s1"}, ""); err != nil {
		t.Fatal(err)
	}
	if len(a.requests) != 4 {
		t.Fatalf("%d requests; want 4", len(a.requests))
	}
	for _, r := range a.requests {
		if r.URL.Query().Get("dry_run") != "true" {
			t.Errorf("%s %s was asked without dry_run=true: it would rename files", r.Method, r.URL)
		}
		if r.Method != http.MethodPost || !strings.HasSuffix(r.URL.Path, "/rename") {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("X-Api-Key") != "key" {
			t.Errorf("%s: no API key sent", r.URL.Path)
		}
	}
	if _, err := c.Proposals(ctx, "music", a.srv.URL, "key", []string{"x"}, ""); err == nil {
		t.Error("an unknown kind was asked; want an error")
	}
}

// An app that does not say its answer was a dry run may have renamed
// the files. The round stops there: no further title is asked.
func TestClient_AnswerThatIsNotADryRunStopsTheRound(t *testing.T) {
	for _, body := range []string{`{"dry_run":false,"renamed":[]}`, `{"renamed":[]}`} {
		a := newApp(t)
		a.answers["/api/v1/movies/m1/rename"] = body
		a.answers["/api/v1/movies/m2/rename"] = nothing
		_, err := NewClient(nil).Proposals(context.Background(), "movies", a.srv.URL, "key", []string{"m1", "m2"}, "")
		if !errors.Is(err, ErrNotDryRun) {
			t.Errorf("%s: err = %v; want ErrNotDryRun", body, err)
		}
		if len(a.requests) != 1 {
			t.Errorf("%s: %d requests; want the round to stop after the first", body, len(a.requests))
		}
	}
}

func TestClient_AnyFailureFailsTheWholeList(t *testing.T) {
	const one = `{"dry_run":true,"renamed":[{"file_id":"f1","old_path":"/data/a.mkv","new_path":"/data/b.mkv"}]}`
	for name, second := range map[string]struct {
		code int
		body string
	}{
		"server error":   {500, `{}`},
		"refused":        {422, `{"detail":"rename failed"}`},
		"not JSON":       {200, `<html>`},
		"relative path":  {200, `{"dry_run":true,"renamed":[{"file_id":"f2","old_path":"/data/c.mkv","new_path":"d.mkv"}]}`},
		"no file id":     {200, `{"dry_run":true,"renamed":[{"old_path":"/data/c.mkv","new_path":"/data/d.mkv"}]}`},
		"no path at all": {200, `{"dry_run":true,"renamed":[{"file_id":"f2"}]}`},
	} {
		a := newApp(t)
		a.answers["/api/v1/movies/m1/rename"] = one
		a.answers["/api/v1/movies/m2/rename"] = second.body
		a.codes["/api/v1/movies/m2/rename"] = second.code
		got, err := NewClient(nil).Proposals(context.Background(), "movies", a.srv.URL, "key", []string{"m1", "m2"}, "")
		if err == nil || got != nil {
			t.Errorf("%s: got %v, err %v; want no list and an error", name, got, err)
		}
	}
}

func TestClient_ReadsTheProposals(t *testing.T) {
	a := newApp(t)
	a.answers["/api/v1/series/s1/rename"] = `{"dry_run":true,"renamed":[
		{"file_id":"f1","old_path":"/data/tv/Show/ep1.mkv","new_path":"/data/tv/Show (2020)/Season 01/Show - S01E01 - Pilot WEBDL-1080p.mkv",
		 "extra_files":[{"old_path":"/data/tv/Show/ep1.en.srt","new_path":"x"},{"old_path":"/data/tv/Show/ep1.de.srt","new_path":"y"}]},
		{"file_id":"f2","old_path":"/data/tv/Show/same.mkv","new_path":"/data/tv/Show/same.mkv"}]}`
	got, err := NewClient(nil).Proposals(context.Background(), "tv", a.srv.URL, "key", []string{"s1", "deleted-since"}, "")
	if err != nil {
		t.Fatal(err)
	}
	want := Proposal{FileID: "f1", TitleID: "s1", Path: "/data/tv/Show/ep1.mkv", NewPath: "/data/tv/Show (2020)/Season 01/Show - S01E01 - Pilot WEBDL-1080p.mkv", ExtraFiles: 2}
	if len(got) != 1 || got[0] != want {
		t.Errorf("proposals = %+v; want only %+v", got, want)
	}
}

// Rename is the one request that changes files: it goes to the title's
// rename address with dry_run=false, once, and reports every file the
// app moved.
func TestClient_RenameAsksForARealRenameOfOneTitle(t *testing.T) {
	a := newApp(t)
	a.answers["/api/v1/series/s1/rename"] = `{"dry_run":false,"renamed":[
		{"file_id":"f1","old_path":"/data/tv/Show/ep1.mkv","new_path":"/data/tv/Show/Show - S01E01.mkv",
		 "extra_files":[{"old_path":"/data/tv/Show/ep1.en.srt","new_path":"/data/tv/Show/Show - S01E01.en.srt"}]}]}`
	got, err := renameOnly(NewClient(nil), "tv", a.srv.URL, "s1")
	if err != nil {
		t.Fatal(err)
	}
	want := []Move{
		{Path: "/data/tv/Show/ep1.mkv", NewPath: "/data/tv/Show/Show - S01E01.mkv"},
		{Path: "/data/tv/Show/ep1.en.srt", NewPath: "/data/tv/Show/Show - S01E01.en.srt"},
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("moves = %v; want %v", got, want)
	}
	if len(a.requests) != 1 || a.requests[0].Method != http.MethodPost || a.requests[0].URL.RawQuery != "dry_run=false" ||
		a.requests[0].Header.Get("X-Api-Key") != "key" {
		t.Errorf("requests = %d, first %s %s; want one POST with dry_run=false", len(a.requests), a.requests[0].Method, a.requests[0].URL)
	}
}

func TestClient_RenameSaysWhenTheAppRefused(t *testing.T) {
	for name, c := range map[string]struct {
		code    int
		body    string
		refused string // part of the refusal; empty for a plain error
	}{
		"app's reason":     {422, `{"detail":"rename failed","errors":[{"message":"target exists: /data/x.mkv"}]}`, "target exists"},
		"title gone":       {0, "", "no longer has this title"},
		"only previewed":   {200, `{"dry_run":true,"renamed":[]}`, "only previewed"},
		"server error":     {500, `{}`, ""},
		"unreadable":       {200, `<html>`, ""},
		"not a whole path": {200, `{"dry_run":false,"renamed":[{"file_id":"f","old_path":"/a","new_path":"b"}]}`, ""},
	} {
		a := newApp(t)
		if c.code != 0 {
			a.answers["/api/v1/movies/m1/rename"] = c.body
			a.codes["/api/v1/movies/m1/rename"] = c.code
		}
		got, err := renameOnly(NewClient(nil), "movies", a.srv.URL, "m1")
		var refused *AppRefusedError
		if err == nil || got != nil {
			t.Errorf("%s: got %v, err %v; want an error and no moves", name, got, err)
		} else if errors.As(err, &refused) != (c.refused != "") || !strings.Contains(err.Error(), c.refused) {
			t.Errorf("%s: err = %v; want refusal %q", name, err, c.refused)
		}
	}
}

// renameOnly asks for a rename without a scope and returns the files.
func renameOnly(c *Client, kind, baseURL, titleID string) ([]Move, error) {
	files, _, err := c.Rename(context.Background(), kind, baseURL, "key", titleID, "")
	return files, err
}

// Prism can rename the file, the folder or both. The list asks it for
// both; Pilot has one way and is asked plainly. Only an app that says
// which scope it answered for is taken to have scopes.
func TestClient_ScopeIsAskedOfAnAppThatHasScopes(t *testing.T) {
	a := newApp(t)
	const renamed = `"renamed":[{"file_id":"f1","old_path":"/data/m/Old/a.mkv","new_path":"/data/m/New/b.mkv"}]`
	a.answers["/api/v1/movies/new/rename"] = `{"dry_run":true,"scope":"both",` + renamed + `}`
	a.answers["/api/v1/movies/old/rename"] = `{"dry_run":true,` + renamed + `}`
	a.answers["/api/v1/series/s1/rename"] = `{"dry_run":true,` + renamed + `}`
	c := NewClient(nil)
	ctx := context.Background()
	got, err := c.Proposals(ctx, "movies", a.srv.URL, "key", []string{"new", "old"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got[0].Scoped || got[1].Scoped {
		t.Errorf("proposals = %+v; want only the app that said its scope to have scopes", got)
	}
	if _, err := c.Proposals(ctx, "tv", a.srv.URL, "key", []string{"s1"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Proposals(ctx, "movies", a.srv.URL, "key", []string{"new"}, ScopeFile); err != nil {
		t.Fatal(err)
	}
	var queries []string
	for _, r := range a.requests {
		queries = append(queries, r.URL.RawQuery)
	}
	want := "[dry_run=true&scope=both dry_run=true&scope=both dry_run=true dry_run=true&scope=file]"
	if fmt.Sprint(queries) != want {
		t.Errorf("queries = %v; want %s", queries, want)
	}

	// A real rename carries the scope and reports folders moved whole.
	a.answers["/api/v1/movies/new/rename"] = `{"dry_run":false,"scope":"folder",` + renamed + `,"folders":[{"old_path":"/data/m/Old","new_path":"/data/m/New"}]}`
	files, folders, err := c.Rename(ctx, "movies", a.srv.URL, "key", "new", ScopeFolder)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || len(folders) != 1 || folders[0] != (Move{Path: "/data/m/Old", NewPath: "/data/m/New"}) {
		t.Errorf("files %v, folders %v; want one of each", files, folders)
	}
	if q := a.requests[len(a.requests)-1].URL.RawQuery; q != "dry_run=false&scope=folder" {
		t.Errorf("rename query = %q; want dry_run=false&scope=folder", q)
	}
}

type fakeDiscoverer struct {
	peers []pulse.Peer
	err   error
}

func (f *fakeDiscoverer) MediaManagers(context.Context) ([]pulse.Peer, error) { return f.peers, f.err }

// fakeAsker answers per kind and records which titles it was asked for.
type fakeAsker struct {
	answers map[string][]Proposal
	errs    map[string]error
	asked   map[string][]string

	// What Rename answers, the titles it was called for (with the
	// scope, when one was asked), and what Proposals answers once it
	// has been called.
	moves       []Move
	folders     []Move
	renameErr   error
	renamed     []string
	afterRename []Proposal
	// byScope, when set for a scope, is what Proposals answers when
	// asked with that scope.
	byScope map[string][]Proposal
}

func (f *fakeAsker) Rename(_ context.Context, kind, _, _, titleID, scope string) ([]Move, []Move, error) {
	if scope != "" {
		titleID += ":" + scope
	}
	f.renamed = append(f.renamed, titleID)
	f.answers[kind] = f.afterRename
	f.byScope = nil
	return f.moves, f.folders, f.renameErr
}

func (f *fakeAsker) Proposals(_ context.Context, kind, _, _ string, titleIDs []string, scope string) ([]Proposal, error) {
	if f.asked == nil {
		f.asked = map[string][]string{}
	}
	f.asked[kind] = titleIDs
	if got, ok := f.byScope[scope]; ok && scope != "" {
		return got, f.errs[kind]
	}
	return f.answers[kind], f.errs[kind]
}

type env struct {
	t     *testing.T
	db    *sql.DB
	disc  *fakeDiscoverer
	asker *fakeAsker
	svc   *Service
}

const at = "2026-01-01T00:00:00Z"

// newEnv has Prism with one library and Pilot with one. Prism tracks
// two files of Heat and one of Ronin; Pilot tracks one episode. One
// movie file is untracked and one tracked file was not found by the
// last scan.
func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, db: testutil.DB(t), asker: &fakeAsker{answers: map[string][]Proposal{}, errs: map[string]error{}}}
	for _, s := range [][3]string{{"prism", "movies", "/data/movies"}, {"pilot", "tv", "/data/tv"}} {
		e.exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, records_synced_at, record_count, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, 4, ?, ?)`,
			s[0], "pulse-"+s[0], s[0], s[1], "http://"+s[0], at, at, at)
		e.exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES (?, ?, 'o', ?, ?, ?, ?)`,
			"lib-"+s[0], s[0], s[0], s[2], at, at)
	}
	add := func(id, lib, source, path, titleID, title, state string, missing any) {
		e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at, missing_since, owner_state, owner_title, owner_year)
		        VALUES (?, ?, ?, ?, '/', ?, '.mkv', 'video', 700, 1234, ?, ?, ?, ?, ?, 1995)`, id, lib, path, path, path, at, at, missing, state, title)
		if state == "tracked" {
			e.exec(`INSERT INTO owner_records (source_id, owner_file_id, path, title_id, title) VALUES (?, ?, ?, ?, ?)`, source, "o-"+id, path, titleID, title)
		}
	}
	add("heat-a", "lib-prism", "prism", "/data/movies/Heat.1995.720p/heat.mkv", "m-heat", "Heat", "tracked", nil)
	add("heat-b", "lib-prism", "prism", "/data/movies/Heat (1995)/Heat.1995.1080p.BluRay.mkv", "m-heat", "Heat", "tracked", nil)
	add("ronin", "lib-prism", "prism", "/data/movies/Ronin (1998)/Ronin (1998) Bluray-1080p.mkv", "m-ronin", "Ronin", "tracked", nil)
	add("gone", "lib-prism", "prism", "/data/movies/Gone/gone.mkv", "m-gone", "Gone", "tracked", at)
	add("loose", "lib-prism", "prism", "/data/movies/Loose/loose.mkv", "", "", "untracked", nil)
	add("wire", "lib-pilot", "pilot", "/data/tv/The Wire/the.wire.s01e02.mkv", "s-wire", "The Wire", "tracked", nil)

	e.disc = &fakeDiscoverer{peers: []pulse.Peer{{ID: "pulse-prism", URL: "http://prism"}, {ID: "pulse-pilot", URL: "http://pilot"}}}
	e.svc = New(e.db, e.disc, e.asker, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.svc.now = func() time.Time { return time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC) }
	return e
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) list(libraryID string, limit int) Report {
	e.t.Helper()
	rep, err := e.svc.List(context.Background(), libraryID, limit)
	if err != nil {
		e.t.Fatal(err)
	}
	return rep
}

func (e *env) source(rep Report, id string) Source {
	e.t.Helper()
	for _, s := range rep.Sources {
		if s.ID == id {
			return s
		}
	}
	e.t.Fatalf("no source %q in %+v", id, rep.Sources)
	return Source{}
}

func TestRefresh_ListsWhatTheAppsWouldRename(t *testing.T) {
	e := newEnv(t)
	e.asker.answers["movies"] = []Proposal{
		// Both files of Heat would get one name: neither can have it.
		{FileID: "o-heat-a", Path: "/data/movies/Heat.1995.720p/heat.mkv", NewPath: "/data/movies/Heat.1995.720p/Heat (1995) Bluray-1080p.mkv"},
		{FileID: "o-gone", Path: "/data/movies/Gone/gone.mkv", NewPath: "/data/movies/Gone/Gone (1995).mkv"},
	}
	e.asker.answers["tv"] = []Proposal{
		{FileID: "o-wire", Path: "/data/tv/The Wire/the.wire.s01e02.mkv", NewPath: "/data/tv/The Wire (2002)/Season 01/The Wire - S01E02.mkv", ExtraFiles: 1},
	}
	e.svc.Refresh(context.Background())

	if got := fmt.Sprint(e.asker.asked["movies"]); got != "[m-gone m-heat m-ronin]" {
		t.Errorf("Prism was asked about %s; want every title of its file list, once", got)
	}
	rep := e.list("", 0)
	if rep.Total != 2 || len(rep.Files) != 2 {
		t.Fatalf("files = %+v; want heat-a and wire (a file the last scan did not find is left out)", rep.Files)
	}
	heat, wire := rep.Files[0], rep.Files[1]
	if heat.FileID != "heat-a" || heat.Title != "Heat" || heat.Year != 1995 || heat.FolderChanges || heat.NameTaken {
		t.Errorf("heat = %+v; want heat-a, same folder, name free", heat)
	}
	if wire.FileID != "wire" || !wire.FolderChanges || wire.ExtraFiles != 1 || wire.LibraryID != "lib-pilot" {
		t.Errorf("wire = %+v; want a move to another folder with one subtitle", wire)
	}
	if rep.UntrackedVideos != 1 {
		t.Errorf("untracked videos = %d; want 1", rep.UntrackedVideos)
	}
	prism := e.source(rep, "prism")
	if prism.CheckedAt != "2026-01-02T00:00:00Z" || prism.Error != "" || prism.Files != 1 || prism.Tracked != 4 {
		t.Errorf("prism = %+v; want checked, 1 of 4 files", prism)
	}

	if got := e.list("lib-pilot", 0); got.Total != 1 || got.Files[0].FileID != "wire" {
		t.Errorf("lib-pilot = %+v; want only wire", got.Files)
	}
	if got := e.list("", 1); got.Total != 2 || len(got.Files) != 1 {
		t.Errorf("limit 1: %d of %d; want 1 of 2", len(got.Files), got.Total)
	}
}

// The apps never overwrite. A rename to a name that a file has, or that
// two files would get, is shown as one that would be refused.
func TestList_SaysWhenTheNewNameIsTaken(t *testing.T) {
	e := newEnv(t)
	e.asker.answers["movies"] = []Proposal{
		{FileID: "o-heat-a", TitleID: "m-heat", Path: "/data/movies/Heat.1995.720p/heat.mkv", NewPath: "/data/movies/Heat (1995)/Heat.1995.1080p.BluRay.mkv"},
		{FileID: "o-ronin", TitleID: "m-ronin", Path: "/data/movies/Ronin (1998)/Ronin (1998) Bluray-1080p.mkv", NewPath: "/data/movies/Ronin (1998)/Ronin.mkv"},
	}
	e.svc.Refresh(context.Background())
	rep := e.list("", 0)
	if len(rep.Files) != 2 || !rep.Files[0].NameTaken || rep.Files[1].NameTaken {
		t.Fatalf("files = %+v; want heat-a's new name taken by heat-b, ronin's free", rep.Files)
	}
	// heat-b is the same movie in Prism: heat-a is a second copy.
	if d := rep.Files[0].DuplicateOf; d == nil || d.FileID != "heat-b" || rep.Files[1].DuplicateOf != nil {
		t.Errorf("duplicate of = %+v; want heat-a flagged as a second copy of heat-b, ronin not", d)
	}
	// A name held by another title's file, or by a file no app tracks,
	// is taken but is no second copy.
	e.asker.answers["movies"] = []Proposal{
		{FileID: "o-heat-a", TitleID: "m-heat", Path: "/data/movies/Heat.1995.720p/heat.mkv", NewPath: "/data/movies/Ronin (1998)/Ronin (1998) Bluray-1080p.mkv"},
		{FileID: "o-ronin", TitleID: "m-ronin", Path: "/data/movies/Ronin (1998)/Ronin (1998) Bluray-1080p.mkv", NewPath: "/data/movies/Loose/loose.mkv"},
	}
	e.svc.Refresh(context.Background())
	for _, f := range e.list("", 0).Files {
		if !f.NameTaken || f.DuplicateOf != nil {
			t.Errorf("%s: taken %v, duplicate of %+v; want taken and no second copy", f.Path, f.NameTaken, f.DuplicateOf)
		}
	}

	e.asker.answers["movies"] = []Proposal{
		{FileID: "o-heat-a", Path: "/data/movies/Heat.1995.720p/heat.mkv", NewPath: "/data/movies/Heat (1995)/Heat (1995) Bluray-1080p.mkv"},
		{FileID: "o-heat-b", Path: "/data/movies/Heat (1995)/Heat.1995.1080p.BluRay.mkv", NewPath: "/data/movies/Heat (1995)/Heat (1995) Bluray-1080p.mkv"},
	}
	e.svc.Refresh(context.Background())
	rep = e.list("", 0)
	if len(rep.Files) != 2 || !rep.Files[0].NameTaken || !rep.Files[1].NameTaken {
		t.Errorf("files = %+v; want both taken: two files would get one name", rep.Files)
	}
}

// "The app did not answer" is not "every name is right": the previous
// list stays, with the reason.
func TestRefresh_AppThatCannotBeAskedKeepsThePreviousList(t *testing.T) {
	e := newEnv(t)
	e.asker.answers["movies"] = []Proposal{
		{FileID: "o-heat-a", Path: "/data/movies/Heat.1995.720p/heat.mkv", NewPath: "/data/movies/Heat.1995.720p/Heat (1995).mkv"},
	}
	e.svc.Refresh(context.Background())

	e.asker.answers["movies"], e.asker.errs["movies"] = nil, errors.New("connection refused")
	e.svc.now = func() time.Time { return time.Date(2026, 1, 3, 0, 0, 0, 0, time.UTC) }
	e.svc.Refresh(context.Background())
	rep := e.list("", 0)
	prism := e.source(rep, "prism")
	if rep.Total != 1 || prism.CheckedAt != "2026-01-02T00:00:00Z" || !strings.Contains(prism.Error, "connection refused") {
		t.Errorf("after a failed round: %d files, prism %+v; want the list of the round before and the reason", rep.Total, prism)
	}
	if pilot := e.source(rep, "pilot"); pilot.Error != "" || pilot.CheckedAt != "2026-01-03T00:00:00Z" {
		t.Errorf("pilot = %+v; want it asked all the same", pilot)
	}

	// Pulse down, or the app gone from it: the same.
	e.disc.err = pulse.ErrNotConnected
	e.svc.Refresh(context.Background())
	if rep := e.list("", 0); rep.Total != 1 || e.source(rep, "pilot").Error == "" {
		t.Errorf("with Pulse down: %d files, pilot %+v; want the list kept and a reason", rep.Total, e.source(rep, "pilot"))
	}
	e.disc.err, e.disc.peers = nil, e.disc.peers[1:]
	e.asker.errs["movies"] = nil
	e.svc.Refresh(context.Background())
	rep = e.list("", 0)
	if rep.Total != 1 || !strings.Contains(e.source(rep, "prism").Error, "not registered") {
		t.Errorf("with Prism gone from Pulse: %d files, prism %+v; want the list kept", rep.Total, e.source(rep, "prism"))
	}

	// Asked again and answering: the list is replaced and the reason goes.
	e.disc.peers = []pulse.Peer{{ID: "pulse-prism"}, {ID: "pulse-pilot"}}
	e.svc.Refresh(context.Background())
	rep = e.list("", 0)
	if rep.Total != 0 || e.source(rep, "prism").Error != "" {
		t.Errorf("after a good round: %d files, prism %+v; want none and no reason", rep.Total, e.source(rep, "prism"))
	}
}

// A source whose file list was never read has no titles to ask about.
// Asking about none and recording "checked" would say all is well.
func TestRefresh_SourceWithoutAFileListIsNotAsked(t *testing.T) {
	e := newEnv(t)
	e.exec(`UPDATE sources SET records_synced_at = NULL WHERE id = 'pilot'`)
	e.svc.Refresh(context.Background())
	if _, asked := e.asker.asked["tv"]; asked {
		t.Error("Pilot was asked without a file list")
	}
	if pilot := e.source(e.list("", 0), "pilot"); pilot.CheckedAt != "" {
		t.Errorf("pilot = %+v; want never checked", pilot)
	}
}

const (
	heatOld = "/data/movies/Heat.1995.720p/heat.mkv"
	heatNew = "/data/movies/Heat.1995.720p/Heat (1995).mkv"
)

// listed puts heat-a in the list as Prism's answer to the last scan.
func (e *env) listed() {
	e.t.Helper()
	e.asker.answers["movies"] = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: heatNew}}
	e.svc.Refresh(context.Background())
	if rep := e.list("", 0); rep.Total != 1 || rep.Files[0].TitleID != "m-heat" {
		e.t.Fatalf("list = %+v; want heat-a of title m-heat", rep.Files)
	}
}

func (e *env) pathOf(table, where string) string {
	e.t.Helper()
	var p string
	if err := e.db.QueryRow(`SELECT path FROM ` + table + ` WHERE ` + where).Scan(&p); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func refusal(err error) string {
	var r *RefusedError
	if errors.As(err, &r) {
		return r.Reason
	}
	return ""
}

func TestRename_TheAppRenamesAndAtlasRecordsTheNewNames(t *testing.T) {
	e := newEnv(t)
	e.listed()
	woken := 0
	e.svc.SetAfterRename(func() { woken++ })
	e.asker.moves = []Move{{Path: heatOld, NewPath: heatNew}}

	got, err := e.svc.Rename(context.Background(), "heat-a", "")
	if err != nil {
		t.Fatal(err)
	}
	if got.App != "prism" || len(got.Files) != 1 || fmt.Sprint(e.asker.renamed) != "[m-heat]" {
		t.Errorf("renamed = %+v, asked for %v; want one file, one request for m-heat", got, e.asker.renamed)
	}
	// The row keeps its id and takes the new name, so the next scan
	// finds the file it knows and nothing looks deleted.
	var rel, dir, name string
	if err := e.db.QueryRow(`SELECT rel_path, dir, name FROM files WHERE id = 'heat-a' AND path = ?`, heatNew).Scan(&rel, &dir, &name); err != nil {
		t.Fatalf("heat-a does not have its new path: %v", err)
	}
	if rel != "Heat.1995.720p/Heat (1995).mkv" || dir != "/data/movies/Heat.1995.720p" || name != "Heat (1995).mkv" {
		t.Errorf("rel %q, dir %q, name %q; want them to follow the new path", rel, dir, name)
	}
	if p := e.pathOf("owner_records", "owner_file_id = 'o-heat-a'"); p != heatNew {
		t.Errorf("Prism's record has %q; want the new path, so the file stays tracked", p)
	}
	if rep := e.list("", 0); rep.Total != 0 {
		t.Errorf("list = %+v; want the renamed title gone from it", rep.Files)
	}
	if woken != 1 {
		t.Errorf("a scan was started %d times; want once", woken)
	}
}

// A person agreed to the names they were shown. When the app would now
// do something else, nothing is renamed and the list is corrected.
func TestRename_NothingIsRenamedWhenTheListIsNoLongerTrue(t *testing.T) {
	other := "/data/movies/Heat.1995.720p/Heat (1995) Bluray-720p.mkv"
	for name, now := range map[string][]Proposal{
		"another name": {{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: other}},
		"one more file": {
			{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: heatNew},
			{FileID: "o-heat-b", TitleID: "m-heat", Path: "/data/movies/Heat (1995)/Heat.1995.1080p.BluRay.mkv", NewPath: "/data/movies/Heat (1995)/Heat (1995).mkv"},
		},
		"nothing any more": nil,
	} {
		e := newEnv(t)
		e.listed()
		e.asker.answers["movies"] = now
		_, err := e.svc.Rename(context.Background(), "heat-a", "")
		if !strings.Contains(refusal(err), "has changed") {
			t.Errorf("%s: err = %v; want a refusal saying the list has changed", name, err)
		}
		if len(e.asker.renamed) != 0 {
			t.Errorf("%s: the app was asked to rename", name)
		}
		if rep := e.list("", 0); rep.Total != len(now) {
			t.Errorf("%s: list has %d files; want it corrected to %d", name, rep.Total, len(now))
		}
	}
}

func TestRename_RefusedWithoutAskingForARename(t *testing.T) {
	e := newEnv(t)
	e.listed()
	e.exec(`INSERT INTO name_proposals (source_id, owner_file_id, path, new_path) VALUES ('prism', 'o-ronin', '/data/movies/Ronin (1998)/Ronin (1998) Bluray-1080p.mkv', '/data/movies/Ronin (1998)/Ronin.mkv')`)
	e.exec(`INSERT INTO name_proposals (source_id, owner_file_id, title_id, path, new_path) VALUES ('prism', 'o-gone', 'm-gone', '/data/movies/Gone/gone.mkv', '/data/movies/Gone/Gone.mkv')`)
	ctx := context.Background()

	if _, err := e.svc.Rename(ctx, "nope", ""); !errors.Is(err, ErrFileNotFound) {
		t.Errorf("unknown file: err = %v; want ErrFileNotFound", err)
	}
	for id, want := range map[string]string{
		"loose": "no app would rename",    // untracked
		"wire":  "no app would rename",    // tracked, already well named
		"gone":  "did not find",           // not on disk at the last scan
		"ronin": "made again by the next", // listed before titles were recorded
	} {
		if _, err := e.svc.Rename(ctx, id, ""); !strings.Contains(refusal(err), want) {
			t.Errorf("%s: err = %v; want a refusal with %q", id, err, want)
		}
	}

	var unreachable *UnreachableError
	e.asker.errs["movies"] = errors.New("connection refused")
	if _, err := e.svc.Rename(ctx, "heat-a", ""); !errors.As(err, &unreachable) {
		t.Errorf("app not answering the check: err = %v; want UnreachableError", err)
	}
	e.disc.err = pulse.ErrNotConnected
	if _, err := e.svc.Rename(ctx, "heat-a", ""); !errors.As(err, &unreachable) {
		t.Errorf("Pulse down: err = %v; want UnreachableError", err)
	}
	e.disc.err, e.disc.peers = nil, e.disc.peers[1:]
	if _, err := e.svc.Rename(ctx, "heat-a", ""); !errors.As(err, &unreachable) {
		t.Errorf("Prism gone from Pulse: err = %v; want UnreachableError", err)
	}
	if len(e.asker.renamed) != 0 {
		t.Errorf("the app was asked to rename %v; want never", e.asker.renamed)
	}
}

// An app that stops part-way has renamed some files. Atlas does not
// guess which: it asks what is left, says so, and starts a scan.
func TestRename_AppThatStopsPartWay(t *testing.T) {
	e := newEnv(t)
	e.listed()
	woken := 0
	e.svc.SetAfterRename(func() { woken++ })
	e.asker.renameErr = &AppRefusedError{Detail: "target exists: " + heatNew}
	e.asker.afterRename = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: heatNew}}

	_, err := e.svc.Rename(context.Background(), "heat-a", "")
	if got := refusal(err); !strings.Contains(got, "target exists") || !strings.Contains(got, "prism") {
		t.Errorf("err = %v; want a refusal with the app's name and reason", err)
	}
	if p := e.pathOf("files", "id = 'heat-a'"); p != heatOld {
		t.Errorf("heat-a has %q; a rename that was not confirmed must not be recorded", p)
	}
	if rep := e.list("", 0); rep.Total != 1 || woken != 1 {
		t.Errorf("list has %d files, scans started %d; want what is left listed and one scan", rep.Total, woken)
	}

	// An answer that cannot be read: it is not known what happened.
	e.asker.renameErr = errors.New("unreadable answer")
	var unreachable *UnreachableError
	if _, err := e.svc.Rename(context.Background(), "heat-a", ""); !errors.As(err, &unreachable) || woken != 2 {
		t.Errorf("err = %v, scans %d; want UnreachableError and a second scan", err, woken)
	}
}

// Only a move inside one library of the app, to a path with no row, is
// recorded. The rest is left for the scan to find.
func TestRename_RecordsOnlyMovesItCanPlace(t *testing.T) {
	e := newEnv(t)
	e.listed()
	taken := "/data/movies/Heat (1995)/Heat.1995.1080p.BluRay.mkv" // heat-b is there
	for name, to := range map[string]string{
		"outside the library": "/data/elsewhere/Heat (1995).mkv",
		"not a clean path":    "/data/movies/../tv/Heat (1995).mkv",
		"a path with a row":   taken,
	} {
		e.asker.answers["movies"] = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: heatNew}}
		e.svc.Refresh(context.Background())
		e.asker.moves = []Move{{Path: heatOld, NewPath: to}}
		if _, err := e.svc.Rename(context.Background(), "heat-a", ""); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if p := e.pathOf("files", "id = 'heat-a'"); p != heatOld {
			t.Errorf("%s: heat-a has %q; want its row left for the scan", name, p)
		}
		if p := e.pathOf("owner_records", "owner_file_id = 'o-heat-a'"); p != heatOld {
			t.Errorf("%s: Prism's record has %q; want it untouched", name, p)
		}
	}
}

// Prism does not say which subtitle files it moves. Those beside the
// video and named after it are counted, so the page can warn.
func TestList_CountsSubtitleFilesTheAppDidNotMention(t *testing.T) {
	e := newEnv(t)
	sub := func(id, name string) {
		e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
		        VALUES (?, 'lib-prism', ?, ?, '/data/movies/Heat.1995.720p', ?, '.srt', 'subtitle', 1, 1, ?, ?)`,
			id, "/data/movies/Heat.1995.720p/"+name, name, name, at, at)
	}
	sub("s1", "heat.en.srt")
	sub("s2", "heat.srt")
	sub("s3", "heat2.en.srt") // another video's
	e.exec(`UPDATE files SET dir = '/data/movies/Heat.1995.720p', name = 'heat.mkv' WHERE id = 'heat-a'`)
	e.listed()
	if f := e.list("", 0).Files[0]; f.LeftBehind != 2 {
		t.Errorf("left behind = %d; want 2", f.LeftBehind)
	}
	// When the app lists the subtitles it moves, it is taken at its word.
	e.asker.answers["movies"][0].ExtraFiles = 2
	e.svc.Refresh(context.Background())
	if f := e.list("", 0).Files[0]; f.LeftBehind != 0 {
		t.Errorf("left behind = %d; want 0 when the app moves the subtitles itself", f.LeftBehind)
	}
}

const (
	bothNew   = "/data/movies/Heat (1995)x/Heat (1995).mkv"
	folderNew = "/data/movies/Heat (1995)x/heat.mkv"
	fileNew   = "/data/movies/Heat.1995.720p/Heat (1995).mkv"
)

// listedScoped puts heat-a in the list as a Prism with scopes answers:
// a new name in a new folder.
func (e *env) listedScoped() {
	e.t.Helper()
	e.asker.answers["movies"] = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: bothNew, Scoped: true}}
	e.svc.Refresh(context.Background())
	e.asker.byScope = map[string][]Proposal{
		ScopeBoth:   {{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: bothNew, Scoped: true}},
		ScopeFolder: {{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: folderNew, Scoped: true}},
		ScopeFile:   {{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: fileNew, Scoped: true}},
	}
}

func TestList_OffersTheChoicesAnAppHas(t *testing.T) {
	e := newEnv(t)
	e.listedScoped()
	got := e.list("", 0).Files[0].Choices
	want := []Choice{{ScopeBoth, bothNew}, {ScopeFolder, folderNew}, {ScopeFile, fileNew}}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("choices = %v; want %v", got, want)
	}
	// One way only: it is still said which, and an app without scopes
	// has nothing to choose from.
	for name, c := range map[string]struct {
		p    Proposal
		want string
	}{
		"an app without scopes": {Proposal{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: bothNew}, "[]"},
		"only the name changes": {Proposal{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: fileNew, Scoped: true}, "[{file " + fileNew + "}]"},
		"only the folder":       {Proposal{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: folderNew, Scoped: true}, "[{folder " + folderNew + "}]"},
	} {
		e.asker.answers["movies"] = []Proposal{c.p}
		e.svc.Refresh(context.Background())
		if got := fmt.Sprint(e.list("", 0).Files[0].Choices); got != c.want {
			t.Errorf("%s: choices = %s; want %s", name, got, c.want)
		}
	}
}

// Each choice is checked against the app for that same scope, asked
// for with that scope, and what is left stays in the list.
func TestRename_ByScope(t *testing.T) {
	for _, c := range []struct {
		scope, asked, to string
		folders          []Move
		left             []Proposal
	}{
		{ScopeFile, "m-heat:file", fileNew, nil,
			[]Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: fileNew, NewPath: bothNew, Scoped: true}}},
		{ScopeFolder, "m-heat:folder", folderNew, []Move{{Path: "/data/movies/Heat.1995.720p", NewPath: "/data/movies/Heat (1995)x"}},
			[]Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: folderNew, NewPath: bothNew, Scoped: true}}},
		{ScopeBoth, "m-heat:both", bothNew, []Move{{Path: "/data/movies/Heat.1995.720p", NewPath: "/data/movies/Heat (1995)x"}}, nil},
		{"", "m-heat:both", bothNew, []Move{{Path: "/data/movies/Heat.1995.720p", NewPath: "/data/movies/Heat (1995)x"}}, nil},
	} {
		e := newEnv(t)
		// A subtitle beside the video: it follows a folder, never a file.
		e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
		        VALUES ('sub', 'lib-prism', '/data/movies/Heat.1995.720p/heat.en.srt', 'Heat.1995.720p/heat.en.srt', '/data/movies/Heat.1995.720p', 'heat.en.srt', '.srt', 'subtitle', 1, 1, ?, ?)`, at, at)
		e.exec(`UPDATE files SET rel_path = 'Heat.1995.720p/heat.mkv', dir = '/data/movies/Heat.1995.720p' WHERE id = 'heat-a'`)
		e.listedScoped()
		e.asker.moves = []Move{{Path: heatOld, NewPath: c.to}}
		e.asker.folders = c.folders
		e.asker.afterRename = c.left

		got, err := e.svc.Rename(context.Background(), "heat-a", c.scope)
		if err != nil {
			t.Fatalf("%q: %v", c.scope, err)
		}
		if fmt.Sprint(e.asker.renamed) != "["+c.asked+"]" || len(got.Folders) != len(c.folders) {
			t.Errorf("%q: asked for %v, folders %v; want %s", c.scope, e.asker.renamed, got.Folders, c.asked)
		}
		var rel, dir string
		if err := e.db.QueryRow(`SELECT rel_path, dir FROM files WHERE id = 'heat-a' AND path = ?`, c.to).Scan(&rel, &dir); err != nil {
			t.Fatalf("%q: heat-a is not at %s: %v", c.scope, c.to, err)
		}
		if "/data/movies/"+rel != c.to || dir != c.to[:strings.LastIndex(c.to, "/")] {
			t.Errorf("%q: rel %q, dir %q; want them to follow %s", c.scope, rel, dir, c.to)
		}
		if p := e.pathOf("owner_records", "owner_file_id = 'o-heat-a'"); p != c.to {
			t.Errorf("%q: Prism's record has %q; want %s", c.scope, p, c.to)
		}
		wantSub := "/data/movies/Heat.1995.720p/heat.en.srt"
		if len(c.folders) > 0 {
			wantSub = "/data/movies/Heat (1995)x/heat.en.srt"
		}
		var subRel, subDir string
		if err := e.db.QueryRow(`SELECT rel_path, dir FROM files WHERE id = 'sub'`).Scan(&subRel, &subDir); err != nil {
			t.Fatal(err)
		}
		if "/data/movies/"+subRel != wantSub || subDir != wantSub[:strings.LastIndex(wantSub, "/")] {
			t.Errorf("%q: the subtitle has rel %q, dir %q; want them to follow %s", c.scope, subRel, subDir, wantSub)
		}
		if p := e.pathOf("files", "id = 'sub'"); p != wantSub {
			t.Errorf("%q: the subtitle is at %q; want %s", c.scope, p, wantSub)
		}
		if rep := e.list("", 0); rep.Total != len(c.left) {
			t.Errorf("%q: %d files left in the list; want %d", c.scope, rep.Total, len(c.left))
		}
	}
}

func TestRename_ScopeRefusals(t *testing.T) {
	ctx := context.Background()
	// An app with one way of renaming has no choice to offer.
	e := newEnv(t)
	e.listed()
	if _, err := e.svc.Rename(ctx, "heat-a", ScopeFolder); !strings.Contains(refusal(err), "one way only") {
		t.Errorf("unscoped app: err = %v; want a refusal", err)
	}
	if _, err := e.svc.Rename(ctx, "heat-a", "everything"); !strings.Contains(refusal(err), "unknown choice") {
		t.Errorf("unknown scope: err = %v; want a refusal", err)
	}

	// An app that ignores the scope would rename something else than
	// was chosen, even when the paths happen to agree.
	e = newEnv(t)
	e.listedScoped()
	e.asker.byScope[ScopeFile] = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: fileNew}}
	if _, err := e.svc.Rename(ctx, "heat-a", ScopeFile); !strings.Contains(refusal(err), "has changed") {
		t.Errorf("app ignoring the scope: err = %v; want a refusal", err)
	}
	// It answers for the scope, but with another name than was shown.
	e.listedScoped()
	e.asker.byScope[ScopeFolder] = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: "/data/movies/Heat/heat.mkv", Scoped: true}}
	if _, err := e.svc.Rename(ctx, "heat-a", ScopeFolder); !strings.Contains(refusal(err), "has changed") {
		t.Errorf("another folder than shown: err = %v; want a refusal", err)
	}

	// Only the name differs: asking for the folder has nothing to do.
	e.asker.byScope = nil
	e.asker.answers["movies"] = []Proposal{{FileID: "o-heat-a", TitleID: "m-heat", Path: heatOld, NewPath: fileNew, Scoped: true}}
	e.svc.Refresh(ctx)
	if _, err := e.svc.Rename(ctx, "heat-a", ScopeFolder); !strings.Contains(refusal(err), "nothing to rename") {
		t.Errorf("folder scope with only a name change: err = %v; want a refusal", err)
	}
	if len(e.asker.renamed) != 0 {
		t.Errorf("the app was asked to rename %v; want never", e.asker.renamed)
	}
}
