package rbac

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
)

type testAuthenticator struct {
	user *auth.User
}

func (a *testAuthenticator) Authenticate(_ *http.Request) (*auth.User, error) {
	return a.user, nil
}

func seedRoles() *Authorizer {
	return WithRoles(
		Role{Name: "viewer", Permissions: []string{"docs:read"}},
		Role{Name: "editor", Permissions: []string{"docs:write"}, InheritsFrom: []string{"viewer"}},
		Role{Name: "admin", Permissions: []string{"admin:system"}},
	)
}

func engineWithUser(user *auth.User) *zen.Engine {
	app := zen.New(":0")
	app.Use(auth.Middleware(&testAuthenticator{user: user}))
	return app
}

func TestRequireRole(t *testing.T) {
	authz := WithRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin"}})
	app.Use(authz.RequireRole("admin"))

	var captured bool
	app.GET("/admin", func(c zen.Ctx) error {
		captured = true
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusOK || !captured {
		t.Fatalf("status = %d, captured = %v, want 200 true", w.Code, captured)
	}
}

func TestRequireRole_Failure(t *testing.T) {
	authz := WithRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"user"}})
	app.Use(authz.RequireRole("admin"))
	app.GET("/admin", func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequirePermission_Allowed(t *testing.T) {
	authz := seedRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/docs", authz.RequirePermission("docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
}

func TestRequirePermission_Denied(t *testing.T) {
	authz := seedRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/admin", authz.RequirePermission("admin:system"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body: %s", w.Code, w.Body.String())
	}
}

func TestRequirePermission_FromFile(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{"roles": [{"name": "admin", "permissions": ["users:delete"]}]}`)
	authz, err := WithFile(cfg)
	if err != nil {
		t.Fatal(err)
	}

	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin"}})
	app.GET("/admin", authz.RequirePermission("users:delete"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
}

func TestRequireRole_RejectsEmptyRole(t *testing.T) {
	authz := WithRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{""}})
	app.GET("/admin", authz.RequireRole(""), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequireAnyRole(t *testing.T) {
	authz := WithRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/docs", authz.RequireAnyRole("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllRoles(t *testing.T) {
	authz := WithRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin", "editor"}})
	app.GET("/docs", authz.RequireAllRoles("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAnyPermission(t *testing.T) {
	authz := seedRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/docs", authz.RequireAnyPermission("admin:system", "docs:read"),
		func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllPermissions(t *testing.T) {
	authz := seedRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/docs", authz.RequireAllPermissions("docs:read", "docs:write"),
		func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireRole_DenialUsesJSONError(t *testing.T) {
	authz := WithRoles()
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/admin", authz.RequireRole("admin"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want application/json", ct)
	}
	if !strings.Contains(w.Body.String(), `"message"`) {
		t.Fatalf("body = %q, want structured error", w.Body.String())
	}
}

func TestRequirePermission_NoUser(t *testing.T) {
	authz := WithRoles(Role{Name: "viewer", Permissions: []string{"docs:read"}})
	app := zen.New(":0")
	app.GET("/noauth", authz.RequirePermission("docs:read"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/noauth", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body: %s", w.Code, w.Body.String())
	}
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
