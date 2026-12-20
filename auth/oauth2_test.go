package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

func TestOAuth2Auth_Success(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			serverFailf(t, w, "method = %s, want POST", r.Method)
			return
		}
		if err := r.ParseForm(); err != nil {
			serverFailf(t, w, "parse form: %v", err)
			return
		}
		if r.Form.Get("token") != "valid-token" {
			serverFailf(t, w, "token = %q, want %q", r.Form.Get("token"), "valid-token")
			return
		}
		info := OAuth2TokenInfo{
			Active:    true,
			Subject:   "user-1",
			Username:  "john",
			Scope:     "admin read",
			ExpiresAt: time.Now().Add(time.Hour).Unix(),
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{
		TokenIntrospectionEndpoint: introspectServer.URL,
		ClientID:                   "my-client",
		ClientSecret:               "my-secret",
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
	if user.Username != "john" {
		t.Fatalf("user.Username = %q, want %q", user.Username, "john")
	}
}

func TestOAuth2Auth_Inactive(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := OAuth2TokenInfo{Active: false}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{
		TokenIntrospectionEndpoint: introspectServer.URL,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer dead-token")

	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for inactive token")
	}
}

func TestOAuth2Auth_Expired(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := OAuth2TokenInfo{
			Active:    true,
			Subject:   "user-1",
			ExpiresAt: time.Now().Add(-time.Hour).Unix(),
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{
		TokenIntrospectionEndpoint: introspectServer.URL,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer expired-token")

	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for expired token")
	}
}

func TestOAuth2Auth_ExpiresThisSecond(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		info := OAuth2TokenInfo{
			Active:    true,
			Subject:   "user-1",
			ExpiresAt: time.Now().Unix(),
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{TokenIntrospectionEndpoint: introspectServer.URL}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	if _, err := auth.Authenticate(req); err == nil {
		t.Fatal("token expiring in the current second must be treated as expired")
	}
}

func TestOAuth2Auth_NoBearer(t *testing.T) {
	auth := &OAuth2Auth{
		TokenIntrospectionEndpoint: "http://example.com/introspect",
	}

	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for missing bearer token")
	}
}

func TestOAuth2Auth_Nil(t *testing.T) {
	var auth *OAuth2Auth
	req := httptest.NewRequest("GET", "/", nil)
	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error for nil auth")
	}
}

func TestOAuth2Auth_CustomClaimsFunc(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := OAuth2TokenInfo{
			Active:   true,
			Subject:  "user-1",
			Username: "john",
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{
		TokenIntrospectionEndpoint: introspectServer.URL,
		ClaimsFunc: func(claims jwt.MapClaims) *User {
			return &User{
				ID:       "custom-" + claims["sub"].(string),
				Username: "custom-" + claims["username"].(string),
			}
		},
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	if user.ID != "custom-user-1" {
		t.Fatalf("user.ID = %q, want %q", user.ID, "custom-user-1")
	}
	if user.Username != "custom-john" {
		t.Fatalf("user.Username = %q, want %q", user.Username, "custom-john")
	}
}

func TestOAuth2Auth_UsernameFallback(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := OAuth2TokenInfo{
			Active:  true,
			Subject: "user-1",
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{
		TokenIntrospectionEndpoint: introspectServer.URL,
	}

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	user, err := auth.Authenticate(req)
	if err != nil {
		t.Fatalf("Authenticate() error = %v", err)
	}
	// defaultUserMapper maps ID from "sub" and falls back to it for the
	// Username when no "username"/"name" claim is present.
	if user.ID != "user-1" {
		t.Fatalf("user.ID = %q, want %q", user.ID, "user-1")
	}
	if user.Username != "user-1" {
		t.Fatalf("user.Username = %q, want %q", user.Username, "user-1")
	}
}

func TestOAuth2Auth_NegativeExpiryRejected(t *testing.T) {
	introspectServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		info := OAuth2TokenInfo{
			Active:    true,
			Subject:   "user-1",
			ExpiresAt: -1,
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(info); err != nil {
			serverFailf(t, w, "encode response: %v", err)
		}
	}))
	defer introspectServer.Close()

	auth := &OAuth2Auth{TokenIntrospectionEndpoint: introspectServer.URL}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	if _, err := auth.Authenticate(req); err == nil {
		t.Fatal("token with negative exp must be treated as expired")
	}
}

func TestOAuth2Auth_RequiresIntrospectionEndpoint(t *testing.T) {
	auth := &OAuth2Auth{}
	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("Authorization", "Bearer token")

	_, err := auth.Authenticate(req)
	if err == nil {
		t.Fatal("expected error without an introspection endpoint")
	}
	if !strings.Contains(err.Error(), "introspection endpoint") {
		t.Fatalf("error = %q, want introspection endpoint configuration error", err)
	}
}
