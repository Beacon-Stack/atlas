package v1

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/beacon-stack/atlas/internal/core/scan"
	"github.com/beacon-stack/atlas/internal/core/sources"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
)

type sourceBody struct {
	ID           string `json:"id"`
	Name         string `json:"name" doc:"The app's name in Pulse"`
	Kind         string `json:"kind" enum:"tv,movies" doc:"What its libraries hold"`
	APIURL       string `json:"api_url" doc:"Where Atlas reaches the app"`
	Status       string `json:"status" doc:"Pulse's view of the app (online, degraded, offline, unknown), or unregistered once Pulse no longer lists it"`
	LastSyncedAt string `json:"last_synced_at,omitempty" doc:"When Atlas last read its libraries, RFC3339 UTC"`
	SyncError    string `json:"sync_error,omitempty" doc:"Why the last read of its libraries failed"`
	// Its list of tracked files, which Atlas compares with the disk.
	RecordsSyncedAt    string `json:"records_synced_at,omitempty" doc:"When Atlas last read the complete list of files the app tracks, RFC3339 UTC"`
	RecordsError       string `json:"records_error,omitempty" doc:"Why the last list was not used: it could not be read, or was held back. The previous list stays in use"`
	RecordCount        int64  `json:"record_count" doc:"Files the app tracks, as of records_synced_at"`
	RecordsWithoutFile int64  `json:"records_without_file" doc:"Of those, files Atlas did not find on disk"`
}

type libraryBody struct {
	ID          string `json:"id"`
	SourceID    string `json:"source_id"`
	SourceName  string `json:"source_name"`
	Kind        string `json:"kind" enum:"tv,movies"`
	Name        string `json:"name"`
	RootPath    string `json:"root_path" doc:"The folder, as the owning app and Atlas both see it"`
	State       string `json:"state" enum:"unknown,ok,unreachable,empty,excluded" doc:"Whether Atlas can see the folder; only ok libraries are scanned"`
	StateDetail string `json:"state_detail,omitempty" doc:"Why the state is not ok"`
	// The four fields below describe a library no app claims any more.
	OwnerProblem      string `json:"owner_problem,omitempty" enum:"unlisted,source_gone" doc:"unlisted: its app no longer lists it. source_gone: its app is no longer in Pulse. Absent while the library has an owner"`
	OwnerMissingSince string `json:"owner_missing_since,omitempty" doc:"When Atlas first found it without an owner, RFC3339 UTC"`
	Kept              bool   `json:"kept" doc:"A person chose to keep it in Atlas without an owner"`
	NeedsAttention    bool   `json:"needs_attention" doc:"It has no owner and nobody has chosen yet whether to keep it"`
	// What the last scan found. Files a scan did not find are not counted.
	FileCount     int64  `json:"file_count"`
	VideoCount    int64  `json:"video_count" doc:"Video files, not counting samples and extras"`
	TotalBytes    int64  `json:"total_bytes"`
	LastScanAt    string `json:"last_scan_at,omitempty" doc:"When the last scan that recorded anything finished, RFC3339 UTC"`
	LastScanError string `json:"last_scan_error,omitempty" doc:"Why the last scan recorded nothing, or held something back"`
	Scanning      bool   `json:"scanning" doc:"A scan of this library is running"`
	ScanFound     int    `json:"scan_found" doc:"Files the running scan has seen so far"`
	ScanStage     string `json:"scan_stage,omitempty" enum:"files,details,fingerprints" doc:"files: listing the folder. details: reading each video's tracks. fingerprints: sampling each video's bytes"`
	ProbeDone     int    `json:"probe_done" doc:"Videos done so far in the details or fingerprints stage"`
	ProbeTotal    int    `json:"probe_total" doc:"Videos that stage has to go through"`
	// How the files compare with what the owning app tracks.
	TrackedCount   int64  `json:"tracked_count" doc:"Files the owning app has a record for"`
	UntrackedCount int64  `json:"untracked_count" doc:"Videos the owning app has no record for"`
	OwnershipAt    string `json:"ownership_at,omitempty" doc:"When the two counts were last worked out, RFC3339 UTC"`
	OwnershipError string `json:"ownership_error,omitempty" doc:"Why the last comparison could not be made; the counts are from the one before"`
	// Folders the last scan could not read.
	UnreadableFolders []unreadableFolderBody `json:"unreadable_folders" doc:"Folders inside the library that the last scan could not read. Their files are not listed; files Atlas knew there before stay as they were"`
}

