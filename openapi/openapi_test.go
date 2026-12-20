package openapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/swaggo/swag"
)

// fakeSwag implements swag.Swagger with a canned document. A unique instance
// name is required per test because swag.Register panics on duplicates.
type fakeSwag struct {
	doc string
}

func (f fakeSwag) ReadDoc() string { return f.doc }

func registerFakeSwag(t *testing.T, doc string) string {
	t.Helper()
	name := "test-" + t.Name()
	swag.Register(name, fakeSwag{doc: doc})
	return name
}

const openapiSampleSpec = `{
  "swagger": "2.0",
  "info": {"title": "Test API", "version": "1.0.0"},
  "paths": {"/users/{id}": {"get": {"summary": "Get user"}}}
}`

func TestNew(t *testing.T) {
	doc := New(Config{})
	if doc.cfg.SpecPath != "/openapi.json" {
		t.Fatalf("expected default spec path /openapi.json, got %s", doc.cfg.SpecPath)
	}
	if doc.cfg.DocPath != "/docs" {
		t.Fatalf("expected default doc path /docs, got %s", doc.cfg.DocPath)
	}
	if doc.cfg.SwagInstance != swag.Name {
		t.Fatalf("expected default swag instance %q, got %q", swag.Name, doc.cfg.SwagInstance)
	}
	defaults := New().cfg
	if defaults.SpecPath != doc.cfg.SpecPath ||
		defaults.DocPath != doc.cfg.DocPath ||
		defaults.SwagInstance != doc.cfg.SwagInstance {
		t.Fatalf("New() defaults = %+v, want %+v", defaults, doc.cfg)
	}
}

func TestConfigCustomPaths(t *testing.T) {
	doc := New(Config{SpecPath: "/api/openapi.json", DocPath: "/api/docs"})
	if doc.cfg.SpecPath != "/api/openapi.json" {
		t.Fatalf("expected /api/openapi.json, got %s", doc.cfg.SpecPath)
	}
	if doc.cfg.DocPath != "/api/docs" {
		t.Fatalf("expected /api/docs, got %s", doc.cfg.DocPath)
	}
}

func TestSpecJSON(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})

	data, err := doc.SpecJSON()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var spec map[string]any
	if err := json.Unmarshal(data, &spec); err != nil {
		t.Fatalf("failed to unmarshal spec: %v", err)
	}
	if spec["swagger"] != "2.0" {
		t.Fatalf("expected swagger 2.0 document, got %v", spec["swagger"])
	}

	// Cached value is identical, but callers get their own byte slice.
	again, err := doc.SpecJSON()
	if err != nil {
		t.Fatalf("second SpecJSON error: %v", err)
	}
	if string(data) != string(again) {
		t.Fatalf("cached spec changed: %s", again)
	}
	if &data[0] == &again[0] {
		t.Fatal("SpecJSON must not expose the cached backing array")
	}
}

// Mutating a returned document must not affect later calls or HTTP responses.
func TestSpecJSONReturnsCopy(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})

	first, err := doc.SpecJSON()
	if err != nil {
		t.Fatal(err)
	}
	first[0] = 'X'

	second, err := doc.SpecJSON()
	if err != nil {
		t.Fatal(err)
	}
	if string(second) != openapiSampleSpec {
		t.Fatalf("cached spec was mutated: %s", second)
	}

	handler := doc.SpecHandler()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if w.Body.String() != openapiSampleSpec {
		t.Fatalf("served spec was mutated: %s", w.Body.String())
	}
}

func TestNewPanicsOnMultipleConfigs(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New should panic on more than one Config")
		}
	}()
	New(Config{}, Config{})
}

func TestSpecJSONMissingRegistration(t *testing.T) {
	doc := New(Config{SwagInstance: "does-not-exist-" + t.Name()})
	if _, err := doc.SpecJSON(); err == nil {
		t.Fatal("expected error when no swag documentation is registered")
	}
}

func TestWriteSpecUnavailable(t *testing.T) {
	doc := New(Config{SwagInstance: "missing-" + t.Name()})
	handler := doc.SpecHandler()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	handler.ServeHTTP(w, r)

	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("expected 503 when spec unavailable, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json error body, got %s", ct)
	}
}

func TestWriteSpec(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})
	handler := doc.SpecHandler()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	handler.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("expected application/json, got %s", ct)
	}

	var spec map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatalf("invalid json: %v", err)
	}
}

func TestDocHandler(t *testing.T) {
	doc := New(Config{})
	handler := doc.DocHandler()

	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/docs", nil)
	handler.ServeHTTP(w, r)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("expected text/html, got %s", ct)
	}
	body := w.Body.String()
	if len(body) == 0 {
		t.Fatal("expected non-empty body")
	}
}

func TestDocDisabled(t *testing.T) {
	doc := New(Config{SpecPath: "/spec.json", DisableUI: true, SwagInstance: registerFakeSwag(t, openapiSampleSpec)})
	e := zen.New(":0")
	e.Install(doc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/spec.json", nil)
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from spec, got %d", rec.Code)
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/docs", nil)
	e.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when UI disabled, got %d", rec2.Code)
	}
}

