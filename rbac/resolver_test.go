package rbac

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
)

func TestResolverRequirePermission(t *testing.T) {
	var calls atomic.Int32
	resolver := NewResolver(ResolverConfig{
		Resolve: func(c *zen.Ctx, roles []string) ([]Role, error) {
			calls.Add(1)
			// tenant from metadata; only tenant-a has editor
			user := auth.GetUser(c)
			if user != nil && user.Claims["tenant"] == "a" {
				return []Role{{Name: "editor", Permissions: []string{"posts:write"}}}, nil
			}
			return []Role{}, nil
		},
	})

	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}, Claims: map[string]any{"tenant": "a"}})
	app.GET("/posts", resolver.RequirePermission("posts:write"), func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/posts", nil))
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d", calls.Load())
	}
}

func TestResolverDeniesUnknownTenantRole(t *testing.T) {
	resolver := NewResolver(ResolverConfig{
		Resolve: func(c *zen.Ctx, roles []string) ([]Role, error) {
			return []Role{{Name: "viewer", Permissions: []string{"posts:read"}}}, nil
		},
	})
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}, Claims: map[string]any{"tenant": "b"}})
	app.GET("/posts", resolver.RequirePermission("posts:write"), func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/posts", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d want 403", w.Code)
	}
}

func TestResolverDoesNotCacheAcrossRequests(t *testing.T) {
	var calls atomic.Int32
	resolver := NewResolver(ResolverConfig{
		Resolve: func(c *zen.Ctx, roles []string) ([]Role, error) {
			calls.Add(1)
			return []Role{{Name: "editor", Permissions: []string{"posts:write"}}}, nil
		},
	})

	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}, Claims: map[string]any{"tenant": "a"}})
	app.GET("/posts", resolver.RequirePermission("posts:write"), func(c *zen.Ctx) error { return c.String(200, "ok") })

	for i := 0; i < 2; i++ {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest("GET", "/posts", nil))
		if w.Code != 200 {
			t.Fatalf("status=%d", w.Code)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("calls=%d want 2 (Resolver must not cache; Resolve can cache internally)", calls.Load())
	}
}

func TestResolverResolveError(t *testing.T) {
	var gotErr atomic.Int32
	resolver := NewResolver(ResolverConfig{
		Resolve: func(c *zen.Ctx, roles []string) ([]Role, error) {
			return nil, http.ErrAbortHandler
		},
		OnError:     func(error) { gotErr.Add(1) },
		ErrorStatus: http.StatusServiceUnavailable,
	})
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/posts", resolver.RequirePermission("posts:write"), func(c *zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/posts", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status=%d want 503", w.Code)
	}
	if gotErr.Load() != 1 {
		t.Fatalf("onError calls=%d", gotErr.Load())
	}
}

func TestResolverNoUserForbidden(t *testing.T) {
	resolver := NewResolver(ResolverConfig{Resolve: func(c *zen.Ctx, roles []string) ([]Role, error) {
		return []Role{{Name: "editor", Permissions: []string{"posts:write"}}}, nil
	}})
	app := zen.New(":0")
	app.GET("/posts", resolver.RequirePermission("posts:write"), func(c *zen.Ctx) error { return c.String(200, "ok") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/posts", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status=%d want 403", w.Code)
	}
}

func TestResolverReportsErrorFromAuthorizerFor(t *testing.T) {
	resolveErr := errors.New("role store unavailable")
	var gotErr atomic.Int32
	resolver := NewResolver(ResolverConfig{
		Resolve: func(*zen.Ctx, []string) ([]Role, error) {
			return nil, resolveErr
		},
		OnError: func(err error) {
			if errors.Is(err, resolveErr) {
				gotErr.Add(1)
			}
		},
	})

	c := &zen.Ctx{Request: httptest.NewRequest("GET", "/", nil)}
	if _, err := resolver.AuthorizerFor(c, []string{"editor"}); !errors.Is(err, resolveErr) {
		t.Fatalf("AuthorizerFor() error = %v, want %v", err, resolveErr)
	}
	if gotErr.Load() != 1 {
		t.Fatalf("OnError calls = %d, want 1", gotErr.Load())
	}
}
