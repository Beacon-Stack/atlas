// Package findings lists what in the libraries needs a look, from what
// Atlas already has on record: files that could not be read, empty
// files, files the last scan did not find, things an app tracks that
// are not on disk, and folders with clutter in them. It reads the
// database only and is worked out on each request; nothing is stored.
package findings

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"strings"

	"github.com/beacon-stack/atlas/internal/core/classify"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

// Kinds of finding, in the order a person would deal with them.
const (
	Unreadable        = "unreadable"          // ffprobe could not read the video
	ZeroLength        = "zero_length"         // the file is empty
	Missing           = "missing"             // the last scan did not find the file
	RecordWithoutFile = "record_without_file" // an app tracks a path with no file
	Leftovers         = "leftovers"           // a folder with clutter in it
)

// Kinds lists every kind, in order.
var Kinds = []string{Unreadable, ZeroLength, Missing, RecordWithoutFile, Leftovers}

// Finding is one thing that needs a look.
type Finding struct {
	Kind      string
	LibraryID string
	// FileID is the file to open: the file itself, or for Leftovers a
	// tracked video in the folder, from whose page its app can be asked
	// to clean up. Empty when there is no such file.
	FileID string
	// Path is the file's path; for Leftovers the folder's, relative to
	// its library.
	Path string
	// Detail says more: ffprobe's reason, since when a file is missing,
	// the title an app tracks.
	Detail string
	// Files and Bytes: the file and its size, or for Leftovers the
	// clutter in the folder.
	Files int64
	Bytes int64
}

// Group is the findings of one kind.
type Group struct {
	Kind  string
	Total int       // all of them
	Items []Finding // the first Limit
}

// Report is every kind that has findings.
type Report struct {
	Total  int
	Groups []Group
	// Unsure names the sources left out of RecordWithoutFile because
	// "no file" could not be told from "not scanned": see List.
	Unsure []string
}

// Limit is the most findings of one kind a Report carries.
const Limit = 500

// List returns the findings in one library, or with an empty id in all.
//
// A record without a file is reported only for a library that has been
// scanned without an error and whose app's file list was read. A share
// that is away, or a scan held back, would otherwise list every title
// as lost. Sources left out for that reason are named in Unsure.
func List(ctx context.Context, db *sql.DB, libraryID string) (Report, error) {
	q := dbgen.New(db)
	by := map[string][]Finding{}

	videos, err := q.ListVideosForFindings(ctx, libraryID)
	if err != nil {
		return Report{}, fmt.Errorf("listing videos: %w", err)
	}
	for _, v := range videos {
		f := Finding{LibraryID: v.LibraryID, FileID: v.ID, Path: v.Path, Files: 1, Bytes: v.SizeBytes}
		// One kind per file, the most telling first: a file that is
		// gone is not also unreadable.
		switch {
		case v.MissingSince != nil:
			f.Kind, f.Detail = Missing, *v.MissingSince
		case v.SizeBytes == 0:
			f.Kind = ZeroLength
		default:
			f.Kind, f.Detail = Unreadable, v.ProbeError
		}
		by[f.Kind] = append(by[f.Kind], f)
	}

	libs, err := q.ListLibraries(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("listing libraries: %w", err)
	}
	sources, err := q.ListSources(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("listing sources: %w", err)
	}
	synced := map[string]dbgen.Source{}
	for _, s := range sources {
		synced[s.ID] = s
	}
	records, err := q.ListRecordsWithoutFile(ctx)
	if err != nil {
		return Report{}, fmt.Errorf("listing records without a file: %w", err)
	}
	unsure := map[string]bool{}
	for _, r := range records {
		lib := libraryOf(libs, r.SourceID, r.Path)
		if lib == nil || (libraryID != "" && lib.ID != libraryID) {
			continue
		}
		src := synced[r.SourceID]
		if src.RecordsSyncedAt == nil || src.RecordsError != "" || lib.LastScanAt == nil || lib.LastScanError != "" {
			unsure[src.Name] = true
			continue
		}
		detail := r.Title
		if r.Year > 0 {
			detail = fmt.Sprintf("%s (%d)", r.Title, r.Year)
		}
		if r.Season != nil && r.Episode != nil {
			detail = fmt.Sprintf("%s · S%02dE%02d", r.Title, *r.Season, *r.Episode)
		}
		by[RecordWithoutFile] = append(by[RecordWithoutFile], Finding{
			Kind: RecordWithoutFile, LibraryID: lib.ID, Path: r.Path, Detail: detail, Files: 1,
		})
	}

	rows, err := q.ListFilesForLeftovers(ctx, libraryID)
	if err != nil {
		return Report{}, fmt.Errorf("listing leftovers: %w", err)
	}
	type folder struct{ lib, name string }
	clutter := map[folder]*Finding{}
	tracked := map[folder]string{}
	for _, r := range rows {
		parts := strings.Split(r.RelPath, "/")
		if len(parts) < 2 {
			continue // loose in the library: no folder to clean up
		}
		key := folder{r.LibraryID, parts[0]}
		if r.Class == classify.Video {
			// A clean-up is asked from a video lying directly in the
			// folder, as cleanup.Candidates requires.
			if len(parts) == 2 && tracked[key] == "" {
				tracked[key] = r.ID
			}
			continue
		}
		if classify.JunkKind(r.RelPath, r.Class) == "" || r.OwnerState == "tracked" {
			continue
		}
		f := clutter[key]
		if f == nil {
			f = &Finding{Kind: Leftovers, LibraryID: r.LibraryID, Path: parts[0]}
			clutter[key] = f
		}
		f.Files++
		if r.Nlink <= 1 {
			f.Bytes += r.SizeBytes // a linked file's space is not freed
		}
	}
	for key, f := range clutter {
		f.FileID = tracked[key]
		by[Leftovers] = append(by[Leftovers], *f)
	}
	// The folders with the most to gain first.
	sort.Slice(by[Leftovers], func(i, j int) bool {
		a, b := by[Leftovers][i], by[Leftovers][j]
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		return a.Path < b.Path
	})

	var rep Report
	for _, kind := range Kinds {
		items := by[kind]
		if len(items) == 0 {
			continue
		}
		g := Group{Kind: kind, Total: len(items), Items: items}
		if len(g.Items) > Limit {
			g.Items = g.Items[:Limit]
		}
		rep.Total += g.Total
		rep.Groups = append(rep.Groups, g)
	}
	for name := range unsure {
		rep.Unsure = append(rep.Unsure, name)
	}
	sort.Strings(rep.Unsure)
	return rep, nil
}

// libraryOf returns the library of the source that holds path.
func libraryOf(libs []dbgen.Library, sourceID, path string) *dbgen.Library {
	for i := range libs {
		if libs[i].SourceID == sourceID && strings.HasPrefix(path, strings.TrimRight(libs[i].RootPath, "/")+"/") {
			return &libs[i]
		}
	}
	return nil
}
