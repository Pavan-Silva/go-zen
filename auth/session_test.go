package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestSessionAuth(t *testing.T) {
	store := NewInMemorySessionStore(0) // no expiration
	store.Set("session123", &User{ID: "1", Username: "john"})

	auth := &SessionAuth{
		CookieName: "session_id",
		Store:      store,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "session123"})

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate error: %v", err)
	}
	if user.Username != "john" {
		t.Fatalf("username = %q, want %q", user.Username, "john")
	}
}

func TestSessionAuth_MissingCookie(t *testing.T) {
	store := NewInMemorySessionStore(0)
	auth := &SessionAuth{
		CookieName: "session_id",
		Store:      store,
	}

	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for missing cookie")
	}
}

func TestSessionAuth_EmptySessionID(t *testing.T) {
	store := NewInMemorySessionStore(0)
	auth := &SessionAuth{CookieName: "session_id", Store: store}

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: ""})

	if _, err := auth.Authenticate(req); !errors.Is(err, errEmptySessionID) {
		t.Fatalf("error = %v, want errEmptySessionID", err)
	}
}

func TestSessionAuth_InvalidSession(t *testing.T) {
	store := NewInMemorySessionStore(0)
	auth := &SessionAuth{
		CookieName: "session_id",
		Store:      store,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(&http.Cookie{Name: "session_id", Value: "nonexistent"})

	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for invalid session")
	}
}

func TestInMemorySessionStore(t *testing.T) {
	store := NewInMemorySessionStore(0) // no expiration
	user := &User{ID: "1", Username: "john"}

	store.Set("sess1", user)

	got, err := store.Get("sess1")
	if err != nil {
		t.Fatalf("Get error: %v", err)
	}
	if got.Username != "john" {
		t.Fatalf("username = %q, want %q", got.Username, "john")
	}

	_, err = store.Get("nonexistent")
	if err == nil {
		t.Fatal("should error for nonexistent session")
	}
}

func TestInMemorySessionStore_EmptyID(t *testing.T) {
	store := NewInMemorySessionStore(0)
	store.Set("", &User{ID: "1"})
	if _, err := store.Get(""); !errors.Is(err, errEmptySessionID) {
		t.Fatalf("error = %v, want errEmptySessionID", err)
	}
}

// Get and CleanupExpired must treat now == expiresAt as expired; the old
// cleanup used now.After(expiresAt) and kept sessions that Get had rejected.
func TestInMemorySessionStore_ExpiryBoundary(t *testing.T) {
	store := NewInMemorySessionStore(time.Minute)
	store.StopCleanup()

	boundary := time.Now()
	store.mu.Lock()
	store.sessions["at-boundary"] = sessionEntry{user: &User{ID: "1"}, expiresAt: boundary}
	store.sessions["just-after"] = sessionEntry{user: &User{ID: "2"}, expiresAt: boundary.Add(time.Nanosecond)}
	store.mu.Unlock()

	store.cleanupExpiredAt(boundary)

	store.mu.RLock()
	_, atBoundary := store.sessions["at-boundary"]
	_, justAfter := store.sessions["just-after"]
	store.mu.RUnlock()
	if atBoundary {
		t.Error("session expiring exactly now must be removed")
	}
	if !justAfter {
		t.Error("session expiring one nanosecond later must be kept")
	}
	if !sessionExpired(time.Minute, boundary, boundary) {
		t.Error("sessionExpired must treat now == expiry as expired")
	}
}

func TestInMemorySessionStore_Expiration(t *testing.T) {
	store := NewInMemorySessionStore(50 * time.Millisecond)
	defer store.StopCleanup()
	user := &User{ID: "1", Username: "john"}

	store.Set("sess1", user)

	// Should work immediately
	_, err := store.Get("sess1")
	if err != nil {
		t.Fatalf("Get should succeed before expiration: %v", err)
	}

	// Wait for expiration
	time.Sleep(100 * time.Millisecond)

	// Should fail after expiration
	_, err = store.Get("sess1")
	if err == nil {
		t.Fatal("should error for expired session")
	}
}

func TestInMemorySessionStore_ConcurrentGetSet(t *testing.T) {
	store := NewInMemorySessionStore(time.Minute)
	defer store.StopCleanup()
	store.Set("sess", &User{ID: "1"})

	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			_, _ = store.Get("sess")
			store.Set("sess", &User{ID: "1"})
		})
	}
	wg.Wait()
}

func TestInMemorySessionStore_CleanupExpired(t *testing.T) {
	store := NewInMemorySessionStore(50 * time.Millisecond)
	defer store.StopCleanup()

	store.Set("sess1", &User{ID: "1"})
	store.Set("sess2", &User{ID: "2"})

	// Wait for expiration
	time.Sleep(100 * time.Millisecond)

	store.CleanupExpired()

	// Both should be cleaned up
	_, err1 := store.Get("sess1")
	_, err2 := store.Get("sess2")

	if err1 == nil || err2 == nil {
		t.Fatal("expired sessions should be cleaned up")
	}
}

func TestInMemorySessionStore_CopiesUser(t *testing.T) {
	store := NewInMemorySessionStore(0)
	defer store.StopCleanup()

	user := &User{
		ID:       "user-1",
		Username: "alice",
		Roles:    []string{"viewer"},
		Claims:   map[string]any{"tenant": "acme"},
	}
	store.Set("session-1", user)

	user.ID = "mutated"
	user.Roles[0] = "admin"
	user.Claims["tenant"] = "other"

	got, err := store.Get("session-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != "user-1" || got.Roles[0] != "viewer" || got.Claims["tenant"] != "acme" {
		t.Fatalf("store retained caller-owned user data: %+v", got)
	}

	got.Roles[0] = "tampered"
	got.Claims["tenant"] = "tampered"
	again, err := store.Get("session-1")
	if err != nil {
		t.Fatal(err)
	}
	if again.Roles[0] != "viewer" || again.Claims["tenant"] != "acme" {
		t.Fatalf("Get returned aliased user data: %+v", again)
	}
}
