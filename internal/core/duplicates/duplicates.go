// Package duplicates finds videos that are the same thing more than
// once: the same title in several files, and files with the same bytes.
// It only reports; it changes no file.
package duplicates

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/beacon-stack/atlas/internal/core/browse"
	"github.com/beacon-stack/atlas/internal/core/nameparse"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

// Kinds of duplicate group.
const (
	KindTitle     = "title"     // the same movie cut, or the same episode
	KindIdentical = "identical" // the same size and sampled fingerprint
)

// ErrBadKind is returned for an unknown kind.
var ErrBadKind = errors.New("unknown kind of duplicate")

// Why a member is the suggested keeper.
const (
	ReasonTracked    = "tracked"    // the owning app tracks this one and not the others
	ReasonResolution = "resolution" // highest resolution
	ReasonHDR        = "hdr"        // the only one with HDR
	ReasonBitrate    = "bitrate"    // highest bitrate
	ReasonSize       = "size"       // largest
	ReasonLinked     = "linked"     // also linked from elsewhere, so removing it frees nothing
	ReasonFirst      = "first"      // nothing tells them apart; first by path
)

// Member is one file of a group. Names of the same file on disk
// (hardlinks) are one member: Linked holds the other paths.
type Member struct {
	File   browse.File
	Linked []string
	Keeper bool
	// Reason says why this member is the keeper; empty for the others.
	Reason string
}

// Group is a set of files that are the same thing.
type Group struct {
	Kind    string
	Key     string
	Title   string
	Year    int64
	Season  *int64
	Episode *int64
	Edition string
	Part    int64
	Members []Member
	// ReclaimableBytes is what removing every member but the keeper
	// would free. A member that is also linked from outside the group
	// frees nothing and is not counted.
	ReclaimableBytes int64
	Ignored          bool
}

// RefreshKeys works out the title key of every video: from the owning
// app's record when the file is tracked, else from its name. It writes
// only rows whose key changed.
func RefreshKeys(ctx context.Context, db *sql.DB) (changed int, err error) {
	q := dbgen.New(db)
	rows, err := q.ListFilesForKeys(ctx)
	if err != nil {
		return 0, err
	}
	var updates []dbgen.SetFileTitleKeyParams
	for _, r := range rows {
		parsed := nameparse.Parse(r.RelPath)
		title, year, season, episode := parsed.Title, parsed.Year, parsed.Season, parsed.Episode
		if r.OwnerState == "tracked" && r.OwnerTitle != "" {
			title, year = r.OwnerTitle, int(r.OwnerYear)
			season, episode = toInt(r.Season), toInt(r.Episode)
		}
		key := nameparse.Key(title, year, season, episode, parsed.Edition, parsed.Part)
		p := dbgen.SetFileTitleKeyParams{
			TitleKey: key, ParsedTitle: parsed.Title, ParsedYear: int64(parsed.Year),
			Edition: parsed.Edition, Part: int64(parsed.Part), ID: r.ID,
		}
		if r.TitleKey != p.TitleKey || r.ParsedTitle != p.ParsedTitle || r.ParsedYear != p.ParsedYear ||
			r.Edition != p.Edition || r.Part != p.Part {
			updates = append(updates, p)
		}
	}
	// Short transactions: the database has one connection.
	for start := 0; start < len(updates); start += 200 {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return changed, err
		}
		qtx := q.WithTx(tx)
		end := min(start+200, len(updates))
		for _, p := range updates[start:end] {
			if err := qtx.SetFileTitleKey(ctx, p); err != nil {
				_ = tx.Rollback()
				return changed, err
			}
		}
		if err := tx.Commit(); err != nil {
			return changed, err
		}
		changed += end - start
	}
	return changed, nil
}

func toInt(n *int64) *int {
	if n == nil {
		return nil
	}
	v := int(*n)
	return &v
}