func TestInstallRoutes(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})

	e := zen.New(":0")
	e.Install(doc)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/openapi.json", nil)
	e.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 from spec endpoint, got %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"swagger"`) {
		t.Fatalf("expected generated spec body, got %s", rec.Body.String())
	}

	rec2 := httptest.NewRecorder()
	req2 := httptest.NewRequest(http.MethodGet, "/docs", nil)
	e.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusOK {
		t.Fatalf("expected 200 from doc endpoint, got %d", rec2.Code)
	}
}

// Install, DocHandler, and AssetsHandler must all agree on the group prefix.
func TestDocHandlerUsesInstallPrefixAndUIOptions(t *testing.T) {
	doc := New(Config{
		SwagInstance: registerFakeSwag(t, openapiSampleSpec),
		UIOptions:    map[string]any{"theme": "purple", "hideModels": true},
	})
	e := zen.New(":0")
	e.Group("/api").Install(doc)

	for _, want := range []string{
		`url: "/api/openapi.json"`,
		`src="/api/openapi/ui/scalar.js"`,
		`"hideModels": true`,
		`"theme": "purple"`,
	} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("installed docs HTML missing %q: %s", want, rec.Body.String())
		}
	}

	// The exported handler renders the same prefixed URLs after Install.
	w := httptest.NewRecorder()
	doc.DocHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
	for _, want := range []string{`url: "/api/openapi.json"`, `src="/api/openapi/ui/scalar.js"`, `"theme": "purple"`} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("DocHandler HTML missing %q: %s", want, w.Body.String())
		}
	}

	asset := httptest.NewRecorder()
	e.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, "/api/openapi/ui/scalar.js", nil))
	if asset.Code != http.StatusOK {
		t.Errorf("prefixed asset = %d, want 200", asset.Code)
	}
}

func TestInstallMultipleGroupsKeepOwnURLs(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})
	e := zen.New(":0")
	e.Group("/api").Install(doc)
	e.Group("/admin").Install(doc)

	for _, tc := range []struct {
		group string
	}{
		{"/api"},
		{"/admin"},
	} {
		docs := httptest.NewRecorder()
		e.ServeHTTP(docs, httptest.NewRequest(http.MethodGet, tc.group+"/docs", nil))
		if docs.Code != http.StatusOK {
			t.Fatalf("%s docs status = %d, want 200", tc.group, docs.Code)
		}
		for _, want := range []string{
			`url: "` + tc.group + `/openapi.json"`,
			`src="` + tc.group + `/openapi/ui/scalar.js"`,
		} {
			if !strings.Contains(docs.Body.String(), want) {
				t.Errorf("%s docs missing %q", tc.group, want)
			}
		}
		asset := httptest.NewRecorder()
		e.ServeHTTP(asset, httptest.NewRequest(http.MethodGet, tc.group+"/openapi/ui/scalar.js", nil))
		if asset.Code != http.StatusOK {
			t.Errorf("%s asset status = %d, want 200", tc.group, asset.Code)
		}
	}
}

func TestAssetsHandlerHidesRawTemplate(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})
	e := zen.New(":0")
	e.Group("/api").Install(doc)

	for _, path := range []string{
		"/api/openapi/ui/",
		"/api/openapi/ui/index.html",
	} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s status = %d, want 404 (raw UI template must not be served)", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "%[1]s") {
			t.Errorf("%s leaked template source", path)
		}
	}
	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/openapi/ui/scalar.js", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("scalar.js status = %d, want 200", rec.Code)
	}
}

func TestAssetsHandlerResolvesPrefixAtRequestTime(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})
	handler := doc.AssetsHandler()

	e := zen.New(":0")
	e.Group("/api").Install(doc)

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/openapi/ui/scalar.js", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("prefixed asset = %d, want 200", rec.Code)
	}
}

func TestNewClonesUIOptions(t *testing.T) {
	options := map[string]any{"theme": "purple"}
	doc := New(Config{
		SwagInstance: registerFakeSwag(t, openapiSampleSpec),
		UIOptions:    options,
	})
	options["theme"] = "green"
	options["extra"] = true

	w := httptest.NewRecorder()
	doc.DocHandler().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/docs", nil))
	body := w.Body.String()

	if !strings.Contains(body, `"theme": "purple"`) {
		t.Fatalf("UI options changed after New: %s", body)
	}
	if strings.Contains(body, `"extra"`) {
		t.Fatalf("new UI option leaked into rendered HTML: %s", body)
	}
}

func TestInstall(t *testing.T) {
	instance := registerFakeSwag(t, openapiSampleSpec)
	e := zen.New(":0")
	e.Install(New(Config{SwagInstance: instance}))

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/openapi.json", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"swagger"`) {
		t.Fatalf("expected generated spec from Install, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestInstallSubgroup(t *testing.T) {
	doc := New(Config{SwagInstance: registerFakeSwag(t, openapiSampleSpec)})
	e := zen.New(":0")
	e.Group("/api").Install(doc)

	for _, path := range []string{"/api/openapi.json", "/api/docs", "/api/openapi/ui/scalar.js"} {
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s = %d, want 200; body: %s", path, rec.Code, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/docs", nil))
	for _, want := range []string{`url: "/api/openapi.json"`, `src="/api/openapi/ui/scalar.js"`} {
		if !strings.Contains(rec.Body.String(), want) {
			t.Errorf("docs HTML missing %q: %s", want, rec.Body.String())
		}
	}
}
