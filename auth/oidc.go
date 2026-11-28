package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

// ErrOIDCKeyFuncNotConfigured is returned when SkipTokenVerification is false
// but no KeyFunc has been configured to verify access token signatures.
var ErrOIDCKeyFuncNotConfigured = errors.New("oidc: SkipTokenVerification is false but no KeyFunc is configured; " +
	"set SkipTokenVerification=true to use opaque tokens or provide KeyFunc")

// ErrOIDCSigningMethodsNotConfigured is returned when token verification is
// enabled without an explicit allowlist of accepted signing algorithms.
var ErrOIDCSigningMethodsNotConfigured = errors.New("oidc: SkipTokenVerification is false but no SigningMethods are configured")

// OIDCUserInfo represents the user information returned by the userinfo endpoint.
type OIDCUserInfo struct {
	Sub               string `json:"sub"`                // Subject identifier (unique user ID).
	Name              string `json:"name"`               // Full display name of the user.
	PreferredUsername string `json:"preferred_username"` // Preferred username.
	Email             string `json:"email"`              // Email address.
	EmailVerified     bool   `json:"email_verified"`     // Whether the email has been verified.
	GivenName         string `json:"given_name"`         // Given (first) name.
	FamilyName        string `json:"family_name"`        // Family (last) name.
	Picture           string `json:"picture"`            // URL of the user's profile picture.
	Locale            string `json:"locale"`             // User's locale (e.g. "en-US").
}

// OIDCAuth implements OIDC authentication using access tokens. Set
// UserInfoEndpoint explicitly for providers that use /userinfo rather than the
// provider-specific default.
type OIDCAuth struct {
	Issuer                string                           // OIDC issuer URL.
	ClientID              string                           // Client ID for the application.
	UserInfoEndpoint      string                           // Userinfo endpoint (provider-specific default: issuer + "/oauth2/v2/userinfo").
	HTTPClient            *http.Client                     // HTTP client for userinfo requests.
	ClaimsFunc            func(claims jwt.MapClaims) *User // Optional function to map JWT claims to a User struct.
	SkipTokenVerification bool                             // True to skip JWT signature verification of the access token.
	KeyFunc               jwt.Keyfunc                      // Verification key; required if SkipTokenVerification is false.
	SigningMethods        []string                         // Allowed token signing algorithms (e.g. []string{"RS256"}); required if SkipTokenVerification is false.
}

// Authenticate validates the access token by calling the userinfo endpoint.
func (o *OIDCAuth) Authenticate(r *http.Request) (*User, error) {
	if o == nil {
		return nil, fmt.Errorf("oidc auth is not configured")
	}

	client := o.HTTPClient
	if client == nil {
		client = defaultAuthHTTPClient
	}

	userInfoEndpoint := o.UserInfoEndpoint
	if userInfoEndpoint == "" {
		userInfoEndpoint = o.Issuer + "/oauth2/v2/userinfo"
	}

	token, err := bearerTokenFromRequest(r)
	if err != nil {
		return nil, err
	}

	if !o.SkipTokenVerification {
		if len(o.SigningMethods) == 0 {
			return nil, ErrOIDCSigningMethodsNotConfigured
		}
		for _, method := range o.SigningMethods {
			if method == jwt.SigningMethodNone.Alg() {
				return nil, errors.New("oidc: signing method \"none\" is not allowed")
			}
		}
		if o.KeyFunc == nil {
			return nil, ErrOIDCKeyFuncNotConfigured
		}

		opts := []jwt.ParserOption{jwt.WithValidMethods(o.SigningMethods)}
		if o.ClientID != "" {
			opts = append(opts, jwt.WithAudience(o.ClientID))
		}
		if o.Issuer != "" {
			opts = append(opts, jwt.WithIssuer(o.Issuer))
		}

		parsed, err := jwt.Parse(token, o.KeyFunc, opts...)
		if err != nil || parsed == nil || !parsed.Valid {
			if err != nil {
				return nil, fmt.Errorf("access token verification failed: %w", err)
			}
			return nil, errors.New("access token is invalid")
		}
	}

	userInfo, err := o.getUserInfo(r.Context(), client, token, userInfoEndpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	if strings.TrimSpace(userInfo.Sub) == "" {
		return nil, fmt.Errorf("oidc: userinfo response has an empty subject: %w", errEmptySubject)
	}

	claims := jwt.MapClaims{
		"sub":                userInfo.Sub,
		"name":               userInfo.Name,
		"preferred_username": userInfo.PreferredUsername,
		"email":              userInfo.Email,
		"email_verified":     userInfo.EmailVerified,
		"given_name":         userInfo.GivenName,
		"family_name":        userInfo.FamilyName,
		"picture":            userInfo.Picture,
		"locale":             userInfo.Locale,
	}

	return userFromClaims(o.ClaimsFunc, claims)
}

// getUserInfo calls the OIDC userinfo endpoint with the access token.
func (o *OIDCAuth) getUserInfo(
	ctx context.Context,
	client *http.Client,
	token string,
	endpoint string,
) (info *OIDCUserInfo, err error) {
	req, err := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")

	var userInfo OIDCUserInfo
	if err := fetchJSON(client, req, &userInfo); err != nil {
		return nil, err
	}

	return &userInfo, nil
}
