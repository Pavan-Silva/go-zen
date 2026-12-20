package auth

import (
	jsonv1 "encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// defaultAuthHTTPClient is the shared HTTP client used by auth providers.
var defaultAuthHTTPClient = &http.Client{Timeout: 10 * time.Second}

// bearerTokenFromRequest extracts the Bearer token from the Authorization header.
// The auth-scheme is matched case-insensitively per RFC 7235 section 5.1
// (e.g. "Bearer", "bearer", and "BEARER" are all accepted).
func bearerTokenFromRequest(r *http.Request) (string, error) {
	ah := r.Header["Authorization"]
	if len(ah) == 0 {
		return "", errors.New("missing authorization header")
	}

	const scheme = "bearer "
	if len(ah[0]) > len(scheme) && strings.EqualFold(ah[0][:len(scheme)], scheme) {
		token := strings.TrimSpace(ah[0][len(scheme):])
		if token == "" {
			return "", errors.New("empty bearer token")
		}
		return token, nil
	}

	return "", errors.New("invalid authorization header format")
}

// validateHTTPEndpoint ensures an auth provider endpoint is configured as an
// absolute HTTP(S) URL before a request is attempted.
func validateHTTPEndpoint(field, endpoint string) error {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return fmt.Errorf("%s is not configured", field)
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s is not an absolute HTTP(S) URL", field)
	}
	return nil
}

// fetchJSON performs an HTTP request and decodes a 200 OK JSON response into out.
func fetchJSON(client *http.Client, req *http.Request, out any) (err error) {
	resp, err := client.Do(req)
	if err != nil {
		return err
	}

	defer func() {
		if closeErr := resp.Body.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("request failed with status %d", resp.StatusCode)
	}

	dec := jsontext.NewDecoder(resp.Body)
	return jsonv2.UnmarshalDecode(dec, out, jsonv1.DefaultOptionsV1())
}

var (
	errNilUser      = errors.New("auth: authentication produced a nil user")
	errEmptySubject = errors.New("auth: authentication produced an empty subject")
)

// userFromClaims maps JWT claims to a User using the optional claims function.
// A mapper that returns nil is an authentication failure, never an anonymous
// success.
func userFromClaims(claimsFunc func(jwt.MapClaims) *User, claims jwt.MapClaims) (*User, error) {
	var user *User
	if claimsFunc != nil {
		user = claimsFunc(claims)
	} else {
		user = defaultUserMapper(claims)
	}
	if user == nil {
		return nil, errNilUser
	}
	if user.ID == "" {
		return nil, errEmptySubject
	}
	return user, nil
}

// stringRoles converts a role claim into a compact []string role list,
// skipping non-string and empty entries instead of leaving empty holes that
// could match empty-role checks. It accepts JSON-decoded arrays ([]any),
// programmatic []string values, and a single string.
func stringRoles(claim any) []string {
	switch values := claim.(type) {
	case []any:
		roles := make([]string, 0, len(values))
		for _, v := range values {
			if s, ok := v.(string); ok && s != "" {
				roles = append(roles, s)
			}
		}
		return roles
	case []string:
		roles := make([]string, 0, len(values))
		for _, s := range values {
			if s != "" {
				roles = append(roles, s)
			}
		}
		return roles
	case string:
		if values == "" {
			return nil
		}
		return []string{values}
	default:
		return nil
	}
}
