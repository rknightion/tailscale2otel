package aperturemetrics

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	dto "github.com/prometheus/client_model/go"

	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// exampleFamilies renders a synthetic gateway with n observations per histogram.
func exampleFamilies(n int) string {
	var b strings.Builder
	add := func(name, kind, labels string, value int) {
		if !strings.Contains(b.String(), "# TYPE "+name+" ") {
			fmt.Fprintf(&b, "# TYPE %s %s\n", name, kind)
		}
		fmt.Fprintf(&b, "%s{%s} %d\n", name, labels, value)
	}
	const id = `instance_id="fixture-instance",node_id="fixture-node",fqdn="gateway.example.com",pricing_revision="fixture-revision"`
	histogram := func(name, labels string) {
		fmt.Fprintf(&b, "# TYPE %s histogram\n", name)
		for _, le := range []string{"0.1", "1", "5", "30", "+Inf"} {
			count := n
			if le == "0.1" {
				count = 0
			}
			fmt.Fprintf(&b, "%s_bucket{%s,%s,le=\"%s\"} %d\n", name, id, labels, le, count)
		}
		fmt.Fprintf(&b, "%s_sum{%s,%s} %d\n%s_count{%s,%s} %d\n", name, id, labels, n, name, id, labels, n)
	}
	add("aperture_llm_responses_total", "counter", id+`,model="fixture-chat",status="client_canceled"`, 1)
	add("aperture_llm_responses_total", "counter", id+`,model="fixture-chat",status="other_error"`, 2)
	add("aperture_llm_responses_total", "counter", id+`,model="fixture-chat",status="upstream_transport_error"`, 3)
	add("aperture_llm_responses_total", "counter", id+`,model="a free text <model>",status="timed_out"`, 4)
	add("aperture_hook_calls_total", "counter", id+`,status="timed_out"`, 5)
	add("aperture_llm_tokens_total", "counter", id+`,type="input"`, 30)
	add("aperture_generations_tokens_total", "counter", id+`,type="reasoning"`, 7)
	add("aperture_build_info", "gauge", `commit="fixture",version="v0.0.1"`, 1)
	add("aperture_instance_info", "gauge", id, 1)
	add("aperture_instance_start_time_seconds", "gauge", id, 100)
	add("aperture_capture_json_bytes_total", "gauge", id, 11)
	add("aperture_capture_raw_bytes_total", "gauge", id, 12)
	add("aperture_captured_requests_total", "counter", id, 13)
	add("aperture_header_write_dropped_rows_total", "counter", id, 14)
	add("aperture_chat_messages_total", "counter", id+`,role="user"`, 15)
	add("aperture_chat_frozen_tool_drift_total", "counter", id+`,kind="schema"`, 16)
	add("aperture_chat_sandbox_probes_total", "counter", id+`,outcome="healthy",provider="example"`, 17)
	add("aperture_chat_sandbox_suspended", "gauge", id+`,provider="example"`, 18)
	add("aperture_chat_web_tool_calls_total", "counter", id+`,tool="example_search"`, 19)
	add("aperture_file_store_bytes", "gauge", id+`,location="sqlite_blob",store="chat"`, 20)
	add("aperture_announcement_users", "gauge", id+`,announcement="example",surface="chat",state="pending"`, 21)
	add("aperture_pricing_unknown_model_info", "gauge", id+`,model="fixture-chat",model_id="fixture-long-id",cost_basis="example",cost_basis_source="inferred"`, 1)
	add("aperture_unmapped_thing", "gauge", id, 1)
	histogram("aperture_llm_response_duration_seconds", `model="fixture-chat"`)
	histogram("aperture_hook_response_duration_seconds", `unused="x"`)
	histogram("aperture_chat_turn_gap_seconds", `unused="x"`)
	b.WriteString("# TYPE aperture_http_request_duration_seconds histogram\n")
	for _, route := range []struct {
		path  string
		count int
	}{{"/api/capture/{id}", 2}, {"/direct/{providerID}/{rest...}", 3}, {"/api/capture/0123456789abcdef", 4}, {"/api/logs?user=fixture", 5}} {
		labels := fmt.Sprintf(`code="200",method="GET",path="%s"`, route.path)
		b.WriteString(fmt.Sprintf("aperture_http_request_duration_seconds_bucket{%s,le=\"+Inf\"} %d\n", labels, route.count) +
			fmt.Sprintf("aperture_http_request_duration_seconds_sum{%s} %d\n", labels, route.count) +
			fmt.Sprintf("aperture_http_request_duration_seconds_count{%s} %d\n", labels, route.count))
	}
	return b.String()
}

