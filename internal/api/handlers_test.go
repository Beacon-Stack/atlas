package api

// What the endpoints answer, driven through the real router: status
// codes, the shape of the bodies, and which handler a path reaches.
// router_auth_test.go covers who may call them.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/beacon-stack/atlas/internal/core/duplicates"
	"github.com/beacon-stack/atlas/internal/pulse"
)

// handlerEnv is a router over a small library: Prism owns "Movies",
// which holds Heat twice (both tracked) and one file Prism does not
// track; "Old" is a library no app lists any more.
type handlerEnv struct {
	*testEnv
	t *testing.T
	// What the stand-in for Prism answers to a removal request.
	appCode int
	appBody string
	asked   []map[string]any
}

func newHandlerEnv(t *testing.T) *handlerEnv {
	t.Helper()
	e := &handlerEnv{testEnv: newTestEnv(t, routerTestKey), t: t, appCode: http.StatusCreated, appBody: `{"id":"r1","status":"pending"}`}
	app := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPost {
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			e.asked = append(e.asked, body)
			w.WriteHeader(e.appCode)
			_, _ = io.WriteString(w, e.appBody)
			return
		}
		_, _ = io.WriteString(w, `{"id":"r1","status":"pending"}`)
	}))
	t.Cleanup(app.Close)
	e.pulse.peers = []pulse.Peer{{ID: "pulse-prism", Name: "prism", Kind: "movies", URL: app.URL, APIKey: "prism-key"}}

	const at = "2026-01-01T00:00:00Z"
	e.exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, status, created_at, updated_at) VALUES ('prism', 'pulse-prism', 'prism', 'movies', ?, 'online', ?, ?)`, app.URL, at, at)
	e.exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, state, created_at, updated_at) VALUES ('lib-movies', 'prism', 'o1', 'Movies', '/data/movies', 'ok', ?, ?)`, at, at)
	e.exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, state, owner_missing_since, created_at, updated_at) VALUES ('lib-old', 'prism', 'o2', 'Old', '/data/old', 'ok', ?, ?, ?)`, at, at, at)
	add := func(id, rel string, size int64, state, title, resolution, codec string) {
		e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, inode, nlink,
			first_seen_at, last_seen_at, probe_state, resolution, video_codec, owner_state, owner_title, owner_year)
			VALUES (?, 'lib-movies', ?, ?, '/data/movies', ?, '.mkv', 'video', ?, 1700000000000000000, 0, 1, ?, ?, 'ok', ?, ?, ?, ?, 1995)`,
			id, "/data/movies/"+rel, rel, rel, size, at, at, resolution, codec, state, title)
	}
	add("heat-1080", "Heat (1995)/Heat (1995) 1080p.mkv", 5000, "tracked", "Heat", "1080p", "hevc")
	add("heat-720", "Heat.1995.720p/Heat.1995.720p.mkv", 700, "tracked", "Heat", "720p", "h264")
	add("loose", "Loose (1995)/Loose (1995).mkv", 300, "untracked", "", "720p", "h264")
	if _, err := duplicates.RefreshKeys(context.Background(), e.db); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *handlerEnv) exec(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Exec(q, args...); err != nil {
		e.t.Fatal(err)
	}
}

// call makes an authenticated request and returns the status and the
// JSON body (nil when there is none).
func (e *handlerEnv) call(method, path, body string) (int, map[string]any) {
	e.t.Helper()
	resp, raw := e.do(e.t, method, path, map[string]string{"X-Api-Key": routerTestKey, "Content-Type": "application/json"}, body)
	var out map[string]any
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			e.t.Fatalf("%s %s: body is not JSON: %s", method, path, raw)
		}
	}
	return resp.StatusCode, out
}

// want fails unless the call answers with the status.
func (e *handlerEnv) want(status int, method, path, body string) map[string]any {
	e.t.Helper()
	got, out := e.call(method, path, body)
	if got != status {
		e.t.Fatalf("%s %s: status %d, want %d. body: %v", method, path, got, status, out)
	}
	return out
}

func list(t *testing.T, body map[string]any, key string) []map[string]any {
	t.Helper()
	raw, ok := body[key].([]any)
	if !ok {
		t.Fatalf("%q is %T in %v; want a list", key, body[key], body)
	}
	out := make([]map[string]any, len(raw))
	for i, v := range raw {
		out[i] = v.(map[string]any)
	}
	return out
}

