package naming

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"strings"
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

// Asker asks one app what it would rename, and to rename. *Client
// implements it.
type Asker interface {
	Proposals(ctx context.Context, kind, baseURL, apiKey string, titleIDs []string) ([]Proposal, error)
	Rename(ctx context.Context, kind, baseURL, apiKey, titleID string) ([]Move, error)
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

	// afterRename runs once an app was asked to rename, whatever it
	// answered: the disk may differ from what Atlas has.
	afterRename func()

	mu sync.Mutex // one refresh or rename at a time
}

// SetAfterRename sets what runs after an app was asked to rename
// (starting a scan). Call it before the service is used.
func (s *Service) SetAfterRename(fn func()) { s.afterRename = fn }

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
		if err := s.store(ctx, src.ID, "", proposals); err != nil {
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

// store replaces one source's list in one transaction; with a titleID,
// only that title's part of it, leaving when the source was last asked
// in full as it was.
func (s *Service) store(ctx context.Context, sourceID, titleID string, proposals []Proposal) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	if titleID == "" {
		err = q.DeleteNameProposalsBySource(ctx, sourceID)
	} else {
		err = q.DeleteNameProposalsByTitle(ctx, dbgen.DeleteNameProposalsByTitleParams{SourceID: sourceID, TitleID: titleID})
	}
	if err != nil {
		return err
	}
	for _, p := range proposals {
		if err := q.InsertNameProposal(ctx, dbgen.InsertNameProposalParams{
			SourceID: sourceID, OwnerFileID: p.FileID, TitleID: p.TitleID, Path: p.Path, NewPath: p.NewPath, ExtraFiles: int64(p.ExtraFiles),
		}); err != nil {
			return fmt.Errorf("proposal %s: %w", p.FileID, err)
		}
	}
	if titleID == "" {
		now := s.now().UTC().Format(time.RFC3339)
		if err := q.SetSourceNamesResult(ctx, dbgen.SetSourceNamesResultParams{NamesCheckedAt: &now, ID: sourceID}); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ErrFileNotFound is returned for an unknown file id.
var ErrFileNotFound = errors.New("file not found")

// RefusedError says why nothing was renamed, or why the app stopped.
// Its text is for a person.
type RefusedError struct{ Reason string }

func (e *RefusedError) Error() string { return e.Reason }

func refuse(format string, args ...any) error {
	return &RefusedError{Reason: fmt.Sprintf(format, args...)}
}

// UnreachableError means the owning app could not be asked.
type UnreachableError struct{ Reason string }

func (e *UnreachableError) Error() string { return e.Reason }

// Renamed is what an app did when asked to rename one title.
type Renamed struct {
	App   string // the app's name, as Pulse knows it
	Files []Move // every file it moved, subtitle files included
}

// Rename asks the app that tracks fileID to rename the files of that
// file's movie or series to its configured format. The apps rename by
// title, so every file of the title in the list goes with it. Atlas
// changes no file; the app does.
//
// The app is first asked again what it would do. When that is no longer
// what the list says, the list is corrected and nothing is renamed: a
// person agreed to the names they were shown, not to others.
func (s *Service) Rename(ctx context.Context, fileID string) (Renamed, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	file, err := s.q.GetFile(ctx, fileID)
	if errors.Is(err, sql.ErrNoRows) {
		return Renamed{}, ErrFileNotFound
	}
	if err != nil {
		return Renamed{}, fmt.Errorf("reading the file: %w", err)
	}
	if file.MissingSince != nil {
		return Renamed{}, refuse("the last scan did not find this file")
	}
	prop, err := s.q.GetNameProposalByPath(ctx, file.Path)
	if errors.Is(err, sql.ErrNoRows) {
		return Renamed{}, refuse("no app would rename this file")
	}
	if err != nil {
		return Renamed{}, fmt.Errorf("reading the list: %w", err)
	}
	if prop.TitleID == "" {
		return Renamed{}, refuse("the list is from before Atlas could ask for a rename; it is made again by the next scan")
	}
	src, err := s.q.GetSource(ctx, prop.SourceID)
	if err != nil {
		return Renamed{}, fmt.Errorf("reading the file's app: %w", err)
	}
	libs, err := s.q.ListLibrariesBySource(ctx, src.ID)
	if err != nil {
		return Renamed{}, fmt.Errorf("reading the app's libraries: %w", err)
	}
	listed, err := s.q.ListNameProposalsByTitle(ctx, dbgen.ListNameProposalsByTitleParams{SourceID: src.ID, TitleID: prop.TitleID})
	if err != nil {
		return Renamed{}, fmt.Errorf("reading the list: %w", err)
	}
	peers, err := s.discover.MediaManagers(ctx)
	if err != nil {
		return Renamed{}, &UnreachableError{Reason: fmt.Sprintf("Pulse could not be asked for the address of %s: %s", src.Name, err)}
	}
	var peer *pulse.Peer
	for i := range peers {
		if peers[i].ID == src.PulseServiceID {
			peer = &peers[i]
		}
	}
	if peer == nil {
		return Renamed{}, &UnreachableError{Reason: src.Name + " is not registered with Pulse"}
	}

	title := []string{prop.TitleID}
	fresh, err := s.asker.Proposals(ctx, src.Kind, peer.URL, peer.APIKey, title)
	if err != nil {
		return Renamed{}, &UnreachableError{Reason: fmt.Sprintf("%s could not be asked: %s", src.Name, err)}
	}
	if !sameProposals(listed, fresh) {
		if err := s.store(ctx, src.ID, prop.TitleID, fresh); err != nil {
			s.logger.Warn("names: could not correct the list", "source", src.Name, "error", err)
		}
		return Renamed{}, refuse("what %s would rename has changed since the list was made. Nothing was renamed; look at the list again", src.Name)
	}

	moves, err := s.asker.Rename(ctx, src.Kind, peer.URL, peer.APIKey, prop.TitleID)
	if s.afterRename != nil {
		defer s.afterRename()
	}
	if err != nil {
		// The app may have renamed some files before it stopped. What
		// is left to rename is asked again; the scan finds the rest.
		if left, askErr := s.asker.Proposals(ctx, src.Kind, peer.URL, peer.APIKey, title); askErr == nil {
			_ = s.store(ctx, src.ID, prop.TitleID, left)
		}
		s.logger.Warn("names: rename not completed", "source", src.Name, "title", prop.TitleID, "error", err)
		var refused *AppRefusedError
		if errors.As(err, &refused) {
			return Renamed{}, refuse("%s did not rename every file: %s. Files it did rename show their new names after the scan that has just started", src.Name, refused.Detail)
		}
		return Renamed{}, &UnreachableError{Reason: fmt.Sprintf("%s did not answer the rename properly, so it is not known what was renamed: %s. A scan has started to find out", src.Name, err)}
	}
	if err := s.moved(ctx, src.ID, prop.TitleID, libs, moves); err != nil {
		// The files are renamed all the same; the scan catches up.
		s.logger.Warn("names: could not record the new names", "source", src.Name, "error", err)
	}
	s.logger.Info("files renamed by their app", "source", src.Name, "title", prop.TitleID, "files", len(moves))
	return Renamed{App: src.Name, Files: moves}, nil
}

// sameProposals reports whether the app would now rename exactly the
// files the list has, to exactly those names.
func sameProposals(listed []dbgen.NameProposal, fresh []Proposal) bool {
	if len(listed) != len(fresh) {
		return false
	}
	want := make(map[string]Move, len(listed))
	for _, l := range listed {
		want[l.OwnerFileID] = Move{Path: l.Path, NewPath: l.NewPath}
	}
	for _, f := range fresh {
		if want[f.FileID] != (Move{Path: f.Path, NewPath: f.NewPath}) {
			return false
		}
	}
	return true
}

// moved records what an app renamed: each file's row takes the new
// path, keeping its id and what was read from the file, and the title
// leaves the list. Without this the next scan would see the old names
// gone, which for a large series looks like a mass disappearance.
//
// A move is recorded only when both paths are inside one library of the
// app; anything else is left for the scan.
func (s *Service) moved(ctx context.Context, sourceID, titleID string, libs []dbgen.Library, moves []Move) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := s.q.WithTx(tx)
	for _, m := range moves {
		rel := ""
		for _, lib := range libs {
			root := strings.TrimRight(lib.RootPath, "/") + "/"
			if strings.HasPrefix(m.Path, root) && strings.HasPrefix(m.NewPath, root) {
				rel = strings.TrimPrefix(m.NewPath, root)
			}
		}
		if rel == "" || path.Clean(m.NewPath) != m.NewPath {
			continue
		}
		n, err := q.MoveFileRow(ctx, dbgen.MoveFileRowParams{
			NewPath: m.NewPath, RelPath: rel, Dir: path.Dir(m.NewPath), Name: path.Base(m.NewPath), OldPath: m.Path,
		})
		if err != nil {
			return err
		}
		if n > 0 {
			if err := q.MoveOwnerRecord(ctx, dbgen.MoveOwnerRecordParams{NewPath: m.NewPath, SourceID: sourceID, OldPath: m.Path}); err != nil {
				return err
			}
		}
	}
	if err := q.DeleteNameProposalsByTitle(ctx, dbgen.DeleteNameProposalsByTitleParams{SourceID: sourceID, TitleID: titleID}); err != nil {
		return err
	}
	return tx.Commit()
}

// File is one file whose app would rename it.
type File struct {
	FileID    string // Atlas's id
	LibraryID string
	SourceID  string
	TitleID   string // the app's id for the movie or series; a rename covers all its files
	Path      string
	NewPath   string
	Title     string
	Year      int64
	// Episodes only.
	Season, Episode *int64
	ExtraFiles      int64
	// Subtitle files beside the video, named after it, that the app did
	// not say it would move. They would keep the old name.
	LeftBehind int64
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
	subs, err := s.q.ListSubtitleFiles(ctx)
	if err != nil {
		return rep, fmt.Errorf("listing subtitle files: %w", err)
	}
	subsIn := map[string][]string{}
	for _, sub := range subs {
		subsIn[sub.Dir] = append(subsIn[sub.Dir], sub.Name)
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
		var left int64
		if r.ExtraFiles == 0 {
			// "Heat.mkv" owns "Heat.en.srt" and "Heat.srt".
			stem := strings.TrimSuffix(path.Base(r.Path), path.Ext(r.Path)) + "."
			for _, name := range subsIn[path.Dir(r.Path)] {
				if strings.HasPrefix(name, stem) {
					left++
				}
			}
		}
		rep.Files = append(rep.Files, File{
			FileID: r.FileID, LibraryID: r.LibraryID, SourceID: r.SourceID, TitleID: r.TitleID, Path: r.Path, NewPath: r.NewPath,
			LeftBehind: left,
			Title:      r.OwnerTitle, Year: r.OwnerYear, Season: r.Season, Episode: r.Episode, ExtraFiles: r.ExtraFiles,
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
