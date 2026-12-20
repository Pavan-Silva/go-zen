package otel

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Pavan-Silva/go-zen/v2"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	noopmetric "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"
)

type metricObservation struct {
	name  string
	value float64
	attrs attribute.Set
}

type metricRecorder struct {
	mu              sync.Mutex
	meterCount      int
	meterNames      []string
	instrumentNames []string
	observations    []metricObservation
}

func (r *metricRecorder) addMeter(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.meterCount++
	r.meterNames = append(r.meterNames, name)
}

func (r *metricRecorder) addInstrument(name string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.instrumentNames = append(r.instrumentNames, name)
}

func (r *metricRecorder) observe(name string, value float64, attrs attribute.Set) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.observations = append(r.observations, metricObservation{name: name, value: value, attrs: attrs})
}

func (r *metricRecorder) meterCalls() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.meterCount
}

func (r *metricRecorder) meters() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.meterNames...)
}

func (r *metricRecorder) instruments() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.instrumentNames...)
}

func (r *metricRecorder) observationsNamed(name string) []metricObservation {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []metricObservation
	for _, obs := range r.observations {
		if obs.name == name {
			out = append(out, obs)
		}
	}
	return out
}

func (r *metricRecorder) observationCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return len(r.observations)
}

type fakeMeterProvider struct {
	noopmetric.MeterProvider
	rec *metricRecorder
}

func newFakeMeterProvider() (*fakeMeterProvider, *metricRecorder) {
	rec := &metricRecorder{}
	return &fakeMeterProvider{rec: rec}, rec
}

func (p *fakeMeterProvider) Meter(name string, _ ...metric.MeterOption) metric.Meter {
	p.rec.addMeter(name)
	return &fakeMeter{rec: p.rec}
}

type fakeMeter struct {
	noopmetric.Meter
	rec *metricRecorder
}

func (m *fakeMeter) Float64Histogram(name string, _ ...metric.Float64HistogramOption) (metric.Float64Histogram, error) {
	m.rec.addInstrument(name)
	return &fakeFloat64Histogram{name: name, rec: m.rec}, nil
}

func (m *fakeMeter) Int64Histogram(name string, _ ...metric.Int64HistogramOption) (metric.Int64Histogram, error) {
	m.rec.addInstrument(name)
	return &fakeInt64Histogram{name: name, rec: m.rec}, nil
}

func (m *fakeMeter) Int64UpDownCounter(name string, _ ...metric.Int64UpDownCounterOption) (metric.Int64UpDownCounter, error) {
	m.rec.addInstrument(name)
	return &fakeInt64UpDownCounter{name: name, rec: m.rec}, nil
}

type fakeFloat64Histogram struct {
	noopmetric.Float64Histogram
	name string
	rec  *metricRecorder
}

func (h *fakeFloat64Histogram) Enabled(context.Context) bool { return true }

func (h *fakeFloat64Histogram) Record(_ context.Context, val float64, opts ...metric.RecordOption) {
	h.rec.observe(h.name, val, metric.NewRecordConfig(opts).Attributes())
}

type fakeInt64Histogram struct {
	noopmetric.Int64Histogram
	name string
	rec  *metricRecorder
}

func (h *fakeInt64Histogram) Enabled(context.Context) bool { return true }

func (h *fakeInt64Histogram) Record(_ context.Context, val int64, opts ...metric.RecordOption) {
	h.rec.observe(h.name, float64(val), metric.NewRecordConfig(opts).Attributes())
}

type fakeInt64UpDownCounter struct {
	noopmetric.Int64UpDownCounter
	name string
	rec  *metricRecorder
}

func (c *fakeInt64UpDownCounter) Enabled(context.Context) bool { return true }

func (c *fakeInt64UpDownCounter) Add(_ context.Context, incr int64, opts ...metric.AddOption) {
	c.rec.observe(c.name, float64(incr), metric.NewAddConfig(opts).Attributes())
}

func attrValueSet(t *testing.T, set attribute.Set, key string) attribute.Value {
	t.Helper()
	v, ok := set.Value(attribute.Key(key))
	if !ok {
		t.Fatalf("attribute %q not found in %v", key, set.ToSlice())
	}
	return v
}

func hasAttrSet(set attribute.Set, key string) bool {
	return set.HasValue(attribute.Key(key))
}

