package v1

import (
	"context"
	"database/sql"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/findings"
)

type findingBody struct {
	LibraryID string `json:"library_id"`
	FileID    string `json:"file_id,omitempty" doc:"The file to open: the file itself, or for leftovers a tracked video in the folder, from whose page its app can be asked to clean up. Absent when there is none"`
	Path      string `json:"path" doc:"The file's path; for leftovers the folder, relative to its library"`
	Detail    string `json:"detail,omitempty" doc:"ffprobe's reason, since when a file is missing (RFC3339), or the title an app tracks"`
	Files     int64  `json:"files" doc:"1, or for leftovers the files of clutter in the folder"`
	Bytes     int64  `json:"bytes" doc:"The file's size, or for leftovers what removing the clutter frees"`
}

type findingGroupBody struct {
	Kind  string        `json:"kind" enum:"unreadable,zero_length,missing,record_without_file,leftovers" doc:"unreadable: ffprobe could not read the video. zero_length: the video is empty. missing: the last scan did not find the video. record_without_file: an app tracks a path with no file. leftovers: a folder directly in a library with release notes, samples, archives or images in it"`
	Total int           `json:"total" doc:"All findings of this kind"`
	Items []findingBody `json:"items" doc:"The first 500"`
}

type findingsOutput struct {
	Body struct {
		Total  int                `json:"total"`
		Groups []findingGroupBody `json:"groups" doc:"Only kinds that have findings, in the order to deal with them"`
		Unsure []string           `json:"unsure" doc:"Apps left out of record_without_file because their file list was not read, or their library was not scanned without error: no file could not be told from not looked"`
	}
}

// RegisterFindingsRoutes registers the list of what needs a look. It
// reads the database only.
func RegisterFindingsRoutes(api huma.API, db *sql.DB) {
	huma.Register(api, huma.Operation{
		OperationID: "list-findings",
		Method:      http.MethodGet,
		Path:        "/api/v1/findings",
		Summary:     "List what in the libraries needs a look",
		Description: "Worked out on each request from what the last scan recorded; nothing is stored, and no app is asked. A file no app tracks is not a finding.",
		Tags:        []string{"Findings"},
	}, func(ctx context.Context, in *struct {
		LibraryID string `query:"library_id" doc:"Only findings in this library"`
	}) (*findingsOutput, error) {
		rep, err := findings.List(ctx, db, in.LibraryID)
		if err != nil {
			return nil, huma.NewError(http.StatusInternalServerError, "could not list the findings", err)
		}
		out := &findingsOutput{}
		out.Body.Total = rep.Total
		out.Body.Unsure = append([]string{}, rep.Unsure...)
		out.Body.Groups = make([]findingGroupBody, 0, len(rep.Groups))
		for _, g := range rep.Groups {
			gb := findingGroupBody{Kind: g.Kind, Total: g.Total, Items: make([]findingBody, 0, len(g.Items))}
			for _, f := range g.Items {
				gb.Items = append(gb.Items, findingBody{
					LibraryID: f.LibraryID, FileID: f.FileID, Path: f.Path, Detail: f.Detail, Files: f.Files, Bytes: f.Bytes,
				})
			}
			out.Body.Groups = append(out.Body.Groups, gb)
		}
		return out, nil
	})
}
