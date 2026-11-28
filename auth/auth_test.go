package auth

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestValidatePassword_Bcrypt(t *testing.T) {
	hashed, err := HashPassword("secret123")
	if err != nil {
		t.Fatalf("HashPassword error: %v", err)
	}

	if !ValidatePassword(hashed, "secret123") {
		t.Fatal("should validate correct password")
	}
	if ValidatePassword(hashed, "wrong") {
		t.Fatal("should not validate wrong password")
	}
}

func TestValidatePassword_Empty(t *testing.T) {
	if ValidatePassword("", "secret") {
		t.Fatal("empty hash should not validate")
	}
	if ValidatePassword("hash", "") {
		t.Fatal("empty password should not validate")
	}
}

func TestHashPassword_PanicsOnMultipleCosts(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("HashPassword should panic on more than one cost")
		}
	}()
	_, _ = HashPassword("secret123", 4, 10)
}

func TestValidatePassword_InvalidFormat(t *testing.T) {
	if ValidatePassword("nodelimiter", "secret") {
		t.Fatal("hash without delimiter should not validate")
	}
}

func TestJWT_GenerateAndParse(t *testing.T) {
	cfg := &JWTAuth{
		Secret:        []byte("test-secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}
	claims := jwt.MapClaims{"sub": "123", "username": "john"}

	token, err := cfg.Generate(claims, 1*time.Hour)
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}

	parsed, err := cfg.Parse(token)
	if err != nil {
		t.Fatalf("Parse error: %v", err)
	}

	if parsed["sub"] != "123" {
		t.Fatalf("sub = %v, want 123", parsed["sub"])
	}
	if parsed["username"] != "john" {
		t.Fatalf("username = %v", parsed["username"])
	}
}

func TestJWT_ParseInvalid(t *testing.T) {
	cfg := &JWTAuth{
		Secret:        []byte("secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}

	_, err := cfg.Parse("invalid.token.here")
	if err == nil {
		t.Fatal("should error for invalid token")
	}
}

func TestJWT_ParseWrongSecret(t *testing.T) {
	signer := &JWTAuth{
		Secret:        []byte("test-secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}

	token, err := signer.Generate(jwt.MapClaims{"sub": "1"}, time.Hour)
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}

	verifier := &JWTAuth{
		Secret:        []byte("wrong-secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}
	if _, err = verifier.Parse(token); err == nil {
		t.Fatal("should error for wrong secret")
	}
}

func TestJWT_ConfigValidation(t *testing.T) {
	var nilCfg *JWTAuth
	if _, err := nilCfg.Generate(jwt.MapClaims{}, time.Hour); err == nil {
		t.Fatal("nil adapter should error on Generate")
	}
	if _, err := nilCfg.Parse("x"); err == nil {
		t.Fatal("nil adapter should error on Parse")
	}

	cfg := &JWTAuth{}
	if _, err := cfg.Generate(jwt.MapClaims{}, time.Hour); err == nil {
		t.Fatal("missing signing method should error")
	}

	cfg.SigningMethod = jwt.SigningMethodHS256
	if _, err := cfg.Generate(jwt.MapClaims{}, time.Hour); err == nil {
		t.Fatal("missing secret should error")
	}
}

func TestJWTAuth_Authenticate(t *testing.T) {
	auth := &JWTAuth{
		Secret:        []byte("test-secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}

	token, err := auth.Generate(jwt.MapClaims{"sub": "123", "username": "john"}, 1*time.Hour)
	if err != nil {
		t.Fatalf("Generate error: %v", err)
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+token)

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate error: %v", err)
	}
	if user.ID != "123" {
		t.Fatalf("id = %q, want %q", user.ID, "123")
	}
}

func TestJWTAuth_Nil(t *testing.T) {
	var auth *JWTAuth
	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for nil auth")
	}
}

func TestBasicAuth_Authenticate(t *testing.T) {
	auth := &BasicAuth{
		Validate: func(username, password string) (*User, error) {
			if username == "john" && password == "secret" {
				return &User{ID: "1", Username: username}, nil
			}
			return nil, errors.New("invalid credentials")
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("john", "secret")

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate error: %v", err)
	}
	if user.Username != "john" {
		t.Fatalf("username = %q, want %q", user.Username, "john")
	}
}

func TestBasicAuth_Invalid(t *testing.T) {
	auth := &BasicAuth{
		Validate: func(username, password string) (*User, error) {
			return nil, errors.New("invalid")
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.SetBasicAuth("wrong", "creds")

	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for invalid credentials")
	}
}

func TestBasicAuth_Missing(t *testing.T) {
	auth := &BasicAuth{
		Validate: func(username, password string) (*User, error) {
			return &User{ID: "1"}, nil
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for missing basic auth")
	}
}

func TestBasicAuth_Challenge(t *testing.T) {
	for _, tc := range []struct {
		realm string
		want  string
	}{
		{"myapp", `Basic realm="myapp"`},
		{"", `Basic realm="restricted"`},
	} {
		auth := &BasicAuth{Realm: tc.realm}
		w := httptest.NewRecorder()
		auth.Challenge(w)

		if got := w.Header().Get("WWW-Authenticate"); got != tc.want {
			t.Fatalf("realm %q: WWW-Authenticate = %q, want %q", tc.realm, got, tc.want)
		}
	}
}

func TestAPIKeyAuth_Header(t *testing.T) {
	auth := &APIKeyAuth{
		HeaderName: "X-API-Key",
		Validate: func(key string) (*User, error) {
			if key == "valid-key" {
				return &User{ID: "1"}, nil
			}
			return nil, errors.New("invalid key")
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-API-Key", "valid-key")

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate error: %v", err)
	}
	if user.ID != "1" {
		t.Fatalf("id = %q, want %q", user.ID, "1")
	}
}

func TestAPIKeyAuth_QueryParam(t *testing.T) {
	auth := &APIKeyAuth{
		QueryParam:      "api_key",
		AllowQueryToken: true,
		Validate: func(key string) (*User, error) {
			if key == "valid-key" {
				return &User{ID: "1"}, nil
			}
			return nil, errors.New("invalid key")
		},
	}

	req := httptest.NewRequest("GET", "/?api_key=valid-key", nil)

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate error: %v", err)
	}
	if user.ID != "1" {
		t.Fatalf("id = %q, want %q", user.ID, "1")
	}
}

// Query strings leak through logs, browser history, proxies, and Referer
// headers, so a configured QueryParam must not be read without an explicit
// opt-in.
func TestAPIKeyAuth_QueryParamRejectedByDefault(t *testing.T) {
	validated := false
	auth := &APIKeyAuth{
		QueryParam: "api_key",
		Validate: func(string) (*User, error) {
			validated = true
			return &User{ID: "1"}, nil
		},
	}

	req := httptest.NewRequest("GET", "/?api_key=valid-key", nil)
	if _, err := auth.Authenticate(req); err == nil {
		t.Fatal("query token was accepted without AllowQueryToken")
	}
	if validated {
		t.Fatal("Validate must not be called for an ignored query token")
	}
}

func TestAPIKeyAuth_Missing(t *testing.T) {
	auth := &APIKeyAuth{
		HeaderName: "X-API-Key",
		Validate: func(key string) (*User, error) {
			return &User{ID: "1"}, nil
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for missing key")
	}
}

func TestAPIKeyAuth_Nil(t *testing.T) {
	var auth *APIKeyAuth
	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("should error for nil auth")
	}
}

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

func TestDefaultUserMapper(t *testing.T) {
	claims := jwt.MapClaims{
		"sub":      "123",
		"username": "john",
		"roles":    []any{"admin", "user"},
	}

	user := defaultUserMapper(claims)
	if user == nil {
		t.Fatal("user should not be nil")
	}
	if user.ID != "123" {
		t.Fatalf("id = %q, want %q", user.ID, "123")
	}
	if user.Username != "john" {
		t.Fatalf("username = %q, want %q", user.Username, "john")
	}
	if len(user.Roles) != 2 {
		t.Fatalf("roles len = %d, want 2", len(user.Roles))
	}
}

func TestDefaultUserMapper_NameFallback(t *testing.T) {
	claims := jwt.MapClaims{
		"sub":  "123",
		"name": "Jane",
	}

	user := defaultUserMapper(claims)
	if user == nil {
		t.Fatal("user should not be nil")
	}
	if user.Username != "Jane" {
		t.Fatalf("username = %q, want %q", user.Username, "Jane")
	}
}

func TestDefaultUserMapper_SingleRoleClaim(t *testing.T) {
	user := defaultUserMapper(jwt.MapClaims{
		"sub":  "123",
		"role": "admin",
	})
	if user == nil {
		t.Fatal("user should not be nil")
	}
	if len(user.Roles) != 1 || user.Roles[0] != "admin" {
		t.Fatalf("roles = %#v, want [admin]", user.Roles)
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
