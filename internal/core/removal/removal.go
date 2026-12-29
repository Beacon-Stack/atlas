// Package removal asks the app that owns a library to put a file on its
// review list, and remembers that it asked.
//
// Atlas removes nothing. A person marks a file here; Prism or Pilot
// shows it to them again, checks it, and removes it only when they
// confirm there. This package makes one request to the app and reads
// the answer back later. It never touches the media folders.
package removal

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
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/pulse"
)

// Statuses, as the owning app reports them.
const (
	StatusPending   = "pending"
	StatusChecking  = "checking" // approved; the app checks the file and moves it to its recycle bin
	StatusRemoved   = "removed"
	StatusDismissed = "dismissed"
)

// Reasons sent to the app.
const (
	ReasonDuplicateTitle     = "duplicate_title"
	ReasonDuplicateIdentical = "duplicate_identical"
	ReasonOther              = "other"
)

// ErrFileNotFound is returned for an unknown file id.
var ErrFileNotFound = errors.New("file not found")

// RefusedError says why a file was not marked. Its text is for a person.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

func refuse(format string, args ...any) error {
	return &RefusedError{Reason: fmt.Sprintf(format, args...)}
}

// UnreachableError means the owning app could not be asked.
type UnreachableError struct{ Reason string }

func (e *UnreachableError) Error() string { return e.Reason }

// Request is one file marked for removal.
type Request struct {
	FileID      string
	SourceID    string
	App         string // the owning app's name, as Pulse knows it
	Status      string
	Detail      string // why the app last left the file alone
	RequestedAt string
	CheckedAt   string
}

// Discoverer finds the owning apps and their API keys. *pulse.Manager
// implements it.
type Discoverer interface {
	MediaManagers(ctx context.Context) ([]pulse.Peer, error)
}

// refreshEvery is how often, at most, the apps are asked what became of
// the requests that still wait.
const refreshEvery = 15 * time.Second

const maxResponse = 1 << 20

// maxOtherNames is how many other names of one file a request carries;
// the apps take no more.
const maxOtherNames = 8

// Service marks files and follows what the apps decide.
type Service struct {
	q        *dbgen.Queries
	discover Discoverer
	http     *http.Client
	marks    *prometheus.CounterVec // nil when not instrumented
	logger   *slog.Logger
	now      func() time.Time

	// mu guards the two fields below and nothing else: it is never held
	// while an app is asked.
	mu         sync.Mutex
	refreshed  time.Time
	refreshing bool
}

// New builds the service. A nil httpClient uses one with a 15-second
// timeout per request.
func New(db *sql.DB, discover Discoverer, httpClient *http.Client, logger *slog.Logger) *Service {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 15 * time.Second}
	}
	return &Service{q: dbgen.New(db), discover: discover, http: httpClient, logger: logger, now: time.Now}
}

// SetTransport makes every request go through rt, which counts and times
// them. Call it before the service is used.
func (s *Service) SetTransport(rt http.RoundTripper) { s.http.Transport = rt }

// Instrument counts the requests to remove a file that are sent to an
// app. Call it before the service is used.
func (s *Service) Instrument(reg prometheus.Registerer) {
	s.marks = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "atlas_removal_marks_total",
		Help: "Times an app was asked to review a file for removal, by app and outcome: ok (it took the request), refused, failed (no usable answer).",
	}, []string{"source", "outcome"})
	reg.MustRegister(s.marks)
}

// countMark counts one request, sorted by its answer as Mark sorts it.
func (s *Service) countMark(app string, status int, remoteID string, err error) {
	if s.marks == nil {
		return
	}
	outcome := "failed"
	switch {
	case err != nil:
	case status == http.StatusOK || status == http.StatusCreated:
		if remoteID != "" {
			outcome = "ok"
		}
	case status == http.StatusUnprocessableEntity || status == http.StatusBadRequest || status == http.StatusConflict ||
		status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		outcome = "refused"
	}
	s.marks.WithLabelValues(app, outcome).Inc()
}

// remote is the part of the app's answer Atlas reads.
type remote struct {
	ID        string `json:"id"`
	Status    string `json:"status"`
	LastError string `json:"last_error"`
}

