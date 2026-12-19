// Package otel provides OpenTelemetry server middleware for Zen.
package otel

import (
	"fmt"
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
	otelapi "go.opentelemetry.io/otel"
	otelprop "go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

const (
	// ScopeName is the OpenTelemetry instrumentation scope name used for
	// spans and metrics created by this package.
	ScopeName = "github.com/Pavan-Silva/go-zen/v2/otel"

	instrumentationVersion = "0.1.0"
)

// SpanNameFormatter builds the server span name for a request. It runs after
// route matching, before the request reaches the handler.
type SpanNameFormatter func(*zen.Ctx) string

// Option configures Middleware. Options are applied once when Middleware is
// called.
type Option interface {
	apply(*config)
}

type optionFunc func(*config)

func (fn optionFunc) apply(cfg *config) { fn(cfg) }

type config struct {
	tracerProvider trace.TracerProvider
	propagator     otelprop.TextMapPropagator
	skipper        zen.SkipFunc
	formatter      SpanNameFormatter
}

// WithTracerProvider sets the provider used to create spans. A nil provider is
// ignored; by default the OpenTelemetry global tracer provider is used.
func WithTracerProvider(provider trace.TracerProvider) Option {
	return optionFunc(func(cfg *config) {
		if provider != nil {
			cfg.tracerProvider = provider
		}
	})
}

// WithPropagators sets the text-map propagator used to extract inbound trace
// context. A nil propagator is ignored; by default the OpenTelemetry global
// propagator is used.
func WithPropagators(propagator otelprop.TextMapPropagator) Option {
	return optionFunc(func(cfg *config) {
		if propagator != nil {
			cfg.propagator = propagator
		}
	})
}

// WithSkipper skips middleware for requests the skipper matches. A nil skipper
// is ignored.
func WithSkipper(skipper zen.SkipFunc) Option {
	return optionFunc(func(cfg *config) {
		if skipper != nil {
			cfg.skipper = skipper
		}
	})
}

// WithSpanNameFormatter overrides the default server span name. A nil formatter
// is ignored.
func WithSpanNameFormatter(formatter SpanNameFormatter) Option {
	return optionFunc(func(cfg *config) {
		if formatter != nil {
			cfg.formatter = formatter
		}
	})
}

// Middleware returns OpenTelemetry server middleware. It extracts inbound
// trace context, creates a server span with HTTP semantic-convention
// attributes, records returned errors and panics, and captures the final
// response status and size.
//
// The application owns the OpenTelemetry SDK, providers, samplers, and
// exporters. serverName, when non-empty, overrides the server.address
// attribute; its non-default port, or the request Host port when serverName
// has no port, becomes server.port.
func Middleware(serverName string, opts ...Option) zen.HandlerFunc {
	cfg := config{}
	for _, opt := range opts {
		if opt != nil {
			opt.apply(&cfg)
		}
	}

	tracerProvider := cfg.tracerProvider
	if tracerProvider == nil {
		tracerProvider = otelapi.GetTracerProvider()
	}
	tracer := tracerProvider.Tracer(ScopeName, trace.WithInstrumentationVersion(instrumentationVersion))

	propagator := cfg.propagator
	if propagator == nil {
		propagator = otelapi.GetTextMapPropagator()
	}
	formatter := cfg.formatter
	if formatter == nil {
		formatter = defaultSpanNameFormatter
	}

	return func(c *zen.Ctx) error {
		if cfg.skipper != nil && cfg.skipper(c.Request) {
			return c.Next()
		}

		extracted := propagator.Extract(c.Request.Context(), otelprop.HeaderCarrier(c.Request.Header))

		rw := acquireResponseWriter(c.Response)
		c.Response = rw
		defer func() {
			c.Response = rw.ResponseWriter
			releaseResponseWriter(rw)
		}()

		ctx, span := tracer.Start(
			extracted,
			formatter(c),
			trace.WithSpanKind(trace.SpanKindServer),
			trace.WithAttributes(requestAttrs(serverName, c.Request)...),
		)
		c.Request = c.Request.WithContext(ctx)
		defer span.End()

		var handlerErr error
		var panicVal any
		func() {
			defer func() { panicVal = recover() }()
			handlerErr = c.Next()
		}()

		if handlerErr != nil && !rw.wrote {
			_ = c.Fail(handlerErr)
		}

		status := rw.status
		if panicVal != nil && !rw.wrote {
			status = http.StatusInternalServerError
		}

		span.SetAttributes(responseAttrs(status, rw.written)...)
		code, desc := serverStatus(status)
		span.SetStatus(code, desc)

		if handlerErr != nil {
			span.RecordError(handlerErr)
		}
		if panicVal != nil {
			span.RecordError(fmt.Errorf("panic: %v", panicVal))
		}

		if panicVal != nil {
			panic(panicVal)
		}
		return handlerErr
	}
}
