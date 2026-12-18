package ratelimit

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

func BenchmarkMemoryStoreCompareAndSwap(b *testing.B) {
	ctx := context.Background()
	cases := []struct {
		name string
		cfg  MemoryStoreConfig
	}{
		{name: "default"},
		{name: "bounded", cfg: MemoryStoreConfig{MaxEntries: 1 << 16}},
		{name: "ttl", cfg: MemoryStoreConfig{TTL: time.Hour, CleanupInterval: -1}},
		{name: "bounded+ttl", cfg: MemoryStoreConfig{MaxEntries: 1 << 16, TTL: time.Hour, CleanupInterval: -1}},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			store := NewMemoryStore(tc.cfg)
			state := State{}
			b.ReportAllocs()
			for b.Loop() {
				next := State{Tokens: state.Tokens + 1, LastRefill: 1}
				if ok, err := store.CompareAndSwap(ctx, "k", state, next); ok && err == nil {
					state = next
				}
			}
		})
	}
}

func BenchmarkMemoryStoreAllowParallelSameKey(b *testing.B) {
	tb := NewTokenBucket(TokenBucketConfig{
		Capacity: 1 << 62,
		Refill:   time.Nanosecond,
		Store:    NewMemoryStore(),
	})
	ctx := context.Background()
	now := time.Unix(100, 0)

	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			_, _ = tb.Allow(ctx, "ip", now)
		}
	})
}

func BenchmarkMemoryStoreAllowParallelManyKeys(b *testing.B) {
	tb := NewTokenBucket(TokenBucketConfig{
		Capacity: 1 << 62,
		Refill:   time.Nanosecond,
		Store:    NewMemoryStore(),
	})
	ctx := context.Background()
	now := time.Unix(100, 0)
	keys := make([]string, 1024)
	for i := range keys {
		keys[i] = "k-" + strconv.Itoa(i)
	}

	b.ReportAllocs()
	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		i := 0
		for pb.Next() {
			_, _ = tb.Allow(ctx, keys[i&1023], now)
			i++
		}
	})
}

func BenchmarkMiddlewareTokenBucketParallel(b *testing.B) {
	app := zen.New(":0")
	tb := NewTokenBucket(TokenBucketConfig{
		Capacity: 1 << 62,
		Refill:   time.Nanosecond,
		Store:    NewMemoryStore(),
	})
	app.Use(Middleware(tb, Config{Key: func(*zen.Ctx) string { return "ip" }, IncludeHeaders: false}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
		}
	})
}

func BenchmarkMiddlewareTokenBucketWithHeadersParallel(b *testing.B) {
	app := zen.New(":0")
	tb := NewTokenBucket(TokenBucketConfig{
		Capacity: 1 << 62,
		Refill:   time.Nanosecond,
		Store:    NewMemoryStore(),
	})
	app.Use(Middleware(tb, Config{Key: func(*zen.Ctx) string { return "ip" }, IncludeHeaders: true}))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(200, "ok") })

	req := httptest.NewRequest(http.MethodGet, "/api", nil)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			w := httptest.NewRecorder()
			app.ServeHTTP(w, req)
		}
	})
}
