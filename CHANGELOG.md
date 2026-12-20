# Changelog

All notable changes to this project are documented in this file.

> **Note:** The v2.1.0 section below describes the current API. The v2.0.0 section is the previous v2 release; where the two overlap, v2.1.0 supersedes it. Earlier sections are historical records of previous releases and may describe packages, constructors, or options that have since been removed or renamed.

## v2.1.0

### Added

- **errors**: `zen.ProblemDetails` and `zen.FieldError` describe the RFC 9457 error body, and `Engine.ProblemContentType` overrides the error media type (default `application/problem+json`)
- **rbac**: dynamic role resolver for tenant-specific or database-backed role definitions. `rbac.NewResolver(rbac.ResolverConfig{...})` calls `Resolve` for each permission check to load `rbac.Role` values for the request's roles, with no built-in cache (cache inside `Resolve` when needed), and reports failures through `OnError` with a configurable `ErrorStatus`. It exposes `RequirePermission`/`RequireAnyPermission`/`RequireAllPermissions`; the resolver must return every role definition needed to evaluate the requested names, including inherited parents
- **cache**: response cache add-on (`github.com/Pavan-Silva/go-zen/v2/cache`) with a pluggable `Store` contract, an in-memory default (`NewMemoryStore`), and `Cache.Middleware` for response caching with `Cache.Delete` for invalidation. Defaults are conservative: only `GET`/`HEAD` responses with status `200` are cached, and responses with `Set-Cookie`, `Vary`, `Range`, an upgrade or streamed body, an oversized body, or `Cache-Control: no-store` are not stored; `Authorization` requests are opt-in with `CacheAuthorized`. Misses are coalesced with singleflight, `ETag`/`If-None-Match` returns `304`, the memory store sweeps expired entries with a janitor, and store errors are reported through `OnError` and treated as misses. External stores (Redis, database) implement `Store`; the add-on depends only on `zen`
- **ratelimit**: `ratelimit.NewMemoryStore` accepts an optional `MemoryStoreConfig` with `MaxEntries` and `TTL` bounds plus a configurable `CleanupInterval`; the zero value remains unbounded for backward compatibility. `MemoryStore.Close` stops the TTL janitor idempotently. TTL timestamps are tracked separately so stores without a TTL keep the original single-map layout and hot path
- **otel**: optional OpenTelemetry server middleware add-on (`github.com/Pavan-Silva/go-zen/v2/otel`). `otel.Middleware(serverName, opts...)` extracts inbound trace context, creates HTTP server spans with semantic-convention attributes and span status, and records returned errors and panics. Server metrics (`http.server.request.duration`, `http.server.request.body.size`, `http.server.response.body.size`, and `http.server.active_requests`) are enabled by default. Configure providers, propagation, skipping, span naming, and metric attributes with `WithTracerProvider`, `WithMeterProvider`, `WithPropagators`, `WithSkipper`, `WithSpanNameFormatter`, and `WithMetricAttributes`; `WithoutMetrics` disables meter and instrument creation. The application owns the SDK, exporter, sampler, and provider
- **middleware**: `middleware.SecurityHeaders()` and `SecurityHeadersWithConfig` add baseline browser security headers: CSP, HSTS, `X-Content-Type-Options`, `X-Frame-Options`, `Referrer-Policy`, `Cross-Origin-Opener-Policy`, `Cross-Origin-Resource-Policy`, and `Permissions-Policy`. Headers already set are preserved, handlers can override them, and `Skipper` bypasses the middleware
- **client IP**: `Engine.IPExtractor` resolves the client IP for `c.ClientIP()`, request logs, `ratelimit.ClientIPKey`, and OTel `client.address` (while `network.peer.address` stays the direct peer). `Engine.SetTrustedProxies(proxies ...string) error` accepts IPs or CIDR ranges, honors `X-Forwarded-For` (walked right-to-left skipping trusted hops) with an `X-Real-IP` fallback only for trusted peers, returns an error for invalid entries without changing the extractor, and resets to the direct peer with no arguments. Echo-style constructors `ExtractIPDirect`, `ExtractIPFromXFFHeader`, and `ExtractIPFromRealIPHeader` accept `TrustLoopback`, `TrustLinkLocal`, `TrustPrivateNet`, and `TrustIPRange` options; any `func(*http.Request) string` can be assigned as a custom extractor
- **lifecycle**: `Engine.Close()` immediately closes listeners and active connections without waiting for in-flight handlers; it does not run `OnShutdown` hooks itself. Use it after a failed or timed-out `Shutdown` to force connections closed
- **middleware**: `middleware.ContextWithRequestID` and `middleware.RequestIDFromContext` so request IDs survive standard `context.Context` propagation
- **middleware**: cooperative request timeout middleware. `middleware.Timeout(duration)` and `middleware.TimeoutWithConfig` derive a context deadline from `c.Request.Context()`, return `zen.NewHTTPError(http.StatusServiceUnavailable, "request timeout")` when the downstream chain returns an error wrapping `context.DeadlineExceeded`, and leave the response writer untouched. Handlers must observe `c.Request.Context().Done()` and return `ctx.Err()`; explicit `*zen.HTTPError` values, `context.Canceled`, and other errors pass through unchanged. Long-lived routes such as WebSockets and SSE should bypass the middleware with `Skipper`

### Changed

