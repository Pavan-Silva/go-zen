package auth

import (
	"errors"
	"fmt"
	"net/http"
)

// BasicAuth implements HTTP Basic Authentication.
type BasicAuth struct {
	Realm    string                                         // Optional realm sent in the WWW-Authenticate header.
	Validate func(username, password string) (*User, error) // Function to validate credentials and return a User.
}

// Authenticate validates HTTP Basic Credentials.
func (b *BasicAuth) Authenticate(r *http.Request) (*User, error) {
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
	realm := "restricted"
	if b != nil && b.Realm != "" {
		realm = b.Realm
	}
	w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Basic realm=%q`, realm))
}

// APIKeyAuth implements API key authentication via HTTP header. Reading the
// key from the query string is opt-in because URLs are routinely recorded in
// server logs, browser history, proxies, and Referer headers; a leaked key can
// then be replayed. Prefer HeaderName and enable AllowQueryToken only when a
// client cannot set headers (for example, a plain <img> or <script> tag).
type APIKeyAuth struct {
	HeaderName string // HTTP header name for the API key (e.g. "X-API-Key").

	QueryParam      string                          // Query parameter name for the API key, used only when AllowQueryToken is true.
	AllowQueryToken bool                            // Explicit opt-in to accept the key from QueryParam; false by default.
	Validate        func(key string) (*User, error) // Function to validate the API key and return a User.
}

// Authenticate validates the incoming token/key parameter.
func (a *APIKeyAuth) Authenticate(r *http.Request) (*User, error) {
	if a == nil || a.Validate == nil {
		return nil, errors.New("api key validator is not configured")
	}

	var key string

	headerName := a.HeaderName
	if headerName == "" {
		headerName = "X-API-Key"
	}

	key = r.Header.Get(headerName)
	if key == "" && a.AllowQueryToken && a.QueryParam != "" {
		key = r.URL.Query().Get(a.QueryParam)
	}

	if key == "" {
		return nil, errors.New("missing API key")
	}

	return a.Validate(key)
}
