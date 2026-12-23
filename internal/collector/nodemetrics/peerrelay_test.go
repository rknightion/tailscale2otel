package nodemetrics_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector/nodemetrics"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// TestPeerRelayScrapeAssessment exercises the node metrics HTTP scrape and
// emission path with two replicas. The fake discoverer represents the changing
// input target set, independent of the two expected replica aliases.
func TestPeerRelayScrapeAssessment(t *testing.T) {
	var packetsA, packetsB atomic.Int64
	var downB atomic.Bool
	packetsA.Store(10)
	packetsB.Store(10)
	urlA := peerRelayEndpoint(t, &packetsA, 4, nil)
	urlB := peerRelayEndpoint(t, &packetsB, 1, &downB)
	relayA := nodemetrics.Target{URL: urlA, Instance: "relay-0"}
	relayB := nodemetrics.Target{URL: urlB, Instance: "relay-1"}
	// The duplicate represents overlapping static and dynamic target selection.
	discovery := &fakeDiscoverer{targets: []nodemetrics.Target{
		{URL: urlA, Instance: "duplicate-of-relay-0"}, relayB,
	}}
	interval := time.Minute
	now := time.Unix(1_700_000_000, 0)
	collector := nodemetrics.New(nodemetrics.Options{
		Targets:           []nodemetrics.Target{relayA},
		Discoverer:        discovery,
		DiscoveryInterval: interval,
		Now:               func() time.Time { return now },
	})
	collect := func(t *testing.T) *telemetrytest.Recorder {
		t.Helper()
		now = now.Add(interval)
		rec := telemetrytest.New()
		if err := collector.Collect(t.Context(), rec.Emitter()); err != nil {
			t.Fatalf("Collect() with a healthy relay returned %v", err)
		}
		return rec
	}

	const (
		up                  = "tailscale.node.up"
		discoverySuccess    = "tailscale2otel.nodemetrics.discovery.success"
		discoveryTargets    = "tailscale2otel.nodemetrics.discovery.targets"
		bytesForwarded      = "tailscale.node.peer_relay.io"
		packetsForwarded    = "tailscale.node.peer_relay.packets"
		endpoints           = "tailscale.node.peer_relay.endpoints"
		rawBytesForwarded   = "tailscaled_peer_relay_forwarded_bytes_total"
		rawPacketsForwarded = "tailscaled_peer_relay_forwarded_packets_total"
	)
	healthy := map[string]float64{"relay-0": 1, "relay-1": 1}
	open := map[string]float64{"relay-0": 4, "relay-1": 1}
	baseline := collect(t)
	wantPeerRelayPoints(t, baseline, up, healthy)
	wantPeerRelayPoints(t, baseline, bytesForwarded, nil)

	t.Run("uneven traffic", func(t *testing.T) {
		packetsA.Add(9)
		packetsB.Add(1)
		rec := collect(t)
		wantGauge(t, rec, discoverySuccess, nil, 1)
		wantGauge(t, rec, discoveryTargets, nil, 2)
		wantPeerRelayPoints(t, rec, up, healthy)
		wantPeerRelayPoints(t, rec, endpoints, open)
		wantBytes := map[string]float64{"relay-0": 900, "relay-1": 100}
		wantPackets := map[string]float64{"relay-0": 9, "relay-1": 1}
		wantPeerRelayPoints(t, rec, bytesForwarded, wantBytes)
		wantPeerRelayPoints(t, rec, rawBytesForwarded, wantBytes)
		wantPeerRelayPoints(t, rec, packetsForwarded, wantPackets)
		wantPeerRelayPoints(t, rec, rawPacketsForwarded, wantPackets)
	})

	t.Run("idle relay", func(t *testing.T) {
		packetsA.Add(9)
		rec := collect(t)
		wantPeerRelayPoints(t, rec, up, healthy)
		wantPeerRelayPoints(t, rec, endpoints, open)
		// Relay 1 returns the same cumulative counter and emits no new delta.
		wantPeerRelayPoints(t, rec, bytesForwarded, map[string]float64{"relay-0": 900})
	})

	t.Run("failed scrape", func(t *testing.T) {
		downB.Store(true)
		rec := collect(t)
		wantGauge(t, rec, discoverySuccess, nil, 1)
		wantGauge(t, rec, discoveryTargets, nil, 2)
		wantPeerRelayPoints(t, rec, up, map[string]float64{"relay-0": 1, "relay-1": 0})
		wantPeerRelayPoints(t, rec, endpoints, map[string]float64{"relay-0": 4})
		downB.Store(false)
	})

	t.Run("failed discovery refresh", func(t *testing.T) {
		discovery.setErr(errors.New("fixture discovery unavailable"))
		rec := collect(t)
		wantGauge(t, rec, discoverySuccess, nil, 0)
		wantGauge(t, rec, discoveryTargets, nil, 2)
		wantPeerRelayPoints(t, rec, up, healthy)
		discovery.setErr(nil)
	})

	t.Run("expected replica missing from a successful refresh", func(t *testing.T) {
		discovery.setTargets(nil)
		rec := collect(t)
		wantGauge(t, rec, discoverySuccess, nil, 1)
		wantGauge(t, rec, discoveryTargets, nil, 1)
		wantPeerRelayPoints(t, rec, up, map[string]float64{"relay-0": 1})
		wantPeerRelayPoints(t, rec, endpoints, map[string]float64{"relay-0": 4})
	})
}

func peerRelayEndpoint(t *testing.T, packets *atomic.Int64, endpoints int, down *atomic.Bool) string {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /metrics", func(w http.ResponseWriter, _ *http.Request) {
		if down != nil && down.Load() {
			http.Error(w, "fixture unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		count := packets.Load()
		fmt.Fprintf(w, `# TYPE tailscaled_peer_relay_forwarded_bytes_total counter
tailscaled_peer_relay_forwarded_bytes_total{transport_in="udp4",transport_out="udp4"} %d
# TYPE tailscaled_peer_relay_forwarded_packets_total counter
tailscaled_peer_relay_forwarded_packets_total{transport_in="udp4",transport_out="udp4"} %d
# TYPE tailscaled_peer_relay_endpoints gauge
tailscaled_peer_relay_endpoints{state="open"} %d
`, count*100, count, endpoints)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv.URL + "/metrics"
}

// Match the entire per-replica point set, so a missing replica, duplicate
// alias or zero-valued down point cannot pass as an idle counter.
func wantPeerRelayPoints(t *testing.T, rec *telemetrytest.Recorder, metric string, want map[string]float64) {
	t.Helper()
	points := rec.MetricPoints(metric)
	if len(points) != len(want) {
		t.Fatalf("%s points = %+v, want %v", metric, points, want)
	}
	for node, value := range want {
		p, ok := pointByAttr(points, map[string]string{"tailscale.node": node})
		if !ok || p.Value != value {
			t.Errorf("%s for %s = %+v (present %t), want %v", metric, node, p, ok, value)
		}
	}
}
