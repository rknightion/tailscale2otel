package aperturemetrics

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

const exampleMetrics = `# HELP custom_thing A metric with private synthetic labels.
# TYPE custom_thing gauge
custom_thing{user="fixture-private-name"} 1
custom_thing{user="another-fixture"} 2
# TYPE other_thing histogram
other_thing_bucket{le="0.2"} 1
other_thing_bucket{le="+Inf"} 2
other_thing_sum 0.5
other_thing_count 2
`

func TestGatewayMetricsSnapshots(t *testing.T) {
	ticks := []struct {
		name  string
		code  int
		body  string
		valid bool
	}{
		{"private labels and histogram", 200, exampleMetrics, true},
		{"denied", 403, "fixture-private-body", false},
		{"empty valid response", 200, "# No samples\n", true},
		{"invalid response", 200, "not valid fixture-private-body\n", false},
		{"chunked oversized body", 200, strings.Repeat(" ", 2<<20), false},
	}
	var index atomic.Int32
	gw := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.RequestURI != "/metrics" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("expected one HTTPS GET without application credentials")
		}
		i := int(index.Add(1)) - 1
		if i >= len(ticks) {
			t.Error("unexpected metric request")
			return
		}
		tick := ticks[i]
		w.Header().Set("Content-Type", "text/plain; version=0.0.4")
		w.WriteHeader(tick.code)
		w.(http.Flusher).Flush()
		_, _ = io.WriteString(w, tick.body)
	}))
	defer gw.Close()
	c := New(gw.URL+"/metrics", nil)
	pool := x509.NewCertPool()
	pool.AddCert(gw.Certificate())
	c.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	rec := telemetrytest.New()
	for i, tick := range ticks {
		err := c.Collect(t.Context(), rec.Emitter())
		if tick.valid != (err == nil) || err != nil && strings.Contains(err.Error(), "fixture-private-body") {
			t.Fatalf("%s: unexpected result %v", tick.name, err)
		}
		if tick.code == 403 {
			if code, ok := apistate.HTTPStatus(err); !ok || code != 403 {
				t.Fatalf("code=%d, want forbidden", code)
			}
		}
		metrics := map[string]float64{
			"tailscale.aperture.gateway.samples":  0,
			"tailscale.aperture.gateway.families": 0,
		}
		if i == 0 {
			metrics["tailscale.aperture.gateway.samples"] = 3
			metrics["tailscale.aperture.gateway.families"] = 2
		}
		for metric, want := range metrics {
			got := rec.MetricPoints(metric)
			if tick.valid {
				if len(got) != 1 || len(got[0].Attrs) != 0 || got[0].Value != want || got[0].Unit != "1" {
					t.Fatalf("%s: %s = %+v, want %g with no labels", tick.name, metric, got, want)
				}
			} else if len(got) != 0 {
				t.Fatalf("%s: stale snapshot %+v", tick.name, got)
			}
		}
	}
	for _, metric := range rec.MetricNames() {
		if strings.Contains(metric, "custom_thing") || strings.Contains(metric, "other_thing") {
			t.Fatalf("unexpected forwarded family %s", metric)
		}
	}
}
