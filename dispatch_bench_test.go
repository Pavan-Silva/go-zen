package zen

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

type benchWriter struct {
	header http.Header
	code   int
}

func (w *benchWriter) Header() http.Header {
	if w.header == nil {
		w.header = make(http.Header)
	}
	return w.header
}

func (w *benchWriter) Write(b []byte) (int, error) { return len(b), nil }

func (w *benchWriter) WriteHeader(code int) { w.code = code }

func BenchmarkZenDispatch(b *testing.B) {
	app := New(":0")
	app.GET("/users/{id}", func(c *Ctx) error { return c.String(http.StatusOK, "ok") })
	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	w := &benchWriter{}

	b.ReportAllocs()
	for b.Loop() {
		w.code = 0
		app.ServeHTTP(w, req)
	}
}

func BenchmarkRawMuxDispatch(b *testing.B) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /users/{id}", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	req := httptest.NewRequest(http.MethodGet, "/users/42", nil)
	w := &benchWriter{}

	b.ReportAllocs()
	for b.Loop() {
		w.code = 0
		mux.ServeHTTP(w, req)
	}
}
