package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
)

type testAuthenticator struct {
	user *User
	err  error
}

func (a *testAuthenticator) Authenticate(_ *http.Request) (*User, error) {
	return a.user, a.err
}

var errUnauth = errors.New("unauthorized")

func TestMiddleware_Success(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{
		user: &User{ID: "1", Username: "john", Roles: []string{"admin"}},
	}))

	var captured *User
	app.GET("/protected", func(c *zen.Ctx) error {
		captured = GetUser(c)
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/protected", nil))

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if captured == nil || captured.ID != "1" {
		t.Fatalf("user not captured: %v", captured)
	}
}

func TestMiddleware_Failure(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{err: errUnauth}))
	app.GET("/protected", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/protected", nil))

	if w.Code != 401 {
		t.Fatalf("status = %d, want 401", w.Code)
	}
}

func TestMiddleware_FailureUsesJSONError(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{err: errUnauth}))
	app.GET("/protected", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/protected", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != zen.ContentTypeProblem {
		t.Fatalf("Content-Type = %q, want %q", ct, zen.ContentTypeProblem)
	}
	if !strings.Contains(w.Body.String(), `"detail"`) {
		t.Fatalf("body = %q, want structured error", w.Body.String())
	}
}

func TestMiddleware_BasicAuthChallenge(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&BasicAuth{Realm: "admin", Validate: func(string, string) (*User, error) {
		return nil, errUnauth
	}}))
	app.GET("/protected", func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/protected", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	if got := w.Header().Get("WWW-Authenticate"); got != `Basic realm="admin"` {
		t.Fatalf("WWW-Authenticate = %q, want Basic realm=\"admin\"", got)
	}
}

func TestMiddleware_Skip(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{err: errUnauth}, SkipPaths("/public")))

	var captured bool
	app.GET("/public", func(c *zen.Ctx) error {
		captured = true
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/public", nil))

	if !captured {
		t.Fatal("handler should be called for skipped path")
	}
	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestMiddleware_PanicsOnNilAuthenticator(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for nil Authenticator")
		}
	}()
	Middleware(nil)
}

func TestMiddleware_PanicsOnMultipleSkippers(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for multiple SkipFuncs")
		}
	}()
	Middleware(&testAuthenticator{}, SkipPaths("/a"), SkipPaths("/b"))
}

func TestRequireClaim_PanicsOnMultipleErrorHandlers(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("RequireClaim should panic on more than one error handler")
		}
	}()
	RequireClaim("tenant", "acme", func(*zen.Ctx) error { return nil }, func(*zen.Ctx) error { return nil })
}

func TestGetUser_Nil(t *testing.T) {
	app := zen.New(":0")
	app.GET("/no-auth", func(c *zen.Ctx) error {
		if u := GetUser(c); u != nil {
			t.Fatal("GetUser should return nil when not authenticated")
		}
		return c.String(200, "ok")
	})
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/no-auth", nil))
}

func TestGetClaim(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{
		user: &User{ID: "1", Username: "john", Claims: map[string]any{"tenant": "acme"}},
	}))
	app.GET("/claim", func(c *zen.Ctx) error {
		value, ok := GetClaim(c, "tenant")
		if !ok || value != "acme" {
			t.Fatalf("GetClaim = %v, %v; want acme, true", value, ok)
		}
		if _, ok := GetClaim(c, "missing"); ok {
			t.Fatal("GetClaim should report a missing claim")
		}
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/claim", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestGetUserInErrorHandler(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{user: &User{ID: "1"}}))
	var seen *User
	app.ErrorHandler = func(c *zen.Ctx, _ error) {
		seen = GetUser(c)
		_ = c.String(http.StatusInternalServerError, "handled")
	}
	app.GET("/boom", func(_ *zen.Ctx) error { return errUnauth })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))
	if seen == nil || seen.ID != "1" {
		t.Fatalf("ErrorHandler saw user %v, want ID 1", seen)
	}
}

