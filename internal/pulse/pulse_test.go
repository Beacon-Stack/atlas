package pulse

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/beacon-stack/pulse/pkg/sdk"

	"github.com/beacon-stack/atlas/internal/config"
)

func discardLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

// fakePulse records what Atlas sends when it registers.
type fakePulse struct {
	mu       sync.Mutex
	body     map[string]any
	apiKey   string
	requests int
}

func (f *fakePulse) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/services/register", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests++
		f.apiKey = r.Header.Get("X-Api-Key")
		_ = json.NewDecoder(r.Body).Decode(&f.body)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(sdk.Service{ID: "svc-123", Name: "atlas", Type: ServiceType})
	})
	return mux
}

// The registration payload is a contract with Pulse. Atlas must declare
// no "content:*" capability: Pulse assigns indexers to every service that
// has one, and Hail takes such a service for Pilot or Prism.
func TestNew_RegistersAsLibraryManager(t *testing.T) {
	fake := &fakePulse{}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()
	t.Setenv("ADVERTISE_HOST", "atlas.lan")

	integ, err := New(config.PulseConfig{URL: srv.URL, APIKey: "pulse-key"}, "0.0.0.0", 8888, "atlas-own-key", discardLogger())
	if err != nil || integ == nil {
		t.Fatalf("New = %v, %v; want an integration", integ, err)
	}
	defer integ.Close()

	fake.mu.Lock()
	defer fake.mu.Unlock()
	if fake.apiKey != "pulse-key" {
		t.Errorf("X-Api-Key sent to Pulse = %q; want pulse-key", fake.apiKey)
	}
	want := map[string]any{
		"name":       "atlas",
		"type":       "library-manager",
		"api_url":    "http://atlas.lan:8888",
		"health_url": "http://atlas.lan:8888/health",
		"api_key":    "atlas-own-key",
	}
	for k, v := range want {
		if fake.body[k] != v {
			t.Errorf("registration %s = %v; want %v", k, fake.body[k], v)
		}
	}
	caps, _ := fake.body["capabilities"].([]any)
	if len(caps) != 1 || caps[0] != CapabilityInventory {
		t.Errorf("capabilities = %v; want only %q", caps, CapabilityInventory)
	}
	for _, c := range caps {
		if name, _ := c.(string); strings.HasPrefix(name, "content:") {
			t.Errorf("capability %q makes Pulse assign indexers to Atlas", name)
		}
	}
	if integ.Client.ServiceID() != "svc-123" {
		t.Errorf("ServiceID = %q; want svc-123", integ.Client.ServiceID())
	}
}

func TestNew_DisabledWithoutURL(t *testing.T) {
	integ, err := New(config.PulseConfig{}, "0.0.0.0", 8888, "k", discardLogger())
	if integ != nil || err != nil {
		t.Fatalf("New with no URL = %v, %v; want nil, nil", integ, err)
	}
}

func TestAdvertiseURL(t *testing.T) {
	t.Setenv("ADVERTISE_HOST", "")
	if got := AdvertiseURL("192.168.1.5", 8888); got != "http://192.168.1.5:8888" {
		t.Errorf("explicit bind host: got %q", got)
	}
	if got := AdvertiseURL("::1", 8888); got != "http://[::1]:8888" {
		t.Errorf("IPv6 bind host: got %q", got)
	}
	t.Setenv("ADVERTISE_HOST", "nas")
	for _, bind := range []string{"0.0.0.0", "", "::"} {
		if got := AdvertiseURL(bind, 8888); got != "http://nas:8888" {
			t.Errorf("bind %q with ADVERTISE_HOST: got %q", bind, got)
		}
	}
	// An explicit bind address wins over ADVERTISE_HOST.
	if got := AdvertiseURL("10.0.0.9", 8888); got != "http://10.0.0.9:8888" {
		t.Errorf("explicit bind host with ADVERTISE_HOST set: got %q", got)
	}
}

func TestAPIKeyFromPulseConfig(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if got := apiKeyFromPulseConfig(write("a.yaml", "auth:\n  api_key: \"abc123\"\n")); got != "abc123" {
		t.Errorf("quoted key: got %q", got)
	}
	if got := apiKeyFromPulseConfig(write("b.yaml", "auth:\n  api_key: '***'\n")); got != "" {
		t.Errorf("masked key must be ignored: got %q", got)
	}
	if got := apiKeyFromPulseConfig(filepath.Join(dir, "missing.yaml")); got != "" {
		t.Errorf("missing file: got %q", got)
	}
}

