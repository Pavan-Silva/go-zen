package zen

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestContext_HTML(t *testing.T) {
	app := New(":0")
	app.GET("/html", func(c *Ctx) error {
		c.HTML(200, "<h1>Hello</h1>")
		return nil
	})

	req := httptest.NewRequest("GET", "/html", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "<h1>Hello</h1>" {
		t.Fatalf("body = %q", w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Fatalf("Content-Type = %q", ct)
	}
}

func TestContext_String(t *testing.T) {
	app := New(":0")
	app.GET("/text", func(c *Ctx) error {
		c.String(200, "hello world")
		return nil
	})

	req := httptest.NewRequest("GET", "/text", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "hello world" {
		t.Fatalf("body = %q", w.Body.String())
	}
}

type plainResponseWriter struct {
	header http.Header
	body   bytes.Buffer
	status int
}

func newPlainResponseWriter() *plainResponseWriter {
	return &plainResponseWriter{header: make(http.Header)}
}

func (w *plainResponseWriter) Header() http.Header { return w.header }
func (w *plainResponseWriter) Write(p []byte) (int, error) {
	return w.body.Write(p)
}
func (w *plainResponseWriter) WriteHeader(status int) { w.status = status }

func TestContext_String_PlainWriter(t *testing.T) {
	w := newPlainResponseWriter()
	c := &Ctx{Response: w}
	if err := c.String(http.StatusOK, "hello world"); err != nil {
		t.Fatalf("String failed: %v", err)
	}
	if w.status != http.StatusOK {
		t.Fatalf("status = %d, want %d", w.status, http.StatusOK)
	}
	if got := w.body.String(); got != "hello world" {
		t.Fatalf("body = %q, want %q", got, "hello world")
	}
}

type configuredXMLValue struct{ Value string }

func TestConfiguredJSONAndXMLContentTypes(t *testing.T) {
	app := New(":0")
	app.JSONContentType = "application/vnd.test+json"
	app.XMLContentType = "application/vnd.test+xml"
	app.GET("/json", func(c *Ctx) error { return c.JSON(http.StatusOK, map[string]string{"ok": "yes"}) })
	app.GET("/xml", func(c *Ctx) error { return c.XML(http.StatusOK, configuredXMLValue{Value: "ok"}) })
	app.GET("/error", func(*Ctx) error { return NewHTTPError(http.StatusBadRequest, "bad") })

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/json", "application/vnd.test+json"},
		{"/xml", "application/vnd.test+xml"},
		{"/error", ContentTypeProblem},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
			if got := w.Header().Get("Content-Type"); got != tc.want {
				t.Fatalf("Content-Type = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestConfiguredProblemContentType(t *testing.T) {
	app := New(":0")
	app.JSONContentType = "application/vnd.test+json"
	app.ProblemContentType = "application/vnd.test+problem+json"
	app.GET("/json", func(c *Ctx) error { return c.JSON(http.StatusOK, map[string]string{"ok": "yes"}) })
	app.GET("/error", func(*Ctx) error { return NewHTTPError(http.StatusBadRequest, "bad") })

	for _, tc := range []struct {
		path string
		want string
	}{
		{"/json", "application/vnd.test+json"},
		{"/error", "application/vnd.test+problem+json"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
			if got := w.Header().Get("Content-Type"); got != tc.want {
				t.Fatalf("Content-Type = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestContext_Status(t *testing.T) {
	app := New(":0")
	app.DELETE("/item", func(c *Ctx) error {
		c.Status(204)
		return nil
	})

	req := httptest.NewRequest("DELETE", "/item", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 204 {
		t.Fatalf("status = %d, want 204", w.Code)
	}
	if w.Body.Len() != 0 {
		t.Fatalf("body should be empty, got %q", w.Body.String())
	}
}

func TestContext_Redirect(t *testing.T) {
	app := New(":0")
	app.GET("/old", func(c *Ctx) error {
		c.Redirect(301, "/new")
		return nil
	})

	req := httptest.NewRequest("GET", "/old", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 301 {
		t.Fatalf("status = %d, want 301", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/new" {
		t.Fatalf("Location = %q, want %q", loc, "/new")
	}
}

func TestContext_Blob(t *testing.T) {
	app := New(":0")
	app.GET("/blob", func(c *Ctx) error {
		c.Blob(200, "text/csv", []byte("id,name\n1,John"))
		return nil
	})

	req := httptest.NewRequest("GET", "/blob", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/csv" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if w.Body.String() != "id,name\n1,John" {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestContext_Stream(t *testing.T) {
	app := New(":0")
	app.GET("/stream", func(c *Ctx) error {
		reader := bytes.NewReader([]byte("streamed data"))
		_ = c.Stream(200, "text/plain", reader)
		return nil
	})

	req := httptest.NewRequest("GET", "/stream", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "text/plain" {
		t.Fatalf("Content-Type = %q", ct)
	}
	if w.Body.String() != "streamed data" {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestContext_Error(t *testing.T) {
	app := New(":0")
	app.GET("/err", func(c *Ctx) error {
		c.Error(400, "bad request")
		return nil
	})

	req := httptest.NewRequest("GET", "/err", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); !bytes.HasPrefix([]byte(ct), []byte("text/plain")) {
		t.Fatalf("Content-Type = %q, should be text/plain", ct)
	}
}

func TestContext_File(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	_ = os.WriteFile(path, []byte("file content"), 0644)

	app := New(":0")
	app.GET("/file", func(c *Ctx) error {
		c.File(path)
		return nil
	})

	req := httptest.NewRequest("GET", "/file", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "file content" {
		t.Fatalf("body = %q", w.Body.String())
	}
}

func TestContext_Attachment(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "test.txt")
	_ = os.WriteFile(path, []byte("file content"), 0644)

	app := New(":0")
	app.GET("/attach", func(c *Ctx) error {
		c.Attachment(path, "custom-name.txt")
		return nil
	})

	req := httptest.NewRequest("GET", "/attach", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if cd := w.Header().Get("Content-Disposition"); cd == "" {
		t.Fatal("Content-Disposition header not set")
	}
}

func TestContext_Attachment_DefaultName(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "original.txt")
	_ = os.WriteFile(path, []byte("file content"), 0644)

	app := New(":0")
	app.GET("/attach", func(c *Ctx) error {
		c.Attachment(path, "")
		return nil
	})

	req := httptest.NewRequest("GET", "/attach", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if cd := w.Header().Get("Content-Disposition"); !bytes.Contains([]byte(cd), []byte("original.txt")) {
		t.Fatalf("Content-Disposition = %q, should contain original.txt", cd)
	}
}

func TestContext_Inline(t *testing.T) {
	tmp := t.TempDir()
	path := filepath.Join(tmp, "image.png")
	_ = os.WriteFile(path, []byte("png data"), 0644)

	app := New(":0")
	app.GET("/inline", func(c *Ctx) error {
		c.Inline(path)
		return nil
	})

	req := httptest.NewRequest("GET", "/inline", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if cd := w.Header().Get("Content-Disposition"); cd != "inline" {
		t.Fatalf("Content-Disposition = %q, want %q", cd, "inline")
	}
}

func TestContentType_HeaderValuesNotShared(t *testing.T) {
	app := New(":0")
	app.GET("/x", func(c *Ctx) error { return c.String(http.StatusOK, "x") })

	first := httptest.NewRecorder()
	app.ServeHTTP(first, httptest.NewRequest("GET", "/x", nil))
	first.Header()["Content-Type"][0] = "text/poisoned"

	second := httptest.NewRecorder()
	app.ServeHTTP(second, httptest.NewRequest("GET", "/x", nil))
	if got := second.Header().Get("Content-Type"); got != contentTypeText {
		t.Fatalf("second Content-Type = %q, want %q", got, contentTypeText)
	}
}
