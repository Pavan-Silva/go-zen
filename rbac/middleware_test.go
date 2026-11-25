package rbac

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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

// seedRoles installs the shared role graph used by the permission middleware
// tests: viewer owns docs:read, editor owns docs:write and inherits viewer,
// admin owns admin:system.
func seedRoles() {
	Must(WithRoles(
		Role{Name: "viewer", Permissions: []string{"docs:read"}},
		Role{Name: "editor", Permissions: []string{"docs:write"}, InheritsFrom: []string{"viewer"}},
		Role{Name: "admin", Permissions: []string{"admin:system"}},
	))
}

func engineWithUser(user *auth.User) *zen.Engine {
	r := zen.New(":0")
	r.Use(auth.Middleware(&testAuthenticator{user: user}))
	return r
}

func TestRequireRole(t *testing.T) {
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin"}})
	r.Use(RequireRole("admin", nil))

	var captured bool
	r.GET("/admin", func(c zen.Ctx) error {
		captured = true
		return c.String(200, "ok")
	})

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusOK || !captured {
		t.Fatalf("status = %d, captured = %v, want 200 true", w.Code, captured)
	}
}

func TestRequireRole_Failure(t *testing.T) {
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"user"}})
	r.Use(RequireRole("admin", nil))
	r.GET("/admin", func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequireAnyRole(t *testing.T) {
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	r.GET("/docs", RequireAnyRole("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllRoles(t *testing.T) {
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin", "editor"}})
	r.GET("/docs", RequireAllRoles("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllRoles_Denied(t *testing.T) {
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"admin"}})
	r.GET("/docs", RequireAllRoles("admin", "editor"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequireAnyPermission(t *testing.T) {
	seedRoles()
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	r.GET("/docs", RequireAnyPermission("admin:system", "docs:read"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllPermissions(t *testing.T) {
	seedRoles()
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	r.GET("/docs", RequireAllPermissions("docs:read", "docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
}

func TestRequireAllPermissions_Denied(t *testing.T) {
	seedRoles()
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	r.GET("/docs", RequireAllPermissions("docs:read", "docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", w.Code)
	}
}

func TestRequirePermission_Allowed(t *testing.T) {
	seedRoles()
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"editor"}})
	r.GET("/docs", RequirePermission("docs:write"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/docs", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
}

func TestRequirePermission_Denied(t *testing.T) {
	seedRoles()
	r := engineWithUser(&auth.User{ID: "1", Roles: []string{"viewer"}})
	r.GET("/admin", RequirePermission("admin:system"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/admin", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body: %s", w.Code, w.Body.String())
	}
}

func TestRequirePermission_NoUser(t *testing.T) {
	r := zen.New(":0")
	r.GET("/noauth", RequirePermission("read:anything"), func(c zen.Ctx) error { return c.String(200, "ok") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest("GET", "/noauth", nil))
	if w.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403; body: %s", w.Code, w.Body.String())
	}
}

func TestMust_DefaultConfigPath(t *testing.T) {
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
	cfg := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, cfg, `{"roles": [{"name": "admin", "permissions": ["users:delete"]}]}`)

	Must(WithFile(cfg))
	if !HasPermission([]string{"admin"}, "users:delete") {
		t.Fatal("admin role not registered from custom config")
	}
}

func TestMust_MissingConfigPanics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for missing config file")
		}
	}()
	Must(WithFile(filepath.Join(t.TempDir(), "does-not-exist.json")))
}

func TestMust_InvalidConfigPanics(t *testing.T) {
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

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
