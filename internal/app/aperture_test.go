package app

import (
	"context"
	"errors"
	"io"
	"maps"
	"math"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/rknightion/tailscale2otel/v6/internal/aperture"
	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/config"
	"github.com/rknightion/tailscale2otel/v6/internal/coordination"
	"github.com/rknightion/tailscale2otel/v6/internal/provider"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestApertureCompletion(t *testing.T) {
	cfg := config.Default()
	// Business accounting remains available without receiver diagnostics.
	cfg.SelfObservability.Enabled = false
	cfg.Admin.Enabled = true
	cfg.Admin.LandingPage = false
	cfg.Admin.Auth.Token = "synthetic-admin"
	rec := telemetrytest.New()
	a := &App{cfg: cfg, procEmitter: rec.Emitter(), apertureDone: t.Context().Done()}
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
	const nested = `{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"nested",
 "estimated_cost":{"dollars":0.125,"usage":{"input_tokens":3,"output_tokens":4,"cached_tokens":1,"reasoning_tokens":2}}}}`
	for _, bad := range []string{
		strings.Replace(nested, `{"metadata"`, `{"estimated_cost":{"dollars":9},"metadata"`, 1),
		strings.Replace(nested, `0.125`, `-1`, 1),
		"{", body + "{}", `{"metadata":{}}`,
		strings.Replace(body, "post_complete", "pre_request", 1),
		strings.Replace(body, "entire_request", "tool_call_entire_request", 1),
		strings.Replace(body, "private-id", "", 1),
		strings.Replace(body, "0.0342", "-1", 1),
		strings.Replace(body, "123", "-1", 1),
	} {
		send("POST", auth, bad, 400)
	}
	if len(rec.LogRecords()) != 0 || len(rec.MetricNames()) != 0 {
		t.Fatal("rejected deliveries emitted telemetry")
	}
	before := time.Now()
	send("POST", auth, body, 204)
	send("POST", auth, strings.Replace(body, "123", "456", 1), 204)
	send("POST", auth, `{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"second"},"estimated_cost":{"usage":{"output_tokens":null}}}`, 204)
	assertCounters := func(count, cost float64, wantTokens map[string]float64) {
		t.Helper()
		for name, value := range map[string]float64{"tailscale.aperture.requests": count, "tailscale.aperture.estimated_cost": cost} {
			var sum float64
			for _, p := range rec.MetricPoints(name) {
				sum += p.Value
				if _, found := p.Attrs["user.name"]; found {
					t.Errorf("%s carries the caller without opt-in: %v", name, p.Attrs)
				}
			}
			if math.Abs(sum-value) > 1e-9 {
				t.Errorf("%s sums to %v, want %v", name, sum, value)
			}
		}
		got := map[string]float64{}
		for _, p := range rec.MetricPoints("tailscale.aperture.tokens") {
			got[p.Attrs["token_type"]] += p.Value
		}
		if !maps.Equal(got, wantTokens) || len(rec.MetricNames()) != 4 {
			t.Fatalf("unexpected counters: %v %v", got, rec.MetricNames())
		}
	}
	assertCounters(2, 0.0342, map[string]float64{"input": 123, "output": 45, "cached": 7, "reasoning": 0})
	send("POST", auth, nested, 204)
	send("POST", auth, strings.Replace(body, "private-id", "nested", 1), 204)
	logs := rec.LogRecords()
	want := map[string]string{
		"estimated_dollars": "0.0342", "input_tokens": "123", "output_tokens": "45", "cached_tokens": "7", "reasoning_tokens": "0",
		"gen_ai.provider.name": "private-provider", "gen_ai.request.model": "private-model", "user.name": "private-login",
		"url.path": "private-url", "tailscale.aperture.request.id": "private-id", "tailscale.aperture.cost_basis": "private-basis",
	}
	wantSecond := map[string]string{"tailscale.aperture.request.id": "second"}
	wantNested := map[string]string{"tailscale.aperture.request.id": "nested", "estimated_dollars": "0.125", "input_tokens": "3", "output_tokens": "4", "cached_tokens": "1", "reasoning_tokens": "2"}
	if len(logs) != 3 || !maps.Equal(logs[0].Attrs, want) || !maps.Equal(logs[1].Attrs, wantSecond) || !maps.Equal(logs[2].Attrs, wantNested) {
		t.Fatalf("completion fields or replay mismatch: %+v", logs)
	}
	for _, l := range logs {
		if l.Timestamp.Before(before) || l.Timestamp.After(time.Now()) {
			t.Fatalf("completion timestamp %v outside webhook receipt window", l.Timestamp)
		}
		if l.EventName != "tailscale.aperture.completed" || l.Body != "Aperture request completed" {
			t.Fatalf("unexpected event: %+v", l)
		}
	}
	assertCounters(3, 0.1592, map[string]float64{"input": 126, "output": 49, "cached": 8, "reasoning": 2})
	telemetrytest.AssertCatalogAttrs(t, rec, aperture.Catalog(), aperture.LogCatalog())
}

const apertureDelivery = `{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":"synthetic"},"estimated_cost":{"dollars":1}}`

func TestApertureIngestion(t *testing.T) {
	cfg := config.Default()
	cfg.Admin.Enabled = true
	cfg.Admin.LandingPage = false
	cfg.Aperture.Enabled = true
	cfg.Aperture.Token = "synthetic-hook"
	rec := telemetrytest.New()
	a := &App{cfg: cfg, procEmitter: rec.Emitter(), apertureDone: t.Context().Done()}
	handler := a.buildAdminServer().Handler
	send := func(method, auth, body string, want int) {
		t.Helper()
		r := httptest.NewRequest(method, "/aperture-events", strings.NewReader(body))
		r.Header.Set("Authorization", auth)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("HTTP %d, want %d", w.Code, want)
		}
	}
	check := func(name string, want float64, attrs map[string]string) {
		t.Helper()
		pts := rec.MetricPoints(name)
		if len(pts) != 1 || pts[0].Value != want || !maps.Equal(pts[0].Attrs, attrs) {
			t.Errorf("%s = %+v, want %v with labels %v", name, pts, want, attrs)
		}
	}
	const auth = "Bearer synthetic-hook"
	check("tailscale.aperture.inflight", 0, nil)
	send("GET", auth, "", 405)
	send("POST", "Bearer private-token", apertureDelivery, 401)
	send("POST", auth, strings.Repeat(" ", 65537), 413)
	send("POST", auth, "private-malformed", 400)
	want := map[string]float64{"method": 1, "unauthorized": 1, "too_large": 1, "invalid_json": 1}
	got := map[string]float64{}
	for _, p := range rec.MetricPoints("tailscale.aperture.rejected") {
		if len(p.Attrs) != 1 {
			t.Fatalf("unexpected rejection labels %v", p.Attrs)
		}
		got[p.Attrs["reason"]] = p.Value
	}
	if !maps.Equal(got, want) || len(rec.LogRecords()) != 0 {
		t.Errorf("unexpected rejection diagnostics %v", got)
	}
	for _, name := range []string{"tailscale2otel.ingest.records", "tailscale2otel.ingest.size", "tailscale.aperture.last_received_timestamp", "tailscale.aperture.requests"} {
		if len(rec.MetricPoints(name)) != 0 {
			t.Errorf("rejection emitted %s", name)
		}
	}
	send("POST", auth, apertureDelivery, 204)
	send("POST", auth, apertureDelivery+" ", 204)
	check("tailscale2otel.ingest.records", 1, map[string]string{"source": "aperture", "signal": "completion"})
	check("tailscale2otel.ingest.size", float64(len(apertureDelivery)), map[string]string{"source": "aperture"})
	check("tailscale.aperture.duplicates", 1, nil)
	check("tailscale.aperture.inflight", 0, nil)
	if pts := rec.MetricPoints("tailscale.aperture.request.duration"); len(pts) != 1 || pts[0].Count != 6 || len(pts[0].Attrs) != 0 {
		t.Errorf("request durations = %+v, want six observations", pts)
	}
	logs := rec.LogRecords()
	if len(logs) != 1 {
		t.Fatalf("want one unique completion, got %d", len(logs))
	}
	check("tailscale.aperture.last_received_timestamp", float64(logs[0].Timestamp.Unix()), nil)
	if len(rec.MetricPoints("tailscale2otel.ingest.event.age")) != 0 {
		t.Fatal("receipt time is not an upstream event time")
	}
	telemetrytest.AssertCatalogAttrs(t, rec, aperture.Catalog(), aperture.LogCatalog())
}

