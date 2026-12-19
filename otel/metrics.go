package otel

import (
	"context"
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2"
	otelapi "go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	"go.opentelemetry.io/otel/semconv/v1.43.0/httpconv"
)

// MetricAttributesFunc returns additional low-cardinality attributes for
// server metrics. It runs after the downstream chain completes, so it observes
// the final request context and response state.
type MetricAttributesFunc func(*zen.Ctx) []attribute.KeyValue

type serverMetrics struct {
	activeRequests   httpconv.ServerActiveRequests
	requestDuration  httpconv.ServerRequestDuration
	requestBodySize  httpconv.ServerRequestBodySize
	responseBodySize httpconv.ServerResponseBodySize
}

func newServerMetrics(provider metric.MeterProvider) *serverMetrics {
	if provider == nil {
		provider = otelapi.GetMeterProvider()
	}
	meter := provider.Meter(ScopeName, metric.WithInstrumentationVersion(instrumentationVersion))

	activeRequests, err := httpconv.NewServerActiveRequests(meter)
	if err != nil {
		otelapi.Handle(err)
	}
	requestDuration, err := httpconv.NewServerRequestDuration(meter)
	if err != nil {
		otelapi.Handle(err)
	}
	requestBodySize, err := httpconv.NewServerRequestBodySize(meter)
	if err != nil {
		otelapi.Handle(err)
	}
	responseBodySize, err := httpconv.NewServerResponseBodySize(meter)
	if err != nil {
		otelapi.Handle(err)
	}

	return &serverMetrics{
		activeRequests:   activeRequests,
		requestDuration:  requestDuration,
		requestBodySize:  requestBodySize,
		responseBodySize: responseBodySize,
	}
}

func (m *serverMetrics) enabled(ctx context.Context) bool {
	if m == nil {
		return false
	}
	return m.activeRequests.Inst().Enabled(ctx) ||
		m.requestDuration.Inst().Enabled(ctx) ||
		m.requestBodySize.Inst().Enabled(ctx) ||
		m.responseBodySize.Inst().Enabled(ctx)
}

func metricRequestAttrs(serverName string, r *http.Request) []attribute.KeyValue {
	standard, _ := methodAttrs(r.Method)
	attrs := make([]attribute.KeyValue, 0, 8)
	attrs = append(attrs, standard)

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	attrs = append(attrs, semconv.URLScheme(scheme))

	host, port := serverAddressPort(serverName, r.Host)
	if host != "" {
		attrs = append(attrs, semconv.ServerAddress(host))
	}
	if port = requiredPort(r.TLS != nil, port); port > 0 {
		attrs = append(attrs, semconv.ServerPort(port))
	}

	attrs = append(attrs, protocolAttrs(r.Proto)...)
	return attrs
}

func metricFinalAttrs(reqAttrs []attribute.KeyValue, status int, route string, extra []attribute.KeyValue) []attribute.KeyValue {
	attrs := make([]attribute.KeyValue, 0, len(reqAttrs)+2+len(extra))
	attrs = append(attrs, reqAttrs...)
	attrs = append(attrs, semconv.HTTPResponseStatusCode(status))
	if route != "" {
		attrs = append(attrs, semconv.HTTPRoute(route))
	}
	attrs = append(attrs, extra...)
	return attrs
}
