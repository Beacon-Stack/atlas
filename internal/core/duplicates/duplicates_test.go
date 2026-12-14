package duplicates

import (
	"context"
	"database/sql"
	"testing"

	"github.com/beacon-stack/atlas/internal/testutil"
)

type file struct {
	path       string // below /lib
	size       int64
	inode      int64
	nlink      int64
	resolution string
	hdr        string
	bitrate    int64
	hash       string
	tracked    string // owner title; empty for untracked
	year       int64
	missing    bool
	class      string
}

func seed(t *testing.T, files []file) *sql.DB {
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
	exec(`INSERT INTO libraries (id, source_id, owner_library_id, name, root_path, created_at, updated_at) VALUES ('l', 's', 'o', 'Movies', '/lib', ?, ?)`, now, now)
	for _, f := range files {
		if f.nlink == 0 {
			f.nlink = 1
		}
		if f.class == "" {
			f.class = "video"
		}
		state := "untracked"
		if f.tracked != "" {
			state = "tracked"
		}
		var missing any
		if f.missing {
			missing = now
		}
		exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, inode, nlink,
			first_seen_at, last_seen_at, missing_since, resolution, hdr, bitrate, sample_hash, owner_state, owner_title, owner_year)
			VALUES (?, 'l', ?, ?, '/lib', ?, '.mkv', ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			f.path, "/lib/"+f.path, f.path, f.path, f.class, f.size, f.inode, f.nlink, now, now, missing,
			f.resolution, f.hdr, f.bitrate, f.hash, state, f.tracked, f.year)
	}
	if _, err := RefreshKeys(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	return db
}

