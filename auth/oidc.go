package auth

import (
	"context"
	"errors"
	"fmt"
	"maps"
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
var ErrOIDCSigningMethodsNotConfigured = errors.New(
	"oidc: SkipTokenVerification is false but no SigningMethods are configured",
)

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
	Issuer   string // OIDC issuer URL.
	ClientID string // Client ID for the application.
	// UserInfoEndpoint is the userinfo URL. When empty, it defaults to the
	// issuer plus "/oauth2/v2/userinfo", which is provider-specific.
	UserInfoEndpoint string       // Userinfo endpoint.
	HTTPClient       *http.Client // HTTP client for userinfo requests.
	// ClaimsFunc optionally maps JWT claims to a User struct.
	ClaimsFunc func(claims jwt.MapClaims) *User
	// SkipTokenVerification skips JWT signature verification for opaque tokens.
	SkipTokenVerification bool
	// KeyFunc is required when SkipTokenVerification is false.
	KeyFunc jwt.Keyfunc
	// SigningMethods is an allowlist such as []string{"RS256"}; it is required
	// when SkipTokenVerification is false.
	SigningMethods []string
}

// Authenticate validates the access token by calling the userinfo endpoint.
func (o *OIDCAuth) Authenticate(r *http.Request) (*User, error) {
	if o == nil {
		return nil, errors.New("oidc auth is not configured")
	}

	client := o.HTTPClient
	if client == nil {
		client = defaultAuthHTTPClient
	}

	userInfoEndpoint := o.UserInfoEndpoint
	if userInfoEndpoint == "" && o.Issuer != "" {
		userInfoEndpoint = strings.TrimRight(o.Issuer, "/") + "/oauth2/v2/userinfo"
	}

	token, err := bearerTokenFromRequest(r)
	if err != nil {
		return nil, err
	}

	var verifiedClaims jwt.MapClaims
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

		opts := []jwt.ParserOption{
			jwt.WithValidMethods(o.SigningMethods),
			jwt.WithExpirationRequired(),
		}
		if o.ClientID != "" {
			opts = append(opts, jwt.WithAudience(o.ClientID))
		}
		if o.Issuer != "" {
			opts = append(opts, jwt.WithIssuer(o.Issuer))
		}

		parsed, err := jwt.ParseWithClaims(token, jwt.MapClaims{}, o.KeyFunc, opts...)
		if err != nil || parsed == nil || !parsed.Valid {
			if err != nil {
				return nil, fmt.Errorf("access token verification failed: %w", err)
			}
			return nil, errors.New("access token is invalid")
		}
		claims, ok := parsed.Claims.(jwt.MapClaims)
		if !ok {
			return nil, errors.New("access token claims are invalid")
		}
		verifiedClaims = maps.Clone(claims)
	}

	if err := validateHTTPEndpoint("oidc: userinfo endpoint", userInfoEndpoint); err != nil {
		return nil, err
	}

	userInfo, err := o.getUserInfo(r.Context(), client, token, userInfoEndpoint)
	if err != nil {
		return nil, fmt.Errorf("failed to get user info: %w", err)
	}

	if strings.TrimSpace(userInfo.Sub) == "" {
		return nil, fmt.Errorf("oidc: userinfo response has an empty subject: %w", errEmptySubject)
	}

	if rawSub, ok := verifiedClaims["sub"]; ok {
		tokenSub, ok := rawSub.(string)
		if !ok || strings.TrimSpace(tokenSub) == "" {
			return nil, fmt.Errorf("oidc: access token has an invalid subject: %w", errEmptySubject)
		}
		if tokenSub != userInfo.Sub {
			return nil, errors.New("oidc: userinfo subject does not match access token subject")
		}
	}

	claims := make(jwt.MapClaims, len(verifiedClaims)+10)
	maps.Copy(claims, verifiedClaims)
	claims["sub"] = userInfo.Sub
	claims["name"] = userInfo.Name
	claims["preferred_username"] = userInfo.PreferredUsername
	claims["email"] = userInfo.Email
	claims["email_verified"] = userInfo.EmailVerified
	claims["given_name"] = userInfo.GivenName
	claims["family_name"] = userInfo.FamilyName
	claims["picture"] = userInfo.Picture
	claims["locale"] = userInfo.Locale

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
