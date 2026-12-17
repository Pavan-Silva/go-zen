package auth

import (
	"errors"
	"net/http/httptest"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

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