type unreadableFolderBody struct {
	Path   string `json:"path" doc:"Full path of the folder"`
	Detail string `json:"detail" doc:"Why it could not be read, such as permission denied"`
	Since  string `json:"since" doc:"When a scan first could not read it, RFC3339 UTC"`
}

type libraryIDInput struct {
	ID string `path:"id" doc:"Library id"`
}

type sourcesOutput struct {
	Body struct {
		Sources      []sourceBody `json:"sources"`
		LastSyncAt   string       `json:"last_sync_at,omitempty" doc:"When the last sync finished, RFC3339 UTC"`
		LastSyncErr  string       `json:"last_sync_error,omitempty" doc:"Why Atlas could not ask Pulse for its apps"`
		PulseEnabled bool         `json:"pulse_enabled" doc:"False when no Pulse address is configured: Atlas then has no way to find libraries"`
	}
}

type librariesOutput struct {
	Body struct {
		Libraries []libraryBody `json:"libraries"`
	}
}

// SourcesDeps is what the source and library endpoints need.
type SourcesDeps struct {
	Sources *sources.Service
	// PulseEnabled reports whether a Pulse address is configured.
	PulseEnabled func() bool
	// Scanner reports running scans. Nil leaves scan state out.
	Scanner *scan.Scanner
	// DB is read for ownership counts. Nil leaves them out.
	DB *sql.DB
}

