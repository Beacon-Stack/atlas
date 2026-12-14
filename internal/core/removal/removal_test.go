package removal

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
	"time"

	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/testutil"
)

type fakeDiscoverer struct {
	peers []pulse.Peer
	err   error
}

func (f *fakeDiscoverer) MediaManagers(context.Context) ([]pulse.Peer, error) { return f.peers, f.err }

// app stands in for Prism: it records what it was asked and answers as
// told.
type app struct {
	t        *testing.T
	srv      *httptest.Server
	posts    []map[string]any
	keys     []string
	postCode int
	postBody string
	status   string // what GET says of request "r1"
	getCode  int
	// hold, when set, keeps every GET waiting until it is closed.
	hold chan struct{}
}

func newApp(t *testing.T) *app {
	a := &app{t: t, postCode: http.StatusCreated, postBody: `{"id":"r1","status":"pending"}`, status: "pending", getCode: http.StatusOK}
	a.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.keys = append(a.keys, r.Header.Get("X-Api-Key"))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/removal-requests":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("unreadable request: %v", err)
			}
			a.posts = append(a.posts, body)
			w.WriteHeader(a.postCode)
			_, _ = io.WriteString(w, a.postBody)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/removal-requests/r1":
			if a.hold != nil {
				<-a.hold
			}
			w.WriteHeader(a.getCode)
			_, _ = io.WriteString(w, `{"id":"r1","status":"`+a.status+`","last_error":"the file has changed"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusTeapot)
		}
	}))
	t.Cleanup(a.srv.Close)
	return a
}

type env struct {
	t    *testing.T
	db   *sql.DB
	app  *app
	disc *fakeDiscoverer
	svc  *Service
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, db: testutil.DB(t), app: newApp(t), now: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)}
	const at = "2026-01-01T00:00:00Z"
	for _, s := range [][3]string{{"prism", "movies", "/data/movies"}, {"pilot", "tv", "/data/tv"}} {
		e.exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			s[0], "pulse-"+s[0], s[0], s[1], "http://"+s[0], at, at)
		e.exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES (?, ?, 'o', ?, ?, ?, ?)`,
			"lib-"+s[0], s[0], s[0], s[2], at, at)
	}
	add := func(id, lib, path string, missing any) {
		e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at, missing_since)
		        VALUES (?, ?, ?, ?, '/', ?, '.mkv', 'video', 700, 1234, ?, ?, ?)`, id, lib, path, path, path, at, at, missing)
	}
	add("copy", "lib-prism", "/data/movies/Heat.720p/Heat.mkv", nil)
	add("keep", "lib-prism", "/data/movies/Heat (1995)/Heat.mkv", nil)
	add("gone", "lib-prism", "/data/movies/Gone/Gone.mkv", at)
	add("episode", "lib-pilot", "/data/tv/The Wire/S01E02.mkv", nil)
	add("old", "lib-prism", "/data/movies/Old/Old.mkv", nil)
	e.exec(`UPDATE files SET owner_state = 'untracked' WHERE id = 'old'`)

	e.disc = &fakeDiscoverer{peers: []pulse.Peer{{ID: "pulse-prism", URL: e.app.srv.URL + "/", APIKey: "prism-key"}}}
	e.svc = New(e.db, e.disc, nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	e.svc.now = func() time.Time { return e.now }
	return e
}

func (e *env) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) stored() int {
	var n int
	if err := e.db.QueryRow(`SELECT COUNT(*) FROM removal_requests`).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

func refused(err error) string {
	var r *RefusedError
	if errors.As(err, &r) {
		return r.Reason
	}
	return ""
}

func TestMark_AsksTheOwningAppAndRemembers(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	got, err := e.svc.Mark(ctx, "copy", "keep", ReasonDuplicateIdentical)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != StatusPending || got.App != "prism" {
		t.Errorf("request = %+v; want pending, in prism", got)
	}
	if len(e.app.posts) != 1 {
		t.Fatalf("%d requests to the app; want 1", len(e.app.posts))
	}
	want := map[string]any{
		"path": "/data/movies/Heat.720p/Heat.mkv", "size_bytes": 700.0, "modified_at_ns": 1234.0,
		"reason": "duplicate_identical", "keep_path": "/data/movies/Heat (1995)/Heat.mkv", "requested_by": "atlas",
	}
	for k, v := range want {
		if e.app.posts[0][k] != v {
			t.Errorf("sent %s = %v; want %v", k, e.app.posts[0][k], v)
		}
	}
	if e.app.keys[0] != "prism-key" {
		t.Errorf("sent key %q; want the app's own", e.app.keys[0])
	}
	list, err := e.svc.List(ctx)
	if err != nil || len(list) != 1 || list[0].FileID != "copy" || list[0].App != "prism" {
		t.Errorf("list = %+v, %v", list, err)
	}

	// A file alone, no keeper.
	if _, err := e.svc.Mark(ctx, "keep", "", ""); err != nil {
		t.Fatal(err)
	}
	if p := e.app.posts[1]; p["reason"] != "other" || p["keep_path"] != nil {
		t.Errorf("sent %v; want reason other and no keeper", p)
	}
}

func TestMark_RefusesWithoutAskingTheApp(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	for name, tc := range map[string]struct{ file, keep, reason, want string }{
		"a file the last scan did not find": {"gone", "", "", "did not find this file"},
		"a keeper that is the file":         {"copy", "copy", ReasonDuplicateTitle, "the file itself"},
		"a keeper that is unknown":          {"copy", "nope", ReasonDuplicateTitle, "not known"},
		"a keeper that is missing":          {"copy", "gone", ReasonDuplicateTitle, "did not find the copy"},
		"a keeper of another app":           {"copy", "episode", ReasonDuplicateTitle, "library of pilot"},
		"a duplicate without a keeper":      {"copy", "", ReasonDuplicateTitle, "needs the copy"},
		"an unknown reason":                 {"copy", "keep", "because", "unknown reason"},
		"a file its app does not track":     {"old", "", "", "prism does not track this file"},
	} {
		_, err := e.svc.Mark(ctx, tc.file, tc.keep, tc.reason)
		if got := refused(err); !strings.Contains(got, tc.want) {
			t.Errorf("%s: refusal = %q (%v); want it to say %q", name, got, err, tc.want)
		}
	}
	if _, err := e.svc.Mark(ctx, "nope", "", ""); !errors.Is(err, ErrFileNotFound) {
		t.Errorf("unknown file: %v", err)
	}
	if len(e.app.posts) != 0 || e.stored() != 0 {
		t.Errorf("%d requests sent, %d stored; want none", len(e.app.posts), e.stored())
	}
}

// Nothing is remembered as marked unless the app said it took the file.
func TestMark_AppThatDoesNotTakeItRecordsNothing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var unreachable *UnreachableError

	e.app.postCode, e.app.postBody = http.StatusUnprocessableEntity, `{"title":"Unprocessable Entity","status":422,"detail":"the file has changed since it was marked"}`
	_, err := e.svc.Mark(ctx, "copy", "", "")
	if got := refused(err); got != "prism refused: the file has changed since it was marked" {
		t.Errorf("422: %q (%v)", got, err)
	}

	// The reason may come in the list of errors instead of the detail.
	e.app.postBody = `{"title":"Unprocessable Entity","status":422,"errors":[{"message":"Prism does not track this file"}]}`
	_, err = e.svc.Mark(ctx, "copy", "", "")
	if got := refused(err); got != "prism refused: Prism does not track this file" {
		t.Errorf("422 with errors: %q (%v)", got, err)
	}

	e.app.postCode, e.app.postBody = http.StatusConflict, `{"title":"Conflict","status":409,"detail":"this file is being moved right now; wait for it to finish"}`
	_, err = e.svc.Mark(ctx, "copy", "", "")
	if got := refused(err); got != "prism refused: this file is being moved right now; wait for it to finish" {
		t.Errorf("409: %q (%v)", got, err)
	}

	e.app.postCode, e.app.postBody = http.StatusNotFound, `{"title":"Not Found","status":404}`
	_, err = e.svc.Mark(ctx, "copy", "", "")
	if got := refused(err); !strings.Contains(got, "cannot take removal requests") {
		t.Errorf("404: %q (%v)", got, err)
	}

	e.app.postCode, e.app.postBody = http.StatusInternalServerError, `oops`
	if _, err = e.svc.Mark(ctx, "copy", "", ""); !errors.As(err, &unreachable) {
		t.Errorf("500: %v; want unreachable", err)
	}

	e.app.postCode, e.app.postBody = http.StatusCreated, `{"status":"pending"}`
	if _, err = e.svc.Mark(ctx, "copy", "", ""); !errors.As(err, &unreachable) {
		t.Errorf("answer without an id: %v; want unreachable", err)
	}

	// The episode's app is not registered with Pulse.
	if _, err = e.svc.Mark(ctx, "episode", "", ""); !errors.As(err, &unreachable) {
		t.Errorf("app not in Pulse: %v; want unreachable", err)
	}
	e.disc.err = pulse.ErrNotConnected
	if _, err = e.svc.Mark(ctx, "copy", "", ""); !errors.As(err, &unreachable) {
		t.Errorf("Pulse down: %v; want unreachable", err)
	}
	if e.stored() != 0 {
		t.Errorf("%d requests stored; want none", e.stored())
	}
}

func TestList_FollowsWhatTheAppDecided(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Mark(ctx, "copy", "", ""); err != nil {
		t.Fatal(err)
	}
	status := func() string {
		t.Helper()
		list, err := e.svc.List(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(list) == 0 {
			return ""
		}
		return list[0].Status + "|" + list[0].Detail
	}

	// An app that does not answer leaves the request as it was.
	e.app.getCode = http.StatusInternalServerError
	if got := status(); got != "pending|" {
		t.Errorf("app failing: %q", got)
	}
	e.now = e.now.Add(time.Minute)
	e.disc.err = pulse.ErrNotConnected
	if got := status(); got != "pending|" {
		t.Errorf("Pulse down: %q", got)
	}
	e.disc.err = nil

	// Still waiting, with the reason the app left it alone.
	e.now = e.now.Add(time.Minute)
	e.app.getCode = http.StatusOK
	if got := status(); got != "pending|the file has changed" {
		t.Errorf("refused in the app: %q", got)
	}

	// Asked again too soon: the app is not bothered.
	before := len(e.app.keys)
	e.app.status = "removed"
	if got := status(); got != "pending|the file has changed" || len(e.app.keys) != before {
		t.Errorf("within the wait: %q, %d new requests", got, len(e.app.keys)-before)
	}

	// Approved: the app is moving the file, and is asked again until it
	// has. A status Atlas does not know changes nothing.
	e.now = e.now.Add(time.Minute)
	e.app.status = "checking"
	if got := status(); got != "checking|the file has changed" {
		t.Errorf("approved in the app: %q", got)
	}
	e.now = e.now.Add(time.Minute)
	e.app.status = "something-new"
	if got := status(); got != "checking|the file has changed" {
		t.Errorf("unknown status: %q", got)
	}
	e.app.status = "removed"

	e.now = e.now.Add(time.Minute)
	if got := status(); got != "removed|the file has changed" {
		t.Errorf("removed in the app: %q", got)
	}
	// A decided request is not asked about again.
	e.now = e.now.Add(time.Minute)
	before = len(e.app.keys)
	if status(); len(e.app.keys) != before {
		t.Error("the app was asked about a request it already decided")
	}
}

func TestList_RequestTheAppForgotIsDropped(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Mark(ctx, "copy", "", ""); err != nil {
		t.Fatal(err)
	}
	e.app.getCode = http.StatusNotFound
	list, err := e.svc.List(ctx)
	if err != nil || len(list) != 0 {
		t.Errorf("list = %+v, %v; want empty", list, err)
	}
}

// An app that hangs holds up only the one caller that asked it: the
// list stays readable meanwhile.
func TestList_AppThatHangsDoesNotBlockOtherReaders(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if _, err := e.svc.Mark(ctx, "copy", "", ""); err != nil {
		t.Fatal(err)
	}
	e.app.hold = make(chan struct{})
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = e.svc.List(ctx)
	}()
	// Wait until the first caller is at the app.
	deadline := time.Now().Add(5 * time.Second)
	for {
		e.svc.mu.Lock()
		busy := e.svc.refreshing
		e.svc.mu.Unlock()
		if busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the first caller never asked the app")
		}
		time.Sleep(time.Millisecond)
	}

	second := make(chan int, 1)
	go func() {
		list, _ := e.svc.List(ctx)
		second <- len(list)
	}()
	select {
	case n := <-second:
		if n != 1 {
			t.Errorf("second reader got %d requests; want 1", n)
		}
	case <-time.After(5 * time.Second):
		t.Error("a second reader waited for the app that hangs")
	}
	close(e.app.hold)
	<-first
}

// Other names of the same file inside the app's libraries are sent with
// it; a name in another app's library, a missing one, or another file
// that happens to share the size is not.
func TestMark_SendsTheFilesOtherNames(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.exec(`UPDATE files SET inode = 7, nlink = 4 WHERE id IN ('copy', 'keep', 'gone', 'episode')`)
	e.exec(`UPDATE files SET inode = 8, nlink = 2 WHERE id = 'old'`)
	if _, err := e.svc.Mark(ctx, "copy", "", ""); err != nil {
		t.Fatal(err)
	}
	got, _ := e.app.posts[0]["also_paths"].([]any)
	if len(got) != 1 || got[0] != "/data/movies/Heat (1995)/Heat.mkv" {
		t.Errorf("also_paths = %v; want only the other name in prism's library", e.app.posts[0]["also_paths"])
	}

	// A file with one name sends none.
	e.exec(`UPDATE files SET inode = 9, nlink = 1 WHERE id = 'copy'`)
	if _, err := e.svc.Mark(ctx, "copy", "", ""); err != nil {
		t.Fatal(err)
	}
	if _, sent := e.app.posts[1]["also_paths"]; sent {
		t.Errorf("also_paths sent for a file with one name: %v", e.app.posts[1]["also_paths"])
	}
}

// The apps take at most eight other names with a request. A file with
// more is refused here: sending some would leave the file on disk.
func TestMark_TooManyOtherNamesIsRefusedWithoutAsking(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	const at = "2026-01-01T00:00:00Z"
	link := func(n int) {
		path := fmt.Sprintf("/data/movies/Links/%02d.mkv", n)
		e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, inode, nlink, first_seen_at, last_seen_at)
		        VALUES (?, 'lib-prism', ?, ?, '/', ?, '.mkv', 'video', 700, 1234, 7, 10, ?, ?)`, path, path, path, path, at, at)
	}
	e.exec(`UPDATE files SET inode = 7, nlink = 10 WHERE id = 'copy'`)
	for n := range maxOtherNames {
		link(n)
	}
	if _, err := e.svc.Mark(ctx, "copy", "", ""); err != nil {
		t.Fatalf("%d other names: %v; want it taken", maxOtherNames, err)
	}
	if got, _ := e.app.posts[0]["also_paths"].([]any); len(got) != maxOtherNames {
		t.Errorf("also_paths holds %d names; want all %d", len(got), maxOtherNames)
	}

	link(maxOtherNames)
	_, err := e.svc.Mark(ctx, "copy", "", "")
	if got := refused(err); !strings.Contains(got, "9 other names") {
		t.Errorf("%d other names: %q (%v); want a refusal that says how many", maxOtherNames+1, got, err)
	}
	if len(e.app.posts) != 1 {
		t.Errorf("the app was asked %d times; want only the first", len(e.app.posts))
	}
}

// An app that fails has not taken the file, whatever its answer holds.
func TestMark_FailureWithAReadableAnswerRecordsNothing(t *testing.T) {
	e := newEnv(t)
	e.app.postCode, e.app.postBody = http.StatusInternalServerError, `{"id":"r1","status":"pending"}`
	var unreachable *UnreachableError
	if _, err := e.svc.Mark(context.Background(), "copy", "", ""); !errors.As(err, &unreachable) {
		t.Errorf("500 with a request in its body: %v; want unreachable", err)
	}
	if n := e.stored(); n != 0 {
		t.Errorf("%d requests recorded; want none", n)
	}
}
