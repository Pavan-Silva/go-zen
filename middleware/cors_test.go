package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

func corsTestEngine() (*zen.Engine, *bool) {
	app := zen.New(":0")
	cfg := DefaultCORSConfig()
	cfg.AllowedOrigins = []string{"http://good.example"}
	app.Use(CORS(cfg))

	called := false
	app.OPTIONS("/api/thing", func(c zen.Ctx) error { called = true; c.String(http.StatusOK, "options-ok"); return nil })
	return app, &called
}

// Regression: every OPTIONS request with an Origin header used to be treated
// as a preflight and answered 204, bypassing registered OPTIONS handlers even
// when the request was not a preflight.
func TestCORS_PlainOptionsReachesHandler(t *testing.T) {
	app, called := corsTestEngine()

	req := httptest.NewRequest("OPTIONS", "/api/thing", nil)
	req.Header.Set("Origin", "http://good.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !*called {
		t.Fatalf("OPTIONS handler bypassed (status %d) for non-preflight request", w.Code)
	}
	if w.Code != http.StatusOK {
		t.Errorf("expected 200 from OPTIONS handler, got %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://good.example" {
		t.Errorf("CORS response headers missing, got Allow-Origin=%q", got)
	}
}

func TestCORS_PreflightStillIntercepted(t *testing.T) {
	app, _ := corsTestEngine()

	req := httptest.NewRequest("OPTIONS", "/api/thing", nil)
	req.Header.Set("Origin", "http://good.example")
	req.Header.Set("Access-Control-Request-Method", "POST")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusNoContent {
		t.Errorf("preflight should be answered with 204, got %d", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Methods"); got == "" {
		t.Error("preflight response missing Access-Control-Allow-Methods")
	}
}

func TestCORS_OptionsWithoutOriginReachesHandler(t *testing.T) {
	app, called := corsTestEngine()

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("OPTIONS", "/api/thing", nil))

	if !*called || w.Code != http.StatusOK {
		t.Errorf("same-origin OPTIONS without Origin header must reach handler, called=%v status=%d", *called, w.Code)
	}
}

func TestCORS_DisallowedOriginSetsVaryOrigin(t *testing.T) {
	app, _ := corsTestEngine()

	req := httptest.NewRequest("OPTIONS", "/api/thing", nil)
	req.Header.Set("Origin", "http://bad.example")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403 for a disallowed origin", w.Code)
	}

	found := false
	for _, value := range w.Header().Values("Vary") {
		if value == "Origin" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("Vary = %v, want an Origin entry", w.Header().Values("Vary"))
	}
}
