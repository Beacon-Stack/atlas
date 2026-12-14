package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	ServeStatic().ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
	return rec
}

// These hold with or without a built UI in web/static: a fresh clone
// embeds only placeholder.txt and serves a page that says so.
func TestServeStatic(t *testing.T) {
	index := get(t, "/")
	if index.Code != http.StatusOK || !strings.HasPrefix(index.Header().Get("Content-Type"), "text/html") {
		t.Fatalf("/: status %d, type %q; want the page", index.Code, index.Header().Get("Content-Type"))
	}
	// The page names its scripts by content hash, so it must never be
	// cached: an old copy would ask for scripts that no longer exist.
	if cc := index.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("/: Cache-Control = %q; want no-store", cc)
	}

	// A page of the app is not a file: the same page answers, and the
	// app shows the right screen.
	for _, path := range []string{"/libraries", "/browse/some-file-id", "/index.html", "/../etc/passwd"} {
		got := get(t, path)
		if got.Code != http.StatusOK || got.Body.String() != index.Body.String() {
			t.Errorf("%s: status %d; want the same page as /", path, got.Code)
		}
	}

	// A file that exists is served as itself.
	if got := get(t, "/placeholder.txt"); got.Code != http.StatusOK || got.Body.String() == index.Body.String() {
		t.Errorf("/placeholder.txt: status %d; want the file, not the page", got.Code)
	}

	// A missing script is a 404. Answering with the page would hand the
	// browser HTML where it expects JavaScript.
	if got := get(t, "/assets/gone-abc123.js"); got.Code != http.StatusNotFound {
		t.Errorf("missing asset: status %d; want 404", got.Code)
	}
}
