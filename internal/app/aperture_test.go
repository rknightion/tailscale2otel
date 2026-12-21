package app

import (
	"maps"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/aperture"
	"github.com/rknightion/tailscale2otel/v5/internal/config"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

func TestApertureCompletion(t *testing.T) {
	cfg := config.Default()
	cfg.Admin.Enabled = true
	cfg.Admin.LandingPage = false
	cfg.Admin.Auth.Token = "synthetic-admin"
	rec := telemetrytest.New()
	a := &App{cfg: cfg, procEmitter: rec.Emitter()}
	handler := a.buildAdminServer().Handler
	const auth = "Bearer synthetic-hook"
	const body = `{
 "metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"private-id",
 "login_name":"private-login","url":"private-url","provider":"private-provider","model":"private-model"},
 "estimated_cost":{"dollars":0.0342,"cost_basis":"private-basis",
 "usage":{"input_tokens":123,"output_tokens":45,"cached_tokens":7,"reasoning_tokens":0,"future_tokens":77}},
 "request_body":"private-prompt","response_body":"private-response","tool_calls":["private-tool"],
 "future":{"value":"private-extension"}}`
	send := func(method, header, data string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/aperture-events", strings.NewReader(data))
		if header != "" {
			r.Header.Set("Authorization", header)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want || strings.Contains(w.Body.String(), "private-") {
			t.Fatalf("response %d %q, want %d without payload", w.Code, w.Body.String(), want)
		}
	}
	send("POST", auth, body, 404)
	cfg.Aperture.Enabled = true
	cfg.Aperture.Token = "synthetic-hook"
	handler = a.buildAdminServer().Handler
	send("GET", auth, "", 405)
	send("POST", "", body, 401)
	send("POST", "Bearer synthetic-admin", body, 401)
	send("POST", auth, strings.Repeat(" ", 65536)+body, 413)
	for _, bad := range []string{
		"{", body + "{}", `{"metadata":{}}`,
		strings.Replace(body, "post_complete", "pre_request", 1),
		strings.Replace(body, "entire_request", "tool_call_entire_request", 1),
		strings.Replace(body, "private-id", "", 1),
		strings.Replace(body, "estimated_cost", "unreported", 1),
		strings.Replace(body, "0.0342", "-1", 1),
		strings.Replace(body, "123", "-1", 1),
		strings.Replace(body, "123", "1.5", 1),
	} {
		send("POST", auth, bad, 400)
	}
	if len(rec.LogRecords()) != 0 || len(rec.MetricNames()) != 0 {
		t.Fatal("rejected deliveries emitted telemetry")
	}
	send("POST", auth, body, 204)
	send("POST", auth, strings.Replace(body, "123", "456", 1), 204)
	send("POST", auth, `{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"second"},"estimated_cost":{"usage":{"output_tokens":null}}}`, 204)
	logs := rec.LogRecords()
	want := map[string]string{"estimated_dollars": "0.0342", "input_tokens": "123", "output_tokens": "45", "cached_tokens": "7", "reasoning_tokens": "0"}
	if len(logs) != 2 || !maps.Equal(logs[0].Attrs, want) || len(logs[1].Attrs) != 0 {
		t.Fatalf("completion fields or replay mismatch: %+v", logs)
	}
	for _, l := range logs {
		if l.EventName != "tailscale.aperture.completed" || l.Body != "Aperture request completed" {
			t.Fatalf("unexpected event: %+v", l)
		}
	}
	for name, value := range map[string]float64{"tailscale.aperture.requests": 2, "tailscale.aperture.estimated_cost": 0.0342} {
		points := rec.MetricPoints(name)
		if len(points) != 1 || points[0].Value != value || len(points[0].Attrs) != 0 {
			t.Errorf("%s: %+v, want %v with no labels", name, points, value)
		}
	}
	got := map[string]float64{}
	for _, p := range rec.MetricPoints("tailscale.aperture.tokens") {
		got[p.Attrs["token_type"]] = p.Value
	}
	if !maps.Equal(got, map[string]float64{"input": 123, "output": 45, "cached": 7, "reasoning": 0}) || len(rec.MetricNames()) != 3 {
		t.Fatalf("unexpected counters: %v %v", got, rec.MetricNames())
	}
	telemetrytest.AssertCatalogAttrs(t, rec, aperture.Catalog(), aperture.LogCatalog())
}
