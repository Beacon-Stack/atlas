package middleware

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A handler that panics answers 500 without saying why to the caller;
// the reason goes to the log. The server goes on serving.
func TestRecovery_PanicIsA500AndIsLogged(t *testing.T) {
	var log bytes.Buffer
	h := Recovery(slog.New(slog.NewTextHandler(&log, nil)))(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/boom" {
			panic("secret detail")
		}
		w.WriteHeader(http.StatusNoContent)
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/boom", nil))
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("status %d, type %q; want a JSON 500", rec.Code, rec.Header().Get("Content-Type"))
	}
	if body := rec.Body.String(); strings.Contains(body, "secret detail") || !strings.Contains(body, `"status":500`) {
		t.Errorf("body = %s; want a plain 500 without the panic's text", body)
	}
	if out := log.String(); !strings.Contains(out, "secret detail") || !strings.Contains(out, "path=/boom") {
		t.Errorf("log = %s; want the panic and the path", out)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/fine", nil))
	if rec.Code != http.StatusNoContent {
		t.Errorf("after a panic: status %d; want the next request served", rec.Code)
	}
}
