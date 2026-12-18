package ratelimit

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
)

type redisShapeStore struct {
	state State
}

func (s *redisShapeStore) Load(context.Context, string) (State, error) {
	return s.state, nil
}

func (s *redisShapeStore) CompareAndSwap(_ context.Context, _ string, old, next State) (bool, error) {
	if s.state != old {
		return false, nil
	}
	s.state = next
	return true, nil
}

func ExampleMiddleware_tokenBucket() {
	bucket := NewTokenBucket(TokenBucketConfig{Capacity: 1, Refill: time.Hour})

	app := zen.New(":0")
	app.Use(Middleware(bucket))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	for range 2 {
		w := httptest.NewRecorder()
		app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
		fmt.Println(w.Code)
	}

	// Output:
	// 200
	// 429
}

func ExampleMiddleware_ticker() {
	ticker := NewTicker(TickerConfig{Interval: time.Hour, Burst: 1})
	defer ticker.Close()

	app := zen.New(":0")
	app.Use(Middleware(ticker))
	app.GET("/api", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api", nil))
	fmt.Println(w.Code)

	// Output: 429
}

func ExampleStore_redisShape() {
	store := &redisShapeStore{}
	bucket := NewTokenBucket(TokenBucketConfig{
		Capacity: 1,
		Refill:   time.Hour,
		Store:    store,
	})
	now := time.Unix(100, 0)

	for range 2 {
		decision, err := bucket.Allow(context.Background(), "client-a", now)
		if err != nil {
			panic(err)
		}
		fmt.Println(decision.Allowed)
	}

	// Output:
	// true
	// false
}
