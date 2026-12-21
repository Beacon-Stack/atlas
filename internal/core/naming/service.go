package naming

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"path"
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

// Asker asks one app what it would rename. *Client implements it.
type Asker interface {
	Proposals(ctx context.Context, kind, baseURL, apiKey string, titleIDs []string) ([]Proposal, error)
}

// Service keeps the list of files each app would rename.
//
// A source that could not be asked completely keeps its previous list.
type Service struct {
	db       *sql.DB
	q        *dbgen.Queries
	discover Discoverer
	asker    Asker
	logger   *slog.Logger
	now      func() time.Time

	mu sync.Mutex // one refresh at a time
}

// New builds the service.
func New(db *sql.DB, discover Discoverer, asker Asker, logger *slog.Logger) *Service {
	return &Service{db: db, q: dbgen.New(db), discover: discover, asker: asker, logger: logger, now: time.Now}
}

// Refresh asks every source what it would rename among the titles of
// its last file list. It never returns an error: each source's outcome
// is recorded on the source.
func (s *Service) Refresh(ctx context.Context) {
	s.mu.Lock()
	defer s.mu.Unlock()

	sources, err := s.q.ListSources(ctx)
	if err != nil {
		s.logger.Warn("names: could not list the sources", "error", err)
		return
	}
	if len(sources) == 0 {
		return
	}
	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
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
		// Without a file list there are no titles to ask about, and an
		// empty answer would read as "every name is right".
		if src.RecordsSyncedAt == nil {
			continue
		}
		peer, ok := byID[src.PulseServiceID]
		if !ok {
			s.fail(ctx, src, "the app is not registered with Pulse")
			continue
		}
		titles, err := s.q.ListOwnerTitleIDs(ctx, src.ID)
		if err != nil {
			s.fail(ctx, src, "its titles could not be read: "+err.Error())
			continue
		}
		// The apps are asked before the transaction begins.
		proposals, err := s.asker.Proposals(ctx, src.Kind, peer.URL, peer.APIKey, titles)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			s.logger.Warn("names: the app could not be asked; previous list kept", "source", src.Name, "error", err)
			s.fail(ctx, src, "it could not be asked what it would rename: "+err.Error())
			continue
		}
		if err := s.store(ctx, src.ID, proposals); err != nil {
			s.logger.Warn("names: could not store the list", "source", src.Name, "error", err)
			s.fail(ctx, src, "the list could not be stored: "+err.Error())
			continue
		}
		s.logger.Info("names compared", "source", src.Name, "titles", len(titles), "would_rename", len(proposals))
	}
}

func (s *Service) fail(ctx context.Context, src dbgen.Source, msg string) {
	_ = s.q.SetSourceNamesError(ctx, dbgen.SetSourceNamesErrorParams{NamesError: msg, ID: src.ID})
}

// store replaces one source's list in one transaction.
func (s *Service) store(ctx context.Context, sourceID string, proposals []Proposal) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if err := q.DeleteNameProposalsBySource(ctx, sourceID); err != nil {
		return err
	}
	for _, p := range proposals {
		if err := q.InsertNameProposal(ctx, dbgen.InsertNameProposalParams{
			SourceID: sourceID, OwnerFileID: p.FileID, Path: p.Path, NewPath: p.NewPath, ExtraFiles: int64(p.ExtraFiles),
		}); err != nil {
			return fmt.Errorf("proposal %s: %w", p.FileID, err)
		}
	}
	now := s.now().UTC().Format(time.RFC3339)
	if err := q.SetSourceNamesResult(ctx, dbgen.SetSourceNamesResultParams{NamesCheckedAt: &now, ID: sourceID}); err != nil {
		return err
	}
	return tx.Commit()
}

// File is one file whose app would rename it.
type File struct {
	FileID    string // Atlas's id
	LibraryID string
	SourceID  string
	Path      string
	NewPath   string
	Title     string
	Year      int64
	// Episodes only.
	Season, Episode *int64
	ExtraFiles      int64
	// FolderChanges: the file would move to another folder, not only
	// get another name.
	FolderChanges bool
	// NameTaken: a file already has the new name, or another file in
	// this list would get it too. The apps never overwrite, so this
	// rename would be refused.
	NameTaken bool
}

// Source says how one app's list stands.
type Source struct {
	ID        string
	Name      string
	Kind      string
	CheckedAt string // when the app was last asked completely; empty when never
	Error     string // why the last round did not complete
	Tracked   int64  // files in its last file list
	Files     int64  // of those, how many it would rename
}

// Report is the whole preview.
type Report struct {
	Sources []Source
	// Files is at most the limit asked for, ordered by path; Total is
	// how many there are.
	Files []File
	Total int
	// Videos no app tracks. No app has a name for them, so they are not
	// in the list whatever they are called.
	UntrackedVideos int64
}

// List returns the files the apps would rename, from the last round of
// asking. libraryID, when set, keeps only that library's files; limit,
// when positive, caps how many are returned.
func (s *Service) List(ctx context.Context, libraryID string, limit int) (Report, error) {
	var rep Report
	sources, err := s.q.ListSources(ctx)
	if err != nil {
		return rep, fmt.Errorf("listing the sources: %w", err)
	}
	rows, err := s.q.ListNameProposals(ctx)
	if err != nil {
		return rep, fmt.Errorf("listing the names: %w", err)
	}
	taken, err := s.q.ListTakenNewPaths(ctx)
	if err != nil {
		return rep, fmt.Errorf("checking the new names: %w", err)
	}
	if rep.UntrackedVideos, err = s.q.CountUntrackedVideos(ctx); err != nil {
		return rep, fmt.Errorf("counting untracked videos: %w", err)
	}
	wanted := map[string]int{}
	for _, t := range taken {
		wanted[t] = 2
	}
	for _, r := range rows {
		wanted[r.NewPath]++
	}
	perSource := map[string]int64{}
	rep.Files = []File{}
	for _, r := range rows {
		perSource[r.SourceID]++
		if libraryID != "" && r.LibraryID != libraryID {
			continue
		}
		rep.Total++
		if limit > 0 && len(rep.Files) >= limit {
			continue
		}
		rep.Files = append(rep.Files, File{
			FileID: r.FileID, LibraryID: r.LibraryID, SourceID: r.SourceID, Path: r.Path, NewPath: r.NewPath,
			Title: r.OwnerTitle, Year: r.OwnerYear, Season: r.Season, Episode: r.Episode, ExtraFiles: r.ExtraFiles,
			FolderChanges: path.Dir(r.Path) != path.Dir(r.NewPath),
			NameTaken:     wanted[r.NewPath] > 1,
		})
	}
	rep.Sources = make([]Source, 0, len(sources))
	for _, src := range sources {
		out := Source{ID: src.ID, Name: src.Name, Kind: src.Kind, Error: src.NamesError, Tracked: src.RecordCount, Files: perSource[src.ID]}
		if src.NamesCheckedAt != nil {
			out.CheckedAt = *src.NamesCheckedAt
		}
		rep.Sources = append(rep.Sources, out)
	}
	return rep, nil
}
