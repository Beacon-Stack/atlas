package v1

import (
	"context"
	"database/sql"
	"errors"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/duplicates"
)

type duplicateMemberBody struct {
	File        fileBody `json:"file"`
	LinkedPaths []string `json:"linked_paths" doc:"Other names of this same file on disk (hardlinks) inside the libraries. They are one file, not copies"`
	Keeper      bool     `json:"keeper" doc:"The copy Atlas would keep"`
	Reason      string   `json:"reason,omitempty" enum:"tracked,resolution,hdr,bitrate,size,linked,first" doc:"Why it is the keeper. tracked: its app tracks this copy and not the others. linked: it is also linked from elsewhere, so removing it would free nothing. first: nothing tells them apart"`
}

type duplicateGroupBody struct {
	Kind             string                `json:"kind" enum:"title,identical"`
	Key              string                `json:"key" doc:"Identifies the group, for ignoring it"`
	Title            string                `json:"title"`
	Year             int64                 `json:"year,omitempty"`
	Season           *int64                `json:"season,omitempty"`
	Episode          *int64                `json:"episode,omitempty"`
	Edition          string                `json:"edition,omitempty"`
	Part             int64                 `json:"part,omitempty" doc:"For a film split over several files"`
	Members          []duplicateMemberBody `json:"members"`
	ReclaimableBytes int64                 `json:"reclaimable_bytes" doc:"What removing every copy but the keeper would free"`
	Ignored          bool                  `json:"ignored"`
}

type duplicatesInput struct {
	Kind           string `query:"kind" enum:"title,identical" default:"title" doc:"title: the same movie cut or episode in several files. identical: files with the same size and sampled fingerprint"`
	IncludeIgnored bool   `query:"include_ignored" doc:"Also return groups that were ignored"`
}

type duplicatesOutput struct {
	Body struct {
		Groups           []duplicateGroupBody `json:"groups" doc:"Largest saving first"`
		ReclaimableBytes int64                `json:"reclaimable_bytes" doc:"Total over the groups that are not ignored"`
	}
}

type duplicateIgnoreInput struct {
	Body struct {
		Kind string `json:"kind" enum:"title,identical"`
		Key  string `json:"key" minLength:"1" maxLength:"1000"`
	}
}

type duplicateUnignoreInput struct {
	Kind string `query:"kind" enum:"title,identical" required:"true"`
	Key  string `query:"key" minLength:"1" maxLength:"1000" required:"true"`
}

// RegisterDuplicatesRoutes registers the duplicate report. Nothing here
// changes a file.
func RegisterDuplicatesRoutes(api huma.API, db *sql.DB) {
	huma.Register(api, huma.Operation{
		OperationID: "list-duplicates",
		Method:      http.MethodGet,
		Path:        "/api/v1/duplicates",
		Summary:     "List videos that exist more than once",
		Description: "A report only. Names of one file on disk (hardlinks) count as one file. Identical means the same size and the same sampled fingerprint, which is not proof: compare the whole files before deleting one.",
		Tags:        []string{"Duplicates"},
	}, func(ctx context.Context, in *duplicatesInput) (*duplicatesOutput, error) {
		groups, err := duplicates.List(ctx, db, in.Kind, in.IncludeIgnored)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not look for duplicates")
		}
		out := &duplicatesOutput{}
		out.Body.Groups = make([]duplicateGroupBody, 0, len(groups))
		for _, g := range groups {
			b := duplicateGroupBody{
				Kind: g.Kind, Key: g.Key, Title: g.Title, Year: g.Year, Season: g.Season, Episode: g.Episode,
				Edition: g.Edition, Part: g.Part, ReclaimableBytes: g.ReclaimableBytes, Ignored: g.Ignored,
				Members: make([]duplicateMemberBody, 0, len(g.Members)),
			}
			for _, m := range g.Members {
				linked := m.Linked
				if linked == nil {
					linked = []string{}
				}
				b.Members = append(b.Members, duplicateMemberBody{
					File: toFileBody(m.File), LinkedPaths: linked, Keeper: m.Keeper, Reason: m.Reason,
				})
			}
			if !g.Ignored {
				out.Body.ReclaimableBytes += g.ReclaimableBytes
			}
			out.Body.Groups = append(out.Body.Groups, b)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "ignore-duplicate",
		Method:        http.MethodPost,
		Path:          "/api/v1/duplicates/ignore",
		Summary:       "Stop showing a group of duplicates",
		Description:   "For copies kept on purpose, such as a 4K and a 1080p version. The files are not touched.",
		Tags:          []string{"Duplicates"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *duplicateIgnoreInput) (*struct{}, error) {
		if err := duplicates.Ignore(ctx, db, in.Body.Kind, in.Body.Key); err != nil {
			if errors.Is(err, duplicates.ErrBadKind) {
				return nil, huma.Error400BadRequest("unknown kind")
			}
			return nil, huma.Error500InternalServerError("could not ignore the group")
		}
		return nil, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "unignore-duplicate",
		Method:        http.MethodDelete,
		Path:          "/api/v1/duplicates/ignore",
		Summary:       "Show an ignored group of duplicates again",
		Tags:          []string{"Duplicates"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *duplicateUnignoreInput) (*struct{}, error) {
		if err := duplicates.Unignore(ctx, db, in.Kind, in.Key); err != nil {
			if errors.Is(err, duplicates.ErrBadKind) {
				return nil, huma.Error400BadRequest("unknown kind")
			}
			return nil, huma.Error500InternalServerError("could not restore the group")
		}
		return nil, nil
	})
}