// Mark asks the app that owns fileID's library to put the file on its
// review list. keepFileID is the copy that is kept when the file is a
// duplicate, or empty. Marking a file that already waits is harmless:
// the app answers with the waiting request.
func (s *Service) Mark(ctx context.Context, fileID, keepFileID, reason string) (Request, error) {
	file, src, err := s.fileAndSource(ctx, fileID)
	if err != nil {
		return Request{}, err
	}
	if file.MissingSince != nil {
		return Request{}, refuse("the last scan did not find this file")
	}
	if file.OwnerState == ownerUntracked {
		// The app removes only files it has a record of. Not asking saves
		// a refusal; the app checks again in any case.
		return Request{}, refuse("%s does not track this file, so it does not remove it", src.Name)
	}
	body := map[string]any{
		"path": file.Path, "size_bytes": file.SizeBytes, "modified_at_ns": file.MtimeNs,
		"reason": ReasonOther, "requested_by": "atlas",
	}
	if keepFileID != "" {
		if keepFileID == fileID {
			return Request{}, refuse("the copy to keep is the file itself")
		}
		keep, keepSrc, err := s.fileAndSource(ctx, keepFileID)
		if err != nil {
			return Request{}, refuse("the copy to keep is not known to Atlas any more")
		}
		if keep.MissingSince != nil {
			return Request{}, refuse("the last scan did not find the copy to keep")
		}
		if keepSrc.ID != src.ID {
			return Request{}, refuse("the copy to keep is in a library of %s, which %s cannot check", keepSrc.Name, src.Name)
		}
		switch reason {
		case ReasonDuplicateTitle, ReasonDuplicateIdentical:
			body["reason"] = reason
		case "", ReasonOther:
		default:
			return Request{}, refuse("unknown reason %q", reason)
		}
		body["keep_path"] = keep.Path
	} else if reason != "" && reason != ReasonOther {
		return Request{}, refuse("a duplicate needs the copy that is kept")
	}

	// Other names of this same file inside the app's libraries go with
	// it: leaving one behind would keep the file. The app checks that
	// each really is the same file before it removes any.
	others, err := s.q.ListOtherNamesOfFile(ctx, fileID)
	if err != nil {
		return Request{}, fmt.Errorf("reading the file's other names: %w", err)
	}
	if len(others) > maxOtherNames {
		return Request{}, refuse("this file has %d other names in the library, more than can be removed in one request", len(others))
	}
	if len(others) > 0 {
		body["also_paths"] = others
	}

	peer, err := s.peer(ctx, src)
	if err != nil {
		return Request{}, err
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Request{}, err
	}
	var got remote
	status, detail, err := s.call(ctx, http.MethodPost, peer, "/api/v1/removal-requests", payload, &got)
	s.countMark(src.Name, status, got.ID, err)
	if err != nil {
		return Request{}, &UnreachableError{Reason: fmt.Sprintf("%s could not be asked: %s", src.Name, err)}
	}
	switch {
	case status == http.StatusOK || status == http.StatusCreated:
	case status == http.StatusUnprocessableEntity || status == http.StatusBadRequest || status == http.StatusConflict:
		return Request{}, refuse("%s refused: %s", src.Name, detail)
	case status == http.StatusNotFound || status == http.StatusMethodNotAllowed:
		return Request{}, refuse("this version of %s cannot take removal requests", src.Name)
	default:
		return Request{}, &UnreachableError{Reason: fmt.Sprintf("%s answered %d", src.Name, status)}
	}
	if got.ID == "" {
		return Request{}, &UnreachableError{Reason: src.Name + " gave an answer Atlas could not read"}
	}
	if !knownStatus(got.Status) {
		got.Status = StatusPending
	}
	now := s.now().UTC().Format(time.RFC3339)
	if err := s.q.UpsertRemovalRequest(ctx, dbgen.UpsertRemovalRequestParams{
		FileID: fileID, SourceID: src.ID, RemoteID: got.ID, Status: got.Status, Detail: got.LastError,
		RequestedAt: now, CheckedAt: now,
	}); err != nil {
		return Request{}, fmt.Errorf("recording the request: %w", err)
	}
	s.logger.InfoContext(ctx, "file marked for removal", "path", file.Path, "app", src.Name)
	return Request{FileID: fileID, SourceID: src.ID, App: src.Name, Status: got.Status, Detail: got.LastError, RequestedAt: now, CheckedAt: now}, nil
}

// List returns every file that was marked, newest first. Requests that
// still wait are first checked with their apps, at most every 15
// seconds; an app that does not answer leaves its requests as they were.
func (s *Service) List(ctx context.Context) ([]Request, error) {
	s.refresh(ctx)
	rows, err := s.q.ListRemovalRequests(ctx)
	if err != nil {
		return nil, fmt.Errorf("listing removal requests: %w", err)
	}
	names := map[string]string{}
	if sources, err := s.q.ListSources(ctx); err == nil {
		for _, src := range sources {
			names[src.ID] = src.Name
		}
	}
	out := make([]Request, 0, len(rows))
	for _, r := range rows {
		out = append(out, Request{
			FileID: r.FileID, SourceID: r.SourceID, App: names[r.SourceID], Status: r.Status, Detail: r.Detail,
			RequestedAt: r.RequestedAt, CheckedAt: r.CheckedAt,
		})
	}
	return out, nil
}

