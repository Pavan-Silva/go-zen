package zen

import (
	"bytes"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRouter_GlobalMiddlewareCoversOutcomes(t *testing.T) {
	app := New(":0")
	app.GET("/users/{id}", func(c Ctx) error { return c.String(http.StatusOK, "user "+c.Param("id")) })
	app.GET("/tree/", func(c Ctx) error { return c.String(http.StatusOK, "tree") })
	app.Use(func(c Ctx) error {
		c.Response.Header().Set("X-Middleware", "global")
		return c.Next()
	})

	cases := []struct {
		name            string
		method          string
		target          string
		mutate          func(*http.Request)
		wantStatus      int
		wantBody        string
		wantContentType string
		wantAllow       string
		wantLocation    string
		wantConnection  string
	}{
		{
			name:            "matched",
			method:          "GET",
			target:          "/users/42",
			wantStatus:      http.StatusOK,
			wantBody:        "user 42",
			wantContentType: "text/plain; charset=utf-8",
		},
		{
			name:            "not-found",
			method:          "GET",
			target:          "/missing",
			wantStatus:      http.StatusNotFound,
			wantBody:        "404 page not found\n",
			wantContentType: "text/plain; charset=utf-8",
		},
		{
			name:            "method-not-allowed",
			method:          "POST",
			target:          "/users/42",
			wantStatus:      http.StatusMethodNotAllowed,
			wantBody:        "Method Not Allowed\n",
			wantContentType: "text/plain; charset=utf-8",
			wantAllow:       "GET, HEAD",
		},
		{
			name:            "trailing-slash-redirect",
			method:          "GET",
			target:          "/tree",
			wantStatus:      http.StatusTemporaryRedirect,
			wantBody:        "<a href=\"/tree/\">Temporary Redirect</a>.\n\n",
			wantContentType: "text/html; charset=utf-8",
			wantLocation:    "/tree/",
		},
		{
			name:            "clean-path-redirect",
			method:          "GET",
			target:          "/users//42",
			wantStatus:      http.StatusTemporaryRedirect,
			wantBody:        "<a href=\"/users/42\">Temporary Redirect</a>.\n\n",
			wantContentType: "text/html; charset=utf-8",
			wantLocation:    "/users/42",
		},
		{
			name:           "asterisk-form-bad-request",
			method:         "GET",
			target:         "/users/42",
			mutate:         func(r *http.Request) { r.RequestURI = "*" },
			wantStatus:     http.StatusBadRequest,
			wantConnection: "close",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			if tc.mutate != nil {
				tc.mutate(req)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)

			if got := w.Header().Get("X-Middleware"); got != "global" {
				t.Fatalf("X-Middleware = %q, want global", got)
			}
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := w.Body.String(); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
			if got := w.Header().Get("Content-Type"); got != tc.wantContentType {
				t.Fatalf("Content-Type = %q, want %q", got, tc.wantContentType)
			}
			if got := w.Header().Get("Allow"); got != tc.wantAllow {
				t.Fatalf("Allow = %q, want %q", got, tc.wantAllow)
			}
			if got := w.Header().Get("Location"); got != tc.wantLocation {
				t.Fatalf("Location = %q, want %q", got, tc.wantLocation)
			}
			if got := w.Header().Get("Connection"); got != tc.wantConnection {
				t.Fatalf("Connection = %q, want %q", got, tc.wantConnection)
			}
		})
	}
}

