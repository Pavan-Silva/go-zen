package auth

import (
	"errors"
	"maps"
	"net/http"
	"slices"
	"sync"
	"time"
)

var errEmptySessionID = errors.New("auth: empty session ID")

// SessionAuth implements session-based authentication using cookies.
type SessionAuth struct {
	CookieName string       // Name of the cookie that holds the session ID.
	Store      SessionStore // Backing store used to look up sessions.
}

// SessionStore looks up sessions by ID.
type SessionStore interface {
	// Get returns the user for sessionID, or an error if it is missing or expired.
	Get(sessionID string) (*User, error)
}

// Authenticate validates the session cookie and returns the user.
func (s *SessionAuth) Authenticate(r *http.Request) (*User, error) {
	if s == nil || s.Store == nil {
		return nil, errors.New("session store is not configured")
	}

	cookieName := s.CookieName
	if cookieName == "" {
		cookieName = "zen-session"
	}

	cookie, err := r.Cookie(cookieName)
	if err != nil {
		return nil, errors.New("missing session cookie")
	}
	if cookie.Value == "" {
		return nil, errEmptySessionID
	}

	user, err := s.Store.Get(cookie.Value)
	if err != nil {
		return nil, err
	}
	if user == nil {
		return nil, errNilUser
	}
	return user, nil
}

// sessionEntry holds a user session with an expiration time.
type sessionEntry struct {
	user      *User
	expiresAt time.Time
}

// cloneUser copies caller-owned user data so later mutations cannot change an
// active session or race with concurrent Get calls.
func cloneUser(user *User) *User {
	if user == nil {
		return nil
	}
	cloned := *user
	cloned.Roles = slices.Clone(user.Roles)
	cloned.Claims = cloneClaimMap(user.Claims)
	return &cloned
}

func cloneClaimMap(claims map[string]any) map[string]any {
	if claims == nil {
		return nil
	}
	cloned := make(map[string]any, len(claims))
	for key, value := range claims {
		cloned[key] = cloneClaimValue(value)
	}
	return cloned
}

func cloneClaimValue(value any) any {
	switch v := value.(type) {
	case map[string]any:
		return cloneClaimMap(v)
	case []any:
		cloned := make([]any, len(v))
		for i, item := range v {
			cloned[i] = cloneClaimValue(item)
		}
		return cloned
	case []string:
		return slices.Clone(v)
	case []byte:
		return slices.Clone(v)
	case map[string]string:
		return maps.Clone(v)
	default:
		return value
	}
}

// InMemorySessionStore is a simple in-memory session store for development.
type InMemorySessionStore struct {
	mu       sync.RWMutex
	sessions map[string]sessionEntry
	ttl      time.Duration
	stop     chan struct{}
	once     sync.Once
}

// NewInMemorySessionStore creates a new in-memory session store. With a
// positive ttl it starts a background cleanup goroutine; call StopCleanup when
// the store is no longer needed so the goroutine does not leak. Register it as
// an Engine shutdown hook, which runs after in-flight requests have drained:
//
//	app := zen.New(":8080")
//	store := auth.NewInMemorySessionStore(15 * time.Minute)
//	app.OnShutdown(store.StopCleanup)
func NewInMemorySessionStore(ttl time.Duration) *InMemorySessionStore {
	store := &InMemorySessionStore{
		sessions: make(map[string]sessionEntry),
		ttl:      ttl,
		stop:     make(chan struct{}),
	}
	if ttl > 0 {
		interval := ttl / 2
		if interval < time.Second {
			interval = time.Second
		} else if interval > time.Minute {
			interval = time.Minute
		}
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-ticker.C:
					store.CleanupExpired()
				case <-store.stop:
					return
				}
			}
		}()
	}
	return store
}

// StopCleanup stops the background expired-session cleanup goroutine started
// by NewInMemorySessionStore. Call it when the store is no longer needed (e.g.
// during application shutdown or in tests) so the goroutine does not leak.
func (s *InMemorySessionStore) StopCleanup() {
	if s == nil {
		return
	}
	s.once.Do(func() { close(s.stop) })
}

// Get retrieves a session by ID. An empty ID is always invalid.
func (s *InMemorySessionStore) Get(sessionID string) (*User, error) {
	if sessionID == "" {
		return nil, errEmptySessionID
	}
	if s == nil {
		return nil, errors.New("session store is not configured")
	}

	// Re-check expiry under the write lock so a concurrent Set cannot refresh
	// a session between the lookup and its deletion.
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.sessions[sessionID]
	if !ok || entry.user == nil {
		return nil, errors.New("invalid session")
	}
	if sessionExpired(s.ttl, entry.expiresAt, time.Now()) {
		delete(s.sessions, sessionID)
		return nil, errors.New("session expired")
	}
	return cloneUser(entry.user), nil
}

// Set stores a session for the given session ID. Empty IDs are ignored and
// can never be looked up.
func (s *InMemorySessionStore) Set(sessionID string, user *User) {
	if s == nil || sessionID == "" {
		return
	}

	s.mu.Lock()
	if s.sessions == nil {
		s.sessions = make(map[string]sessionEntry)
	}
	var expiresAt time.Time
	if s.ttl > 0 {
		expiresAt = time.Now().Add(s.ttl)
	}
	s.sessions[sessionID] = sessionEntry{user: cloneUser(user), expiresAt: expiresAt}
	s.mu.Unlock()
}

// CleanupExpired removes all expired sessions. It uses the same expiry
// boundary as Get: a session is expired once now is not before expiresAt.
func (s *InMemorySessionStore) CleanupExpired() {
	if s == nil || s.ttl <= 0 {
		return
	}
	s.cleanupExpiredAt(time.Now())
}

// cleanupExpiredAt is CleanupExpired with an injectable clock so the expiry
// boundary can be tested without sleeping.
func (s *InMemorySessionStore) cleanupExpiredAt(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k, v := range s.sessions {
		if sessionExpired(s.ttl, v.expiresAt, now) {
			delete(s.sessions, k)
		}
	}
}

// sessionExpired reports whether a session with the given expiresAt is no
// longer valid at now. The boundary is inclusive: now == expiresAt is expired.
func sessionExpired(ttl time.Duration, expiresAt, now time.Time) bool {
	return ttl > 0 && !now.Before(expiresAt)
}
