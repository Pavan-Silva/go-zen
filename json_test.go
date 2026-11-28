package zen

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FuzzErrorJSONMatchesSerializer checks that the fast error path produces the
// same response as the default JSON serializer for every message, including
// invalid UTF-8 and control characters.
func FuzzErrorJSONMatchesSerializer(f *testing.F) {
	for _, seed := range []string{
		"bad input",
		`quote " backslash \`,
		"line\nand\ttab",
		"control\x01char",
		"<html>&",
		"unicode ✓\u2028",
		"bad\xff",
	} {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, message string) {
		want := httptest.NewRecorder()
		wantCtx := Ctx{Response: want, state: &ctxState{}}
		wantErr := wantCtx.JSON(http.StatusBadRequest, &HTTPError{Status: http.StatusBadRequest, Message: message})

		got := httptest.NewRecorder()
		gotCtx := Ctx{Response: got, state: &ctxState{}}
		gotErr := gotCtx.writeErrorJSON(http.StatusBadRequest, message)

		if (wantErr == nil) != (gotErr == nil) {
			t.Fatalf("error mismatch for %q: want %v, got %v", message, wantErr, gotErr)
		}
		if wantErr != nil {
			if got.Body.Len() != 0 {
				t.Fatalf("body = %q, want empty on error", got.Body.String())
			}
			return
		}
		if got.Code != want.Code {
			t.Fatalf("status = %d, want %d", got.Code, want.Code)
		}
		if got.Body.String() != want.Body.String() {
			t.Fatalf("body = %q, want %q", got.Body.String(), want.Body.String())
		}
	})
}

type testJSONUser struct {
	Name  string `json:"name" validate:"required"`
	Email string `json:"email" validate:"required,email"`
	Age   int    `json:"age" validate:"gte=0"`
}

func TestBindJSON_Valid(t *testing.T) {
	app := New(":0")
	var captured testJSONUser
	app.POST("/user", func(c Ctx) error {
		if err := c.BindJSON(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.JSON(200, captured)
		return nil
	})

	body := strings.NewReader(`{"name":"John","email":"john@example.com","age":30}`)
	req := httptest.NewRequest("POST", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200; body: %s", w.Code, w.Body.String())
	}
	if captured.Name != "John" {
		t.Fatalf("name = %q, want %q", captured.Name, "John")
	}
}

func TestBindJSON_Malformed(t *testing.T) {
	app := New(":0")
	var captured testJSONUser
	app.PATCH("/user", func(c Ctx) error {
		if err := c.BindJSON(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`{invalid json}`)
	req := httptest.NewRequest("PATCH", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}

func TestBindJSON_TrailingData(t *testing.T) {
	app := New(":0")
	var captured testJSONUser
	app.POST("/user", func(c Ctx) error {
		if err := c.BindJSON(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`{"name":"John","email":"john@example.com","age":30}{"name":"Jane"}`)
	req := httptest.NewRequest("POST", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400 (json/v2 rejects trailing data)", w.Code)
	}
}

func TestBindJSON_Validation(t *testing.T) {
	app := New(":0")
	var captured testJSONUser
	app.POST("/user", func(c Ctx) error {
		if err := c.BindJSON(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		if err := c.Validate(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`{"name":"","email":"invalid"}`)
	req := httptest.NewRequest("POST", "/user", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body: %s", w.Code, w.Body.String())
	}
}

func TestBindJSON_NonStruct(t *testing.T) {
	app := New(":0")
	var captured map[string]any
	app.POST("/map", func(c Ctx) error {
		if err := c.BindJSON(&captured); err != nil {
			c.Error(400, err.Error())
			return nil
		}
		c.JSON(200, captured)
		return nil
	})

	body := strings.NewReader(`{"key":"value"}`)
	req := httptest.NewRequest("POST", "/map", body)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if captured["key"] != "value" {
		t.Fatalf("map = %v", captured)
	}
}

func TestBindJSON_DuplicateKeysRejected(t *testing.T) {
	app := New(":0")
	var captured struct {
		Name string `json:"name"`
	}
	app.POST("/duplicate", func(c Ctx) error { return c.BindJSON(&captured) })

	body := strings.NewReader(`{"name":"first","name":"second"}`)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest("POST", "/duplicate", body))

	if w.Code != 400 {
		t.Fatalf("status = %d, want 400; body: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(strings.ToLower(w.Body.String()), "duplicate") {
		t.Fatalf("body = %q, want a duplicate-key error", w.Body.String())
	}
}

func TestJSON_Response(t *testing.T) {
	app := New(":0")
	app.GET("/json", func(c Ctx) error {
		c.JSON(201, map[string]any{"id": 1, "name": "test"})
		return nil
	})

	req := httptest.NewRequest("GET", "/json", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 201 {
		t.Fatalf("status = %d, want 201", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json" {
		t.Fatalf("Content-Type = %q, want %q", ct, "application/json")
	}

	var resp map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("response not valid JSON: %v", err)
	}
	if resp["name"] != "test" {
		t.Fatalf("name = %v", resp["name"])
	}
}

func TestJSON_EncodeError(t *testing.T) {
	app := New(":0")
	app.GET("/bad", func(c Ctx) error {
		return c.JSON(200, make(chan int))
	})

	req := httptest.NewRequest("GET", "/bad", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 500 {
		t.Fatalf("status = %d, want 500 (encode errors propagate)", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Internal Server Error") {
		t.Fatalf("body = %q, want generic server error", w.Body.String())
	}
}

func BenchmarkBindJSON(b *testing.B) {
	app := New(":0")
	var captured testJSONUser
	app.POST("/user", func(c Ctx) error {
		_ = c.BindJSON(&captured)
		c.String(200, "ok")
		return nil
	})

	body := strings.NewReader(`{"name":"John","email":"john@example.com","age":30}`)

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequest("POST", "/user", body)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
	}
}

func BenchmarkJSON(b *testing.B) {
	app := New(":0")
	app.GET("/json", func(c Ctx) error {
		c.JSON(200, map[string]any{"id": 1, "name": "benchmark", "active": true})
		return nil
	})

	b.ReportAllocs()

	for b.Loop() {
		req := httptest.NewRequest("GET", "/json", nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, req)
	}
}

type bytesJSONSerializer struct{}

func (bytesJSONSerializer) Serialize(v any, _ string) ([]byte, error) {
	return json.Marshal(v)
}

func (bytesJSONSerializer) Deserialize(r io.Reader, v any) error {
	return json.NewDecoder(r).Decode(v)
}

func TestCustomJSONSerializer(t *testing.T) {
	app := New(":0")
	app.JSONSerializer = bytesJSONSerializer{}
	app.GET("/json", func(c Ctx) error { return c.JSON(http.StatusOK, map[string]string{"ok": "yes"}) })

	req := httptest.NewRequest("GET", "/json", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/json")
	}
	if got := w.Body.String(); got != `{"ok":"yes"}` {
		t.Fatalf("body = %q, want %q", got, `{"ok":"yes"}`)
	}
}

type readerJSONDeserializer struct{}

func (readerJSONDeserializer) Serialize(any, string) ([]byte, error) { return []byte(`{}`), nil }

func (readerJSONDeserializer) Deserialize(r io.Reader, v any) error {
	if _, err := io.Copy(io.Discard, r); err != nil {
		return err
	}
	*(v.(*string)) = "custom"
	return nil
}

func TestBindJSONUsesCustomDeserializer(t *testing.T) {
	app := New(":0")
	app.JSONSerializer = readerJSONDeserializer{}
	app.POST("/bind", func(c Ctx) error {
		var got string
		if err := c.BindJSON(&got); err != nil {
			return err
		}
		return c.String(http.StatusOK, got)
	})

	req := httptest.NewRequest("POST", "/bind", strings.NewReader(`{"anything":true}`))
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Body.String(); got != "custom" {
		t.Fatalf("body = %q, want %q", got, "custom")
	}
}

func TestWriteErrorJSONMatchesSerializer(t *testing.T) {
	messages := []string{
		"bad input",
		`quote " backslash \`,
		"line\nand\ttab",
		"control\x01char",
		"<html>&",
		"unicode ✓\u2028",
	}

	for _, message := range messages {
		want := httptest.NewRecorder()
		wantCtx := Ctx{Response: want, state: &ctxState{}}
		if err := wantCtx.JSON(http.StatusBadRequest, &HTTPError{Status: http.StatusBadRequest, Message: message}); err != nil {
			t.Fatalf("JSON(%q) failed: %v", message, err)
		}

		got := httptest.NewRecorder()
		gotCtx := Ctx{Response: got, state: &ctxState{}}
		if err := gotCtx.writeErrorJSON(http.StatusBadRequest, message); err != nil {
			t.Fatalf("writeErrorJSON(%q) failed: %v", message, err)
		}

		if got.Code != want.Code {
			t.Errorf("%q status = %d, want %d", message, got.Code, want.Code)
		}
		if got.Header().Get("Content-Type") != want.Header().Get("Content-Type") {
			t.Errorf("%q Content-Type = %q, want %q", message, got.Header().Get("Content-Type"), want.Header().Get("Content-Type"))
		}
		if got.Body.String() != want.Body.String() {
			t.Errorf("%q body = %q, want %q", message, got.Body.String(), want.Body.String())
		}
	}
}

func TestWriteErrorJSONInvalidUTF8(t *testing.T) {
	got := httptest.NewRecorder()
	c := Ctx{Response: got, state: &ctxState{}}
	if err := c.writeErrorJSON(http.StatusBadRequest, "bad\xff"); err == nil {
		t.Fatal("writeErrorJSON with invalid UTF-8 should fail")
	}
	if got.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", got.Body.String())
	}
}