func waitDone(t *testing.T, m *Manager) {
	t.Helper()
	select {
	case <-m.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("registration did not finish")
	}
}

func TestManager_DisabledWithoutURL(t *testing.T) {
	m := Start(config.PulseConfig{}, "0.0.0.0", 8888, "k", discardLogger())
	waitDone(t, m)
	if s := m.Status(); s.State != StateDisabled {
		t.Fatalf("state = %q; want disabled", s.State)
	}
	if m.Integration() != nil {
		t.Fatal("Integration() must be nil when disabled")
	}
	m.Close() // must not panic
}

func TestManager_Connects(t *testing.T) {
	fake := &fakePulse{}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	m := Start(config.PulseConfig{URL: srv.URL, APIKey: "pulse-key"}, "127.0.0.1", 8888, "k", discardLogger())
	waitDone(t, m)
	defer m.Close()

	s := m.Status()
	if s.State != StateConnected || s.ServiceID != "svc-123" || s.URL != srv.URL {
		t.Fatalf("status = %+v; want connected with service id svc-123", s)
	}
	if s.AdvertiseURL != "http://127.0.0.1:8888" {
		t.Errorf("AdvertiseURL = %q", s.AdvertiseURL)
	}
	if m.Integration() == nil {
		t.Fatal("Integration() is nil after connecting")
	}
}

func TestManager_FailureKeepsRunningStandalone(t *testing.T) {
	failing := func(config.PulseConfig, string, int, string, *slog.Logger) (*Integration, error) {
		return nil, errors.New("connection refused")
	}
	m := start(failing, config.PulseConfig{URL: "http://pulse.invalid:9696", APIKey: "k"}, "0.0.0.0", 8888, "k", discardLogger())
	waitDone(t, m)
	s := m.Status()
	if s.State != StateFailed || s.Error != "connection refused" {
		t.Fatalf("status = %+v; want failed with the error", s)
	}
	if m.Integration() != nil {
		t.Fatal("Integration() must be nil after a failed registration")
	}
	m.Close()
}

// Pulse being down when Atlas starts must not need a restart of Atlas:
// the manager goes on trying and connects once Pulse answers.
func TestManager_KeepsTryingUntilPulseAnswers(t *testing.T) {
	fake := &fakePulse{}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	up := make(chan struct{})
	register := func(cfg config.PulseConfig, host string, port int, key string, logger *slog.Logger) (*Integration, error) {
		select {
		case <-up:
			return New(cfg, host, port, key, logger)
		default:
			return nil, errors.New("connection refused")
		}
	}
	m := startRetrying(register, 5*time.Millisecond, config.PulseConfig{URL: srv.URL, APIKey: "k"}, "127.0.0.1", 8888, "k", discardLogger())
	defer m.Close()
	waitDone(t, m)
	if s := m.Status(); s.State != StateFailed || s.Error != "connection refused" {
		t.Fatalf("status after the first attempt = %+v; want failed", s)
	}
	select {
	case <-m.Connected():
		t.Fatal("connected while Pulse was down")
	default:
	}

	close(up)
	select {
	case <-m.Connected():
	case <-time.After(5 * time.Second):
		t.Fatal("did not connect once Pulse answered")
	}
	if s := m.Status(); s.State != StateConnected || s.Error != "" || s.ServiceID != "svc-123" {
		t.Fatalf("status = %+v; want connected, no error", s)
	}
	if m.Integration() == nil {
		t.Fatal("Integration() is nil after connecting")
	}
}

// Close ends the attempts.
func TestManager_CloseStopsTrying(t *testing.T) {
	var attempts atomic.Int64
	failing := func(config.PulseConfig, string, int, string, *slog.Logger) (*Integration, error) {
		attempts.Add(1)
		return nil, errors.New("connection refused")
	}
	m := startRetrying(failing, 5*time.Millisecond, config.PulseConfig{URL: "http://pulse.invalid:9696", APIKey: "k"}, "0.0.0.0", 8888, "k", discardLogger())
	waitDone(t, m)
	m.Close()
	time.Sleep(30 * time.Millisecond) // lets an attempt already under way finish
	n := attempts.Load()
	time.Sleep(60 * time.Millisecond)
	if got := attempts.Load(); got != n {
		t.Fatalf("%d more attempts after Close", got-n)
	}
}

