// Package naming finds the files whose names differ from the ones Pilot
// and Prism give the files they import now, by asking each app what it
// would rename, and can ask an app to rename the files of one title.
//
// Atlas renames nothing itself. The list is made from dry runs of the
// apps' own rename, which answer with the names and change no file. A
// rename happens only when a person asks for it (Service.Rename), and
// then the app that tracks the files does it.
package naming

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

// Proposal is one file an app would rename.
type Proposal struct {
	FileID  string // the app's id for the file
	TitleID string // the app's id for the movie or series
	Path    string
	NewPath string
	// Subtitle files the app would move with it.
	ExtraFiles int
	// Scoped: the app said which scope its answer is for, so it can be
	// asked to change only the file's name or only its folder.
	Scoped bool
}

// Scopes an app that has them can be asked for.
const (
	ScopeFile   = "file"   // the file's name, in the folder it is in
	ScopeFolder = "folder" // the title's folder, file names untouched
	ScopeBoth   = "both"
)

// Move is one file that went from one path to another.
type Move struct {
	Path    string
	NewPath string
}

// AppRefusedError is an app's refusal to rename, in its words. The apps
// stop at the first trouble but keep what they had renamed by then, so
// some files of the title may have their new names.
type AppRefusedError struct{ Detail string }

func (e *AppRefusedError) Error() string { return e.Detail }

// ErrNotDryRun means an app answered a dry run without saying it was
// one. Such an app may have renamed the files, so it is not asked again
// in that round.
var ErrNotDryRun = errors.New("the app did not confirm that it only previewed the rename")

const maxResponse = 16 << 20

// The apps' rename endpoints rename for real unless dry_run=true is in
// the address. dryRunQuery is on every request but the one Rename makes.
const (
	dryRunQuery = "?dry_run=true"
	applyQuery  = "?dry_run=false"
)

// Client asks Pilot and Prism for a dry run of their rename, one title
// at a time.
type Client struct {
	http *http.Client
}

// NewClient returns a client. A nil httpClient uses one with a 30-second
// timeout per request.
func NewClient(httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 30 * time.Second}
	}
	return &Client{http: httpClient}
}

// SetTransport makes every request go through rt, which counts and times
// them. Call it before the client is used.
func (c *Client) SetTransport(rt http.RoundTripper) { c.http.Transport = rt }

// renameURL is the only place a rename address is built. query is
// dryRunQuery, or applyQuery from Rename alone. scope is empty for an
// app's one way of renaming.
func renameURL(baseURL, kind, titleID, query, scope string) (string, error) {
	if scope != "" {
		query += "&scope=" + url.QueryEscape(scope)
	}
	var titles string
	switch kind {
	case "movies":
		titles = "movies"
	case "tv":
		titles = "series"
	default:
		return "", fmt.Errorf("unknown kind %q", kind)
	}
	return strings.TrimRight(baseURL, "/") + "/api/v1/" + titles + "/" + url.PathEscape(titleID) + "/rename" + query, nil
}

// Proposals returns what the app at baseURL would rename among the files
// of the given movies or series. kind is "tv" (Pilot) or "movies"
// (Prism). The list is all or nothing: one failed request fails it. A
// title the app no longer has (404) has nothing to rename.
//
// scope is ScopeFile, ScopeFolder or ScopeBoth, or empty for the widest
// the app has: Prism is then asked for file and folder (a Prism from
// before scopes ignores that and answers for the file), and Pilot, which
// has one way of renaming, is asked plainly.
func (c *Client) Proposals(ctx context.Context, kind, baseURL, apiKey string, titleIDs []string, scope string) ([]Proposal, error) {
	if scope == "" && kind == "movies" {
		scope = ScopeBoth
	}
	var out []Proposal
	for _, id := range titleIDs {
		u, err := renameURL(baseURL, kind, id, dryRunQuery, scope)
		if err != nil {
			return nil, err
		}
		status, detail, a, err := c.post(ctx, u, apiKey)
		if err != nil {
			return nil, err
		}
		if status == http.StatusNotFound {
			continue
		}
		if status != http.StatusOK {
			return nil, fmt.Errorf("the dry run for title %s was answered with %d: %s", id, status, detail)
		}
		if a.DryRun == nil || !*a.DryRun {
			return nil, fmt.Errorf("title %s: %w", id, ErrNotDryRun)
		}
		for _, r := range a.Renamed {
			if r.NewPath != r.OldPath {
				out = append(out, Proposal{
					FileID: r.FileID, TitleID: id, Path: r.OldPath, NewPath: r.NewPath, ExtraFiles: len(r.Extras),
					Scoped: a.Scope != "" && a.Scope == scope,
				})
			}
		}
	}
	return out, nil
}

