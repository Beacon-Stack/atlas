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
}

type filesInput struct {
	LibraryID string `query:"library_id" doc:"Only files of this library"`
	Class     string `query:"class" enum:"video,sample,extra,subtitle,image,metadata,other" doc:"Only files of this class"`
	Query     string `query:"q" maxLength:"200" doc:"Text to find anywhere in the file name, ignoring case"`
	Missing   string `query:"missing" enum:"only,hide" doc:"only: just files the last scan did not find. hide: leave those out"`
	Sort      string `query:"sort" enum:"path,name,size" default:"path"`
	Order     string `query:"order" enum:"asc,desc" default:"asc"`
	Cursor    string `query:"cursor" doc:"The next_cursor of the previous page, with the same filters and sort"`
	Limit     int    `query:"limit" minimum:"1" maximum:"500" default:"100"`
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
	Body *fileBody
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
			b := fileBody{
				ID: f.ID, LibraryID: f.LibraryID, Path: f.Path, RelPath: f.RelPath, Dir: f.Dir, Name: f.Name,
				Ext: f.Ext, Class: f.Class, SizeBytes: f.SizeBytes, ModifiedAt: mtime(f.MtimeNs),
				LinkCount: f.Nlink, FirstSeenAt: f.FirstSeenAt, LastSeenAt: f.LastSeenAt,
			}
			if f.MissingSince != nil {
				b.MissingSince = *f.MissingSince
			}
			out.Body.Files = append(out.Body.Files, b)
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
		f, err := q.GetFile(ctx, in.ID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil, huma.Error404NotFound("file not found")
		}
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the file")
		}
		b := &fileBody{
			ID: f.ID, LibraryID: f.LibraryID, Path: f.Path, RelPath: f.RelPath, Dir: f.Dir, Name: f.Name,
			Ext: f.Ext, Class: f.Class, SizeBytes: f.SizeBytes, ModifiedAt: mtime(f.MtimeNs),
			LinkCount: f.Nlink, FirstSeenAt: f.FirstSeenAt, LastSeenAt: f.LastSeenAt,
		}
		if f.MissingSince != nil {
			b.MissingSince = *f.MissingSince
		}
		return &fileOutput{Body: b}, nil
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
