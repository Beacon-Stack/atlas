package sources

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/testutil"
)

type dbLibrary = dbgen.Library

type fakeDiscoverer struct {
	peers []pulse.Peer
	err   error
}

func (f *fakeDiscoverer) MediaManagers(context.Context) ([]pulse.Peer, error) {
	return f.peers, f.err
}

// fakeOwners answers per base URL.
type fakeOwners struct {
	libs map[string][]OwnerLibrary
	errs map[string]error
}

func (f *fakeOwners) Libraries(_ context.Context, baseURL, _ string) ([]OwnerLibrary, error) {
	if err := f.errs[baseURL]; err != nil {
		return nil, err
	}
	return f.libs[baseURL], nil
}

func newService(t *testing.T, d Discoverer, o LibraryLister, root string) *Service {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(testutil.DB(t), d, o, Checker{Roots: []string{root}, Exclude: []string{filepath.Join(root, "torrents")}, Timeout: 5 * time.Second}, logger)
}

func mkdirWithFile(t *testing.T, dir string) {
	t.Helper()
	testutil.WriteFile(t, filepath.Join(dir, "a.mkv"), "x")
}

func TestChecker(t *testing.T) {
	root := testutil.MediaRoot(t)
	mkdirWithFile(t, filepath.Join(root, "tv"))
	mkdirWithFile(t, filepath.Join(root, "torrents", "tv"))
	if err := os.Mkdir(filepath.Join(root, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	outside := t.TempDir()
	mkdirWithFile(t, outside)
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "torrents", "tv"), filepath.Join(root, "sneaky")); err != nil {
		t.Fatal(err)
	}
	c := Checker{Roots: []string{root}, Exclude: []string{filepath.Join(root, "torrents")}, Timeout: 5 * time.Second}

	cases := []struct {
		name, path, want string
	}{
		{"a library with files", filepath.Join(root, "tv"), StateOK},
		{"a folder that is not there", filepath.Join(root, "missing"), StateUnreachable},
		// An unmounted share looks empty; it must not read as ok.
		{"an empty folder", filepath.Join(root, "empty"), StateEmpty},
		{"the download folder", filepath.Join(root, "torrents", "tv"), StateExcluded},
		{"a folder outside the roots", outside, StateUnreachable},
		{"a symlink out of the roots", filepath.Join(root, "escape"), StateUnreachable},
		{"a symlink into the download folder", filepath.Join(root, "sneaky"), StateExcluded},
		{"a file", filepath.Join(root, "tv", "a.mkv"), StateUnreachable},
		{"a relative path", "tv", StateUnreachable},
	}
	for _, tc := range cases {
		got := c.Check(tc.path)
		if got.State != tc.want {
			t.Errorf("%s: state = %q (%s); want %q", tc.name, got.State, got.Detail, tc.want)
		}
		if got.State != StateOK && got.Detail == "" {
			t.Errorf("%s: no explanation given", tc.name)
		}
	}
}

func TestSync_StoresSourcesAndLibraries(t *testing.T) {
	root := testutil.MediaRoot(t)
	mkdirWithFile(t, filepath.Join(root, "tv"))
	d := &fakeDiscoverer{peers: []pulse.Peer{
		{ID: "p-pilot", Name: "pilot", Kind: "tv", URL: "http://pilot", APIKey: "k", Status: "online"},
		{ID: "p-prism", Name: "prism", Kind: "movies", URL: "http://prism", APIKey: "k", Status: "online"},
	}}
	o := &fakeOwners{libs: map[string][]OwnerLibrary{
		"http://pilot": {{ID: "l1", Name: "TV Shows", RootPath: filepath.Join(root, "tv"), FolderFormat: "{Series Title}"}},
		"http://prism": {{ID: "l2", Name: "Movies", RootPath: filepath.Join(root, "movies")}},
	}}
	s := newService(t, d, o, root)
	ctx := context.Background()

	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	// A second sync must update in place, not add rows.
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}

	srcs, _ := s.Sources(ctx)
	if len(srcs) != 2 {
		t.Fatalf("sources = %d; want 2", len(srcs))
	}
	for _, src := range srcs {
		if src.LastSyncedAt == nil {
			t.Errorf("%s has no last sync time", src.Name)
		}
	}
	libs, _ := s.Libraries(ctx)
	if len(libs) != 2 {
		t.Fatalf("libraries = %d; want 2", len(libs))
	}
	states := map[string]string{}
	for _, l := range libs {
		states[l.Name] = l.State
	}
	if states["TV Shows"] != StateOK || states["Movies"] != StateUnreachable {
		t.Errorf("states = %v; want TV Shows ok, Movies unreachable", states)
	}
}

