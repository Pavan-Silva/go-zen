// Package openapi serves a swaggo-generated OpenAPI specification and the
// embedded Scalar documentation UI on a zen engine. Import it only when API
// docs are enabled; the core zen package has no dependency on swag.
package openapi

import (
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/internal/log"
	"github.com/Pavan-Silva/go-zen/v2/scalar"
	"github.com/swaggo/swag"
)

const (
	contentTypeJSON = "application/json"
	contentTypeHTML = "text/html; charset=utf-8"
)

// Config configures how the API documentation is served. The spec content
// comes from swag; everything about the API itself (title, version, security
// definitions) is declared with annotations in your code.
type Config struct {
	SpecPath         string         // Path to serve the generated spec JSON (default "/openapi.json").
	DocPath          string         // Path to serve the docs UI (default "/docs").
	DisableUI        bool           // When true, no documentation UI is served.
	SwagInstance     string         // Name of the registered swag instance (default swag.Name; matches "swag init --instanceName").
	SwaggerUIOptions map[string]any // Extra init options forwarded to Scalar.createApiReference (kept name for compatibility).
}

// OpenAPI serves a swaggo-generated OpenAPI specification and the embedded
// Scalar UI on a zen engine.
type OpenAPI struct {
	cfg      Config
	mu       sync.RWMutex
	specJSON []byte
}

// Enable mounts the generated API docs on r with default paths. The optional
// instance name selects a swag registration created with
// "swag init --instanceName <name>"; omit it for the default instance.
// Use New and RegisterRoutes when you need custom paths or UI options.
func Enable(r *zen.Engine, instance ...string) *OpenAPI {
	cfg := Config{}
	if len(instance) > 0 {
		cfg.SwagInstance = instance[0]
	}
	o := New(cfg)
	o.RegisterRoutes(&r.RouterGroup)
	return o
}

// New creates an OpenAPI adapter with the given configuration.
func New(cfg Config) *OpenAPI {
	if cfg.SpecPath == "" {
		cfg.SpecPath = "/openapi.json"
	}

	if cfg.DocPath == "" {
		cfg.DocPath = "/docs"
	}

	if cfg.SwagInstance == "" {
		cfg.SwagInstance = swag.Name
	}

	return &OpenAPI{cfg: cfg}
}

// SpecJSON returns the generated OpenAPI specification as JSON bytes. The
// document is produced once by the registered swag instance and cached; an
// error is returned when no swag documentation has been registered under the
// configured instance name.
func (o *OpenAPI) SpecJSON() ([]byte, error) {
	o.mu.RLock()
	cached := o.specJSON
	o.mu.RUnlock()
	if cached != nil {
		return cached, nil
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.specJSON != nil {
		return o.specJSON, nil
	}

	doc, err := swag.ReadDoc(o.cfg.SwagInstance)
	if err != nil {
		log.Error("openapi: %v - import your generated docs package (e.g. `_ \"myapp/docs\"`) or run `swag init`", err)
		return nil, fmt.Errorf("openapi: %w", err)
	}

	b := []byte(doc)
	o.specJSON = b
	return b, nil
}

// writeSpec serves the OpenAPI spec JSON on w.
func (o *OpenAPI) writeSpec(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", contentTypeJSON)

	data, err := o.SpecJSON()
	if err != nil {
		w.WriteHeader(http.StatusServiceUnavailable)
		body, marshalErr := json.Marshal(map[string]string{"error": err.Error()})
		if marshalErr != nil {
			_, _ = w.Write([]byte(`{"error":"unavailable"}`))
			return
		}
		_, _ = w.Write(body)
		return
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

// writeDoc serves the documentation UI HTML on w, or 404 when DisableUI is set.
func (o *OpenAPI) writeDoc(w http.ResponseWriter, specPath, assetsPath string) {
	if o.cfg.DisableUI {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	w.Header().Set("Content-Type", contentTypeHTML)
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(scalar.UIHTML(specPath, assetsPath, o.cfg.SwaggerUIOptions)))
}

// SpecHandler returns an http.Handler that serves /openapi.json.
func (o *OpenAPI) SpecHandler() http.Handler {
	return http.HandlerFunc(o.writeSpec)
}

// DocHandler returns an http.Handler that serves the API documentation UI.
// Returns a 404 handler when DisableUI is true.
func (o *OpenAPI) DocHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		o.writeDoc(w, o.cfg.SpecPath, "/openapi/ui/")
	})
}

// RegisterRoutes mounts the spec endpoint and, unless DisableUI is set, the
// docs UI and its embedded assets on the given router group. Pass a subgroup
// to mount under a prefix, or the engine's root group:
//
//	openapi.Enable(r)                       // engine, default paths
//	openapi.New(cfg).RegisterRoutes(myGroup) // subgroup, custom paths
//
// The spec URL and asset URLs rendered into the UI include the group prefix,
// so subgroup mounts work without extra configuration.
func (o *OpenAPI) RegisterRoutes(r *zen.RouterGroup) {
	prefix := r.Prefix()
	specPath := joinPath(prefix, o.cfg.SpecPath)
	assetsPath := joinPath(prefix, "/openapi/ui") + "/"

	r.GET(o.cfg.SpecPath, func(c zen.Ctx) error {
		o.writeSpec(c.Response, c.Request)
		return nil
	})

	if !o.cfg.DisableUI {
		r.GET(o.cfg.DocPath, func(c zen.Ctx) error {
			o.writeDoc(c.Response, specPath, assetsPath)
			return nil
		})

		assets := http.StripPrefix(assetsPath, http.FileServer(scalar.Assets()))
		r.GET("/openapi/ui/{path...}", func(c zen.Ctx) error {
			assets.ServeHTTP(c.Response, c.Request)
			return nil
		})
	}
}

// joinPath joins a group prefix with a configured path.
func joinPath(prefix, path string) string {
	path = "/" + strings.TrimPrefix(path, "/")
	if prefix == "" {
		return path
	}
	return strings.TrimSuffix(prefix, "/") + path
}
