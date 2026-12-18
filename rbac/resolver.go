package rbac

import (
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/auth"
	"golang.org/x/sync/singleflight"
)

// RoleResolver loads role definitions for the given role names.
// It is called when a request needs roles that are not cached.
//
// The returned roles must include every role definition needed to evaluate the
// requested names, including inherited parent roles. Returning unknown names is
// harmless; missing definitions grant no permissions.
type RoleResolver func(c *zen.Ctx, roles []string) ([]Role, error)

// ResolverConfig configures a dynamic role resolver.
type ResolverConfig struct {
	// Resolve loads role definitions for the request. Required.
	Resolve RoleResolver

	// CacheTTL caches resolved authorizers. Zero disables caching.
	CacheTTL time.Duration

	// CacheKey returns the cache key for a request/role set.
	// When CacheTTL > 0 and CacheKey is nil, the key defaults to the sorted,
	// comma-joined role names. For tenant-specific roles, provide a key that
	// includes tenant scope (for example tenantID + "|" + rolesKey).
	// Returning an empty key disables caching for that request.
	CacheKey func(*zen.Ctx, []string) string

	// MaxEntries limits cached authorizers. Zero means no limit.
	MaxEntries int

	// OnError is called when role resolution fails.
	OnError func(error)

	// ErrorStatus is returned when role resolution fails.
	// Default: 500 Internal Server Error.
	ErrorStatus int
}

// Resolver resolves roles dynamically per request, with optional caching.
// It is intended for systems where roles are tenant-specific or stored outside
// static config files.
type Resolver struct {
	resolve     RoleResolver
	ttl         time.Duration
	cacheKey    func(*zen.Ctx, []string) string
	maxEntries  int
	onError     func(error)
	errorStatus int

	mu      sync.RWMutex
	entries map[string]resolverEntry
	sf      singleflight.Group
	now     func() time.Time
}

type resolverEntry struct {
	authz   *Authorizer
	expires time.Time
}

// NewResolver creates a dynamic role resolver.
func NewResolver(cfg ResolverConfig) *Resolver {
	if cfg.Resolve == nil {
		panic("rbac: Resolver requires Resolve")
	}

	ttl := max(cfg.CacheTTL, 0)
	maxEntries := max(cfg.MaxEntries, 0)
	keyFn := cfg.CacheKey
	if ttl > 0 && keyFn == nil {
		keyFn = defaultResolverCacheKey
	}

	status := cfg.ErrorStatus
	if status == 0 {
		status = http.StatusInternalServerError
	}

	return &Resolver{
		resolve:     cfg.Resolve,
		ttl:         ttl,
		cacheKey:    keyFn,
		maxEntries:  maxEntries,
		onError:     cfg.OnError,
		errorStatus: status,
		now:         time.Now,
	}
}

func defaultResolverCacheKey(_ *zen.Ctx, roles []string) string {
	if len(roles) == 0 {
		return ""
	}
	cp := slices.Clone(roles)
	slices.Sort(cp)
	cp = slices.Compact(cp)
	return strings.Join(cp, ",")
}

// AuthorizerFor resolves and returns an Authorizer for the request's roles.
// When caching is enabled, cached results may be returned.
func (r *Resolver) AuthorizerFor(c *zen.Ctx, roles []string) (*Authorizer, error) {
	if r == nil || r.resolve == nil {
		return WithRoles(), nil
	}
	if r.ttl <= 0 || r.cacheKey == nil {
		return r.resolveAuthorizer(c, roles)
	}
	key := r.cacheKey(c, roles)
	if key == "" {
		return r.resolveAuthorizer(c, roles)
	}
	if authz, ok := r.get(key); ok {
		return authz, nil
	}
	v, err, _ := r.sf.Do(key, func() (any, error) {
		if authz, ok := r.get(key); ok {
			return authz, nil
		}
		authz, err := r.resolveAuthorizer(c, roles)
		if err != nil {
			return nil, err
		}
		r.set(key, authz)
		return authz, nil
	})
	if err != nil {
		return nil, err
	}
	authz, _ := v.(*Authorizer)
	if authz == nil {
		authz = WithRoles()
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

func (r *Resolver) get(key string) (*Authorizer, bool) {
	now := r.now()
	r.mu.RLock()
	e, ok := r.entries[key]
	r.mu.RUnlock()
	if !ok {
		return nil, false
	}
	if !e.expires.IsZero() && !now.Before(e.expires) {
		r.mu.Lock()
		if cur, ok := r.entries[key]; ok && !cur.expires.IsZero() && !now.Before(cur.expires) {
			delete(r.entries, key)
		}
		r.mu.Unlock()
		return nil, false
	}
	return e.authz, true
}

func (r *Resolver) set(key string, authz *Authorizer) {
	now := r.now()
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.entries == nil {
		r.entries = make(map[string]resolverEntry)
	}
	if _, exists := r.entries[key]; !exists && r.maxEntries > 0 && len(r.entries) >= r.maxEntries {
		for k, e := range r.entries {
			if !e.expires.IsZero() && !now.Before(e.expires) {
				delete(r.entries, k)
			}
		}
		if r.maxEntries > 0 && len(r.entries) >= r.maxEntries {
			for k := range r.entries {
				delete(r.entries, k)
				break
			}
		}
	}
	r.entries[key] = resolverEntry{authz: authz, expires: now.Add(r.ttl)}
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
		r.reportErr(err)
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