func TestMiddleware_RecordsServerMetrics(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("checkout",
		WithTracerProvider(trace.NewNoopTracerProvider()),
		WithMeterProvider(mp),
		WithPropagators(propagation.TraceContext{}),
		WithMetricAttributes(func(*zen.Ctx) []attribute.KeyValue {
			return []attribute.KeyValue{attribute.String("tenant.id", "acme")}
		}),
	))
	app.POST("/items/{id}", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	res := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "http://api.example.com:8080/items/42", strings.NewReader("hello"))
	app.ServeHTTP(res, req)
	if res.Code != http.StatusOK || res.Body.String() != "ok" {
		t.Fatalf("response = %d %q, want 200 %q", res.Code, res.Body.String(), "ok")
	}

	if got := rec.meterCalls(); got != 1 {
		t.Fatalf("meter calls = %d, want 1", got)
	}
	if meters := rec.meters(); len(meters) != 1 || meters[0] != ScopeName {
		t.Errorf("meters = %v, want [%s]", meters, ScopeName)
	}
	wantInstruments := []string{
		"http.server.active_requests",
		"http.server.request.duration",
		"http.server.request.body.size",
		"http.server.response.body.size",
	}
	if got := rec.instruments(); !slices.Equal(got, wantInstruments) {
		t.Errorf("instruments = %v, want %v", got, wantInstruments)
	}

	active := rec.observationsNamed("http.server.active_requests")
	if len(active) != 2 {
		t.Fatalf("active observations = %d, want 2", len(active))
	}
	if active[0].value != 1 || active[1].value != -1 {
		t.Errorf("active values = %v, %v; want 1, -1", active[0].value, active[1].value)
	}
	if !active[1].attrs.Equals(&active[0].attrs) {
		t.Error("active +1 and -1 must use the same attributes")
	}
	activeAttrs := active[0].attrs
	if v := attrValueSet(t, activeAttrs, "http.request.method").AsString(); v != "POST" {
		t.Errorf("active http.request.method = %q, want POST", v)
	}
	if v := attrValueSet(t, activeAttrs, "url.scheme").AsString(); v != "http" {
		t.Errorf("active url.scheme = %q, want http", v)
	}
	if v := attrValueSet(t, activeAttrs, "server.address").AsString(); v != "checkout" {
		t.Errorf("active server.address = %q, want checkout", v)
	}
	if v := attrValueSet(t, activeAttrs, "server.port").AsInt64(); v != 8080 {
		t.Errorf("active server.port = %d, want 8080", v)
	}
	if v := attrValueSet(t, activeAttrs, "network.protocol.version").AsString(); v != "1.1" {
		t.Errorf("active network.protocol.version = %q, want 1.1", v)
	}
	for _, key := range []string{"http.response.status_code", "http.route", "tenant.id"} {
		if hasAttrSet(activeAttrs, key) {
			t.Errorf("active observations must not include %q", key)
		}
	}

	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if duration[0].value <= 0 {
		t.Errorf("duration = %v, want > 0", duration[0].value)
	}
	finalAttrs := duration[0].attrs
	if v := attrValueSet(t, finalAttrs, "http.request.method").AsString(); v != "POST" {
		t.Errorf("duration http.request.method = %q, want POST", v)
	}
	if v := attrValueSet(t, finalAttrs, "url.scheme").AsString(); v != "http" {
		t.Errorf("duration url.scheme = %q, want http", v)
	}
	if v := attrValueSet(t, finalAttrs, "server.address").AsString(); v != "checkout" {
		t.Errorf("duration server.address = %q, want checkout", v)
	}
	if v := attrValueSet(t, finalAttrs, "server.port").AsInt64(); v != 8080 {
		t.Errorf("duration server.port = %d, want 8080", v)
	}
	if v := attrValueSet(t, finalAttrs, "network.protocol.version").AsString(); v != "1.1" {
		t.Errorf("duration network.protocol.version = %q, want 1.1", v)
	}
	if v := attrValueSet(t, finalAttrs, "http.response.status_code").AsInt64(); v != 200 {
		t.Errorf("duration http.response.status_code = %d, want 200", v)
	}
	if v := attrValueSet(t, finalAttrs, "http.route").AsString(); v != "/items/{id}" {
		t.Errorf("duration http.route = %q, want /items/{id}", v)
	}
	if v := attrValueSet(t, finalAttrs, "tenant.id").AsString(); v != "acme" {
		t.Errorf("duration tenant.id = %q, want acme", v)
	}

	requestBody := rec.observationsNamed("http.server.request.body.size")
	if len(requestBody) != 1 {
		t.Fatalf("request body observations = %d, want 1", len(requestBody))
	}
	if requestBody[0].value != 5 {
		t.Errorf("request body size = %v, want 5", requestBody[0].value)
	}
	if !requestBody[0].attrs.Equals(&finalAttrs) {
		t.Error("request body size must share final request attributes")
	}
	responseBody := rec.observationsNamed("http.server.response.body.size")
	if len(responseBody) != 1 {
		t.Fatalf("response body observations = %d, want 1", len(responseBody))
	}
	if responseBody[0].value != 2 {
		t.Errorf("response body size = %v, want 2", responseBody[0].value)
	}
	if !responseBody[0].attrs.Equals(&finalAttrs) {
		t.Error("response body size must share final request attributes")
	}
}