// The files of a library will hang off its row. An app that is down for
// a moment must not cost Atlas what it knows about that app's library.
func TestSync_SourceThatDoesNotAnswerKeepsItsLibraries(t *testing.T) {
	root := testutil.MediaRoot(t)
	mkdirWithFile(t, filepath.Join(root, "tv"))
	d := &fakeDiscoverer{peers: []pulse.Peer{{ID: "p-pilot", Name: "pilot", Kind: "tv", URL: "http://pilot", APIKey: "k", Status: "online"}}}
	o := &fakeOwners{
		libs: map[string][]OwnerLibrary{"http://pilot": {{ID: "l1", Name: "TV Shows", RootPath: filepath.Join(root, "tv")}}},
		errs: map[string]error{},
	}
	s := newService(t, d, o, root)
	ctx := context.Background()
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	before, _ := s.Libraries(ctx)

	o.errs["http://pilot"] = errors.New("connection refused")
	res, err := s.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	after, _ := s.Libraries(ctx)
	if len(after) != 1 || after[0].ID != before[0].ID {
		t.Fatalf("libraries after a failed read = %+v; want the one from before", after)
	}
	if after[0].OwnerMissingSince != nil {
		t.Error("an app that did not answer has not disowned its library")
	}
	srcs, _ := s.Sources(ctx)
	if res.SourceErrors[srcs[0].ID] == "" {
		t.Error("the failed read was not reported")
	}

	// Gone from Pulse altogether: still kept, and marked.
	d.peers = nil
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	srcs, _ = s.Sources(ctx)
	after, _ = s.Libraries(ctx)
	if len(srcs) != 1 || srcs[0].Status != StatusUnregistered || len(after) != 1 {
		t.Fatalf("after leaving Pulse: sources = %+v, libraries = %d; want it kept and marked unregistered", srcs, len(after))
	}
	if after[0].OwnerMissingSince == nil {
		t.Error("the library of an app that left Pulse must be marked ownerless")
	}

	// Pulse itself failing changes nothing.
	d.err = errors.New("pulse down")
	if _, err := s.Sync(ctx); err == nil {
		t.Fatal("expected an error when Pulse cannot be asked")
	}
	if got := s.Last().Error; got == "" {
		t.Error("the failure to reach Pulse was not recorded")
	}
	after, _ = s.Libraries(ctx)
	if len(after) != 1 {
		t.Fatalf("libraries after Pulse failed = %d; want 1", len(after))
	}
}

// A library can lose its owner for reasons that have nothing to do with
// the files (the app was reinstalled, the library re-created). What Atlas
// recorded about it is the person's to keep or drop, so a sync only marks.
func TestSync_LibraryWithoutAnOwnerIsMarkedNotRemoved(t *testing.T) {
	root := testutil.MediaRoot(t)
	mkdirWithFile(t, filepath.Join(root, "kids"))
	d := &fakeDiscoverer{peers: []pulse.Peer{{ID: "p", Name: "prism", Kind: "movies", URL: "http://prism", APIKey: "k"}}}
	o := &fakeOwners{libs: map[string][]OwnerLibrary{"http://prism": {
		{ID: "l1", Name: "Movies", RootPath: filepath.Join(root, "movies")},
		{ID: "l2", Name: "Kids", RootPath: filepath.Join(root, "kids")},
	}}}
	s := newService(t, d, o, root)
	ctx := context.Background()
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	find := func(name string) dbLibrary {
		t.Helper()
		libs, err := s.Libraries(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range libs {
			if l.Name == name {
				return l
			}
		}
		t.Fatalf("library %q is gone", name)
		return dbLibrary{}
	}

	// A library with an owner can be neither kept nor removed here.
	if err := s.Keep(ctx, find("Kids").ID); !errors.Is(err, ErrLibraryHasOwner) {
		t.Fatalf("Keep with an owner = %v; want ErrLibraryHasOwner", err)
	}
	if err := s.Remove(ctx, find("Kids").ID); !errors.Is(err, ErrLibraryHasOwner) {
		t.Fatalf("Remove with an owner = %v; want ErrLibraryHasOwner", err)
	}

	all := o.libs["http://prism"]
	o.libs["http://prism"] = all[:1]
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	kids := find("Kids")
	if kids.OwnerMissingSince == nil || kids.KeepWithoutOwner != 0 {
		t.Fatalf("Kids = %+v; want it marked ownerless and undecided", kids)
	}
	// Its folder is still looked at, so the page can say whether it exists.
	if kids.State != StateOK {
		t.Errorf("Kids state = %q; want ok (the folder is there)", kids.State)
	}
	if find("Movies").OwnerMissingSince != nil {
		t.Error("Movies still has an owner and must not be marked")
	}
	since := *kids.OwnerMissingSince

	// Keeping it survives later syncs, and the date it lost its owner stays.
	if err := s.Keep(ctx, kids.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	kids = find("Kids")
	if kids.KeepWithoutOwner != 1 || *kids.OwnerMissingSince != since {
		t.Fatalf("Kids after keep and sync = %+v; want kept, since %s", kids, since)
	}

	// The owner lists it again: it is an ordinary library once more.
	o.libs["http://prism"] = all
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	kids = find("Kids")
	if kids.OwnerMissingSince != nil || kids.KeepWithoutOwner != 0 {
		t.Fatalf("Kids after its owner listed it again = %+v; want no mark", kids)
	}

	// Ownerless again, and this time removed.
	o.libs["http://prism"] = all[:1]
	if _, err := s.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(ctx, find("Kids").ID); err != nil {
		t.Fatal(err)
	}
	libs, _ := s.Libraries(ctx)
	if len(libs) != 1 || libs[0].Name != "Movies" {
		t.Fatalf("libraries after Remove = %+v; want only Movies", libs)
	}
	if err := s.Remove(ctx, "nope"); !errors.Is(err, ErrLibraryNotFound) {
		t.Fatalf("Remove of an unknown id = %v; want ErrLibraryNotFound", err)
	}
}

// The request Pilot and Prism receive is a contract: the route, and the
// key in X-Api-Key.
func TestOwnerClient_Libraries(t *testing.T) {
	var gotPath, gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotKey = r.URL.Path, r.Header.Get("X-Api-Key")
		if gotKey != "right" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		// A real Pilot answer.
		_, _ = w.Write([]byte(`[{"id":"7102bce1","name":"TV Shows","root_path":"/data/tv","default_quality_profile_id":"f7","folder_format":"{Series Title}","min_free_space_gb":1,"tags":[],"created_at":"2026-04-21T02:19:13Z","updated_at":"2026-11-19T18:07:14Z"}]`))
	}))
	defer srv.Close()
	c := NewOwnerClient(srv.Client())

	libs, err := c.Libraries(context.Background(), srv.URL+"/", "right")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/api/v1/libraries" {
		t.Errorf("path = %q; want /api/v1/libraries", gotPath)
	}
	want := OwnerLibrary{ID: "7102bce1", Name: "TV Shows", RootPath: "/data/tv", FolderFormat: "{Series Title}"}
	if len(libs) != 1 || libs[0] != want {
		t.Errorf("libraries = %+v; want %+v", libs, want)
	}
	if _, err := c.Libraries(context.Background(), srv.URL, "wrong"); err == nil {
		t.Error("a refused key must be an error")
	}
}

