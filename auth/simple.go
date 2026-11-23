package auth

import (
	"errors"
	"fmt"
	"github.com/Pavan-Silva/go-zen/v2"
	"net/http"
)

// BasicAuth implements HTTP Basic Authentication.
type BasicAuth struct {
	Realm    string                                             // Optional realm sent in the WWW-Authenticate header.
	Validate func(username, password string) (*zen.User, error) // Function to validate credentials and return a User.
}

// Authenticate validates HTTP Basic Credentials.
func (b *BasicAuth) Authenticate(r *http.Request) (*zen.User, error) {
	if b == nil || b.Validate == nil {
		return nil, errors.New("basic auth validator is not configured")
	}

	username, password, ok := r.BasicAuth()
	if !ok {
		return nil, errors.New("missing basic auth")
	}

	return b.Validate(username, password)
}

// Challenge sets the WWW-Authenticate header for a 401 response per RFC 7617.
// The realm identifies the protection space; if empty, defaults to "restricted".
func (b *BasicAuth) Challenge(w http.ResponseWriter) {
	realm := b.Realm
	if realm == "" {
		realm = "restricted"
	}
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Basic realm=%q`, realm))
}

// APIKeyAuth implements API key authentication via header or query param.
type APIKeyAuth struct {
	HeaderName string                              // HTTP header name for the API key (e.g. "X-API-Key").
	QueryParam string                              // Query parameter name for the API key (e.g. "api_key").
	Validate   func(key string) (*zen.User, error) // Function to validate the API key and return a User.
}

// Authenticate validates the incoming token/key parameter.
func (a *APIKeyAuth) Authenticate(r *http.Request) (*zen.User, error) {
	if a == nil || a.Validate == nil {
		return nil, errors.New("api key validator is not configured")
	}

	var key string

	headerName := a.HeaderName
	if headerName == "" {
		headerName = "X-API-Key"
	}

	key = r.Header.Get(headerName)
	if key == "" && a.QueryParam != "" {
		key = r.URL.Query().Get(a.QueryParam)
	}

	if key == "" {
		return nil, errors.New("missing API key")
	}

	return a.Validate(key)
}
