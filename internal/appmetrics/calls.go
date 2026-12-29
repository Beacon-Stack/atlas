package appmetrics

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/beacon-stack/atlas/internal/pulse"
)

// What Atlas asks Pilot and Prism for, the purpose label of a call.
const (
	PurposeLibraries = "libraries" // which libraries the app has
	PurposeFiles     = "files"     // which files it tracks
	PurposeNames     = "names"     // what it would rename, and to rename
	PurposeRemoval   = "removal"   // to review a file for removal, and what became of it
	PurposeCleanup   = "cleanup"   // to move clutter to its recycle bin
)

// Discoverer finds the apps through Pulse. *pulse.Manager is one.
type Discoverer interface {
	MediaManagers(ctx context.Context) ([]pulse.Peer, error)
}

// Calls counts and times the requests Atlas makes to Pilot and Prism.
//
// A request carries only an address, and an address must not be a
// label. Calls is therefore also the Discoverer the services use: it
// remembers which address is which app, and labels each request with the
// app's name.
type Calls struct {
	next  Discoverer
	total *prometheus.CounterVec
	took  *prometheus.HistogramVec

	mu   sync.RWMutex
	apps map[string]string // address, without a slash at the end, to name
}

// NewCalls returns a Calls that finds the apps through next.
func NewCalls(reg prometheus.Registerer, next Discoverer) *Calls {
	c := &Calls{
		next: next,
		total: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "atlas_source_requests_total",
			Help: "Requests made to Pilot and Prism, by app, purpose and outcome: ok, refused (a 4xx answer), error (any other), timeout, unreachable, canceled.",
		}, []string{"source", "purpose", "outcome"}),
		took: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "atlas_source_request_duration_seconds",
			Help:    "How long Pilot and Prism took to begin their answer, or Atlas to give up on one.",
			Buckets: []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 300},
		}, []string{"source", "purpose"}),
		apps: map[string]string{},
	}
	reg.MustRegister(c.total, c.took)
	return c
}

// MediaManagers asks Pulse for the apps and remembers their addresses.
func (c *Calls) MediaManagers(ctx context.Context) ([]pulse.Peer, error) {
	peers, err := c.next.MediaManagers(ctx)
	if err != nil {
		return peers, err
	}
	apps := make(map[string]string, len(peers))
	for _, p := range peers {
		apps[strings.TrimRight(p.URL, "/")] = p.Name
	}
	c.mu.Lock()
	c.apps = apps
	c.mu.Unlock()
	return peers, nil
}

// app returns the name of the app at rawURL. The longest address wins:
// two apps can share a host behind one proxy.
func (c *Calls) app(rawURL string) string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	name, longest := "unknown", 0
	for base, n := range c.apps {
		if len(base) > longest && strings.HasPrefix(rawURL, base+"/") {
			name, longest = n, len(base)
		}
	}
	return name
}

// Transport returns a transport that counts what goes through it under
// this purpose.
func (c *Calls) Transport(purpose string) http.RoundTripper {
	return &transport{calls: c, purpose: purpose, next: http.DefaultTransport}
}

type transport struct {
	calls   *Calls
	purpose string
	next    http.RoundTripper
}

func (t *transport) RoundTrip(req *http.Request) (*http.Response, error) {
	start := time.Now()
	resp, err := t.next.RoundTrip(req)
	app := t.calls.app(req.URL.String())
	t.calls.took.WithLabelValues(app, t.purpose).Observe(time.Since(start).Seconds())
	t.calls.total.WithLabelValues(app, t.purpose, outcome(resp, err)).Inc()
	return resp, err
}

func outcome(resp *http.Response, err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &netErr) && netErr.Timeout():
		return "timeout"
	case err != nil:
		return "unreachable"
	case resp.StatusCode < 400:
		return "ok"
	case resp.StatusCode < 500:
		return "refused"
	}
	return "error"
}
