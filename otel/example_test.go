package otel_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/Pavan-Silva/go-zen/v2"
	"github.com/Pavan-Silva/go-zen/v2/otel"
)

func ExampleMiddleware() {
	app := zen.New(":0")
	app.Use(otel.Middleware("checkout"))
	app.GET("/hello/{name}", func(c *zen.Ctx) error {
		return c.String(http.StatusOK, "hello "+c.Param("name"))
	})

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/hello/zen", nil))
	fmt.Println(w.Code)
	fmt.Println(w.Body.String())
	// Output:
	// 200
	// hello zen
}

func ExampleMiddleware_withSkipper() {
	app := zen.New(":0")
	app.Use(otel.Middleware("checkout",
		otel.WithSkipper(func(r *http.Request) bool { return r.URL.Path == "/health" }),
	))
	app.GET("/health", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	w := httptest.NewRecorder()
	app.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/health", nil))
	fmt.Println(w.Code)
	// Output: 200
}