func TestFiles_ListGetAndFacets(t *testing.T) {
	e := newHandlerEnv(t)

	body := e.want(200, "GET", "/api/v1/files?sort=size&order=desc", "")
	files := list(t, body, "files")
	if len(files) != 3 || files[0]["id"] != "heat-1080" || body["total"] != float64(3) || body["total_bytes"] != float64(6000) {
		t.Fatalf("files = %v; want 3 files, largest first, 6000 bytes in all", body)
	}
	f := files[0]
	for key, want := range map[string]any{
		"path": "/data/movies/Heat (1995)/Heat (1995) 1080p.mkv", "size_bytes": float64(5000), "class": "video",
		"modified_at": "2023-11-14T22:13:20Z", "link_count": float64(1), "resolution": "1080p", "video_codec": "hevc",
		"owner_state": "tracked", "owner_title": "Heat", "probe_state": "ok",
	} {
		if f[key] != want {
			t.Errorf("file %s = %v; want %v", key, f[key], want)
		}
	}
	// Lists are never null: the page reads their length.
	for _, key := range []string{"audio_languages", "subtitle_languages"} {
		if _, ok := f[key].([]any); !ok {
			t.Errorf("file %s = %v; want a list", key, f[key])
		}
	}

	body = e.want(200, "GET", "/api/v1/files?owner=untracked", "")
	if files := list(t, body, "files"); len(files) != 1 || files[0]["id"] != "loose" {
		t.Errorf("untracked files = %v; want only loose", files)
	}

	// Paging: the cursor of one page gives the next, and a cursor from
	// elsewhere is refused.
	body = e.want(200, "GET", "/api/v1/files?limit=2", "")
	next, _ := body["next_cursor"].(string)
	if len(list(t, body, "files")) != 2 || next == "" {
		t.Fatalf("first page = %v; want 2 files and a cursor", body)
	}
	body = e.want(200, "GET", "/api/v1/files?limit=2&cursor="+next, "")
	if len(list(t, body, "files")) != 1 {
		t.Errorf("second page = %v; want the last file", body)
	}
	e.want(400, "GET", "/api/v1/files?cursor=not-a-cursor", "")
	e.want(422, "GET", "/api/v1/files?sort=password", "")

	// One file.
	body = e.want(200, "GET", "/api/v1/files/heat-720", "")
	if body["file"].(map[string]any)["id"] != "heat-720" {
		t.Errorf("file = %v", body)
	}
	list(t, body, "streams")
	list(t, body, "linked_paths")
	e.want(404, "GET", "/api/v1/files/nope", "")

	// "facets" is not taken for a file id.
	body = e.want(200, "GET", "/api/v1/files/facets", "")
	res := list(t, body, "resolutions")
	if len(res) != 2 {
		t.Errorf("resolutions = %v; want 1080p and 720p", res)
	}
	list(t, body, "video_codecs")
	list(t, body, "hdr")

	e.want(202, "POST", "/api/v1/scans", "")
}

func TestLibraries_ListKeepAndRemove(t *testing.T) {
	e := newHandlerEnv(t)
	libs := func() map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, l := range list(t, e.want(200, "GET", "/api/v1/libraries", ""), "libraries") {
			out[l["id"].(string)] = l
		}
		return out
	}

	got := libs()
	movies, old := got["lib-movies"], got["lib-old"]
	if movies["source_name"] != "prism" || movies["kind"] != "movies" || movies["needs_attention"] != false ||
		movies["tracked_count"] != float64(2) || movies["untracked_count"] != float64(1) {
		t.Errorf("Movies = %v; want prism's, 2 tracked and 1 untracked, needing nothing", movies)
	}
	if _, ok := movies["unreadable_folders"].([]any); !ok {
		t.Errorf("unreadable_folders = %v; want a list", movies["unreadable_folders"])
	}
	if old["needs_attention"] != true || old["owner_problem"] != "unlisted" || old["kept"] != false {
		t.Errorf("Old = %v; want it to need attention as unlisted", old)
	}

	// A library with an owner is neither kept nor removed here.
	e.want(409, "POST", "/api/v1/libraries/lib-movies/keep", "")
	e.want(409, "DELETE", "/api/v1/libraries/lib-movies", "")
	e.want(404, "POST", "/api/v1/libraries/nope/keep", "")
	e.want(404, "DELETE", "/api/v1/libraries/nope", "")

	e.want(204, "POST", "/api/v1/libraries/lib-old/keep", "")
	if old := libs()["lib-old"]; old["kept"] != true || old["needs_attention"] != false {
		t.Errorf("Old after keep = %v; want kept and no longer needing attention", old)
	}
	e.want(204, "DELETE", "/api/v1/libraries/lib-old", "")
	if got := libs(); len(got) != 1 || got["lib-movies"] == nil {
		t.Errorf("libraries after the removal = %v; want only Movies", got)
	}

	// Its app gone from Pulse is said differently from "no longer listed".
	e.exec(`UPDATE libraries SET owner_missing_since = '2026-01-01T00:00:00Z' WHERE id = 'lib-movies'`)
	e.exec(`UPDATE sources SET status = 'unregistered'`)
	if movies := libs()["lib-movies"]; movies["owner_problem"] != "source_gone" {
		t.Errorf("owner_problem = %v; want source_gone", movies["owner_problem"])
	}
}

