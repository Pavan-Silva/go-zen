package zen

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPathCleanRedirectPreservesQuery(t *testing.T) {
	app := New(":0")
	app.GET("/users/{id}", func(c Ctx) error { return c.String(200, "ok") })

	req := httptest.NewRequest("GET", "/users//42?page=2&q=hello", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != http.StatusTemporaryRedirect {
		t.Fatalf("status = %d, want 307", w.Code)
	}
	if loc := w.Header().Get("Location"); loc != "/users/42?page=2&q=hello" {
		t.Fatalf("Location = %q, want %q", loc, "/users/42?page=2&q=hello")
	}
}

func TestHandleErrorDoesNotMutateSentinel(t *testing.T) {
	sentinel := &HTTPError{Status: http.StatusInternalServerError, Message: "original"}
	app := New(":0")
	app.GET("/boom", func(c Ctx) error { return sentinel })

	req := httptest.NewRequest("GET", "/boom", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if sentinel.Status != http.StatusInternalServerError || sentinel.Message != "original" {
		t.Fatalf("sentinel mutated: status=%d message=%q", sentinel.Status, sentinel.Message)
	}
}

func TestNextRepeatsDownstreamChain(t *testing.T) {
	app := New(":0")
	var order []string
	app.GET("/x",
		func(c Ctx) error {
			order = append(order, "mw1")
			_ = c.Next()
			_ = c.Next()
			return c.String(200, "ok")
		},
		func(c Ctx) error {
			order = append(order, "mw2")
			return c.Next()
		},
		func(c Ctx) error {
			order = append(order, "handler")
			return nil
		},
	)

	req := httptest.NewRequest("GET", "/x", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	want := []string{"mw1", "mw2", "handler", "mw2", "handler"}
	if len(order) != len(want) {
		t.Fatalf("order = %v, want %v", order, want)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("order = %v, want %v", order, want)
		}
	}
}

func TestFlushThenErrorWritesErrorResponse(t *testing.T) {
	app := New(":0")
	app.GET("/flush", func(c Ctx) error {
		c.Response.(interface{ Flush() }).Flush()
		return errors.New("boom")
	})

	req := httptest.NewRequest("GET", "/flush", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	// The hot path no longer wraps ResponseWriter to track commits. Handlers
	// must not return an error after writing; the engine reports it normally.
	if w.Body.Len() == 0 {
		t.Fatal("expected JSON error body after returned error")
	}
}

func TestCustomJSONSerializerHeaders(t *testing.T) {
	app := New(":0")
	app.JSONSerializer = headerSettingSerializer{}
	app.GET("/json", func(c Ctx) error { return c.JSON(200, map[string]string{"ok": "yes"}) })

	req := httptest.NewRequest("GET", "/json", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if got := w.Header().Get("Content-Type"); got != "application/vnd.test+json" {
		t.Fatalf("Content-Type = %q, want %q", got, "application/vnd.test+json")
	}
}

type headerSettingSerializer struct{}

func (headerSettingSerializer) Serialize(c *Ctx, v any, _ string) error {
	c.Response.Header().Set("Content-Type", "application/vnd.test+json")
	_, err := c.Response.Write([]byte(`{"ok":"yes"}`))
	return err
}

func (headerSettingSerializer) Deserialize(*Ctx, any) error { return nil }