// RegisterSourcesRoutes registers the source and library endpoints.
func RegisterSourcesRoutes(api huma.API, deps SourcesDeps) {
	listSources := func(ctx context.Context) (*sourcesOutput, error) {
		rows, err := deps.Sources.Sources(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the sources")
		}
		last := deps.Sources.Last()
		orphaned := map[string]int64{}
		if deps.DB != nil {
			counts, err := dbgen.New(deps.DB).CountRecordsWithoutFile(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("could not count the records")
			}
			for _, c := range counts {
				orphaned[c.SourceID] = c.Records
			}
		}
		out := &sourcesOutput{}
		out.Body.Sources = make([]sourceBody, 0, len(rows))
		for _, r := range rows {
			b := sourceBody{ID: r.ID, Name: r.Name, Kind: r.Kind, APIURL: r.ApiUrl, Status: r.Status, SyncError: last.SourceErrors[r.ID]}
			if r.LastSyncedAt != nil {
				b.LastSyncedAt = *r.LastSyncedAt
			}
			b.RecordsError, b.RecordCount, b.RecordsWithoutFile = r.RecordsError, r.RecordCount, orphaned[r.ID]
			if r.RecordsSyncedAt != nil {
				b.RecordsSyncedAt = *r.RecordsSyncedAt
			}
			out.Body.Sources = append(out.Body.Sources, b)
		}
		if !last.At.IsZero() {
			out.Body.LastSyncAt = last.At.UTC().Format(time.RFC3339)
		}
		out.Body.LastSyncErr = last.Error
		out.Body.PulseEnabled = deps.PulseEnabled != nil && deps.PulseEnabled()
		return out, nil
	}

	huma.Register(api, huma.Operation{
		OperationID: "list-sources",
		Method:      http.MethodGet,
		Path:        "/api/v1/sources",
		Summary:     "List the apps whose libraries Atlas reads",
		Tags:        []string{"Libraries"},
	}, func(ctx context.Context, _ *struct{}) (*sourcesOutput, error) {
		return listSources(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "sync-sources",
		Method:      http.MethodPost,
		Path:        "/api/v1/sources/sync",
		Summary:     "Ask Pulse and each app for their libraries now",
		Description: "Waits for the sync to finish. A failure to reach Pulse or an app is reported in the answer, not as an error status.",
		Tags:        []string{"Libraries"},
	}, func(ctx context.Context, _ *struct{}) (*sourcesOutput, error) {
		// The outcome, good or bad, is in Last(); listSources reports it.
		_, _ = deps.Sources.Sync(ctx)
		return listSources(ctx)
	})

	huma.Register(api, huma.Operation{
		OperationID: "list-libraries",
		Method:      http.MethodGet,
		Path:        "/api/v1/libraries",
		Summary:     "List the libraries Atlas knows about",
		Tags:        []string{"Libraries"},
	}, func(ctx context.Context, _ *struct{}) (*librariesOutput, error) {
		srcs, err := deps.Sources.Sources(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the sources")
		}
		byID := make(map[string]sourceBody, len(srcs))
		for _, s := range srcs {
			byID[s.ID] = sourceBody{Name: s.Name, Kind: s.Kind, Status: s.Status}
		}
		rows, err := deps.Sources.Libraries(ctx)
		if err != nil {
			return nil, huma.Error500InternalServerError("could not read the libraries")
		}
		records := map[string]dbgen.Source{}
		for _, src := range srcs {
			records[src.ID] = src
		}
		type ownerCounts struct{ tracked, untracked int64 }
		owned := map[string]ownerCounts{}
		if deps.DB != nil {
			counts, err := dbgen.New(deps.DB).CountOwnerStatesByLibrary(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("could not count the files")
			}
			for _, c := range counts {
				oc := owned[c.LibraryID]
				if c.OwnerState == "tracked" {
					oc.tracked = c.Files
				} else {
					oc.untracked = c.Files
				}
				owned[c.LibraryID] = oc
			}
		}
		blind := map[string][]unreadableFolderBody{}
		if deps.DB != nil {
			folders, err := dbgen.New(deps.DB).ListUnreadableFolders(ctx)
			if err != nil {
				return nil, huma.Error500InternalServerError("could not read the unreadable folders")
			}
			for _, f := range folders {
				blind[f.LibraryID] = append(blind[f.LibraryID], unreadableFolderBody{Path: f.Path, Detail: f.Detail, Since: f.Since})
			}
		}
		var scanning map[string]scan.Status
		if deps.Scanner != nil {
			scanning = deps.Scanner.Statuses()
		}
		out := &librariesOutput{}
		out.Body.Libraries = make([]libraryBody, 0, len(rows))
		for _, r := range rows {
			b := libraryBody{
				ID: r.ID, SourceID: r.SourceID, SourceName: byID[r.SourceID].Name, Kind: byID[r.SourceID].Kind,
				Name: r.Name, RootPath: r.RootPath, State: r.State, StateDetail: r.StateDetail,
				FileCount: r.FileCount, VideoCount: r.VideoCount, TotalBytes: r.TotalBytes,
				LastScanError: r.LastScanError,
				Scanning:      scanning[r.ID].Running, ScanFound: scanning[r.ID].Found,
				ScanStage: scanning[r.ID].Stage, ProbeDone: scanning[r.ID].ProbeDone, ProbeTotal: scanning[r.ID].ProbeTotal,
			}
			if r.LastScanAt != nil {
				b.LastScanAt = *r.LastScanAt
			}
			b.TrackedCount, b.UntrackedCount = owned[r.ID].tracked, owned[r.ID].untracked
			b.UnreadableFolders = blind[r.ID]
			if b.UnreadableFolders == nil {
				b.UnreadableFolders = []unreadableFolderBody{}
			}
			b.OwnershipError = records[r.SourceID].RecordsError
			if at := records[r.SourceID].RecordsSyncedAt; at != nil {
				b.OwnershipAt = *at
			}
			if r.OwnerMissingSince != nil {
				b.OwnerMissingSince = *r.OwnerMissingSince
				b.OwnerProblem = "unlisted"
				if byID[r.SourceID].Status == sources.StatusUnregistered {
					b.OwnerProblem = "source_gone"
				}
				b.Kept = r.KeepWithoutOwner != 0
				b.NeedsAttention = !b.Kept
			}
			out.Body.Libraries = append(out.Body.Libraries, b)
		}
		return out, nil
	})

	huma.Register(api, huma.Operation{
		OperationID:   "keep-library",
		Method:        http.MethodPost,
		Path:          "/api/v1/libraries/{id}/keep",
		Summary:       "Keep a library that no longer has an owner",
		Description:   "Atlas keeps everything it recorded about the library and stops asking. Refused with 409 while an app still lists the library.",
		Tags:          []string{"Libraries"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *libraryIDInput) (*struct{}, error) {
		return nil, ownerlessError(deps.Sources.Keep(ctx, in.ID))
	})

	huma.Register(api, huma.Operation{
		OperationID:   "remove-library",
		Method:        http.MethodDelete,
		Path:          "/api/v1/libraries/{id}",
		Summary:       "Remove a library that no longer has an owner from Atlas",
		Description:   "Deletes what Atlas recorded about the library. No file on disk is touched. Refused with 409 while an app still lists the library.",
		Tags:          []string{"Libraries"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, in *libraryIDInput) (*struct{}, error) {
		return nil, ownerlessError(deps.Sources.Remove(ctx, in.ID))
	})
}

func ownerlessError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, sources.ErrLibraryNotFound):
		return huma.Error404NotFound("library not found")
	case errors.Is(err, sources.ErrLibraryHasOwner):
		return huma.Error409Conflict("this library still has an owner; remove it in the app that manages it")
	default:
		return huma.Error500InternalServerError("could not change the library")
	}
}
