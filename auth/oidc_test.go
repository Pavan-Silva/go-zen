package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// httptest.Server handlers run on their own goroutine: t.Fatalf there only
// terminates that goroutine, leaving the client to observe a bogus response.
// Record the failure with t.Errorf (safe from any goroutine) and answer with an
// explicit error status instead.
func serverFailf(t *testing.T, w http.ResponseWriter, format string, args ...any) {
	t.Helper()
	t.Errorf(format, args...)
	http.Error(w, "test handler assertion failed", http.StatusBadRequest)
}

// With SkipTokenVerification the bearer token is treated as opaque and passed
// straight to the userinfo endpoint; no JWT parsing happens.
func TestOIDCAuth_Success(t *testing.T) {
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			serverFailf(t, w, "method = %s, want GET", r.Method)
			return
		}
		if r.Header.Get("Authorization") != "Bearer valid-token" {
			serverFailf(t, w, "Authorization = %q", r.Header.Get("Authorization"))
			return
		}
		if r.Header.Get("Accept") != "application/json" {
			serverFailf(t, w, "Accept = %q", r.Header.Get("Accept"))
			return
		}
		info := OIDCUserInfo{
			Sub:               "user-1",
			Name:              "John Doe",
			PreferredUsername: "johnd",
			Email:             "john@example.com",
			EmailVerified:     true,
			GivenName:         "John",
			FamilyName:        "Doe",
			Picture:           "https://example.com/avatar.jpg",
			Locale:            "en-US",
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer userinfoServer.Close()

	auth := &OIDCAuth{
		Issuer:                "https://accounts.example.com",
		ClientID:              "my-client",
		UserInfoEndpoint:      userinfoServer.URL,
		SkipTokenVerification: true,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer valid-token")

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if user.ID != "user-1" {
		t.Fatalf("user.ID = %q, want %q", user.ID, "user-1")
	}
	if user.Username != "John Doe" {
		t.Fatalf("user.Username = %q, want %q", user.Username, "John Doe")
	}
}

func TestOIDCAuth_NoBearer(t *testing.T) {
	auth := &OIDCAuth{
		Issuer:           "https://accounts.example.com",
		UserInfoEndpoint: "http://example.com/userinfo",
	}

	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for missing bearer token")
	}
}

func TestOIDCAuth_Nil(t *testing.T) {
	var auth *OIDCAuth
	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for nil auth")
	}
}

func TestOIDCAuth_UserInfoFails(t *testing.T) {
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer userinfoServer.Close()

	auth := &OIDCAuth{
		UserInfoEndpoint:      userinfoServer.URL,
		SkipTokenVerification: true,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer bad-token")

	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for failed userinfo request")
	}
}

func TestOIDCAuth_DefaultEndpoint(t *testing.T) {
	var called atomic.Bool
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Store(true)
		info := OIDCUserInfo{Sub: "user-1"}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer userinfoServer.Close()

	auth := &OIDCAuth{
		Issuer:                userinfoServer.URL,
		UserInfoEndpoint:      "",
		SkipTokenVerification: true,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	_, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}

	// Should have called issuer + /oauth2/v2/userinfo
	if !called.Load() {
		t.Fatal("expected userinfo call with default endpoint")
	}
}

