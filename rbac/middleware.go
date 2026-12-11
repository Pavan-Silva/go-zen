package rbac

import (
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
)

func authorize(check func(*auth.User) bool) zen.HandlerFunc {
	return func(c zen.Ctx) error {
		user := auth.GetUser(c)
		if user == nil || !check(user) {
			return zen.NewHTTPError(http.StatusForbidden, http.StatusText(http.StatusForbidden))
		}
		return c.Next()
	}
}

// RequireRole requires the user to hold the named role.
// It does not need role definitions and must be used after auth.Middleware.
func RequireRole(role string) zen.HandlerFunc {
	return authorize(func(user *auth.User) bool { return HasRole(user.Roles, role) })
}

// RequireAnyRole requires at least one of the supplied roles.
// It must be used after auth.Middleware.
func RequireAnyRole(roles ...string) zen.HandlerFunc {
	return authorize(func(user *auth.User) bool { return HasAnyRole(user.Roles, roles...) })
}

// RequireAllRoles requires every supplied role.
// It must be used after auth.Middleware.
func RequireAllRoles(roles ...string) zen.HandlerFunc {
	return authorize(func(user *auth.User) bool { return HasAllRoles(user.Roles, roles...) })
}

func (a *Authorizer) authorize(check func(*auth.User) bool) zen.HandlerFunc {
	return func(c zen.Ctx) error {
		user := auth.GetUser(c)
		if user == nil || !check(user) {
			return zen.NewHTTPError(http.StatusForbidden, http.StatusText(http.StatusForbidden))
		}
		return c.Next()
	}
}

// RequirePermission requires the user to be granted the permission through one
// of their roles in this Authorizer. It must be used after auth.Middleware.
func (a *Authorizer) RequirePermission(permission string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return a.HasPermission(user.Roles, permission) })
}

// RequireAnyPermission requires at least one of the supplied permissions.
func (a *Authorizer) RequireAnyPermission(permissions ...string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return a.HasAnyPermission(user.Roles, permissions...) })
}

// RequireAllPermissions requires every supplied permission.
func (a *Authorizer) RequireAllPermissions(permissions ...string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return a.HasAllPermissions(user.Roles, permissions...) })
}