// Fixed queries: every video whose key (or size and fingerprint) is
// shared with another.
var listSQL = map[string]string{
	KindTitle: `SELECT ` + browse.Columns + ` FROM files
		WHERE class = 'video' AND missing_since IS NULL AND title_key <> ''
		  AND title_key IN (SELECT title_key FROM files
			WHERE class = 'video' AND missing_since IS NULL AND title_key <> ''
			GROUP BY title_key HAVING COUNT(*) > 1)
		ORDER BY title_key, path`,
	KindIdentical: `SELECT ` + browse.Columns + ` FROM files
		WHERE class = 'video' AND missing_since IS NULL AND sample_hash <> ''
		  AND (size_bytes, sample_hash) IN (SELECT size_bytes, sample_hash FROM files
			WHERE class = 'video' AND missing_since IS NULL AND sample_hash <> ''
			GROUP BY size_bytes, sample_hash HAVING COUNT(*) > 1)
		ORDER BY size_bytes DESC, sample_hash, path`,
}

// List returns the groups of one kind, largest saving first. Ignored
// groups are left out unless includeIgnored is set.
func List(ctx context.Context, db *sql.DB, kind string, includeIgnored bool) ([]Group, error) {
	query, ok := listSQL[kind]
	if !ok {
		return nil, ErrBadKind
	}
	ignores, err := dbgen.New(db).ListDuplicateIgnores(ctx)
	if err != nil {
		return nil, err
	}
	ignored := map[string]bool{}
	for _, i := range ignores {
		if i.Kind == kind {
			ignored[i.Key] = true
		}
	}

	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byKey := map[string][]browse.File{}
	var order []string
	for rows.Next() {
		f, err := browse.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		key := f.TitleKey
		if kind == KindIdentical {
			key = strconv.FormatInt(f.SizeBytes, 10) + ":" + f.SampleHash
		}
		if _, seen := byKey[key]; !seen {
			order = append(order, key)
		}
		byKey[key] = append(byKey[key], f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if kind == KindTitle {
		order = splitRemakes(order, byKey)
	}

	var groups []Group
	for _, key := range order {
		if ignored[key] && !includeIgnored {
			continue
		}
		members := collapseLinks(byKey[key])
		// Several names of one file are not duplicates.
		if len(members) < 2 {
			continue
		}
		g := Group{Kind: kind, Key: key, Members: members, Ignored: ignored[key]}
		describe(&g)
		pickKeeper(&g)
		groups = append(groups, g)
	}
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].ReclaimableBytes > groups[j].ReclaimableBytes })
	return groups, nil
}

// splitRemakes divides a group of episodes that holds more than one
// series of the same name ("Doctor Who" of 1963 and of 2005) into one
// group per year, under the key with the year added. An episode's key
// has no year, so only this keeps a remake from being reported as a
// copy. In such a group a file whose year is not known could belong to
// either series and is left out. Groups with one year, or none, stay as
// they are. It returns the new order of keys and changes byKey to match.
func splitRemakes(order []string, byKey map[string][]browse.File) []string {
	yearOf := func(f browse.File) int64 {
		if f.OwnerState == "tracked" && f.OwnerTitle != "" {
			return f.OwnerYear
		}
		return f.ParsedYear
	}
	var out []string
	for _, key := range order {
		files := byKey[key]
		years := map[int64]bool{}
		for _, f := range files {
			if y := yearOf(f); y != 0 {
				years[y] = true
			}
		}
		if !strings.HasPrefix(key, "e|") || len(years) < 2 {
			out = append(out, key)
			continue
		}
		delete(byKey, key)
		for _, f := range files {
			y := yearOf(f)
			if y == 0 {
				continue
			}
			sub := key + "|" + strconv.FormatInt(y, 10)
			if _, seen := byKey[sub]; !seen {
				out = append(out, sub)
			}
			byKey[sub] = append(byKey[sub], f)
		}
	}
	return out
}

// collapseLinks merges names of the same file on disk into one member.
func collapseLinks(files []browse.File) []Member {
	var out []Member
	at := map[string]int{}
	for _, f := range files {
		if f.Inode != 0 && f.Nlink > 1 {
			id := fmt.Sprintf("%d:%d", f.Inode, f.SizeBytes)
			if i, ok := at[id]; ok {
				out[i].Linked = append(out[i].Linked, f.Path)
				continue
			}
			at[id] = len(out)
		}
		out = append(out, Member{File: f})
	}
	return out
}

