// Package appmetrics adds Atlas's own figures to what /metrics serves:
// the libraries and how their scans went, what the apps that own them
// answered, and what the inventory holds. The figures every Beacon app
// has in common (requests, log lines, memory) come from pulse/pkg/metrics.
//
// It reads the database and what the services hold in memory, never the
// media folders. No label holds a file name, a path, a title or an
// address.
package appmetrics

import (
	"context"
	"database/sql"
	"strconv"
	"sync"
	"time"

	"github.com/beacon-stack/pulse/pkg/metrics"

	"github.com/beacon-stack/atlas/internal/core/duplicates"
	"github.com/beacon-stack/atlas/internal/core/findings"
	"github.com/beacon-stack/atlas/internal/core/removal"
	"github.com/beacon-stack/atlas/internal/core/reports"
	"github.com/beacon-stack/atlas/internal/core/scan"
	"github.com/beacon-stack/atlas/internal/core/sources"
	dbgen "github.com/beacon-stack/atlas/internal/db/generated"
	"github.com/beacon-stack/atlas/internal/pulse"
)

// Deps is where the figures are read from. Anything nil is left out.
type Deps struct {
	DB      *sql.DB
	Scanner *scan.Scanner
	// ScanInterval is the pause between scheduled scans.
	ScanInterval time.Duration
	// FFprobe: ffprobe was found, so videos can be read.
	FFprobe bool
	// LastSync is how the last read of the apps' libraries went.
	LastSync func() sources.Result
	// PulseStatus is the connection to Pulse.
	PulseStatus func() pulse.Status
	// WSClients is how many browsers hold a live-update connection.
	WSClients func() int
}

// inventoryEvery is how often, at most, the figures that take a read of
// every file row are worked out. Between scans they hardly change, and
// the database has one connection, which the pages need too.
const inventoryEvery = 5 * time.Minute

// Register adds Atlas's figures to m.
func Register(m *metrics.Registry, d Deps) {
	if d.DB != nil {
		m.Snapshot("libraries", func(ctx context.Context, s *metrics.Set) error { return libraries(ctx, d, s) })
		m.Snapshot("sources", func(ctx context.Context, s *metrics.Set) error { return apps(ctx, d, s) })
		inv := &inventory{db: d.DB, now: time.Now}
		m.Snapshot("inventory", inv.read)
	}
	if d.Scanner != nil {
		m.Gauge("atlas_scan_running", "1 while a pass over the libraries is running.", func() float64 { return flag(d.Scanner.Scanning()) })
		m.Gauge("atlas_scan_interval_seconds", "The pause between scheduled scans.", d.ScanInterval.Seconds)
		m.Gauge("atlas_ffprobe_available", "1 when ffprobe was found. Without it, files are listed but no track details are read.", func() float64 { return flag(d.FFprobe) })
	}
	if d.PulseStatus != nil {
		m.Snapshot("pulse", func(_ context.Context, s *metrics.Set) error {
			now := d.PulseStatus().State
			for _, state := range []string{pulse.StateDisabled, pulse.StateConnecting, pulse.StateConnected, pulse.StateFailed} {
				s.Gauge("atlas_pulse_registration", "1 for the state registering with Pulse is in, 0 for the others. Atlas finds its libraries only through Pulse.", flag(state == now), "state", state)
			}
			return nil
		})
	}
	if d.WSClients != nil {
		m.Gauge("atlas_websocket_clients", "Browsers holding a live-update connection.", func() float64 { return float64(d.WSClients()) })
	}
}

func flag(on bool) float64 {
	if on {
		return 1
	}
	return 0
}

// unix returns a stored time in Unix seconds; ok is false when there is
// none.
func unix(at *string) (seconds float64, ok bool) {
	if at == nil {
		return 0, false
	}
	t, err := time.Parse(time.RFC3339, *at)
	return float64(t.Unix()), err == nil
}

