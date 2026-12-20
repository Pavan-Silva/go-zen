// Package auth provides identity, authentication middleware, and providers
// (JWT, OAuth2, OIDC, Basic, API key, session). Each provider
// implements Authenticator and returns *User values; authorization is
// resolved through the standalone rbac package.
package auth

import (
	"errors"
	"fmt"
	"maps"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// JWTAuth implements JWT token authentication. The Secret and SigningMethod
// fields are the single source of truth used both to verify incoming tokens
// (Authenticate) and to issue new ones (Generate).
type JWTAuth struct {
	Secret []byte // Secret key used to verify token signatures.
	// SigningMethod is the expected HMAC method, such as jwt.SigningMethodHS256.
	// RSA and EC methods are not supported because the key is []byte.
	SigningMethod jwt.SigningMethod
	ClaimsFunc    func(claims jwt.MapClaims) *User // Optional function to map JWT claims to a User pointer.
}

// validate reports whether the adapter carries the minimum configuration
// required to issue or verify tokens.
func (j *JWTAuth) validate() error {
	if j == nil {
		return errors.New("jwt auth is not configured")
	}

	if j.SigningMethod == nil {
		return errors.New("jwt signing method is not configured")
	}

	if !strings.HasPrefix(j.SigningMethod.Alg(), "HS") {
		return fmt.Errorf("jwt signing method %q is not supported: expected an HMAC (HS*) method", j.SigningMethod.Alg())
	}

	if len(j.Secret) == 0 {
		return errors.New("jwt secret is not configured")
	}

	return nil
}

// Authenticate extracts and validates a JWT token from the request.
func (j *JWTAuth) Authenticate(r *http.Request) (*User, error) {
	if err := j.validate(); err != nil {
		return nil, err
	}

	tokenString, err := bearerTokenFromRequest(r)
	if err != nil {
		return nil, err
	}

	token, err := jwt.Parse(tokenString, j.keyFunc, jwt.WithExpirationRequired())

	if err != nil {
		return nil, err
	}

	if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
		return userFromClaims(j.ClaimsFunc, claims)
	}

	return nil, errors.New("invalid token")
}

// Generate creates a signed JWT containing the given claims, using the
// adapter's Secret and SigningMethod. The caller's map is not modified; iat
// and exp are derived from expiry on the copy, overwriting any same-named
// claims passed in.
func (j *JWTAuth) Generate(claims jwt.MapClaims, expiry time.Duration) (string, error) {
	if err := j.validate(); err != nil {
		return "", err
	}
	if expiry <= 0 {
		return "", errors.New("jwt expiry must be positive")
	}

	now := time.Now()

	// Copy claims to avoid modifying the caller's map
	claimsCopy := make(jwt.MapClaims, len(claims)+2)
	maps.Copy(claimsCopy, claims)

	claimsCopy["iat"] = now.Unix()
	claimsCopy["exp"] = now.Add(expiry).Unix()

	token := jwt.NewWithClaims(j.SigningMethod, claimsCopy)
	return token.SignedString(j.Secret)
}

// Parse verifies a token string using the adapter's Secret and SigningMethod
// and returns the claims.
func (j *JWTAuth) Parse(tokenString string) (jwt.MapClaims, error) {
	if err := j.validate(); err != nil {
		return nil, err
	}

	claims := jwt.MapClaims{}

	token, err := jwt.ParseWithClaims(tokenString, &claims, j.keyFunc, jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}

	if !token.Valid {
		return nil, errors.New("invalid token")
	}

	return claims, nil
}

// keyFunc returns the signing key for the configured algorithm, rejecting
// tokens that attempt to switch to a different signing method (the algorithm
// confusion attack).
func (j *JWTAuth) keyFunc(token *jwt.Token) (any, error) {
	if token.Method.Alg() != j.SigningMethod.Alg() {
		return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
	}
	return j.Secret, nil
}

// defaultUserMapper constructs a User from JWT claims. The "roles" claim
// (array or single name) or the "role" claim (single name) populates User.Roles; "scope" and
// "authorities" claims are kept in User.Claims for business logic and are not
// used for authorization (permissions are defined via an rbac.Authorizer).
func defaultUserMapper(claims jwt.MapClaims) *User {
	user := &User{
		Claims: claims,
	}

	if sub, ok := claims["sub"].(string); ok {
		user.ID = sub
	}

	if username, ok := claims["username"].(string); ok {
		user.Username = username
	} else if name, ok := claims["name"].(string); ok {
		user.Username = name
	}

	if user.Username == "" {
		user.Username = user.ID
	}

	if roles, ok := claims["roles"]; ok {
		user.Roles = stringRoles(roles)
	} else if role, ok := claims["role"]; ok {
		user.Roles = stringRoles(role)
	}

	return user
}
