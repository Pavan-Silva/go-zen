package zen

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouter_ApplyRouteMatchMetadata(t *testing.T) {
	t.Run("matched route", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/users/42", nil)
		m := routeMatch{
			kind:   matchRoute,
			route:  &routeEntry{pattern: "GET /users/{id}", wildcards: []string{"id"}},
			params: []string{"42"},
		}
		applyRouteMatchMetadata(r, &m)
		if r.Pattern != "GET /users/{id}" || r.PathValue("id") != "42" {
			t.Fatalf("Pattern = %q, id = %q; want GET /users/{id}, 42", r.Pattern, r.PathValue("id"))
		}
	})

	t.Run("redirect sets and clears pattern", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/tree", nil)
		applyRouteMatchMetadata(r, &routeMatch{kind: matchRedirect, redirectPattern: "GET /tree/"})
		if r.Pattern != "GET /tree/" {
			t.Fatalf("Pattern = %q, want GET /tree/", r.Pattern)
		}
		applyRouteMatchMetadata(r, &routeMatch{kind: matchRedirect})
		if r.Pattern != "" {
			t.Fatalf("Pattern = %q, want empty", r.Pattern)
		}
	})

	for _, kind := range []matchKind{matchNotFound, matchMethodNotAllowed} {
		t.Run(fmt.Sprintf("clears pattern (kind %d)", kind), func(t *testing.T) {
			r := httptest.NewRequest("GET", "/x", nil)
			r.Pattern = "GET /old"
			applyRouteMatchMetadata(r, &routeMatch{kind: kind})
			if r.Pattern != "" {
				t.Fatalf("Pattern = %q, want empty", r.Pattern)
			}
		})
	}

	t.Run("bad request leaves pattern untouched", func(t *testing.T) {
		r := httptest.NewRequest("GET", "/x", nil)
		r.Pattern = "GET /keep"
		applyRouteMatchMetadata(r, &routeMatch{kind: matchBadRequest})
		if r.Pattern != "GET /keep" {
			t.Fatalf("Pattern = %q, want GET /keep", r.Pattern)
		}
		applyRouteMatchMetadata(nil, &routeMatch{kind: matchRoute})
	})
}

func TestEngine_CheckRequestBodyLimit(t *testing.T) {
	t.Run("nil request", func(t *testing.T) {
		e := New(":0", Config{MaxRequestBodyBytes: 4})
		if err := e.checkRequestBodyLimit(&Ctx{}); err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
	})

	t.Run("unlimited leaves body unchanged", func(t *testing.T) {
		e := New(":0", Config{MaxRequestBodyBytes: 0})
		req := httptest.NewRequest("POST", "/x", nil)
		req.Body = io.NopCloser(strings.NewReader("too long"))
		req.ContentLength = 8
		if err := e.checkRequestBodyLimit(&Ctx{Request: req, Response: httptest.NewRecorder()}); err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		body, err := io.ReadAll(req.Body)
		if err != nil || string(body) != "too long" {
			t.Fatalf("body = %q, err = %v; want too long, nil", body, err)
		}
	})

	t.Run("declared overflow", func(t *testing.T) {
		e := New(":0", Config{MaxRequestBodyBytes: 4})
		req := httptest.NewRequest("POST", "/x", nil)
		req.ContentLength = 5
		err := e.checkRequestBodyLimit(&Ctx{Request: req, Response: httptest.NewRecorder()})
		var httpErr *HTTPError
		if !errors.As(err, &httpErr) || httpErr.Status != http.StatusRequestEntityTooLarge {
			t.Fatalf("err = %v, want 413 HTTPError", err)
		}
	})

	t.Run("unknown length wraps body", func(t *testing.T) {
		e := New(":0", Config{MaxRequestBodyBytes: 4})
		req := httptest.NewRequest("POST", "/x", nil)
		req.Body = io.NopCloser(strings.NewReader("too long"))
		req.ContentLength = -1
		if err := e.checkRequestBodyLimit(&Ctx{Request: req, Response: httptest.NewRecorder()}); err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		_, err := io.ReadAll(req.Body)
		var maxErr *http.MaxBytesError
		if !errors.As(err, &maxErr) {
			t.Fatalf("read err = %v, want MaxBytesError", err)
		}
	})

	t.Run("nil body", func(t *testing.T) {
		e := New(":0", Config{MaxRequestBodyBytes: 4})
		req := httptest.NewRequest("POST", "/x", nil)
		req.Body = nil
		if err := e.checkRequestBodyLimit(&Ctx{Request: req, Response: httptest.NewRecorder()}); err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
	})
}

func TestEngine_RebuildGlobalChain(t *testing.T) {
	e := New(":0")
	if e.globalChain != nil {
		t.Fatal("globalChain should be nil without root middleware")
	}
	e.Use(func(c *Ctx) error { return c.Next() })
	if e.globalChain == nil {
		t.Fatal("globalChain should be set after root middleware is registered")
	}
	e.RouterGroup.middleware = nil
	e.rebuildGlobalChain()
	if e.globalChain != nil {
		t.Fatal("globalChain should be nil after root middleware is cleared")
	}
}

