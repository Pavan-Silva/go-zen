package cache

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

func BenchmarkMemoryStoreGetHit(b *testing.B) {
	s := NewMemoryStore()
	ctx := context.Background()
	_ = s.Set(ctx, "k", Entry{Status: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: []byte("ok")}, time.Minute)

	b.ReportAllocs()
	for b.Loop() {
		_, _, _ = s.Get(ctx, "k")
	}
}

func BenchmarkMemoryStoreGetHitParallel(b *testing.B) {
	s := NewMemoryStore()
	ctx := context.Background()
	_ = s.Set(ctx, "k", Entry{Status: 200, Header: http.Header{"Content-Type": []string{"text/plain"}}, Body: []byte("ok")}, time.Minute)

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _, _ = s.Get(ctx, "k")
		}
	})
}

func BenchmarkCacheMiddlewareHitParallel(b *testing.B) {
	app := zen.New(":0")
	app.Use(New(Config{TTL: time.Minute}).Middleware())
	app.GET("/", func(ctx *zen.Ctx) error { return ctx.String(200, "ok") })
	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
		}
	})
}
