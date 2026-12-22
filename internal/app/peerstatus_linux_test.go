package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/config"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	"google.golang.org/protobuf/proto"
)

func TestPeerStatusSocketToOTLP(t *testing.T) {
	const private = "synthetic-private-detail"
	socket := filepath.Join(t.TempDir(), "local.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	var denied atomic.Bool
	daemon := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.RequestURI() != "/localapi/v0/status" {
			t.Error("unexpected LocalAPI request")
		}
		if denied.Load() {
			http.Error(w, private, http.StatusForbidden)
			return
		}
		_, _ = io.WriteString(w, `{"BackendState":"Running","Peer":{"synthetic-private-detail":{"LastProtocol":"wg-v1"},"b":{"LastProtocol":"synthetic-private-detail"}}}`)
	})}
	go func() {
		if err := daemon.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	}()
	defer daemon.Close()

	type snapshot struct {
		success float64
		counts  map[string]float64
	}
	frames := make(chan snapshot, 32)
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || bytes.Contains(body, []byte(private)) {
			t.Error("unreadable or private OTLP payload")
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
		if !strings.HasSuffix(r.URL.Path, "/metrics") {
			return
		}
		var req metrics.ExportMetricsServiceRequest
		if err := proto.Unmarshal(body, &req); err != nil {
			t.Error(err)
			return
		}
		frame := snapshot{success: -1, counts: map[string]float64{}}
		for _, rm := range req.ResourceMetrics {
			for _, sm := range rm.ScopeMetrics {
				for _, m := range sm.Metrics {
					for _, dp := range m.GetGauge().GetDataPoints() {
						switch m.Name {
						case "tailscale2otel.scrape.success":
							for _, attr := range dp.Attributes {
								if attr.Key == "io.m7kni.exporter.collector.name" && attr.Value.GetStringValue() == "peerstatus" {
									frame.success = dp.GetAsDouble()
								}
							}
						case "tailscale.peer.last_protocol.count":
							attrs := map[string]string{}
							for _, attr := range dp.Attributes {
								attrs[attr.Key] = attr.Value.GetStringValue()
							}
							class := attrs["tailscale.peer.protocol_class"]
							if len(dp.Attributes) != 2 || attrs["tailscale2otel.provider"] != "tailscale" || class == "" || m.Unit != "1" {
								t.Error("unexpected peer dimensions or unit")
								continue
							}
							if _, exists := frame.counts[class]; exists {
								t.Error("duplicate peer series")
							}
							frame.counts[class] = dp.GetAsDouble()
						}
					}
				}
			}
		}
		if frame.success >= 0 {
			select {
			case frames <- frame:
			default:
				t.Error("excess exports")
			}
		}
	}))
	defer sink.Close()
	if len((&App{cfg: config.Default()}).processCollectors(0).Entries()) != 0 {
		t.Fatal("peer status must be opt-in")
	}
	t.Setenv("TS2OTEL_TAILSCALE__TAILNET", "example.com")
	t.Setenv("TS2OTEL_TAILSCALE__AUTH__METHOD", "apikey")
	t.Setenv("TS2OTEL_TAILSCALE__AUTH__APIKEY", "tskey-api-xxxxx")
	t.Setenv("TS2OTEL_COLLECTORS__PEER_STATUS__ENABLED", "true")
	t.Setenv("TS2OTEL_COLLECTORS__PEER_STATUS__SOCKET", "relative.sock")
	if _, err := config.Load(""); err == nil || !strings.Contains(err.Error(), "peer_status") {
		t.Fatalf("expected relative socket validation error, got %v", err)
	}
	t.Setenv("TS2OTEL_COLLECTORS__PEER_STATUS__SOCKET", socket)
	cfg, err := config.Load("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.OTLP.Protocol = "http"
	cfg.OTLP.Endpoint = sink.URL
	cfg.OTLP.TLS.Insecure = true
	cfg.OTLP.MetricInterval = config.Duration(100 * time.Millisecond)
	cfg.Scheduler.InitialStaggerWindow = 0
	set, err := telemetry.NewProviderSet(t.Context(), telemetryOptions(cfg, "fixture"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := set.Shutdown(ctx); err != nil {
			t.Error(err)
		}
	}()
	var logs bytes.Buffer
	a := &App{cfg: cfg, procEmitter: set.Process().Emitter(), tracer: set.Process().Tracer(), logger: slog.New(slog.NewTextHandler(&logs, nil))}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	done := make(chan error, 1)
	go func() { done <- a.runProcessCollectors(ctx, a.processCollectors(200*time.Millisecond)) }()
	defer func() {
		cancel()
		<-done
		if strings.Contains(logs.String(), private) {
			t.Error("private status leaked to diagnostics")
		}
	}()
	want := map[string]float64{"hybrid": 0, "unknown": 1, "wireguard_v1": 1}
	for _, fail := range []bool{false, true, false} {
		denied.Store(fail)
		for {
			select {
			case <-ctx.Done():
				t.Fatalf("missing export with denied=%v", fail)
			case got := <-frames:
				if fail && got.success == 0 && len(got.counts) == 0 {
					goto observed
				}
				if !fail && got.success == 1 && maps.Equal(got.counts, want) {
					goto observed
				}
			}
		}
	observed:
	}
}