func TestRouter_DispatchOutcomesBypassErrorHandler(t *testing.T) {
	app := New(":0")
	errorCalls := 0
	app.ErrorHandler = func(c *Ctx, _ error) {
		errorCalls++
		_ = c.String(http.StatusInternalServerError, "handled")
	}
	app.GET("/users/{id}", func(c *Ctx) error { return c.String(http.StatusOK, "ok") })
	app.GET("/tree/", func(c *Ctx) error { return c.String(http.StatusOK, "tree") })

	var committedAfter []bool
	app.Use(func(c *Ctx) error {
		c.Response.Header().Set("X-Root", "ran")
		err := c.Next()
		committedAfter = append(committedAfter, c.committed)
		return err
	})

	cases := []struct {
		name       string
		method     string
		target     string
		mutate     func(*http.Request)
		wantStatus int
		wantAllow  string
		wantLoc    string
	}{
		{name: "not-found", method: "GET", target: "/missing", wantStatus: http.StatusNotFound},
		{name: "method-not-allowed", method: "POST", target: "/users/42", wantStatus: http.StatusMethodNotAllowed, wantAllow: "GET, HEAD"},
		{name: "trailing-slash-redirect", method: "GET", target: "/tree", wantStatus: http.StatusTemporaryRedirect, wantLoc: "/tree/"},
		{name: "clean-path-redirect", method: "GET", target: "/users//42", wantStatus: http.StatusTemporaryRedirect, wantLoc: "/users/42"},
		{name: "bad-request", method: "GET", target: "/users/42", mutate: func(r *http.Request) { r.RequestURI = "*" }, wantStatus: http.StatusBadRequest},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.mutate != nil {
				tc.mutate(req)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := w.Header().Get("Allow"); got != tc.wantAllow {
				t.Fatalf("Allow = %q, want %q", got, tc.wantAllow)
			}
			if got := w.Header().Get("Location"); got != tc.wantLoc {
				t.Fatalf("Location = %q, want %q", got, tc.wantLoc)
			}
			if got := w.Header().Get("X-Root"); got != "ran" {
				t.Fatalf("X-Root = %q, want ran", got)
			}
			if errorCalls != 0 {
				t.Fatalf("ErrorHandler called %d times, want 0", errorCalls)
			}
			if i >= len(committedAfter) || !committedAfter[i] {
				t.Fatalf("committed after Next = %v, want true", committedAfter)
			}
		})
	}
}

func TestGroup_MiddlewareCapturedAtRegistration(t *testing.T) {
	app := New(":0")
	api := app.Group("/api")

	var earlyOrder, lateOrder []string
	api.GET("/early", func(c *Ctx) error {
		earlyOrder = append(earlyOrder, "handler")
		return c.String(http.StatusOK, "ok")
	})
	api.Use(func(c *Ctx) error {
		lateOrder = append(lateOrder, "late-middleware")
		return c.Next()
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/api/early", nil))
	if w.Code != http.StatusOK || len(earlyOrder) != 1 || earlyOrder[0] != "handler" {
		t.Fatalf("early route order = %v status = %d, want only handler", earlyOrder, w.Code)
	}
	if len(lateOrder) != 0 {
		t.Fatalf("late middleware ran for early route: %v", lateOrder)
	}

	api.GET("/late", func(c *Ctx) error {
		lateOrder = append(lateOrder, "handler")
		return c.String(http.StatusOK, "ok")
	})
	w = httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/api/late", nil))
	if w.Code != http.StatusOK || len(lateOrder) != 2 || lateOrder[0] != "late-middleware" || lateOrder[1] != "handler" {
		t.Fatalf("late route order = %v status = %d, want late-middleware then handler", lateOrder, w.Code)
	}
}

func TestGroup_MiddlewareOnlyRunsForMatchedRoutes(t *testing.T) {
	app := New(":0")
	called := false
	api := app.Group("/api", func(c *Ctx) error {
		called = true
		return c.Next()
	})
	api.GET("/exists", func(c *Ctx) error { return c.String(http.StatusOK, "ok") })

	for _, tc := range []struct {
		method, path string
		wantStatus   int
	}{
		{"GET", "/api/exists", http.StatusOK},
		{"GET", "/api/missing", http.StatusNotFound},
		{"POST", "/api/exists", http.StatusMethodNotAllowed},
	} {
		called = false
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(tc.method, tc.path, nil))
		if w.Code != tc.wantStatus {
			t.Fatalf("%s %s status = %d, want %d", tc.method, tc.path, w.Code, tc.wantStatus)
		}
		wantCalled := tc.wantStatus == http.StatusOK
		if called != wantCalled {
			t.Fatalf("%s %s group middleware called = %v, want %v", tc.method, tc.path, called, wantCalled)
		}
	}
}
