// Package cleanup finds the clutter a release left in a title's folder
// (release notes, sample clips, packed archives, screenshots) and, when
// a person asks, has the app that owns the title move it to its recycle
// bin. Atlas removes nothing itself.
package cleanup

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/beacon-stack/atlas/internal/core/classify"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/pulse"
)

const maxResponse = 4 << 20

// Asker has an app clean up a movie's folder (Client).
type Asker interface {
	Cleanup(ctx context.Context, baseURL, apiKey, titleID string, paths []string) (removed []string, failed []Failure, err error)
}

// Failure is a file the app could not move.
type Failure struct {
	Path   string `json:"path"`
	Reason string `json:"reason"`
}

// AppRefusedError is the app saying no; nothing was removed.
type AppRefusedError struct{ Detail string }

func (e *AppRefusedError) Error() string { return e.Detail }

// Client asks Prism.
type Client struct{ http *http.Client }

// NewClient returns a Client. A clean-up moves files, across
// filesystems when the bin is elsewhere, so it is given time.
func NewClient(h *http.Client) *Client {
	if h == nil {
		h = &http.Client{Timeout: 10 * time.Minute}
	}
	return &Client{http: h}
}

// SetTransport makes every request go through rt, which counts and times
// them. Call it before the client is used.
func (c *Client) SetTransport(rt http.RoundTripper) { c.http.Transport = rt }

