package reports

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"testing"

	"github.com/beacon-stack/atlas/internal/testutil"
)

type row struct {
	id, lib, rel, class string
	size                int64
	missing             bool
	inode, nlink        int64
	// probe: "" not read, "ok", "failed"
	probe, res, vcodec, hdr, container, acodec, aprofile string
	atmos                                                int
	owner                                                string
}

func seed(t *testing.T, rows []row) *sql.DB {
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
	for _, r := range rows {
		var missing any
		if r.missing {
			missing = now
		}
		if r.nlink == 0 {
			r.nlink = 1
		}
		exec(`INSERT INTO files (id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, inode, nlink,
		        first_seen_at, last_seen_at, missing_since, probe_state, resolution, video_codec, hdr, container,
		        audio_codec, audio_profile, atmos, owner_state)
		      VALUES (?, ?, ?, ?, '', ?, '.mkv', ?, ?, 0, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			r.id, r.lib, "/"+r.lib+"/"+r.rel, r.rel, r.rel, r.class, r.size, r.inode, r.nlink, now, now, missing,
			r.probe, r.res, r.vcodec, r.hdr, r.container, r.acodec, r.aprofile, r.atmos, r.owner)
	}
	return db
}

func show(l []Slice) string {
	s := ""
	for _, x := range l {
		s += fmt.Sprintf("%s=%d/%d ", x.Value, x.Files, x.Bytes)
	}
	return s
}

func TestSpaceReport(t *testing.T) {
	db := seed(t, []row{
		{id: "a", lib: "l1", rel: "Heat (1995)/Heat.mkv", class: "video", size: 800, probe: "ok", res: "2160p",
			vcodec: "hevc", hdr: "dv", container: "matroska", acodec: "truehd", atmos: 1, owner: "tracked"},
		{id: "b", lib: "l1", rel: "Heat (1995)/Heat.srt", class: "subtitle", size: 1},
		{id: "c", lib: "l1", rel: "Ronin (1998)/Ronin.mkv", class: "video", size: 300, probe: "ok", res: "1080p",
			vcodec: "h264", container: "matroska", acodec: "dts", aprofile: "DTS-HD MA", owner: "untracked"},
		{id: "d", lib: "l1", rel: "Ronin (1998)/Ronin.cd2.mkv", class: "video", size: 200, probe: "ok", res: "1080p",
			vcodec: "h264", container: "matroska", acodec: "dts", aprofile: "DTS", owner: "untracked"},
		// Could not be read: its size counts, its details are not known.
		{id: "e", lib: "l1", rel: "Broken/Broken.mkv", class: "video", size: 50, probe: "failed", owner: "untracked"},
		// Not found by the last scan: left out everywhere.
		{id: "f", lib: "l1", rel: "Gone/Gone.mkv", class: "video", size: 9000, missing: true, probe: "ok", res: "2160p",
			vcodec: "hevc", container: "matroska", acodec: "aac"},
		// Directly in the library folder: in no folder. Its Atmos is on
		// another track: AAC, the main one, cannot carry it.
		{id: "g", lib: "l2", rel: "Loose.mkv", class: "video", size: 100, probe: "ok", res: "720p", vcodec: "h264",
			container: "mov", acodec: "aac", atmos: 1, owner: "tracked"},
	})
	s, err := SpaceReport(context.Background(), db, "")
	if err != nil {
		t.Fatal(err)
	}
	// The subtitle file is not counted anywhere.
	if s.Files != 5 || s.Bytes != 1450 || s.OtherNames != 0 {
		t.Errorf("total = %d files, %d bytes, %d other names; want 5, 1450, 0", s.Files, s.Bytes, s.OtherNames)
	}
	for _, c := range []struct {
		name string
		got  []Slice
		want string
	}{
		{"libraries", s.Libraries, "l1=4/1350 l2=1/100 "},
		{"classes", s.Classes, "video=5/1450 "},
		{"owners", s.Owners, "tracked=2/900 untracked=3/550 "},
		{"resolutions", s.Resolutions, "2160p=1/800 1080p=2/500 720p=1/100 =1/50 "},
		{"video codecs", s.VideoCodecs, "hevc=1/800 h264=3/600 =1/50 "},
		{"hdr", s.HDR, "dv=1/800 sdr=3/600 =1/50 "},
		{"containers", s.Containers, "matroska=3/1300 mov=1/100 =1/50 "},
	} {
		if got := show(c.got); got != c.want {
			t.Errorf("%s = %q, want %q", c.name, got, c.want)
		}
	}
	wantAudio := []AudioSlice{
		{Codec: "truehd", Atmos: true, Files: 1, Bytes: 800},
		{Codec: "dts", Profile: "DTS-HD MA", Files: 1, Bytes: 300},
		{Codec: "dts", Profile: "DTS", Files: 1, Bytes: 200},
		{Codec: "aac", Files: 1, Bytes: 100},
		{Files: 1, Bytes: 50},
	}
	if !reflect.DeepEqual(s.Audio, wantAudio) {
		t.Errorf("audio = %+v, want %+v", s.Audio, wantAudio)
	}
	wantFolders := []FolderSlice{
		{LibraryID: "l1", Name: "Heat (1995)", Files: 1, Bytes: 800},
		{LibraryID: "l1", Name: "Ronin (1998)", Files: 2, Bytes: 500},
		{LibraryID: "l1", Name: "Broken", Files: 1, Bytes: 50},
	}
	if !reflect.DeepEqual(s.Folders, wantFolders) {
		t.Errorf("folders = %+v, want %+v", s.Folders, wantFolders)
	}
}

func TestSpaceReport_OneLibrary(t *testing.T) {
	db := seed(t, []row{
		{id: "a", lib: "l1", rel: "A/a.mkv", class: "video", size: 800},
		{id: "b", lib: "l2", rel: "B/b.mkv", class: "video", size: 100},
	})
	s, err := SpaceReport(context.Background(), db, "l2")
	if err != nil {
		t.Fatal(err)
	}
	if s.Files != 1 || s.Bytes != 100 || show(s.Libraries) != "l2=1/100 " || len(s.Folders) != 1 || s.Folders[0].Name != "B" {
		t.Errorf("got %+v", s)
	}
}

// Several names of one file hold its bytes once. Counting each name would
// report more space in use than the disk has.
func TestSpaceReport_HardLinksAreCountedOnce(t *testing.T) {
	db := seed(t, []row{
		{id: "a", lib: "l1", rel: "A/a.mkv", class: "video", size: 800, inode: 7, nlink: 3},
		{id: "b", lib: "l1", rel: "A/again.mkv", class: "video", size: 800, inode: 7, nlink: 3},
		{id: "c", lib: "l2", rel: "C/third.mkv", class: "video", size: 800, inode: 7, nlink: 3},
		// Linked from outside the libraries only: one name here.
		{id: "d", lib: "l1", rel: "D/d.mkv", class: "video", size: 500, inode: 8, nlink: 2},
		// Same inode number but another size: a different file (inode
		// numbers repeat across disks).
		{id: "e", lib: "l2", rel: "E/e.mkv", class: "video", size: 30, inode: 7, nlink: 2},
		// A name the last scan did not find does not stand for the file.
		{id: "f", lib: "l1", rel: "0/first.mkv", class: "video", size: 800, inode: 7, nlink: 3, missing: true},
	})
	ctx := context.Background()
	s, err := SpaceReport(ctx, db, "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Files != 3 || s.Bytes != 1330 || s.OtherNames != 2 {
		t.Errorf("all: %d files, %d bytes, %d other names; want 3, 1330, 2", s.Files, s.Bytes, s.OtherNames)
	}
	if got := show(s.Libraries); got != "l1=2/1300 l2=1/30 " {
		t.Errorf("libraries = %q", got)
	}
	// Seen alone, a library still holds the file whose first name is in
	// another library.
	s, err = SpaceReport(ctx, db, "l2")
	if err != nil {
		t.Fatal(err)
	}
	if s.Files != 2 || s.Bytes != 830 || s.OtherNames != 0 {
		t.Errorf("l2: %d files, %d bytes, %d other names; want 2, 830, 0", s.Files, s.Bytes, s.OtherNames)
	}
}

func TestSpaceReport_Empty(t *testing.T) {
	s, err := SpaceReport(context.Background(), seed(t, nil), "")
	if err != nil {
		t.Fatal(err)
	}
	if s.Files != 0 || s.Bytes != 0 || len(s.Libraries) != 0 || len(s.Folders) != 0 {
		t.Errorf("got %+v", s)
	}
}
