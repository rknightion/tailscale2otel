package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/config"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	traces "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	"google.golang.org/protobuf/proto"
)

// Exercise the real provider set and its scheduled reader over OTLP. The
// stalled sink cannot respond until the test has received the queued span.
func TestTraceDeliveryDuringShutdown(t *testing.T) {
	for _, tc := range []struct {
		name    string
		blocked string
		once    bool
	}{
		{name: "scheduled metrics", blocked: "/v1/metrics"},
		{name: "durable logs", blocked: "/v1/logs"},
		{name: "one-shot close", blocked: "/v1/metrics", once: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tracesReceived := make(chan struct{}, 4)
			blocked := make(chan struct{}, 1)
			release := make(chan struct{})
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case tc.blocked:
					_, _ = io.Copy(io.Discard, r.Body)
					select {
					case blocked <- struct{}{}:
					default:
					}
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				case "/v1/traces":
					body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
					var req traces.ExportTraceServiceRequest
					if err != nil || proto.Unmarshal(body, &req) != nil {
						http.Error(w, "invalid OTLP traces", http.StatusBadRequest)
						return
					}
					for _, resource := range req.GetResourceSpans() {
						for _, scope := range resource.GetScopeSpans() {
							for _, span := range scope.GetSpans() {
								if span.GetName() == "shutdown.fixture" {
									tracesReceived <- struct{}{}
								}
							}
						}
					}
				}
				w.Header().Set("Content-Type", "application/x-protobuf")
			}))
			defer sink.Close()
			defer close(release)

			cfg := config.Default()
			cfg.Tailscale.Tailnet = "example.test"
			cfg.Tailscale.Auth.Method = "apikey"
			cfg.Tailscale.Auth.APIKey = "synthetic"
			cfg.Checkpoint.Store = "memory"
			cfg.Checkpoint.EvidenceStore = "memory"
			cfg.Tracing.Enabled = true
			cfg.OTLP.Endpoint = sink.URL
			cfg.OTLP.Protocol = "http"
			cfg.OTLP.Compression = "none"
			cfg.OTLP.MetricInterval = config.Duration(time.Hour)
			cfg.OTLP.Batch.Traces.ExportInterval = config.Duration(time.Hour)

			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			a, err := New(ctx, cfg, "fixture", slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatal(err)
			}
			if !tc.once && a.restore != nil {
				defer a.restore()
			}
			provider := a.runtimes[0].delivery
			provider.Emitter().Counter("fixture.shutdown", "1", "terminal counter", 1, nil)
			_, span := provider.Tracer().Start(ctx, "shutdown.fixture")
			span.End()
			if tc.blocked == "/v1/logs" {
				work := telemetry.IngressWork{
					Bounds: telemetry.WorkBounds{Logs: telemetry.LogBounds{Records: 1, Bytes: 4096}},
					Apply: func(ctx context.Context, e telemetry.Emitter) error {
						e.LogEventCtx(ctx, telemetry.Event{Name: "fixture.shutdown", Body: "durable log"})
						return nil
					},
				}
				receipt, err := provider.ReserveIngress(work.Bounds)
				if err != nil {
					t.Fatal(err)
				}
				if err := provider.ApplyIngress(ctx, receipt, work); err != nil {
					t.Fatal(err)
				}
			}

			done := make(chan error, 1)
			go func() {
				if tc.once {
					done <- a.Close(ctx)
					return
				}
				done <- a.shutdown(ctx)
			}()
			var received, stalled bool
			for !received || !stalled {
				select {
				case <-tracesReceived:
					received = true
				case <-blocked:
					stalled = true
				case <-ctx.Done():
					// Wait for shutdown to release its workers before the sink closes.
					<-done
					if !stalled {
						t.Fatal("fixture never reached the stalled OTLP sink")
					}
					t.Fatal("buffered span was not exported while another OTLP signal stalled")
				}
			}
			// Make the failed signal exhaust the shared budget. The trace is
			// already at the sink and must survive that failure.
			select {
			case err := <-done:
				if err == nil || ctx.Err() == nil {
					t.Fatalf("stalled shutdown returned %v, context err %v", err, ctx.Err())
				}
			case <-time.After(5 * time.Second):
				t.Fatal("shutdown exceeded the test deadline")
			}
		})
	}
}
