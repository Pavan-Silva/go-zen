package zen

import (
	"bytes"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestFormFile_NilRequest(t *testing.T) {
	var c Ctx
	if _, _, err := c.FormFile("file"); err == nil {
		t.Fatal("FormFile without request should fail")
	}
}

func TestFormFile_SingleFile(t *testing.T) {
	app := New(":0")
	var capturedHeader *multipart.FileHeader
	var capturedContent []byte
	app.POST("/upload", func(c Ctx) error {
		h, content, err := c.ReadFile("file")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		capturedHeader = h
		capturedContent = content
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	part, _ := writer.CreateFormFile("file", "test.txt")
	_, _ = part.Write([]byte("hello world"))
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if capturedHeader.Filename != "test.txt" {
		t.Fatalf("filename = %q, want %q", capturedHeader.Filename, "test.txt")
	}
	if string(capturedContent) != "hello world" {
		t.Fatalf("content = %q, want %q", capturedContent, "hello world")
	}
}

func TestFormFile_MissingField(t *testing.T) {
	app := New(":0")
	app.POST("/upload", func(c Ctx) error {
		_, _, err := c.FormFile("nonexistent")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/upload", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestFormFiles_MultipleFiles(t *testing.T) {
	app := New(":0")
	var capturedContent [][]byte
	app.POST("/uploads", func(c Ctx) error {
		headers, err := c.FormFiles("files")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		for _, h := range headers {
			file, err := h.Open()
			if err != nil {
				c.Error(500, err.Error())
				return nil
			}
			content, _ := io.ReadAll(file)
			_ = file.Close()
			capturedContent = append(capturedContent, content)
		}
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for i := 1; i <= 3; i++ {
		part, _ := writer.CreateFormFile("files", fmt.Sprintf("file%d.txt", i))
		_, _ = fmt.Fprintf(part, "content%d", i)
	}
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/uploads", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if len(capturedContent) != 3 {
		t.Fatalf("files = %d, want 3", len(capturedContent))
	}
	if string(capturedContent[0]) != "content1" {
		t.Fatalf("content = %q", string(capturedContent[0]))
	}
}

func TestFormFiles_NoFiles(t *testing.T) {
	app := New(":0")
	app.POST("/uploads", func(c Ctx) error {
		_, err := c.FormFiles("files")
		if err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	_ = writer.Close()

	req := httptest.NewRequest("POST", "/uploads", body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestContext_HTML(t *testing.T) {
	app := New(":0")
	app.GET("/html", func(c Ctx) error {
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
	app.GET("/text", func(c Ctx) error {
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
	c := Ctx{Response: w}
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
	app.GET("/json", func(c Ctx) error { return c.JSON(http.StatusOK, map[string]string{"ok": "yes"}) })
	app.GET("/xml", func(c Ctx) error { return c.XML(http.StatusOK, configuredXMLValue{Value: "ok"}) })
	app.GET("/error", func(Ctx) error { return NewHTTPError(http.StatusBadRequest, "bad") })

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
	app.GET("/json", func(c Ctx) error { return c.JSON(http.StatusOK, map[string]string{"ok": "yes"}) })
	app.GET("/error", func(Ctx) error { return NewHTTPError(http.StatusBadRequest, "bad") })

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
	app.DELETE("/item", func(c Ctx) error {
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
	app.GET("/old", func(c Ctx) error {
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
	app.GET("/blob", func(c Ctx) error {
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
	app.GET("/stream", func(c Ctx) error {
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

func TestJSONPretty(t *testing.T) {
	app := New(":0")
	app.GET("/pretty", func(c Ctx) error {
		payload := struct {
			Name    string `json:"name"`
			Version int    `json:"version"`
		}{Name: "zen", Version: 1}
		return c.JSONPretty(200, payload)
	})

	req := httptest.NewRequest("GET", "/pretty", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	expected := "{\n  \"name\": \"zen\",\n  \"version\": 1\n}"
	if w.Body.String() != expected {
		t.Fatalf("body = %q, want %q", w.Body.String(), expected)
	}
}

func TestIsAjax(t *testing.T) {
	app := New(":0")
	var isAjax bool
	app.GET("/check", func(c Ctx) error {
		isAjax = c.IsAjax()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/check", nil)
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if !isAjax {
		t.Fatal("expected IsAjax to be true")
	}
}

func TestIsAjax_False(t *testing.T) {
	app := New(":0")
	var isAjax bool
	app.GET("/check", func(c Ctx) error {
		isAjax = c.IsAjax()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/check", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if isAjax {
		t.Fatal("expected IsAjax to be false")
	}
}

func TestContentType(t *testing.T) {
	app := New(":0")
	var ct string
	app.POST("/check", func(c Ctx) error {
		ct = c.ContentType()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("POST", "/check", nil)
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if ct != "application/json" {
		t.Fatalf("ContentType = %q, want %q", ct, "application/json")
	}
}

func TestContentType_Empty(t *testing.T) {
	app := New(":0")
	var ct string
	app.GET("/check", func(c Ctx) error {
		ct = c.ContentType()
		c.String(200, "ok")
		return nil
	})

	req := httptest.NewRequest("GET", "/check", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if ct != "" {
		t.Fatalf("ContentType = %q, want empty", ct)
	}
}

func TestContext_Error(t *testing.T) {
	app := New(":0")
	app.GET("/err", func(c Ctx) error {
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
	app.GET("/file", func(c Ctx) error {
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
	app.GET("/attach", func(c Ctx) error {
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
	app.GET("/attach", func(c Ctx) error {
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
	app.GET("/inline", func(c Ctx) error {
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

func TestContext_Body(t *testing.T) {
	app := New(":0")
	app.POST("/body", func(c Ctx) error {
		data, err := c.Body()
		if err != nil {
			c.Error(500, err.Error())
			return nil
		}
		c.String(200, string(data))
		return nil
	})

	req := httptest.NewRequest("POST", "/body", bytes.NewReader([]byte("raw body")))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if w.Body.String() != "raw body" {
		t.Fatalf("body = %q, want %q", w.Body.String(), "raw body")
	}
}

func TestQueryParam(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/search", func(c Ctx) error {
		captured = c.QueryParam("q")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/search?q=golang&limit=10", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "golang" {
		t.Fatalf("q = %q, want %q", captured, "golang")
	}
}

func TestQueryParam_Missing(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/search", func(c Ctx) error {
		captured = c.QueryParam("missing")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/search", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "" {
		t.Fatalf("missing = %q, want empty", captured)
	}
}

func TestQueryParam_FirstValue(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/multi", func(c Ctx) error {
		captured = c.QueryParam("item")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/multi?item=first&item=second", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "first" {
		t.Fatalf("item = %q, want %q", captured, "first")
	}
}

func TestParam(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/users/{id}", func(c Ctx) error {
		captured = c.Param("id")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/users/42", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "42" {
		t.Fatalf("id = %q, want %q", captured, "42")
	}
}

func TestParam_Missing(t *testing.T) {
	app := New(":0")
	var captured string
	app.GET("/test", func(c Ctx) error {
		captured = c.Param("id")
		c.String(200, captured)
		return nil
	})

	req := httptest.NewRequest("GET", "/test", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if captured != "" {
		t.Fatalf("id = %q, want empty", captured)
	}
}

func TestContentType_HeaderValuesNotShared(t *testing.T) {
	app := New(":0")
	app.GET("/x", func(c Ctx) error { return c.String(http.StatusOK, "x") })

	first := httptest.NewRecorder()
	app.ServeHTTP(first, httptest.NewRequest("GET", "/x", nil))
	first.Header()["Content-Type"][0] = "text/poisoned"

	second := httptest.NewRecorder()
	app.ServeHTTP(second, httptest.NewRequest("GET", "/x", nil))
	if got := second.Header().Get("Content-Type"); got != contentTypeText {
		t.Fatalf("second Content-Type = %q, want %q", got, contentTypeText)
	}
}
