package zen

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSSEvent_FullHTTP(t *testing.T) {
	app := New(":0")
	app.GET("/events", func(c *Ctx) error {
		c.Response.Header().Set("Content-Type", "text/event-stream")
		if err := c.SSEvent("update", "hello"); err != nil {
			t.Errorf("SSEvent error: %v", err)
		}
		return nil
	})

	req := httptest.NewRequest("GET", "/events", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, "event: update") {
		t.Fatalf("body should contain event name: %s", body)
	}
	if !strings.Contains(body, "data: hello") {
		t.Fatalf("body should contain data: %s", body)
	}
}

func TestSSEvent_JSON(t *testing.T) {
	app := New(":0")
	app.GET("/events", func(c *Ctx) error {
		c.Response.Header().Set("Content-Type", "text/event-stream")
		if err := c.SSEvent("", map[string]string{"msg": "hello"}); err != nil {
			t.Errorf("SSEvent error: %v", err)
		}
		return nil
	})

	req := httptest.NewRequest("GET", "/events", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	body := w.Body.String()
	if !strings.Contains(body, `"msg"`) {
		t.Fatalf("body should contain JSON: %s", body)
	}
}

func TestSSEvent_Headers(t *testing.T) {
	app := New(":0")
	app.GET("/events", func(c *Ctx) error {
		if err := c.SSEvent("msg", "hello"); err != nil {
			t.Errorf("SSEvent error: %v", err)
		}
		return nil
	})

	req := httptest.NewRequest("GET", "/events", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)

	if w.Code != 200 {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	ct := w.Header().Get("Content-Type")
	if ct != "text/event-stream; charset=utf-8" {
		t.Fatalf("Content-Type = %q, want text/event-stream", ct)
	}
	if w.Header().Get("Cache-Control") != "no-cache" {
		t.Fatalf("Cache-Control = %q, want no-cache", w.Header().Get("Cache-Control"))
	}
	if w.Header().Get("Connection") != "keep-alive" {
		t.Fatalf("Connection = %q, want keep-alive", w.Header().Get("Connection"))
	}
}

func TestSSEvent_EventNameNewlinesStripped(t *testing.T) {
	w := httptest.NewRecorder()
	c := &Ctx{Response: w}
	if err := c.SSEvent("ev\r\nent", "hello"); err != nil {
		t.Fatal(err)
	}
	if got, want := w.Body.String(), "event: event\ndata: hello\n\n"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestSSEvent_ErrFlusherUnsupported(t *testing.T) {
	c := &Ctx{Response: &noFlushWriter{}}
	err := c.SSEvent("msg", "data")
	if err != ErrFlusherUnsupported {
		t.Fatalf("error = %v, want %v", err, ErrFlusherUnsupported)
	}
}

type noFlushWriter struct{}

func (w *noFlushWriter) Header() http.Header         { return http.Header{} }
func (w *noFlushWriter) Write(b []byte) (int, error) { return len(b), nil }
func (w *noFlushWriter) WriteHeader(int)             {}

func TestSSEvent_WriteError(t *testing.T) {
	c := &Ctx{Response: &errWriter{}}
	err := c.SSEvent("msg", "data")
	if err == nil {
		t.Fatal("expected write error")
	}
}

type errWriter struct{}

func (w *errWriter) Header() http.Header       { return http.Header{} }
func (w *errWriter) Write([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }
func (w *errWriter) WriteHeader(int)           {}
func (w *errWriter) Flush()                    {}

func TestSSEvent_EmptyPayloads(t *testing.T) {
	for _, tc := range []struct {
		name string
		data any
	}{
		{"string", ""},
		{"bytes", []byte{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c := &Ctx{Response: w}
			if err := c.SSEvent("ping", tc.data); err != nil {
				t.Fatal(err)
			}
			if got, want := w.Body.String(), "event: ping\ndata: \n\n"; got != want {
				t.Fatalf("body = %q, want %q", got, want)
			}
		})
	}
}

func TestSSEvent_BareCarriageReturnSplitsDataLines(t *testing.T) {
	for _, tc := range []struct {
		name string
		data any
	}{
		{"string", "a\rb"},
		{"bytes", []byte("a\rb")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			c := &Ctx{Response: w}
			if err := c.SSEvent("", tc.data); err != nil {
				t.Fatal(err)
			}
			if got, want := w.Body.String(), "data: a\ndata: b\n\n"; got != want {
				t.Fatalf("body = %q, want %q", got, want)
			}
		})
	}
}

func TestSSEvent_SerializeErrorBeforeCommit(t *testing.T) {
	w := httptest.NewRecorder()
	c := &Ctx{Response: w}

	if err := c.SSEvent("evt", make(chan int)); err == nil {
		t.Fatal("expected marshaling error for channel payload")
	}
	if c.committed {
		t.Fatal("SSEvent marked response committed before payload serialization succeeded")
	}
	if len(w.Header()) != 0 {
		t.Fatalf("response headers set on failed serialization: %v", w.Header())
	}
	if w.Body.Len() != 0 {
		t.Fatalf("response body written on failed serialization: %q", w.Body.String())
	}

	if err := c.SSEvent("evt", "ok"); err != nil {
		t.Fatalf("subsequent SSEvent failed: %v", err)
	}
	if !c.committed || w.Body.String() != "event: evt\ndata: ok\n\n" {
		t.Fatalf("successful response committed=%v body=%q", c.committed, w.Body.String())
	}
}
