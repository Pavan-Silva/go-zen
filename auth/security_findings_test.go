package auth

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/golang-jwt/jwt/v5"
)

// A provider (or custom ClaimsFunc) returning (nil, nil) must not let the
// middleware treat the request as authenticated.
func TestMiddleware_RejectsNilUser(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware(&testAuthenticator{}))

	var nextCalled bool
	app.GET("/protected", func(c *zen.Ctx) error {
		nextCalled = true
		return c.String(http.StatusOK, "ok")
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/protected", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body: %s", w.Code, w.Body.String())
	}
	if nextCalled {
		t.Fatal("next handler must not run for a nil user")
	}
}

func TestJWTAuth_NilClaimsMapping(t *testing.T) {
	j := &JWTAuth{
		Secret:        []byte("test-secret"),
		SigningMethod: jwt.SigningMethodHS256,
		ClaimsFunc:    func(jwt.MapClaims) *User { return nil },
	}
	token, err := j.Generate(jwt.MapClaims{"sub": "user-1"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	if _, err := j.Authenticate(r); err == nil {
		t.Fatal("expected error when ClaimsFunc maps to nil")
	} else if !errors.Is(err, errNilUser) {
		t.Fatalf("error = %v, want errNilUser", err)
	}
}

func TestOIDCAuth_NilClaimsMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OIDCUserInfo{Sub: "user-1"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	o := &OIDCAuth{
		UserInfoEndpoint:      server.URL,
		SkipTokenVerification: true,
		ClaimsFunc:            func(jwt.MapClaims) *User { return nil },
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer opaque-token")
	if _, err := o.Authenticate(r); err == nil {
		t.Fatal("expected error when ClaimsFunc maps to nil")
	} else if !errors.Is(err, errNilUser) {
		t.Fatalf("error = %v, want errNilUser", err)
	}
}

func TestOAuth2Auth_NilClaimsMapping(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OAuth2TokenInfo{Active: true, Subject: "user-1"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	o := &OAuth2Auth{
		TokenIntrospectionEndpoint: server.URL,
		ClaimsFunc:                 func(jwt.MapClaims) *User { return nil },
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer token")
	if _, err := o.Authenticate(r); err == nil {
		t.Fatal("expected error when ClaimsFunc maps to nil")
	} else if !errors.Is(err, errNilUser) {
		t.Fatalf("error = %v, want errNilUser", err)
	}
}

// A KeyFunc that hands back public-key bytes used to make every algorithm
// look like an HMAC-verifiable token; without WithValidMethods an attacker can
// sign their own HS256 token with those public bytes.
func TestOIDCAuth_RejectsForgedHS256Token(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OIDCUserInfo{Sub: "user-1"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	publicKeyBytes := []byte("public-key-material")
	forged, err := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"sub": "attacker",
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(publicKeyBytes)
	if err != nil {
		t.Fatal(err)
	}

	o := &OIDCAuth{
		UserInfoEndpoint: server.URL,
		SigningMethods:   []string{"RS256"},
		KeyFunc: func(*jwt.Token) (any, error) {
			return publicKeyBytes, nil
		},
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+forged)
	if _, err := o.Authenticate(r); err == nil {
		t.Fatal("forged HS256 token was accepted")
	}
}

func TestOIDCAuth_RequiresSigningMethods(t *testing.T) {
	o := &OIDCAuth{
		KeyFunc: func(*jwt.Token) (any, error) { return []byte("secret"), nil },
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer token")
	if _, err := o.Authenticate(r); !errors.Is(err, ErrOIDCSigningMethodsNotConfigured) {
		t.Fatalf("error = %v, want ErrOIDCSigningMethodsNotConfigured", err)
	}

	o.SigningMethods = []string{"none"}
	if _, err := o.Authenticate(r); err == nil {
		t.Fatal("the unsigned \"none\" method must never be allowed")
	}
}

func TestOIDCAuth_AcceptsValidRS256Token(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OIDCUserInfo{Sub: "user-1"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
		"sub": "user-1",
		"exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString(key)
	if err != nil {
		t.Fatal(err)
	}

	o := &OIDCAuth{
		UserInfoEndpoint: server.URL,
		SigningMethods:   []string{"RS256"},
		KeyFunc:          func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+signed)
	if _, err := o.Authenticate(r); err != nil {
		t.Fatalf("valid RS256 token rejected: %v", err)
	}
}

func TestOIDCAuth_ValidatesAudienceAndIssuer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(OIDCUserInfo{Sub: "user-1"}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()

	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		signed, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte("secret"))
		if err != nil {
			t.Fatal(err)
		}
		return signed
	}

	o := &OIDCAuth{
		UserInfoEndpoint: server.URL,
		ClientID:         "client-1",
		Issuer:           "https://issuer.example",
		SigningMethods:   []string{"HS256"},
		KeyFunc: func(*jwt.Token) (any, error) {
			return []byte("secret"), nil
		},
	}

	exp := time.Now().Add(time.Hour).Unix()
	for name, claims := range map[string]jwt.MapClaims{
		"wrong audience": {"sub": "user-1", "aud": "other-client", "iss": "https://issuer.example", "exp": exp},
		"wrong issuer":   {"sub": "user-1", "aud": "client-1", "iss": "https://evil.example", "exp": exp},
	} {
		t.Run(name, func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/", nil)
			r.Header.Set("Authorization", "Bearer "+sign(claims))
			if _, err := o.Authenticate(r); err == nil {
				t.Fatal("token with mismatched aud/iss was accepted")
			}
		})
	}

	t.Run("matching audience and issuer", func(t *testing.T) {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		r.Header.Set("Authorization", "Bearer "+sign(jwt.MapClaims{
			"sub": "user-1", "aud": "client-1", "iss": "https://issuer.example", "exp": time.Now().Add(time.Hour).Unix(),
		}))
		if _, err := o.Authenticate(r); err != nil {
			t.Fatalf("valid token rejected: %v", err)
		}
	})
}

func TestOIDCAuth_RejectsEmptySubject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()

	o := &OIDCAuth{UserInfoEndpoint: server.URL, SkipTokenVerification: true}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer opaque-token")
	if _, err := o.Authenticate(r); err == nil {
		t.Fatal("userinfo response without sub must not authenticate")
	} else if !errors.Is(err, errEmptySubject) {
		t.Fatalf("error = %v, want errEmptySubject", err)
	}
}

func TestOAuth2Auth_RejectsEmptySubject(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"active":true}`))
	}))
	defer server.Close()

	o := &OAuth2Auth{TokenIntrospectionEndpoint: server.URL}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer token")
	if _, err := o.Authenticate(r); err == nil {
		t.Fatal("introspection response without sub must not authenticate")
	} else if !errors.Is(err, errEmptySubject) {
		t.Fatalf("error = %v, want errEmptySubject", err)
	}
}

// JWTAuth's keyFunc always returns []byte, so RS256/ES256 configuration is
// invalid. The validation error must say so instead of failing cryptically.
func TestJWTAuth_RejectsNonHMACSigningMethod(t *testing.T) {
	j := &JWTAuth{Secret: []byte("test-secret"), SigningMethod: jwt.SigningMethodRS256}

	if err := j.validate(); err == nil {
		t.Fatal("validate() accepted an RSA signing method")
	} else if !strings.Contains(strings.ToLower(err.Error()), "hmac") {
		t.Fatalf("validate() error = %q, want an HMAC explanation", err)
	}

	if _, err := j.Generate(jwt.MapClaims{"sub": "user-1"}, time.Minute); err == nil {
		t.Fatal("Generate accepted an RSA signing method")
	}
	if _, err := j.Parse("x.y.z"); err == nil {
		t.Fatal("Parse accepted an RSA signing method")
	}
}

func TestDefaultUserMapper_StringRoleClaims(t *testing.T) {
	for name, tc := range map[string]struct {
		claim any
		want  []string
	}{
		"[]string": {claim: []string{"admin", "editor"}, want: []string{"admin", "editor"}},
		"string":   {claim: "admin", want: []string{"admin"}},
	} {
		t.Run(name, func(t *testing.T) {
			user := defaultUserMapper(jwt.MapClaims{"sub": "user-1", "roles": tc.claim})
			if !slices.Equal(user.Roles, tc.want) {
				t.Fatalf("Roles = %#v, want %#v", user.Roles, tc.want)
			}
		})
	}
}

func TestJWTAuth_RejectsEmptySubject(t *testing.T) {
	j := &JWTAuth{Secret: []byte("test-secret"), SigningMethod: jwt.SigningMethodHS256}
	token, err := j.Generate(jwt.MapClaims{"roles": []string{"admin"}}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}

	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer "+token)
	user, err := j.Authenticate(r)
	if err == nil || user != nil {
		t.Fatalf("JWT without sub authenticated as %+v", user)
	}
	if !errors.Is(err, errEmptySubject) {
		t.Fatalf("error = %v, want errEmptySubject", err)
	}
}

func TestBearerTokenFromRequest_WhitespaceOnlyToken(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.Header.Set("Authorization", "Bearer   ")

	if token, err := bearerTokenFromRequest(r); err == nil {
		t.Fatalf("whitespace-only bearer token accepted as %q", token)
	}
}