// libraries says, one by one, whether each library can be reached and
// how its last scan went.
func libraries(ctx context.Context, d Deps, s *metrics.Set) error {
	q := dbgen.New(d.DB)
	libs, err := q.ListLibraries(ctx)
	if err != nil {
		return err
	}
	srcs, err := q.ListSources(ctx)
	if err != nil {
		return err
	}
	folders, err := q.CountUnreadableFoldersByLibrary(ctx)
	if err != nil {
		return err
	}
	blind := map[string]int64{}
	for _, f := range folders {
		blind[f.LibraryID] = f.Folders
	}
	app := map[string]dbgen.Source{}
	for _, src := range srcs {
		app[src.ID] = src
	}
	var runs map[string]scan.Run
	var now map[string]scan.Status
	if d.Scanner != nil {
		runs, now = d.Scanner.Runs(), d.Scanner.Statuses()
	}

	for _, l := range libs {
		// Two apps can each have a library "Main", so the id is on
		// every figure beside the name.
		id := []string{"library_id", l.ID, "library", l.Name}
		with := func(more ...string) []string { return append(append([]string{}, id...), more...) }

		s.Gauge("atlas_library_info", "Always 1; the labels say which app owns a library and its kind (tv, movies), and name the library behind a library_id.", 1,
			with("source_id", l.SourceID, "source", app[l.SourceID].Name, "kind", app[l.SourceID].Kind)...)
		for _, state := range []string{"unknown", sources.StateOK, sources.StateUnreachable, sources.StateEmpty, sources.StateExcluded} {
			s.Gauge("atlas_library_state", "1 for the state a library's folder was in at the last look, 0 for the others. Only an ok library is scanned; empty can mean a share that is not mounted.", flag(l.State == state), with("state", state)...)
		}
		s.Gauge("atlas_library_owner_missing", "1 when no app claims the library any more and nobody has chosen to keep it.", flag(l.OwnerMissingSince != nil && l.KeepWithoutOwner == 0), id...)
		s.Gauge("atlas_library_unreadable_folders", "Folders in the library the last scan could not read.", float64(blind[l.ID]), id...)

		// From the row, so these survive a restart.
		if at, ok := unix(l.LastScanAt); ok {
			s.Gauge("atlas_library_scan_last_recorded_timestamp_seconds", "When a scan last recorded what it found in the library, in Unix time. A scan that failed does not move it.", at, id...)
		}
		if l.LastScanAt != nil || l.LastScanError != "" {
			s.Gauge("atlas_library_scan_success", "1 when the library's last scan ended without an error. 0 when it failed, or found so many files gone that it marked none.", flag(l.LastScanError == ""), id...)
		}
		// From memory: absent until the first scan since the start.
		if r, ok := runs[l.ID]; ok {
			s.Gauge("atlas_library_scan_start_timestamp_seconds", "When the library's last finished scan began, in Unix time. Since Atlas started only.", float64(r.Started.Unix()), id...)
			s.Gauge("atlas_library_scan_end_timestamp_seconds", "When the library's last finished scan ended, failed or not, in Unix time. Since Atlas started only.", float64(r.Finished.Unix()), id...)
			s.Gauge("atlas_library_scan_duration_seconds", "How long listing the library took in its last finished scan. Reading track details comes later and is not in it.", r.Finished.Sub(r.Started).Seconds(), id...)
			s.Gauge("atlas_library_scan_files_seen", "Files the library's last finished scan saw, 0 when it could not finish.", float64(r.Found), id...)
		}
		if d.Scanner != nil {
			st := now[l.ID]
			for _, stage := range []string{scan.StageFiles, scan.StageDetails, scan.StageFingerprints} {
				s.Gauge("atlas_library_scan_running", "1 for the stage a scan of the library is in: files (listing), details (ffprobe), fingerprints.", flag(st.Running && st.Stage == stage), with("stage", stage)...)
			}
		}
	}
	return nil
}