func TestMiddleware_MetricAttributesRunAfterHandler(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("",
		WithTracerProvider(trace.NewNoopTracerProvider()),
		WithMeterProvider(mp),
		WithMetricAttributes(func(c *zen.Ctx) []attribute.KeyValue {
			v, _ := c.Get("app.user")
			user, _ := v.(string)
			return []attribute.KeyValue{attribute.String("app.user", user)}
		}),
	))
	app.GET("/x", func(c *zen.Ctx) error {
		c.Set("app.user", "42")
		return c.Status(http.StatusOK)
	})

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if v := attrValueSet(t, duration[0].attrs, "app.user").AsString(); v != "42" {
		t.Errorf("app.user = %q, want 42", v)
	}
}

func TestMiddleware_WithoutMetricsCreatesNoInstruments(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithMeterProvider(mp), WithoutMetrics()))
	app.GET("/x", func(c *zen.Ctx) error { return c.Status(http.StatusOK) })

	app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	if got := rec.meterCalls(); got != 0 {
		t.Errorf("meter calls = %d, want 0", got)
	}
	if got := rec.observationCount(); got != 0 {
		t.Errorf("observation count = %d, want 0", got)
	}
}

func TestMiddleware_SkipperSkipsMetrics(t *testing.T) {
	provider, tracer := newRecordingProvider()
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("",
		WithTracerProvider(provider),
		WithMeterProvider(mp),
		WithSkipper(func(*http.Request) bool { return true }),
	))
	app.GET("/x", func(c *zen.Ctx) error {
		if trace.SpanContextFromContext(c.Request.Context()).IsValid() {
			t.Error("skipped request must not get a span context")
		}
		return c.Status(http.StatusOK)
	})

	recorder := httptest.NewRecorder()
	app.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/x", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", recorder.Code)
	}
	if got := rec.observationCount(); got != 0 {
		t.Errorf("observation count = %d, want 0", got)
	}
	if got := len(tracer.snapshot()); got != 0 {
		t.Errorf("spans = %d, want 0", got)
	}
}

func TestMiddleware_NilMeterOptionsUseDefaults(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware("", WithMeterProvider(nil), WithMetricAttributes(nil), nil))
	app.GET("/x", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("response status = %d, want 200", rec.Code)
	}
}

func TestMiddleware_MetricsOnReturnedError(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("",
		WithTracerProvider(trace.NewNoopTracerProvider()),
		WithMeterProvider(mp),
		WithPropagators(propagation.TraceContext{}),
	))
	app.GET("/x", func(*zen.Ctx) error { return zen.NewHTTPError(http.StatusNotFound, "missing") })

	res := httptest.NewRecorder()
	app.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/x", nil))
	if res.Code != http.StatusNotFound {
		t.Fatalf("response status = %d, want 404", res.Code)
	}

	active := rec.observationsNamed("http.server.active_requests")
	if len(active) != 2 || active[0].value != 1 || active[1].value != -1 {
		t.Fatalf("active observations = %+v, want +1 then -1", active)
	}
	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if v := attrValueSet(t, duration[0].attrs, "http.response.status_code").AsInt64(); v != 404 {
		t.Errorf("duration status = %d, want 404", v)
	}
	responseBody := rec.observationsNamed("http.server.response.body.size")
	if len(responseBody) != 1 {
		t.Fatalf("response body observations = %d, want 1", len(responseBody))
	}
	if responseBody[0].value <= 0 {
		t.Errorf("response body size = %v, want > 0", responseBody[0].value)
	}
	if v := attrValueSet(t, responseBody[0].attrs, "http.response.status_code").AsInt64(); v != 404 {
		t.Errorf("response body status = %d, want 404", v)
	}
}

func TestMiddleware_MetricsCaptureRequestMetadataBeforeHandler(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("",
		WithTracerProvider(trace.NewNoopTracerProvider()),
		WithMeterProvider(mp),
		WithMetricAttributes(func(*zen.Ctx) []attribute.KeyValue {
			return []attribute.KeyValue{attribute.String("tenant.id", "acme")}
		}),
	))
	app.POST("/items/{id}", func(c *zen.Ctx) error {
		// Replace the request during handling; metrics must still describe the
		// matched route and original request body size.
		replacement := httptest.NewRequest(http.MethodGet, "/changed", nil)
		replacement.ContentLength = 999
		c.Request = replacement
		return c.Status(http.StatusNoContent)
	})

	req := httptest.NewRequest(http.MethodPost, "/items/42", strings.NewReader("hello"))
	app.ServeHTTP(httptest.NewRecorder(), req)

	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if v := attrValueSet(t, duration[0].attrs, "http.route").AsString(); v != "/items/{id}" {
		t.Errorf("duration http.route = %q, want /items/{id}", v)
	}
	requestBody := rec.observationsNamed("http.server.request.body.size")
	if len(requestBody) != 1 {
		t.Fatalf("request body observations = %d, want 1", len(requestBody))
	}
	if requestBody[0].value != 5 {
		t.Errorf("request body size = %v, want 5", requestBody[0].value)
	}
}

