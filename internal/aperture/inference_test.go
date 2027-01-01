package aperture_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/rknightion/tailscale2otel/v6/internal/aperture"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestApertureAdapter(t *testing.T) {
	start := time.Now().UTC().Add(-5 * time.Second).Truncate(time.Millisecond)
	end := start.Add(1500 * time.Millisecond)
	const stamps = `"started_at":%q,"ended_at":%q`
	timing := fmt.Sprintf(stamps, start.Format(time.RFC3339Nano), end.Format(time.RFC3339Nano))
	call := `{"operation":"chat","input_tokens":11,"output_tokens":0,` + timing + `}`
	for _, tt := range []struct {
		name, extension                        string
		disabled, unknown, unsampled, wantSpan bool
	}{
		{name: "timed", extension: call, wantSpan: true},
		{name: "ordinary", extension: "null"},
		{name: "disabled", extension: call, disabled: true},
		{name: "unknown model", extension: call, unknown: true},
		{name: "unsampled", extension: call, unsampled: true},
		{name: "invalid tokens", extension: strings.Replace(call, ":11", ":-1", 1)},
		{name: "unsupported operation", extension: strings.Replace(call, "chat", "private-input", 1)},
		{name: "missing start", extension: strings.Replace(call, "started_at", "ignored", 1)},
		{name: "backwards", extension: strings.Replace(call, start.Format(time.RFC3339Nano), end.Add(time.Second).Format(time.RFC3339Nano), 1)},
		{name: "future", extension: strings.Replace(call, end.Format(time.RFC3339Nano), end.Add(time.Hour).Format(time.RFC3339Nano), 1)},
		{name: "expired", extension: strings.Replace(call, start.Format(time.RFC3339Nano), start.Add(-25*time.Hour).Format(time.RFC3339Nano), 1)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			sr := tracetest.NewSpanRecorder()
			tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
			defer func() { _ = tp.Shutdown(context.Background()) }()
			rec := telemetrytest.New()
			handler := aperture.New("synthetic-hook", rec.Emitter(), func(fn func()) bool {
				if fn != nil {
					fn()
				}
				return true
			}, nil, aperture.Options{
				Tracer: tp.Tracer("fixture"), RemoteParent: "trust", Providers: []string{"openai"}, Models: []string{"test-model"}, AgentObservability: !tt.disabled, CombinationLimit: 10,
			})
			server := httptest.NewServer(handler)
			defer server.Close()
			model, wantModel := "test-model", "test-model"
			if tt.unknown {
				model, wantModel = "private-model", "other"
			}
			payload := fmt.Sprintf(`{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"synthetic-id","model":%q,"provider":"openai"},"estimated_cost":{"usage":{"input_tokens":4}},"inference":%s,"request_body":"private-content"}`, model, tt.extension)
			for range 2 {
				r, err := http.NewRequestWithContext(t.Context(), http.MethodPost, server.URL+"/aperture-events", strings.NewReader(payload))
				if err != nil {
					t.Fatal(err)
				}
				r.Header.Set("Authorization", "Bearer synthetic-hook")
				if tt.unsampled {
					r.Header.Set("Traceparent", "00-12345678901234567890123456789012-1234567890123456-00")
				}
				res, err := server.Client().Do(r)
				if err != nil {
					t.Fatal(err)
				}
				_ = res.Body.Close()
				if res.StatusCode != 204 {
					t.Fatalf("delivery returned %d", res.StatusCode)
				}
			}
			points := rec.MetricPoints("tailscale.aperture.model.requests")
			if len(points) != 1 || points[0].Value != 1 || len(points[0].Attrs) != 2 || points[0].Attrs["gen_ai.provider.name"] != "openai" || points[0].Attrs["gen_ai.request.model"] != wantModel {
				t.Fatalf("unexpected breakdown %v", points)
			}
			logs := rec.LogRecords()
			if len(logs) != 1 || strings.Contains(fmt.Sprint(logs), "private-") {
				t.Fatalf("unexpected completion logs %v", logs)
			}
			var clients int
			for _, span := range sr.Ended() {
				if strings.Contains(fmt.Sprint(span.Attributes()), "private-") {
					t.Fatal("span includes raw metadata")
				}
				if span.SpanKind() != trace.SpanKindClient {
					for _, kv := range span.Attributes() {
						if kv.Key == "agento11y.record" {
							t.Fatal("delivery opted in as inference")
						}
					}
					continue
				}
				clients++
				if span.Name() != "chat test-model" || !span.StartTime().Equal(start) || !span.EndTime().Equal(end) || span.Parent().IsValid() {
					t.Errorf("incorrect inference identity or timing %v", span)
				}
				links := span.Links()
				if len(links) != 1 || links[0].SpanContext.SpanID().String() != logs[0].SpanID {
					t.Error("generation not linked to first delivery")
				}
				attrs := map[string]any{}
				for _, kv := range span.Attributes() {
					attrs[string(kv.Key)] = kv.Value.AsInterface()
				}
				if attrs["agento11y.record"] != true || attrs["gen_ai.operation.name"] != "chat" || attrs["gen_ai.provider.name"] != "openai" || attrs["gen_ai.request.model"] != "test-model" || attrs["gen_ai.usage.input_tokens"] != int64(11) || attrs["gen_ai.usage.output_tokens"] != int64(0) {
					t.Errorf("generation attributes %v", attrs)
				}
			}
			if (tt.wantSpan && clients != 1) || (!tt.wantSpan && clients != 0) {
				t.Fatalf("got %d generation spans, expected generation %t", clients, tt.wantSpan)
			}
		})
	}
}
