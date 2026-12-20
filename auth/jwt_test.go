package auth

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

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

func TestJWTAuth_RequiresValidExpiration(t *testing.T) {
	cfg := &JWTAuth{
		Secret:        []byte("test-secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}
	sign := func(claims jwt.MapClaims) string {
		t.Helper()
		token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(cfg.Secret)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}

	for name, token := range map[string]string{
		"missing exp": sign(jwt.MapClaims{"sub": "user-1"}),
		"expired exp": sign(jwt.MapClaims{"sub": "user-1", "exp": time.Now().Add(-time.Hour).Unix()}),
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := cfg.Parse(token); err == nil {
				t.Fatal("Parse accepted token without a valid exp")
			}
			r := httptest.NewRequest("GET", "/", nil)
			r.Header.Set("Authorization", "Bearer "+token)
			if _, err := cfg.Authenticate(r); err == nil {
				t.Fatal("Authenticate accepted token without a valid exp")
			}
		})
	}

	valid := sign(jwt.MapClaims{"sub": "user-1", "exp": time.Now().Add(time.Hour).Unix()})
	if _, err := cfg.Parse(valid); err != nil {
		t.Fatalf("Parse rejected valid token: %v", err)
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("Authorization", "Bearer "+valid)
	if _, err := cfg.Authenticate(r); err != nil {
		t.Fatalf("Authenticate rejected valid token: %v", err)
	}
}

func TestJWTAuth_GenerateRejectsNonPositiveExpiry(t *testing.T) {
	cfg := &JWTAuth{
		Secret:        []byte("test-secret"),
		SigningMethod: jwt.SigningMethodHS256,
	}

	for _, expiry := range []time.Duration{0, -time.Second} {
		if _, err := cfg.Generate(jwt.MapClaims{"sub": "user-1"}, expiry); err == nil {
			t.Fatalf("Generate accepted expiry %v", expiry)
		}
	}
}
