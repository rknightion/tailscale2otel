package aperturemetrics

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

const exampleNative = `# TYPE aperture_llm_requests_inflight gauge
aperture_llm_requests_inflight{instance_id="fixture-instance"} 3
# TYPE aperture_active_users gauge
aperture_active_users{instance_id="fixture-instance"} 4
# TYPE aperture_pricing_unknown_models gauge
aperture_pricing_unknown_models{instance_id="fixture-instance",pricing_revision="fixture-revision"} 2
# TYPE aperture_db_size_bytes gauge
aperture_db_size_bytes{instance_id="fixture-instance"} 200
# TYPE aperture_wal_size_bytes gauge
aperture_wal_size_bytes{instance_id="fixture-instance"} 80
# TYPE aperture_llm_responses_total counter
aperture_llm_responses_total{instance_id="fixture-instance",model="fixture-test-chat",status="2xx"} 10
aperture_llm_responses_total{instance_id="fixture-instance",model="fixture-test-embed",status="201"} 20
aperture_llm_responses_total{instance_id="fixture-instance",model="fixture-test-chat",status="429"} 3
aperture_llm_responses_total{instance_id="fixture-instance",model="fixture-test-chat",status="unknown-private-code"} 1
# TYPE aperture_hook_calls_total counter
aperture_hook_calls_total{instance_id="fixture-instance",status="503"} 5
aperture_hook_calls_total{instance_id="fixture-instance",status="301"} 1
aperture_hook_calls_total{instance_id="fixture-instance",status="401"} 2
# TYPE aperture_auth_rejections_total counter
aperture_auth_rejections_total{instance_id="fixture-instance"} 5
# TYPE aperture_model_routing_failures_total counter
aperture_model_routing_failures_total{instance_id="fixture-instance",model="fixture-test-chat"} 6
# TYPE aperture_quota_violations_total counter
aperture_quota_violations_total{instance_id="fixture-instance",quota_name="fixture-first"} 4
aperture_quota_violations_total{instance_id="fixture-instance",quota_name="fixture-second"} 3
# TYPE aperture_sqlite_locked_errors_total counter
aperture_sqlite_locked_errors_total{instance_id="fixture-instance"} 8
# TYPE aperture_usage_reporting_failures_total counter
aperture_usage_reporting_failures_total{instance_id="fixture-instance"} 9
# TYPE aperture_llm_response_duration_seconds histogram
aperture_llm_response_duration_seconds_bucket{instance_id="fixture-instance",model="fixture-test-chat",le="+Inf"} 5
aperture_llm_response_duration_seconds_sum{instance_id="fixture-instance",model="fixture-test-chat"} 2
aperture_llm_response_duration_seconds_count{instance_id="fixture-instance",model="fixture-test-chat"} 5
aperture_llm_response_duration_seconds_bucket{instance_id="fixture-instance",model="fixture-test-embed",le="+Inf"} 6
aperture_llm_response_duration_seconds_sum{instance_id="fixture-instance",model="fixture-test-embed"} 3.5
aperture_llm_response_duration_seconds_count{instance_id="fixture-instance",model="fixture-test-embed"} 6
# TYPE aperture_hook_response_duration_seconds histogram
aperture_hook_response_duration_seconds_bucket{instance_id="fixture-instance",le="+Inf"} 7
aperture_hook_response_duration_seconds_sum{instance_id="fixture-instance"} 4
aperture_hook_response_duration_seconds_count{instance_id="fixture-instance"} 7
`

func TestGatewayMetricsNativeAggregates(t *testing.T) {
	var calls atomic.Int32
	gw := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			_, _ = io.WriteString(w, exampleNative)
			return
		}
		// Restarts can lower values. Missing families and wrong instrument
		// types must clear their previous series.
		_, _ = io.WriteString(w, "# TYPE aperture_llm_requests_inflight gauge\naperture_llm_requests_inflight 1\n"+
			"# TYPE aperture_active_users counter\naperture_active_users 3\n")
	}))
	defer gw.Close()
	c := New(gw.URL+"/metrics", nil)
	pool := x509.NewCertPool()
	pool.AddCert(gw.Certificate())
	c.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	rec := telemetrytest.New()
	if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
		t.Fatal(err)
	}
	expected := []struct {
		name, unit, attr string
		points           map[string]float64
	}{
		{"inflight", "1", "", map[string]float64{"": 3}},
		{"users", "1", "", map[string]float64{"": 4}},
		{"unknown_models", "1", "", map[string]float64{"": 2}},
		{"storage", "By", "storage", map[string]float64{"db": 200, "wal": 80}},
		{"responses.lifetime", "1", "status_class", map[string]float64{"2xx": 30, "3xx": 0, "4xx": 0, "429": 3, "5xx": 0, "other": 1}},
		{"hook_calls.lifetime", "1", "status_class", map[string]float64{"2xx": 0, "3xx": 1, "4xx": 2, "429": 0, "5xx": 5, "other": 0}},
		{"failures.lifetime", "1", "failure_kind", map[string]float64{"auth": 5, "routing": 6, "quota": 7, "sqlite_locked": 8, "usage_reporting": 9}},
		{"duration.lifetime_sum", "s", "source", map[string]float64{"llm": 5.5, "hook": 4}},
		{"duration.lifetime_count", "1", "source", map[string]float64{"llm": 11, "hook": 7}},
	}
	const prefix = "tailscale.aperture.gateway."
	for _, want := range expected {
		actual := map[string]float64{}
		points := rec.MetricPoints(prefix + want.name)
		for _, point := range points {
			group := ""
			// Responses also carry the model; summing it away must give the
			// same totals as before.
			if want.name == "responses.lifetime" {
				delete(point.Attrs, "gen_ai.request.model")
			}
			if want.attr == "" {
				if len(point.Attrs) != 0 {
					t.Errorf("%s carries unexpected labels: %+v", want.name, point.Attrs)
				}
			} else {
				group = point.Attrs[want.attr]
				if group == "" || len(point.Attrs) != 1 {
					t.Errorf("%s carries unexpected labels: %+v", want.name, point.Attrs)
				}
			}
			if point.Kind != "gauge" || point.Unit != want.unit {
				t.Errorf("%s should be a gauge with unit %s: %+v", want.name, want.unit, point)
			}
			actual[group] += point.Value
		}
		if !maps.Equal(want.points, actual) {
			t.Errorf("%s = %v, want %v", want.name, actual, want.points)
		}
	}
	if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
		t.Fatal(err)
	}
	for _, want := range expected {
		points := rec.MetricPoints(prefix + want.name)
		if want.name == "inflight" {
			if len(points) != 1 || points[0].Value != 1 {
				t.Errorf("inflight after next scrape = %v, want 1", points)
			}
		} else if len(points) != 0 {
			t.Errorf("%s retained absent or mistyped points: %+v", want.name, points)
		}
	}
}
