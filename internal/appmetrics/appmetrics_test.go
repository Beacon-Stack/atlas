package appmetrics_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/beacon-stack/pulse/pkg/metrics"

	"github.com/beacon-stack/atlas/internal/api"
	"github.com/beacon-stack/atlas/internal/api/middleware"
	"github.com/beacon-stack/atlas/internal/api/ws"
	"github.com/beacon-stack/atlas/internal/appmetrics"
	"github.com/beacon-stack/atlas/internal/config"
	"github.com/beacon-stack/atlas/internal/core/cleanup"
	"github.com/beacon-stack/atlas/internal/core/mediaprobe"
	"github.com/beacon-stack/atlas/internal/core/naming"
	"github.com/beacon-stack/atlas/internal/core/ownership"
	"github.com/beacon-stack/atlas/internal/core/removal"
	"github.com/beacon-stack/atlas/internal/core/scan"
	"github.com/beacon-stack/atlas/internal/core/sources"
	"github.com/beacon-stack/atlas/internal/pulse"
	"github.com/beacon-stack/atlas/internal/testutil"
)

const (
	apiKey   = "test-api-key-12345"
	prismKey = "prism-secret-key-67890"
)

// fakePulse knows a fixed set of apps.
type fakePulse []pulse.Peer

func (p fakePulse) MediaManagers(context.Context) ([]pulse.Peer, error) { return p, nil }

// fakeProber reads every video but the ones named Broken.
type fakeProber struct{}

func (fakeProber) Available() bool { return true }

func (fakeProber) Probe(_ context.Context, path string) (mediaprobe.Result, []byte, error) {
	if strings.Contains(path, "Broken") {
		return mediaprobe.Result{}, nil, errors.New("invalid data")
	}
	return mediaprobe.Result{Container: "mkv", Streams: []mediaprobe.Stream{
		{Index: 0, Kind: mediaprobe.KindVideo, Codec: "hevc", Width: 3840, Height: 2160},
		{Index: 1, Kind: mediaprobe.KindAudio, Codec: "truehd", Channels: 8, Atmos: true, Default: true},
	}}, nil, nil
}

// prism is a Prism with one library and three movies on record, one of
// which has no file. It would rename two of them, and changes the files
// on disk when asked to rename or clean up.
func prism(t *testing.T, lib string) *httptest.Server {
	t.Helper()
	heat, twin := filepath.Join(lib, "Heat (1995)"), filepath.Join(lib, "Twin (2001)")
	heatNow, heatNew := filepath.Join(heat, "Heat.mkv"), filepath.Join(heat, "Heat (1995).mkv")
	mux := http.NewServeMux()
	say := func(pattern string, body func(r *http.Request) string) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Api-Key") != prismKey {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = io.WriteString(w, body(r))
		})
	}
	fixed := func(body string) func(*http.Request) string { return func(*http.Request) string { return body } }
	say("GET /api/v1/libraries", fixed(fmt.Sprintf(`[{"id":"o1","name":"Movies","root_path":%q}]`, lib)))
	say("GET /api/v1/movies", fixed(`{"total":3,"movies":[{"id":"heat","title":"Heat","year":1995},{"id":"twin","title":"Twin","year":2001},{"id":"gone","title":"Gone","year":1999}]}`))
	say("GET /api/v1/movies/heat/files", func(*http.Request) string {
		return fmt.Sprintf(`[{"id":"f1","path":%q,"size_bytes":10}]`, heatNow)
	})
	say("GET /api/v1/movies/twin/files", fixed(fmt.Sprintf(`[{"id":"f2","path":%q,"size_bytes":20}]`, filepath.Join(twin, "Twin.mkv"))))
	say("GET /api/v1/movies/gone/files", fixed(fmt.Sprintf(`[{"id":"f3","path":%q,"size_bytes":1}]`, filepath.Join(lib, "Gone (1999)", "Gone.mkv"))))
	say("POST /api/v1/movies/{id}/rename", func(r *http.Request) string {
		dry := r.URL.Query().Get("dry_run") == "true"
		file := map[string][3]string{
			"heat": {"f1", heatNow, heatNew},
			"twin": {"f2", filepath.Join(twin, "Twin.mkv"), filepath.Join(twin, "Twin (2001).mkv")},
		}[r.PathValue("id")]
		list := ""
		if file[1] != file[2] {
			list = fmt.Sprintf(`{"file_id":%q,"old_path":%q,"new_path":%q}`, file[0], file[1], file[2])
		}
		if !dry {
			if err := os.Rename(file[1], file[2]); err != nil {
				t.Error(err)
			}
			heatNow = heatNew
		}
		return fmt.Sprintf(`{"dry_run":%t,"renamed":[%s]}`, dry, list)
	})
	say("POST /api/v1/movies/{id}/cleanup", func(*http.Request) string {
		readme := filepath.Join(heat, "readme.txt")
		if err := os.Remove(readme); err != nil {
			t.Error(err)
		}
		return fmt.Sprintf(`{"removed":[%q],"failed":[]}`, readme)
	})
	mux.HandleFunc("POST /api/v1/removal-requests", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "Heat") {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"detail":"no"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"r1","status":"pending"}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// atlas is Atlas over a small library, wired the way main does it, after
