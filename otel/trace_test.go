package otel

import (
	"context"
	"sync"
	"testing"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/embedded"
)

var (
	fakeTraceID = trace.TraceID{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	fakeSpanID  = trace.SpanID{1, 2, 3, 4, 5, 6, 7, 8}
)

type recordingSpan struct {
	embedded.Span
	name       string
	kind       trace.SpanKind
	attrs      []attribute.KeyValue
	status     codes.Code
	statusDesc string
	errs       []error
	ended      int
	parent     trace.SpanContext
	spanCtx    trace.SpanContext
}

func (s *recordingSpan) End(...trace.SpanEndOption)            { s.ended++ }
func (s *recordingSpan) AddEvent(string, ...trace.EventOption) {}
func (s *recordingSpan) AddLink(trace.Link)                    {}
func (s *recordingSpan) IsRecording() bool                     { return true }
func (s *recordingSpan) RecordError(err error, _ ...trace.EventOption) {
	if err != nil {
		s.errs = append(s.errs, err)
	}
}
func (s *recordingSpan) SpanContext() trace.SpanContext   { return s.spanCtx }
func (s *recordingSpan) SetStatus(c codes.Code, d string) { s.status, s.statusDesc = c, d }
func (s *recordingSpan) SetName(n string)                 { s.name = n }
func (s *recordingSpan) SetAttributes(kv ...attribute.KeyValue) {
	s.attrs = append(s.attrs, kv...)
}
func (s *recordingSpan) TracerProvider() trace.TracerProvider { return trace.NewNoopTracerProvider() }

type recordingTracer struct {
	embedded.Tracer
	mu    sync.Mutex
	spans []*recordingSpan
}

func (t *recordingTracer) Start(ctx context.Context, name string, opts ...trace.SpanStartOption) (context.Context, trace.Span) {
	cfg := trace.NewSpanStartConfig(opts...)
	s := &recordingSpan{
		name:    name,
		kind:    cfg.SpanKind(),
		attrs:   append([]attribute.KeyValue(nil), cfg.Attributes()...),
		parent:  trace.SpanContextFromContext(ctx),
		spanCtx: trace.NewSpanContext(trace.SpanContextConfig{TraceID: fakeTraceID, SpanID: fakeSpanID, TraceFlags: trace.FlagsSampled}),
	}
	t.mu.Lock()
	t.spans = append(t.spans, s)
	t.mu.Unlock()
	return trace.ContextWithSpan(ctx, s), s
}

func (t *recordingTracer) snapshot() []*recordingSpan {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]*recordingSpan(nil), t.spans...)
}

type recordingTracerProvider struct {
	embedded.TracerProvider
	tracer *recordingTracer
}

func (p *recordingTracerProvider) Tracer(string, ...trace.TracerOption) trace.Tracer { return p.tracer }

func newRecordingProvider() (*recordingTracerProvider, *recordingTracer) {
	tr := &recordingTracer{}
	return &recordingTracerProvider{tracer: tr}, tr
}

func attrValue(t *testing.T, attrs []attribute.KeyValue, key string) attribute.Value {
	t.Helper()
	for i := len(attrs) - 1; i >= 0; i-- {
		if string(attrs[i].Key) == key {
			return attrs[i].Value
		}
	}
	t.Fatalf("attribute %q not found in %v", key, attrs)
	return attribute.Value{}
}

func hasAttr(attrs []attribute.KeyValue, key string) bool {
	for i := len(attrs) - 1; i >= 0; i-- {
		if string(attrs[i].Key) == key {
			return true
		}
	}
	return false
}
