package v1

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/cleanup"
)

type junkBody struct {
	FileID    string `json:"file_id"`
	Path      string `json:"path"`
	Name      string `json:"name" doc:"The file's path below the title's folder"`
	Kind      string `json:"kind" enum:"text,sample,archive,image" doc:"text: release notes, checksums, links. sample: sample clips. archive: the packed copy or part of one. image: screenshots and artwork"`
	SizeBytes int64  `json:"size_bytes"`
	Linked    bool   `json:"linked" doc:"The file has another name somewhere, so removing this one frees no space"`
}

type cleanupListOutput struct {
	Body struct {
		App    string     `json:"app" doc:"The app that would remove the files, as Pulse names it"`
		WhyNot string     `json:"why_not,omitempty" doc:"Why nothing can be cleaned up beside this file. Empty when something could be"`
		Folder string     `json:"folder" doc:"The title's folder, relative to its library"`
		Files  []junkBody `json:"files" doc:"The clutter in that folder. Subtitles, extras, videos and files an app tracks are never listed"`
	}
}

type cleanupInput struct {
	ID   string `path:"id"`
	Body struct {
		FileIDs []string `json:"file_ids" minItems:"1" maxItems:"5000" doc:"Files from the list for this same file"`
	}
}

type cleanupFailedBody struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

type cleanupOutput struct {
	Body struct {
		App    string              `json:"app"`
		Files  int                 `json:"files" doc:"Files the app moved to its recycle bin"`
		Bytes  int64               `json:"bytes" doc:"Space that frees once the bin is emptied; a linked file counts for nothing"`
		Failed []cleanupFailedBody `json:"failed" doc:"Files the app could not move"`
	}
}

// RegisterCleanupRoutes registers the list of clutter beside a title
// and the request to have its app remove some of it.
func RegisterCleanupRoutes(api huma.API, svc *cleanup.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "list-cleanup",
		Method:      http.MethodGet,
		Path:        "/api/v1/files/{id}/cleanup",
		Summary:     "List the clutter beside a video",
		Description: "Release notes, sample clips, packed archives and images in the folder of the video's title. Only a movie its app tracks, in a folder of its own directly in the library, has a list; why_not says so otherwise. Reads Atlas's own records; no app is asked and no file is touched.",
		Tags:        []string{"Files"},
	}, func(ctx context.Context, in *struct {
		ID string `path:"id"`
	}) (*cleanupListOutput, error) {
		c, err := svc.Candidates(ctx, in.ID)
		if errors.Is(err, cleanup.ErrFileNotFound) {
			return nil, huma.Error404NotFound("file not found")
		}
		if err != nil {
			return nil, huma.NewError(http.StatusInternalServerError, "failed to list the folder", err)
		}
		out := &cleanupListOutput{}
		out.Body.App, out.Body.WhyNot, out.Body.Folder = c.App, c.WhyNot, c.Folder
		out.Body.Files = make([]junkBody, 0, len(c.Files))
		for _, j := range c.Files {
			out.Body.Files = append(out.Body.Files, junkBody{
				FileID: j.FileID, Path: j.Path, Name: j.Name, Kind: j.Kind, SizeBytes: j.SizeBytes, Linked: j.Linked,
			})
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "cleanup-folder",
		Method:      http.MethodPost,
		Path:        "/api/v1/files/{id}/cleanup",
		Summary:     "Ask the owning app to remove clutter beside a video",
		Description: "The app moves the named files to its recycle bin; Atlas removes nothing. Every file must be in the list for this video as it stands now, or nothing is asked. The app checks each file again and refuses the whole request when one fails.",
		Tags:        []string{"Files"},
	}, func(ctx context.Context, in *cleanupInput) (*cleanupOutput, error) {
		done, err := svc.Remove(ctx, in.ID, in.Body.FileIDs)
		var refused *cleanup.RefusedError
		var unreachable *cleanup.UnreachableError
		switch {
		case err == nil:
		case errors.Is(err, cleanup.ErrFileNotFound):
			return nil, huma.Error404NotFound("file not found")
		case errors.As(err, &refused):
			return nil, huma.Error422UnprocessableEntity(refused.Reason)
		case errors.As(err, &unreachable):
			return nil, huma.Error502BadGateway(unreachable.Reason)
		default:
			return nil, huma.NewError(http.StatusInternalServerError, "failed to ask for the clean-up", err)
		}
		out := &cleanupOutput{}
		out.Body.App, out.Body.Files, out.Body.Bytes = done.App, done.Files, done.Bytes
		out.Body.Failed = make([]cleanupFailedBody, 0, len(done.Failed))
		for _, f := range done.Failed {
			out.Body.Failed = append(out.Body.Failed, cleanupFailedBody{Path: f.Path, Reason: f.Reason})
		}
		return out, nil
	})
}
