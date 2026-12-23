package acl_test

import (
	"context"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector/acl"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v6/internal/enrich"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
)

func TestAppConnectorCoverage(t *testing.T) {
	const policy = `{
		"nodeAttrs": [
			{
				// A device matching two connector tags still counts once.
				"target": ["*"],
				"app": {"tailscale.com/app-connectors": [
					{"name":"fixture-single","connectors":["tag:single","tag:overlap"],"domains":["single.example.com"]},
					{"name":"fixture-many","connectors":["tag:overlap","tag:secondary"],"mode":"magicip","domains":["many.example.com"]},
					{"name":"fixture-empty","connectors":["tag:offline"],"domains":["empty.example.com"]},
				]},
			},
			{
				"target": ["*"],
				"app": {"tailscale.com/app-connectors": [
					{"name":"fixture-unknown","connectors":["tag:awaiting","tag:single"],"domains":["unknown.example.com"]},
					{"name":"fixture-shared","connectors":["tag:shared"],"domains":["shared.example.com"]},
					{"name":"fixture-unsupported","connectors":["tag://fixture/remote"],"domains":["unsupported.example.com"]},
				]},
			},
		],
	}`
	const fleet = `{"devices":[
		{"id":"fixture-1","nodeId":"node-fixture-1","tags":["tag:single","tag:overlap"],"connectedToControl":true},
		{"id":"fixture-2","nodeId":"node-fixture-2","tags":["tag:secondary"],"connectedToControl":true},
		{"id":"fixture-3","nodeId":"node-fixture-3","tags":["tag:awaiting"]},
		{"id":"fixture-4","nodeId":"node-fixture-4","tags":["tag:offline"],"connectedToControl":false},
		{"id":"fixture-5","nodeId":"node-fixture-5","tags":["tag:shared"],"isExternal":true,"connectedToControl":true}
	]}`

	currentPolicy, currentFleet := policy, fleet
	deviceStatus, policyStatus := http.StatusOK, http.StatusOK
	var fixtureMu sync.Mutex
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fixtureMu.Lock()
		defer fixtureMu.Unlock()
		if r.Method != http.MethodGet {
			t.Errorf("unexpected API request %s %s", r.Method, r.URL)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		switch r.URL.Path {
		case "/api/v2/tailnet/example.com/acl":
			w.Header().Set("Content-Type", "application/hujson")
			w.WriteHeader(policyStatus)
			_, _ = io.WriteString(w, currentPolicy)
		case "/api/v2/tailnet/example.com/devices":
			if r.URL.Query().Get("fields") != "all" {
				t.Errorf("device inventory query omits fields=all: %s", r.URL)
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(deviceStatus)
			_, _ = io.WriteString(w, currentFleet)
		default:
			t.Errorf("unexpected API request %s", r.URL)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	client, err := tsapi.NewClient(tsapi.Options{
		BaseURL: server.URL, Tailnet: "example.com", HTTPClient: server.Client(),
	})
	if err != nil {
		t.Fatal(err)
	}

	const interval = 15 * time.Second
	clock := time.Unix(1_000_000, 0)
	now := func() time.Time { return clock }
	cache := enrich.NewDeviceCache(enrich.WithClock(now))
	collector := acl.New(client, 0, now, acl.WithAppConnectorInventory(cache, interval))
	deviceCollector := devices.New(client, cache, interval, false, false,
		devices.WithDeviceInvites(false), devices.WithClock(now))

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	rec := telemetrytest.New()
	e := rec.Emitter()
	expectCoverage := func(want map[string]float64) {
		t.Helper()
		got := make(map[string]float64)
		for _, p := range rec.MetricPoints("tailscale.app_connector.apps") {
			key, ok := p.Attrs["online_candidates"]
			if !ok || len(p.Attrs) != 1 || p.Unit != "1" || p.Kind != "gauge" {
				t.Fatalf("unexpected candidate metric: kind=%s unit=%s attrs=%v", p.Kind, p.Unit, p.Attrs)
			}
			if _, exists := got[key]; exists {
				t.Fatalf("duplicate datapoint in %s", key)
			}
			got[key] = p.Value
		}
		if !maps.Equal(got, want) {
			t.Errorf("connector coverage = %v, want %v", got, want)
		}
	}
	tickPolicy := func() {
		t.Helper()
		if err := collector.Collect(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	tickDevices := func() {
		t.Helper()
		if err := deviceCollector.Collect(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	incomplete := map[string]float64{"none": 0, "one": 0, "multiple": 0, "unknown": 6}
	complete := map[string]float64{"none": 2, "one": 1, "multiple": 1, "unknown": 2}

	tickPolicy()
	expectCoverage(incomplete)
	tickDevices()
	tickPolicy()
	expectCoverage(complete)

	clock = clock.Add(3 * interval)
	tickPolicy()
	expectCoverage(incomplete)
	tickDevices()
	tickPolicy()
	expectCoverage(complete)

	fixtureMu.Lock()
	deviceStatus = http.StatusServiceUnavailable
	fixtureMu.Unlock()
	if err := deviceCollector.Collect(ctx, e); err == nil {
		t.Fatal("device poll unexpectedly succeeded")
	}
	tickPolicy()
	expectCoverage(incomplete)

	fixtureMu.Lock()
	deviceStatus = http.StatusOK
	currentFleet = `{"devices":[]}`
	fixtureMu.Unlock()
	tickDevices()
	tickPolicy()
	expectCoverage(map[string]float64{"none": 5, "one": 0, "multiple": 0, "unknown": 1})

	fixtureMu.Lock()
	currentFleet = `{"devices":[{"tags":["tag:single"],"connectedToControl":true}]}`
	fixtureMu.Unlock()
	tickDevices()
	tickPolicy()
	expectCoverage(incomplete)

	fixtureMu.Lock()
	currentPolicy = `{}`
	fixtureMu.Unlock()
	tickPolicy()
	expectCoverage(map[string]float64{"none": 0, "one": 0, "multiple": 0, "unknown": 0})

	fixtureMu.Lock()
	currentPolicy = `{"nodeAttrs":[{"target":["*"],"app":{"tailscale.com/app-connectors":{}}}]}`
	fixtureMu.Unlock()
	tickPolicy()
	expectCoverage(nil)

	fixtureMu.Lock()
	currentPolicy = policy
	fixtureMu.Unlock()
	tickPolicy()
	expectCoverage(incomplete)

	fixtureMu.Lock()
	policyStatus = http.StatusForbidden
	fixtureMu.Unlock()
	if err := collector.Collect(ctx, e); err == nil {
		t.Fatal("policy poll unexpectedly succeeded")
	}
	expectCoverage(nil)
}
