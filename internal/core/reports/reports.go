// Package reports adds up what the inventory holds. It reads the
// database only, never the disk.
package reports

import (
	"cmp"
	"context"
	"database/sql"
	"maps"
	"slices"
	"strings"

	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

// largestFolders is how many folders the space report names.
const largestFolders = 25

// Slice is the files that share one value, and their combined size.
type Slice struct {
	// Value is as stored ("2160p", "hevc"). Empty means not known: the
	// video has not been read, or could not be.
	Value string
	Files int64
	Bytes int64
}

// AudioSlice is the videos whose main audio track is of one format.
type AudioSlice struct {
	Codec string
	// Profile is set for DTS only, where it says which DTS it is.
	Profile string
	Atmos   bool
	Files   int64
	Bytes   int64
}

// FolderSlice is one folder directly inside a library.
type FolderSlice struct {
	LibraryID string
	Name      string
	Files     int64
	Bytes     int64
}

// Space says where the disk space goes. Files the last scan did not find
// are left out, and a file with several names is counted once.
type Space struct {
	Files int64
	Bytes int64
	// OtherNames counts the names left out because they are another name
	// (a hard link) of a file already counted.
	OtherNames int64

	// Every file.
	Libraries []Slice // Value is the library id
	Classes   []Slice

	// Videos only (class "video").
	Owners      []Slice // "tracked", "untracked", or "" when not compared
	Resolutions []Slice
	VideoCodecs []Slice
	HDR         []Slice // "sdr" for a video read and found to have none
	Containers  []Slice
	Audio       []AudioSlice

	// Folders is the largest folders directly inside a library, largest
	// first.
	Folders []FolderSlice
}

// SpaceReport adds up the files of one library, or of all when libraryID
// is empty. Each list is ordered largest first.
func SpaceReport(ctx context.Context, db *sql.DB, libraryID string) (Space, error) {
	rows, err := dbgen.New(db).ListFilesForSpaceReport(ctx, libraryID)
	if err != nil {
		return Space{}, err
	}

	// Several names of one file hold its bytes once, so only the name
	// that sorts first is counted. Names are matched as the duplicates
	// report matches them: same inode number and same size.
	type link struct{ inode, size int64 }
	first := map[link]int{}
	for i, r := range rows {
		if r.Nlink <= 1 || r.Inode == 0 {
			continue
		}
		k := link{r.Inode, r.SizeBytes}
		if j, ok := first[k]; !ok || r.Path < rows[j].Path {
			first[k] = i
		}
	}

	type folder struct{ library, name string }
	type audio struct {
		codec, profile string
		atmos          bool
	}
	var s Space
	libraries, classes, owners := map[string]Slice{}, map[string]Slice{}, map[string]Slice{}
	resolutions, codecs, hdr, containers := map[string]Slice{}, map[string]Slice{}, map[string]Slice{}, map[string]Slice{}
	audios := map[audio]AudioSlice{}
	folders := map[folder]FolderSlice{}
	add := func(m map[string]Slice, value string, size int64) {
		x := m[value]
		x.Value, x.Files, x.Bytes = value, x.Files+1, x.Bytes+size
		m[value] = x
	}
	for i, r := range rows {
		if r.Nlink > 1 && r.Inode != 0 && first[link{r.Inode, r.SizeBytes}] != i {
			s.OtherNames++
			continue
		}
		s.Files++
		s.Bytes += r.SizeBytes
		add(libraries, r.LibraryID, r.SizeBytes)
		add(classes, r.Class, r.SizeBytes)
		// A file directly in the library folder is in no folder.
		if name, _, ok := strings.Cut(r.RelPath, "/"); ok && name != "" {
			k := folder{r.LibraryID, name}
			x := folders[k]
			x.LibraryID, x.Name, x.Files, x.Bytes = r.LibraryID, name, x.Files+1, x.Bytes+r.SizeBytes
			folders[k] = x
		}
		if r.Class != "video" {
			continue
		}
		add(owners, r.OwnerState, r.SizeBytes)
		// Details are known only for a video that was read.
		if r.ProbeState != "ok" {
			r.Resolution, r.VideoCodec, r.Hdr, r.Container = "", "", "", ""
			r.AudioCodec, r.AudioProfile, r.Atmos = "", "", 0
		} else if r.Hdr == "" && r.VideoCodec != "" {
			r.Hdr = "sdr"
		}
		add(resolutions, r.Resolution, r.SizeBytes)
		add(codecs, r.VideoCodec, r.SizeBytes)
		add(hdr, r.Hdr, r.SizeBytes)
		add(containers, r.Container, r.SizeBytes)
		// The stored flag says some track of the file carries Atmos, not
		// that the main one does. Only these two codecs can carry it, so
		// a main track of another codec is not called Atmos.
		k := audio{codec: r.AudioCodec, atmos: r.Atmos == 1 && (r.AudioCodec == "truehd" || r.AudioCodec == "eac3")}
		if r.AudioCodec == "dts" {
			k.profile = r.AudioProfile
		}
		x := audios[k]
		x.Codec, x.Profile, x.Atmos, x.Files, x.Bytes = k.codec, k.profile, k.atmos, x.Files+1, x.Bytes+r.SizeBytes
		audios[k] = x
	}

	sorted := func(m map[string]Slice) []Slice {
		return slices.SortedFunc(maps.Values(m), func(a, b Slice) int {
			return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Value, b.Value))
		})
	}
	s.Libraries, s.Classes, s.Owners = sorted(libraries), sorted(classes), sorted(owners)
	s.Resolutions, s.VideoCodecs, s.HDR, s.Containers = sorted(resolutions), sorted(codecs), sorted(hdr), sorted(containers)
	s.Audio = slices.SortedFunc(maps.Values(audios), func(a, b AudioSlice) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Codec, b.Codec), cmp.Compare(a.Profile, b.Profile))
	})
	s.Folders = slices.SortedFunc(maps.Values(folders), func(a, b FolderSlice) int {
		return cmp.Or(cmp.Compare(b.Bytes, a.Bytes), cmp.Compare(a.Name, b.Name), cmp.Compare(a.LibraryID, b.LibraryID))
	})
	if len(s.Folders) > largestFolders {
		s.Folders = s.Folders[:largestFolders]
	}
	return s, nil
}