// apps says whether each owning app (Pilot, Prism) answered when it was
// last asked, and what waits with it.
func apps(ctx context.Context, d Deps, s *metrics.Set) error {
	q := dbgen.New(d.DB)
	srcs, err := q.ListSources(ctx)
	if err != nil {
		return err
	}
	proposals, err := q.CountNameProposalsBySource(ctx)
	if err != nil {
		return err
	}
	requests, err := q.CountRemovalRequests(ctx)
	if err != nil {
		return err
	}
	rename := map[string]int64{}
	for _, p := range proposals {
		rename[p.SourceID] = p.Files
	}
	type waiting struct{ source, status string }
	marked := map[waiting]dbgen.CountRemovalRequestsRow{}
	for _, r := range requests {
		marked[waiting{r.SourceID, r.Status}] = r
	}
	var last sources.Result
	if d.LastSync != nil {
		last = d.LastSync()
	}
	if !last.At.IsZero() {
		s.Gauge("atlas_sync_success", "1 when Pulse could be asked for the apps at the last read of their libraries.", flag(last.Error == ""))
		s.Gauge("atlas_sync_timestamp_seconds", "When the apps' libraries were last read, successfully or not, in Unix time.", float64(last.At.Unix()))
	}

	for _, src := range srcs {
		// An app registered with Pulse anew is a second source of the
		// same name, so the id is on every figure beside it.
		id := []string{"source_id", src.ID, "source", src.Name}
		with := func(more ...string) []string { return append(append([]string{}, id...), more...) }
		s.Gauge("atlas_source_info", "Always 1; the labels give the kind (tv, movies) of an app that owns libraries and its status in Pulse when last asked.", 1, with("kind", src.Kind, "status", src.Status)...)

		const okHelp = "1 when a list was read at the last attempt, by list: libraries, files (the ones it tracks), names (what it would rename). When 0, Atlas goes on with the previous list."
		const atHelp = "When a list was last read in full, in Unix time."
		if !last.At.IsZero() {
			_, failed := last.SourceErrors[src.ID]
			s.Gauge("atlas_source_read_success", okHelp, flag(last.Error == "" && !failed && src.Status != sources.StatusUnregistered), with("list", "libraries")...)
		}
		for _, list := range []struct {
			name, err string
			at        *string
		}{{"files", src.RecordsError, src.RecordsSyncedAt}, {"names", src.NamesError, src.NamesCheckedAt}} {
			// Never tried is not a failure.
			if list.at != nil || list.err != "" {
				s.Gauge("atlas_source_read_success", okHelp, flag(list.err == ""), with("list", list.name)...)
			}
			if at, ok := unix(list.at); ok {
				s.Gauge("atlas_source_read_timestamp_seconds", atHelp, at, with("list", list.name)...)
			}
		}
		if at, ok := unix(src.LastSyncedAt); ok {
			s.Gauge("atlas_source_read_timestamp_seconds", atHelp, at, with("list", "libraries")...)
		}
		s.Gauge("atlas_source_files_held_back", "1 while the app's latest file list is held back because it dropped too many files at once to be believed.", float64(src.RecordsHeld), id...)
		s.Gauge("atlas_source_tracked_records", "Files in the app's last file list.", float64(src.RecordCount), id...)
		s.Gauge("atlas_source_rename_proposals", "Files the app would rename if it were asked to.", float64(rename[src.ID]), id...)
		for _, status := range []string{removal.StatusPending, removal.StatusChecking, removal.StatusRemoved, removal.StatusDismissed} {
			r := marked[waiting{src.ID, status}]
			s.Gauge("atlas_removal_requests", "Files marked for removal, by the app's last answer about them (asked when the list of requests is opened). A removed file leaves the count when its record does.", float64(r.Files), with("status", status)...)
			s.Gauge("atlas_removal_request_bytes", "Size of the files marked for removal.", float64(r.Bytes), with("status", status)...)
		}
	}
	return nil
}