- **banner**: the startup banner uses a compact lockup with the stacked Zen mark, version, and listening URL in the brand clay accent; `NO_COLOR` still removes every ANSI escape while preserving the layout
- **context**: `HandlerFunc` and `Engine.ErrorHandler` now take a pointer context (`func(*zen.Ctx) error`, `func(*zen.Ctx, error)`). The engine pools the whole `*Ctx`, and the context owns its response, request, routing match, response flags, inline value entries, and overflow map directly; the separate pooled `ctxState` is removed. `Ctx.Copy()` returns a fresh unpooled context with an independent mutex and cloned store while sharing stored values, and add-on callbacks now accept `*zen.Ctx`
- **router**: Zen now owns a compiled ServeMux-compatible router and one `Ctx`-native dispatch path. Patterns, precedence, escaping, path cleaning, 404/405 with `Allow`, redirects, `HEAD`, and `Request.Pattern`/path parameters match Go 1.27 `http.ServeMux`; public registration remains method+path through `GET`, `POST`, `PUT`, `PATCH`, `DELETE`, `HEAD`, `OPTIONS`, and `Handle`. Root `app.Use` middleware wraps every outcome, including matched routes, 404, 405, redirects, bad requests, and declared or streaming body-limit failures, while group and per-route middleware run only for matched routes
- **errors**: engine-handled errors now render RFC 9457 problem details as `application/problem+json`; `HTTPError` gains `Type`, `Title`, and `Errors`, validation failures from `BindJSON`/`BindXML` include field-level `errors` entries, and `JSONContentType` no longer governs error responses
- **rbac**: role checks are package-level (`rbac.RequireRole`, `rbac.RequireAnyRole`, `rbac.RequireAllRoles` and `rbac.HasRole`, `rbac.HasAnyRole`, `rbac.HasAllRoles`); permission checks remain on the definition-bearing `*Authorizer` (static) and `*Resolver` (dynamic), so the two sources stay explicit
- **context**: documented the `Ctx` concurrency contract: `Set`/`Get`/`Keys` synchronize the shared value store, while response helpers, `Fail`, `Next`, and middleware field changes must stay on one goroutine per request
- **request**: `zen.ClientIP(r)` is replaced by `zen.PeerIP(r)`, which returns the `RemoteAddr` peer host and ignores forwarding headers. `c.ClientIP()` honors `X-Forwarded-For`/`X-Real-IP` only through a configured `Engine.IPExtractor` (for example `SetTrustedProxies`); otherwise it returns the direct peer
- **ratelimit**: standard `RateLimit-Limit`, `RateLimit-Remaining`, and `RateLimit-Reset` headers are emitted when headers are enabled, which is now the default for both bare and configured middleware; `Config.IncludeHeaders` is replaced by `Config.DisableHeaders`. `Decision.ResetAfter` lets strategies report a reset duration explicitly, `RateLimit-Reset` is omitted when no reset is reported, and `Retry-After` is emitted on denials when `Decision.RetryAfter > 0` even with headers disabled. The token bucket's reset duration subtracts elapsed partial refill time, so it stays consistent with `Retry-After`. Default `ClientIPKey` uses `c.ClientIP`: the network peer address from `RemoteAddr`, or the IP resolved by `Engine.IPExtractor` when configured. `NewTokenBucket` defaults to a bounded memory store (100,000 keys, 10-minute TTL) instead of an unbounded one. `Ticker.Allow` respects context cancellation, reports `RetryAfter` only on denials, and returns an error after `Close` without draining buffered tokens
- **middleware**: hardened error, compression, CORS, request-ID, and timeout behavior. `Logger` and `SlogLogger` record panics with status `500` at error level before re-panicking, and `Logger` writes percent-escaped paths; `Logger`, `SlogLogger`, and `Compress` forward informational `1xx` responses (except `101 Switching Protocols`) without capturing them as the final status; `Recover` re-panics `http.ErrAbortHandler`; `Compress` preserves handler-set `Content-Encoding`, sets `Vary: Accept-Encoding` on uncompressed responses too, skips upgrade and `CONNECT` requests, and forwards `http.Hijacker`, `http.Pusher`, and `io.ReaderFrom`; the `Logger`/`SlogLogger` wrapper also forwards `http.Pusher` and `io.ReaderFrom` alongside `Unwrap` and `Hijack`; `RequestID` validates client IDs (1–128 URL-safe ASCII characters) and generator output; `CORS` panics on wildcard `"*"` with `AllowCredentials`, empty `AllowedMethods`, or negative `MaxAge`; `Timeout` restores the original `c.Request` after the chain, and 5xx error logs use the percent-escaped request path
- **otel**: hardened server instrumentation. `client.address` uses the resolved client IP from `c.ClientIP()` (`Engine.IPExtractor`, or the direct peer by default) while `network.peer.address` always remains the direct peer from `RemoteAddr`, HTTP/2 and HTTP/3 protocol versions normalize to `2` and `3`, informational `1xx` responses are forwarded without becoming the final status, request metric metadata is captured before handlers run, and a panic after a response is committed keeps the committed status attributes and metrics while marking the span status `Error`
- **cache**: `cache.New` defaults to a bounded in-memory store (10,000 entries) and skips allocating a store for negative TTLs; request `Cache-Control: max-age=0` bypasses caching, weak `ETag` comparison ignores `W/` on both sides, and the cache response writer forwards informational `1xx` responses, implements `Unwrap()` for `http.ResponseController`, and implements `io.ReaderFrom` through the cache pipeline so streamed bodies stay buffered
- **openapi**: repeated installs on multiple groups keep their own prefixed spec/docs/asset URLs, the asset endpoint no longer serves the raw `index.html` template or directory listings, and Scalar renders paths and UI options without rescanning substituted text. The default embedded framework version is now `2.1.0`
- **pprof**: `Config.Prefix` is cleaned before registration, normalizing leading, trailing, and repeated slashes so custom prefixes cannot create unclean route patterns
- **middleware**: root `app.Use` middleware wraps request dispatch, including unmatched paths, method mismatches, and request-body-limit errors. App-level middleware is separate from group/route middleware, so it runs once and also applies to routes registered before it.
- **lifecycle**: `OnShutdown` hooks now run once after every shutdown attempt, including timeouts and listen failures during `Run`/`RunTLS`, instead of being skipped when draining returned an error. `Run` and `RunTLS` return shutdown errors such as `context.DeadlineExceeded` instead of logging a timed-out drain and returning `nil`

### Removed

- **rbac**: `(*Authorizer).RequireRole`, `(*Authorizer).RequireAnyRole`, and `(*Authorizer).RequireAllRoles`; use the package-level `rbac.Require*` functions instead

## v2.0.0

### Added