// Shutting down while registration is still retrying must not leave a
// heartbeat goroutine running once the registration finally succeeds.
func TestManager_CloseDuringRegistration(t *testing.T) {
	fake := &fakePulse{}
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	release := make(chan struct{})
	slow := func(cfg config.PulseConfig, host string, port int, key string, logger *slog.Logger) (*Integration, error) {
		<-release
		return New(cfg, host, port, key, logger)
	}
	m := start(slow, config.PulseConfig{URL: srv.URL, APIKey: "k"}, "127.0.0.1", 8888, "k", discardLogger())
	if s := m.Status(); s.State != StateConnecting {
		t.Fatalf("state before registration finishes = %q; want connecting", s.State)
	}
	m.Close()
	close(release)
	waitDone(t, m)
	if m.Integration() != nil {
		t.Fatal("Integration() must stay nil when Close ran before registration finished")
	}
}

// Pilot and Prism are found only here. An app is asked for its libraries
// by the kind its capability names, and one Atlas could not ask (no
// address, no key, no content capability) is left out.
func TestManager_MediaManagers(t *testing.T) {
	services := []sdk.Service{
		{ID: "p1", Name: "pilot", Type: MediaManagerType, APIURL: "http://pilot:8383", APIKey: "pilot-key", Status: "online", Capabilities: []string{"supports_torrent", "content:tv"}},
		{ID: "p2", Name: "prism", Type: MediaManagerType, APIURL: "http://prism:8282", APIKey: "prism-key", Status: "offline", Capabilities: []string{"content:movies"}},
		{ID: "p3", Name: "no-key", Type: MediaManagerType, APIURL: "http://x", Capabilities: []string{"content:tv"}},
		{ID: "p4", Name: "no-address", Type: MediaManagerType, APIKey: "k", Capabilities: []string{"content:movies"}},
		{ID: "p5", Name: "no-content", Type: MediaManagerType, APIURL: "http://y", APIKey: "k", Capabilities: []string{"supports_torrent"}},
	}
	fake := &fakePulse{}
	mux := http.NewServeMux()
	mux.Handle("/", fake.handler())
	var askedType, askedKey string
	fail := false
	mux.HandleFunc("GET /api/v1/services/discover", func(w http.ResponseWriter, r *http.Request) {
		askedType, askedKey = r.URL.Query().Get("type"), r.Header.Get("X-Api-Key")
		if fail {
			http.Error(w, "down", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(services)
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	m := Start(config.PulseConfig{URL: srv.URL, APIKey: "pulse-key"}, "127.0.0.1", 8888, "k", discardLogger())
	waitDone(t, m)
	defer m.Close()

	got, err := m.MediaManagers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []Peer{
		{ID: "p1", Name: "pilot", Kind: "tv", URL: "http://pilot:8383", APIKey: "pilot-key", Status: "online"},
		{ID: "p2", Name: "prism", Kind: "movies", URL: "http://prism:8282", APIKey: "prism-key", Status: "offline"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("peers = %+v\nwant    %+v", got, want)
	}
	if askedType != MediaManagerType || askedKey != "pulse-key" {
		t.Errorf("asked Pulse for type %q with key %q; want %q with the Pulse key", askedType, askedKey, MediaManagerType)
	}

	// Pulse failing is an error, never an empty list: the caller keeps
	// what it knew.
	fail = true
	if got, err := m.MediaManagers(context.Background()); err == nil {
		t.Errorf("Pulse answered 500: peers = %+v, no error", got)
	}
}

func TestManager_MediaManagersWhileNotConnected(t *testing.T) {
	m := Start(config.PulseConfig{}, "127.0.0.1", 8888, "k", discardLogger())
	waitDone(t, m)
	defer m.Close()
	if _, err := m.MediaManagers(context.Background()); !errors.Is(err, ErrNotConnected) {
		t.Errorf("err = %v; want ErrNotConnected", err)
	}
}
