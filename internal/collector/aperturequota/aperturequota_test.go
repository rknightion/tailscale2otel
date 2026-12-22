package aperturequota

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/apistate"
	"github.com/rknightion/tailscale2otel/v5/internal/jsonbudget"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

func TestQuotaSnapshot(t *testing.T) {
	const response = `{"buckets":[
		{"name":"private-test-bucket","current":-2,"capacity":100,"rate":"fixture-rate","models":["fixture-model"],"paused":true,"last_updated":"fixture-time"},
		{"current":0,"capacity":100},
		{"current":19,"capacity":100},
		{"current":20,"capacity":100},
		{"current":40,"capacity":100,"paused":true},
		{"current":0,"capacity":0},
		{"current":12},
		{"current":null,"capacity":100}
	]}`
	ticks := []struct {
		status int
		body   string
		counts map[string]float64
		paused float64
		state  string
	}{
		{200, response, map[string]float64{"depleted": 2, "low": 1, "healthy": 2, "unknown": 3}, 2, "supported"},
		{403, "private-test-error", nil, 0, "scope_denied"},
		{200, `{"buckets":[]}`, map[string]float64{"depleted": 0, "low": 0, "healthy": 0, "unknown": 0}, 0, "supported"},
	}
	var requests atomic.Int32
	c := startGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.RequestURI != "/api/quotas" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("expected only a read of /api/quotas using network identity")
		}
		index := int(requests.Add(1)) - 1
		if index >= len(ticks) {
			t.Error("unexpected quota request")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(ticks[index].status)
		_, _ = fmt.Fprint(w, ticks[index].body)
	}))

	rec := telemetrytest.New()
	for _, tick := range ticks {
		err := c.Collect(t.Context(), rec.Emitter())
		if tick.status != 200 {
			if code, ok := apistate.HTTPStatus(err); !ok || code != tick.status || strings.Contains(err.Error(), "private-test-error") {
				t.Fatalf("expected a redacted quota HTTP %d, got %v", tick.status, err)
			}
		} else if err != nil {
			t.Fatal(err)
		}

		counts := map[string]float64{}
		points := rec.MetricPoints("tailscale.aperture.quota.buckets")
		for _, point := range points {
			band, ok := point.Attrs["balance_band"]
			if len(point.Attrs) != 1 || !ok || point.Kind != "gauge" || point.Unit != "1" {
				t.Fatalf("unexpected quota point: %+v", point)
			}
			counts[band] = point.Value
		}
		if len(points) != len(tick.counts) || !maps.Equal(counts, tick.counts) {
			t.Fatalf("counts = %v, want %v", counts, tick.counts)
		}

		paused := rec.MetricPoints("tailscale.aperture.quota.paused")
		if tick.counts == nil {
			if len(paused) != 0 {
				t.Fatalf("failed read retained paused count: %v", paused)
			}
		} else if len(paused) != 1 || len(paused[0].Attrs) != 0 || paused[0].Value != tick.paused {
			t.Fatalf("paused = %v, want %.0f with no attributes", paused, tick.paused)
		}

		var active []string
		for _, point := range rec.MetricPoints("tailscale2otel.api.availability") {
			if point.Attrs["io.m7kni.exporter.collector.name"] == "aperturequota" &&
				point.Attrs["tailscale.api.operation"] == "aperture_quotas" && point.Value == 1 {
				active = append(active, point.Attrs["tailscale.api.state"])
			}
		}
		if len(active) != 1 || active[0] != tick.state {
			t.Fatalf("current quota API state = %v, want %s", active, tick.state)
		}
	}
	if got := int(requests.Load()); got != len(ticks) {
		t.Fatalf("requests = %d, want %d", got, len(ticks))
	}
	if len(rec.LogRecords()) != 0 {
		t.Fatal("unexpected quota logs")
	}
}

func TestQuotaRefusesRedirect(t *testing.T) {
	c := startGateway(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/quotas" {
			t.Error("followed quota endpoint redirect")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		http.Redirect(w, r, "/other", http.StatusTemporaryRedirect)
	}))
	err := c.Collect(t.Context(), telemetrytest.New().Emitter())
	if code, ok := apistate.HTTPStatus(err); !ok || code != http.StatusTemporaryRedirect {
		t.Fatalf("error = %v, want HTTP 307", err)
	}
}

func TestQuotaRejectsUnusableBody(t *testing.T) {
	for _, tc := range []struct {
		name     string
		body     string
		tooLarge bool
	}{
		{name: "missing list", body: `{"items":[]}`},
		{name: "null list", body: `{"buckets":null}`},
		{name: "invalid number", body: `{"buckets":[{"current":"private-test-label","capacity":100}]}`},
		{name: "oversized stream", body: strings.Repeat(" ", 2<<20) + `{"buckets":[]}`, tooLarge: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := startGateway(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.(http.Flusher).Flush() // Exercise the read budget without Content-Length.
				_, _ = fmt.Fprint(w, tc.body)
			}))
			rec := telemetrytest.New()
			err := c.Collect(t.Context(), rec.Emitter())
			if err == nil || strings.Contains(err.Error(), "private-test-label") || errors.Is(err, jsonbudget.ErrTooLarge) != tc.tooLarge {
				t.Fatalf("unexpected result for %s: %v", tc.name, err)
			}
			if len(rec.MetricPoints("tailscale.aperture.quota.buckets")) != 0 || len(rec.MetricPoints("tailscale.aperture.quota.paused")) != 0 {
				t.Fatal("failed JSON decode published a quota snapshot")
			}
		})
	}
}

func TestQuotaEndpointScope(t *testing.T) {
	for _, endpoint := range []string{
		"http://example.test/api/quotas",
		"https://example.test/api/quotas/refill",
		"https://example.test/api/%71uotas",
		"https://user@example.test/api/quotas",
		"https://example.test:70000/api/quotas",
		"https://example.test:/api/quotas",
		"https://example.test/api/quotas?",
		"https://example.test/api/quotas#",
	} {
		if validEndpoint(endpoint) {
			t.Errorf("accepted invalid endpoint %q", endpoint)
		}
	}
	if !validEndpoint("https://example.test:8443/api/quotas") {
		t.Error("rejected an exact HTTPS endpoint")
	}
}

func startGateway(t *testing.T, handler http.Handler) *Collector {
	t.Helper()
	server := httptest.NewTLSServer(handler)
	t.Cleanup(server.Close)
	c := New(server.URL + "/api/quotas")
	pool := x509.NewCertPool()
	pool.AddCert(server.Certificate())
	c.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	return c
}