- **ratelimit**: new add-on with a wiki-style ticker limiter and a store-backed token bucket, an atomic compare-and-swap store contract with an in-memory default for external DB/Redis adapters, and `ratelimit.Middleware` for per-request limits with configurable keys, skipping, headers, and denial handling. Dependencies flow one way: `zen` ← `ratelimit`; the core imports none of its types

### Changed

- **module**: moved to `github.com/Pavan-Silva/go-zen/v2` and requires Go 1.27; existing imports must add the `/v2` suffix
- **router**: replaced the custom radix tree with `net/http.ServeMux` for routing, including method matching, native 404/405 responses with `Allow`, path cleaning, and subtree redirects; route patterns now use `{name}` wildcards. `RouterGroup.Handle(method, pattern, handlers...)` registers routes for arbitrary HTTP methods (such as `TRACE` or `PROPFIND`) with regular zen handlers, and `zen.FromHTTPHandler` adapts an `http.Handler` into a zen `HandlerFunc` so standard-library handlers can take part in the zen handler chain
- **handlers**: `HandlerFunc` is now `func(Ctx) error` — `Ctx` is a small by-value handle instead of a heap-allocated pointer, so matched requests allocate only what `ServeMux` itself needs. Middleware can replace `c.Response` or `c.Request` before `c.Next()` to affect downstream handlers; wrapper middleware must call `c.Fail(err)` on a downstream error before restoring `c.Response` so the error response reaches the wrapper. `Fail` renders through the writer currently installed on the context and is a no-op once the response is committed or an error response was rendered. Response helpers (`JSON`, `String`, `XML`, `HTML`, `Error`, etc.) return their errors instead of logging them internally; return a helper directly (`return c.JSON(200, data)`) or an `error` value. `zen.HTTPError` carries a status, message, and optional `Data`; use `zen.NewHTTPError(status, message)` for explicit statuses and a struct literal when `Data` is needed. Plain returned errors become 500
- **binding**: removed `Bind`, `BindPathValues`, `BindQueryParams`, `BindHeaders`, `BindBody`, and `BindForm`. Only `BindJSON` and `BindXML` remain for request-body payloads; both always run the configured validator after decoding (the default validator ignores fields without `validate` tags), and use `Param`, `QueryParam`, `Header`, and the `net/http` request API for direct access. Multipart upload helpers (`FormFile`, `FormFiles`, `ReadFile`) remain available
- **json**: core request/response paths use `encoding/json/v2` with strict defaults (trailing data and duplicate keys are rejected); third-party auth/RBAC payloads and Scalar UI options keep `DefaultOptionsV1` compatibility
- **serializers**: `JSONSerializer` and `XMLSerializer` are now pure codecs: `Serialize` returns `([]byte, error)` and `Deserialize` reads from `io.Reader`; they no longer receive `*Ctx` or write to the response. Configure vendor media types with `Engine.JSONContentType` and `Engine.XMLContentType`. custom serializer responses return bytes and use the shared commit path while default JSON/XML keep their pooled encoder buffers
- **templates**: `LoadTemplates` accepts multiple `ParseFS` patterns, and `NewTemplates(*template.Template)` wraps preconfigured templates with custom `FuncMap`, delimiters, and options. `Render` returns `ErrNilTemplate` instead of panicking on a nil template, and executes into the pooled response buffer before committing so execution errors produce a clean 500 instead of a partial 200; a 20-round interleaved A/B measured `651→669 ns` (+2.7%) with unchanged allocations
- **request body limits**: removed the `BodyLimit` middleware; configure limits per engine with `Config.MaxRequestBodyBytes` (0 leaves bodies unlimited)
- **middleware**: removed the `RateLimiter`, `Timeout`, and `BodyLimit` middlewares
- **configuration**: engine/group configuration (routes, middleware, validator, serializers, limits) is startup-only and no longer guarded by an internal mutex; configure before `Run` or concurrent `ServeHTTP`. `Config.DisableBanner` suppresses the startup banner (handy for embedded services and non-interactive deployments) without changing signal handling or shutdown hooks
- **performance**: request-scoped values live directly in the pooled per-request `ctxState` (four inline entries plus map overflow), removing the separate store allocation and atomic pointer; the common `Set`/`Get` path is one allocation, matching Echo and beating std/Gin. `Ctx` remains a by-value handle because pooling it would add `Get`/`Put` work without removing an allocation. `QueryParam` reads the requested key directly from `RawQuery`; default JSON and XML responses encode into pooled buffers (buffers above 64 KiB are dropped instead of retained), while custom serializers now return bytes and write through the same commit path. Default error responses skip the serializer interface, the `HTTPError` copy, and the redundant body-limit scan, and use `jsontext.AppendQuote` instead of a hand-rolled escaper. Redundant JSON indentation options and the single-use full-error wrapper were removed, and `xml.go` now mirrors the JSON direct-buffer path. Response writes share one commit helper; `String`/`HTML` write a read-only byte view through `Blob` instead of probing `io.StringWriter`. An 8-round interleaved A/B measured custom JSON responses `289→235 ns` (-19%) and custom XML `825→762 ns` (-8%) with unchanged allocations; focused runs measured `String`/`HTML` 1.35–1.87% faster on text-heavy paths. Benchmarks now show std-level allocations on dispatch, middleware, JSON, XML, query, context-store, and error paths. Serializer selection and error rendering now share helpers; a 12-round interleaved A/B measured error responses `107.8→98.6 ns` (-8.5%) and unvalidated JSON binding `321.4→308.9 ns` (-3.9%) with flat std controls
- **lifecycle**: `Run` and `RunTLS(certFile, keyFile)` return startup listen errors (a graceful shutdown returns nil), handle SIGINT/SIGTERM, use the same shutdown path as `Shutdown(ctx)`, and are single-use after shutdown. `OnShutdown` hooks run at most once after in-flight requests drain, and are skipped when the shutdown deadline expires
- **packages**: add-ons are fully separated from the core. Identity and authentication live in `auth` (`auth.User`, `auth.Authenticator`, `auth.Middleware`, `auth.GetUser`, `auth.GetClaim`, `auth.RequireClaim`, skip helpers), authorization lives in `rbac` (`rbac.WithFile`, `rbac.WithRoles`, `rbac.MustFile`, `HasRole`/`HasAnyRole`/`HasAllRoles`, and `Authorizer.AddRoles`/`HasPermission`/`HasAnyPermission`/`HasAllPermissions`/`Require*`), swag/Scalar docs live in `openapi`, and profiling endpoints live in `pprof`. Dependencies flow one way: `zen` ← `auth` ← `rbac`, `zen` ← `openapi` ← `scalar`, and `zen` ← `pprof`; the core imports none of them. The add-ons intentionally share the unexported `internal/log` and `internal/system` helpers for consistent logging and version metadata, and package comments describe the same one-way flow
- **pprof**: moved out of `middleware` into its own add-on package with `pprof.New(pprof.Config{...})`; it installs via `app.Install(...)` like the other route bundles. The endpoints are unauthenticated by default, so mount them on a protected group or behind a private network boundary
- **docs UI**: `openapi.Config.SwaggerUIOptions` is renamed `UIOptions`; entries are still forwarded to `Scalar.createApiReference` and the scalar updater validates the customized `index.html` contract (logo, version placeholder, and scalar.js) before opening a PR
- **naming**: the engine variable is consistently named `app` in examples and tests (`app.GET`, `app.Use`, `app.Install`)
- **feature installation**: `Use` adds per-request middleware; `Install` registers route bundles from add-ons. Both are variadic startup-time calls available on the engine and any router group, so a feature mounted on a subgroup gets that group's prefix and middleware. Add-ons implement the one-method `zen.Installer` interface; `app.Install(openapi.New())` and `app.Install(pprof.New())` replace the add-on-specific registration functions
- **addon api**: `app.Use(zen.EnableAuth(...))` becomes `app.Use(auth.Middleware(...))`; `c.GetUser()`/`c.GetClaim(k)` become `auth.GetUser(c)`/`auth.GetClaim(c, k)`; `Engine.EnableRBAC*()` becomes `rbac.WithFile(...)` or `rbac.WithRoles(...)` returning an `Authorizer`, with `authz.AddRoles(...)` for chaining and the full `Require*` family for middleware; current roles remain available through `auth.GetUser(c).Roles`; `user.HasPermission(p)` becomes `authz.HasPermission(user.Roles, p)`; `app.EnableAPIDocs()` becomes `app.Install(openapi.New())` (`openapi.New(openapi.Config{SwagInstance: "v1"})` for a named swag instance)

