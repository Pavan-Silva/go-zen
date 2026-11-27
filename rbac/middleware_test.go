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

// resetRegistry isolates a test from the package-global role registry.
func resetRegistry(t *testing.T) {
	t.Helper()
	defs, perms := roleDefs.Load(), rolePerms.Load()
	wasRegistered := registered.Load()
	roleDefs.Store(nil)
	rolePerms.Store(nil)
	registered.Store(false)
	t.Cleanup(func() {
		roleDefs.Store(defs)
		rolePerms.Store(perms)
		registered.Store(wasRegistered)
	})
}

// seedRoles installs the shared role graph used by the permission middleware
// tests: viewer owns docs:read, editor owns docs:write and inherits viewer,
// admin owns admin:system.
func seedRoles(t *testing.T) {
	resetRegistry(t)
	Must(WithRoles(
		Role{Name: "viewer", Permissions: []string{"docs:read"}},
		Role{Name: "editor", Permissions: []string{"docs:write"}, InheritsFrom: []string{"viewer"}},
		Role{Name: "admin", Permissions: []string{"admin:system"}},
	))
}

func engineWithUser(user *auth.User) *zen.Engine {
	app := zen.New(":0")
	app.Use(auth.Middleware(&testAuthenticator{user: user}))
	return app
}

func TestRequireRole(t *testing.T) {
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin"}})
	app.Use(RequireRole("admin", nil))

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
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"user"}})
	app.Use(RequireRole("admin", nil))
	app.GET("/admin", func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequireAnyRole(t *testing.T) {
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/docs", RequireAnyRole("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllRoles(t *testing.T) {
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin", "editor"}})
	app.GET("/docs", RequireAllRoles("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllRoles_Denied(t *testing.T) {
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin"}})
	app.GET("/docs", RequireAllRoles("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequireAnyPermission(t *testing.T) {
	seedRoles(t)
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/docs", RequireAnyPermission("admin:system", "docs:read"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllPermissions(t *testing.T) {
	seedRoles(t)
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/docs", RequireAllPermissions("docs:read", "docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllPermissions_Denied(t *testing.T) {
	seedRoles(t)
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/docs", RequireAllPermissions("docs:read", "docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequirePermission_Allowed(t *testing.T) {
	seedRoles(t)
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	app.GET("/docs", RequirePermission("docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
}

func TestRequirePermission_Denied(t *testing.T) {
	seedRoles(t)
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/admin", RequirePermission("admin:system"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body: %s", w.Code, w.Body.String())
	}
}

func TestRequireRole_DenialUsesJSONError(t *testing.T) {
	app := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	app.GET("/admin", RequireRole("admin"), func(c zen.Ctx) error { return c.String(200, "ok") })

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
	app := zen.New(":0")
	app.GET("/noauth", RequirePermission("read:anything"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/noauth", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body: %s", w.Code, w.Body.String())
	}
}

func TestMust_DefaultConfigPath(t *testing.T) {
	resetRegistry(t)
	if DefaultConfigPath != "configs/rbac.json" {
		t.Fatalf("DefaultConfigPath = %q, want configs/rbac.json", DefaultConfigPath)
	}

	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "configs", "rbac.json"), `{
		"roles": [
			{"name": "viewer", "permissions": ["posts:read"]},
			{"name": "editor", "permissions": ["posts:write"], "inheritsFrom": ["viewer"]}
		]
	}`)

	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	Must()

	if !HasPermission([]string{"editor"}, "posts:read") {
		t.Fatal("editor should inherit viewer's permission from the default config")
	}
	if !HasPermission([]string{"editor"}, "posts:write") {
		t.Fatal("editor should have its own permission from the default config")
	}
}

func TestMust_CustomFile(t *testing.T) {
	resetRegistry(t)
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{"roles": [{"name": "admin", "permissions": ["users:delete"]}]}`)

	Must(WithFile(cfg))
	if !HasPermission([]string{"admin"}, "users:delete") {
		t.Fatal("admin role not registered from custom config")
	}
}

func TestMust_MissingConfigPanics(t *testing.T) {
	resetRegistry(t)
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for missing config file")
		}
	}()
	Must(WithFile(filepath.Join(t.TempDir(), "does-not-exist.json")))
}

func TestMust_InvalidConfigPanics(t *testing.T) {
	resetRegistry(t)
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{"roles": [{"name": "viewer",`)

	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for invalid config file")
		}
	}()
	Must(WithFile(cfg))
}

func TestMust_InlineRoles(t *testing.T) {
	resetRegistry(t)
	Must(
		WithRoles(Role{Name: "admin", Permissions: []string{"users:delete"}}),
		WithRoles(Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}}),
		WithRoles(Role{Name: "viewer", Permissions: []string{"posts:read"}}),
	)

	if !HasPermission([]string{"admin"}, "users:delete") {
		t.Fatal("admin role not registered from inline definitions")
	}
	if !HasPermission([]string{"editor"}, "posts:write") {
		t.Fatal("editor should have its own permission")
	}
	if !HasPermission([]string{"editor"}, "posts:read") {
		t.Fatal("editor should inherit viewer's permission")
	}
	if HasPermission([]string{"viewer"}, "users:delete") {
		t.Fatal("viewer should not inherit unrelated permissions")
	}
}

func TestMust_MixedFileAndRoles(t *testing.T) {
	resetRegistry(t)
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{"roles": [{"name": "viewer", "permissions": ["posts:read"]}]}`)

	Must(WithFile(cfg), WithRoles(Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}}))
	if !HasPermission([]string{"editor"}, "posts:write") {
		t.Fatal("editor should own its inline permission")
	}
	if !HasPermission([]string{"editor"}, "posts:read") {
		t.Fatal("editor should inherit viewer's permission from the config file")
	}
}

func TestApply_MultipleWithRolesAccumulate(t *testing.T) {
	resetRegistry(t)
	if err := Apply(
		WithRoles(Role{Name: "alpha", Permissions: []string{"alpha:read"}}),
		WithRoles(Role{Name: "beta", Permissions: []string{"beta:write"}}),
	); err != nil {
		t.Fatal(err)
	}
	if !HasPermission([]string{"alpha"}, "alpha:read") {
		t.Fatal("first WithRoles was overwritten")
	}
	if !HasPermission([]string{"beta"}, "beta:write") {
		t.Fatal("second WithRoles was not registered")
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