func TestApertureStandby(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := config.Default()
		cfg.SelfObservability.Enabled = enabled
		cfg.Admin.Enabled = true
		cfg.Admin.LandingPage = false
		cfg.Coordination.Mode = "kubernetes"
		cfg.Aperture.Enabled = true
		cfg.Aperture.Token = "synthetic-hook"
		rec := telemetrytest.New()
		a := &App{cfg: cfg, procEmitter: rec.Emitter()}
		handler := a.buildAdminServer().Handler
		r := httptest.NewRequest("POST", "/aperture-events", strings.NewReader(apertureDelivery))
		r.Header.Set("Authorization", "Bearer synthetic-hook")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != 503 || len(rec.LogRecords()) != 0 {
			t.Fatalf("standby returned %d and emitted %d logs, want 503 and no logs", w.Code, len(rec.LogRecords()))
		}
		if !enabled {
			if names := rec.MetricNames(); len(names) != 0 {
				t.Fatalf("diagnostics disabled, unexpected metrics %v", names)
			}
			continue
		}
		pts := rec.MetricPoints("tailscale.aperture.rejected")
		if len(pts) != 1 || pts[0].Value != 1 || !maps.Equal(pts[0].Attrs, map[string]string{"reason": "inactive"}) {
			t.Errorf("standby rejection = %v, want one inactive rejection", pts)
		}
		for _, name := range rec.MetricNames() {
			switch name {
			case "tailscale.aperture.inflight", "tailscale.aperture.rejected", "tailscale.aperture.request.duration":
			default:
				t.Errorf("unexpected accounting on standby: %s", name)
			}
		}
	}
}

