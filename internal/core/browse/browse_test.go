package browse

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/beacon-stack/atlas/internal/testutil"
)

func seed(t *testing.T) *sql.DB {
	t.Helper()
	db := testutil.DB(t)
	const now = "2026-01-01T00:00:00Z"
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO sources (id, pulse_service_id, name, kind, api_url, created_at, updated_at) VALUES ('s', 'p', 'prism', 'movies', 'u', ?, ?)`, now, now)
	for _, l := range []string{"l1", "l2"} {
		exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES (?, 's', ?, ?, ?, ?, ?)`, l, l, l, "/"+l, now, now)
	}
	add := func(id, lib, name, class string, size int64, missing any) {
		exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, first_seen_at, last_seen_at, missing_since)
		      VALUES (?, ?, ?, ?, ?, ?, '.mkv', ?, ?, 0, ?, ?, ?)`, id, lib, "/"+lib+"/"+name, name, "/"+lib, name, class, size, now, now, missing)
	}
	// Two files share a size, so the size order needs its tie-break.
	add("a", "l1", "Alpha.mkv", "video", 300, nil)
	add("b", "l1", "beta.mkv", "video", 100, nil)
	add("c", "l1", "Gamma 100%.mkv", "sample", 100, nil)
	// Not a video file: never listed, whatever is asked for.
	add("s", "l1", "Alpha.srt", "subtitle", 7, nil)
	add("i", "l2", "poster.jpg", "image", 7, nil)
	add("d", "l1", "delta_x.mkv", "video", 500, now)
	add("e", "l2", "Epsilon.mkv", "video", 200, nil)
	return db
}

func ids(p Page) string {
	s := ""
	for _, f := range p.Files {
		s += f.ID
	}
	return s
}

func TestList_FiltersAndTotals(t *testing.T) {
	db := seed(t)
	ctx := context.Background()
	cases := []struct {
		name  string
		f     Filter
		want  string
		total int64
		bytes int64
	}{
		{"everything, by path", Filter{}, "abdce", 5, 1200},
		{"one library", Filter{LibraryID: "l2"}, "e", 1, 200},
		{"one class", Filter{Class: "sample"}, "c", 1, 100},
		{"a class that is not video", Filter{Class: "subtitle"}, "", 0, 0},
		{"name search ignores case", Filter{Query: "ALPHA"}, "a", 1, 300},
		// % and _ in a search are literal characters, not wildcards.
		{"percent is literal", Filter{Query: "100%"}, "c", 1, 100},
		{"underscore is literal", Filter{Query: "a_x"}, "d", 1, 500},
		{"only missing", Filter{Missing: "only"}, "d", 1, 500},
		{"hide missing", Filter{Missing: "hide"}, "abce", 4, 700},
		{"largest first", Filter{Sort: "size", Desc: true}, "daecb", 5, 1200},
	}
	for _, tc := range cases {
		p, err := List(ctx, db, tc.f)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if ids(p) != tc.want || p.Total != tc.total || p.TotalBytes != tc.bytes {
			t.Errorf("%s: got %s, total %d, %d bytes; want %s, %d, %d", tc.name, ids(p), p.Total, p.TotalBytes, tc.want, tc.total, tc.bytes)
		}
	}
}

// Paging must visit every row exactly once in every order, including
// across rows that tie on the sort column.
func TestList_PagingVisitsEveryRowOnce(t *testing.T) {
	db := seed(t)
	ctx := context.Background()
	for _, sort := range []string{"path", "name", "size"} {
		for _, desc := range []bool{false, true} {
			whole, err := List(ctx, db, Filter{Sort: sort, Desc: desc})
			if err != nil {
				t.Fatal(err)
			}
			got, cur := "", ""
			for range 10 {
				p, err := List(ctx, db, Filter{Sort: sort, Desc: desc, Limit: 2, Cursor: cur})
				if err != nil {
					t.Fatalf("%s desc=%v: %v", sort, desc, err)
				}
				got += ids(p)
				if p.Total != 5 {
					t.Errorf("total on a later page = %d; want 5", p.Total)
				}
				if cur = p.Next; cur == "" {
					break
				}
			}
			if got != ids(whole) {
				t.Errorf("%s desc=%v: pages gave %q; one query gave %q", sort, desc, got, ids(whole))
			}
		}
	}
}

func TestList_RejectsBadInput(t *testing.T) {
	db := seed(t)
	ctx := context.Background()
	if _, err := List(ctx, db, Filter{Sort: "path; DROP TABLE files"}); !errors.Is(err, ErrBadSort) {
		t.Errorf("unknown sort = %v; want ErrBadSort", err)
	}
	if _, err := List(ctx, db, Filter{Cursor: "not-a-cursor"}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("garbage cursor = %v; want ErrBadCursor", err)
	}
	p, _ := List(ctx, db, Filter{Sort: "size", Limit: 2})
	if _, err := List(ctx, db, Filter{Sort: "name", Limit: 2, Cursor: p.Next}); !errors.Is(err, ErrBadCursor) {
		t.Errorf("cursor from another sort order = %v; want ErrBadCursor", err)
	}
	// A limit out of range falls back to the default instead of failing.
	if p, err := List(ctx, db, Filter{Limit: MaxLimit + 1}); err != nil || len(p.Files) != 5 {
		t.Errorf("oversized limit: %d files, %v", len(p.Files), err)
	}
}

func TestList_FiltersAndSortsByWhatTheProbeFound(t *testing.T) {
	const probeA, probeB, probeC = "Alpha.mkv", "beta.mkv", "Epsilon.mkv"
	db := seed(t)
	set := func(name, cols string) {
		t.Helper()
		res, err := db.Exec("UPDATE files SET probe_state = 'ok', "+cols+" WHERE name = ?", name)
		if err != nil {
			t.Fatal(err)
		}
		if n, _ := res.RowsAffected(); n != 1 {
			t.Fatalf("no file named %q in the seed", name)
		}
	}
	set(probeA, "resolution = '2160p', video_codec = 'hevc', hdr = 'dv', duration_ms = 9000, bitrate = 50, audio_langs = 'eng,fre', atmos = 1")
	set(probeB, "resolution = '1080p', video_codec = 'h264', duration_ms = 5000, bitrate = 80")
	if _, err := db.Exec("UPDATE files SET probe_state = 'failed', probe_error = 'bad' WHERE name = ?", probeC); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	names := func(f Filter) []string {
		t.Helper()
		p, err := List(ctx, db, f)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, x := range p.Files {
			out = append(out, x.Name)
		}
		return out
	}
	eq := func(what string, got []string, want ...string) {
		t.Helper()
		if strings.Join(got, "|") != strings.Join(want, "|") {
			t.Errorf("%s = %v; want %v", what, got, want)
		}
	}
	eq("2160p", names(Filter{Resolution: "2160p"}), probeA)
	eq("h264", names(Filter{VideoCodec: "h264"}), probeB)
	eq("any HDR", names(Filter{HDR: "any"}), probeA)
	eq("dv", names(Filter{HDR: "dv"}), probeA)
	eq("hdr10", names(Filter{HDR: "hdr10"}))
	// "none" means read and found to be SDR, not "unknown".
	eq("no HDR", names(Filter{HDR: "none"}), probeB)
	eq("unreadable", names(Filter{Probe: "failed"}), probeC)
	if _, err := db.Exec("UPDATE files SET owner_state = 'tracked', owner_title = 'The Long Goodbye', season = 2, episode = 5 WHERE name = ?", probeB); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("UPDATE files SET owner_state = 'untracked' WHERE name = ?", probeA); err != nil {
		t.Fatal(err)
	}
	eq("tracked", names(Filter{Owner: "tracked"}), probeB)
	eq("untracked", names(Filter{Owner: "untracked"}), probeA)
	// The search also finds a file by the title its app knows it by.
	eq("by title", names(Filter{Query: "long goodbye"}), probeB)
	if p, _ := List(ctx, db, Filter{Owner: "tracked"}); p.Files[0].Season == nil || *p.Files[0].Season != 2 || *p.Files[0].Episode != 5 {
		t.Errorf("episode numbers = %+v", p.Files[0])
	}
	if got := names(Filter{Sort: "duration", Desc: true}); got[0] != probeA || got[1] != probeB {
		t.Errorf("longest first = %v", got)
	}
	if got := names(Filter{Sort: "bitrate", Desc: true}); got[0] != probeB {
		t.Errorf("highest bitrate first = %v", got)
	}

	// Paging on a numeric detail column, where most rows tie at 0.
	var all []string
	cur := ""
	for {
		p, err := List(ctx, db, Filter{Sort: "duration", Limit: 2, Cursor: cur})
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range p.Files {
			all = append(all, x.ID)
		}
		if cur = p.Next; cur == "" {
			break
		}
	}
	total, err := List(ctx, db, Filter{})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, id := range all {
		seen[id] = true
	}
	if int64(len(all)) != total.Total || int64(len(seen)) != total.Total {
		t.Errorf("paged through %d rows (%d distinct); want %d", len(all), len(seen), total.Total)
	}

	got, err := Get(ctx, db, all[0])
	if err != nil || got.ID != all[0] {
		t.Errorf("Get = %+v, %v", got, err)
	}
	a, err := List(ctx, db, Filter{Resolution: "2160p"})
	if err != nil {
		t.Fatal(err)
	}
	if f := a.Files[0]; !f.Atmos || strings.Join(f.AudioLangs, ",") != "eng,fre" || len(f.SubtitleLangs) != 0 || f.SubtitleLangs == nil {
		t.Errorf("details = %+v", f)
	}
}