### Removed

- `internal/bytesconv` unsafe string/byte conversion helpers
- `FromRequest` and the per-request `ResponseWriter` tracker; `Ctx` is passed directly to handlers and middleware
- `trackedWriter`, including its `FlushError`/`Hijack` forwarding layers. Return an error before writing a response; the engine no longer suppresses errors committed after a write
- `NoRoute` and `NoMethod`; `ServeMux` now owns 404/405 responses and `Allow` headers. Root middleware does not run for unmatched paths or method mismatches
- the custom fallback adapters and reverse trailing-slash redirect. ServeMux redirects only one way for leaf routes; register both variants if both must match
- legacy `:param` and `*path` wildcard normalization; route patterns must use ServeMux syntax (`{name}`, `{name...}`)
- `RouterGroup.HandleRaw` and `zen.WrapMiddleware`; the handler API is now entirely `func(Ctx) error`. Use `RouterGroup.Handle` for arbitrary HTTP methods with zen handlers, or `zen.FromHTTPHandler` to adapt an `http.Handler` into a zen handler. File serving uses an internal `http.Handler` bridge and API docs mount `zen.HandlerFunc` adapters from the `openapi` package; `Engine` still implements `http.Handler` so zen apps can be mounted in any standard server or mux
- root-package auth/docs surface: `Engine.EnableAuth`, `Engine.EnableRBAC`, `Engine.EnableRBACRoles`, `Engine.EnableAPIDocs`, `zen.User`, `zen.Authenticator`, `zen.EnableAuth`, `Ctx.GetUser`, `Ctx.GetClaim`, `User.Has*`, `zen.Require*`, `zen.Skip*`, `zen.OpenAPIConfig`, and `zen.NewOpenAPI` — use the `auth`, `rbac`, and `openapi` packages instead
- `RunE` and `RunTLSE`; `Run` and `RunTLS` now return startup errors directly
- `Ctx.Params()` and its internal wildcard-name parser/cache; use `Param`, which reads `r.PathValue`, instead
- `Engine.EnableAutoValidation()`; `BindJSON` and `BindXML` now always run the configured validator after decoding, like Gin and Echo
- HTTP error constructors `zen.BadRequest`, `zen.NotFound`, `zen.Unauthorized`, `zen.Forbidden`, `zen.InternalServerError`, and `zen.RequestEntityTooLarge`; use `zen.NewHTTPError(status, message)` instead
- add-on registration helpers: `openapi.Enable`, `(*openapi.OpenAPI).RegisterRoutes`, `middleware.RegisterPprof`, `middleware.RegisterPprofWithConfig`, and `middleware.DefaultPprofConfig` — install `openapi.New()` and `pprof.New()` with `RouterGroup.Install`
- RBAC global registration and option-style constructors: `rbac.New`, `rbac.Apply`, `rbac.Must`, `rbac.Option`, `rbac.DefaultConfigPath`, `rbac.WithFile`/`rbac.WithRoles` as `rbac.Option` values, package-level `rbac.HasPermission`/`rbac.Require*` and the one-shot `registered` guard. The constructor-style `rbac.WithFile`, `rbac.WithRoles`, and `rbac.MustFile` remain: create an `Authorizer` with one of them, use `AddRoles` to merge definitions, and call its `Has*`/`Require*` methods
- `auth.HashPassword` and `auth.ValidatePassword`; hash passwords in your application with a library you choose and validate them in your own `BasicAuth.Validate` function

### Fixed

