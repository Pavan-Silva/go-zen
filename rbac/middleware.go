package rbac

import (
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
)

// authorize returns middleware that denies the request with 403 when no
// authenticated *auth.User is present or check reports unauthorized.
// The middleware captures its Authorizer, so request handling needs no global
// registry or context store beyond what auth.Middleware already uses.
func (a *Authorizer) authorize(check func(*auth.User) bool) zen.HandlerFunc {
	return func(c zen.Ctx) error {
		user := auth.GetUser(c)
		if user == nil || !check(user) {
			return &zen.HTTPError{
				Status:  http.StatusForbidden,
				Message: http.StatusText(http.StatusForbidden),
			}
		}
		return c.Next()
	}
}

// RequireRole creates middleware that requires the user to hold the named
// role. Denials return 403. It must be used after auth.Middleware.
func (a *Authorizer) RequireRole(role string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return HasRole(user.Roles, role) })
}

// RequireAnyRole creates middleware that requires at least one of the supplied
// roles. It must be used after auth.Middleware.
func (a *Authorizer) RequireAnyRole(roles ...string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return HasAnyRole(user.Roles, roles...) })
}

// RequireAllRoles creates middleware that requires every supplied role.
// It must be used after auth.Middleware.
func (a *Authorizer) RequireAllRoles(roles ...string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return HasAllRoles(user.Roles, roles...) })
}

// RequirePermission creates middleware that requires the user to be granted
// the permission through one of their roles in this Authorizer. Denials return
// 403. It must be used after auth.Middleware.
func (a *Authorizer) RequirePermission(permission string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return a.HasPermission(user.Roles, permission) })
}

// RequireAnyPermission creates middleware that requires at least one of the
// supplied permissions from this Authorizer. It must be used after
// auth.Middleware.
func (a *Authorizer) RequireAnyPermission(permissions ...string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return a.HasAnyPermission(user.Roles, permissions...) })
}

// RequireAllPermissions creates middleware that requires every supplied
// permission from this Authorizer. It must be used after auth.Middleware.
func (a *Authorizer) RequireAllPermissions(permissions ...string) zen.HandlerFunc {
	return a.authorize(func(user *auth.User) bool { return a.HasAllPermissions(user.Roles, permissions...) })
}