func TestOIDCAuth_CustomClaimsFunc(t *testing.T) {
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := OIDCUserInfo{
			Sub:  "user-1",
			Name: "John",
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer userinfoServer.Close()

	auth := &OIDCAuth{
		UserInfoEndpoint:      userinfoServer.URL,
		SkipTokenVerification: true,
		ClaimsFunc: func(claims jwt.MapClaims) *User {
			return &User{
				ID:       "oidc-" + claims["sub"].(string),
				Username: claims["name"].(string),
			}
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if user.ID != "oidc-user-1" {
		t.Fatalf("user.ID = %q, want %q", user.ID, "oidc-user-1")
	}
}

func TestOIDCAuth_VerificationFailsClosedWithoutKeyFunc(t *testing.T) {
	auth := &OIDCAuth{
		UserInfoEndpoint: "http://example.com/userinfo",
		SigningMethods:   []string{"HS256"},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer any-token")

	if _, err := auth.Authenticate(req); err == nil {
		t.Fatal("expected error when SkipTokenVerification is false and no KeyFunc is configured")
	} else if !errors.Is(err, ErrOIDCKeyFuncNotConfigured) {
		t.Fatalf("error = %v, want ErrOIDCKeyFuncNotConfigured", err)
	}
}

func TestOIDCAuth_VerificationRejectsForgedToken(t *testing.T) {
	auth := &OIDCAuth{
		UserInfoEndpoint: "http://example.com/userinfo",
		SigningMethods:   []string{"HS256"},
		KeyFunc: func(t *jwt.Token) (any, error) {
			return []byte("secret"), nil
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer not-a-real-signature")

	if _, err := auth.Authenticate(req); err == nil {
		t.Fatal("expected forged token to be rejected")
	}
}

func TestOIDCAuth_VerificationAcceptsValidToken(t *testing.T) {
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := OIDCUserInfo{Sub: "user-1"}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer userinfoServer.Close()

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "user-1",
		"aud": "my-client",
		"iss": "https://accounts.example.com",
		"exp": time.Now().Add(time.Hour).Unix(),
	})
	signed, err := token.SignedString([]byte("secret"))
	if err != nil {
		t.Fatalf("SignedString() error = %v", err)
	}

	auth := &OIDCAuth{
		UserInfoEndpoint: userinfoServer.URL,
		ClientID:         "my-client",
		Issuer:           "https://accounts.example.com",
		SigningMethods:   []string{"HS256"},
		KeyFunc: func(t *jwt.Token) (any, error) {
			return []byte("secret"), nil
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer "+signed)

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if user.ID != "user-1" {
		t.Fatalf("user.ID = %q, want %q", user.ID, "user-1")
	}
}

func TestOIDCAuth_RequiresExpiration(t *testing.T) {
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OIDCUserInfo{Sub: "user-1"}); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer userinfoServer.Close()

	o := &OIDCAuth{
		UserInfoEndpoint: userinfoServer.URL,
		SigningMethods:   []string{"HS256"},
		KeyFunc: func(*jwt.Token) (any, error) {
			return []byte("secret"), nil
		},
	}

	for name, claims := range map[string]jwt.MapClaims{
		"missing exp": {"sub": "user-1"},
		"expired exp": {"sub": "user-1", "exp": time.Now().Add(-time.Hour).Unix()},
	} {
		t.Run(name, func(t *testing.T) {
			signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("secret"))
			if err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Authorization", "Bearer "+signed)
			if _, err := o.Authenticate(r); err == nil {
				t.Fatal("OIDC accepted a token without a valid exp")
			}
		})
	}
}

func TestOIDCAuth_PreservesVerifiedClaimsAndMatchesSubject(t *testing.T) {
	userinfoServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OIDCUserInfo{Sub: "user-1", Email: "alice@example.com"}); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer userinfoServer.Close()

	o := &OIDCAuth{
		UserInfoEndpoint: userinfoServer.URL,
		SigningMethods:   []string{"HS256"},
		KeyFunc: func(*jwt.Token) (any, error) {
			return []byte("secret"), nil
		},
		ClaimsFunc: func(claims jwt.MapClaims) *User {
			return defaultUserMapper(claims)
		},
	}

	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("secret"))
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}

	t.Run("matching subject keeps token claims", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+sign(jwt.MapClaims{
			"sub":   "user-1",
			"roles": []any{"admin"},
			"scope": "read write",
			"exp":   time.Now().Add(time.Hour).Unix(),
		}))
		user, err := o.Authenticate(r)
		if err != nil {
			t.Fatalf("Authenticate() error = %v", err)
		}
		if user.ID != "user-1" || len(user.Roles) != 1 || user.Roles[0] != "admin" {
			t.Fatalf("user = %#v, want sub and verified roles preserved", user)
		}
		if user.Claims["scope"] != "read write" || user.Claims["email"] != "alice@example.com" {
			t.Fatalf("claims = %#v, want verified token and userinfo claims", user.Claims)
		}
	})

	t.Run("mismatched subject is rejected", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+sign(jwt.MapClaims{
			"sub": "attacker",
			"exp": time.Now().Add(time.Hour).Unix(),
		}))
		if _, err := o.Authenticate(r); err == nil {
			t.Fatal("OIDC accepted a token whose sub differs from userinfo")
		}
	})
}

func TestOIDCAuth_RequiresUserInfoEndpoint(t *testing.T) {
	o := &OIDCAuth{SkipTokenVerification: true}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer token")
	_, err := o.Authenticate(r)
	if err == nil {
		t.Fatal("expected error without a userinfo endpoint")
	}
	if !strings.Contains(err.Error(), "userinfo endpoint") {
		t.Fatalf("error = %q, want userinfo endpoint configuration error", err)
	}
}