func TestSources_ListAndSync(t *testing.T) {
	e := newHandlerEnv(t)
	e.exec(`INSERT INTO owner_records (source_id, owner_file_id, path, title_id, title) VALUES ('prism', 'r-gone', '/data/movies/Gone/Gone.mkv', 'm', 'Gone')`)
	body := e.want(200, "GET", "/api/v1/sources", "")
	srcs := list(t, body, "sources")
	if len(srcs) != 1 || srcs[0]["name"] != "prism" || srcs[0]["kind"] != "movies" || srcs[0]["records_without_file"] != float64(1) {
		t.Errorf("sources = %v; want prism with one record that has no file", srcs)
	}

	// Pulse not answering is told in the answer, and what Atlas knew stays.
	e.pulse.peers = nil
	body = e.want(200, "POST", "/api/v1/sources/sync", "")
	if msg, _ := body["last_sync_error"].(string); msg == "" || body["last_sync_at"] == nil {
		t.Errorf("sync without Pulse = %v; want last_sync_error and last_sync_at", body)
	}
	if len(list(t, body, "sources")) != 1 {
		t.Errorf("sources after a failed sync = %v; want prism kept", body)
	}
	if n := len(list(t, e.want(200, "GET", "/api/v1/libraries", ""), "libraries")); n != 2 {
		t.Errorf("%d libraries after a failed sync; want both kept", n)
	}
}

func TestRemoval_StatusSaysWhatHappened(t *testing.T) {
	e := newHandlerEnv(t)
	const path = "/api/v1/files/heat-720/removal-request"

	if reqs := list(t, e.want(200, "GET", "/api/v1/removal-requests", ""), "requests"); len(reqs) != 0 {
		t.Fatalf("requests = %v; want none yet", reqs)
	}

	e.want(404, "POST", "/api/v1/files/nope/removal-request", `{}`)
	// Not tracked by its app: refused, and the app is not asked.
	body := e.want(422, "POST", "/api/v1/files/loose/removal-request", `{}`)
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "does not track") {
		t.Errorf("refusal = %v; want it to say the app does not track the file", body)
	}
	e.want(422, "POST", path, `{"reason":"because"}`)
	if len(e.asked) != 0 {
		t.Fatalf("the app was asked %d times; want none so far", len(e.asked))
	}

	// The app refusing is a 422 with its reason; the app failing is a 502.
	e.appCode, e.appBody = http.StatusUnprocessableEntity, `{"detail":"the file has changed"}`
	body = e.want(422, "POST", path, `{}`)
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "the file has changed") {
		t.Errorf("refusal = %v; want the app's reason", body)
	}
	e.appCode, e.appBody = http.StatusInternalServerError, `{"id":"r1","status":"pending"}`
	e.want(502, "POST", path, `{}`)
	if reqs := list(t, e.want(200, "GET", "/api/v1/removal-requests", ""), "requests"); len(reqs) != 0 {
		t.Fatalf("requests = %v; nothing was taken, so nothing may be recorded", reqs)
	}

	e.appCode = http.StatusCreated
	body = e.want(200, "POST", path, `{"keep_file_id":"heat-1080","reason":"duplicate_title"}`)
	if body["file_id"] != "heat-720" || body["app"] != "prism" || body["status"] != "pending" {
		t.Errorf("marked = %v; want heat-720 pending in prism", body)
	}
	last := e.asked[len(e.asked)-1]
	if last["path"] != "/data/movies/Heat.1995.720p/Heat.1995.720p.mkv" || last["keep_path"] != "/data/movies/Heat (1995)/Heat (1995) 1080p.mkv" {
		t.Errorf("the app was asked %v; want the file and the copy to keep", last)
	}
	reqs := list(t, e.want(200, "GET", "/api/v1/removal-requests", ""), "requests")
	if len(reqs) != 1 || reqs[0]["file_id"] != "heat-720" || reqs[0]["status"] != "pending" {
		t.Errorf("requests = %v; want heat-720 pending", reqs)
	}
}

