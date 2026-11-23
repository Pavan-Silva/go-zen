// Package zen is a lightweight, high-performance HTTP microframework built on
// net/http.ServeMux.
//
// # Quick Start
//
//	r := zen.New(":8080")
//	r.GET("/hello", func(c zen.Ctx) error {
//	    return c.String(200, "Hello, World!")
//	})
//	r.Run()
//
// # Middleware
//
// Zen supports both global and per-route middleware:
//
//	r.Use(middleware.Recover)
//	r.Use(middleware.Logger)
//
// # Routing
//
// Routes use Go 1.22+ patterns with path parameters:
//
//	r.GET("/users/{id}", getUser)
//	r.POST("/users", createUser)
//	r.PUT("/users/{id}", updateUser)
//	r.DELETE("/users/{id}", deleteUser)
//
// # Route Groups
//
//	api := r.Group("/api")
//	api.HandleRaw("GET /health", healthCheck)
//
// # Binding and Validation
//
//	var req CreateUserRequest
//	if err := c.BindJSON(&req); err != nil {
//	    c.Error(400, "invalid request")
//	    return
//	}
//	if err := c.Validate(&req); err != nil {
//	    c.Error(400, err.Error())
//	    return
//	}
//
// # Context and Lifecycle
//
// Handlers receive a small Ctx by value; only ServeMux's own path matching
// allocates on a matched request. Middleware may replace c.Response or
// c.Request before calling c.Next to affect downstream handlers. Raw
// http.Handler routes remain available for interop.
//
// # Errors, shutdown, and interop
//
// Engine.ErrorHandler customizes error responses. Engine.Shutdown stops the
// server programmatically and Engine.OnShutdown registers cleanup hooks that
// run once after in-flight requests drain. WrapMiddleware adapts standard
// net/http middleware, and HandleRaw mounts raw http.Handler routes.
//
// # Performance
//
// The matched-request path does no request copying, context wrapping, or
// response-writer wrapping. Ctx is a stack value and response helpers write
// directly to the underlying http.ResponseWriter.
package zen
