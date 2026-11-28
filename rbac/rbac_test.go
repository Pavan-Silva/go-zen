package rbac

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWithRoles_Inheritance(t *testing.T) {
	authz := WithRoles(
		Role{Name: "viewer", Permissions: []string{"posts:read"}},
		Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}},
		Role{Name: "admin", Permissions: []string{"users:delete"}},
	)

	editor := []string{"editor"}
	if !authz.HasPermission(editor, "posts:write") {
		t.Error("editor should have its own permission")
	}
	if !authz.HasPermission(editor, "posts:read") {
		t.Error("editor should inherit viewer's permission")
	}
	if authz.HasPermission(editor, "users:delete") {
		t.Error("editor should not have admin's permission")
	}
}

func TestWithRoles_TransitiveInheritance(t *testing.T) {
	authz := WithRoles(
		Role{Name: "a", Permissions: []string{"x"}},
		Role{Name: "b", InheritsFrom: []string{"a"}},
		Role{Name: "c", InheritsFrom: []string{"b"}},
	)

	if !authz.HasPermission([]string{"c"}, "x") {
		t.Error("grandchild role should inherit grandparent's permission")
	}
}

func TestWithRoles_CyclicInheritance(t *testing.T) {
	authz := WithRoles(
		Role{Name: "a", InheritsFrom: []string{"b"}},
		Role{Name: "b", InheritsFrom: []string{"a"}},
	)

	if authz.HasPermission([]string{"a", "b"}, "anything") {
		t.Error("cyclic inheritance must not grant permissions")
	}
}

func TestWithRoles_Chaining(t *testing.T) {
	authz := WithRoles(Role{Name: "viewer", Permissions: []string{"posts:read"}})
	authz.AddRoles(Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}})

	if !authz.HasPermission([]string{"editor"}, "posts:read") {
		t.Error("chained role should inherit from the earlier role")
	}
	if !authz.HasPermission([]string{"editor"}, "posts:write") {
		t.Error("chained role should keep its own permission")
	}
}

func TestWithRoles_ReplacesSameRole(t *testing.T) {
	authz := WithRoles(Role{Name: "viewer", Permissions: []string{"posts:read"}})
	authz.AddRoles(Role{Name: "viewer", Permissions: []string{"posts:list"}})

	if authz.HasPermission([]string{"viewer"}, "posts:read") {
		t.Error("old definition should be replaced")
	}
	if !authz.HasPermission([]string{"viewer"}, "posts:list") {
		t.Error("new definition should be active")
	}
}

func TestAddRoles_ClonesCallerSlices(t *testing.T) {
	permissions := []string{"posts:read"}
	parents := []string{"viewer"}
	authz := WithRoles(Role{
		Name:         "editor",
		Permissions:  permissions,
		InheritsFrom: parents,
	})

	permissions[0] = "posts:write"
	parents[0] = "ghost"
	authz.AddRoles(Role{Name: "viewer", Permissions: []string{"posts:read"}})

	if !authz.HasPermission([]string{"editor"}, "posts:read") {
		t.Error("caller mutation of Permissions or InheritsFrom changed the registered role")
	}
	if authz.HasPermission([]string{"editor"}, "posts:write") {
		t.Error("caller mutation of Permissions introduced an unregistered permission")
	}
}

func TestHasPermission_EdgeCases(t *testing.T) {
	authz := WithRoles(Role{Name: "viewer", Permissions: []string{"posts:read"}})

	if authz.HasPermission(nil, "posts:read") {
		t.Error("nil roles must not grant")
	}
	if authz.HasPermission([]string{"viewer"}, "") {
		t.Error("empty permission must not match")
	}
	if authz.HasPermission([]string{"ghost"}, "posts:read") {
		t.Error("unregistered role must grant nothing")
	}
	if !authz.HasPermission([]string{"viewer"}, "posts:read") {
		t.Error("registered permission should match exactly")
	}
	if authz.HasPermission([]string{"viewer"}, "posts:READ") {
		t.Error("permissions must be case-sensitive")
	}

	var empty *Authorizer
	if empty.HasPermission([]string{"viewer"}, "posts:read") {
		t.Error("nil Authorizer must not grant")
	}
}

