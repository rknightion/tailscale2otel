package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/rknightion/tailscale2otel/v6/internal/config"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestApertureDeliveryTrace(t *testing.T) {
	cfg := config.Default()
	cfg.Aperture.Enabled = true
	cfg.Aperture.Token = "synthetic-hook"
	cfg.Admin.LandingPage = false
	rec := telemetrytest.New()
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	defer func() { _ = tp.Shutdown(context.Background()) }()
	active, cancel := context.WithCancel(t.Context())
	defer cancel()
	a := &App{cfg: cfg, procEmitter: rec.Emitter(), tracer: tp.Tracer("test"), apertureDone: active.Done()}
	handler := a.buildAdminServer().Handler
	const body = `{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"synthetic"},"estimated_cost":{}}`
	send := func(token string, want int) {
		t.Helper()
		req := httptest.NewRequest("POST", "/aperture-events", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Traceparent", "00-12345678901234567890123456789012-1234567890123456-01")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("HTTP status %d, want %d", w.Code, want)
		}
	}
	send("synthetic-hook", 204)
	send("synthetic-hook", 204)
	send("wrong", 401)
	cancel()
	send("synthetic-hook", 503)
	spans := sr.Ended()
	if len(spans) != 4 {
		t.Fatalf("got %d Aperture delivery spans, want 4", len(spans))
	}
	for i, want := range []int{204, 204, 401, 503} {
		s := spans[i]
		if s.Name() != "POST /aperture-events" || s.SpanKind() != trace.SpanKindServer || s.Parent().SpanID().String() != "1234567890123456" {
			t.Errorf("unexpected delivery %d: %s %s parent %v", i, s.Name(), s.SpanKind(), s.Parent())
		}
		attrs := map[string]any{}
		for _, kv := range s.Attributes() {
			attrs[string(kv.Key)] = kv.Value.AsInterface()
		}
		if attrs["http.response.status_code"] != int64(want) || attrs["http.route"] != "/aperture-events" || attrs["http.request.method"] != http.MethodPost || attrs["tailscale2otel.receiver"] != "aperture" {
			t.Errorf("delivery %d attributes %v", i, attrs)
		}
		if (want >= 500 && s.Status().Code != codes.Error) || (want < 500 && s.Status().Code != codes.Unset) {
			t.Errorf("delivery %d span status %v", i, s.Status())
		}
	}
	logs := rec.LogRecords()
	if len(logs) != 1 || logs[0].SpanID != spans[0].SpanContext().SpanID().String() || logs[0].TraceID != spans[0].SpanContext().TraceID().String() {
		t.Fatalf("completion log is missing the first delivery's trace context: %v", logs)
	}
}