func TestDuplicates_ListIgnoreAndRestore(t *testing.T) {
	e := newHandlerEnv(t)
	groups := func(query string) []map[string]any {
		return list(t, e.want(200, "GET", "/api/v1/duplicates"+query, ""), "groups")
	}

	body := e.want(200, "GET", "/api/v1/duplicates", "")
	gs := list(t, body, "groups")
	if len(gs) != 1 || gs[0]["title"] != "Heat" || body["reclaimable_bytes"] != float64(700) {
		t.Fatalf("duplicates = %v; want Heat, 700 bytes to reclaim", body)
	}
	members := list(t, gs[0], "members")
	if len(members) != 2 {
		t.Fatalf("members = %v; want 2", members)
	}
	for _, m := range members {
		file := m["file"].(map[string]any)
		if (file["id"] == "heat-1080") != (m["keeper"] == true) {
			t.Errorf("member %v keeper = %v; want the 1080p copy kept", file["id"], m["keeper"])
		}
		if _, ok := m["linked_paths"].([]any); !ok {
			t.Errorf("linked_paths = %v; want a list", m["linked_paths"])
		}
	}
	if gs := groups("?kind=identical"); len(gs) != 0 {
		t.Errorf("identical = %v; want none", gs)
	}
	e.want(422, "GET", "/api/v1/duplicates?kind=similar", "")

	key, _ := json.Marshal(gs[0]["key"])
	e.want(204, "POST", "/api/v1/duplicates/ignore", `{"kind":"title","key":`+string(key)+`}`)
	if gs := groups(""); len(gs) != 0 {
		t.Errorf("after ignoring: %v; want none", gs)
	}
	body = e.want(200, "GET", "/api/v1/duplicates?include_ignored=true", "")
	if gs := list(t, body, "groups"); len(gs) != 1 || gs[0]["ignored"] != true || body["reclaimable_bytes"] != float64(0) {
		t.Errorf("with ignored ones: %v; want Heat marked ignored and not counted", body)
	}
	e.want(422, "POST", "/api/v1/duplicates/ignore", `{"kind":"similar","key":"k"}`)

	q := "?kind=title&key=" + strings.ReplaceAll(gs[0]["key"].(string), " ", "%20")
	e.want(204, "DELETE", "/api/v1/duplicates/ignore"+q, "")
	if gs := groups(""); len(gs) != 1 {
		t.Errorf("after restoring: %v; want Heat back", gs)
	}
	e.want(422, "DELETE", "/api/v1/duplicates/ignore", "")
}

func TestReports_Space(t *testing.T) {
	e := newHandlerEnv(t)
	body := e.want(200, "GET", "/api/v1/reports/space", "")
	if body["files"] != float64(3) || body["bytes"] != float64(6000) {
		t.Errorf("space = %v; want 3 files, 6000 bytes", body)
	}
	for _, key := range []string{"libraries", "classes", "owners", "resolutions", "video_codecs", "hdr", "containers", "audio", "folders"} {
		list(t, body, key)
	}
	owners := map[string]float64{}
	for _, o := range list(t, body, "owners") {
		owners[o["value"].(string)] = o["bytes"].(float64)
	}
	if owners["tracked"] != 5700 || owners["untracked"] != 300 {
		t.Errorf("owners = %v; want 5700 tracked, 300 untracked", owners)
	}
	body = e.want(200, "GET", "/api/v1/reports/space?library_id=lib-old", "")
	if body["files"] != float64(0) {
		t.Errorf("space of an empty library = %v; want no files", body)
	}
	list(t, body, "libraries")
}

