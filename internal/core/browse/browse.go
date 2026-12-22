// Package browse lists the file inventory with filters, a sort order and
// paging. Its query is built by hand because the filters vary; every
// column name in it comes from the fixed lists below, never from a
// request.
package browse

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrBadCursor is returned for a cursor this package did not issue, or
// one issued for a different sort order.
var ErrBadCursor = errors.New("invalid cursor")

// ErrBadSort is returned for an unknown sort column.
var ErrBadSort = errors.New("unknown sort column")

// sortColumns maps the API's sort names to sort expressions. Text sorts
// ignore case, as a person expects of a file list. Each is paired with
// id to make the order total, which paging relies on.
var sortColumns = map[string]string{
	"path": "path COLLATE NOCASE",
	"name": "name COLLATE NOCASE",
	"size": "size_bytes",
	// Files without the detail sort as 0.
	"duration": "duration_ms",
	"bitrate":  "bitrate",
}

// MaxLimit caps a page.
const MaxLimit = 500

// Filter selects and orders files.
type Filter struct {
	LibraryID string
	Class     string
	// Query matches anywhere in the file name or in the title the owning
	// app knows the file by, ignoring case.
	Query string
	// Missing: "" for all files, "only" for files a scan did not find,
	// "hide" to leave those out.
	Missing string
	// Resolution, VideoCodec: exact values, as stored ("2160p", "hevc").
	Resolution string
	VideoCodec string
	// HDR: a kind ("dv", "hdr10", "hlg"), "any" for any of them, or
	// "none" for videos read and found to have none.
	HDR string
	// Owner: "tracked" or "untracked", as the owning app sees the file.
	Owner string
	// Probe: "failed" for videos ffprobe could not read.
	Probe  string
	Sort   string // path (default), name, size, duration, bitrate
	Desc   bool
	Cursor string
	Limit  int
}

// File is one row of the inventory.
type File struct {
	ID           string
	LibraryID    string
	Path         string
	RelPath      string
	Dir          string
	Name         string
	Ext          string
	Class        string
	SizeBytes    int64
	MtimeNs      int64
	Inode        int64
	Nlink        int64
	FirstSeenAt  string
	LastSeenAt   string
	MissingSince *string

	// What ffprobe found. ProbeState is "" (not read yet), "ok" or
	// "failed"; the rest is zero unless it is "ok".
	ProbeState    string
	ProbeError    string
	Container     string
	DurationMs    int64
	Bitrate       int64
	ChapterCount  int64
	VideoCodec    string
	Width, Height int64
	Resolution    string
	HDR           string
	BitDepth      int64
	FPS           float64
	AudioCodec    string
	AudioProfile  string
	AudioChannels int64
	Atmos         bool
	AudioLangs    []string
	SubtitleLangs []string
	AudioCount    int64
	SubtitleCount int64

	// What the owning app says. OwnerState is "" (not compared, or not a
	// video), "tracked" or "untracked"; the rest is set when tracked.
	OwnerState   string
	OwnerTitle   string
	OwnerYear    int64
	Season       *int64
	Episode      *int64
	EpisodeTitle string

	// What the file's own name says, and the key that groups files of
	// the same title (see nameparse.Key). SampleHash is the sampled
	// fingerprint, empty until taken.
	TitleKey    string
	ParsedTitle string
	ParsedYear  int64
	Edition     string
	Part        int64
	SampleHash  string
}

// fileColumns is the column list scanFile reads, in order.
const fileColumns = `id, library_id, path, rel_path, dir, name, ext, class, size_bytes, mtime_ns, inode, nlink,
	first_seen_at, last_seen_at, missing_since, probe_state, probe_error, container, duration_ms, bitrate,
	chapter_count, video_codec, width, height, resolution, hdr, bit_depth, fps, audio_codec, audio_profile,
	audio_channels, atmos, audio_langs, subtitle_langs, audio_count, subtitle_count,
	owner_state, owner_title, owner_year, season, episode, episode_title,
	title_key, parsed_title, parsed_year, edition, part, sample_hash`

// Columns is the column list ScanRow reads, for other packages that
// select whole files.
const Columns = fileColumns

// ScanRow reads one row selected with Columns.
func ScanRow(row interface{ Scan(...any) error }) (File, error) { return scanFile(row) }

func scanFile(row interface{ Scan(...any) error }) (File, error) {
	var x File
	var atmos int64
	var audioLangs, subtitleLangs string
	err := row.Scan(&x.ID, &x.LibraryID, &x.Path, &x.RelPath, &x.Dir, &x.Name, &x.Ext, &x.Class, &x.SizeBytes,
		&x.MtimeNs, &x.Inode, &x.Nlink, &x.FirstSeenAt, &x.LastSeenAt, &x.MissingSince, &x.ProbeState, &x.ProbeError,
		&x.Container, &x.DurationMs, &x.Bitrate, &x.ChapterCount, &x.VideoCodec, &x.Width, &x.Height, &x.Resolution,
		&x.HDR, &x.BitDepth, &x.FPS, &x.AudioCodec, &x.AudioProfile, &x.AudioChannels, &atmos, &audioLangs,
		&subtitleLangs, &x.AudioCount, &x.SubtitleCount,
		&x.OwnerState, &x.OwnerTitle, &x.OwnerYear, &x.Season, &x.Episode, &x.EpisodeTitle,
		&x.TitleKey, &x.ParsedTitle, &x.ParsedYear, &x.Edition, &x.Part, &x.SampleHash)
	x.Atmos = atmos == 1
	x.AudioLangs, x.SubtitleLangs = splitList(audioLangs), splitList(subtitleLangs)
	return x, err
}

func splitList(s string) []string {
	if s == "" {
		return []string{}
	}
	return strings.Split(s, ",")
}