func TestMiddleware_MetricsOnPanic(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(trace.NewNoopTracerProvider()), WithMeterProvider(mp)))
	app.GET("/x", func(*zen.Ctx) error { panic("boom") })

	var recovered any
	func() {
		defer func() { recovered = recover() }()
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if recovered == nil {
		t.Fatal("expected panic to propagate")
	}

	active := rec.observationsNamed("http.server.active_requests")
	if len(active) != 2 || active[0].value != 1 || active[1].value != -1 {
		t.Fatalf("active observations = %+v, want +1 then -1", active)
	}
	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if v := attrValueSet(t, duration[0].attrs, "http.response.status_code").AsInt64(); v != 500 {
		t.Errorf("duration status = %d, want 500", v)
	}
	if v := attrValueSet(t, duration[0].attrs, "http.request.method").AsString(); v != "GET" {
		t.Errorf("duration method = %q, want GET", v)
	}
	responseBody := rec.observationsNamed("http.server.response.body.size")
	if len(responseBody) != 1 {
		t.Fatalf("response body observations = %d, want 1", len(responseBody))
	}
	if responseBody[0].value != 0 {
		t.Errorf("response body size = %v, want 0", responseBody[0].value)
	}
}

func TestMiddleware_MetricsOnPanicAfterWriteKeepsCommittedStatus(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(trace.NewNoopTracerProvider()), WithMeterProvider(mp)))
	app.GET("/x", func(c *zen.Ctx) error {
		_ = c.String(http.StatusCreated, "created")
		panic("after-write")
	})

	func() {
		defer func() { _ = recover() }()
		app.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}()

	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if v := attrValueSet(t, duration[0].attrs, "http.response.status_code").AsInt64(); v != http.StatusCreated {
		t.Errorf("duration status = %d, want 201", v)
	}
	responseBody := rec.observationsNamed("http.server.response.body.size")
	if len(responseBody) != 1 {
		t.Fatalf("response body observations = %d, want 1", len(responseBody))
	}
	if responseBody[0].value != 7 {
		t.Errorf("response body size = %v, want 7", responseBody[0].value)
	}
}

func TestMiddleware_MetricsSkipUnknownRequestSize(t *testing.T) {
	mp, rec := newFakeMeterProvider()
	app := zen.New(":0")
	app.Use(Middleware("", WithTracerProvider(trace.NewNoopTracerProvider()), WithMeterProvider(mp)))
	app.GET("/x", func(c *zen.Ctx) error { return c.Status(http.StatusNoContent) })

	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Body = io.NopCloser(strings.NewReader("abc"))
	req.ContentLength = -1
	res := httptest.NewRecorder()
	app.ServeHTTP(res, req)
	if res.Code != http.StatusNoContent {
		t.Fatalf("response status = %d, want 204", res.Code)
	}

	if got := rec.observationsNamed("http.server.request.body.size"); len(got) != 0 {
		t.Errorf("request body observations = %d, want 0", len(got))
	}
	responseBody := rec.observationsNamed("http.server.response.body.size")
	if len(responseBody) != 1 {
		t.Fatalf("response body observations = %d, want 1", len(responseBody))
	}
	if responseBody[0].value != 0 {
		t.Errorf("response body size = %v, want 0", responseBody[0].value)
	}
	duration := rec.observationsNamed("http.server.request.duration")
	if len(duration) != 1 {
		t.Fatalf("duration observations = %d, want 1", len(duration))
	}
	if v := attrValueSet(t, duration[0].attrs, "http.response.status_code").AsInt64(); v != 204 {
		t.Errorf("duration status = %d, want 204", v)
	}
}

func TestMiddleware_MetricsWithNoopMeterProviderAreBalanced(t *testing.T) {
	app := zen.New(":0")
	app.Use(Middleware("",
		WithTracerProvider(trace.NewNoopTracerProvider()),
		WithMeterProvider(noopmetric.NewMeterProvider()),
	))
	app.GET("/x", func(c *zen.Ctx) error { return c.String(http.StatusOK, "ok") })

	res := httptest.NewRecorder()
	app.ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/x", nil))
	if res.Code != http.StatusOK || res.Body.String() != "ok" {
		t.Fatalf("response = %d %q, want 200 %q", res.Code, res.Body.String(), "ok")
	}
}
