package app

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v5/internal/config"
	"github.com/rknightion/tailscale2otel/v5/internal/enrich"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
	logs "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	metrics "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	comm "go.opentelemetry.io/proto/otlp/common/v1"
	"google.golang.org/protobuf/proto"
)

func TestPublicDERPOTLPReplay(t *testing.T) {
	t.Run("unlisted", func(t *testing.T) { replayPublicDERP(t, false) })
	t.Run("effective default", func(t *testing.T) { replayPublicDERP(t, true) })
}

func replayPublicDERP(t *testing.T, matched bool) {
	const (
		tailnet   = "example.test"
		eventName = "tailscale2otel.derp.inventory.change"
		latency   = "tailscale.derp.region.latency_min"
		count     = "tailscale.derp.region.devices"
		preferred = "tailscale.derp.region.preferred"
	)
	type change struct {
		id, kind, fields string
	}
	type series struct {
		metric, region string
	}
	attr := func(attrs []*comm.KeyValue, key string) string {
		for _, a := range attrs {
			if a.GetKey() == key {
				return a.GetValue().GetStringValue()
			}
		}
		return ""
	}
	var apiBody atomic.Value
	var mu sync.Mutex
	var changes []change
	var eventTime uint64
	points := map[series]float64{}
	matches := map[series]string{}
	times := map[series]uint64{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v2/tailnet/"+tailnet+"/devices", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fields") != "all" {
			http.Error(w, "expected rich device fields", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, apiBody.Load().(string))
	})
	mux.HandleFunc("POST /v1/{signal}", func(w http.ResponseWriter, r *http.Request) {
		payload, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err == nil {
			mu.Lock()
			defer mu.Unlock()
			switch r.PathValue("signal") {
			case "logs":
				var req logs.ExportLogsServiceRequest
				err = proto.Unmarshal(payload, &req)
				for _, rl := range req.GetResourceLogs() {
					for _, sl := range rl.GetScopeLogs() {
						for _, record := range sl.GetLogRecords() {
							if record.GetEventName() != eventName {
								continue
							}
							if attr(rl.GetResource().GetAttributes(), "service.name") != "tailscale2otel" ||
								attr(record.GetAttributes(), "tailscale.tailnet") != "" {
								t.Error("public map change must come from the exporter process, independent of tailnet")
							}
							changes = append(changes, change{
								id:     attr(record.GetAttributes(), "tailscale.derp.region_id"),
								kind:   attr(record.GetAttributes(), "derp.change.kind"),
								fields: attr(record.GetAttributes(), "derp.change.fields"),
							})
							eventTime = record.GetTimeUnixNano()
						}
					}
				}
			case "metrics":
				var req metrics.ExportMetricsServiceRequest
				err = proto.Unmarshal(payload, &req)
				for _, rm := range req.GetResourceMetrics() {
					for _, sm := range rm.GetScopeMetrics() {
						for _, m := range sm.GetMetrics() {
							switch m.GetName() {
							case latency, count, preferred:
								for _, p := range m.GetGauge().GetDataPoints() {
									if attr(p.GetAttributes(), "tailscale.tailnet") != tailnet ||
										attr(p.GetAttributes(), "tailscale2otel.provider") != "tailscale" {
										t.Error("device rollups must retain tailnet and provider")
									}
									key := series{m.GetName(), attr(p.GetAttributes(), "tailscale.derp.region")}
									id, state := attr(p.GetAttributes(), "tailscale.derp.region_id"), attr(p.GetAttributes(), "tailscale.derp.match")
									if id != "" || state != "" {
										matches[key] = id + "/" + state
									}
									if _, ok := points[key]; ok {
										t.Errorf("duplicate rollup %v", key)
									}
									points[key], times[key] = p.GetAsDouble(), p.GetTimeUnixNano()
								}
							}
						}
					}
				}
			default:
				http.NotFound(w, r)
				return
			}
		}
		if err != nil {
			t.Errorf("receive OTLP %s: %v", r.PathValue("signal"), err)
			http.Error(w, "invalid OTLP", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	cfg := config.Default()
	cfg.OTLP.Protocol = "http"
	cfg.OTLP.Endpoint = srv.URL
	cfg.OTLP.TLS.Insecure = true
	cfg.OTLP.Compression = "none"
	cfg.OTLP.MetricInterval = config.Duration(time.Hour)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	client, err := tsapi.NewClient(tsapi.Options{Tailnet: tailnet, BaseURL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}

	var inventory publicInventory
	store := collector.NewMemoryStore()
	var priorSample uint64
	for _, step := range []struct {
		name, inventory, devices string
		want                     map[series]float64
		change                   change
		activeRegion             string
		west                     string
	}{
		{
			name: "baseline", inventory: firstMap, activeRegion: "East", west: "active",
			devices: `{"devices":[{"id":"a","clientConnectivity":{"latency":{"East":{"latencyMs":12,"preferred":true},"West":{"latencyMs":45}}}},{"id":"b","clientConnectivity":{"latency":{"East":{"latencyMs":20}}}}]}`,
			want:    map[series]float64{{latency, "East"}: 0.012, {count, "East"}: 2, {preferred, "East"}: 1, {latency, "West"}: 0.045, {count, "West"}: 1, {preferred, "West"}: 0},
		},
		{
			name: "move and provisional absence", inventory: movedMap, activeRegion: "North", west: "pending",
			devices: `{"devices":[{"id":"a","clientConnectivity":{"latency":{"North":{"latencyMs":30},"West":{"latencyMs":45}}}},{"id":"b","clientConnectivity":{"latency":{"North":{"latencyMs":38}}}}]}`,
			want:    map[series]float64{{latency, "North"}: 0.030, {count, "North"}: 2, {preferred, "North"}: 0, {latency, "West"}: 0.045, {count, "West"}: 1, {preferred, "West"}: 0},
			change:  change{"1", "changed", "name,code,coordinates"},
		},
		{
			name: "confirmed absence with continued reports", inventory: movedMap, activeRegion: "West", west: "retired",
			devices: `{"devices":[{"id":"a","clientConnectivity":{"latency":{"West":{"latencyMs":45}}}}]}`,
			want:    map[series]float64{{latency, "West"}: 0.045, {count, "West"}: 1, {preferred, "West"}: 0},
			change:  change{"2", "confirmed_absent", ""},
		},
	} {
		t.Run(step.name, func(t *testing.T) {
			// ForceFlush only drains queued exports. Give each sample its own
			// provider so a terminal collection materialises exactly one snapshot.
			set, err := telemetry.NewProviderSet(ctx, telemetryOptions(cfg, "fixture"), []telemetry.PerTailnetOptions{
				{Name: tailnet, InstanceID: "fixture-tailnet"},
			})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
				defer cancel()
				if err := set.Shutdown(ctx); err != nil {
					t.Errorf("shutdown: %v", err)
				}
			})

			opts := []devices.Option{devices.WithPerEntity(false), devices.WithDerpRegionRollup(true)}
			if matched {
				opts = append(opts, devices.WithDERPInventory(inventory.snapshot))
			}
			dc := devices.New(client, enrich.NewDeviceCache(), time.Minute, false, false, opts...)
			apiBody.Store(step.devices)
			mapClient := &http.Client{Transport: derpResponse(func(*http.Request) *http.Response {
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(step.inventory))}
			})}
			if got := inventory.refresh(ctx, mapClient, store, set.Process().Emitter()); got != "" {
				t.Fatalf("map refresh: %s", got)
			}
			if err := dc.Collect(ctx, set.Tailnet(tailnet).Emitter()); err != nil {
				t.Fatal(err)
			}
			if err := set.Process().ForceFlush(ctx); err != nil {
				t.Fatal(err)
			}
			if err := set.Tailnet(tailnet).FlushLifecycle(ctx, telemetry.FlushShutdown); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if !maps.Equal(points, step.want) {
				t.Errorf("exported device rollups = %v, want %v", points, step.want)
			}
			wantMatches := map[series]string{}
			if matched {
				for key := range step.want {
					wantMatches[key] = "1/active"
					if key.region == "West" {
						wantMatches[key] = "2/" + step.west
					}
				}
			}
			if !maps.Equal(matches, wantMatches) {
				t.Errorf("map matches = %v, want %v", matches, wantMatches)
			}
			clear(matches)
			sample := times[series{latency, step.activeRegion}]
			if step.change == (change{}) {
				if len(changes) != 0 {
					t.Errorf("baseline must be silent, got %+v", changes)
				}
			} else if len(changes) != 1 || changes[0] != step.change || !(priorSample <= eventTime && eventTime <= sample) {
				t.Errorf("changes = %+v at %d, want %+v between %d and %d", changes, eventTime, step.change, priorSample, sample)
			}
			priorSample = sample
			clear(points)
			clear(times)
			changes = nil
		})
	}
}