func TestFindings_ListsWhatNeedsALook(t *testing.T) {
	e := newHandlerEnv(t)
	body := e.want(200, "GET", "/api/v1/findings", "")
	if body["total"] != float64(0) || len(list(t, body, "groups")) != 0 {
		t.Fatalf("findings = %v; want none", body)
	}
	e.exec(`UPDATE files SET probe_state = 'failed', probe_error = 'Invalid data' WHERE id = 'heat-720'`)
	body = e.want(200, "GET", "/api/v1/findings", "")
	groups := list(t, body, "groups")
	if body["total"] != float64(1) || len(groups) != 1 || groups[0]["kind"] != "unreadable" {
		t.Fatalf("findings = %v; want the one unreadable file", body)
	}
	item := groups[0]["items"].([]any)[0].(map[string]any)
	if item["file_id"] != "heat-720" || item["detail"] != "Invalid data" {
		t.Errorf("item = %v", item)
	}
	body = e.want(200, "GET", "/api/v1/findings?library_id=lib-old", "")
	if body["total"] != float64(0) {
		t.Errorf("another library = %v; want none", body)
	}
}

func TestReports_Names(t *testing.T) {
	e := newHandlerEnv(t)
	body := e.want(200, "GET", "/api/v1/reports/names", "")
	if len(list(t, body, "files")) != 0 || body["total"] != float64(0) || body["untracked_videos"] != float64(1) {
		t.Errorf("names = %v; want no files yet and one untracked video", body)
	}
	if srcs := list(t, body, "sources"); len(srcs) != 1 || srcs[0]["name"] != "prism" || srcs[0]["checked_at"] != nil {
		t.Errorf("sources = %v; want prism, never checked", srcs)
	}

	e.exec(`INSERT INTO name_proposals (source_id, owner_file_id, path, new_path, extra_files) VALUES
		('prism', 'o1', '/data/movies/Heat.1995.720p/Heat.1995.720p.mkv', '/data/movies/Heat (1995)/Heat (1995) 1080p.mkv', 1)`)
	e.exec(`UPDATE sources SET names_checked_at = '2026-01-02T00:00:00Z' WHERE id = 'prism'`)
	body = e.want(200, "GET", "/api/v1/reports/names?library_id=lib-movies&limit=10", "")
	files := list(t, body, "files")
	if len(files) != 1 || body["total"] != float64(1) {
		t.Fatalf("names = %v; want one file", body)
	}
	f := files[0]
	if f["file_id"] != "heat-720" || f["new_path"] != "/data/movies/Heat (1995)/Heat (1995) 1080p.mkv" || f["title"] != "Heat" ||
		f["folder_changes"] != true || f["name_taken"] != true || f["extra_files"] != float64(1) {
		t.Errorf("file = %v; want heat-720 moving to a name that is taken", f)
	}
	if got := e.want(200, "GET", "/api/v1/reports/names?library_id=lib-old", ""); got["total"] != float64(0) {
		t.Errorf("names of another library = %v; want none", got)
	}
	e.want(422, "GET", "/api/v1/reports/names?limit=0", "")
}

func TestNames_RenameSaysWhatHappened(t *testing.T) {
	e := newHandlerEnv(t)
	e.want(404, "POST", "/api/v1/files/nope/rename", `{}`)
	body := e.want(422, "POST", "/api/v1/files/loose/rename", `{}`)
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "no app would rename") {
		t.Errorf("refusal = %v; want it to say no app would rename the file", body)
	}

	const old, renamed = "/data/movies/Heat.1995.720p/Heat.1995.720p.mkv", "/data/movies/Heat.1995.720p/Heat (1995).mkv"
	e.exec(`INSERT INTO name_proposals (source_id, owner_file_id, title_id, path, new_path) VALUES ('prism', 'o1', 'm1', ?, ?)`, old, renamed)
	answer := `{"dry_run":%s,"renamed":[{"file_id":"o1","old_path":"` + old + `","new_path":"` + renamed + `"}]}`

	// The app would now do something else: nothing is renamed.
	e.appCode, e.appBody = http.StatusOK, `{"dry_run":true,"renamed":[]}`
	body = e.want(422, "POST", "/api/v1/files/heat-720/rename", `{}`)
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "has changed") {
		t.Errorf("refusal = %v; want it to say the list has changed", body)
	}

	// The stand-in answers every POST alike, so it confirms the dry run
	// and is then taken to have only previewed the rename: a refusal.
	e.exec(`INSERT INTO name_proposals (source_id, owner_file_id, title_id, path, new_path) VALUES ('prism', 'o1', 'm1', ?, ?)`, old, renamed)
	e.appBody = fmt.Sprintf(answer, "true")
	body = e.want(422, "POST", "/api/v1/files/heat-720/rename", `{}`)
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "only previewed") {
		t.Errorf("refusal = %v; want it to say the app only previewed", body)
	}
	e.appCode = http.StatusInternalServerError
	e.want(502, "POST", "/api/v1/files/heat-720/rename", `{}`)
}