// inventory holds the figures that take a read of every file row, so
// that not every scrape works them out.
type inventory struct {
	db  *sql.DB
	now func() time.Time

	mu    sync.Mutex
	at    time.Time
	libs  []dbgen.Library
	apps  map[string]string // source id to name
	files []dbgen.CountFilesForMetricsRow
	space reports.Space
	found map[string]int
	// unsure is how many apps have records that could not be checked.
	unsure int
	dups   map[string]dupTotal
}

type dupTotal struct{ groups, files, bytes int64 }

func (i *inventory) read(ctx context.Context, s *metrics.Set) error {
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.at.IsZero() || i.now().Sub(i.at) >= inventoryEvery {
		if err := i.refresh(ctx); err != nil {
			i.at = time.Time{} // try again at the next scrape
			return err
		}
		i.at = i.now()
	}
	i.fill(s)
	return nil
}

func (i *inventory) refresh(ctx context.Context) error {
	q := dbgen.New(i.db)
	var err error
	if i.libs, err = q.ListLibraries(ctx); err != nil {
		return err
	}
	srcs, err := q.ListSources(ctx)
	if err != nil {
		return err
	}
	i.apps = map[string]string{}
	for _, src := range srcs {
		i.apps[src.ID] = src.Name
	}
	if i.files, err = q.CountFilesForMetrics(ctx); err != nil {
		return err
	}
	// The same code as the pages, so the figures agree with them.
	if i.space, err = reports.SpaceReport(ctx, i.db, ""); err != nil {
		return err
	}
	rep, err := findings.List(ctx, i.db, "")
	if err != nil {
		return err
	}
	i.found, i.unsure = map[string]int{}, len(rep.Unsure)
	for _, g := range rep.Groups {
		i.found[g.Kind] = g.Total
	}
	i.dups = map[string]dupTotal{}
	for _, kind := range []string{duplicates.KindTitle, duplicates.KindIdentical} {
		groups, err := duplicates.List(ctx, i.db, kind, false)
		if err != nil {
			return err
		}
		t := dupTotal{groups: int64(len(groups))}
		for _, g := range groups {
			t.files += int64(len(g.Members))
			t.bytes += g.ReclaimableBytes
		}
		i.dups[kind] = t
	}
	return nil
}

