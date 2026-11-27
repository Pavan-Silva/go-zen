// Package zen is a lightweight HTTP microframework built on net/http.ServeMux.
// Routes use Go 1.22+ ServeMux patterns. A handler returns nil after writing its
// response with String, HTML, JSON, XML, Blob, Stream, SSEvent, Render, or a
// similar method; a returned error is rendered by the engine (as JSON by
// default, or through a custom ErrorHandler) when no response was committed.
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
