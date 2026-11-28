package zen

import (
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadTemplates(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("Hello {{.Name}}"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	tmpl, err := LoadTemplates(os.DirFS(dir), "*.html")
	if err != nil {
		t.Fatalf("LoadTemplates failed: %v", err)
	}
	if tmpl == nil {
		t.Fatal("expected non-nil Templates")
	}
}

func TestRender(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "page.html"), []byte("<h1>{{.Title}}</h1><p>{{.Body}}</p>"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	tmpl, err := LoadTemplates(os.DirFS(dir), "*.html")
	if err != nil {
		t.Fatalf("LoadTemplates failed: %v", err)
	}

	app := New(":0")
	app.GET("/page", func(c Ctx) error {
		return c.Render(http.StatusOK, tmpl, "page.html", map[string]any{
			"Title": "Welcome",
			"Body":  "Hello World",
		})
	})

	req := httptest.NewRequest("GET", "/page", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want %q", ct, "text/html; charset=utf-8")
	}
	expected := "<h1>Welcome</h1><p>Hello World</p>"
	if w.Body.String() != expected {
		t.Fatalf("body = %q, want %q", w.Body.String(), expected)
	}
}

func TestRender_TemplateNotFound(t *testing.T) {
	dir := t.TempDir()
	err := os.WriteFile(filepath.Join(dir, "exists.html"), []byte("content"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	tmpl, err := LoadTemplates(os.DirFS(dir), "*.html")
	if err != nil {
		t.Fatalf("LoadTemplates failed: %v", err)
	}

	app := New(":0")
	app.GET("/missing", func(c Ctx) error {
		return c.Render(http.StatusOK, tmpl, "nonexistent.html", nil)
	})

	req := httptest.NewRequest("GET", "/missing", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want %d", w.Code, http.StatusInternalServerError)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/json")
	}
	if strings.Contains(w.Body.String(), "nonexistent.html") {
		t.Fatalf("body leaked template error: %q", w.Body.String())
	}
}

func TestLoadTemplatesMultiplePatterns(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "partials"), 0755); err != nil {
		t.Fatal(err)
	}
	page := `<h1>{{template "header.tmpl"}}</h1>`
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte(page), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "partials", "header.tmpl"), []byte("Header"), 0644); err != nil {
		t.Fatal(err)
	}

	tmpl, err := LoadTemplates(os.DirFS(dir), "*.html", "partials/*.tmpl")
	if err != nil {
		t.Fatalf("LoadTemplates failed: %v", err)
	}

	w := httptest.NewRecorder()
	c := Ctx{Response: w, state: &ctxState{}}
	if err := c.Render(http.StatusOK, tmpl, "page.html", nil); err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if got := w.Body.String(); got != "<h1>Header</h1>" {
		t.Fatalf("body = %q, want %q", got, "<h1>Header</h1>")
	}
}

func TestNewTemplatesWithFuncMapAndDelims(t *testing.T) {
	parsed := template.Must(template.New("page").
		Delims("[[", "]]").
		Funcs(template.FuncMap{"upper": strings.ToUpper}).
		Parse("[[ upper .Name ]]"))

	w := httptest.NewRecorder()
	c := Ctx{Response: w, state: &ctxState{}}
	if err := c.Render(http.StatusOK, NewTemplates(parsed), "page", map[string]string{"Name": "zen"}); err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if got := w.Body.String(); got != "ZEN" {
		t.Fatalf("body = %q, want %q", got, "ZEN")
	}
}

func TestRenderNilTemplate(t *testing.T) {
	w := httptest.NewRecorder()
	c := Ctx{Response: w, state: &ctxState{}}
	if err := c.Render(http.StatusOK, nil, "page", nil); !errors.Is(err, ErrNilTemplate) {
		t.Fatalf("Render error = %v, want %v", err, ErrNilTemplate)
	}
}
