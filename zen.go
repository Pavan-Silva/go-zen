// Package zen is a lightweight HTTP microframework built on net/http, with an
// owned ServeMux-compatible (Go 1.27) router. Routes use ServeMux-compatible
// patterns. Handlers return response helpers directly (return c.JSON(...)) or
// return an error. The engine renders returned errors through the configured
// JSON serializer and content type (or a custom ErrorHandler) unless a
// response was already committed.
//
//	app := zen.New(":8080")
//	app.GET("/hello", func(c *zen.Ctx) error {
//	    return c.String(200, "Hello, World!")
//	})
//	app.Run()
//
// Authentication, authorization, and API docs live in separate auth, rbac,
// and openapi packages; import only the ones you use.
package zen
