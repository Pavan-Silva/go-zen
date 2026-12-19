package zen

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestStatic_ServesFile(t *testing.T) {
	tmp := t.TempDir()
	err := os.WriteFile(filepath.Join(tmp, "hello.txt"), []byte("static content"), 0644)
	if err != nil {
		t.Fatal(err)
	}

	app := New(":0")
	app.Static("/static", tmp)

	req := httptest.NewRequest("GET", "/static/hello.txt", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "static content" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "static content")
	}
}

func TestStatic_NotFound(t *testing.T) {
	app := New(":0")
	app.Static("/static", t.TempDir())

	req := httptest.NewRequest("GET", "/static/nonexistent.txt", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 404 {
		t.Fatalf("status = %d, want 404", w.Code)
	}
}

func TestStatic_NormalizesSlashlessPrefix(t *testing.T) {
	tmp := t.TempDir()
	if err := os.WriteFile(filepath.Join(tmp, "hello.txt"), []byte("static content"), 0644); err != nil {
		t.Fatal(err)
	}

	for _, prefix := range []string{"static", "static/"} {
		t.Run(prefix, func(t *testing.T) {
			app := New(":0")
			app.Static(prefix, tmp)

			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", "/static/hello.txt", nil))
			if w.Code != 200 || w.Body.String() != "static content" {
				t.Fatalf("GET /static/hello.txt = %d %q, want 200 %q", w.Code, w.Body.String(), "static content")
			}
		})
	}
}
