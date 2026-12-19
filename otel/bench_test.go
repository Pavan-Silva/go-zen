package otel_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/otel"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
)

func benchmarkDispatch(b *testing.B, middleware zen.HandlerFunc) {
	b.Helper()

	app := zen.New(":0")
	if middleware != nil {
		app.Use(middleware)
	}
	app.GET("/items/{id}", func(c *zen.Ctx) error {
		return c.String(http.StatusOK, "ok")
	})

	req := httptest.NewRequest(http.MethodGet, "/items/42", nil)
	w := httptest.NewRecorder()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w.Body.Reset()
		app.ServeHTTP(w, req)
	}
}

func BenchmarkBaseline(b *testing.B) {
	benchmarkDispatch(b, nil)
}

func BenchmarkMiddleware(b *testing.B) {
	benchmarkDispatch(b, otel.Middleware("checkout",
		otel.WithTracerProvider(trace.NewNoopTracerProvider()),
		otel.WithMeterProvider(noop.NewMeterProvider()),
	))
}

func BenchmarkMiddlewareWithoutMetrics(b *testing.B) {
	benchmarkDispatch(b, otel.Middleware("checkout",
		otel.WithTracerProvider(trace.NewNoopTracerProvider()),
		otel.WithMeterProvider(noop.NewMeterProvider()),
		otel.WithoutMetrics(),
	))
}