// it has read the library once.
type atlas struct {
	url     string
	db      *sql.DB
	lib     string
	scanner *scan.Scanner
	names   *naming.Service
	marks   *removal.Service
	clutter *cleanup.Service
}

func newAtlas(t *testing.T, auth middleware.AuthSettings) *atlas {
	t.Helper()
	root := testutil.MediaRoot(t)
	lib := filepath.Join(root, "movies")
	heat := testutil.WriteFile(t, filepath.Join(lib, "Heat (1995)", "Heat.mkv"), "0123456789")
	testutil.WriteFile(t, filepath.Join(lib, "Heat (1995)", "Heat.srt"), "sub")
	testutil.WriteFile(t, filepath.Join(lib, "Heat (1995)", "readme.txt"), "clutter")
	// A second name for Heat, and a real copy of Twin.
	if err := os.Mkdir(filepath.Join(lib, "Heat again (1995)"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(heat, filepath.Join(lib, "Heat again (1995)", "Heat again.mkv")); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(lib, "Twin (2001)", "Twin.mkv"), "twin-twin-twin-twin-")
	testutil.WriteFile(t, filepath.Join(lib, "Other name (2002)", "Other name.mkv"), "twin-twin-twin-twin-")
	testutil.WriteFile(t, filepath.Join(lib, "Broken (2000)", "Broken.mkv"), "xxxxx")

	broken := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) }))
	t.Cleanup(broken.Close)
	disc := fakePulse{
		{ID: "p1", Name: "prism", Kind: "movies", URL: prism(t, lib).URL + "/", APIKey: prismKey, Status: "online"},
		{ID: "p2", Name: "pilot", Kind: "tv", URL: broken.URL, APIKey: "pilot-secret-key", Status: "online"},
	}

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	m := metrics.New(metrics.Options{App: "atlas", Version: "test", BuildTime: "now"})
	logger = m.WrapLogger(logger)
	reg := m.Registerer()
	db := testutil.DB(t)
	calls := appmetrics.NewCalls(reg, disc)
	checker := sources.Checker{Roots: []string{root}, Timeout: 5 * time.Second}

	libs := sources.NewOwnerClient(nil)
	libs.SetTransport(calls.Transport(appmetrics.PurposeLibraries))
	sync := sources.New(db, calls, libs, checker, logger)
	files := ownership.NewClient(nil)
	files.SetTransport(calls.Transport(appmetrics.PurposeFiles))
	owners := ownership.New(db, calls, files, logger)
	ask := naming.NewClient(nil)
	ask.SetTransport(calls.Transport(appmetrics.PurposeNames))
	names := naming.New(db, calls, ask, logger)
	names.Instrument(reg)
	tidy := cleanup.NewClient(nil)
	tidy.SetTransport(calls.Transport(appmetrics.PurposeCleanup))
	clutter := cleanup.New(db, calls, tidy, logger)
	clutter.Instrument(reg)
	marks := removal.New(db, calls, nil, logger)
	marks.SetTransport(calls.Transport(appmetrics.PurposeRemoval))
	marks.Instrument(reg)
	scanner := scan.New(db, checker, 5*time.Second, logger)
	scanner.Instrument(reg)
	scanner.SetProber(fakeProber{}, 2)
	scanner.SetAfterWalk(func(ctx context.Context) {
		owners.Sync(ctx)
		names.Refresh(ctx)
	})
	hub := ws.NewHub(logger)
	m.DB(db, "main")
	appmetrics.Register(m, appmetrics.Deps{
		DB: db, Scanner: scanner, ScanInterval: 24 * time.Hour, FFprobe: true, LastSync: sync.Last,
		PulseStatus: func() pulse.Status {
			return pulse.Status{State: pulse.StateConnected, URL: "http://pulse.internal:9696"}
		},
		WSClients: hub.Clients,
	})

	if _, err := sync.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	scanner.ScanAll(context.Background())

	srv := httptest.NewServer(api.NewRouter(api.RouterConfig{
		Auth: config.Secret(apiKey), AuthSettings: auth, Logger: logger, StartTime: time.Now(), WSHub: hub, Metrics: m,
	}))
	t.Cleanup(srv.Close)
	return &atlas{url: srv.URL, db: db, lib: lib, scanner: scanner, names: names, marks: marks, clutter: clutter}
}