// The exclude list may name a folder through a symlink. A library at the
// folder's real path is excluded all the same.
func TestChecker_ExcludeWrittenThroughASymlink(t *testing.T) {
	root := testutil.MediaRoot(t)
	mkdirWithFile(t, filepath.Join(root, "shares", "nas", "torrents", "tv"))
	if err := os.Symlink(filepath.Join(root, "shares", "nas"), filepath.Join(root, "nas")); err != nil {
		t.Fatal(err)
	}
	c := Checker{Roots: []string{root}, Exclude: []string{filepath.Join(root, "nas", "torrents")}, Timeout: 5 * time.Second}
	for _, path := range []string{
		filepath.Join(root, "nas", "torrents", "tv"),
		filepath.Join(root, "shares", "nas", "torrents", "tv"),
	} {
		if got := c.Check(path); got.State != StateExcluded {
			t.Errorf("%s: state = %q (%s); want %q", path, got.State, got.Detail, StateExcluded)
		}
	}
}

// countingPulse is a Pulse that is down, and counts how often it was asked.
type countingPulse struct{ asked atomic.Int32 }

func (c *countingPulse) MediaManagers(context.Context) ([]pulse.Peer, error) {
	c.asked.Add(1)
	return nil, errors.New("pulse is down")
}

// The scanner waits for FirstSync. It must be told to go on even when
// the first sync fails, or a Pulse that is down at startup would keep
// the libraries Atlas already knows from being scanned.
func TestRun_FirstSyncIsSignalledEvenWhenItFails(t *testing.T) {
	d := &countingPulse{}
	s := newService(t, d, &fakeOwners{}, testutil.MediaRoot(t))
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan struct{})
	stopped := make(chan struct{})
	go func() {
		s.Run(ctx, ready, time.Hour)
		close(stopped)
	}()

	select {
	case <-s.FirstSync():
		t.Fatal("FirstSync signalled before Pulse registration finished")
	case <-time.After(50 * time.Millisecond):
	}
	close(ready)
	select {
	case <-s.FirstSync():
	case <-time.After(10 * time.Second):
		t.Fatal("FirstSync was not signalled after a failed sync")
	}
	if s.Last().Error == "" {
		t.Error("the failed sync left no error to show")
	}

	s.Wake()
	for deadline := time.Now().Add(10 * time.Second); d.asked.Load() < 2; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("Wake did not start another sync")
		}
	}
	cancel()
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatal("Run did not stop when its context ended")
	}
}
