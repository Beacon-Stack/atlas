package scan

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// How a library's scan ended, for the outcome label.
const (
	outcomeOK     = "ok"
	outcomeFailed = "failed"
	// outcomeHeld: the walk finished, but so many files were not found
	// that none was marked missing.
	outcomeHeld = "held_back"
)

// Run is how the last finished scan of one library went. It is kept in
// memory only: what survives a restart is on the library's row.
type Run struct {
	Started, Finished time.Time
	// Found is how many files the walk saw; 0 when it could not finish.
	Found int
}

// scanMetrics counts what the scanner does as it does it. A nil
// *scanMetrics counts nothing. Libraries are labelled by id, which does
// not change when one is renamed.
type scanMetrics struct {
	passTook    prometheus.Histogram
	probeTook   prometheus.Histogram
	scans       *prometheus.CounterVec
	changes     *prometheus.CounterVec
	probed      *prometheus.CounterVec
	sampled     *prometheus.CounterVec
	stagesEnded *prometheus.CounterVec
}

// Instrument exposes the scanner's work as metrics. Call it before Run.
func (s *Scanner) Instrument(reg prometheus.Registerer) {
	m := &scanMetrics{
		passTook: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "atlas_scan_pass_duration_seconds",
			Help:    "How long a pass over every library took, asking the apps and reading track details included. One cut short by shutdown is left out.",
			Buckets: []float64{1, 10, 30, 60, 300, 900, 1800, 3600, 7200, 21600, 86400},
		}),
		probeTook: prometheus.NewHistogram(prometheus.HistogramOpts{
			Name:    "atlas_probe_duration_seconds",
			Help:    "How long ffprobe took to read one video.",
			Buckets: []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60},
		}),
		scans: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_library_scans_total",
			Help: "Scans of a library, by outcome: ok, failed, or held_back when too many files were not found to be believed.",
		}, []string{"library_id", "outcome"}),
		changes: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_scan_changes_total",
			Help: "Files whose record a scan changed, by change: added, changed, missing (not found for the first time), removed (dropped from the inventory; Atlas removes no file).",
		}, []string{"library_id", "change"}),
		probed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_videos_probed_total",
			Help: "Videos read with ffprobe, by outcome: ok, or failed when the file could not be read.",
		}, []string{"library_id", "outcome"}),
		sampled: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_videos_fingerprinted_total",
			Help: "Videos whose bytes were sampled to find identical files.",
		}, []string{"library_id"}),
		stagesEnded: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_scan_stage_errors_total",
			Help: "Times reading track details or fingerprints of a library stopped before the end, by stage.",
		}, []string{"library_id", "stage"}),
	}
	reg.MustRegister(m.passTook, m.probeTook, m.scans, m.changes, m.probed, m.sampled, m.stagesEnded)
	s.metrics = m
}

func (m *scanMetrics) pass(took time.Duration) {
	if m != nil {
		m.passTook.Observe(took.Seconds())
	}
}

func (m *scanMetrics) probe(took time.Duration) {
	if m != nil {
		m.probeTook.Observe(took.Seconds())
	}
}

func (m *scanMetrics) scanned(libraryID string, out Outcome, err error) {
	if m == nil {
		return
	}
	outcome := outcomeOK
	switch {
	case err != nil:
		outcome = outcomeFailed
	case out.HeldBack:
		outcome = outcomeHeld
	}
	// Every outcome is present from the first scan on, so a first
	// failure reads as a rise from 0.
	for _, o := range []string{outcomeOK, outcomeFailed, outcomeHeld} {
		m.scans.WithLabelValues(libraryID, o)
	}
	m.scans.WithLabelValues(libraryID, outcome).Inc()
	if err != nil {
		return
	}
	for change, n := range map[string]int{"added": out.Added, "changed": out.Changed, "missing": out.Missing, "removed": out.Removed} {
		m.changes.WithLabelValues(libraryID, change).Add(float64(n))
	}
}

func (m *scanMetrics) details(libraryID string, ok, failed int, err error) {
	if m == nil {
		return
	}
	m.probed.WithLabelValues(libraryID, outcomeOK).Add(float64(ok))
	m.probed.WithLabelValues(libraryID, outcomeFailed).Add(float64(failed))
	m.stage(libraryID, StageDetails, err)
}

func (m *scanMetrics) fingerprints(libraryID string, done int, err error) {
	if m == nil {
		return
	}
	m.sampled.WithLabelValues(libraryID).Add(float64(done))
	m.stage(libraryID, StageFingerprints, err)
}

func (m *scanMetrics) stage(libraryID, stage string, err error) {
	c := m.stagesEnded.WithLabelValues(libraryID, stage)
	if err != nil {
		c.Inc()
	}
}
