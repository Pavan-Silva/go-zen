package cache_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/cache"
)

func ExampleNew() {
	app := zen.New(":0")
	responseCache := cache.New(cache.Config{TTL: 5 * time.Minute})
	app.Use(responseCache.Middleware())

	app.GET("/hello", func(ctx *zen.Ctx) error {
		return ctx.String(http.StatusOK, "hello")
	})

	req := httptest.NewRequest(http.MethodGet, "/hello", nil)
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	fmt.Println(w.Header().Get("X-Cache"))

	w2 := httptest.NewRecorder()
	app.ServeHTTP(w2, req)
	fmt.Println(w2.Header().Get("X-Cache"))
	// Output:
	// MISS
	// HIT
}