// describe names the group after what its files are: the owning app's
// title when one of them is tracked, else the title in the file name.
func describe(g *Group) {
	first := g.Members[0].File
	g.Title, g.Year = first.ParsedTitle, first.ParsedYear
	g.Edition, g.Part = first.Edition, first.Part
	// File names differ in case ("the.predator" and "The.Predator");
	// prefer a spelling that has capitals.
	for _, m := range g.Members {
		if t := m.File.ParsedTitle; t != strings.ToLower(t) {
			g.Title = t
			break
		}
	}
	for _, m := range g.Members {
		if f := m.File; f.OwnerState == "tracked" && f.OwnerTitle != "" {
			g.Title, g.Year, g.Season, g.Episode = f.OwnerTitle, f.OwnerYear, f.Season, f.Episode
			return
		}
	}
	// Untracked episodes carry their numbers only in the key; read them
	// back from the name.
	if p := nameparse.Parse(first.RelPath); p.Season != nil && p.Episode != nil {
		s, e := int64(*p.Season), int64(*p.Episode)
		g.Season, g.Episode = &s, &e
	}
}

var resolutionRank = map[string]int{"SD": 1, "480p": 2, "576p": 3, "720p": 4, "1080p": 5, "2160p": 6}

type criterion struct {
	reason string
	value  func(Member) int64
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

var (
	tracked = criterion{ReasonTracked, func(m Member) int64 { return b2i(m.File.OwnerState == "tracked") }}
	// Order matters: the first criterion on which one member stands
	// alone above the rest decides, and names the reason.
	titleCriteria = []criterion{
		tracked,
		{ReasonResolution, func(m Member) int64 { return int64(resolutionRank[m.File.Resolution]) }},
		{ReasonHDR, func(m Member) int64 { return b2i(m.File.HDR != "") }},
		{ReasonBitrate, func(m Member) int64 { return m.File.Bitrate }},
		{ReasonSize, func(m Member) int64 { return m.File.SizeBytes }},
	}
	// Identical files differ only in where they are.
	identicalCriteria = []criterion{
		tracked,
		{ReasonLinked, func(m Member) int64 { return b2i(m.File.Nlink > int64(1+len(m.Linked))) }},
	}
)

// pickKeeper marks the member worth keeping and adds up what removing
// the others would free. Members are compared criterion by criterion;
// those that lose on one are out of the running for the next.
func pickKeeper(g *Group) {
	criteria := titleCriteria
	if g.Kind == KindIdentical {
		criteria = identicalCriteria
	}
	running := make([]int, len(g.Members))
	for i := range running {
		running[i] = i
	}
	reason := ReasonFirst
	for _, c := range criteria {
		best := int64(-1)
		for _, i := range running {
			best = max(best, c.value(g.Members[i]))
		}
		var top []int
		for _, i := range running {
			if c.value(g.Members[i]) == best {
				top = append(top, i)
			}
		}
		if len(top) < len(running) && reason == ReasonFirst {
			reason = c.reason
		}
		running = top
		if len(running) == 1 {
			break
		}
	}
	keeper := running[0] // ties: first by path, the order they were read in
	g.Members[keeper].Keeper, g.Members[keeper].Reason = true, reason
	for i, m := range g.Members {
		// A file with a name outside this group stays on disk whatever
		// happens here.
		if i != keeper && m.File.Nlink <= int64(1+len(m.Linked)) {
			g.ReclaimableBytes += m.File.SizeBytes
		}
	}
}

// Ignore hides a group from List; Unignore shows it again.
func Ignore(ctx context.Context, db *sql.DB, kind, key string) error {
	if _, ok := listSQL[kind]; !ok {
		return ErrBadKind
	}
	return dbgen.New(db).InsertDuplicateIgnore(ctx, dbgen.InsertDuplicateIgnoreParams{
		Kind: kind, Key: key, CreatedAt: time.Now().UTC().Format(time.RFC3339),
	})
}

// Unignore undoes Ignore.
func Unignore(ctx context.Context, db *sql.DB, kind, key string) error {
	if _, ok := listSQL[kind]; !ok {
		return ErrBadKind
	}
	return dbgen.New(db).DeleteDuplicateIgnore(ctx, dbgen.DeleteDuplicateIgnoreParams{Kind: kind, Key: key})
}
