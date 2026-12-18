package zen

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type markerSerializer struct{}

func (markerSerializer) Serialize(any, string) ([]byte, error) {
	return []byte("custom-serializer"), nil
}

func (markerSerializer) Deserialize(io.Reader, any) error { return nil }

func TestProblemDetails_ExplicitStatus(t *testing.T) {
	app := New(":0")
	app.GET("/missing", func(*Ctx) error { return NewHTTPError(http.StatusNotFound, "not found") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/missing", nil))

	if w.Code != http.StatusNotFound || w.Header().Get("Content-Type") != ContentTypeProblem {
		t.Fatalf("status=%d ct=%q", w.Code, w.Header().Get("Content-Type"))
	}
	var got ProblemDetails
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid problem JSON: %v; body=%s", err, w.Body.String())
	}
	if got.Type != "about:blank" || got.Title != "Not Found" || got.Status != 404 ||
		got.Detail != "not found" || got.Instance != "/missing" {
		t.Fatalf("problem=%+v", got)
	}
}

func TestProblemDetails_DataAndOverrides(t *testing.T) {
	app := New(":0")
	app.GET("/bad", func(*Ctx) error {
		return &HTTPError{
			Status: 400, Message: "bad id",
			Type: "https://example.com/problems/bad-id", Title: "Bad ID",
			Data: map[string]string{"id": "x"},
		}
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/bad", nil))

	var got struct {
		ProblemDetails
		Data map[string]string `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid problem JSON: %v", err)
	}
	if got.Type != "https://example.com/problems/bad-id" || got.Title != "Bad ID" ||
		got.Detail != "bad id" || got.Data["id"] != "x" {
		t.Fatalf("problem=%+v", got)
	}
}

func TestProblemDetails_PlainErrorIsGeneric(t *testing.T) {
	app := New(":0")
	app.GET("/boom", func(*Ctx) error { return errors.New("internal secret") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/boom", nil))

	if w.Code != 500 || strings.Contains(w.Body.String(), "internal secret") {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"title":"Internal Server Error"`) ||
		!strings.Contains(w.Body.String(), `"detail":"Internal Server Error"`) {
		t.Fatalf("body=%s", w.Body.String())
	}
}

func TestProblemDetails_Explicit5xxMessagePreserved(t *testing.T) {
	app := New(":0")
	app.GET("/db", func(*Ctx) error { return NewHTTPError(503, "database unavailable") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/db", nil))

	if w.Code != 503 || !strings.Contains(w.Body.String(), `"detail":"database unavailable"`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestProblemDetails_InvalidStatus(t *testing.T) {
	app := New(":0")
	app.GET("/odd", func(*Ctx) error {
		return &HTTPError{Status: 200, Message: "ok", Data: "should be dropped", Title: "Wrong"}
	})
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/odd", nil))

	if w.Code != 500 || strings.Contains(w.Body.String(), "should be dropped") ||
		!strings.Contains(w.Body.String(), `"title":"Internal Server Error"`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestProblemDetails_UnknownStatusTitle(t *testing.T) {
	app := New(":0")
	app.GET("/x", func(*Ctx) error { return NewHTTPError(499, "odd") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/x", nil))
	if !strings.Contains(w.Body.String(), `"title":"HTTP 499"`) {
		t.Fatalf("body=%s", w.Body.String())
	}
}

func TestProblemDetails_BodyTooLarge(t *testing.T) {
	cfg := DefaultConfig()
	cfg.MaxRequestBodyBytes = 4
	app := New(":0", cfg)
	app.POST("/upload", func(*Ctx) error { return nil })
	req := httptest.NewRequest("POST", "/upload", strings.NewReader("too long"))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	if w.Code != 413 || w.Header().Get("Content-Type") != ContentTypeProblem {
		t.Fatalf("status=%d ct=%q", w.Code, w.Header().Get("Content-Type"))
	}
}

func TestProblemDetails_NilRequest(t *testing.T) {
	app := New(":0")
	w := httptest.NewRecorder()
	app.ServeHTTP(w, nil)
	if w.Code != 400 || strings.Contains(w.Body.String(), `"instance"`) ||
		!strings.Contains(w.Body.String(), `"detail":"nil request"`) {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestProblemDetails_CustomProblemContentType(t *testing.T) {
	app := New(":0")
	app.ProblemContentType = "application/vnd.test+problem+json"
	app.GET("/bad", func(*Ctx) error { return NewHTTPError(400, "bad") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/bad", nil))
	if got := w.Header().Get("Content-Type"); got != "application/vnd.test+problem+json" {
		t.Fatalf("Content-Type=%q", got)
	}
}

func TestProblemDetails_InvalidUTF8Path(t *testing.T) {
	app := New(":0")
	app.GET("/users/{id}", func(*Ctx) error { return NewHTTPError(http.StatusUnauthorized, "Unauthorized") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/users/%FF", nil))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401; body=%q", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != ContentTypeProblem {
		t.Fatalf("Content-Type = %q, want %q", ct, ContentTypeProblem)
	}
	var got ProblemDetails
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid problem JSON: %v; body=%q", err, w.Body.String())
	}
	if got.Status != 401 || got.Detail != "Unauthorized" || got.Title != "Unauthorized" {
		t.Fatalf("problem=%+v", got)
	}
	if !strings.Contains(got.Detail, "Unauthorized") {
		t.Fatalf("detail = %q", got.Detail)
	}
}

func TestProblemDetails_DoesNotMutateHTTPError(t *testing.T) {
	httpErr := &HTTPError{
		Status:  http.StatusBadRequest,
		Message: "bad input",
		Errors:  []FieldError{{Field: "na\xffme", Tag: "required", Message: "is required"}},
	}
	app := New(":0")
	app.GET("/bad", func(*Ctx) error { return httpErr })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/bad", nil))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%q", w.Code, w.Body.String())
	}
	if got := httpErr.Errors[0].Field; got != "na\xffme" {
		t.Fatalf("source error mutated: field = %q", got)
	}
	var got ProblemDetails
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid problem JSON: %v; body=%q", err, w.Body.String())
	}
	if len(got.Errors) != 1 || got.Errors[0].Field != "na\uFFFDme" {
		t.Fatalf("errors = %+v", got.Errors)
	}
}

type failingJSONSerializer struct{}

func (failingJSONSerializer) Serialize(any, string) ([]byte, error) {
	return nil, errors.New("serialize failed")
}

func (failingJSONSerializer) Deserialize(io.Reader, any) error { return nil }

func TestProblemDetails_SerializerFailureStillWritesBody(t *testing.T) {
	app := New(":0")
	app.JSONSerializer = failingJSONSerializer{}
	app.GET("/bad", func(*Ctx) error { return NewHTTPError(http.StatusBadRequest, "bad input") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/bad", nil))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%q", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); ct != ContentTypeProblem {
		t.Fatalf("Content-Type = %q, want %q", ct, ContentTypeProblem)
	}
	var got ProblemDetails
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("invalid problem JSON: %v; body=%q", err, w.Body.String())
	}
	if got.Status != 400 || got.Title != "Bad Request" || got.Detail != "bad input" {
		t.Fatalf("problem=%+v", got)
	}
}

func TestProblemDetails_CustomSerializerUsed(t *testing.T) {
	app := New(":0")
	app.JSONSerializer = markerSerializer{}
	app.GET("/bad", func(*Ctx) error { return NewHTTPError(400, "bad") })
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("GET", "/bad", nil))
	if !strings.Contains(w.Body.String(), "custom-serializer") {
		t.Fatalf("body=%s", w.Body.String())
	}
	if got := w.Header().Get("Content-Type"); got != ContentTypeProblem {
		t.Fatalf("Content-Type=%q", got)
	}
}