- `Ctx.Set` values are now visible to outer middleware and to `ErrorHandler`; the request-scoped store lives in shared per-request state, so replacing `c.Request` with a derived request does not lose values. Auth denials flow through the engine's structured JSON error path, and BasicAuth emits its `WWW-Authenticate` challenge on 401
- RBAC role graphs are per-`Authorizer` instead of a package global; inheritance resolves across roles added by both `WithFile` and `WithRoles`, and middleware captures its `Authorizer` without a context lookup. `RequireRole("")` rejects empty role names
- `Logger`, `SlogLogger`, and `Compress` render returned handler errors through their response wrappers via `Ctx.Fail`; `Flush` commits 200 in the logger and compression wrappers
- errors returned after a response is committed through zen response helpers no longer append a second body; bind and validation failures return 400, body-limit failures through `BindJSON`/`BindXML` return a 413 `HTTPError`, and explicit 5xx `HTTPError` messages are preserved
- `ServeHTTP` returns a structured 400 instead of dereferencing a nil request; `Ctx.Validate` and multipart helpers likewise handle nil contexts/requests without panicking
- Scalar UI option keys are quoted as JSON literals, so non-identifier keys cannot break or inject into the generated script
- `openapi.AssetsHandler` resolves its asset prefix per request, so a handler obtained before `Install` still serves the installed path
- `XML` buffers serialization before committing headers, so encode errors return a clean structured 500 instead of a partial 200
- authentication rejects nil mapped users and identities with an empty subject; JWT accepts HMAC signing methods only; JWT and OIDC reject tokens without a valid `exp`, and `JWTAuth.Generate` rejects non-positive expiry durations; OIDC requires an explicit `SigningMethods` allowlist, validates `aud`/`iss` from `ClientID`/`Issuer`, preserves verified token claims alongside userinfo, rejects a token `sub` that differs from the userinfo subject, and validates HTTP(S) endpoints. OAuth2 rejects missing introspection endpoints and negative `exp` values. Role claims accept `[]any`, `[]string`, and single-string values
- session expiry is re-checked under the write lock and empty session IDs are rejected; `InMemorySessionStore` handles zero/nil receivers and nil users, deep-copies nested claims, and `SessionAuth` rejects nil users from custom stores; OIDC rejects invalid parsed tokens; OAuth2 treats a token expiring in the current second as expired
- `auth.RequireClaim` compares claim values by type and value instead of `fmt.Sprint`, so unrelated types such as string `"true"` and boolean `true` no longer match while numeric types (including JSON numbers) still compare by exact numeric value
- `rbac.Resolver` reports resolve failures through `OnError` for direct `AuthorizerFor` calls as well as middleware, and no longer caches resolutions internally
- API key authentication reads query parameters only when `AllowQueryToken` is explicitly set (with `QueryParam` configured), avoiding accidental credential leakage through URLs
- the startup banner honors `NO_COLOR`; docs describe Swagger 2.0 (the format swag emits), not OpenAPI 3.0.3

### Documentation

- the canonical v2 documentation covers the current API contracts: `Ctx.Fail`, `Config.DisableBanner`, `Run`/`RunTLS`, `RouterGroup.Handle`, `zen.FromHTTPHandler`, `zen.NewHTTPError`, OIDC `SigningMethods` fail-closed behavior, the `UIOptions` rename, and the warning that pprof endpoints are unauthenticated
- `auth.NewInMemorySessionStore` with a positive TTL starts a cleanup goroutine; register `StopCleanup` with `Engine.OnShutdown` (or call it in tests) so it does not leak
- API keys are read from the header by default; `auth.APIKeyAuth.AllowQueryToken` plus `QueryParam` is an explicit opt-in for query-string keys, which can leak through logs and history
- `env` treats empty strings as unset: `Get*` falls back to the default and `MustGet*` panics; use `os.Getenv` directly when an empty value is meaningful
- add-ons intentionally share the unexported `internal/log` and `internal/system` infrastructure; the historical changelog sections below v2.0.0 are not a guide to the current API

### Maintenance

- CI builds, vets, and tests every push and pull request with the Go version from `go.mod`; releases run the same checks before creating a GitHub release, and the Scalar UI updater validates its asset contract and tests the tree before opening a PR

## v1.6.0

### Changed