func TestRouter_GlobalMiddlewareShortCircuitsFallback(t *testing.T) {
	app := New(":0")
	app.Use(func(c Ctx) error {
		c.Response.Header().Set("X-Middleware", "global")
		return c.String(http.StatusOK, "short-circuit")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/missing", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Body.String(); got != "short-circuit" {
		t.Fatalf("body = %q, want short-circuit", got)
	}
	if strings.Contains(w.Body.String(), "404 page not found") {
		t.Fatalf("body = %q, want no fallback body", w.Body.String())
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "" {
		t.Fatalf("X-Content-Type-Options = %q, want no fallback header", got)
	}
	if got := w.Header().Get("X-Middleware"); got != "global" {
		t.Fatalf("X-Middleware = %q, want global", got)
	}
}

func TestRouter_GroupMiddlewareIsRouteScoped(t *testing.T) {
	app := New(":0")
	groupCalls, routeCalls := 0, 0
	routeMiddleware := func(c Ctx) error {
		routeCalls++
		return c.Next()
	}

	api := app.Group("/api", func(c Ctx) error {
		groupCalls++
		return c.Next()
	})
	api.GET("/exists", routeMiddleware, func(c Ctx) error { return c.String(http.StatusOK, "ok") })
	api.GET("/tree/", routeMiddleware, func(c Ctx) error { return c.String(http.StatusOK, "tree") })

	cases := []struct {
		name        string
		method      string
		target      string
		wantStatus  int
		wantMatched bool
	}{
		{name: "matched", method: "GET", target: "/api/exists", wantStatus: http.StatusOK, wantMatched: true},
		{name: "not-found", method: "GET", target: "/api/missing", wantStatus: http.StatusNotFound},
		{name: "method-not-allowed", method: "POST", target: "/api/exists", wantStatus: http.StatusMethodNotAllowed},
		{name: "trailing-slash-redirect", method: "GET", target: "/api/tree", wantStatus: http.StatusTemporaryRedirect},
		{name: "clean-path-redirect", method: "GET", target: "/api//exists", wantStatus: http.StatusTemporaryRedirect},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			groupCalls, routeCalls = 0, 0
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			wantCalls := 0
			if tc.wantMatched {
				wantCalls = 1
			}
			if groupCalls != wantCalls {
				t.Fatalf("group middleware calls = %d, want %d", groupCalls, wantCalls)
			}
			if routeCalls != wantCalls {
				t.Fatalf("route middleware calls = %d, want %d", routeCalls, wantCalls)
			}
		})
	}
}

func TestRouter_GroupMiddlewareSnapshotPerRoute(t *testing.T) {
	app := New(":0")
	rootCalls, apiCalls := 0, 0

	api := app.Group("/api")
	api.GET("/early", func(c Ctx) error { return c.String(http.StatusOK, "early") })
	api.Use(func(c Ctx) error {
		apiCalls++
		return c.Next()
	})
	api.GET("/late", func(c Ctx) error { return c.String(http.StatusOK, "late") })
	app.Use(func(c Ctx) error {
		rootCalls++
		return c.Next()
	})

	cases := []struct {
		name          string
		target        string
		wantBody      string
		wantRootCalls int
		wantAPICalls  int
	}{
		{name: "route-before-group-use", target: "/api/early", wantBody: "early", wantRootCalls: 1, wantAPICalls: 0},
		{name: "route-after-group-use", target: "/api/late", wantBody: "late", wantRootCalls: 1, wantAPICalls: 1},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rootCalls, apiCalls = 0, 0
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", tc.target, nil))

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", w.Code)
			}
			if got := w.Body.String(); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
			if rootCalls != tc.wantRootCalls {
				t.Fatalf("root middleware calls = %d, want %d", rootCalls, tc.wantRootCalls)
			}
			if apiCalls != tc.wantAPICalls {
				t.Fatalf("api middleware calls = %d, want %d", apiCalls, tc.wantAPICalls)
			}
		})
	}
}

func TestRouter_RootUseAfterRoutesCoversFallback(t *testing.T) {
	app := New(":0")
	app.GET("/exists", func(c Ctx) error { return c.String(http.StatusOK, "ok") })
	app.Use(func(c Ctx) error {
		c.Response.Header().Set("X-Root", "late")
		return c.Next()
	})

	cases := []struct {
		name       string
		target     string
		wantStatus int
		wantBody   string
	}{
		{name: "matched", target: "/exists", wantStatus: http.StatusOK, wantBody: "ok"},
		{name: "fallback", target: "/missing", wantStatus: http.StatusNotFound, wantBody: "404 page not found\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", tc.target, nil))

			if got := w.Header().Get("X-Root"); got != "late" {
				t.Fatalf("X-Root = %q, want late", got)
			}
			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := w.Body.String(); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
		})
	}
}

