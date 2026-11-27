// Package zen is a lightweight HTTP microframework built on net/http.ServeMux.
// Routes use Go 1.22+ ServeMux patterns, and handlers return errors for the
// engine to render as JSON responses.
//
//	app := zen.New(":8080")
//	app.GET("/hello", func(c zen.Ctx) error {
//	    return c.String(200, "Hello, World!")
//	})
//	app.Run()
//
// Authentication, authorization, and API docs live in separate auth, rbac,
// and openapi packages; import only the ones you use.
package zen