func TestAperturePromotion(t *testing.T) {
	testApertureLifetime(t, "kubernetes")
}

func TestApertureSingletonShutdown(t *testing.T) {
	testApertureLifetime(t, "none")
}

func testApertureLifetime(t *testing.T, mode string) {
	synctest.Test(t, func(t *testing.T) {
		cfg := config.Default()
		cfg.Admin.Enabled = true
		cfg.Admin.LandingPage = false
		cfg.Coordination.Mode = mode
		cfg.Aperture.Enabled = true
		cfg.Aperture.Token = "synthetic-hook"
		cfg.SelfObservability.Enabled = false
		cfg.VersionChecks.Self.Enabled = false
		cfg.VersionChecks.Devices.Enabled = false
		rec := telemetrytest.New()
		store := &promotionStore{CheckpointStore: collector.NewMemoryStore()}
		a := newApp(cfg, "test", discardLogger(), rec.Emitter(), tracenoop.NewTracerProvider().Tracer("test"),
			func(context.Context) error { return nil }, provider.Tailscale(newTestClient(t, "http://127.0.0.1:0")), store, NewAPIStats())
		a.runtimes[0].registry = collector.NewRegistry()
		a.procRegistry = nil
		const auth = "Bearer synthetic-hook"
		post := func(header string, body io.Reader) int {
			r := httptest.NewRequest("POST", "/aperture-events", body)
			r.Header.Set("Authorization", header)
			w := httptest.NewRecorder()
			a.adminSrv.Handler.ServeHTTP(w, r)
			return w.Code
		}
		check := func(header string, want int) {
			t.Helper()
			if got := post(header, strings.NewReader(apertureDelivery)); got != want {
				t.Errorf("POST returned %d, want %d", got, want)
			}
		}
		check("Bearer wrong", 401)
		start := func(ctx context.Context) error { return a.runActive(ctx, false) }
		if mode == "kubernetes" {
			a.observeCoordination(coordination.Status{State: coordination.StateLeader})
			check(auth, 503)
			failed := errors.New("reload failed")
			store.reload = func(context.Context) error {
				check(auth, 503)
				return failed
			}
			if err := a.runPromoted(t.Context()); !errors.Is(err, failed) {
				t.Fatal(err)
			}
			check(auth, 503)
			if len(rec.MetricPoints("tailscale.aperture.requests")) != 0 {
				t.Fatal("accounted before promotion")
			}

			store.reload = func(context.Context) error { return nil }
			start = a.runPromoted
		}
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		done := make(chan error, 1)
		go func() { done <- start(ctx) }()
		synctest.Wait()
		check(auth, 204)
		check(auth, 204)
		assertOne := func() {
			t.Helper()
			points := rec.MetricPoints("tailscale.aperture.requests")
			if len(points) != 1 || points[0].Value != 1 {
				t.Errorf("expected one accepted request, got %v", points)
			}
		}
		assertOne()

		reader, writer := io.Pipe()
		defer writer.Close()
		response := make(chan int, 1)
		go func() {
			defer reader.Close()
			response <- post(auth, reader)
		}()
		if _, err := io.WriteString(writer, strings.Replace(apertureDelivery, "synthetic", "late", 1)); err != nil {
			t.Fatal(err)
		}
		// Hold EOF through shutdown. A slow upload must not delay the flush.
		cancel()
		check(auth, 503)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if got := <-response; got != 503 {
			t.Errorf("stopped during body read: got %d, want 503", got)
		}
		check(auth, 503)
		assertOne()
	})
}