func TestRouter_FallbackCommittedForLaterMiddlewareError(t *testing.T) {
	app := New(":0")
	errorCalls := 0
	app.ErrorHandler = func(c Ctx, _ error) {
		errorCalls++
		_ = c.String(http.StatusInternalServerError, "handled")
	}
	app.GET("/users/{id}", func(c Ctx) error { return c.String(http.StatusOK, "ok") })
	app.GET("/tree/", func(c Ctx) error { return c.String(http.StatusOK, "tree") })
	app.Use(func(c Ctx) error {
		_ = c.Next()
		return errors.New("late middleware error")
	})

	cases := []struct {
		name         string
		method       string
		target       string
		wantStatus   int
		wantBody     string
		wantAllow    string
		wantLocation string
	}{
		{
			name:       "not-found",
			method:     "GET",
			target:     "/missing",
			wantStatus: http.StatusNotFound,
			wantBody:   "404 page not found\n",
		},
		{
			name:       "method-not-allowed",
			method:     "POST",
			target:     "/users/42",
			wantStatus: http.StatusMethodNotAllowed,
			wantBody:   "Method Not Allowed\n",
			wantAllow:  "GET, HEAD",
		},
		{
			name:         "redirect",
			method:       "GET",
			target:       "/tree",
			wantStatus:   http.StatusTemporaryRedirect,
			wantBody:     "<a href=\"/tree/\">Temporary Redirect</a>.\n\n",
			wantLocation: "/tree/",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			errorCalls = 0
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest(tc.method, tc.target, nil))

			if w.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", w.Code, tc.wantStatus)
			}
			if got := w.Body.String(); got != tc.wantBody {
				t.Fatalf("body = %q, want %q", got, tc.wantBody)
			}
			if got := w.Header().Get("Allow"); got != tc.wantAllow {
				t.Fatalf("Allow = %q, want %q", got, tc.wantAllow)
			}
			if got := w.Header().Get("Location"); got != tc.wantLocation {
				t.Fatalf("Location = %q, want %q", got, tc.wantLocation)
			}
			if errorCalls != 0 {
				t.Fatalf("ErrorHandler called %d times, want 0", errorCalls)
			}
		})
	}
}

type recordingResponseWriter struct {
	http.ResponseWriter
	status int
	body   bytes.Buffer
}

func (w *recordingResponseWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *recordingResponseWriter) Write(p []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	w.body.Write(p)
	return w.ResponseWriter.Write(p)
}

func TestRouter_FallbackWritesThroughReplacedResponse(t *testing.T) {
	app := New(":0")
	var recorder *recordingResponseWriter
	var committedAfterNext bool
	app.Use(func(c Ctx) error {
		original := c.Response
		recorder = &recordingResponseWriter{ResponseWriter: original}
		c.Response = recorder
		err := c.Next()
		committedAfterNext = c.state.committed
		c.Response = original
		return err
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/missing", nil))

	if recorder == nil {
		t.Fatal("root middleware did not install the recording writer")
	}
	if recorder.status != http.StatusNotFound {
		t.Fatalf("recording status = %d, want 404", recorder.status)
	}
	if got := recorder.body.String(); got != "404 page not found\n" {
		t.Fatalf("recording body = %q, want 404 page not found\\n", got)
	}
	if w.Code != http.StatusNotFound {
		t.Fatalf("underlying status = %d, want 404", w.Code)
	}
	if !committedAfterNext {
		t.Fatal("response state was not committed after Next returned")
	}
}

func TestRouter_RequestReplacementDoesNotReroute(t *testing.T) {
	app := New(":0")
	var gotPattern, gotParam, gotMethod, gotPath string
	app.GET("/users/{id}", func(c Ctx) error {
		gotPattern = c.Request.Pattern
		gotParam = c.Param("id")
		gotMethod = c.Request.Method
		gotPath = c.Request.URL.Path
		return c.String(http.StatusOK, "ok")
	})
	app.Use(func(c Ctx) error {
		replaced := c.Request.Clone(c.Request.Context())
		replaced.Method = http.MethodPost
		replaced.URL.Path = "/other"
		c.Request = replaced
		return c.Next()
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/users/42", nil))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if gotPattern != "GET /users/{id}" {
		t.Fatalf("Pattern = %q, want GET /users/{id}", gotPattern)
	}
	if gotParam != "42" {
		t.Fatalf("Param(id) = %q, want 42", gotParam)
	}
	if gotMethod != http.MethodPost {
		t.Fatalf("Method = %q, want POST", gotMethod)
	}
	if gotPath != "/other" {
		t.Fatalf("URL.Path = %q, want /other", gotPath)
	}
}