func (i *inventory) fill(s *metrics.Set) {
	s.Gauge("atlas_inventory_timestamp_seconds", "When the figures about files, space, findings and duplicates were worked out, in Unix time. They are renewed every five minutes at most.", float64(i.at.Unix()))

	type total struct{ files, bytes int64 }
	type key struct{ library, value string }
	classes, tracked, details := map[key]total{}, map[key]total{}, map[key]total{}
	missing := map[string]int64{}
	add := func(m map[key]total, k key, f dbgen.CountFilesForMetricsRow) {
		t := m[k]
		m[k] = total{t.files + f.Files, t.bytes + f.Bytes}
	}
	owner := map[string]string{}
	for _, l := range i.libs {
		owner[l.ID] = i.apps[l.SourceID]
	}
	for _, f := range i.files {
		if f.Missing == 1 {
			missing[f.LibraryID] += f.Files
			continue
		}
		add(classes, key{f.LibraryID, f.Class}, f)
		switch f.Class {
		case "video":
			by := "not_compared"
			switch f.OwnerState {
			case "tracked":
				by = owner[f.LibraryID]
			case "untracked":
				by = "none"
			}
			add(tracked, key{f.LibraryID, by}, f)
		case "sample", "extra":
		default:
			continue // ffprobe reads only the video classes
		}
		state := map[string]string{"": "waiting", "ok": "read", "failed": "unreadable"}[f.ProbeState]
		add(details, key{f.LibraryID, state}, f)
	}
	name := map[string]string{}
	for _, l := range i.libs {
		name[l.ID] = l.Name
		s.Gauge("atlas_library_files_missing", "Files the last scan did not find. Their records go when the next scan does not find them either.", float64(missing[l.ID]), "library_id", l.ID, "library", l.Name)
	}
	for k, t := range classes {
		s.Gauge("atlas_library_files", "Files in a library by class (video, sample, extra, subtitle, image, metadata, other). Each name of a hard-linked file counts.", float64(t.files), "library_id", k.library, "library", name[k.library], "class", k.value)
		s.Gauge("atlas_library_bytes", "Size of the files in a library by class. A hard-linked file counts once per name; atlas_space_library_bytes counts it once.", float64(t.bytes), "library_id", k.library, "library", name[k.library], "class", k.value)
	}
	for k, t := range tracked {
		s.Gauge("atlas_library_videos", "Videos in a library by the app that tracks them: its name, none, or not_compared. An untracked video is normal.", float64(t.files), "library_id", k.library, "library", name[k.library], "tracked_by", k.value)
		s.Gauge("atlas_library_video_bytes", "Size of the videos in a library by the app that tracks them.", float64(t.bytes), "library_id", k.library, "library", name[k.library], "tracked_by", k.value)
	}
	for k, t := range details {
		s.Gauge("atlas_library_video_details", "Video files (samples and extras included) by whether ffprobe has read them: waiting, read, unreadable.", float64(t.files), "library_id", k.library, "library", name[k.library], "state", k.value)
	}

	// The Reports page: video files only, a hard-linked file once.
	const once = " As on the Reports page: video files only, a hard-linked file counted once."
	for _, l := range i.space.Libraries {
		s.Gauge("atlas_space_library_files", "Files in a library."+once, float64(l.Files), "library_id", l.Value, "library", name[l.Value])
		s.Gauge("atlas_space_library_bytes", "Disk space the files of a library hold."+once, float64(l.Bytes), "library_id", l.Value, "library", name[l.Value])
	}
	s.Gauge("atlas_space_hard_link_names", "Further names (hard links) of files already counted, left out of the atlas_space figures.", float64(i.space.OtherNames))
	for _, group := range []struct {
		label  string
		slices []reports.Slice
	}{
		{"resolution", i.space.Resolutions}, {"video_codec", i.space.VideoCodecs}, {"hdr", i.space.HDR}, {"container", i.space.Containers},
	} {
		for _, v := range group.slices {
			s.Gauge("atlas_space_"+group.label+"_files", "Videos by "+group.label+". unknown: not read, or not told by the file."+once, float64(v.Files), group.label, orUnknown(v.Value))
			s.Gauge("atlas_space_"+group.label+"_bytes", "Disk space of the videos by "+group.label+"."+once, float64(v.Bytes), group.label, orUnknown(v.Value))
		}
	}
	for _, a := range i.space.Audio {
		labels := []string{"audio_codec", orUnknown(a.Codec), "profile", a.Profile, "atmos", strconv.FormatBool(a.Atmos)}
		s.Gauge("atlas_space_audio_files", "Videos by the format of their main audio track; profile says which DTS it is."+once, float64(a.Files), labels...)
		s.Gauge("atlas_space_audio_bytes", "Disk space of the videos by the format of their main audio track."+once, float64(a.Bytes), labels...)
	}

	for _, kind := range findings.Kinds {
		s.Gauge("atlas_findings", "Things on the Findings page, by type.", float64(i.found[kind]), "type", kind)
	}
	s.Gauge("atlas_findings_unsure_sources", "Apps whose records without a file are left out of the findings, because their list or a scan could not be relied on.", float64(i.unsure))
	for kind, t := range i.dups {
		s.Gauge("atlas_duplicate_groups", "Groups of duplicate videos nobody chose to ignore, by type: title (the same title more than once), identical (the same size and sampled bytes).", float64(t.groups), "type", kind)
		s.Gauge("atlas_duplicate_files", "Files in those groups, the one to keep included.", float64(t.files), "type", kind)
		s.Gauge("atlas_duplicate_reclaimable_bytes", "Disk space that removing all but the suggested keeper of each group would free.", float64(t.bytes), "type", kind)
	}
}

func orUnknown(v string) string {
	if v == "" {
		return "unknown"
	}
	return v
}
