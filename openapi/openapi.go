// Package openapi serves a swaggo-generated Swagger 2.0 specification — the
// format swag emits, not an OpenAPI 3 document — and the embedded Scalar
// documentation UI on a zen engine. Import it only when API docs are enabled;
// the core zen package has no dependency on swag.
package openapi

import (
	"bytes"
	json "encoding/json/v2"
	"fmt"
	"maps"
	"net/http"
	"path"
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
	assetsRoute     = "/openapi/ui"
)

// Config configures how the API documentation is served. The spec content
// comes from swag (Swagger 2.0); everything about the API itself (title,
// version, security definitions) is declared with annotations in your code.
type Config struct {
	SpecPath  string // Path to serve the generated Swagger 2.0 document (default "/openapi.json").
	DocPath   string // Path to serve the docs UI (default "/docs").
	DisableUI bool   // When true, no documentation UI is served.
	// SwagInstance names the registered swag instance. It defaults to swag.Name
	// and matches "swag init --instanceName".
	SwagInstance string
	UIOptions    map[string]any // Options passed to the Scalar UI initializer (rendered into the HTML page).
}

// OpenAPI serves a swaggo-generated Swagger 2.0 specification and the embedded
// Scalar UI on a zen engine.
type OpenAPI struct {
	cfg Config
	mu  sync.RWMutex
	// specJSON is cached once the registered swag instance has been read.
	specJSON []byte
	// specURL and assetsURL are the URLs rendered into the docs HTML. They are
	// resolved by New (no prefix) and updated by Install (group prefix).
	specURL   string
	assetsURL string
}

var _ zen.Installer = (*OpenAPI)(nil)

// New creates an OpenAPI installer with the given configuration. At most one
// Config may be passed; more than one is a misconfiguration and panics.
func New(cfg ...Config) *OpenAPI {
	if len(cfg) > 1 {
		panic("openapi: New accepts at most one Config")
	}

	c := Config{}
	if len(cfg) > 0 {
		c = cfg[0]
	}
	if c.SpecPath == "" {
		c.SpecPath = "/openapi.json"
	}
	if c.DocPath == "" {
		c.DocPath = "/docs"
	}
	if c.SwagInstance == "" {
		c.SwagInstance = swag.Name
	}
	c.UIOptions = maps.Clone(c.UIOptions)

	o := &OpenAPI{cfg: c}
	o.specURL, o.assetsURL = o.paths("")
	return o
}

// paths computes the same public spec and asset URLs Install uses for a group
// prefix. Both always start with "/".
func (o *OpenAPI) paths(prefix string) (specPath, assetsPath string) {
	return joinPath(prefix, o.cfg.SpecPath), joinPath(prefix, assetsRoute) + "/"
}

// setPaths records the URLs for the group Install is mounting on.
func (o *OpenAPI) setPaths(prefix string) {
	specPath, assetsPath := o.paths(prefix)
	o.mu.Lock()
	o.specURL, o.assetsURL = specPath, assetsPath
	o.mu.Unlock()
}

// urls returns the URLs most recently resolved by New or Install.
func (o *OpenAPI) urls() (specPath, assetsPath string) {
	o.mu.RLock()
	defer o.mu.RUnlock()
	return o.specURL, o.assetsURL
}

// SpecJSON returns the generated Swagger 2.0 specification as JSON bytes. The
// document is produced once by the registered swag instance and cached; an
// error is returned when no swag documentation has been registered under the
// configured instance name. Every call returns its own copy, so mutating the
// result cannot corrupt the cache or later responses.
func (o *OpenAPI) SpecJSON() ([]byte, error) {
	o.mu.RLock()
	cached := o.specJSON
	o.mu.RUnlock()
	if cached != nil {
		return bytes.Clone(cached), nil
	}

	o.mu.Lock()
	defer o.mu.Unlock()
	if o.specJSON != nil {
		return bytes.Clone(o.specJSON), nil
	}

	doc, err := swag.ReadDoc(o.cfg.SwagInstance)
	if err != nil {
		log.Error("openapi: %v - import your generated docs package (e.g. `_ \"myapp/docs\"`) or run `swag init`", err)
		return nil, fmt.Errorf("openapi: %w", err)
	}

	o.specJSON = []byte(doc)
	return bytes.Clone(o.specJSON), nil
}

// writeSpec serves the generated Swagger 2.0 document on w.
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
	_, _ = w.Write([]byte(scalar.UIHTML(specPath, assetsPath, o.cfg.UIOptions)))
}

// SpecHandler returns an http.Handler that serves the configured spec path.
// Install mounts it on its group at cfg.SpecPath; the group prefix is prepended
// by RouterGroup.
func (o *OpenAPI) SpecHandler() http.Handler {
	return http.HandlerFunc(o.writeSpec)
}

// DocHandler returns an http.Handler that serves the API documentation UI.
// The rendered spec and asset URLs use the prefix from the most recent
// Install, or the unprefixed defaults when no group has installed it. Returns
// a 404 handler when DisableUI is true.
func (o *OpenAPI) DocHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		specPath, assetsPath := o.urls()
		o.writeDoc(w, specPath, assetsPath)
	})
}

// AssetsHandler returns an http.Handler that serves the embedded UI assets at
// the asset URL resolved by the most recent Install (or the default). The URL
// is resolved per request so handlers obtained before Install use the right
// prefix.
func (o *OpenAPI) AssetsHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, assetsPath := o.urls()
		serveAssets(w, r, assetsPath)
	})
}

// serveAssets serves the embedded UI assets below assetsPath except the raw
// index.html template and directory listings. The docs endpoint renders the
// template instead.
func serveAssets(w http.ResponseWriter, r *http.Request, assetsPath string) {
	if !strings.HasPrefix(r.URL.Path, assetsPath) {
		http.NotFound(w, r)
		return
	}
	rel := strings.TrimPrefix(r.URL.Path, assetsPath)
	clean := path.Clean("/" + rel)
	if clean == "/" || clean == "/index.html" {
		http.NotFound(w, r)
		return
	}
	http.StripPrefix(assetsPath, http.FileServer(scalar.Assets())).ServeHTTP(w, r)
}

// Install mounts the spec, docs, and asset endpoints on g. Rendered spec and
// asset URLs include g's prefix. Each installed group keeps its own URLs even
// when the same OpenAPI value is installed on multiple groups.
func (o *OpenAPI) Install(g *zen.RouterGroup) {
	prefix := g.Prefix()
	o.setPaths(prefix)
	specPath, assetsPath := o.paths(prefix)

	g.GET(o.cfg.SpecPath, zen.FromHTTPHandler(o.SpecHandler()))

	if !o.cfg.DisableUI {
		g.GET(o.cfg.DocPath, zen.FromHTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			o.writeDoc(w, specPath, assetsPath)
		})))
		g.GET(assetsRoute+"/{path...}", zen.FromHTTPHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			serveAssets(w, r, assetsPath)
		})))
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