// Get returns one file, or sql.ErrNoRows.
func Get(ctx context.Context, db *sql.DB, id string) (File, error) {
	return scanFile(db.QueryRowContext(ctx, "SELECT "+fileColumns+" FROM files WHERE id = ?", id))
}

// Page is one page of results.
type Page struct {
	Files []File
	// Next is the cursor for the following page; empty on the last one.
	Next string
	// Total counts every file the filter matches, not just this page.
	Total int64
	// TotalBytes is their combined size.
	TotalBytes int64
}

type cursor struct {
	Sort string `json:"s"`
	Desc bool   `json:"d"`
	// Value is the sort column's value on the last row, as text or number.
	Value any    `json:"v"`
	ID    string `json:"i"`
}

// List returns one page.
func List(ctx context.Context, db *sql.DB, f Filter) (Page, error) {
	if f.Sort == "" {
		f.Sort = "path"
	}
	col, ok := sortColumns[f.Sort]
	if !ok {
		return Page{}, ErrBadSort
	}
	if f.Limit <= 0 || f.Limit > MaxLimit {
		f.Limit = 100
	}

	// Only video files are listed. Subtitles, images and the like are
	// still scanned (a rename or removal has to know about them), but a
	// person browsing the library is looking for its films and episodes.
	where := []string{"class IN ('video', 'sample', 'extra')"}
	var args []any
	if f.LibraryID != "" {
		where = append(where, "library_id = ?")
		args = append(args, f.LibraryID)
	}
	if f.Class != "" {
		where = append(where, "class = ?")
		args = append(args, f.Class)
	}
	if q := strings.TrimSpace(f.Query); q != "" {
		where = append(where, `(name LIKE ? ESCAPE '\' OR owner_title LIKE ? ESCAPE '\')`)
		args = append(args, "%"+escapeLike(q)+"%", "%"+escapeLike(q)+"%")
	}
	if f.Resolution != "" {
		where = append(where, "resolution = ?")
		args = append(args, f.Resolution)
	}
	if f.VideoCodec != "" {
		where = append(where, "video_codec = ?")
		args = append(args, f.VideoCodec)
	}
	switch f.HDR {
	case "":
	case "any":
		where = append(where, "hdr <> ''")
	case "none":
		where = append(where, "hdr = '' AND probe_state = 'ok' AND video_codec <> ''")
	default:
		where = append(where, "hdr = ?")
		args = append(args, f.HDR)
	}
	if f.Owner == "tracked" || f.Owner == "untracked" {
		where = append(where, "owner_state = ?")
		args = append(args, f.Owner)
	}
	if f.Probe == "failed" {
		where = append(where, "probe_state = 'failed'")
	}
	switch f.Missing {
	case "only":
		where = append(where, "missing_since IS NOT NULL")
	case "hide":
		where = append(where, "missing_since IS NULL")
	}
	filterSQL := ""
	if len(where) > 0 {
		filterSQL = " WHERE " + strings.Join(where, " AND ")
	}

	var page Page
	if err := db.QueryRowContext(ctx, "SELECT COUNT(*), COALESCE(SUM(size_bytes), 0) FROM files"+filterSQL, args...).
		Scan(&page.Total, &page.TotalBytes); err != nil {
		return Page{}, err
	}

	pageWhere, pageArgs := where, args
	if f.Cursor != "" {
		c, err := decodeCursor(f.Cursor)
		if err != nil || c.Sort != f.Sort || c.Desc != f.Desc {
			return Page{}, ErrBadCursor
		}
		op := ">"
		if f.Desc {
			op = "<"
		}
		pageWhere = append(append([]string{}, where...), fmt.Sprintf("(%s, id) %s (?, ?)", col, op))
		pageArgs = append(append([]any{}, args...), c.Value, c.ID)
	}
	dir := "ASC"
	if f.Desc {
		dir = "DESC"
	}
	query := "SELECT " + fileColumns + " FROM files"
	if len(pageWhere) > 0 {
		query += " WHERE " + strings.Join(pageWhere, " AND ")
	}
	//nolint:gosec // col and dir come from the fixed lists above, never from the request
	query += fmt.Sprintf(" ORDER BY %s %s, id %s LIMIT ?", col, dir, dir)
	pageArgs = append(pageArgs, f.Limit+1)

	rows, err := db.QueryContext(ctx, query, pageArgs...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	for rows.Next() {
		x, err := scanFile(rows)
		if err != nil {
			return Page{}, err
		}
		page.Files = append(page.Files, x)
	}
	if err := rows.Err(); err != nil {
		return Page{}, err
	}
	if len(page.Files) > f.Limit {
		page.Files = page.Files[:f.Limit]
		last := page.Files[f.Limit-1]
		var v any
		switch f.Sort {
		case "name":
			v = last.Name
		case "size":
			v = last.SizeBytes
		case "duration":
			v = last.DurationMs
		case "bitrate":
			v = last.Bitrate
		default:
			v = last.Path
		}
		page.Next = encodeCursor(cursor{Sort: f.Sort, Desc: f.Desc, Value: v, ID: last.ID})
	}
	return page, nil
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

func encodeCursor(c cursor) string {
	b, _ := json.Marshal(c)
	return base64.RawURLEncoding.EncodeToString(b)
}

func decodeCursor(s string) (cursor, error) {
	var c cursor
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return c, err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	dec.UseNumber()
	if err := dec.Decode(&c); err != nil {
		return c, err
	}
	// A number comes back as a json.Number; SQLite must compare it as an
	// integer, not as text.
	if n, ok := c.Value.(json.Number); ok {
		i, err := n.Int64()
		if err != nil {
			return c, err
		}
		c.Value = i
	}
	if c.ID == "" {
		return c, ErrBadCursor
	}
	return c, nil
}
