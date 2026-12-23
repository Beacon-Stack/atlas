package v1

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/naming"
)

type nameFileBody struct {
	FileID        string           `json:"file_id"`
	LibraryID     string           `json:"library_id"`
	SourceID      string           `json:"source_id"`
	TitleID       string           `json:"title_id" doc:"The app's id for the movie or series. The apps rename by title: a rename asked for one file covers every file here with the same source and title"`
	Path          string           `json:"path"`
	NewPath       string           `json:"new_path" doc:"The path the owning app would give the file"`
	Title         string           `json:"title" doc:"The movie or series, as the app names it"`
	Year          int64            `json:"year,omitempty"`
	Season        *int64           `json:"season,omitempty"`
	Episode       *int64           `json:"episode,omitempty"`
	ExtraFiles    int64            `json:"extra_files" doc:"Subtitle files the app would move with it"`
	LeftBehind    int64            `json:"left_behind" doc:"Subtitle files beside the video, named after it, that the app did not say it would move"`
	FolderChanges bool             `json:"folder_changes" doc:"The file would move to another folder, not only get another name"`
	Choices       []nameChoiceBody `json:"choices" doc:"The ways this file can be renamed when its app can change the name and the folder apart, widest first: three when both would change, one when only one would. Empty for an app that renames one way only; the rename is then asked without a scope"`
	DuplicateOf   *nameHolderBody  `json:"duplicate_of,omitempty" doc:"Set when the new name is held by another file of the same title in the same app: this file is a second copy, and renaming cannot help. Remove one of the two"`
	NameTaken     bool             `json:"name_taken" doc:"A file already has the new name, or another file in this list would get it too. The apps never overwrite, so this rename would be refused"`
}

type nameHolderBody struct {
	FileID string `json:"file_id"`
	Path   string `json:"path"`
}

type nameChoiceBody struct {
	Scope   string `json:"scope" enum:"both,folder,file" doc:"both: the file's name and its folder. folder: the folder, the file's name untouched. file: the file's name, in the folder it is in"`
	NewPath string `json:"new_path" doc:"Where the file would be"`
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

func toChoiceBodies(in []naming.Choice) []nameChoiceBody {
	out := make([]nameChoiceBody, 0, len(in))
	for _, c := range in {
		out = append(out, nameChoiceBody{Scope: c.Scope, NewPath: c.NewPath})
	}
	return out
}

type renameInput struct {
	ID   string `path:"id"`
	Body struct {
		Scope string `json:"scope,omitempty" enum:"both,folder,file" doc:"One of the file's choices in the names report. Leave out for a file without choices"`
	}
}

type renameMoveBody struct {
	Path    string `json:"path"`
	NewPath string `json:"new_path"`
}

type renameOutput struct {
	Body struct {
		App     string           `json:"app" doc:"The app that renamed, as Pulse names it"`
		Files   []renameMoveBody `json:"files" doc:"Every file the app moved, subtitle files included"`
		Folders []renameMoveBody `json:"folders" doc:"Folders the app renamed as a whole; everything inside one moved with it"`
	}
}

// RegisterNamesRoutes registers the names report, which reads the
// database only, and the request that has an app rename a title's files.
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
			row := nameFileBody{
				FileID: f.FileID, LibraryID: f.LibraryID, SourceID: f.SourceID, TitleID: f.TitleID, Path: f.Path, NewPath: f.NewPath,
				LeftBehind: f.LeftBehind, Choices: toChoiceBodies(f.Choices),
				Title: f.Title, Year: f.Year, Season: f.Season, Episode: f.Episode, ExtraFiles: f.ExtraFiles,
				FolderChanges: f.FolderChanges, NameTaken: f.NameTaken,
			}
			if f.DuplicateOf != nil {
				row.DuplicateOf = &nameHolderBody{FileID: f.DuplicateOf.FileID, Path: f.DuplicateOf.Path}
			}
			b.Files = append(b.Files, row)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "rename-file-in-its-app",
		Method:      http.MethodPost,
		Path:        "/api/v1/files/{id}/rename",
		Summary:     "Ask the owning app to rename the files of this file's title",
		Description: "Atlas renames nothing itself: Pilot or Prism renames the files to its configured format. The apps rename by title, so every file of this file's movie or series in the names report is renamed with it. Prism can rename the file, the movie's folder or both (scope); a folder is renamed as a whole, with everything in it. The app is first asked again what it would do; when that differs from the report, the report is corrected and nothing is renamed (422). 422 also carries an app's refusal, after which some files of the title may have been renamed; 502 means the app could not be asked.",
		Tags:        []string{"Reports"},
	}, func(ctx context.Context, in *renameInput) (*renameOutput, error) {
		done, err := svc.Rename(ctx, in.ID, in.Body.Scope)
		var refused *naming.RefusedError
		var unreachable *naming.UnreachableError
		switch {
		case err == nil:
		case errors.Is(err, naming.ErrFileNotFound):
			return nil, huma.Error404NotFound("file not found")
		case errors.As(err, &refused):
			return nil, huma.Error422UnprocessableEntity(refused.Reason)
		case errors.As(err, &unreachable):
			return nil, huma.Error502BadGateway(unreachable.Reason)
		default:
			return nil, huma.NewError(http.StatusInternalServerError, "failed to ask for the rename", err)
		}
		out := &renameOutput{}
		out.Body.App = done.App
		out.Body.Files = make([]renameMoveBody, 0, len(done.Files))
		for _, m := range done.Files {
			out.Body.Files = append(out.Body.Files, renameMoveBody{Path: m.Path, NewPath: m.NewPath})
		}
		out.Body.Folders = make([]renameMoveBody, 0, len(done.Folders))
		for _, m := range done.Folders {
			out.Body.Folders = append(out.Body.Folders, renameMoveBody{Path: m.Path, NewPath: m.NewPath})
		}
		return out, nil
	})
}