func gather(t *testing.T, p *telemetry.Provider) map[string][]*dto.Metric {
	t.Helper()
	families, err := p.PromGatherer().Gather()
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]*dto.Metric{}
	for _, f := range families {
		out[f.GetName()] = f.Metric
	}
	return out
}

func series(metrics []*dto.Metric) []string {
	var out []string
	for _, m := range metrics {
		var labels []string
		for _, l := range m.Label {
			if !strings.HasPrefix(l.GetName(), "otel_") {
				labels = append(labels, l.GetName()+"="+l.GetValue())
			}
		}
		value := m.GetGauge().GetValue()
		if h := m.GetHistogram(); h != nil {
			value = float64(h.GetSampleCount())
		}
		slices.Sort(labels)
		out = append(out, fmt.Sprintf("%s %g", strings.Join(labels, ","), value))
	}
	slices.Sort(out)
	return out
}

func TestGatewayMetricsFamilies(t *testing.T) {
	observations := 2
	gw := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, exampleFamilies(observations))
	}))
	defer gw.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p, err := telemetry.NewProvider(ctx, telemetry.Options{ServiceName: "synthetic", Protocol: "stdout", MetricInterval: time.Hour, PrometheusEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Shutdown(ctx) }()
	c := New(gw.URL+"/metrics", nil)
	pool := x509.NewCertPool()
	pool.AddCert(gw.Certificate())
	c.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	if err := c.Collect(ctx, p.Emitter()); err != nil {
		t.Fatal(err)
	}
	// The first scrape only records histogram baselines.
	if got := gather(t, p)["tailscale_aperture_gateway_response_duration_seconds"]; len(got) != 0 {
		t.Fatalf("lifetime observations forwarded: %v", got)
	}
	observations = 5
	if err := c.Collect(ctx, p.Emitter()); err != nil {
		t.Fatal(err)
	}
	got := gather(t, p)
	want := map[string][]string{
		"tailscale_aperture_gateway_response_duration_seconds": {
			"gen_ai_request_model=fixture-chat,source=llm 3", "source=hook 3",
		},
		"tailscale_aperture_gateway_chat_turn_gap_seconds":              {" 3"},
		"tailscale_aperture_gateway_tokens_lifetime_ratio":              {"token_type=input 30"},
		"tailscale_aperture_gateway_generation_tokens_lifetime_ratio":   {"token_type=reasoning 7"},
		"tailscale_aperture_gateway_info_ratio":                         {"version=v0.0.1 1"},
		"tailscale_aperture_gateway_start_time_seconds":                 {" 100"},
		"tailscale_aperture_gateway_capture_size_bytes":                 {"storage=json 11", "storage=raw 12"},
		"tailscale_aperture_gateway_captured_requests_lifetime_ratio":   {" 13"},
		"tailscale_aperture_gateway_header_rows_dropped_lifetime_ratio": {" 14"},
		"tailscale_aperture_gateway_chat_messages_lifetime_ratio":       {"type=user 15"},
		"tailscale_aperture_gateway_chat_events_lifetime_ratio":         {"reason=schema,type=tool_drift 16"},
		"tailscale_aperture_gateway_sandbox_probes_lifetime_ratio":      {"outcome=healthy,sandbox_provider=example 17"},
		"tailscale_aperture_gateway_sandbox_vms_ratio":                  {"sandbox_provider=example,state=suspended 18"},
		"tailscale_aperture_gateway_chat_web_tool_calls_lifetime_ratio": {"gen_ai_tool_name=example_search 19"},
		"tailscale_aperture_gateway_file_store_size_bytes":              {"component=chat,storage=sqlite_blob 20"},
		"tailscale_aperture_gateway_announcement_users_ratio":           {"announcement=example,state=pending,surface=chat 21"},
		"tailscale_aperture_gateway_pricing_unknown_model_ratio": {
			"cost_basis=example,cost_basis_source=inferred,gen_ai_request_model=fixture-chat 1",
		},
		"tailscale_aperture_gateway_http_requests_lifetime_ratio": {
			"http_request_method=GET,http_response_status_code=200,http_route=/api/capture/{id} 2",
			"http_request_method=GET,http_response_status_code=200,http_route=/direct/{providerID}/{rest...} 3",
			"http_request_method=GET,http_response_status_code=200,http_route=other 9",
		},
	}
	for name, expected := range want {
		if actual := series(got[name]); !slices.Equal(actual, expected) {
			t.Errorf("%s = %q, want %q", name, actual, expected)
		}
	}
	responses := strings.Join(series(got["tailscale_aperture_gateway_responses_lifetime_ratio"]), "\n")
	hooks := strings.Join(series(got["tailscale_aperture_gateway_hook_calls_lifetime_ratio"]), "\n")
	for _, line := range []string{
		"gen_ai_request_model=fixture-chat,status_class=client_canceled 1",
		"gen_ai_request_model=fixture-chat,status_class=other_error 2",
		"gen_ai_request_model=fixture-chat,status_class=upstream_transport_error 3",
		"gen_ai_request_model=other,status_class=other 4",
	} {
		if !strings.Contains(responses, line) {
			t.Errorf("responses missing %q:\n%s", line, responses)
		}
	}
	if !strings.Contains(hooks, "status_class=timed_out 5") {
		t.Errorf("hook timeouts missing:\n%s", hooks)
	}
	for name, metrics := range got {
		for _, line := range series(metrics) {
			for _, private := range []string{"fixture-instance", "fixture-node", "gateway.example.com", "fixture-revision", "fixture-long-id", "0123456789abcdef", "user=fixture"} {
				if strings.Contains(line, private) {
					t.Errorf("%s leaked %q: %s", name, private, line)
				}
			}
		}
	}
}

