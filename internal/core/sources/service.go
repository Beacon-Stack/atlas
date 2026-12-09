// Package sources keeps Atlas's list of libraries: it finds the apps that
// own one (Pilot, Prism) through Pulse, asks each for its libraries, and
// checks that Atlas can see each folder.
package sources

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/pulse"
)

// Discoverer finds the library-owning apps. *pulse.Manager implements it.
type Discoverer interface {
	MediaManagers(ctx context.Context) ([]pulse.Peer, error)
}

// LibraryLister asks one app for its libraries. *OwnerClient implements it.
type LibraryLister interface {
	Libraries(ctx context.Context, baseURL, apiKey string) ([]OwnerLibrary, error)
}

// StatusUnregistered marks a source Pulse no longer lists. Its libraries
// are kept: an app that is briefly gone from Pulse still owns its files.
const StatusUnregistered = "unregistered"

var (
	// ErrLibraryNotFound is returned for an unknown library id.
	ErrLibraryNotFound = errors.New("library not found")
	// ErrLibraryHasOwner is returned when asked to keep or remove a
	// library its owning app still lists: the next sync would undo it.
	ErrLibraryHasOwner = errors.New("this library still has an owner")
)

// Result describes the last sync.
type Result struct {
	// At is when the last sync finished; zero before the first one.
	At time.Time
	// Error is why Atlas could not ask Pulse at all; empty on success.
	Error string
	// SourceErrors holds, per source id, why its libraries could not be
	// read. A source missing here answered.
	SourceErrors map[string]string
}

// Service syncs sources and libraries into the database.
type Service struct {
	db       *sql.DB
	q        *dbgen.Queries
	discover Discoverer
	owners   LibraryLister
	checker  Checker
	logger   *slog.Logger
	now      func() time.Time

	// syncMu lets one sync run at a time.
	syncMu sync.Mutex

	mu   sync.Mutex
	last Result

	wake chan struct{}
	// first is closed after the first sync attempt, whatever its outcome.
	first     chan struct{}
	firstOnce sync.Once
}

// FirstSync is closed once the first sync has been attempted, so the
// scanner starts from the current list of libraries.
func (s *Service) FirstSync() <-chan struct{} { return s.first }

// New builds the service.
func New(db *sql.DB, discover Discoverer, owners LibraryLister, checker Checker, logger *slog.Logger) *Service {
	return &Service{
		db:       db,
		q:        dbgen.New(db),
		discover: discover,
		owners:   owners,
		checker:  checker,
		logger:   logger,
		now:      time.Now,
		wake:     make(chan struct{}, 1),
		first:    make(chan struct{}),
	}
}

// Sources lists the known sources.
func (s *Service) Sources(ctx context.Context) ([]dbgen.Source, error) {
	return s.q.ListSources(ctx)
}

// Libraries lists the known libraries.
func (s *Service) Libraries(ctx context.Context) ([]dbgen.Library, error) {
	return s.q.ListLibraries(ctx)
}

// Last returns the outcome of the last sync.
func (s *Service) Last() Result {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.last
}

// Wake asks the background loop to sync now.
func (s *Service) Wake() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Run syncs once ready is closed (Pulse registration finished), then every
// interval and whenever Wake is called, until ctx ends.
func (s *Service) Run(ctx context.Context, ready <-chan struct{}, interval time.Duration) {
	select {
	case <-ready:
	case <-ctx.Done():
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		if _, err := s.Sync(ctx); err != nil && !errors.Is(err, context.Canceled) {
			s.logger.Warn("library sync failed", "error", err)
		}
		s.firstOnce.Do(func() { close(s.first) })
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.wake:
		}
	}
}

// fetched is what one source answered, gathered before the database is
// touched so no network or disk call happens inside the transaction.
type fetched struct {
	peer      pulse.Peer
	libraries []checked
	err       error
}

type checked struct {
	lib   OwnerLibrary
	reach Reach
}

// ownerless is a library already in the database that no app claims any
// more, with a fresh look at its folder.
type ownerless struct {
	id    string
	reach Reach
}

// Sync asks Pulse for the library-owning apps and each app for its
// libraries, and stores the result. A source that does not answer keeps
// the libraries it had. A library no app claims any more (its owner
// stopped listing it, or left Pulse) is never removed here: it is marked,
// and a person chooses with Keep or Remove.
func (s *Service) Sync(ctx context.Context) (Result, error) {
	s.syncMu.Lock()
	defer s.syncMu.Unlock()

	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
		res := Result{At: s.now(), Error: err.Error()}
		s.setLast(res)
		return res, err
	}

	answers := make([]fetched, 0, len(peers))
	for _, p := range peers {
		f := fetched{peer: p}
		libs, err := s.owners.Libraries(ctx, p.URL, p.APIKey)
		if err != nil {
			f.err = fmt.Errorf("%s did not list its libraries: %w", p.Name, err)
			s.logger.Warn("could not read a source's libraries", "source", p.Name, "error", err)
		}
		for _, l := range libs {
			f.libraries = append(f.libraries, checked{lib: l, reach: s.checker.Check(l.RootPath)})
		}
		answers = append(answers, f)
	}

	orphans, err := s.findOwnerless(ctx, answers)
	if err != nil {
		res := Result{At: s.now(), Error: err.Error()}
		s.setLast(res)
		return res, err
	}

	res := Result{SourceErrors: map[string]string{}}
	if err := s.store(ctx, answers, orphans, &res); err != nil {
		res = Result{At: s.now(), Error: err.Error()}
		s.setLast(res)
		return res, err
	}
	res.At = s.now()
	s.setLast(res)
	return res, nil
}

