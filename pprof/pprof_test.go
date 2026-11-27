package pprof

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

// Regression: with a custom prefix, profile endpoints used to be registered
// with netpprof.Index, which resolves profile names by trimming a hardcoded
// "/debug/pprof/" prefix - custom prefixes silently returned the HTML index
// page instead of the requested profile.
func TestCustomPrefixServesProfiles(t *testing.T) {
	app := zen.New(":0")
	app.Install(New(Config{Prefix: "/prof"}))

	for _, path := range []string{"/prof/heap", "/prof/goroutine", "/prof/allocs"} {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		ct := w.Header().Get("Content-Type")
		if w.Code != http.StatusOK || strings.Contains(ct, "text/html") {
			t.Errorf("%s: expected profile data, got status=%d content-type=%q", path, w.Code, ct)
		}
	}
}

func TestSubgroup(t *testing.T) {
	app := zen.New(":0")
	app.Group("/internal").Install(New())

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/internal/debug/pprof/heap", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("subgroup profile = %d, want 200", w.Code)
	}
}

func TestDefaultPrefixStillWorks(t *testing.T) {
	app := zen.New(":0")
	app.Install(New())

	for _, path := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/cmdline"} {
		req := httptest.NewRequest("GET", path, nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("%s: unexpected status %d", path, w.Code)
		}
	}
}
