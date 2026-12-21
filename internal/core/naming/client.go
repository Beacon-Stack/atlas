// Package naming finds the files whose names differ from the ones Pilot
// and Prism give the files they import now, by asking each app what it
// would rename.
//
// It is a preview. Atlas renames nothing and asks no app to rename
// anything: every request it makes is a dry run of the app's own rename,
// which answers with the names and changes no file.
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
	Path    string
	NewPath string
	// Subtitle files the app would move with it.
	ExtraFiles int
}

// ErrNotDryRun means an app answered a dry run without saying it was
// one. Such an app may have renamed the files, so it is not asked again
// in that round.
var ErrNotDryRun = errors.New("the app did not confirm that it only previewed the rename")

const maxResponse = 16 << 20

// dryRunQuery is on every request this package makes. The apps' rename
// endpoints rename for real without it.
const dryRunQuery = "?dry_run=true"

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

// renameURL is the only place a rename address is built.
func renameURL(baseURL, kind, titleID string) (string, error) {
	var titles string
	switch kind {
	case "movies":
		titles = "movies"
	case "tv":
		titles = "series"
	default:
		return "", fmt.Errorf("unknown kind %q", kind)
	}
	return strings.TrimRight(baseURL, "/") + "/api/v1/" + titles + "/" + url.PathEscape(titleID) + "/rename" + dryRunQuery, nil
}

// Proposals returns what the app at baseURL would rename among the files
// of the given movies or series. kind is "tv" (Pilot) or "movies"
// (Prism). The list is all or nothing: one failed request fails it. A
// title the app no longer has (404) has nothing to rename.
func (c *Client) Proposals(ctx context.Context, kind, baseURL, apiKey string, titleIDs []string) ([]Proposal, error) {
	var out []Proposal
	for _, id := range titleIDs {
		u, err := renameURL(baseURL, kind, id)
		if err != nil {
			return nil, err
		}
		got, err := c.dryRun(ctx, u, apiKey)
		if err != nil {
			return nil, err
		}
		out = append(out, got...)
	}
	return out, nil
}

func (c *Client) dryRun(ctx context.Context, rawURL, apiKey string) ([]Proposal, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %d", req.URL.Path, resp.StatusCode)
	}
	if len(body) > maxResponse {
		return nil, fmt.Errorf("%s: answer too large", req.URL.Path)
	}
	var answer struct {
		DryRun  *bool `json:"dry_run"`
		Renamed []struct {
			FileID  string `json:"file_id"`
			OldPath string `json:"old_path"`
			NewPath string `json:"new_path"`
			Extras  []struct {
				OldPath string `json:"old_path"`
			} `json:"extra_files"`
		} `json:"renamed"`
	}
	if err := json.Unmarshal(body, &answer); err != nil {
		return nil, fmt.Errorf("%s: unreadable answer: %w", req.URL.Path, err)
	}
	if answer.DryRun == nil || !*answer.DryRun {
		return nil, fmt.Errorf("%s: %w", req.URL.Path, ErrNotDryRun)
	}
	out := make([]Proposal, 0, len(answer.Renamed))
	for _, r := range answer.Renamed {
		if r.FileID == "" || !path.IsAbs(r.OldPath) || !path.IsAbs(r.NewPath) {
			return nil, fmt.Errorf("%s: a rename without a file id or with a path that is not absolute", req.URL.Path)
		}
		if r.NewPath == r.OldPath {
			continue
		}
		out = append(out, Proposal{FileID: r.FileID, Path: r.OldPath, NewPath: r.NewPath, ExtraFiles: len(r.Extras)})
	}
	return out, nil
}
