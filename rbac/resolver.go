package rbac

import (
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
)

// RoleResolver loads role definitions for the given role names.
//
// The returned roles must include every role definition needed to evaluate the
// requested names, including inherited parent roles. Returning unknown names is
// harmless; missing definitions grant no permissions.
//
// The resolver runs per permission check and receives the current request
// context. Implement caching inside the resolver when role data comes from
// external storage; include every scope that affects the result (for example
// tenant and role names) in any cache key.
type RoleResolver func(c *zen.Ctx, roles []string) ([]Role, error)

// ResolverConfig configures a dynamic role resolver.
type ResolverConfig struct {
	// Resolve loads role definitions for the request. Required.
	Resolve RoleResolver

	// OnError is called when role resolution fails.
	OnError func(error)

	// ErrorStatus is returned when role resolution fails.
	// Default: 500 Internal Server Error.
	ErrorStatus int
}

// Resolver resolves roles dynamically per request. It is intended for systems
// where roles are tenant-specific or stored outside static config files.
type Resolver struct {
	resolve     RoleResolver
	onError     func(error)
	errorStatus int
}

// NewResolver creates a dynamic role resolver.
func NewResolver(cfg ResolverConfig) *Resolver {
	if cfg.Resolve == nil {
		panic("rbac: Resolver requires Resolve")
	}

	status := cfg.ErrorStatus
	if status == 0 {
		status = http.StatusInternalServerError
	}

	return &Resolver{
		resolve:     cfg.Resolve,
		onError:     cfg.OnError,
		errorStatus: status,
	}
}

// AuthorizerFor resolves and returns an Authorizer for the request's roles.
// Resolution runs for every call; cache inside Resolve if needed.
func (r *Resolver) AuthorizerFor(c *zen.Ctx, roles []string) (*Authorizer, error) {
	if r == nil || r.resolve == nil {
		return WithRoles(), nil
	}
	authz, err := r.resolveAuthorizer(c, roles)
	if err != nil {
		r.reportErr(err)
		return nil, err
	}
	return authz, nil
}

func (r *Resolver) resolveAuthorizer(c *zen.Ctx, roles []string) (*Authorizer, error) {
	defs, err := r.resolve(c, roles)
	if err != nil {
		return nil, err
	}
	return WithRoles(defs...), nil
}

func (r *Resolver) reportErr(err error) {
	if err == nil || r == nil || r.onError == nil {
		return
	}
	r.onError(err)
}

func (r *Resolver) resolveUserAuthorizer(c *zen.Ctx) (*auth.User, *Authorizer, error) {
	user := auth.GetUser(c)
	if user == nil {
		return nil, nil, nil
	}
	authz, err := r.AuthorizerFor(c, user.Roles)
	if err != nil {
		return user, nil, err
	}
	return user, authz, nil
}

func (r *Resolver) authorize(check func(*Authorizer, *auth.User) bool) zen.HandlerFunc {
	return func(c *zen.Ctx) error {
		user, authz, err := r.resolveUserAuthorizer(c)
		if err != nil {
			return zen.NewHTTPError(r.errorStatus, http.StatusText(r.errorStatus))
		}
		if user == nil || authz == nil || !check(authz, user) {
			return zen.NewHTTPError(http.StatusForbidden, http.StatusText(http.StatusForbidden))
		}
		return c.Next()
	}
}

// RequirePermission requires a permission granted by a resolved role.
func (r *Resolver) RequirePermission(permission string) zen.HandlerFunc {
	return r.authorize(func(authz *Authorizer, user *auth.User) bool {
		return authz.HasPermission(user.Roles, permission)
	})
}

// RequireAnyPermission requires at least one of the supplied permissions.
func (r *Resolver) RequireAnyPermission(permissions ...string) zen.HandlerFunc {
	return r.authorize(func(authz *Authorizer, user *auth.User) bool {
		return authz.HasAnyPermission(user.Roles, permissions...)
	})
}

// RequireAllPermissions requires every supplied permission.
func (r *Resolver) RequireAllPermissions(permissions ...string) zen.HandlerFunc {
	return r.authorize(func(authz *Authorizer, user *auth.User) bool {
		return authz.HasAllPermissions(user.Roles, permissions...)
	})
}
