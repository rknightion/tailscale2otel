package peerstatus

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/jsonbudget"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

const (
	countMetric   = "tailscale.peer.last_protocol.count"
	protocolClass = "tailscale.peer.protocol_class"
)

// statusReplay uses the same SnapshotCollector boundary as live pollers.
// Its client is always backed by an in-memory transport.
type statusReplay struct {
	client *http.Client
}

func (*statusReplay) Name() string                   { return "peerstatus" }
func (*statusReplay) DefaultInterval() time.Duration { return time.Minute }

func (c *statusReplay) Collect(ctx context.Context, emitter telemetry.Emitter) error {
	points, err := c.read(ctx)
	// A failed read clears the prior points. An empty but successful peer map
	// instead produces three zero counts. The scheduler records scrape health.
	emitter.GaugeSnapshot(countMetric, "1", "Peers by last observed protocol on this observer", points)
	return err
}

func (c *statusReplay) read(ctx context.Context) ([]telemetry.GaugePoint, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock/localapi/v0/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("local status request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("local status returned HTTP %d", resp.StatusCode)
	}

	// Decode only the fields needed for aggregation. The map keys identify rows
	// in this response and are discarded with the snapshot.
	var status struct {
		BackendState string
		Peer         map[string]struct{ LastProtocol string }
	}
	if err := jsonbudget.Decode(resp.Body, jsonbudget.Of("peerstatus replay", 1<<20, ""), &status); err != nil {
		return nil, errors.New("local status response could not be decoded")
	}
	if status.BackendState != "Running" {
		return nil, errors.New("local status backend is not running")
	}

	counts := map[string]float64{"hybrid": 0, "wireguard_v1": 0, "unknown": 0}
	for _, peer := range status.Peer {
		switch peer.LastProtocol {
		case "wg-v1-ts-pqh-v1":
			counts["hybrid"]++
		case "wg-v1":
			counts["wireguard_v1"]++
		default:
			counts["unknown"]++
		}
	}
	points := make([]telemetry.GaugePoint, 0, len(counts))
	for class, count := range counts {
		points = append(points, telemetry.GaugePoint{
			Value: count,
			Attrs: telemetry.Attrs{protocolClass: class},
		})
	}
	return points, nil
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type ratio struct {
	value   float64
	defined bool
}

func fraction(numerator, denominator float64) ratio {
	if denominator == 0 {
		return ratio{}
	}
	return ratio{numerator / denominator, true}
}

func TestPeerStatusReplay(t *testing.T) {
	const mixed = `{
		"Version":"1.106.5","BackendState":"Running","Self":{"HostName":"synthetic-private-detail"},
		"Peer":{
			"fixture-a":{"LastProtocol":"wg-v1-ts-pqh-v1","Online":false,"Active":false},
			"fixture-b":{"Protocol":"wg-v1","LastProtocol":"wg-v1"},
			"fixture-c":{"LastProtocol":""},
			"fixture-d":{"LastProtocol":"synthetic-private-detail"}
		}
	}`
	fixtures := []struct {
		name          string
		code          int
		body          string
		counts        map[string]float64
		hybridShare   ratio
		knownCoverage ratio
	}{
		{
			name: "mixed observations", code: http.StatusOK, body: mixed,
			counts:      map[string]float64{"hybrid": 1, "wireguard_v1": 1, "unknown": 2},
			hybridShare: ratio{0.5, true}, knownCoverage: ratio{0.5, true},
		},
		{
			name: "unchanged snapshot", code: http.StatusOK, body: mixed,
			counts:      map[string]float64{"hybrid": 1, "wireguard_v1": 1, "unknown": 2},
			hybridShare: ratio{0.5, true}, knownCoverage: ratio{0.5, true},
		},
		{
			name: "denied", code: http.StatusForbidden, body: "synthetic-private-detail",
		},
		{
			name: "recovered with peer churn", code: http.StatusOK,
			body: `{"Version":"1.106.7","BackendState":"Running","Peer":{
				"fixture-a":{"LastProtocol":"wg-v1-ts-pqh-v1"},
				"fixture-b":{"Protocol":"wg-v1-ts-pqh-v1","LastProtocol":"wg-v1-ts-pqh-v1"},
				"fixture-e":{}
			}}`,
			counts:      map[string]float64{"hybrid": 2, "wireguard_v1": 0, "unknown": 1},
			hybridShare: ratio{1, true}, knownCoverage: ratio{2.0 / 3.0, true},
		},
		{
			name: "malformed", code: http.StatusOK,
			body: `{"BackendState":"Running","Peer":{"fixture-a":{"LastProtocol":"wg-v1"}}`,
		},
		{
			name: "previous release", code: http.StatusOK,
			body: `{"Version":"1.106.4","BackendState":"Running","Peer":{
				"fixture-a":{"Protocol":"wg-v1","Active":true},
				"fixture-b":{"Protocol":"wg-v1-ts-pqh-v1","Active":true}
			}}`,
			counts:        map[string]float64{"hybrid": 0, "wireguard_v1": 0, "unknown": 2},
			knownCoverage: ratio{0, true},
		},
		{
			name: "stopped observer", code: http.StatusOK, body: `{"BackendState":"Stopped","Peer":null}`,
		},
		{
			name: "running with no peers", code: http.StatusOK, body: `{"BackendState":"Running","Peer":null}`,
			counts: map[string]float64{"hybrid": 0, "wireguard_v1": 0, "unknown": 0},
		},
	}

	synctest.Test(t, func(t *testing.T) {
		var reads atomic.Int64
		client := &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
			if req.Method != http.MethodGet || req.URL.RequestURI() != "/localapi/v0/status" || req.Body != nil {
				t.Error("expected a read-only LocalAPI status request with peers")
				return nil, errors.New("unexpected status request")
			}
			read := reads.Add(1)
			if read > int64(len(fixtures)) {
				t.Error("unexpected additional local status read")
				return nil, errors.New("replay exhausted")
			}
			frame := fixtures[read-1]
			return &http.Response{
				StatusCode: frame.code,
				Body:       io.NopCloser(strings.NewReader(frame.body)),
			}, nil
		})}

		var diagnostics bytes.Buffer
		rec := telemetrytest.New()
		registry := collector.NewRegistry()
		const interval = time.Minute
		registry.Register(&statusReplay{client}, interval)
		scheduler := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
			collector.WithLogger(slog.New(slog.NewTextHandler(&diagnostics, nil))),
			collector.WithStaggerWindow(0))
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- scheduler.Run(ctx, registry) }()

		for i, frame := range fixtures {
			if i == 0 {
				synctest.Wait()
			} else {
				synctest.Sleep(interval)
			}
			if read := reads.Load(); read != int64(i+1) {
				t.Fatalf("%s: status reads = %d, want %d", frame.name, read, i+1)
			}
			success := rec.MetricPoints(collector.MetricScrapeSuccess)
			wantSuccess := 0.0
			if frame.counts != nil {
				wantSuccess = 1
			}
			if len(success) != 1 || success[0].Value != wantSuccess {
				t.Fatalf("%s: scrape success = %v, want %g", frame.name, success, wantSuccess)
			}
			latest := rec.MetricPoints(collector.MetricScrapeLastTimestamp)
			if len(latest) != 1 || latest[0].Value != float64(time.Now().Unix()) {
				t.Fatalf("%s: missing or stale scrape timestamp: %v", frame.name, latest)
			}

			got := map[string]float64{}
			points := rec.MetricPoints(countMetric)
			for _, p := range points {
				class, present := p.Attrs[protocolClass]
				if !present || len(p.Attrs) != 1 || p.Kind != "gauge" || p.Unit != "1" {
					t.Fatalf("%s: unexpected gauge metadata or labels: %+v", frame.name, p)
				}
				got[class] = p.Value
			}
			if len(points) != len(frame.counts) || !maps.Equal(got, frame.counts) {
				t.Fatalf("%s: protocol counts = %v (%d points), want %v", frame.name, got, len(points), frame.counts)
			}
			known := got["hybrid"] + got["wireguard_v1"]
			if share := fraction(got["hybrid"], known); share != frame.hybridShare {
				t.Errorf("%s: hybrid share = %+v, want %+v", frame.name, share, frame.hybridShare)
			}
			if coverage := fraction(known, known+got["unknown"]); coverage != frame.knownCoverage {
				t.Errorf("%s: known coverage = %+v, want %+v", frame.name, coverage, frame.knownCoverage)
			}
		}
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Errorf("scheduler returned %v after cancellation, want context.Canceled", err)
		}
		if read := reads.Load(); read != int64(len(fixtures)) {
			t.Errorf("total status reads after shutdown = %d, want %d", read, len(fixtures))
		}
		if len(rec.LogRecords()) != 0 || strings.Contains(diagnostics.String(), "synthetic-private-detail") {
			t.Error("status payload leaked to logs")
		}
	})
}