func TestGetClaim_NoUser(t *testing.T) {
	app := zen.New(":0")
	app.GET("/no-auth", func(c *zen.Ctx) error {
		if _, ok := GetClaim(c, "tenant"); ok {
			t.Fatal("GetClaim should be empty without an authenticated user")
		}
		return c.String(200, "ok")
	})
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/no-auth", nil))
}

func TestRequireClaim_AllowsMatchingClaim(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{
		user: &User{ID: "1", Username: "john", Claims: map[string]any{"tenant": "acme"}},
	}))
	app.GET("/documents", RequireClaim("tenant", "acme"), func(c *zen.Ctx) error {
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/documents", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireClaim_DeniesMismatchedClaim(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{
		user: &User{ID: "1", Username: "john", Claims: map[string]any{"tenant": "other"}},
	}))
	app.GET("/documents", RequireClaim("tenant", "acme"), func(c *zen.Ctx) error {
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/documents", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestSkipPaths(t *testing.T) {
	skip := SkipPaths("/health", "/ready")
	for _, tt := range []struct {
		path string
		want bool
	}{
		{"/health", true}, {"/ready", true}, {"/users", false}, {"/health/check", false},
	} {
		if got := skip(httptest.NewRequest("GET", tt.path, nil)); got != tt.want {
			t.Errorf("SkipPaths(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestRequireClaim_CustomErrorHandler(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{
		user: &User{ID: "1", Claims: map[string]any{"tenant": "other"}},
	}))

	called := false
	app.GET("/admin",
		RequireClaim("tenant", "acme", func(c *zen.Ctx) error {
			called = true
			return c.String(http.StatusTeapot, "custom denial")
		}),
		func(c *zen.Ctx) error {
			t.Error("downstream handler ran after a failed claim check")
			return nil
		},
	)

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))

	if !called {
		t.Fatal("custom error handler was not called")
	}
	if w.Code != http.StatusTeapot || w.Body.String() != "custom denial" {
		t.Fatalf("response = %d %q, want 418 custom denial", w.Code, w.Body.String())
	}
}

func TestSkipPrefixes(t *testing.T) {
	skip := SkipPrefixes("/public", "/api/v1")
	for _, tt := range []struct {
		path string
		want bool
	}{
		{"/public", true}, {"/public/css/style.css", true}, {"/api/v1/users", true},
		{"/users", false}, {"/api/v2/users", false}, {"/", false},
	} {
		if got := skip(httptest.NewRequest("GET", tt.path, nil)); got != tt.want {
			t.Errorf("SkipPrefixes(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestSkipMethodsAndPaths(t *testing.T) {
	skip := SkipMethodsAndPaths("GET", "/health", "/ready")
	for _, tt := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/health", true}, {"GET", "/ready", true},
		{"POST", "/health", false}, {"GET", "/users", false},
	} {
		if got := skip(httptest.NewRequest(tt.method, tt.path, nil)); got != tt.want {
			t.Errorf("SkipMethodsAndPaths(%s %s) = %v, want %v", tt.method, tt.path, got, tt.want)
		}
	}
}

func TestEqualClaims(t *testing.T) {
	tests := []struct {
		name string
		a, b any
		want bool
	}{
		{"equal strings", "acme", "acme", true},
		{"string vs number", "123", 123, false},
		{"bool vs string", "true", true, false},
		{"int vs float64", 1, float64(1), true},
		{"int vs json.Number", 2, json.Number("2"), true},
		{"different numbers", 1, 2, false},
		{"nil vs nil", nil, nil, true},
		{"nil vs empty string", nil, "", false},
		{"equal nested values", map[string]any{"k": "v"}, map[string]any{"k": "v"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := equalClaims(tt.a, tt.b); got != tt.want {
				t.Fatalf("equalClaims(%#v, %#v) = %v, want %v", tt.a, tt.b, got, tt.want)
			}
		})
	}
}
