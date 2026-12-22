package v1

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/browse"
	"github.com/beacon-stack/atlas/internal/core/scan"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

type fileBody struct {
	ID           string `json:"id"`
	LibraryID    string `json:"library_id"`
	Path         string `json:"path" doc:"Full path, as the owning app sees it"`
	RelPath      string `json:"rel_path" doc:"Path below the library folder"`
	Dir          string `json:"dir"`
	Name         string `json:"name"`
	Ext          string `json:"ext" doc:"Lower-case extension with its dot"`
	Class        string `json:"class" enum:"video,sample,extra,subtitle,image,metadata,other"`
	SizeBytes    int64  `json:"size_bytes"`
	ModifiedAt   string `json:"modified_at" doc:"The file's modification time, RFC3339 UTC"`
	LinkCount    int64  `json:"link_count" doc:"How many names the file has on disk. More than 1 means it is a hard link, usually shared with the download folder, and removing this name frees no space"`
	FirstSeenAt  string `json:"first_seen_at"`
	LastSeenAt   string `json:"last_seen_at" doc:"When a scan last recorded a change to this file"`
	MissingSince string `json:"missing_since,omitempty" doc:"Set when the last scan did not find the file. It is removed from the list if the next scan does not find it either"`

	// What ffprobe found in the file. Only videos are read.
	ProbeState        string   `json:"probe_state" enum:",ok,failed" doc:"Empty: not read yet, or not a video. ok: the fields below are set. failed: see probe_error"`
	ProbeError        string   `json:"probe_error,omitempty" doc:"Why the file could not be read"`
	Container         string   `json:"container,omitempty" doc:"mkv, mp4, ts, ..."`
	DurationMs        int64    `json:"duration_ms,omitempty"`
	Bitrate           int64    `json:"bitrate,omitempty" doc:"Bits per second, whole file"`
	ChapterCount      int64    `json:"chapter_count,omitempty"`
	VideoCodec        string   `json:"video_codec,omitempty" doc:"ffprobe's name for the first video track's codec: hevc, h264, av1, ..."`
	Width             int64    `json:"width,omitempty"`
	Height            int64    `json:"height,omitempty"`
	Resolution        string   `json:"resolution,omitempty" doc:"2160p, 1080p, 720p, 576p, 480p or SD"`
	HDR               string   `json:"hdr,omitempty" doc:"dv (Dolby Vision), hdr10 or hlg. HDR10+ is reported as hdr10"`
	BitDepth          int64    `json:"bit_depth,omitempty"`
	FPS               float64  `json:"fps,omitempty"`
	AudioCodec        string   `json:"audio_codec,omitempty" doc:"Codec of the default audio track, or the first"`
	AudioProfile      string   `json:"audio_profile,omitempty" doc:"Its profile, for example DTS-HD MA"`
	AudioChannels     int64    `json:"audio_channels,omitempty"`
	Atmos             bool     `json:"atmos" doc:"Any audio track carries Dolby Atmos"`
	AudioLanguages    []string `json:"audio_languages" doc:"Distinct language tags of the audio tracks, as written in the file"`
	SubtitleLanguages []string `json:"subtitle_languages" doc:"Distinct language tags of the subtitle tracks inside the file"`
	AudioCount        int64    `json:"audio_count"`
	SubtitleCount     int64    `json:"subtitle_count"`

	// What the app that owns the library says about the file.
	OwnerState   string `json:"owner_state" enum:",tracked,untracked" doc:"tracked: the owning app has a record with this exact path. untracked: it has none. Empty: not compared yet, or not a video"`
	OwnerTitle   string `json:"owner_title,omitempty" doc:"The movie or series the app tracks the file as"`
	OwnerYear    int64  `json:"owner_year,omitempty"`
	Season       *int64 `json:"season,omitempty" doc:"Episodes only"`
	Episode      *int64 `json:"episode,omitempty" doc:"Episodes only"`
	EpisodeTitle string `json:"episode_title,omitempty"`

	// What the file's own name says.
	ParsedTitle string `json:"parsed_title,omitempty" doc:"The title read from the file or folder name"`
	ParsedYear  int64  `json:"parsed_year,omitempty"`
	Edition     string `json:"edition,omitempty" doc:"A named cut in the file name: Extended, Director's Cut"`
	Part        int64  `json:"part,omitempty" doc:"The part number of a film split over several files"`
}

type streamBody struct {
	Index           int64   `json:"index" doc:"The track's index inside the file"`
	Kind            string  `json:"kind" enum:"video,audio,subtitle"`
	Codec           string  `json:"codec"`
	Profile         string  `json:"profile,omitempty"`
	Language        string  `json:"language,omitempty"`
	Title           string  `json:"title,omitempty"`
	Default         bool    `json:"default"`
	Forced          bool    `json:"forced"`
	HearingImpaired bool    `json:"hearing_impaired"`
	Commentary      bool    `json:"commentary"`
	Bitrate         int64   `json:"bitrate,omitempty" doc:"Bits per second; absent when the file does not say"`
	Width           int64   `json:"width,omitempty"`
	Height          int64   `json:"height,omitempty"`
	FPS             float64 `json:"fps,omitempty"`
	BitDepth        int64   `json:"bit_depth,omitempty"`
	HDR             string  `json:"hdr,omitempty"`
	DVProfile       int64   `json:"dv_profile,omitempty" doc:"Dolby Vision profile"`
	Channels        int64   `json:"channels,omitempty"`
	ChannelLayout   string  `json:"channel_layout,omitempty"`
	Atmos           bool    `json:"atmos"`
	Text            bool    `json:"text" doc:"Subtitles only: false for picture-based tracks (PGS, VobSub)"`
}

