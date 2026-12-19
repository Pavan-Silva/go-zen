// Package otel adds Echo/Fiber-style OpenTelemetry server middleware to Zen.
//
// Middleware extracts inbound trace context, starts a server span with HTTP
// semantic-convention attributes, records the final status, returned errors,
// and panics, and records server metrics when enabled. The application owns the
// OpenTelemetry SDK, exporters, samplers, and providers; by default the global
// tracer provider, meter provider, and propagator are used.
//
// Install the middleware on the engine to trace every request outcome,
// including matched routes, 404 and 405 responses, redirects, and body-limit
// errors, because Zen matches and dispatches through the root middleware chain:
//
//	app.Use(otel.Middleware("checkout"))
//
// Installing it on a group or route traces only matched routes attached to
// that group or route.
//
// The default span name is "METHOD /route" when a route matched and "METHOD"
// otherwise, using the matched route from http.Request.Pattern. Standard HTTP
// methods are uppercased; unknown methods use "HTTP". Span status is Error for
// 5xx and invalid statuses and Unset otherwise. Returned errors and panics are
// recorded on the span. Panics are repanicked after telemetry is finalized so
// outer recovery middleware still applies.
//
// When metrics are enabled, the middleware records http.server.request.duration
// (seconds), http.server.request.body.size (bytes, only when Content-Length is
// non-negative), http.server.response.body.size (bytes written), and
// http.server.active_requests (up/down counter). Active requests use
// request-time attributes; the other metrics use low-cardinality final
// attributes including status, matched route, and any attributes returned by
// WithMetricAttributes. WithoutMetrics disables meter and instrument creation.
//
// This package covers server middleware only. It does not configure the SDK,
// create exporters, instrument outbound transports (use otelhttp with request
// contexts), or record logs.
package otel
