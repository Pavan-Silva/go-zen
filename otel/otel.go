// Package otel provides OpenTelemetry server middleware for Zen.
package otel

import (
	"fmt"
	"net/http"
	"time"

	"github.com/Pavan-Silva/go-zen/v2"
	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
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
	tracerProvider   trace.TracerProvider
	meterProvider    metric.MeterProvider
	propagator       otelprop.TextMapPropagator
	skipper          zen.SkipFunc
	formatter        SpanNameFormatter
	metricAttributes MetricAttributesFunc
	withoutMetrics   bool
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

// WithMeterProvider sets the provider used to create server metric
// instruments. A nil provider is ignored; by default the OpenTelemetry global
// meter provider is used.
func WithMeterProvider(provider metric.MeterProvider) Option {
	return optionFunc(func(cfg *config) {
		if provider != nil {
			cfg.meterProvider = provider
		}
	})
}

// WithMetricAttributes adds low-cardinality attributes to server metrics. The
// callback runs after the downstream chain completes. A nil callback is
// ignored.
func WithMetricAttributes(fn MetricAttributesFunc) Option {
	return optionFunc(func(cfg *config) {
		if fn != nil {
			cfg.metricAttributes = fn
		}
	})
}

// WithoutMetrics disables server metrics. Spans are still recorded.
func WithoutMetrics() Option {
	return optionFunc(func(cfg *config) { cfg.withoutMetrics = true })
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

	var metrics *serverMetrics
	if !cfg.withoutMetrics {
		metrics = newServerMetrics(cfg.meterProvider)
	}

	return func(c *zen.Ctx) error {
		if cfg.skipper != nil && cfg.skipper(c.Request) {
			return c.Next()
		}

		start := time.Now()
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

		var (
			requestMetricAttrs   []attribute.KeyValue
			requestMetricRoute   string
			requestBodySize      int64
			requestBodySizeKnown bool
			recordMetrics        bool
		)
		if metrics != nil && metrics.enabled(ctx) {
			recordMetrics = true
			requestMetricAttrs = metricRequestAttrs(serverName, c.Request)
			requestMetricRoute = routeFromPattern(c.Request.Pattern)
			if c.Request.ContentLength >= 0 {
				requestBodySize = c.Request.ContentLength
				requestBodySizeKnown = true
			}
			activeSet := attribute.NewSet(requestMetricAttrs...)
			metrics.activeRequests.AddSet(ctx, 1, activeSet)
			defer metrics.activeRequests.AddSet(ctx, -1, activeSet)
		}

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

		if handlerErr != nil {
			span.RecordError(handlerErr)
		}
		if panicVal != nil {
			span.RecordError(fmt.Errorf("panic: %v", panicVal))
			// A panic is an error even when headers/body were already written
			// and the committed HTTP status would otherwise be Unset.
			code = codes.Error
		}
		span.SetStatus(code, desc)

		if recordMetrics {
			var extra []attribute.KeyValue
			if cfg.metricAttributes != nil {
				extra = cfg.metricAttributes(c)
			}
			finalSet := attribute.NewSet(metricFinalAttrs(requestMetricAttrs, status, requestMetricRoute, extra)...)
			metrics.requestDuration.RecordSet(ctx, time.Since(start).Seconds(), finalSet)
			metrics.responseBodySize.RecordSet(ctx, rw.written, finalSet)
			if requestBodySizeKnown {
				metrics.requestBodySize.RecordSet(ctx, requestBodySize, finalSet)
			}
		}

		if panicVal != nil {
			panic(panicVal)
		}
		return handlerErr
	}
}
