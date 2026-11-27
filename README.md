# Zen

[![Go Reference](https://pkg.go.dev/badge/github.com/Pavan-Silva/go-zen/v2.svg)](https://pkg.go.dev/github.com/Pavan-Silva/go-zen/v2)

A lightweight HTTP framework for Go built on `net/http`, with a minimal API and batteries-included middleware.

> **Disclaimer:** Zen is built for learning and experimentation. It may contain bugs, incomplete features, or breaking changes. Use at your own risk in production environments.

## Features

- **`net/http.ServeMux` routing** - method-aware patterns, wildcards, native 404/405 with `Allow`, path cleaning, and subtree redirects
- **Payload binding** - `BindJSON` and `BindXML` decode request bodies with optional validation; read headers, path params, and query params through direct accessors
- **Explicit errors** - handlers and response helpers return `error`; return `c.JSON(...)` directly or a `zen.HTTPError` to send a structured response
- **Pluggable validation** - `go-playground/validator` integration with optional auto-validation
- **OpenAPI generation** - separate `openapi` package: swag-generated Swagger 2.0 spec + Scalar UI, zero cost when unused
- **Auth and RBAC** - separate `auth` (JWT, Basic, API Key, Session, OAuth2, OIDC) and `rbac` (roles, permissions, middleware) packages; the core has no auth dependencies
- **7 built-in middleware** - Recover, Logger, Slog Logger, CORS, CSRF, Compress, Request ID
- **Pprof** - separate `pprof` package installs Go's profiling endpoints with `app.Install(pprof.New())`
- **Structured logging** - `middleware.SlogLogger` emits per-request `log/slog` records; the startup banner honors `NO_COLOR`, internal logging is plain text
- **Go 1.27** - modern standard library, including `encoding/json/v2`

## Installation

```bash
go get github.com/Pavan-Silva/go-zen/v2
```

## Quick Start

```go
package main

import (
    "github.com/Pavan-Silva/go-zen/v2"
    "github.com/Pavan-Silva/go-zen/v2/middleware"
)

func main() {
    app := zen.New(":8080")
    app.Use(middleware.Recover, middleware.Logger)

    app.GET("/hello", func(c zen.Ctx) error {
        return c.String(200, "Hello, World!")
    })

    app.GET("/users/{id}", func(c zen.Ctx) error {
        id := c.Param("id")
        return c.JSON(200, map[string]string{"id": id})
    })

    app.Run()
}
```

Handlers return `error`. Return a response helper directly (`return c.JSON(...)`) or an `error` value; the engine turns non-nil errors into a JSON error response. Use `zen.BadRequest`, `zen.NotFound`, `zen.Unauthorized`, and `zen.Forbidden` for common cases. Middleware that replaces `c.Response` should call `c.Fail(err)` before restoring it so the error response reaches the wrapper.

### Installing features

`Use` adds per-request middleware; `Install` registers route bundles from add-on packages. Both are startup-time calls and work on any group:

```go
app.Install(openapi.New(), pprof.New())
app.Group("/internal").Install(pprof.New())
```

### Errors and shutdown

Customize error responses with `ErrorHandler`; it also receives engine-level errors such as body-limit rejections:

```go
app.ErrorHandler = func(c zen.Ctx, err error) {
    _ = c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
}
```

`Run`/`RunTLS` shut down on SIGINT/SIGTERM. For programmatic control, call `Shutdown(ctx)`; register cleanup with `OnShutdown`. Shutdown is idempotent and hooks run once after in-flight requests drain:

```go
app.OnShutdown(func() { db.Close() })

go app.Run()
// later:
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
_ = app.Shutdown(ctx)
```

Add structured request logging with the slog middleware:

```go
app.Use(middleware.SlogLogger(slog.Default()))
```

### Auth, RBAC, and API docs

Authentication, authorization, and docs are independent add-on packages. Install only what you use:

```go
import (
    "github.com/Pavan-Silva/go-zen/v2"
    "github.com/Pavan-Silva/go-zen/v2/auth"
    "github.com/Pavan-Silva/go-zen/v2/openapi"
    "github.com/Pavan-Silva/go-zen/v2/rbac"
)

authz := rbac.MustFile("configs/rbac.json").AddRoles(
    rbac.Role{Name: "editor", Permissions: []string{"posts:write"}, InheritsFrom: []string{"viewer"}},
)

app.Use(auth.Middleware(&auth.BasicAuth{
    Validate: func(username, password string) (*auth.User, error) {
        return &auth.User{ID: "1", Username: username, Roles: []string{"admin"}}, nil
    },
}, auth.SkipPaths("/health")))

app.GET("/admin", authz.RequireRole("admin"), func(c zen.Ctx) error {
    return c.JSON(200, auth.GetUser(c))
})

app.Install(openapi.New()) // or openapi.New(openapi.Config{SwagInstance: "v1"}) for swag init --instanceName v1
```

`auth.GetUser(c)` and `auth.GetClaim(c, key)` replace the old `Ctx` methods; the current user's roles are available as `auth.GetUser(c).Roles`. Use `rbac.HasRole`/`HasAnyRole`/`HasAllRoles` for role checks and `authz.HasPermission`/`HasAnyPermission`/`HasAllPermissions` for permission checks. Middleware is available as `authz.RequireRole`/`RequireAnyRole`/`RequireAllRoles` and `authz.RequirePermission`/`RequireAnyPermission`/`RequireAllPermissions`. Use `rbac.WithFile(...)` when you want an error instead of a panic. For OIDC, set `auth.OIDCAuth{SigningMethods: []string{"RS256"}, ClientID: "..."}`; token verification fails closed without an explicit algorithm allowlist. For custom docs paths or UI options, install `openapi.New(openapi.Config{...})` on the engine or any group.

### Binding payloads

Only request-body payloads are bound. Query params, path params, and headers are read with direct accessors.

```go
app.POST("/users/{id}", func(c zen.Ctx) error {
    var payload User
    if err := c.BindJSON(&payload); err != nil {
        return zen.BadRequest(err.Error())
    }

    id := c.Param("id")
    token := c.Header("Authorization")
    return c.JSON(201, payload)
})
```

## Documentation

Full docs at **[zen-docs-steel.vercel.app](https://zen-docs-steel.vercel.app)**.

## License

MIT