func (s *Service) setLast(r Result) {
	s.mu.Lock()
	s.last = r
	s.mu.Unlock()
}

// findOwnerless returns the stored libraries that the answers no longer
// account for. A library whose source is in Pulse but did not answer is
// not one of them: nothing is known about it this time.
func (s *Service) findOwnerless(ctx context.Context, answers []fetched) ([]ownerless, error) {
	srcs, err := s.q.ListSources(ctx)
	if err != nil {
		return nil, err
	}
	libs, err := s.q.ListLibraries(ctx)
	if err != nil {
		return nil, err
	}
	byPulseID := make(map[string]*fetched, len(answers))
	for i := range answers {
		byPulseID[answers[i].peer.ID] = &answers[i]
	}
	pulseID := make(map[string]string, len(srcs))
	for _, src := range srcs {
		pulseID[src.ID] = src.PulseServiceID
	}
	var out []ownerless
	for _, l := range libs {
		a, inPulse := byPulseID[pulseID[l.SourceID]]
		if inPulse {
			if a.err != nil {
				continue
			}
			listed := false
			for _, c := range a.libraries {
				if c.lib.ID == l.OwnerLibraryID {
					listed = true
					break
				}
			}
			if listed {
				continue
			}
		}
		out = append(out, ownerless{id: l.ID, reach: s.checker.Check(l.RootPath)})
	}
	return out, nil
}

// Keep records that a person wants an ownerless library kept in Atlas, so
// it stops asking.
func (s *Service) Keep(ctx context.Context, id string) error {
	lib, err := s.ownerlessLibrary(ctx, id)
	if err != nil {
		return err
	}
	return s.q.SetLibraryKeepWithoutOwner(ctx, dbgen.SetLibraryKeepWithoutOwnerParams{
		KeepWithoutOwner: 1,
		UpdatedAt:        s.now().UTC().Format(time.RFC3339),
		ID:               lib.ID,
	})
}

// Remove deletes an ownerless library and everything Atlas recorded about
// it. No file on disk is touched.
func (s *Service) Remove(ctx context.Context, id string) error {
	lib, err := s.ownerlessLibrary(ctx, id)
	if err != nil {
		return err
	}
	return s.q.DeleteLibrary(ctx, lib.ID)
}

func (s *Service) ownerlessLibrary(ctx context.Context, id string) (dbgen.Library, error) {
	// The sync lock keeps a sync from giving the library its owner back
	// between this check and the change.
	s.syncMu.Lock()
	defer s.syncMu.Unlock()
	lib, err := s.q.GetLibrary(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return dbgen.Library{}, ErrLibraryNotFound
	}
	if err != nil {
		return dbgen.Library{}, err
	}
	if lib.OwnerMissingSince == nil {
		return dbgen.Library{}, ErrLibraryHasOwner
	}
	return lib, nil
}

func (s *Service) store(ctx context.Context, answers []fetched, orphans []ownerless, res *Result) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	now := s.now().UTC().Format(time.RFC3339)

	seen := map[string]bool{}
	for _, a := range answers {
		var synced *string
		if a.err == nil {
			synced = &now
		}
		src, err := q.UpsertSource(ctx, dbgen.UpsertSourceParams{
			ID:             uuid.NewString(),
			PulseServiceID: a.peer.ID,
			Name:           a.peer.Name,
			Kind:           a.peer.Kind,
			ApiUrl:         a.peer.URL,
			Status:         a.peer.Status,
			LastSyncedAt:   synced,
			CreatedAt:      now,
			UpdatedAt:      now,
		})
		if err != nil {
			return fmt.Errorf("saving source %s: %w", a.peer.Name, err)
		}
		seen[src.ID] = true
		if a.err != nil {
			res.SourceErrors[src.ID] = a.err.Error()
			continue
		}

		for _, c := range a.libraries {
			if _, err := q.UpsertLibrary(ctx, dbgen.UpsertLibraryParams{
				ID:             uuid.NewString(),
				SourceID:       src.ID,
				OwnerLibraryID: c.lib.ID,
				Name:           c.lib.Name,
				RootPath:       c.lib.RootPath,
				NamingFormat:   c.lib.NamingFormat,
				FolderFormat:   c.lib.FolderFormat,
				State:          c.reach.State,
				StateDetail:    c.reach.Detail,
				CreatedAt:      now,
				UpdatedAt:      now,
			}); err != nil {
				return fmt.Errorf("saving library %s: %w", c.lib.Name, err)
			}
		}
	}

	for _, o := range orphans {
		if err := q.MarkLibraryOwnerMissing(ctx, dbgen.MarkLibraryOwnerMissingParams{
			Since: now, State: o.reach.State, StateDetail: o.reach.Detail, ID: o.id,
		}); err != nil {
			return err
		}
	}

	all, err := q.ListSources(ctx)
	if err != nil {
		return err
	}
	for _, src := range all {
		if !seen[src.ID] && src.Status != StatusUnregistered {
			if err := q.SetSourceStatus(ctx, dbgen.SetSourceStatusParams{Status: StatusUnregistered, UpdatedAt: now, ID: src.ID}); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}