- **bind**: removed the unused `FormError` type (no production path ever returned it)
- **template**: removed the test-only internal `renderWriter` helper
- **auth**: JWT/OAuth2/OIDC providers no longer duplicate the HTTP+JSON request dance — a shared `fetchJSON` helper backs token introspection and userinfo lookups; JWTs verify through a single extracted `keyFunc`; the default claim mapper falls back to the `sub` claim for `Username` when no `username`/`name` claim is present
- **middleware**: `Logger` pad helper names now match their behavior; `Compress` drops the redundant pool parameter on its finalizer; `CORS` reads the Origin header via `Header.Get` and always emits `Access-Control-Max-Age`, and `RateLimiter` reports the exact (floor) remaining token count instead of `ceil`
- **system**: the startup banner builds the listen URL with `net.JoinHostPort`, fixing the clickable link for IPv6 listeners (e.g. `[::1]:8080`)
- **rbac**: dropped the redundant `hasFile` option flag and hoisted the cycle-detection map out of the per-role permission loop
- **rbac**: the RBAC registry, permission checks, and config loading live in a standalone `rbac` package (no dependency on the zen core). Role sources are unified behind `rbac.Apply` with `rbac.WithFile` (JSON config) and `rbac.WithRoles` (inline definitions); `rbac.Role` describes a role, `rbac.HasPermission` answers checks, and `rbac.DefaultConfigPath` is the default file. The engine exposes two entry points: `Engine.EnableRBAC()` (or `Engine.EnableRBAC("path")`) loads role definitions from a JSON config file, and `Engine.EnableRBACRoles(rbac.Role{...})` registers programmatic definitions from any source (code, database, remote service) — the two combine in any order; `User.Has*` checks resolve through it
- **auth → zen**: authentication and authorization middleware moved out of `auth` into the root `zen` package. `EnableAuth` and `c.GetUser()` handle authentication; claim access moved to `c.GetClaim(key)`; `RequireRole`/`RequireAnyRole`/`RequireAllRoles`, `RequirePermission`/`RequireAnyPermission`/`RequireAllPermissions`, `RequireClaim`, `SkipPaths`, `SkipPrefixes`, and `SkipMethodsAndPaths` are package-level functions of `zen`
- **auth**: the package is now a providers-only addon that implements `zen.Authenticator` and returns `*zen.User`. `auth.User` and `auth.Authenticator` remain available as aliases of the root types; `auth` provides JWT, OAuth2, OIDC, Basic, API key, session, and password providers only
- **auth**: authorization is now a single roles model — roles define permissions, users carry only roles. `User.Authorities` is replaced by `User.Roles` (exact role names, no `ROLE_` prefix normalization). `RequireRole`/`RequireAnyRole`/`RequireAllRoles` check `User.Roles` directly; `RequirePermission`/`RequireAnyPermission`/`RequireAllPermissions` resolve permissions through the role registry. The old `RequireAuthority` helpers are removed — permissions are no longer carried on the user, they belong to roles
- **auth**: `DefaultUserMapper` maps a JWT `roles` (array) or `role` (single) claim into `User.Roles`; `scope`/`authorities` claims remain in `User.Claims` for business logic and are not used for authorization
- **auth**: `EnableAuth` now panics when passed more than one `SkipFunc` instead of silently dropping the extras (fail-fast, matching `EnableRBAC`)
- **response**: `HTML`, `String`, `Blob`, `JSON`/`JSONPretty`, `XML`, `Stream`, and `Render` share a single `writeResponse` helper (commit content-type, commit status, write) and the shared content types are single constants
- **middleware**: a shared `skipIfSkipped` helper replaces the six-line skipper guard duplicated across timeout, body-limit, cross-origin-protection, request-id, and rate-limit middlewares; `BodyLimit`, `Csrf` (CrossOriginProtection), and `Recover` emit their error responses through `Ctx.Error` instead of hand-writing status text; `Timeout`'s response writer extracts the status-commit and timed-out-rejection logic into `commitHeader`/`rejectIfTimedOut`; `CORS` collapses the origin/`Vary` branching; removed the dead `level` field from the pooled `compressResponseWriter`
- **router**: removed the dead `fullPath` field on the route-lookup result (`nodeValue`); callers only read handlers and the TSR flag
- **env**: the typed `Get`/`MustGet` readers share generic `lookupEnv`/`mustEnv` helpers instead of each repeating the parse-and-fallback shape

### Added

- **engine lifecycle**: `Engine.Shutdown(ctx)` stops the server programmatically and is idempotent; `Engine.OnShutdown(hooks...)` registers cleanup callbacks that run once after connections drain, on signal-driven, explicit, or failed-start exits
- **errors**: `Engine.ErrorHandler func(Ctx, error)` overrides the default JSON error response for handler and engine-level errors
- **middleware**: `middleware.SlogLogger(logger...)` emits one structured `log/slog` record per request with method, path, status, duration, client IP, response size, and request ID when available
- **openapi → zen**: OpenAPI documentation serving moved into the root `zen` package — `Engine.EnableAPIDocs(opts ...any)` serves the generated OpenAPI spec (`/openapi.json`) and Scalar documentation UI (`/docs`) with no import side effects. Options are an optional `OpenAPIConfig` and/or `func(*OpenAPIConfig)`; the addon constructor is `zen.NewOpenAPI(OpenAPIConfig{})`, whose `RegisterRoutes(*RouterGroup)` mounts the routes on the engine's root group or any subgroup. The embedded UI assets stay in the `scalar` package (`scalar/assets/`) for `//go:embed`
- **engine**: `Engine.EnableAuth(authenticator, ...SkipFunc)` installs authentication middleware in one call, equivalent to `r.Use(zen.EnableAuth(...))`
- **auth**: `User.HasRole`/`HasAnyRole`/`HasAllRoles` and `User.HasPermission`/`HasAnyPermission`/`HasAllPermissions` boolean checks
- **request**: package-level `ClientIP(*http.Request)` extracts the client IP (X-Forwarded-For → X-Real-IP → RemoteAddr); `Ctx.ClientIP()` delegates to it

## v1.5.1

### Fixed

- **compress**: a handler that panicked after writing no longer masks the failure as `200 OK` — when nothing reached the wire yet the partial buffer is discarded so recovery middleware emits a clean 500; once the gzip stream is committed it is closed cleanly instead of being left corrupt (the panic is always re-raised for outer recovery)
- **compress**: `Accept-Encoding` parsing now inspects *all* header values (a client sending multiple `Accept-Encoding` lines used to silently disable compression), honors q-values (`gzip;q=0` is no longer compressed, RFC 9110), matches tokens case-insensitively (`GZIP`, `x-gzip`), and supports the `*` wildcard
- **cors**: only genuine preflights are intercepted — an OPTIONS request is treated as a preflight solely when it carries `Access-Control-Request-Method` (per the Fetch spec, matching echo/fiber); plain OPTIONS requests with an Origin header now reach registered OPTIONS handlers instead of getting an empty 204
- **pprof**: profile endpoints now serve their dedicated `pprof.Handler(name)` instead of `pprof.Index`, which resolves profile names by trimming a hardcoded `/debug/pprof/` prefix — custom `PprofConfig.Prefix` values (e.g. `/prof/heap`) returned the HTML index page instead of the requested profile
- **auth**: the Bearer auth-scheme is matched case-insensitively per RFC 7235 §5.1 — lowercase `bearer <token>` headers are accepted by JWT/OAuth2/OIDC authentication instead of failing with "invalid authorization header format"
- **middleware**: `Logger` never restored `c.Response` after wrapping it, leaving the context pointing at a pooled wrapper whose embedded writer was nil — any middleware running outside the logger that touched `c.Response` after `Next()` panicked with a nil pointer dereference
- **middleware**: `Logger` now logs from a deferred call, so requests that panic still produce an access-log entry and the pooled response writer is returned exactly once on every path
- **auth**: `DefaultUserMapper` skips non-string and empty role claim entries instead of leaving empty holes in `Authorities`; `(User).RequireAuthority("")` never grants access even if an empty string is present in the list
- **openapi**: `uiHTML` no longer writes to package-level state from request goroutines (latent data race)
- **bind**: `BindPathValues`, `BindQueryParams`, `BindBody`, and `BindHeaders` are now context-level methods (`c.BindPathValues(&dest)`) — they were mistakenly exposed as package-level functions in v1.4.0

