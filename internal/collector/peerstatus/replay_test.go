package peerstatus

import (
	"bytes"
	"context"
	"errors"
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
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

const (
	countMetric   = "tailscale.peer.last_protocol.count"
	protocolClass = "tailscale.peer.protocol_class"
)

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
			name: "over budget", code: http.StatusOK,
			body: strings.Repeat(" ", 8<<20) + `{"BackendState":"Running","Peer":{}}`,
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
		registry.Register(&Collector{client}, interval)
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
