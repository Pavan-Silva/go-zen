// Package rbac provides role-based access control for zen applications. An
// Authorizer maps roles — with transitive inheritance — to exact
// resource:action permissions. Role definitions and checks (HasRole,
// HasPermission, and friends) are independent of the zen core: callers supply
// the roles directly. The RequireRole, RequireAnyRole, RequireAllRoles,
// RequirePermission, RequireAnyPermission, and RequireAllPermissions methods
// integrate with zen through auth.Middleware, which is the only reason this
// package imports zen and auth.
//
// Each Authorizer is independent: there is no package-global registry, and
// middleware captures the Authorizer it was created from. Configure and mutate
// an Authorizer at startup only; it must not be mutated after serving begins
// because permission checks read its snapshots without locking.
package rbac

import (
	jsonv1 "encoding/json"
	jsonv2 "encoding/json/v2"
	"fmt"
	"os"
	"slices"
)

// defaultConfigPath is the file WithFile loads when given an empty path.
const defaultConfigPath = "configs/rbac.json"

// config is the JSON shape of an RBAC definition file.
//
//	{
//	  "roles": [
//	    {"name": "viewer", "permissions": ["posts:read"]},
//	    {"name": "editor", "permissions": ["posts:write"], "inheritsFrom": ["viewer"]}
//	  ]
//	}
type config struct {
	Roles []Role `json:"roles"`
}

// Role describes a role for an Authorizer. A role owns permissions, and its
// effective permission set is the union of its own Permissions plus every role
// it inherits from (transitively). When using InheritsFrom, only list the
// additional permissions — inherited ones are included automatically.
//
// Permissions are exact resource:action strings ("orders:read"); wildcards
// are not supported.
type Role struct {
	Name         string   `json:"name"`
	Permissions  []string `json:"permissions"`
	InheritsFrom []string `json:"inheritsFrom"`
}

// Authorizer holds role definitions and their resolved permission sets.
// Configure it before serving requests; it must not be mutated afterward
// (AddRoles is startup-only and unsafe to call concurrently with checks).
// Middleware captures the same Authorizer, so later mutations would also
// change authorization for already-registered routes. Its zero value is an
// empty Authorizer that grants no permissions.
type Authorizer struct {
	defs  map[string]Role
	roles map[string]map[string]struct{}
}

// WithRoles creates an Authorizer from inline role definitions.
func WithRoles(roles ...Role) *Authorizer {
	return new(Authorizer).AddRoles(roles...)
}

// WithFile creates an Authorizer from a JSON config file. An empty path uses
// configs/rbac.json. It returns an error instead of panicking when the file
// cannot be read or parsed.
func WithFile(path string) (*Authorizer, error) {
	if path == "" {
		path = defaultConfigPath
	}

	cfg, err := loadConfig(path)
	if err != nil {
		return nil, err
	}
	return WithRoles(cfg.Roles...), nil
}

// MustFile is WithFile but panics on error. It is the fail-fast option for
// startup configuration.
func MustFile(path string) *Authorizer {
	authz, err := WithFile(path)
	if err != nil {
		panic(err)
	}
	return authz
}

// AddRoles adds role definitions to the Authorizer and returns it for
// chaining. Call it during startup only: the Authorizer must not be mutated
// after serving begins. Re-adding a role replaces its previous definition
// while other roles are preserved. Inheritance resolves against every role in
// the Authorizer, so a role may inherit from one added earlier or later.
func (a *Authorizer) AddRoles(roles ...Role) *Authorizer {
	if a.defs == nil {
		a.defs = make(map[string]Role, len(roles))
	}
	for _, c := range roles {
		c.Permissions = slices.Clone(c.Permissions)
		c.InheritsFrom = slices.Clone(c.InheritsFrom)
		a.defs[c.Name] = c
	}
	a.rebuild()
	return a
}

// rebuild recomputes effective permissions for every role. Registration is a
// startup-only operation, so snapshots are replaced without locking.
func (a *Authorizer) rebuild() {
	roles := make(map[string]map[string]struct{}, len(a.defs))
	visiting := make(map[string]bool, len(a.defs))
	for name := range a.defs {
		roles[name] = collectPermissions(name, a.defs, visiting)
	}
	a.roles = roles
}

// loadConfig reads and parses role definitions from path.
func loadConfig(path string) (*config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("rbac: read config %s: %w", path, err)
	}

	var cfg config
	if err := jsonv2.Unmarshal(data, &cfg, jsonv1.DefaultOptionsV1()); err != nil {
		return nil, fmt.Errorf("rbac: parse config %s: %w", path, err)
	}
	return &cfg, nil
}

// HasPermission reports whether an actor holding the given roles is granted
// the permission by this Authorizer. Permissions are exact, case-sensitive
// matches — wildcards are not supported. Unregistered roles grant nothing.
func (a *Authorizer) HasPermission(roles []string, permission string) bool {
	if a == nil || a.roles == nil || len(roles) == 0 || permission == "" {
		return false
	}

	for _, role := range roles {
		if perms, ok := a.roles[role]; ok {
			if _, ok := perms[permission]; ok {
				return true
			}
		}
	}
	return false
}

// HasAnyPermission reports whether an actor holding the given roles is granted
// at least one of the supplied permissions.
func (a *Authorizer) HasAnyPermission(roles []string, permissions ...string) bool {
	return slices.ContainsFunc(permissions, func(p string) bool { return a.HasPermission(roles, p) })
}

// HasAllPermissions reports whether an actor holding the given roles is
// granted every supplied permission. An empty list cannot be satisfied.
func (a *Authorizer) HasAllPermissions(roles []string, permissions ...string) bool {
	if len(permissions) == 0 || len(roles) == 0 {
		return false
	}
	for _, permission := range permissions {
		if !a.HasPermission(roles, permission) {
			return false
		}
	}
	return true
}

// HasRole reports whether the roles slice holds exactly the named role.
// Role names match exactly (case-sensitive); no prefix normalization is
// applied. It does not need an Authorizer.
func HasRole(roles []string, role string) bool {
	return role != "" && slices.Contains(roles, role)
}

// HasAnyRole reports whether the roles slice holds at least one of the
// supplied candidates.
func HasAnyRole(roles []string, candidates ...string) bool {
	return slices.ContainsFunc(candidates, func(c string) bool { return HasRole(roles, c) })
}

// HasAllRoles reports whether the roles slice holds every supplied role.
// An empty required list cannot be satisfied.
func HasAllRoles(roles []string, required ...string) bool {
	if len(required) == 0 || len(roles) == 0 {
		return false
	}
	for _, role := range required {
		if !HasRole(roles, role) {
			return false
		}
	}
	return true
}

// collectPermissions returns the permission set reachable from a role name,
// guarding against inheritance cycles.
func collectPermissions(name string, defs map[string]Role, visiting map[string]bool) map[string]struct{} {
	perms := make(map[string]struct{})
	if name == "" || visiting[name] {
		return perms
	}

	role, ok := defs[name]
	if !ok {
		return perms
	}

	visiting[name] = true
	for _, p := range role.Permissions {
		perms[p] = struct{}{}
	}
	for _, parent := range role.InheritsFrom {
		for p := range collectPermissions(parent, defs, visiting) {
			perms[p] = struct{}{}
		}
	}
	visiting[name] = false
	return perms
}