// A model first called between two scrapes must not lose those calls' durations.
func TestGatewayMetricsNewModelDurations(t *testing.T) {
	scrapes := []map[string]int{
		{"fixture-old": 4},
		{"fixture-old": 5, "fixture-new": 3},
		{"fixture-old": 5},
		{"fixture-old": 5, "fixture-new": 4},
	}
	next := 0
	gw := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		const name = "aperture_llm_response_duration_seconds"
		_, _ = fmt.Fprintf(w, "# TYPE %s histogram\n", name)
		for model, n := range scrapes[next] {
			_, _ = fmt.Fprintf(w, "%[1]s_bucket{model=%[2]q,le=\"+Inf\"} %[3]d\n%[1]s_sum{model=%[2]q} %[3]d\n%[1]s_count{model=%[2]q} %[3]d\n", name, model, n)
		}
		next++
	}))
	defer gw.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	p, err := telemetry.NewProvider(ctx, telemetry.Options{ServiceName: "synthetic", Protocol: "stdout", MetricInterval: time.Hour, PrometheusEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Shutdown(ctx) }()
	c := New(gw.URL+"/metrics", nil)
	pool := x509.NewCertPool()
	pool.AddCert(gw.Certificate())
	c.client.Transport.(*http.Transport).TLSClientConfig = &tls.Config{RootCAs: pool}
	for range scrapes {
		if err := c.Collect(ctx, p.Emitter()); err != nil {
			t.Fatal(err)
		}
	}
	got := series(gather(t, p)["tailscale_aperture_gateway_response_duration_seconds"])
	want := []string{"gen_ai_request_model=fixture-new,source=llm 4", "gen_ai_request_model=fixture-old,source=llm 1"}
	if !slices.Equal(got, want) {
		t.Fatalf("durations = %q, want %q", got, want)
	}

	// A series the gateway stopped exposing long ago must not hold memory.
	for key, b := range c.previous {
		if strings.Contains(key, "fixture-new") {
			b.at = b.at.Add(-2 * baselineTTL)
			c.previous[key] = b
		}
	}
	scrapes = append(scrapes, map[string]int{"fixture-old": 5})
	if err := c.Collect(ctx, p.Emitter()); err != nil {
		t.Fatal(err)
	}
	if len(c.previous) != 1 {
		t.Fatalf("kept %d baselines, want 1", len(c.previous))
	}
}

func TestGatewayMetricsModelCap(t *testing.T) {
	var body strings.Builder
	body.WriteString("# TYPE aperture_llm_responses_total counter\n")
	for i := range 100 {
		fmt.Fprintf(&body, "aperture_llm_responses_total{model=\"fixture-%d\",status=\"2xx\"} 1\n", i)
	}
	gw := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, body.String())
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
	models, total := map[string]bool{}, 0.0
	for _, point := range rec.MetricPoints("tailscale.aperture.gateway.responses.lifetime") {
		models[point.Attrs["gen_ai.request.model"]] = true
		total += point.Value
	}
	if len(models) != 65 || !models["other"] || total != 100 {
		t.Fatalf("models=%d total=%g, want 64 admitted plus other and a total of 100", len(models), total)
	}
	telemetrytest.AssertCatalogAttrs(t, rec, Catalog(), nil)
}

func TestModelRestriction(t *testing.T) {
	for _, tc := range []struct {
		name   string
		models []string
		want   string
	}{
		{"unset admits any valid name", nil, "private-alias"},
		{"listed name passes", []string{"private-alias"}, "private-alias"},
		{"unlisted name is hidden", []string{"public-model"}, "other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := New("", tc.models).bound(modelAttr, "private-alias"); got != tc.want {
				t.Errorf("model = %q, want %q", got, tc.want)
			}
		})
	}
}
