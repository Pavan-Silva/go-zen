package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// OAuth2TokenInfo represents token information from introspection.
type OAuth2TokenInfo struct {
	Active    bool   `json:"active"`     // Whether the token is currently active.
	ClientID  string `json:"client_id"`  // Client identifier for the token.
	Subject   string `json:"sub"`        // Subject identifier (user ID).
	Username  string `json:"username"`   // Username associated with the token.
	Scope     string `json:"scope"`      // Space-separated list of scopes.
	TokenType string `json:"token_type"` // Type of token (e.g. "Bearer").
	ExpiresAt int64  `json:"exp"`        // Expiration timestamp (Unix epoch).
	IssuedAt  int64  `json:"iat"`        // Issuance timestamp (Unix epoch).
}

// OAuth2Auth implements OAuth2 token introspection authentication.
type OAuth2Auth struct {
	TokenIntrospectionEndpoint string       // URL of the OAuth2 token introspection endpoint.
	ClientID                   string       // Client ID for the introspection endpoint.
	ClientSecret               string       // Client secret for token introspection.
	HTTPClient                 *http.Client // HTTP client used for introspection requests.
	// ClaimsFunc optionally maps introspection claims to a User.
	ClaimsFunc func(claims jwt.MapClaims) *User
}

// Authenticate validates the access token using OAuth2 token introspection.
func (o *OAuth2Auth) Authenticate(r *http.Request) (*User, error) {
	if o == nil {
		return nil, errors.New("oauth2 auth is not configured")
	}
	if err := validateHTTPEndpoint("oauth2: introspection endpoint", o.TokenIntrospectionEndpoint); err != nil {
		return nil, err
	}

	client := o.HTTPClient
	if client == nil {
		client = defaultAuthHTTPClient
	}

	token, err := bearerTokenFromRequest(r)
	if err != nil {
		return nil, err
	}

	tokenInfo, err := o.introspectToken(r.Context(), client, token)
	if err != nil {
		return nil, fmt.Errorf("failed to introspect token: %w", err)
	}

	if !tokenInfo.Active {
		return nil, errors.New("token is not active")
	}

	// Check expiry. Zero means the provider omitted exp; negative values are
	// already in the past.
	if tokenInfo.ExpiresAt != 0 && time.Now().Unix() >= tokenInfo.ExpiresAt {
		return nil, errors.New("token has expired")
	}

	if strings.TrimSpace(tokenInfo.Subject) == "" {
		return nil, fmt.Errorf("oauth2: introspection response has an empty subject: %w", errEmptySubject)
	}

	claims := jwt.MapClaims{
		"sub":        tokenInfo.Subject,
		"client_id":  tokenInfo.ClientID,
		"username":   tokenInfo.Username,
		"scope":      tokenInfo.Scope,
		"token_type": tokenInfo.TokenType,
		"exp":        tokenInfo.ExpiresAt,
		"iat":        tokenInfo.IssuedAt,
	}

	return userFromClaims(o.ClaimsFunc, claims)
}

// introspectToken calls the OAuth2 token introspection endpoint.
func (o *OAuth2Auth) introspectToken(
	ctx context.Context,
	client *http.Client,
	token string,
) (info *OAuth2TokenInfo, err error) {
	data := url.Values{}
	data.Set("token", token)
	data.Set("token_type_hint", "access_token")

	req, err := http.NewRequestWithContext(ctx, "POST", o.TokenIntrospectionEndpoint, strings.NewReader(data.Encode()))
	if err != nil {
		return nil, err
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")

	if o.ClientID != "" && o.ClientSecret != "" {
		req.SetBasicAuth(o.ClientID, o.ClientSecret)
	}

	var tokenInfo OAuth2TokenInfo
	if err := fetchJSON(client, req, &tokenInfo); err != nil {
		return nil, err
	}

	return &tokenInfo, nil
}
