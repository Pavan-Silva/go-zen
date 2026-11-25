package rbac

import (
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
)

// Must registers role definitions like Apply but panics on error. It is the
// fail-fast option for startup configuration:
//
//	rbac.Must()                                // loads configs/rbac.json
//	rbac.Must(rbac.WithFile("rbac.json"))      // any JSON config file
//	rbac.Must(rbac.WithRoles(rbac.Role{...}))  // programmatic definitions
func Must(opts ...Option) {
	if err := Apply(opts...); err != nil {
		panic(err)
	}
}

// authorize returns middleware that denies the request with 403 via onError
// when no authenticated *auth.User is present or check reports unauthorized.
func authorize(check func(zen.Ctx) bool, onError ...func(zen.Ctx) error) zen.HandlerFunc {
	errFunc := func(c zen.Ctx) error {
		return c.Error(http.StatusForbidden, http.StatusText(http.StatusForbidden))
	}
	if len(onError) > 0 && onError[0] != nil {
		errFunc = onError[0]
	}

	return func(c zen.Ctx) error {
		if auth.GetUser(c) == nil || !check(c) {
			return errFunc(c)
		}
		return c.Next()
	}
}

// RequireRole creates middleware that requires the user to hold the named
// role. It must be used after auth.Middleware. Optionally pass a custom error
// handler.
func RequireRole(role string, onError ...func(zen.Ctx) error) zen.HandlerFunc {
	return authorize(func(c zen.Ctx) bool { return HasRole(auth.GetUser(c).Roles, role) }, onError...)
}

// RequireAnyRole creates middleware that requires at least one of the supplied
// roles. It must be used after auth.Middleware.
func RequireAnyRole(roles ...string) zen.HandlerFunc {
	return authorize(func(c zen.Ctx) bool { return HasAnyRole(auth.GetUser(c).Roles, roles...) })
}

// RequireAllRoles creates middleware that requires every supplied role.
// It must be used after auth.Middleware.
func RequireAllRoles(roles ...string) zen.HandlerFunc {
	return authorize(func(c zen.Ctx) bool { return HasAllRoles(auth.GetUser(c).Roles, roles...) })
}

// RequirePermission creates middleware that requires the user to be granted
// the permission through one of their registered roles (see Apply/Must). It
// must be used after auth.Middleware. Optionally pass a custom error handler.
func RequirePermission(permission string, onError ...func(zen.Ctx) error) zen.HandlerFunc {
	return authorize(func(c zen.Ctx) bool { return HasPermission(auth.GetUser(c).Roles, permission) }, onError...)
}

// RequireAnyPermission creates middleware that requires at least one of the
// supplied permissions. It must be used after auth.Middleware.
func RequireAnyPermission(permissions ...string) zen.HandlerFunc {
	return authorize(func(c zen.Ctx) bool { return HasAnyPermission(auth.GetUser(c).Roles, permissions...) })
}

// RequireAllPermissions creates middleware that requires every supplied
// permission. It must be used after auth.Middleware.
func RequireAllPermissions(permissions ...string) zen.HandlerFunc {
	return authorize(func(c zen.Ctx) bool { return HasAllPermissions(auth.GetUser(c).Roles, permissions...) })
}