type facetBody struct {
	Value string `json:"value"`
	Files int64  `json:"files"`
}

type facetsOutput struct {
	Body struct {
		Resolutions []facetBody `json:"resolutions"`
		VideoCodecs []facetBody `json:"video_codecs"`
		HDR         []facetBody `json:"hdr"`
	}
}

func toFileBody(f browse.File) fileBody {
	b := fileBody{
		ID: f.ID, LibraryID: f.LibraryID, Path: f.Path, RelPath: f.RelPath, Dir: f.Dir, Name: f.Name,
		Ext: f.Ext, Class: f.Class, SizeBytes: f.SizeBytes, ModifiedAt: mtime(f.MtimeNs),
		LinkCount: f.Nlink, FirstSeenAt: f.FirstSeenAt, LastSeenAt: f.LastSeenAt,
		ProbeState: f.ProbeState, ProbeError: f.ProbeError, Container: f.Container, DurationMs: f.DurationMs,
		Bitrate: f.Bitrate, ChapterCount: f.ChapterCount, VideoCodec: f.VideoCodec, Width: f.Width, Height: f.Height,
		Resolution: f.Resolution, HDR: f.HDR, BitDepth: f.BitDepth, FPS: f.FPS, AudioCodec: f.AudioCodec,
		AudioProfile: f.AudioProfile, AudioChannels: f.AudioChannels, Atmos: f.Atmos,
		AudioLanguages: f.AudioLangs, SubtitleLanguages: f.SubtitleLangs,
		AudioCount: f.AudioCount, SubtitleCount: f.SubtitleCount,
		OwnerState: f.OwnerState, OwnerTitle: f.OwnerTitle, OwnerYear: f.OwnerYear,
		Season: f.Season, Episode: f.Episode, EpisodeTitle: f.EpisodeTitle,
		ParsedTitle: f.ParsedTitle, ParsedYear: f.ParsedYear, Edition: f.Edition, Part: f.Part,
	}
	if f.MissingSince != nil {
		b.MissingSince = *f.MissingSince
	}
	return b
}

type filesInput struct {
	LibraryID  string `query:"library_id" doc:"Only files of this library"`
	Class      string `query:"class" enum:"video,sample,extra" doc:"Only files of this class. The list holds video files only: subtitles, images and other files are never in it"`
	Query      string `query:"q" maxLength:"200" doc:"Text to find anywhere in the file name, ignoring case"`
	Missing    string `query:"missing" enum:"only,hide" doc:"only: just files the last scan did not find. hide: leave those out"`
	Resolution string `query:"resolution" enum:"2160p,1080p,720p,576p,480p,SD" doc:"Only videos of this resolution"`
	VideoCodec string `query:"video_codec" maxLength:"40" doc:"Only videos with this codec, as ffprobe names it"`
	HDR        string `query:"hdr" enum:"any,none,dv,hdr10,hlg" doc:"any: every HDR video. none: videos known to have no HDR"`
	Owner      string `query:"owner" enum:"tracked,untracked" doc:"tracked: only files the owning app has a record for. untracked: only videos it has none for"`
	Probe      string `query:"probe" enum:"failed" doc:"failed: only videos that could not be read"`
	Sort       string `query:"sort" enum:"path,name,size,duration,bitrate" default:"path"`
	Order      string `query:"order" enum:"asc,desc" default:"asc"`
	Cursor     string `query:"cursor" doc:"The next_cursor of the previous page, with the same filters and sort"`
	Limit      int    `query:"limit" minimum:"1" maximum:"500" default:"100"`
}

type filesOutput struct {
	Body struct {
		Files      []fileBody `json:"files"`
		NextCursor string     `json:"next_cursor,omitempty" doc:"Present when there are more files"`
		Total      int64      `json:"total" doc:"Files matching the filters, across all pages"`
		TotalBytes int64      `json:"total_bytes" doc:"Their combined size"`
	}
}

type fileIDInput struct {
	ID string `path:"id" doc:"File id"`
}

type fileOutput struct {
	Body struct {
		File        fileBody     `json:"file"`
		LinkedPaths []string     `json:"linked_paths" doc:"Other names of this same file on disk (hardlinks) inside the libraries of the same app. A name outside them, such as the download still being shared, is not listed; link_count counts it"`
		Streams     []streamBody `json:"streams" doc:"Every video, audio and subtitle track, in file order"`
	}
}

type scanInput struct{}

// FilesDeps is what the file and scan endpoints need.
type FilesDeps struct {
	DB      *sql.DB
	Scanner *scan.Scanner
}