func list(t *testing.T, db *sql.DB, kind string) []Group {
	t.Helper()
	g, err := List(context.Background(), db, kind, false)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func keeper(t *testing.T, g Group) (string, string) {
	t.Helper()
	for _, m := range g.Members {
		if m.Keeper {
			return m.File.RelPath, m.Reason
		}
	}
	t.Fatalf("group %q has no keeper", g.Key)
	return "", ""
}

func TestList_SameTitle(t *testing.T) {
	db := seed(t, []file{
		// Two releases of one film: a duplicate.
		{path: "Glass (2019) [BluRay] [1080p]/Glass.2019.1080p.BluRay.mp4", size: 2000, resolution: "1080p", bitrate: 20},
		{path: "Glass.2019.720p.WEB-DL/Glass.2019.720p.WEB-DL.mkv", size: 1000, resolution: "720p", bitrate: 90},
		// A tracked file and an untracked copy of the same film.
		{path: "Heat (1995)/Heat (1995).mkv", size: 500, resolution: "720p", tracked: "Heat", year: 1995},
		{path: "Heat.1995.2160p.UHD/Heat.1995.2160p.UHD.mkv", size: 9000, resolution: "2160p"},
		// Not duplicates: the two parts of one film, a remake, another cut,
		// a sample, a file the last scan did not find, a single film.
		{path: "Blood Simple [1984]/Blood Simple [1984] [Cd1].avi", size: 700},
		{path: "Blood Simple [1984]/Blood Simple [1984] [Cd2].avi", size: 700},
		{path: "The Thing (1982)/The Thing (1982).mkv", size: 800},
		{path: "The Thing (2011)/The Thing (2011).mkv", size: 800},
		{path: "Brazil (1985)/Brazil.1985.Directors.Cut.mkv", size: 800},
		{path: "Brazil (1985)/Brazil.1985.mkv", size: 800},
		{path: "Alien (1979)/Alien (1979).mkv", size: 800},
		{path: "Alien (1979)/Sample/alien.1979.sample.mkv", size: 8, class: "sample"},
		{path: "Ronin (1998)/Ronin (1998).mkv", size: 800},
		{path: "Ronin.1998.720p/Ronin.1998.720p.mkv", size: 400, missing: true},
		{path: "Solo (2018)/Solo (2018).mkv", size: 800},
	})
	groups := list(t, db, KindTitle)
	if len(groups) != 2 {
		for _, g := range groups {
			t.Logf("group %q: %d members", g.Key, len(g.Members))
		}
		t.Fatalf("got %d groups; want Glass and Heat", len(groups))
	}
	// Largest saving first.
	glass, heat := groups[1], groups[0]
	if heat.Title != "Heat" || glass.Title != "Glass" || glass.Year != 2019 {
		t.Fatalf("groups = %q, %q", groups[0].Title, groups[1].Title)
	}

	// Resolution decides before bitrate.
	if path, reason := keeper(t, glass); path != "Glass (2019) [BluRay] [1080p]/Glass.2019.1080p.BluRay.mp4" || reason != ReasonResolution {
		t.Errorf("Glass keeper = %q because %q", path, reason)
	}
	if glass.ReclaimableBytes != 1000 {
		t.Errorf("Glass reclaimable = %d; want the 720p copy's 1000", glass.ReclaimableBytes)
	}
	// The copy the app tracks is kept even though the other is better:
	// removing it would make the app go and fetch the film again.
	if path, reason := keeper(t, heat); path != "Heat (1995)/Heat (1995).mkv" || reason != ReasonTracked {
		t.Errorf("Heat keeper = %q because %q", path, reason)
	}
	if heat.ReclaimableBytes != 9000 {
		t.Errorf("Heat reclaimable = %d", heat.ReclaimableBytes)
	}
}

func TestList_Identical(t *testing.T) {
	db := seed(t, []file{
		// The same bytes under two names in two places.
		{path: "A (2000)/A (2000).mkv", size: 5000, hash: "aaaa", inode: 1},
		{path: "Unsorted/a.2000.mkv", size: 5000, hash: "aaaa", inode: 2},
		// Two names of ONE file (a hardlink): not a duplicate.
		{path: "B (2001)/B (2001).mkv", size: 6000, hash: "bbbb", inode: 7, nlink: 2},
		{path: "Links/b.mkv", size: 6000, hash: "bbbb", inode: 7, nlink: 2},
		// Same size, different bytes.
		{path: "C (2002)/C (2002).mkv", size: 7000, hash: "cccc"},
		{path: "D (2003)/D (2003).mkv", size: 7000, hash: "dddd"},
		// Not fingerprinted yet: never matched on size alone.
		{path: "E (2004)/E (2004).mkv", size: 8000},
		{path: "F (2005)/F (2005).mkv", size: 8000},
		// A copy that is also linked from the download folder (3 names,
		// 2 of them here), and a plain copy of the same bytes.
		{path: "G (2006)/G (2006).mkv", size: 9000, hash: "gggg", inode: 20, nlink: 3},
		{path: "G (2006)/G copy.mkv", size: 9000, hash: "gggg", inode: 20, nlink: 3},
		{path: "Other/g.mkv", size: 9000, hash: "gggg", inode: 21},
	})
	groups := list(t, db, KindIdentical)
	if len(groups) != 2 {
		t.Fatalf("got %d groups; want A and G", len(groups))
	}
	g, a := groups[0], groups[1]
	if len(a.Members) != 2 || a.ReclaimableBytes != 5000 {
		t.Errorf("A: %d members, %d reclaimable", len(a.Members), a.ReclaimableBytes)
	}
	if _, reason := keeper(t, a); reason != ReasonFirst {
		t.Errorf("A keeper reason = %q; nothing tells the two apart", reason)
	}
	if len(g.Members) != 2 || len(g.Members[0].Linked) != 1 {
		t.Fatalf("G: members = %+v", g.Members)
	}
	// The one still linked from outside is kept: removing it frees nothing.
	if path, reason := keeper(t, g); path != "G (2006)/G (2006).mkv" || reason != ReasonLinked {
		t.Errorf("G keeper = %q because %q", path, reason)
	}
	if g.ReclaimableBytes != 9000 {
		t.Errorf("G reclaimable = %d", g.ReclaimableBytes)
	}
}

func TestIgnore(t *testing.T) {
	db := seed(t, []file{
		{path: "Glass (2019)/Glass.2019.1080p.mkv", size: 2000},
		{path: "Glass.2019.720p/Glass.2019.720p.mkv", size: 1000},
	})
	ctx := context.Background()
	key := list(t, db, KindTitle)[0].Key
	if err := Ignore(ctx, db, KindTitle, key); err != nil {
		t.Fatal(err)
	}
	if err := Ignore(ctx, db, KindTitle, key); err != nil {
		t.Errorf("ignoring twice: %v", err)
	}
	if g := list(t, db, KindTitle); len(g) != 0 {
		t.Errorf("an ignored group is still listed")
	}
	all, err := List(ctx, db, KindTitle, true)
	if err != nil || len(all) != 1 || !all[0].Ignored {
		t.Errorf("with ignored: %+v, %v", all, err)
	}
	if err := Unignore(ctx, db, KindTitle, key); err != nil {
		t.Fatal(err)
	}
	if g := list(t, db, KindTitle); len(g) != 1 || g[0].Ignored {
		t.Errorf("after unignore: %+v", g)
	}
	if err := Ignore(ctx, db, "remux", key); err != ErrBadKind {
		t.Errorf("unknown kind: %v", err)
	}
	if _, err := List(ctx, db, "remux", false); err != ErrBadKind {
		t.Errorf("unknown kind: %v", err)
	}
}

func TestRefreshKeys_WritesOnlyWhatChanged(t *testing.T) {
	db := seed(t, []file{{path: "Glass (2019)/Glass.2019.1080p.mkv", size: 1}})
	n, err := RefreshKeys(context.Background(), db)
	if err != nil || n != 0 {
		t.Errorf("second run changed %d rows, %v; want 0", n, err)
	}
	// The app starts tracking the file under its own title.
	if _, err := db.Exec(`UPDATE files SET owner_state = 'tracked', owner_title = 'Glass', owner_year = 2019`); err != nil {
		t.Fatal(err)
	}
	if n, _ := RefreshKeys(context.Background(), db); n != 0 {
		t.Errorf("same title from the app: changed %d rows; want 0", n)
	}
	if _, err := db.Exec(`UPDATE files SET owner_title = 'Glass Onion', owner_year = 2022`); err != nil {
		t.Fatal(err)
	}
	if n, _ := RefreshKeys(context.Background(), db); n != 1 {
		t.Errorf("a different title from the app: changed %d rows; want 1", n)
	}
}

// Two series with one name are not copies of each other. An episode's
// key has no year, so the report tells them apart by the year.
func TestList_RemakesOfASeriesAreNotGrouped(t *testing.T) {
	db := seed(t, []file{
		{path: "Doctor Who (1963)/Season 01/Doctor.Who.S01E01.mkv", size: 300},
		{path: "Doctor Who (2005)/Season 01/Doctor.Who.2005.S01E01.1080p.mkv", size: 900},
		// A second copy of the 2005 episode is still a duplicate of it.
		{path: "Doctor.Who.2005.S01E01.720p/Doctor.Who.2005.S01E01.720p.mkv", size: 500},
		// No year anywhere: it could be either series, so it is left out.
		{path: "unsorted/Doctor.Who.S01E01.avi", size: 100},
		// One series, with and without the year in the name: still grouped.
		{path: "Andor (2022)/Season 01/Andor - S01E01.mkv", size: 800},
		{path: "downloads/Andor.S01E01.720p.mkv", size: 400},
	})
	groups := list(t, db, KindTitle)
	got := map[string]int{}
	for _, g := range groups {
		got[g.Key] = len(g.Members)
	}
	want := map[string]int{"e|doctorwho|s1e1|2005": 2, "e|andor|s1e1": 2}
	if len(got) != len(want) {
		t.Fatalf("groups = %v; want %v", got, want)
	}
	for k, n := range want {
		if got[k] != n {
			t.Errorf("groups = %v; want %v", got, want)
		}
	}
}

// A file the last scan did not find is not offered as a copy of
// anything, by name or by content: the bytes may be gone.
func TestList_IdenticalLeavesOutMissingFiles(t *testing.T) {
	db := seed(t, []file{
		{path: "A (2000)/A (2000).mkv", size: 5000, hash: "aaaa", inode: 1},
		{path: "Unsorted/a.2000.mkv", size: 5000, hash: "aaaa", inode: 2, missing: true},
		// Three copies, one of them missing: the other two still pair.
		{path: "B (2001)/B (2001).mkv", size: 6000, hash: "bbbb", inode: 3},
		{path: "Unsorted/b.mkv", size: 6000, hash: "bbbb", inode: 4},
		{path: "Old/b.mkv", size: 6000, hash: "bbbb", inode: 5, missing: true},
	})
	groups := list(t, db, KindIdentical)
	if len(groups) != 1 || len(groups[0].Members) != 2 {
		t.Fatalf("groups = %+v; want only B, with its two present copies", groups)
	}
	for _, m := range groups[0].Members {
		if m.File.MissingSince != nil || m.File.SizeBytes != 6000 {
			t.Errorf("member %s: missing or not a copy of B", m.File.Path)
		}
	}
}
