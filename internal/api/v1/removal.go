package v1

import (
	"context"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/removal"
)

type removalBody struct {
	FileID      string `json:"file_id"`
	SourceID    string `json:"source_id"`
	App         string `json:"app" doc:"The app that was asked, as Pulse names it"`
	Status      string `json:"status" enum:"pending,checking,removed,dismissed" doc:"pending: it waits on the app's review list. checking: a person approved it and the app is moving the file to its recycle bin. removed: the file is in the app's recycle bin. dismissed: a person kept it"`
	Detail      string `json:"detail,omitempty" doc:"Why the app last left the file alone"`
	RequestedAt string `json:"requested_at"`
	CheckedAt   string `json:"checked_at" doc:"When the app was last asked about it"`
}

func toRemovalBody(r removal.Request) removalBody {
	return removalBody{
		FileID: r.FileID, SourceID: r.SourceID, App: r.App, Status: r.Status, Detail: r.Detail,
		RequestedAt: r.RequestedAt, CheckedAt: r.CheckedAt,
	}
}

type removalMarkInput struct {
	ID   string `path:"id"`
	Body struct {
		KeepFileID string `json:"keep_file_id,omitempty" doc:"The copy that is kept, when this file is a duplicate"`
		Reason     string `json:"reason,omitempty" enum:"duplicate_title,duplicate_identical,other" doc:"With duplicate_identical the app compares the two files in full before it removes one"`
	}
}

type removalOutput struct {
	Body removalBody
}

type removalListOutput struct {
	Body struct {
		Requests []removalBody `json:"requests"`
	}
}

// RegisterRemovalRoutes registers the endpoints that mark a file for
// removal. Atlas removes nothing: it asks the app that owns the library
// to show the file on its review list.
func RegisterRemovalRoutes(api huma.API, svc *removal.Service) {
	huma.Register(api, huma.Operation{
		OperationID: "mark-file-for-removal",
		Method:      http.MethodPost,
		Path:        "/api/v1/files/{id}/removal-request",
		Summary:     "Ask the owning app to review a file for removal",
		Description: "Atlas removes nothing. The app that owns the library (Prism, Pilot) puts the file on its review list, where a person removes or keeps it. A removed file goes to that app's recycle bin. 422 says why the file was not taken (the app does not track it, among others); 502 means the app could not be asked.",
		Tags:        []string{"Removal"},
	}, func(ctx context.Context, in *removalMarkInput) (*removalOutput, error) {
		r, err := svc.Mark(ctx, in.ID, in.Body.KeepFileID, in.Body.Reason)
		var refused *removal.RefusedError
		var unreachable *removal.UnreachableError
		switch {
		case err == nil:
			return &removalOutput{Body: toRemovalBody(r)}, nil
		case errors.Is(err, removal.ErrFileNotFound):
			return nil, huma.Error404NotFound("file not found")
		case errors.As(err, &refused):
			return nil, huma.Error422UnprocessableEntity(refused.Reason)
		case errors.As(err, &unreachable):
			return nil, huma.Error502BadGateway(unreachable.Reason)
		default:
			return nil, huma.NewError(http.StatusInternalServerError, "failed to mark the file", err)
		}
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-removal-requests",
		Method:      http.MethodGet,
		Path:        "/api/v1/removal-requests",
		Summary:     "List files marked for removal",
		Description: "Every file Atlas asked an app to review, with what the app last said of it.",
		Tags:        []string{"Removal"},
	}, func(ctx context.Context, _ *struct{}) (*removalListOutput, error) {
		rows, err := svc.List(ctx)
		if err != nil {
			return nil, huma.NewError(http.StatusInternalServerError, "failed to list removal requests", err)
		}
		out := &removalListOutput{}
		out.Body.Requests = make([]removalBody, 0, len(rows))
		for _, r := range rows {
			out.Body.Requests = append(out.Body.Requests, toRemovalBody(r))
		}
		return out, nil
	})
}