// id returns the id of the file whose path ends in this name.
func (a *atlas) id(t *testing.T, name string) string {
	t.Helper()
	var id string
	if err := a.db.QueryRow(`SELECT id FROM files WHERE name = ?`, name).Scan(&id); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return id
}

// result is an answer without its body, which do has read and closed.
type result struct {
	StatusCode int
	Cookies    []*http.Cookie
}

func do(t *testing.T, method, url, body string, hdr ...string) (result, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i] == "Host" {
			req.Host = hdr[i+1]
		}
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return result{resp.StatusCode, resp.Cookies()}, string(b)
}

func has(t *testing.T, body string, lines ...string) {
	t.Helper()
	have := map[string]bool{}
	for _, line := range strings.Split(body, "\n") {
		have[line] = true
	}
	for _, want := range lines {
		if !have[want] {
			name, _, _ := strings.Cut(want, "{")
			var near []string
			for line := range have {
				if strings.HasPrefix(line, name) {
					near = append(near, "  "+line)
				}
			}
			t.Errorf("the scrape has no line\n  %s\nlines about it:\n%s", want, strings.Join(near, "\n"))
		}
	}
}

// recent checks a figure that is a moment in the last minute.
func recent(t *testing.T, body, series string) {
	t.Helper()
	for _, line := range strings.Split(body, "\n") {
		if v, ok := strings.CutPrefix(line, series+" "); ok {
			at, err := strconv.ParseFloat(v, 64)
			if age := time.Since(time.Unix(int64(at), 0)); err != nil || age < 0 || age > time.Minute {
				t.Errorf("%s = %s, which is not a moment ago", series, v)
			}
			return
		}
	}
	t.Errorf("the scrape has no %s", series)
}

