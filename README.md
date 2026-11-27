# Zen

[![Go Reference](https://pkg.go.dev/badge/github.com/Pavan-Silva/go-zen/v2.svg)](https://pkg.go.dev/github.com/Pavan-Silva/go-zen/v2)

A lightweight HTTP framework for Go built on `net/http`, with a minimal API and batteries-included middleware.

> **Disclaimer:** Zen is built for learning and experimentation. It may contain bugs, incomplete features, or breaking changes. Use at your own risk in production environments.

## Features

- **`net/http.ServeMux` routing** - method-aware patterns, wildcards, native 404/405 with `Allow`, path cleaning, and subtree redirects
- **Payload binding** - `BindJSON` and `BindXML` decode request bodies with optional validation; read headers, path params, and query params through direct accessors
- **Explicit errors** - handlers and response helpers return `error`; return `c.JSON(...)` directly or a `zen.NewHTTPError(status, message)` to send a structured response
- **Pluggable validation** - `go-playground/validator` integration that runs automatically on bind; untagged fields are ignored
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

Handlers return `error`. Return a response helper directly (`return c.JSON(...)`) or an `error` value; when no response was committed, the engine turns non-nil errors into a JSON error response. Use `zen.NewHTTPError(status, message)` for status-bearing errors, or `&zen.HTTPError{Status: ..., Message: ..., Data: ...}` when `Data` is needed. Plain returned errors become 500. Explicit 5xx messages are preserved; other 5xx responses use the canonical status text.

### Installing features

`Use` adds per-request middleware; `Install` registers route bundles from add-on packages. Both are startup-time calls and work on any group:

```go
app.Install(openapi.New(), pprof.New())
app.Group("/internal").Install(pprof.New())
```

Profiling endpoints are **unauthenticated** and can expose heap, goroutine, and trace data. Mount `pprof.New()` only on a protected group or behind a private network boundary; never expose it publicly:

```go
app.Group("/internal", auth.Middleware(authenticator)).Install(pprof.New())
```

For HTTP methods without a dedicated helper (for example `TRACE` or `PROPFIND`), use `RouterGroup.Handle(method, pattern, handlers...)`; it takes the same zen handlers and group middleware as `GET`/`POST`. To reuse a standard-library handler, wrap it with `zen.FromHTTPHandler` so it stays in the zen handler chain:

```go
app.Handle("TRACE", "/echo", func(c zen.Ctx) error {
    return c.String(200, "trace")
})
app.GET("/metrics", zen.FromHTTPHandler(promhttp.Handler()))
```

### Errors and shutdown

`Ctx.Fail(err)` renders an error immediately through the response writer currently on the context. Middleware that wraps or replaces `c.Response` must call `c.Fail(err)` on a downstream error **before** restoring the original writer, so the error response passes through the wrapper. `Fail` is a no-op when the response is already committed or an error response has been rendered, so both middleware and the engine's final error path can call it safely:

```go
func wrapper(next zen.HandlerFunc) zen.HandlerFunc {
    return func(c zen.Ctx) error {
        original := c.Response
        w := &recordingWriter{ResponseWriter: original}
        c.Response = w
        err := c.Next()
        c.Response = original
        if err != nil {
            _ = c.Fail(err) // renders through w, before it is detached
        }
        return err
    }
}
```

Customize error responses with `ErrorHandler`; it also receives engine-level errors such as body-limit rejections:

```go
app.ErrorHandler = func(c zen.Ctx, err error) {
    _ = c.JSON(http.StatusInternalServerError, map[string]string{"error": err.Error()})
}
```

`Run` and `RunTLS(certFile, keyFile)` shut down on SIGINT/SIGTERM and return listen errors; a graceful shutdown returns nil. Both use the same shutdown path as `Shutdown(ctx)` and are single-use after `Shutdown` (create a new engine to restart). For programmatic control, call `Shutdown(ctx)`; register cleanup with `OnShutdown`. Shutdown is idempotent: hooks run at most once after in-flight requests drain, and are skipped when the shutdown context expires (the error is returned to the caller). Pass `zen.Config{DisableBanner: true}` to `zen.New` to suppress the startup banner (useful for embedded or non-interactive services):

```go
app.OnShutdown(func() { db.Close() })

go func() {
    if err := app.Run(); err != nil {
        log.Print(err)
    }
}()
// later:
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
_ = app.Shutdown(ctx)

// startup without the banner:
svc := zen.New(":8081", zen.Config{DisableBanner: true})
if err := svc.Run(); err != nil {
    log.Fatal(err)
}
```

Add structured request logging with the slog middleware:

```go
app.Use(middleware.SlogLogger(slog.Default()))
```

The add-on packages (`auth`, `rbac`, `openapi`, `scalar`, `pprof`) intentionally share the unexported `internal/log` and `internal/system` infrastructure so logging and version metadata stay consistent. Those helpers are implementation details, not public APIs; the add-ons otherwise remain independent of one another and of the core's auth/docs surface.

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

`auth.GetUser(c)` and `auth.GetClaim(c, key)` replace the old `Ctx` methods; the current user's roles are available as `auth.GetUser(c).Roles`. Use `rbac.HasRole`/`HasAnyRole`/`HasAllRoles` for role checks and `authz.HasPermission`/`HasAnyPermission`/`HasAllPermissions` for permission checks. Middleware is available as `authz.RequireRole`/`RequireAnyRole`/`RequireAllRoles` and `authz.RequirePermission`/`RequireAnyPermission`/`RequireAllPermissions`. Use `rbac.WithFile(...)` when you want an error instead of a panic; the option-style RBAC constructors were removed, but the constructor-style `rbac.WithFile`, `rbac.WithRoles`, and `rbac.MustFile` remain.

For OIDC, set `auth.OIDCAuth{SigningMethods: []string{"RS256"}, ClientID: "...", KeyFunc: ...}`: `SigningMethods` is an explicit allowlist of accepted JWT algorithms and, together with `KeyFunc`, is required unless `SkipTokenVerification` is true. Verification fails closed without both (and `none` is never accepted). JWT accepts HMAC signing methods only. API keys are read from the `X-API-Key` header (or `HeaderName`) by default; query-string credentials are opt-in via `auth.APIKeyAuth{QueryParam: "api_key", AllowQueryToken: true}` because URLs end up in logs, history, and `Referer` headers — prefer header auth when the client can set headers. If you create an `auth.NewInMemorySessionStore` with a positive TTL, it starts a cleanup goroutine — register `store.StopCleanup` with `app.OnShutdown` (or call it in tests) so it does not leak.

For custom docs paths or UI options, use the renamed `UIOptions` field and install `openapi.New(openapi.Config{SpecPath: "/spec.json", DocPath: "/reference", UIOptions: map[string]any{...}})` on the engine or any group; the former `SwaggerUIOptions` field name is gone.

### Binding payloads

Only request-body payloads are bound. Query params, path params, and headers are read with direct accessors. `BindJSON` and `BindXML` always run the configured validator after decoding; the default `go-playground/validator` ignores fields without `validate` tags. Use `SetValidator(nil)` to disable validation, or call `c.Validate(dest)` explicitly outside binding.

```go
app.POST("/users/{id}", func(c zen.Ctx) error {
    var payload User
    if err := c.BindJSON(&payload); err != nil {
        return zen.NewHTTPError(http.StatusBadRequest, err.Error())
    }

    id := c.Param("id")
    token := c.Header("Authorization")
    return c.JSON(201, payload)
})
```

### Environment helpers

`env.GetString`, `env.GetInt`, `env.GetBool`, and `env.GetDuration` fall back to the supplied default when a variable is unset, empty, or (for the typed getters) unparseable; the `env.MustGet*` variants panic in those cases. An empty string is treated as **unset**, never as a real value — use `os.Getenv` directly when an empty string is meaningful.

## Documentation

Full docs at **[zen-docs-steel.vercel.app](https://zen-docs-steel.vercel.app)**. Migration notes are in [CHANGELOG.md](CHANGELOG.md); only the v2.0.0 section describes the current API, earlier sections are historical.

## License

MIT