### Maintenance

- Startup banner redesigned, Banner now shows a clickable http://localhost link instead of a bare port (wildcard hosts like `:8080` or `0.0.0.0:3000` are normalized to `localhost`); servers started with `RunTLS` show an https:// link
- New scalar api reference default config to hide premium/online features etc.
- Unified logger and internal/log timestamp format

## v1.5.0

### Features

- `openapi` now serves swaggo-generated documentation through zen's embedded Swagger UI — annotate handlers with `// @Summary`-style comments, run `swag init`, import the generated docs package, and serve with the unchanged two-liner (`doc := openapi.New(openapi.Config{})`; `doc.RegisterRoutes(r)`). New `Config.SwagInstance` selects a named instance (default `swagger`, matching `swag init --instanceName`); spec JSON is read via `swag.ReadDoc` and cached
- The embedded documentation UI switched from Swagger UI to Scalar (`@scalar/api-reference`, self-hosted bundle — no CDN or internet required). The zen topbar is unchanged; `Config.SwaggerUIOptions` entries are now forwarded to `Scalar.createApiReference`. Adds ~3.6 MB to binaries embedding `openapi`

### Breaking

- `openapi` rewritten as a swaggo serving adapter — the built-in spec generator is gone: removed `RouteInfo`, `RouteInfoBuilder`, `RI`, `Register` and the per-method helpers, `OpenAPI.Group`, `SecurityScheme`/`OAuthFlows` types, and the `Config` fields `Title`, `Version`, `Description`, `SecuritySchemes`, and `DefaultSecurity`; that metadata now comes from swag annotations (`@Summary`, `@Param`, `@Success`, `@securityDefinitions`, ...). `SpecJSON` returns `([]byte, error)` and serves 503 with a JSON error body when no swag documentation is registered
- `rbac.RegisterRoles`, `rbac.LoadConfig`, and `rbac.Config` are removed and `rbac.RoleConfig` is renamed `rbac.Role` — the rbac package now exposes `rbac.Apply` with `rbac.WithFile` and `rbac.WithRoles`. On the engine, `Engine.EnableRBAC` takes at most one config file path (`Engine.EnableRBAC("rbac.json")`; no argument loads `configs/rbac.json`), and programmatic definitions are registered through `Engine.EnableRBACRoles(rbac.Role{...})` instead of mixing both kinds through a single variadic argument list
- Removed `zen.FromContext` — use `zen.FromRequest(r)`, which is equivalent
- Removed `auth.Middleware` — use `zen.EnableAuth` or `zen.MiddlewareWithSkipper`
- Removed `auth.WithAuth` — use `auth.WithAuthFunc`, which additionally provides the authenticated user
- Removed `auth.Authorities` — declare authority slices directly (`[]string{...}`)
- Removed `auth.GenerateJWT` and `auth.ParseJWT` — use `(JWTAuth).Generate(claims, expiry)` and `(JWTAuth).Parse(token)`, which reuse the adapter's configured `Secret` and `SigningMethod` instead of requiring them again

### Fixed

- `rbac`: inheritance now resolves against every registered role, not just the roles in a single call. A role can inherit from one defined in a separate `EnableRBAC`/`Apply` batch or config file; such cross-batch inheritance previously registered the role without its inherited permissions
- `Group("/")` no longer panics with an index-out-of-range error; empty and "/" prefixes now inherit the parent group prefix unchanged instead of producing double-slash route paths

### Maintenance

- request: `QueryParam` single-key lookups now scan the raw query string directly instead of building the full `url.Values` map — 192ns/437B/4 allocs → 86ns/4B/0 allocs per lookup pair; the map is still built and cached by `QueryParams()`, and results match `url.Values.Get` semantics (first value wins, escapes decoded)
- auth: RBAC, ABAC, and PBAC middlewares now share a single `authorize` helper instead of repeating the user lookup / 403 boilerplate
- router: radix tree internals refactored — traversal no longer reassigns method receivers (explicit local cursors), the triplicated backtracking loop extracted into `backtrack`, and the duplicated param-append block into `appendParamValue`; no behavior change

## v1.4.0

Consolidates all work since the v1.3.0 release, including the framework-wide audit.

### Features

- `BindPathParams`, `BindQueryParams`, `BindHeader` auto-validation — all 8 bind methods now validate when auto-validation is enabled
- `c.Validate()` on `*Ctx` — explicit per-request validation, nil-safe when no validator is set
- `e.Validate()` on `*Engine` — standalone validation for use outside request handlers
- `ClientIP()` on `*Ctx` — checks `X-Forwarded-For` → `X-Real-IP` → `RemoteAddr`
- `Params()` on `*Ctx` — returns all matched path params as `map[string]string`
- `QueryParams()` on `*Ctx` — returns all query params as `map[string][]string`
- `DefaultQuery(key, default)` on `*Ctx` — fallback when query param is absent or empty
- `DefaultParam(key, default)` on `*Ctx` — fallback when path param is absent or empty
- `HeaderXRequestID` constant on `zen` package — canonical request ID header name
- Request ID middleware — injects unique ID per request via configurable header
- Request timeout middleware — `middleware.Timeout()` with configurable duration and skipper
- Template rendering — `LoadTemplates()` and `c.Render()` / `RenderWriter()` for HTML templates
- `JSONPretty()` on `*Ctx` — indented JSON response with two-space indentation
- `IsAjax()` on `*Ctx` — checks `X-Requested-With: XMLHttpRequest` header
- `ContentType()` on `*Ctx` — returns parsed MIME content type without parameters
- Testing utilities — `NewTestRequest()` and `NewTestRequestWithBody()`