// Rename asks the app to rename the files of one movie or series to its
// configured format, for real. scope is as for Proposals, and empty
// means the app's one way of renaming. It returns every file the app
// moved, subtitle files included, and the folders it renamed as a whole
// (everything inside one moved with it). An *AppRefusedError is the app
// saying no.
//
// This is the one request in Atlas that changes files, and the app makes
// the change. Only Service.Rename calls it, after a person asked.
func (c *Client) Rename(ctx context.Context, kind, baseURL, apiKey, titleID, scope string) (files, folders []Move, err error) {
	u, err := renameURL(baseURL, kind, titleID, applyQuery, scope)
	if err != nil {
		return nil, nil, err
	}
	status, detail, a, err := c.post(ctx, u, apiKey)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case status == http.StatusOK:
	case status == http.StatusNotFound:
		return nil, nil, &AppRefusedError{Detail: "it no longer has this title"}
	case status >= 400 && status < 500:
		return nil, nil, &AppRefusedError{Detail: detail}
	default:
		return nil, nil, fmt.Errorf("the rename was answered with %d: %s", status, detail)
	}
	if a.DryRun != nil && *a.DryRun {
		return nil, nil, &AppRefusedError{Detail: "it only previewed the rename and changed nothing"}
	}
	var out []Move
	for _, r := range a.Renamed {
		out = append(out, Move{Path: r.OldPath, NewPath: r.NewPath})
		for _, e := range r.Extras {
			if path.IsAbs(e.OldPath) && path.IsAbs(e.NewPath) {
				out = append(out, Move{Path: e.OldPath, NewPath: e.NewPath})
			}
		}
	}
	for _, f := range a.Folders {
		if path.IsAbs(f.OldPath) && path.IsAbs(f.NewPath) {
			folders = append(folders, Move{Path: f.OldPath, NewPath: f.NewPath})
		}
	}
	return out, folders, nil
}

// answer is what both apps say to a rename, dry or not.
type answer struct {
	DryRun *bool `json:"dry_run"`
	// The scope the app applied; only an app that has scopes says one.
	Scope   string `json:"scope"`
	Folders []struct {
		OldPath string `json:"old_path"`
		NewPath string `json:"new_path"`
	} `json:"folders"`
	Renamed []struct {
		FileID  string `json:"file_id"`
		OldPath string `json:"old_path"`
		NewPath string `json:"new_path"`
		Extras  []struct {
			OldPath string `json:"old_path"`
			NewPath string `json:"new_path"`
		} `json:"extra_files"`
	} `json:"renamed"`
}

// post makes one rename request. For an answer other than 200 it
// returns the status and the app's explanation.
func (c *Client) post(ctx context.Context, rawURL, apiKey string) (status int, detail string, a answer, err error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, nil)
	if err != nil {
		return 0, "", a, err
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return 0, "", a, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return 0, "", a, err
	}
	if resp.StatusCode != http.StatusOK {
		var problem struct {
			Detail string `json:"detail"`
			Title  string `json:"title"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(body, &problem)
		detail = problem.Detail
		if len(problem.Errors) > 0 && problem.Errors[0].Message != "" {
			detail = problem.Errors[0].Message
		}
		if detail == "" {
			detail = problem.Title
		}
		if detail == "" {
			detail = "no reason given"
		}
		return resp.StatusCode, detail, a, nil
	}
	if len(body) > maxResponse {
		return 0, "", a, fmt.Errorf("%s: answer too large", req.URL.Path)
	}
	if err := json.Unmarshal(body, &a); err != nil {
		return 0, "", a, fmt.Errorf("%s: unreadable answer: %w", req.URL.Path, err)
	}
	for _, r := range a.Renamed {
		if r.FileID == "" || !path.IsAbs(r.OldPath) || !path.IsAbs(r.NewPath) {
			return 0, "", a, fmt.Errorf("%s: a rename without a file id or with a path that is not absolute", req.URL.Path)
		}
	}
	return http.StatusOK, "", a, nil
}
