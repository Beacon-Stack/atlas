package v1

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/naming"
)

type nameFileBody struct {
	FileID        string `json:"file_id"`
	LibraryID     string `json:"library_id"`
	SourceID      string `json:"source_id"`
	Path          string `json:"path"`
	NewPath       string `json:"new_path" doc:"The path the owning app would give the file"`
	Title         string `json:"title" doc:"The movie or series, as the app names it"`
	Year          int64  `json:"year,omitempty"`
	Season        *int64 `json:"season,omitempty"`
	Episode       *int64 `json:"episode,omitempty"`
	ExtraFiles    int64  `json:"extra_files" doc:"Subtitle files the app would move with it"`
	FolderChanges bool   `json:"folder_changes" doc:"The file would move to another folder, not only get another name"`
	NameTaken     bool   `json:"name_taken" doc:"A file already has the new name, or another file in this list would get it too. The apps never overwrite, so this rename would be refused"`
}

type nameSourceBody struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind" enum:"tv,movies"`
	CheckedAt string `json:"checked_at,omitempty" doc:"When the app was last asked about all its titles. Absent when never"`
	Error     string `json:"error,omitempty" doc:"Why the last round of asking did not complete; the list is then the previous one"`
	Tracked   int64  `json:"tracked" doc:"Files in the app's last file list"`
	Files     int64  `json:"files" doc:"Of those, how many it would rename"`
}

type namesReportInput struct {
	LibraryID string `query:"library_id" doc:"Only files of this library"`
	Limit     int    `query:"limit" default:"500" minimum:"1" maximum:"5000" doc:"How many files to return"`
}

type namesReportOutput struct {
	Body struct {
		Sources         []nameSourceBody `json:"sources"`
		Files           []nameFileBody   `json:"files" doc:"Ordered by path"`
		Total           int              `json:"total" doc:"How many files there are; files holds at most limit of them"`
		UntrackedVideos int64            `json:"untracked_videos" doc:"Videos no app tracks. No app has a name for them, so they are never in the list"`
	}
}

// RegisterNamesRoutes registers the names report. It reads the database
// only; the apps are asked after each scan.
func RegisterNamesRoutes(api huma.API, svc *naming.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "names-report",
		Method:      http.MethodGet,
		Path:        "/api/v1/reports/names",
		Summary:     "List the files their app would rename",
		Description: "Files whose name differs from the one Pilot or Prism gives a file it imports now, as each app answered a dry run of its own rename after the last scan. A preview: nothing was renamed, and Atlas renames nothing.",
		Tags:        []string{"Reports"},
	}, func(ctx context.Context, in *namesReportInput) (*namesReportOutput, error) {
		rep, err := svc.List(ctx, in.LibraryID, in.Limit)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not list the names")
		}
		out := &namesReportOutput{}
		b := &out.Body
		b.Total, b.UntrackedVideos = rep.Total, rep.UntrackedVideos
		b.Sources = make([]nameSourceBody, 0, len(rep.Sources))
		for _, s := range rep.Sources {
			b.Sources = append(b.Sources, nameSourceBody{
				ID: s.ID, Name: s.Name, Kind: s.Kind, CheckedAt: s.CheckedAt, Error: s.Error, Tracked: s.Tracked, Files: s.Files,
			})
		}
		b.Files = make([]nameFileBody, 0, len(rep.Files))
		for _, f := range rep.Files {
			b.Files = append(b.Files, nameFileBody{
				FileID: f.FileID, LibraryID: f.LibraryID, SourceID: f.SourceID, Path: f.Path, NewPath: f.NewPath,
				Title: f.Title, Year: f.Year, Season: f.Season, Episode: f.Episode, ExtraFiles: f.ExtraFiles,
				FolderChanges: f.FolderChanges, NameTaken: f.NameTaken,
			})
		}
		return out, nil
	})
}