func (s *Service) refresh(ctx context.Context) {
	// Only one caller asks the apps, and the lock is let go before it
	// does: an app that hangs must not hold up every reader of the list.
	s.mu.Lock()
	if s.refreshing || s.now().Sub(s.refreshed) < refreshEvery {
		s.mu.Unlock()
		return
	}
	s.refreshing = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.refreshing = false
		s.refreshed = s.now()
		s.mu.Unlock()
	}()

	rows, err := s.q.ListRemovalRequests(ctx)
	if err != nil {
		return
	}
	var waiting []dbgen.RemovalRequest
	for _, r := range rows {
		if r.Status == StatusPending || r.Status == StatusChecking {
			waiting = append(waiting, r)
		}
	}
	if len(waiting) == 0 {
		return
	}
	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
		return
	}
	sources, err := s.q.ListSources(ctx)
	if err != nil {
		return
	}
	peerOf := map[string]pulse.Peer{}
	for _, src := range sources {
		for _, p := range peers {
			if p.ID == src.PulseServiceID {
				peerOf[src.ID] = p
			}
		}
	}
	for _, r := range waiting {
		peer, ok := peerOf[r.SourceID]
		if !ok {
			continue
		}
		var got remote
		status, _, err := s.call(ctx, http.MethodGet, peer, "/api/v1/removal-requests/"+url.PathEscape(r.RemoteID), nil, &got)
		if err != nil {
			continue
		}
		at := s.now().UTC().Format(time.RFC3339)
		switch {
		case status == http.StatusOK && knownStatus(got.Status):
			_ = s.q.SetRemovalRequestStatus(ctx, dbgen.SetRemovalRequestStatusParams{Status: got.Status, Detail: got.LastError, CheckedAt: at, FileID: r.FileID})
		case status == http.StatusNotFound:
			// The app no longer knows the request: nothing waits there.
			_ = s.q.DeleteRemovalRequest(ctx, r.FileID)
		}
	}
}

// ownerUntracked is files.owner_state for a file its app has no record of.
const ownerUntracked = "untracked"

// knownStatus reports whether status is one Atlas stores. An app newer
// than Atlas may answer with another; the row then stays as it was.
func knownStatus(status string) bool {
	switch status {
	case StatusPending, StatusChecking, StatusRemoved, StatusDismissed:
		return true
	}
	return false
}

func (s *Service) fileAndSource(ctx context.Context, fileID string) (dbgen.File, dbgen.Source, error) {
	file, err := s.q.GetFile(ctx, fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return file, dbgen.Source{}, ErrFileNotFound
	}
	if err != nil {
		return file, dbgen.Source{}, fmt.Errorf("reading the file: %w", err)
	}
	lib, err := s.q.GetLibrary(ctx, file.LibraryID)
	if err != nil {
		return file, dbgen.Source{}, fmt.Errorf("reading the library: %w", err)
	}
	src, err := s.q.GetSource(ctx, lib.SourceID)
	if err != nil {
		return file, dbgen.Source{}, fmt.Errorf("reading the library's app: %w", err)
	}
	return file, src, nil
}

func (s *Service) peer(ctx context.Context, src dbgen.Source) (pulse.Peer, error) {
	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
		return pulse.Peer{}, &UnreachableError{Reason: fmt.Sprintf("Pulse could not be asked for the address of %s: %s", src.Name, err)}
	}
	for _, p := range peers {
		if p.ID == src.PulseServiceID {
			return p, nil
		}
	}
	return pulse.Peer{}, &UnreachableError{Reason: src.Name + " is not registered with Pulse"}
}

// call makes one request to an app. It returns the status and, for an
// error answer, the app's explanation.
func (s *Service) call(ctx context.Context, method string, peer pulse.Peer, path string, payload []byte, out *remote) (status int, detail string, err error) {
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(peer.URL, "/")+path, body)
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("X-Api-Key", peer.APIKey)
	req.Header.Set("Accept", "application/json")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := s.http.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse))
	if err != nil {
		return 0, "", err
	}
	if resp.StatusCode >= 300 {
		var problem struct {
			Detail string `json:"detail"`
			Title  string `json:"title"`
			Errors []struct {
				Message string `json:"message"`
			} `json:"errors"`
		}
		_ = json.Unmarshal(raw, &problem)
		detail = problem.Detail
		if detail == "" && len(problem.Errors) > 0 {
			detail = problem.Errors[0].Message
		}
		if detail == "" {
			detail = problem.Title
		}
		if detail == "" {
			detail = "no reason given"
		}
		return resp.StatusCode, detail, nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return 0, "", fmt.Errorf("unreadable answer: %w", err)
	}
	return resp.StatusCode, "", nil
}
