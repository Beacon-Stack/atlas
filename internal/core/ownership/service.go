package ownership

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/pulse"
)

// Discoverer finds the owning apps and their API keys. *pulse.Manager
// implements it.
type Discoverer interface {
	MediaManagers(ctx context.Context) ([]pulse.Peer, error)
}

// Lister reads one app's file list. *Client implements it.
type Lister interface {
	Records(ctx context.Context, kind, baseURL, apiKey string) ([]Record, error)
}

// Service keeps each file's owner_state in step with what the owning
// apps track.
//
// A source whose list could not be read completely keeps its previous
// list and its files keep their previous state: "the app did not answer"
// must never turn into "the app tracks nothing".
type Service struct {
	db       *sql.DB
	q        *dbgen.Queries
	discover Discoverer
	lister   Lister
	logger   *slog.Logger
	now      func() time.Time

	mu sync.Mutex // one sync at a time
}

// New builds the service.
func New(db *sql.DB, discover Discoverer, lister Lister, logger *slog.Logger) *Service {
	return &Service{db: db, q: dbgen.New(db), discover: discover, lister: lister, logger: logger, now: time.Now}
}

// Sync fetches every source's file list and compares it with the files
// on disk. It never returns an error: each source's outcome is recorded
// on the source.
func (s *Service) Sync(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sources, err := s.q.ListSources(ctx)
	if err != nil {
		s.logger.Warn("ownership: could not list the sources", "error", err)
		return
	}
	if len(sources) == 0 {
		return
	}
	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
		s.logger.Warn("ownership: could not ask Pulse for the apps; nothing changed", "error", err)
		for _, src := range sources {
			s.fail(ctx, src, "Pulse could not be asked for this app's address: "+err.Error())
		}
		return
	}
	byID := make(map[string]pulse.Peer, len(peers))
	for _, p := range peers {
		byID[p.ID] = p
	}
	for _, src := range sources {
		if ctx.Err() != nil {
			return
		}
		peer, ok := byID[src.PulseServiceID]
		if !ok {
			s.fail(ctx, src, "the app is not registered with Pulse")
			continue
		}
		records, err := s.lister.Records(ctx, src.Kind, peer.URL, peer.APIKey)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.Warn("ownership: file list not read; previous state kept", "source", src.Name, "error", err)
			s.fail(ctx, src, "its file list could not be read: "+err.Error())
			continue
		}
		tracked, untracked, err := s.store(ctx, src, records)
		var held *heldError
		if errors.As(err, &held) {
			s.logger.Warn("ownership: file list held back; previous state kept", "source", src.Name,
				"tracked_before", held.before, "tracked_now", held.now)
			_ = s.q.SetSourceRecordsHeld(ctx, dbgen.SetSourceRecordsHeldParams{RecordsError: held.Error(), ID: src.ID})
			continue
		}
		if err != nil {
			s.logger.Warn("ownership: could not store the file list", "source", src.Name, "error", err)
			s.fail(ctx, src, "the file list could not be stored: "+err.Error())
			continue
		}
		s.logger.Info("ownership compared", "source", src.Name, "records", len(records),
			"tracked", tracked, "untracked", untracked)
	}
}

func (s *Service) fail(ctx context.Context, src dbgen.Source, msg string) {
	_ = s.q.SetSourceRecordsError(ctx, dbgen.SetSourceRecordsErrorParams{RecordsError: msg, ID: src.ID})
}

// Fixed statements; sqlc's SQLite parser does not take UPDATE ... FROM.
const (
	// Every file of the source's libraries starts as unmatched: a video
	// is untracked, anything else has no state.
	resetSQL = `UPDATE files SET
		owner_state = CASE WHEN class = 'video' THEN 'untracked' ELSE '' END,
		owner_file_id = '', owner_title_id = '', owner_title = '', owner_year = 0,
		season = NULL, episode = NULL, episode_title = ''
	WHERE library_id IN (SELECT id FROM libraries WHERE source_id = ?1)`

	// Then each file whose exact path the app has a record for takes that
	// record's details.
	matchSQL = `UPDATE files SET
		owner_state = 'tracked', owner_file_id = r.owner_file_id, owner_title_id = r.title_id,
		owner_title = r.title, owner_year = r.year, season = r.season, episode = r.episode,
		episode_title = r.episode_title
	FROM owner_records r
	WHERE r.source_id = ?1 AND r.path = files.path
	  AND files.library_id IN (SELECT id FROM libraries WHERE source_id = ?1)`

	countSQL = `SELECT
		COALESCE(SUM(owner_state = 'tracked'), 0), COALESCE(SUM(owner_state = 'untracked'), 0)
	FROM files WHERE library_id IN (SELECT id FROM libraries WHERE source_id = ?1)`
)

// A sudden drop: when at least dropMin files were tracked and the new
// list would leave fewer than dropShare of them tracked, the list is
// held back once.
const (
	dropMin   = 10
	dropShare = 0.5
)

// heldError says a list was not applied because it would have untracked
// most of what the app tracked a moment ago.
type heldError struct{ before, now int64 }

func (e *heldError) Error() string {
	return fmt.Sprintf("its list now covers %d of the %d files it tracked before. That is too large a drop to be believed at once, so nothing was changed. If the next comparison says the same, it is accepted.", e.now, e.before)
}

// store replaces one source's list and re-labels its files, in one
// transaction, so a reader never sees a half-applied list.
//
// An app that answers properly from an empty or reset database would
// turn every tracked file untracked in one step. Such a list is held
// back (a *heldError, nothing changed) the first time; the same again
// from the next fetch is taken as true, as with a file not found twice.
func (s *Service) store(ctx context.Context, src dbgen.Source, records []Record) (tracked, untracked int64, err error) {
	sourceID := src.ID
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	var before, untrackedBefore int64
	if err := tx.QueryRowContext(ctx, countSQL, sourceID).Scan(&before, &untrackedBefore); err != nil {
		return 0, 0, err
	}
	if err := q.DeleteOwnerRecordsBySource(ctx, sourceID); err != nil {
		return 0, 0, err
	}
	for _, r := range records {
		if r.FileID == "" || r.Path == "" {
			continue
		}
		if err := q.InsertOwnerRecord(ctx, dbgen.InsertOwnerRecordParams{
			SourceID: sourceID, OwnerFileID: r.FileID, Path: r.Path, SizeBytes: r.Size,
			TitleID: r.TitleID, Title: r.Title, Year: int64(r.Year), Season: r.Season, Episode: r.Episode,
			EpisodeTitle: r.EpisodeTitle, Quality: r.Quality,
		}); err != nil {
			return 0, 0, fmt.Errorf("record %s: %w", r.FileID, err)
		}
	}
	if _, err := tx.ExecContext(ctx, resetSQL, sourceID); err != nil {
		return 0, 0, err
	}
	if _, err := tx.ExecContext(ctx, matchSQL, sourceID); err != nil {
		return 0, 0, err
	}
	if err := tx.QueryRowContext(ctx, countSQL, sourceID).Scan(&tracked, &untracked); err != nil {
		return 0, 0, err
	}
	if src.RecordsHeld == 0 && before >= dropMin && float64(tracked) < dropShare*float64(before) {
		return 0, 0, &heldError{before: before, now: tracked} // rolled back
	}
	now := s.now().UTC().Format(time.RFC3339)
	if err := q.SetSourceRecordsResult(ctx, dbgen.SetSourceRecordsResultParams{
		RecordsSyncedAt: &now, RecordCount: int64(len(records)), ID: sourceID,
	}); err != nil {
		return 0, 0, err
	}
	return tracked, untracked, tx.Commit()
}