// Cleanup asks the app at baseURL to move the named files of one movie
// to its recycle bin. The app checks every file itself and refuses the
// whole request when one fails.
func (c *Client) Cleanup(ctx context.Context, baseURL, apiKey, titleID string, paths []string) ([]string, []Failure, error) {
	u, err := url.JoinPath(baseURL, "api/v1/movies", url.PathEscape(titleID), "cleanup")
	if err != nil {
		return nil, nil, err
	}
	body, err := json.Marshal(map[string][]string{"paths": paths})
	if err != nil {
		return nil, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("X-Api-Key", apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return nil, nil, err
	}
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusMethodNotAllowed:
		return nil, nil, &AppRefusedError{Detail: "it does not have this movie, or is a version from before clean-up"}
	case resp.StatusCode >= 400 && resp.StatusCode < 500:
		var problem struct {
			Detail string `json:"detail"`
			Title  string `json:"title"`
		}
		_ = json.Unmarshal(raw, &problem)
		detail := problem.Detail
		if detail == "" {
			detail = problem.Title
		}
		if detail == "" {
			detail = "no reason given"
		}
		return nil, nil, &AppRefusedError{Detail: detail}
	case resp.StatusCode != http.StatusOK:
		return nil, nil, fmt.Errorf("the app answered %d", resp.StatusCode)
	}
	var a struct {
		Removed []string  `json:"removed"`
		Failed  []Failure `json:"failed"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, nil, fmt.Errorf("unreadable answer: %w", err)
	}
	return a.Removed, a.Failed, nil
}

// Discoverer finds the apps through Pulse.
type Discoverer interface {
	MediaManagers(ctx context.Context) ([]pulse.Peer, error)
}

// Service lists and removes clutter.
type Service struct {
	db          *sql.DB
	q           *dbgen.Queries
	discover    Discoverer
	asker       Asker
	logger      *slog.Logger
	afterRemove func()
	metrics     *cleanupMetrics // nil when not instrumented
}

// cleanupMetrics counts the clean-ups asked of the apps.
type cleanupMetrics struct {
	requests, files, bytes *prometheus.CounterVec
}

// Instrument counts the clean-ups that are sent to an app. Call it
// before the service is used.
func (s *Service) Instrument(reg prometheus.Registerer) {
	m := &cleanupMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_cleanup_requests_total",
			Help: "Times an app was asked to move clutter to its recycle bin, by app and outcome: ok, refused, failed (no usable answer).",
		}, []string{"source", "outcome"}),
		files: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_cleanup_files_total",
			Help: "Files in those requests, by result: removed (moved to the app's recycle bin) or failed.",
		}, []string{"source", "result"}),
		bytes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_cleanup_removed_bytes_total",
			Help: "Size of the clutter the apps removed. A file with another name on disk is left out: its space is not freed.",
		}, []string{"source"}),
	}
	reg.MustRegister(m.requests, m.files, m.bytes)
	s.metrics = m
}

func (m *cleanupMetrics) asked(app string, err error) {
	if m == nil {
		return
	}
	outcome := "ok"
	var refused *AppRefusedError
	switch {
	case errors.As(err, &refused):
		outcome = "refused"
	case err != nil:
		outcome = "failed"
	}
	m.requests.WithLabelValues(app, outcome).Inc()
}

func (m *cleanupMetrics) removed(r Removed) {
	if m == nil {
		return
	}
	m.files.WithLabelValues(r.App, "removed").Add(float64(r.Files))
	m.files.WithLabelValues(r.App, "failed").Add(float64(len(r.Failed)))
	m.bytes.WithLabelValues(r.App).Add(float64(r.Bytes))
}

// New returns a Service.
func New(db *sql.DB, d Discoverer, a Asker, logger *slog.Logger) *Service {
	return &Service{db: db, q: dbgen.New(db), discover: d, asker: a, logger: logger}
}

// SetAfterRemove sets what runs after files were removed (a scan).
func (s *Service) SetAfterRemove(fn func()) { s.afterRemove = fn }

// ErrFileNotFound: no file with that id.
var ErrFileNotFound = errors.New("file not found")

// RefusedError is Atlas saying no before any app is asked.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

// UnreachableError: the app could not be asked.
type UnreachableError struct{ Reason string }

func (e *UnreachableError) Error() string { return e.Reason }

func refuse(format string, args ...any) error {
	return &RefusedError{Reason: fmt.Sprintf(format, args...)}
}

// Junk is one file a clean-up can remove.
type Junk struct {
	FileID string
	Path   string
	// Name is the path below the title's folder.
	Name      string
	Kind      string // classify.JunkText and so on
	SizeBytes int64
	// Linked: the file has another name somewhere, so removing this
	// one frees no space.
	Linked bool
}

// Candidates is the clutter in the folder of one title.
type Candidates struct {
	App string // the app's name, as Pulse knows it
	// WhyNot says why nothing can be cleaned up here; empty when it
	// can. Files is then empty.
	WhyNot string
	// Folder is the title's folder, relative to its library.
	Folder string
	Files  []Junk

	source  dbgen.Source
	titleID string
}

// Candidates lists the clutter beside the video with the given id. Only
// a video its app tracks, lying directly in a folder directly in the
// library, with no other title's file below that folder, has any: that
// is the one case in which the app will remove something. A file is
// clutter only by classify.JunkKind, and never when an app tracks it or
// the last scan did not find it.
func (s *Service) Candidates(ctx context.Context, fileID string) (Candidates, error) {
	file, err := s.q.GetFile(ctx, fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return Candidates{}, ErrFileNotFound
	}
	if err != nil {
		return Candidates{}, err
	}
	lib, err := s.q.GetLibrary(ctx, file.LibraryID)
	if err != nil {
		return Candidates{}, err
	}
	src, err := s.q.GetSource(ctx, lib.SourceID)
	if err != nil {
		return Candidates{}, err
	}
	c := Candidates{App: src.Name, source: src}
	parts := strings.Split(file.RelPath, "/")
	switch {
	case src.Kind != "movies":
		c.WhyNot = src.Name + " cannot clean up a folder yet"
	case src.RecordsSyncedAt == nil:
		c.WhyNot = "the file list of " + src.Name + " has not been read yet"
	case file.MissingSince != nil:
		c.WhyNot = "the last scan did not find this file"
	case len(parts) != 2:
		c.WhyNot = "the file is not directly in a folder of its own in the library"
	}
	if c.WhyNot != "" {
		return c, nil
	}
	rec, err := s.q.GetOwnerRecordByPath(ctx, dbgen.GetOwnerRecordByPathParams{SourceID: src.ID, Path: file.Path})
	if errors.Is(err, sql.ErrNoRows) {
		c.WhyNot = src.Name + " does not track this file"
		return c, nil
	}
	if err != nil {
		return Candidates{}, err
	}
	c.titleID, c.Folder = rec.TitleID, parts[0]
	others, err := s.q.CountOtherTitlesBelow(ctx, dbgen.CountOtherTitlesBelowParams{
		SourceID: src.ID, TitleID: rec.TitleID, Dir: path.Dir(file.Path),
	})
	if err != nil {
		return Candidates{}, err
	}
	if others > 0 {
		c.WhyNot = "the folder also holds another title"
		return c, nil
	}
	rows, err := s.q.ListFilesInFolder(ctx, dbgen.ListFilesInFolderParams{LibraryID: lib.ID, Folder: c.Folder})
	if err != nil {
		return Candidates{}, err
	}
	for _, r := range rows {
		kind := classify.JunkKind(r.RelPath, r.Class)
		if kind == "" || r.OwnerState == "tracked" {
			continue
		}
		c.Files = append(c.Files, Junk{
			FileID: r.ID, Path: r.Path, Name: strings.TrimPrefix(r.RelPath, c.Folder+"/"),
			Kind: kind, SizeBytes: r.SizeBytes, Linked: r.Nlink > 1,
		})
	}
	return c, nil
}

// Removed is what an app did when asked to clean up.
type Removed struct {
	App    string
	Files  int   // files moved to the app's recycle bin
	Bytes  int64 // their sizes; a linked file's space is not freed
	Failed []Failure
}

// Remove has the app move the named clutter beside the video fileID to
// its recycle bin. Only files Candidates lists now are sent; a named
// file that is no longer one refuses the request, since the person
// agreed to a list that is no longer true. The app checks every file
// again itself. Rows of the files it says it removed are dropped.
func (s *Service) Remove(ctx context.Context, fileID string, junkIDs []string) (Removed, error) {
	if len(junkIDs) == 0 {
		return Removed{}, refuse("no files were chosen")
	}
	c, err := s.Candidates(ctx, fileID)
	if err != nil {
		return Removed{}, err
	}
	if c.WhyNot != "" {
		return Removed{}, refuse("nothing was removed: %s", c.WhyNot)
	}
	byID := make(map[string]Junk, len(c.Files))
	for _, j := range c.Files {
		byID[j.FileID] = j
	}
	byPath := map[string]Junk{}
	var paths []string
	for _, id := range junkIDs {
		j, ok := byID[id]
		if !ok {
			return Removed{}, refuse("the folder has changed since the list was made. Nothing was removed; look at the list again")
		}
		if _, dup := byPath[j.Path]; !dup {
			byPath[j.Path] = j
			paths = append(paths, j.Path)
		}
	}

	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
		return Removed{}, &UnreachableError{Reason: fmt.Sprintf("%s could not be found: %s", c.App, err)}
	}
	var peer *pulse.Peer
	for i := range peers {
		if peers[i].ID == c.source.PulseServiceID {
			peer = &peers[i]
		}
	}
	if peer == nil {
		return Removed{}, &UnreachableError{Reason: c.App + " is not registered with Pulse right now"}
	}

	removed, failed, err := s.asker.Cleanup(ctx, peer.URL, peer.APIKey, c.titleID, paths)
	s.metrics.asked(c.App, err)
	var refused *AppRefusedError
	if errors.As(err, &refused) {
		return Removed{}, refuse("%s removed nothing: %s", c.App, refused.Detail)
	}
	if err != nil {
		// The app may have moved some files before the answer was lost.
		if s.afterRemove != nil {
			s.afterRemove()
		}
		return Removed{}, &UnreachableError{Reason: fmt.Sprintf("%s did not answer the clean-up, and may have removed some of the files: %s. A scan has been started", c.App, err)}
	}

	out := Removed{App: c.App, Failed: failed}
	tx, err := s.db.BeginTx(ctx, nil)
	if err == nil {
		q := s.q.WithTx(tx)
		for _, p := range removed {
			// Only a file that was asked for: the answer is not
			// trusted to name rows.
			j, ok := byPath[p]
			if !ok {
				continue
			}
			if err = q.DeleteFile(ctx, j.FileID); err != nil {
				break
			}
			out.Files++
			if !j.Linked {
				out.Bytes += j.SizeBytes
			}
		}
		if err == nil {
			err = tx.Commit()
		} else {
			_ = tx.Rollback()
		}
	}
	if err != nil {
		// The files are gone all the same; the scan catches up.
		s.logger.Warn("cleanup: could not drop the rows of removed files", "source", c.App, "error", err)
	}
	s.metrics.removed(out)
	s.logger.Info("clutter removed by its app", "source", c.App, "title", c.titleID, "folder", c.Folder,
		"asked", len(paths), "removed", len(removed), "failed", len(failed))
	if s.afterRemove != nil {
		s.afterRemove()
	}
	return out, nil
}
