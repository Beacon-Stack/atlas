package pulse

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/beacon-stack/atlas/internal/config"
)

// Connection states reported by Manager.Status.
const (
	StateDisabled   = "disabled"   // no Pulse URL or API key configured
	StateConnecting = "connecting" // registration in progress (retries for about two minutes)
	StateConnected  = "connected"  // registered and sending heartbeats
	StateFailed     = "failed"     // Pulse was unreachable; Atlas tries again every few minutes
)

// retryWait is the pause between one failed registration (itself about
// two minutes of retries) and the next.
const retryWait = time.Minute

// Status describes the Pulse connection for the system status endpoint.
type Status struct {
	State        string `json:"state" enum:"disabled,connecting,connected,failed" doc:"Connection state"`
	URL          string `json:"url" doc:"Configured Pulse address; empty when not configured"`
	ServiceID    string `json:"service_id,omitempty" doc:"ID Pulse assigned to this Atlas instance"`
	AdvertiseURL string `json:"advertise_url,omitempty" doc:"Address Atlas told Pulse it can be reached at"`
	Error        string `json:"error,omitempty" doc:"Why the last registration attempt failed. Atlas keeps trying"`
}

// Manager registers with Pulse in the background so a slow or absent
// Pulse never delays Atlas's own HTTP server. One attempt retries for
// about two minutes; Pulse probes Atlas's /health during that time, so
// the server has to be up already.
//
// An attempt that fails is not the end: Atlas finds its libraries only
// through Pulse, so the manager goes on trying until it is registered or
// closed. Pulse starting after Atlas, or restarting while Atlas starts,
// must not need a restart of Atlas.
type Manager struct {
	mu     sync.Mutex
	status Status
	integ  *Integration
	closed bool
	// done is closed after the first attempt, connected once registered,
	// stop when Close is called.
	done      chan struct{}
	connected chan struct{}
	stop      chan struct{}
}

// registerFunc is New's signature, replaceable in tests.
type registerFunc func(cfg config.PulseConfig, serverHost string, serverPort int, serviceAPIKey string, logger *slog.Logger) (*Integration, error)

// Start begins registration and returns immediately.
func Start(cfg config.PulseConfig, serverHost string, serverPort int, serviceAPIKey string, logger *slog.Logger) *Manager {
	return start(New, cfg, serverHost, serverPort, serviceAPIKey, logger)
}

func start(register registerFunc, cfg config.PulseConfig, serverHost string, serverPort int, serviceAPIKey string, logger *slog.Logger) *Manager {
	return startRetrying(register, retryWait, cfg, serverHost, serverPort, serviceAPIKey, logger)
}

func startRetrying(register registerFunc, wait time.Duration, cfg config.PulseConfig, serverHost string, serverPort int, serviceAPIKey string, logger *slog.Logger) *Manager {
	m := &Manager{done: make(chan struct{}), connected: make(chan struct{}), stop: make(chan struct{})}
	m.status = Status{State: StateDisabled, URL: cfg.URL}
	if cfg.URL == "" {
		logger.Info("pulse integration disabled (no URL configured)")
		close(m.done)
		return m
	}
	m.status.State = StateConnecting
	m.status.AdvertiseURL = AdvertiseURL(serverHost, serverPort)

	go func() {
		for attempt := 1; ; attempt++ {
			integ, err := register(cfg, serverHost, serverPort, serviceAPIKey, logger)
			finished := m.settle(integ, err, attempt, logger)
			if attempt == 1 {
				close(m.done)
			}
			if finished {
				return
			}
			select {
			case <-m.stop:
				return
			case <-time.After(wait):
			}
		}
	}()
	return m
}

// settle records the outcome of one registration attempt and reports
// whether there is nothing more to try.
func (m *Manager) settle(integ *Integration, err error, attempt int, logger *slog.Logger) (finished bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	switch {
	case m.closed:
		// Shutdown began while registration was still retrying.
		integ.Close()
		return true
	case err != nil:
		m.status.State = StateFailed
		m.status.Error = err.Error()
		// Said once; the attempts that follow log their own failures.
		if attempt == 1 {
			logger.Warn("pulse unavailable; libraries cannot be found until it answers. Trying again every few minutes", "error", err)
		}
		return false
	case integ == nil:
		// Configured URL but no usable API key.
		m.status.State = StateDisabled
		return true
	default:
		m.integ = integ
		m.status.State = StateConnected
		m.status.Error = ""
		m.status.ServiceID = integ.Client.ServiceID()
		close(m.connected)
		if attempt > 1 {
			logger.Info("pulse answered; registered", "attempt", attempt)
		}
		return true
	}
}

// Status returns the current connection state.
func (m *Manager) Status() Status {
	if m == nil {
		return Status{State: StateDisabled}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

// Integration returns the registered integration, or nil while Atlas is
// not connected to Pulse.
func (m *Manager) Integration() *Integration {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.integ
}

// Done is closed once the first registration attempt has finished,
// whatever the outcome.
func (m *Manager) Done() <-chan struct{} { return m.done }

// Connected is closed once Atlas is registered with Pulse. It never
// closes when Pulse is not configured.
func (m *Manager) Connected() <-chan struct{} {
	if m == nil {
		return nil
	}
	return m.connected
}

// Close stops heartbeats and further registration attempts. It does not
// wait for an attempt that is still retrying; that attempt closes its
// own client when it finishes.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if !m.closed && m.stop != nil {
		close(m.stop)
	}
	m.closed = true
	integ := m.integ
	m.integ = nil
	m.mu.Unlock()
	integ.Close()
}

// MediaManagerType is the Pulse service type of Pilot and Prism. Other
// apps declare content:tv and content:movies too (they work with that
// content), so the type is what marks an app that owns a library.
const MediaManagerType = "media-manager"

// Peer is another Beacon app, as Pulse describes it.
type Peer struct {
	// ID is the id Pulse gave the app.
	ID   string
	Name string
	// Kind is "tv" or "movies", from the content capability it declares.
	Kind   string
	URL    string
	APIKey string
	// Status is Pulse's view of it: online, degraded, offline, unknown.
	Status string
}

// ErrNotConnected is returned while Atlas is not registered with Pulse.
var ErrNotConnected = errors.New("not connected to Pulse")

// MediaManagers returns the apps that own a library (Pilot, Prism). An
// app Pulse lists without an address, a key or a content capability is
// left out: Atlas could not ask it anything.
func (m *Manager) MediaManagers(ctx context.Context) ([]Peer, error) {
	integ := m.Integration()
	if integ == nil || integ.Client == nil {
		return nil, ErrNotConnected
	}
	services, err := integ.Client.DiscoverByType(ctx, MediaManagerType)
	if err != nil {
		return nil, fmt.Errorf("asking Pulse for its apps: %w", err)
	}
	peers := make([]Peer, 0, len(services))
	for _, svc := range services {
		kind := ""
		switch {
		case slices.Contains(svc.Capabilities, "content:tv"):
			kind = "tv"
		case slices.Contains(svc.Capabilities, "content:movies"):
			kind = "movies"
		}
		if kind == "" || svc.APIURL == "" || svc.APIKey == "" {
			continue
		}
		peers = append(peers, Peer{ID: svc.ID, Name: svc.Name, Kind: kind, URL: svc.APIURL, APIKey: svc.APIKey, Status: svc.Status})
	}
	return peers, nil
}