func mtime(ns int64) string {
	return time.Unix(0, ns).UTC().Format(time.RFC3339)
}

// RegisterFilesRoutes registers the file inventory and scan endpoints.
func RegisterFilesRoutes(api huma.API, deps FilesDeps) {
	q := dbgen.New(deps.DB)

	huma.Register(api, huma.Operation{
		OperationID: "list-files",
		Method:      http.MethodGet,
		Path:        "/api/v1/files",
		Summary:     "List the files in the libraries",
		Tags:        []string{"Files"},
	}, func(ctx context.Context, in *filesInput) (*filesOutput, error) {
		page, err := browse.List(ctx, deps.DB, browse.Filter{
			LibraryID: in.LibraryID, Class: in.Class, Query: in.Query, Missing: in.Missing,
			Resolution: in.Resolution, VideoCodec: in.VideoCodec, HDR: in.HDR, Probe: in.Probe, Owner: in.Owner,
			Sort: in.Sort, Desc: in.Order == "desc", Cursor: in.Cursor, Limit: in.Limit,
		})
		switch {
		case errors.Is(err, browse.ErrBadCursor):
			return nil, huma.Error400BadRequest("the cursor does not belong to this list; start again without it")
		case errors.Is(err, browse.ErrBadSort):
			return nil, huma.Error400BadRequest("unknown sort column")
		case err != nil:
			return nil, huma.Error500InternalServerError("could not read the files")
		}
		out := &filesOutput{}
		out.Body.Files = make([]fileBody, 0, len(page.Files))
		for _, f := range page.Files {
			out.Body.Files = append(out.Body.Files, toFileBody(f))
		}
		out.Body.NextCursor = page.Next
		out.Body.Total = page.Total
		out.Body.TotalBytes = page.TotalBytes
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get-file",
		Method:      http.MethodGet,
		Path:        "/api/v1/files/{id}",
		Summary:     "Get one file",
		Tags:        []string{"Files"},
	}, func(ctx context.Context, in *fileIDInput) (*fileOutput, error) {
		f, err := browse.Get(ctx, deps.DB, in.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, huma.Error404NotFound("file not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the file")
		}
		streams, err := q.ListStreamsByFile(ctx, in.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the file's tracks")
		}
		linked, err := q.ListOtherNamesOfFile(ctx, in.ID)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the file's other names")
		}
		out := &fileOutput{}
		out.Body.File = toFileBody(f)
		out.Body.LinkedPaths = append([]string{}, linked...)
		out.Body.Streams = make([]streamBody, 0, len(streams))
		for _, st := range streams {
			out.Body.Streams = append(out.Body.Streams, streamBody{
				Index: st.Idx, Kind: st.Kind, Codec: st.Codec, Profile: st.Profile, Language: st.Language,
				Title: st.Title, Default: st.IsDefault == 1, Forced: st.Forced == 1,
				HearingImpaired: st.HearingImpaired == 1, Commentary: st.Commentary == 1, Bitrate: st.Bitrate,
				Width: st.Width, Height: st.Height, FPS: st.Fps, BitDepth: st.BitDepth, HDR: st.Hdr,
				DVProfile: st.DvProfile, Channels: st.Channels, ChannelLayout: st.ChannelLayout,
				Atmos: st.Atmos == 1, Text: st.TextBased == 1,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "file-facets",
		Method:      http.MethodGet,
		Path:        "/api/v1/files/facets",
		Summary:     "Count the videos by resolution, codec and HDR kind",
		Description: "The values a list filter can usefully offer. Counts leave out files the last scan did not find.",
		Tags:        []string{"Files"},
	}, func(ctx context.Context, _ *struct{}) (*facetsOutput, error) {
		out := &facetsOutput{}
		res, err := q.CountVideosByResolution(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not count the files")
		}
		codecs, err := q.CountVideosByCodec(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not count the files")
		}
		hdr, err := q.CountVideosByHDR(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not count the files")
		}
		out.Body.Resolutions = make([]facetBody, 0, len(res))
		for _, r := range res {
			out.Body.Resolutions = append(out.Body.Resolutions, facetBody{Value: r.Value, Files: r.Files})
		}
		out.Body.VideoCodecs = make([]facetBody, 0, len(codecs))
		for _, r := range codecs {
			out.Body.VideoCodecs = append(out.Body.VideoCodecs, facetBody{Value: r.Value, Files: r.Files})
		}
		out.Body.HDR = make([]facetBody, 0, len(hdr))
		for _, r := range hdr {
			out.Body.HDR = append(out.Body.HDR, facetBody{Value: r.Value, Files: r.Files})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "start-scan",
		Method:        http.MethodPost,
		Path:          "/api/v1/scans",
		Summary:       "Scan every library now",
		Description:   "Returns at once; the scan runs in the background. GET /api/v1/libraries shows its progress and result. A scan only reads the disk.",
		Tags:          []string{"Files"},
		DefaultStatus: http.StatusAccepted,
	}, func(_ context.Context, _ *scanInput) (*struct{}, error) {
		deps.Scanner.Wake()
		return nil, nil
	})
}