func TestHasRole_Helpers(t *testing.T) {
	roles := []string{"admin", "editor"}

	if !HasRole(roles, "admin") || !HasRole(roles, "editor") {
		t.Error("HasRole should match held roles exactly")
	}
	if HasRole(roles, "ADMIN") || HasRole(roles, "") || HasRole(nil, "admin") {
		t.Error("HasRole must be exact and reject empty or nil input")
	}

	if !HasAnyRole(roles, "guest", "admin") {
		t.Error("HasAnyRole should match one of the candidates")
	}
	if HasAnyRole(roles, "guest", "writer") || HasAnyRole(roles) {
		t.Error("HasAnyRole should fail with no matches or no candidates")
	}

	if !HasAllRoles(roles, "admin", "editor") {
		t.Error("HasAllRoles should match when every role is held")
	}
	if HasAllRoles(roles, "admin", "owner") || HasAllRoles(roles) || HasAllRoles(nil) {
		t.Error("HasAllRoles should fail when a role is missing or the list is empty")
	}
}

func TestHasAnyAllPermissions(t *testing.T) {
	authz := WithRoles(Role{Name: "viewer", Permissions: []string{"posts:read"}})
	roles := []string{"viewer"}

	if !authz.HasAnyPermission(roles, "posts:read", "posts:write") {
		t.Error("HasAnyPermission should match a granted permission")
	}
	if authz.HasAnyPermission(roles, "posts:write", "users:delete") || authz.HasAnyPermission(roles) {
		t.Error("HasAnyPermission should fail with no granted permissions or no candidates")
	}

	if !authz.HasAllPermissions(roles, "posts:read") {
		t.Error("HasAllPermissions should match a granted permission")
	}
	if authz.HasAllPermissions(roles, "posts:read", "posts:write") || authz.HasAllPermissions(roles) {
		t.Error("HasAllPermissions should fail when any permission is missing or the list is empty")
	}
}

func TestWithFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, path, `{
		"roles": [
			{"name": "viewer", "permissions": ["posts:read"]},
			{"name": "editor", "permissions": ["posts:write"], "inheritsFrom": ["viewer"]}
		]
	}`)

	authz, err := WithFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !authz.HasPermission([]string{"editor"}, "posts:write") {
		t.Error("file role should own its permission")
	}
	if !authz.HasPermission([]string{"editor"}, "posts:read") {
		t.Error("file role should inherit through the config")
	}
}

func TestWithFile_WithInlineRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, path, `{"roles": [{"name": "viewer", "permissions": ["posts:read"]}]}`)

	authz, err := WithFile(path)
	if err != nil {
		t.Fatal(err)
	}
	authz.AddRoles(Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}})

	if !authz.HasPermission([]string{"editor"}, "posts:write") {
		t.Error("inline role should own its permission")
	}
	if !authz.HasPermission([]string{"editor"}, "posts:read") {
		t.Error("inline role should inherit the file role's permission")
	}
}

func TestWithFile_MissingReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "does-not-exist.json")
	_, err := WithFile(path)
	if err == nil {
		t.Fatal("expected an error for a missing config file")
	}
	if !strings.Contains(err.Error(), "does-not-exist.json") {
		t.Fatalf("error should name the missing file, got: %v", err)
	}
}

func TestWithFile_InvalidReturnsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rbac.json")
	writeTestFile(t, path, `{"roles": [{"name": "viewer",`)

	if _, err := WithFile(path); err == nil {
		t.Fatal("expected an error for an invalid config file")
	}
}

func TestWithFile_EmptyPathUsesDefault(t *testing.T) {
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "configs"), 0o755); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "configs", "rbac.json"), `{
		"roles": [{"name": "viewer", "permissions": ["posts:read"]}]
	}`)
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(oldWD) })

	authz, err := WithFile("")
	if err != nil {
		t.Fatal(err)
	}
	if !authz.HasPermission([]string{"viewer"}, "posts:read") {
		t.Fatal("WithFile(\"\") should register roles from the default config file")
	}
}

func TestMustFile_Panics(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("expected panic for missing config file")
		}
	}()
	MustFile(filepath.Join(t.TempDir(), "does-not-exist.json"))
}