func TestCleanup_ListsAndAsksTheApp(t *testing.T) {
	e := newHandlerEnv(t)
	e.want(404, "GET", "/api/v1/files/nope/cleanup", "")
	e.want(404, "POST", "/api/v1/files/nope/cleanup", `{"file_ids":["x"]}`)
	e.want(422, "POST", "/api/v1/files/heat-720/cleanup", `{"file_ids":[]}`)

	// Before the app's file list was read there is nothing to offer.
	body := e.want(200, "GET", "/api/v1/files/heat-720/cleanup", "")
	if why, _ := body["why_not"].(string); !strings.Contains(why, "has not been read") {
		t.Errorf("body = %v; want it to say the file list was not read", body)
	}

	const dir = "/data/movies/Heat.1995.720p/"
	e.exec(`UPDATE sources SET records_synced_at = ? WHERE id = 'prism'`, "2026-01-01T00:00:00Z")
	e.exec(`INSERT INTO owner_records (source_id, owner_file_id, path, title_id, title) VALUES ('prism', 'o1', ?, 'm1', 'Heat')`, dir+"Heat.1995.720p.mkv")
	e.exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at)
	        SELECT 'junk', library_id, ?, 'Heat.1995.720p/RARBG.txt', dir, 'RARBG.txt', '.txt', 'other', 31, 1, first_seen_at, last_seen_at FROM files WHERE id = 'heat-720'`, dir+"RARBG.txt")
	body = e.want(200, "GET", "/api/v1/files/heat-720/cleanup", "")
	files, _ := body["files"].([]any)
	if len(files) != 1 || body["folder"] != "Heat.1995.720p" || body["app"] != "prism" {
		t.Fatalf("body = %v; want the one text file in Heat.1995.720p", body)
	}
	if f := files[0].(map[string]any); f["file_id"] != "junk" || f["kind"] != "text" || f["name"] != "RARBG.txt" {
		t.Errorf("file = %v", f)
	}

	// A file that is not in the list is refused before the app is asked.
	e.want(422, "POST", "/api/v1/files/heat-720/cleanup", `{"file_ids":["heat-720"]}`)

	e.appCode, e.appBody = http.StatusUnprocessableEntity, `{"detail":"no recycle bin folder is set"}`
	body = e.want(422, "POST", "/api/v1/files/heat-720/cleanup", `{"file_ids":["junk"]}`)
	if detail, _ := body["detail"].(string); !strings.Contains(detail, "no recycle bin") {
		t.Errorf("refusal = %v; want the app's reason", body)
	}
	e.appCode = http.StatusInternalServerError
	e.want(502, "POST", "/api/v1/files/heat-720/cleanup", `{"file_ids":["junk"]}`)

	e.appCode, e.appBody = http.StatusOK, `{"removed":["`+dir+`RARBG.txt"],"failed":[]}`
	body = e.want(200, "POST", "/api/v1/files/heat-720/cleanup", `{"file_ids":["junk"]}`)
	if body["files"] != float64(1) || body["bytes"] != float64(31) {
		t.Errorf("body = %v; want 1 file and 31 bytes", body)
	}
	body = e.want(200, "GET", "/api/v1/files/heat-720/cleanup", "")
	if files, _ := body["files"].([]any); len(files) != 0 {
		t.Errorf("the removed file is still listed: %v", body)
	}
}

func TestAPI_UnknownPathIsA404NotThePage(t *testing.T) {
	e := newHandlerEnv(t)
	body := e.want(404, "GET", "/api/v1/does-not-exist", "")
	if body["status"] != float64(404) {
		t.Errorf("body = %v; want a JSON 404", body)
	}
}