### Breaking

- Removed package-level `zen.Validate()`, `zen.SetValidator()`, `zen.EnableAutoValidation()`, `zen.DefaultValidator()` — use per-instance equivalents on `*Engine` instead
- Validator moved from `global/atomic.Pointer` to plain `Validator` field on `Engine` — match Echo's pattern, do not mutate after server start
- All validation types and methods consolidated into `validate.go`

### Fixes

- Removed validator mutex — `Validate` now uses atomic `sync.Uint32` for race-free config reinit
- Request ID middleware uses `zen.HeaderXRequestID` constant
- **OIDC fail-closed**: removed the swallowed `errOIDCJWTVerificationSkipped` path — when `SkipTokenVerification` is false, `Authenticate` now requires `KeyFunc` and returns `ErrOIDCKeyFuncNotConfigured` instead of silently accepting unverified tokens
- **Compress middleware**: teardown moved into a `defer` so a downstream panic (e.g. with `Recover`) yields a real 500 instead of a silent empty 200; `WriteHeader` is now first-wins; `Vary` uses `Add` instead of `Set`; `Flush()` switches to direct streaming so SSE events deliver immediately instead of being held behind the 1KB compression buffer; pooled writer is fully reset between requests; status-only responses (e.g. 204/304) are no longer rewritten to 200 by the deferred flush
- **CORS middleware**: `Vary: Origin` is appended with `Add` instead of `Set` so pre-existing `Vary` values (e.g. from the compress middleware or the handler) are preserved
- **Timeout middleware**: rewritten around a background timer — once the deadline passes the response is marked timed out, the next write emits a 504 Gateway Timeout, and the handler's own write path (or teardown) produces it, so no goroutine-per-request or concurrent writer access
- **Rate limiter**: `lastSeen` migrated to `atomic.Int64` so per-request hits no longer take the shard write lock; negative `Limit` now falls back to 100 instead of panicking in `x/time/rate`
- **Router**: 404/405/trailing-slash-redirect responses now run through the root middleware chain; `ServeHTTP` guards against a bad pooled type; missing-method route registration panics with a clear message
- **Bind**: recursion depth guard prevents stack overflow on self-referencing structs; nil-`Ctx` guards; path param map preallocated to param count; empty values skipped during unmarshal; struct fields that are unexported are skipped instead of panicking during binding (`reflect.Value.Interface` on unexported fields)
- **JSON/XML deserialize**: nil `Request.Body` no longer errors
- **Multipart**: nil `*FileHeader` entries skipped instead of panicking
- `Ctx.Copy()` — preserves the engine and copies matched path params so copies stay request-independent
- `Ctx.Keys()` — data race fixed (RLock covers nil/len checks)
- `Attachment()` — `Content-Disposition` filename URL-escaped to prevent header injection
- **OpenAPI UI**: literal `%` characters in the embedded Swagger UI HTML are no longer corrupted by `fmt.Sprintf` (replaced with `strings.Replace`)
- **OpenAPI paths**: catch-all route params (e.g. `{path...}`) now emit the param name without the trailing `...`
- **InMemorySessionStore**: background cleanup goroutine can be stopped via `StopCleanup()` so stores created with a TTL no longer leak a goroutine

### Performance

- Path param binding preallocates the params map to the matched param count

### Documentation

- Updated routing docs with `Params`, `QueryParams`, `DefaultQuery`, `DefaultParam`, `ClientIP`
- Updated request-id docs to show response header retrieval pattern (`c.Response.Header().Get(zen.HeaderXRequestID)`)
- Updated context docs to reference `zen.HeaderXRequestID`
- Added request-id, timeout, and middleware docs for all new features
- Updated responses docs with Template and JSONPretty
- Updated routing docs with IsAjax and ContentType
- Updated middleware docs with full example stack

### Testing

- Added regression tests for `time.Time` query binding via the `format` tag and for middleware registered after route registration

## v1.3.0

### Features

- Custom radix tree router — replaces the old router with per-method radix tree for zero-allocation path params, backtracking, trailing-slash redirect, and 405 detection
- PBAC (Policy-Based Access Control) support in auth package
- OpenAPI auto-generation with embedded Swagger UI for offline access
- Custom validator registration support
- Swagger UI extra options and update workflow
- RequireClaim helper for JWT auth

### Fixes

- radix tree panic under specific route patterns
- Graceful shutdown signal leak
- SSE event terminator — browser EventSource no longer buffers indefinitely
- Data race in context.Get()/Keys() — nil/len checks moved inside RLock
- Data race on defaultLogger — migrated to sync/atomic.Pointer
- url.QueryUnescape → url.PathUnescape for path param decoding (fixes `+` decoded as space)
- HEAD fallback params contamination — saved/restored psLen/skipLen around HEAD tree lookup
- Content type header allocation improvements
- Optimized auto-validation path
- Simplified validation logic
- Graceful handling of missing Swagger UI assets
- Header binding merged with existing binding logic

### Performance

- Zero-allocation routing path
- Logger delegates to slog.Log() — removes one allocation per call and fragile skip-depth
- Console handler replaces slog.NewTextHandler — level-colored output, sync.Pool buffer reuse, zero additional allocations
- Optimized CORS, SSE, and rate-limit middleware
- Reduced response header allocations

### Logger

- Colored output with custom consoleHandler (FATAL=bold red, ERROR=red, WARN=yellow, INFO=green, DEBUG/TRACE=gray)
- Timestamp added to middleware logs (`[ZEN] 2026/07/10 - 10:04:04`)
- Column-aligned output (rightPad/leftPad) for status, duration, IP, method
- Terminal detection via ModeCharDevice + NO_COLOR env var support
- slog levels: FATAL, ERROR, WARN, INFO, DEBUG, TRACE

### Documentation

- Comprehensive doc comments across all packages (system, env, openapi, auth, logger, middleware)
- Fixed factual errors in router.go comments
- Updated README with features, installation, and quick start

### Maintenance

- Upgraded dependencies
- Updated naming conventions across codebase
- Refactored RBAC and auth implementations