func TestMetrics_AtlasFigures(t *testing.T) {
	a := newAtlas(t, middleware.AuthSettings{})
	ctx := context.Background()

	// One of each request to an app: a mark it takes and one it refuses,
	// a clean-up and a rename.
	if _, err := a.marks.Mark(ctx, a.id(t, "Twin.mkv"), "", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := a.marks.Mark(ctx, a.id(t, "Heat.mkv"), "", ""); err == nil {
		t.Fatal("the refused mark was taken")
	}
	if _, err := a.clutter.Remove(ctx, a.id(t, "Heat.mkv"), []string{a.id(t, "readme.txt")}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.names.Rename(ctx, a.id(t, "Heat.mkv"), ""); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(a.lib, "Twin (2001)", "notes.txt"), "abc") // clutter for the findings
	a.scanner.ScanAll(ctx)
	do(t, http.MethodGet, a.url+"/health", "")

	resp, body := do(t, http.MethodGet, a.url+"/metrics", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("/metrics = %d %s", resp.StatusCode, body)
	}
	var lib, prismID, pilotID string
	if err := a.db.QueryRow(`SELECT id, source_id FROM libraries`).Scan(&lib, &prismID); err != nil {
		t.Fatal(err)
	}
	if err := a.db.QueryRow(`SELECT id FROM sources WHERE name = 'pilot'`).Scan(&pilotID); err != nil {
		t.Fatal(err)
	}
	expect := []string{
		// The library and its scans.
		`atlas_library_info{app="atlas",kind="movies",LIB,PRISM} 1`,
		`atlas_library_state{app="atlas",LIB,state="ok"} 1`,
		`atlas_library_state{app="atlas",LIB,state="unreachable"} 0`,
		`atlas_library_owner_missing{app="atlas",LIB} 0`,
		`atlas_library_unreadable_folders{app="atlas",LIB} 0`,
		`atlas_library_scan_success{app="atlas",LIB} 1`,
		`atlas_library_scan_files_seen{app="atlas",LIB} 7`,
		`atlas_library_scan_running{app="atlas",LIB,stage="files"} 0`,
		`atlas_library_scans_total{app="atlas",LID,outcome="ok"} 2`,
		`atlas_library_scans_total{app="atlas",LID,outcome="failed"} 0`,
		`atlas_library_scans_total{app="atlas",LID,outcome="held_back"} 0`,
		`atlas_scan_changes_total{app="atlas",change="added",LID} 8`,
		`atlas_scan_changes_total{app="atlas",change="missing",LID} 0`,
		`atlas_videos_probed_total{app="atlas",LID,outcome="ok"} 4`,
		`atlas_videos_probed_total{app="atlas",LID,outcome="failed"} 1`,
		`atlas_videos_fingerprinted_total{app="atlas",LID} 5`,
		`atlas_scan_stage_errors_total{app="atlas",LID,stage="details"} 0`,
		`atlas_probe_duration_seconds_count{app="atlas"} 5`,
		`atlas_scan_pass_duration_seconds_count{app="atlas"} 2`,
		`atlas_scan_running{app="atlas"} 0`,
		`atlas_scan_interval_seconds{app="atlas"} 86400`,
		`atlas_ffprobe_available{app="atlas"} 1`,
		// What is in it. Heat has two names: 10 bytes on disk, 20 by name.
		`atlas_library_files{app="atlas",class="video",LIB} 5`,
		`atlas_library_bytes{app="atlas",class="video",LIB} 65`,
		`atlas_library_files{app="atlas",class="subtitle",LIB} 1`,
		`atlas_library_bytes{app="atlas",class="other",LIB} 3`,
		`atlas_library_files_missing{app="atlas",LIB} 0`,
		`atlas_library_videos{app="atlas",LIB,tracked_by="prism"} 2`,
		`atlas_library_video_bytes{app="atlas",LIB,tracked_by="prism"} 30`,
		`atlas_library_videos{app="atlas",LIB,tracked_by="none"} 3`,
		`atlas_library_video_bytes{app="atlas",LIB,tracked_by="none"} 35`,
		`atlas_library_video_details{app="atlas",LIB,state="read"} 4`,
		`atlas_library_video_details{app="atlas",LIB,state="unreadable"} 1`,
		`atlas_space_library_files{app="atlas",LIB} 4`,
		`atlas_space_library_bytes{app="atlas",LIB} 55`,
		`atlas_space_hard_link_names{app="atlas"} 1`,
		`atlas_space_resolution_bytes{app="atlas",resolution="2160p"} 50`,
		`atlas_space_video_codec_files{app="atlas",video_codec="hevc"} 3`,
		`atlas_space_hdr_files{app="atlas",hdr="sdr"} 3`,
		`atlas_space_container_bytes{app="atlas",container="unknown"} 5`,
		`atlas_space_audio_files{app="atlas",atmos="true",audio_codec="truehd",profile=""} 3`,
		`atlas_findings{app="atlas",type="unreadable"} 1`,
		`atlas_findings{app="atlas",type="record_without_file"} 1`,
		`atlas_findings{app="atlas",type="leftovers"} 1`,
		`atlas_findings{app="atlas",type="missing"} 0`,
		`atlas_findings_unsure_sources{app="atlas"} 0`,
		`atlas_duplicate_groups{app="atlas",type="identical"} 1`,
		`atlas_duplicate_files{app="atlas",type="identical"} 2`,
		`atlas_duplicate_reclaimable_bytes{app="atlas",type="identical"} 20`,
		`atlas_duplicate_groups{app="atlas",type="title"} 0`,
		// The apps. Pilot answers every request with an error.
		`atlas_source_info{app="atlas",kind="movies",PRISM,status="online"} 1`,
		`atlas_source_read_success{app="atlas",list="libraries",PRISM} 1`,
		`atlas_source_read_success{app="atlas",list="files",PRISM} 1`,
		`atlas_source_read_success{app="atlas",list="names",PRISM} 1`,
		`atlas_source_read_success{app="atlas",list="libraries",PILOT} 0`,
		`atlas_source_read_success{app="atlas",list="files",PILOT} 0`,
		`atlas_source_tracked_records{app="atlas",PRISM} 3`,
		`atlas_source_files_held_back{app="atlas",PRISM} 0`,
		`atlas_source_rename_proposals{app="atlas",PRISM} 1`,
		`atlas_source_requests_total{app="atlas",outcome="ok",purpose="libraries",source="prism"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="error",purpose="libraries",source="pilot"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="ok",purpose="files",source="prism"} 8`,
		`atlas_source_requests_total{app="atlas",outcome="ok",purpose="cleanup",source="prism"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="refused",purpose="removal",source="prism"} 1`,
		`atlas_source_request_duration_seconds_count{app="atlas",purpose="files",source="prism"} 8`,
		`atlas_sync_success{app="atlas"} 1`,
		`atlas_pulse_registration{app="atlas",state="connected"} 1`,
		`atlas_pulse_registration{app="atlas",state="failed"} 0`,
		// What the apps were asked to do.
		`atlas_removal_marks_total{app="atlas",outcome="ok",source="prism"} 1`,
		`atlas_removal_marks_total{app="atlas",outcome="refused",source="prism"} 1`,
		`atlas_removal_requests{app="atlas",PRISM,status="pending"} 1`,
		`atlas_removal_request_bytes{app="atlas",PRISM,status="pending"} 20`,
		`atlas_removal_requests{app="atlas",PRISM,status="removed"} 0`,
		`atlas_rename_requests_total{app="atlas",outcome="ok",source="prism"} 1`,
		`atlas_renamed_files_total{app="atlas",source="prism"} 1`,
		`atlas_cleanup_requests_total{app="atlas",outcome="ok",source="prism"} 1`,
		`atlas_cleanup_files_total{app="atlas",result="removed",source="prism"} 1`,
		`atlas_cleanup_removed_bytes_total{app="atlas",source="prism"} 7`,
		`atlas_websocket_clients{app="atlas"} 0`,
		// The core every app has.
		`beacon_build_info{app="atlas",build_time="now",go_version="` + runtime.Version() + `",version="test"} 1`,
		`beacon_http_requests_total{app="atlas",method="GET",route="/health",status="200"} 1`,
		`beacon_db_max_open_connections{app="atlas",db_name="main"} 1`,
		`beacon_metrics_collect_success{app="atlas",collector="libraries"} 1`,
		`beacon_metrics_collect_success{app="atlas",collector="sources"} 1`,
		`beacon_metrics_collect_success{app="atlas",collector="inventory"} 1`,
	}
	fill := strings.NewReplacer("LIB", `library="Movies",library_id="`+lib+`"`, "LID", `library_id="`+lib+`"`,
		"PRISM", `source="prism",source_id="`+prismID+`"`, "PILOT", `source="pilot",source_id="`+pilotID+`"`)
	for i := range expect {
		expect[i] = fill.Replace(expect[i])
	}
	has(t, body, expect...)
	for _, series := range []string{
		`atlas_library_scan_start_timestamp_seconds{app="atlas",LIB}`,
		`atlas_library_scan_end_timestamp_seconds{app="atlas",LIB}`,
		`atlas_library_scan_last_recorded_timestamp_seconds{app="atlas",LIB}`,
		`atlas_source_read_timestamp_seconds{app="atlas",list="files",PRISM}`,
		`atlas_sync_timestamp_seconds{app="atlas"}`,
		`atlas_inventory_timestamp_seconds{app="atlas"}`,
	} {
		recent(t, body, fill.Replace(series))
	}

	// Never read is not "read a long time ago".
	if strings.Contains(body, fill.Replace(`atlas_source_read_timestamp_seconds{app="atlas",list="files",PILOT}`)) {
		t.Error("a list Pilot never gave has a time")
	}
	// No secret, address, path or title is in the scrape.
	for _, no := range []string{apiKey, "secret", "http://", "127.0.0.1", "pulse.internal", a.lib, "Heat", "Twin", ".mkv"} {
		if strings.Contains(body, no) {
			t.Errorf("the scrape holds %q", no)
		}
	}
}

// A library that cannot be read is a failed scan, and leaves the time of
// the last good one and the counts as they were.
func TestMetrics_FailedScan(t *testing.T) {
	a := newAtlas(t, middleware.AuthSettings{})
	if err := os.Rename(a.lib, a.lib+"-away"); err != nil {
		t.Fatal(err)
	}
	a.scanner.ScanAll(context.Background())
	_, body := do(t, http.MethodGet, a.url+"/metrics", "")
	var lib string
	if err := a.db.QueryRow(`SELECT id FROM libraries`).Scan(&lib); err != nil {
		t.Fatal(err)
	}
	both := `library="Movies",library_id="` + lib + `"`
	has(t, body,
		`atlas_library_scans_total{app="atlas",library_id="`+lib+`",outcome="ok"} 1`,
		`atlas_library_scans_total{app="atlas",library_id="`+lib+`",outcome="failed"} 1`,
		`atlas_library_scan_success{app="atlas",`+both+`} 0`,
		`atlas_library_scan_files_seen{app="atlas",`+both+`} 0`,
		`atlas_library_files{app="atlas",class="video",`+both+`} 5`,
		`atlas_library_files_missing{app="atlas",`+both+`} 0`,
	)
	recent(t, body, `atlas_library_scan_last_recorded_timestamp_seconds{app="atlas",`+both+`}`)
}

// Two apps behind one host are told apart by the longer address, and an
// address that belongs to no app does not become a label.
func TestCalls_NamesTheApp(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer srv.Close()
	m := metrics.New(metrics.Options{App: "atlas"})
	calls := appmetrics.NewCalls(m.Registerer(), fakePulse{
		{Name: "pilot", URL: srv.URL}, {Name: "prism", URL: srv.URL + "/prism/"}, {Name: "down", URL: "http://127.0.0.1:1"},
	})
	client := &http.Client{Transport: calls.Transport(appmetrics.PurposeFiles)}
	get := func(url string) {
		if resp, err := client.Get(url); err == nil {
			_ = resp.Body.Close()
		}
	}
	get(srv.URL + "/api") // before Pulse was asked
	if _, err := calls.MediaManagers(context.Background()); err != nil {
		t.Fatal(err)
	}
	get(srv.URL + "/api")
	get(srv.URL + "/prism/api")
	get("http://127.0.0.1:1/api")
	client.Timeout = time.Nanosecond
	get(srv.URL + "/api")

	rec := httptest.NewRecorder()
	m.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	has(t, rec.Body.String(),
		`atlas_source_requests_total{app="atlas",outcome="ok",purpose="files",source="unknown"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="ok",purpose="files",source="pilot"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="ok",purpose="files",source="prism"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="unreachable",purpose="files",source="down"} 1`,
		`atlas_source_requests_total{app="atlas",outcome="timeout",purpose="files",source="pilot"} 1`,
	)
}

// /metrics says what is in the library, so it takes the same credentials
// as the API: each way in that middleware.Auth knows, and each refusal.
func TestMetrics_NeedsTheSameAccessAsTheAPI(t *testing.T) {
	old := middleware.PasswordIterations
	middleware.PasswordIterations = 1000
	t.Cleanup(func() { middleware.PasswordIterations = old })
	hash, err := middleware.HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	login := middleware.AuthSettings{Username: "admin", PasswordHash: hash} // required: disabled_for_local
	everywhere := login
	everywhere.Required = middleware.AuthEnabled

	open, strict := newAtlas(t, login), newAtlas(t, everywhere)
	session := func(a *atlas) string {
		resp, body := do(t, http.MethodPost, a.url+"/api/v1/auth/login", `{"username":"admin","password":"correct horse"}`)
		if resp.StatusCode >= 300 || len(resp.Cookies) == 0 {
			t.Fatalf("login = %d %s", resp.StatusCode, body)
		}
		return resp.Cookies[0].Name + "=" + resp.Cookies[0].Value
	}
	const from, stranger = "X-Forwarded-For", "203.0.113.9"
	for _, c := range []struct {
		name  string
		a     *atlas
		query string
		hdr   []string
		want  int
	}{
		{"stranger", open, "", []string{from, stranger}, 401},
		{"stranger, wrong key", open, "", []string{from, stranger, "X-Api-Key", "wrong"}, 401},
		{"stranger, key in the address", open, "?apikey=" + apiKey, []string{from, stranger}, 401},
		{"stranger, right key", open, "", []string{from, stranger, "X-Api-Key", apiKey}, 200},
		{"stranger, session", open, "", []string{from, stranger, "Cookie", session(open)}, 200},
		{"stranger, session, from another site", open, "", []string{from, stranger, "Cookie", session(open), "Sec-Fetch-Site", "cross-site"}, 403},
		{"local", open, "", nil, 200},
		{"local, wrong key", open, "", []string{"X-Api-Key", "wrong"}, 401},
		{"local, from another site", open, "", []string{"Origin", "http://evil.example"}, 403},
		{"local, public host name", open, "", []string{"Host", "atlas.example.com"}, 401},
		{"local, login required", strict, "", nil, 401},
		{"local, login required, key", strict, "", []string{"X-Api-Key", apiKey}, 200},
		{"local, login required, session", strict, "", []string{"Cookie", session(strict)}, 200},
	} {
		t.Run(c.name, func(t *testing.T) {
			resp, body := do(t, http.MethodGet, c.a.url+"/metrics"+c.query, "", c.hdr...)
			if resp.StatusCode != c.want {
				t.Fatalf("/metrics = %d, want %d: %.80s", resp.StatusCode, c.want, body)
			}
			if got := strings.Contains(body, "atlas_library_files"); got != (c.want == http.StatusOK) {
				t.Errorf("figures in the answer: %v", got)
			}
			if strings.Contains(body, apiKey) {
				t.Error("the API key is in the answer")
			}
		})
	}
}
