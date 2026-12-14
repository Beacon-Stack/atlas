package ws

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/beacon-stack/atlas/internal/events"
)

func dial(t *testing.T, ctx context.Context, url string) *websocket.Conn {
	t.Helper()
	conn, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(url, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	return conn
}

func (h *Hub) connected() int {
	h.mu.Lock()
	defer h.mu.Unlock()
	return len(h.clients)
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); !ok(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
	}
}

// An event reaches every connected browser, and a browser that leaves
// is forgotten.
func TestHub_EventReachesEveryClient(t *testing.T) {
	hub := NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	srv := httptest.NewServer(hub)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	a, b := dial(t, ctx, srv.URL), dial(t, ctx, srv.URL)
	waitFor(t, "both clients", func() bool { return hub.connected() == 2 })

	hub.HandleEvent(ctx, events.Event{Type: "scan_finished", Data: map[string]any{"library_id": "l1"}})
	for name, conn := range map[string]*websocket.Conn{"first": a, "second": b} {
		_, data, err := conn.Read(ctx)
		if err != nil {
			t.Fatalf("%s client: %v", name, err)
		}
		var got events.Event
		if err := json.Unmarshal(data, &got); err != nil || got.Type != "scan_finished" || got.Data["library_id"] != "l1" {
			t.Errorf("%s client got %s (%v); want the event", name, data, err)
		}
	}

	_ = a.Close(websocket.StatusNormalClosure, "")
	waitFor(t, "the closed client to be forgotten", func() bool { return hub.connected() == 1 })
	hub.HandleEvent(ctx, events.Event{Type: "again"})
	if _, data, err := b.Read(ctx); err != nil || !strings.Contains(string(data), "again") {
		t.Errorf("the remaining client got %s (%v); want the second event", data, err)
	}
	_ = b.Close(websocket.StatusNormalClosure, "")
}

// A browser that stops reading must not hold up the others: its events
// are dropped once its buffer is full, and sending never blocks.
func TestHub_SlowClientDoesNotBlock(t *testing.T) {
	hub := NewHub(slog.New(slog.NewTextHandler(io.Discard, nil)))
	stuck := make(chan []byte) // nobody reads it
	hub.clients[stuck] = struct{}{}

	done := make(chan struct{})
	go func() {
		hub.HandleEvent(context.Background(), events.Event{Type: "x"})
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("HandleEvent blocked on a client that does not read")
	}
}
