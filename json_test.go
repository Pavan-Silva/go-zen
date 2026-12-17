package zen

import (
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// FuzzProblemDetailsMatchesSerializer checks that the fast problem-details path
// produces the same response as the default JSON serializer for every string
// member after invalid UTF-8 is replaced, including control characters.
func FuzzProblemDetailsMatchesSerializer(f *testing.F) {
	for _, seed := range []string{
		"bad input",
		`quote " backslash \`,
		"line\nand\ttab",
		"control\x01char",
		"<html>&",
		"unicode ✓\u2028",
		"bad\xff",
	} {
		f.Add(seed, seed, seed, seed)
	}

	f.Fuzz(func(t *testing.T, typ, title, detail, instance string) {
		p := ProblemDetails{
			Type:     typ,
			Title:    title,
			Status:   400,
			Detail:   detail,
			Instance: instance,
		}

		wantBody, wantErr := jsonv2.Marshal(sanitizeProblem(p))

		got := httptest.NewRecorder()
		gotCtx := Ctx{Response: got, state: &ctxState{}}
		gotErr := gotCtx.writeProblem(p)

		if wantErr != nil || gotErr != nil {
			t.Fatalf("unexpected error for %+v: serializer %v, writeProblem %v", p, wantErr, gotErr)
		}
		if got.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want %d", got.Code, http.StatusBadRequest)
		}
		if got.Header().Get("Content-Type") != ContentTypeProblem {
			t.Fatalf("Content-Type = %q, want %q", got.Header().Get("Content-Type"), ContentTypeProblem)
		}
		if got.Body.String() != string(wantBody) {
			t.Fatalf("body = %q, want %q", got.Body.String(), wantBody)
		}
		if !strings.Contains(got.Body.String(), `"status":400`) {
			t.Fatalf("body = %q, want a status member", got.Body.String())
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
