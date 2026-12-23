package app

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statusdata"
	"github.com/rknightion/tailscale2otel/v6/internal/config"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestPeerStatusDeniedHealth(t *testing.T) {
	const private = "synthetic-private-detail"
	socket := filepath.Join(t.TempDir(), "local.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	daemon := &http.Server{ReadHeaderTimeout: time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/localapi/v0/status" {
			t.Error("unexpected LocalAPI request")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		http.Error(w, private, http.StatusForbidden)
	})}
	daemonDone := make(chan error, 1)
	go func() { daemonDone <- daemon.Serve(listener) }()
	t.Cleanup(func() {
		if err := daemon.Close(); err != nil {
			t.Error(err)
		}
		if err := <-daemonDone; !errors.Is(err, http.ErrServerClosed) {
			t.Errorf("LocalAPI fixture stopped: %v", err)
		}
	})

	cfg := config.Default()
	cfg.Collectors = config.Collectors{PeerStatus: config.PeerStatusConfig{Enabled: true, Socket: socket}}
	cfg.VersionChecks = config.VersionChecksConfig{}
	cfg.SelfObservability.Enabled = false
	cfg.Scheduler.InitialStaggerWindow = 0
	cfg.Admin.Enabled = false
	cfg.Admin.LandingPage = true
	cfg.Admin.Listen = adminLoopbackHost
	rec := telemetrytest.New()
	a := baseTestApp(t, cfg, "http://127.0.0.1:0", rec)
	admin := a.buildAdminServer()

	if ready := do(admin, loopbackReq(http.MethodGet, "/readyz")); ready.Code != http.StatusServiceUnavailable || !strings.Contains(ready.Body.String(), "peerstatus") {
		t.Errorf("/readyz before the first peerstatus tick = %d %q, want 503 naming peerstatus", ready.Code, ready.Body.String())
	}

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("app stopped: %v", err)
		}
	})

	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	// The last-probe sample follows the full set of availability states.
	for len(rec.MetricPoints(apistate.MetricLastProbe)) == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("peerstatus did not emit a LocalAPI probe")
		case <-ticker.C:
		}
	}
	var activeStates []string
	for _, point := range rec.MetricPoints(apistate.MetricAvailability) {
		if point.Attrs[semconv.AttrCollector] == "peerstatus" &&
			point.Attrs[semconv.AttrAPIOperation] == "local_status" && point.Value == 1 {
			activeStates = append(activeStates, point.Attrs[semconv.AttrAPIState])
		}
	}
	if len(activeStates) != 1 || activeStates[0] != "scope_denied" {
		t.Errorf("LocalAPI HTTP 403 availability = %v, want [scope_denied]", activeStates)
	}

	for {
		resp := do(admin, loopbackReq(http.MethodGet, "/api/status.json"))
		if resp.Code != http.StatusOK {
			t.Fatalf("/api/status.json = %d, want 200", resp.Code)
		}
		if strings.Contains(resp.Body.String(), private) {
			t.Fatal("LocalAPI response body leaked into admin status")
		}
		var got statusdata.Status
		if err := json.Unmarshal(resp.Body.Bytes(), &got); err != nil {
			t.Fatalf("decode status JSON: %v", err)
		}
		if len(got.Collectors) != 1 || got.Collectors[0].Name != "peerstatus" {
			t.Fatalf("/api/status.json does not report peerstatus as the sole collector")
		}
		run := got.Collectors[0]
		if run.HasRun {
			if run.LastSuccess || run.Failures != 1 || !strings.Contains(run.LastError, "403") {
				t.Errorf("peerstatus result = success %t, failures %d, error %q, want one HTTP 403 failure", run.LastSuccess, run.Failures, run.LastError)
			}
			if got.Health != "degraded" || got.Fleet.Active != 1 || got.Fleet.Failing != 1 {
				t.Errorf("health = %q, fleet active = %d, failing = %d, want degraded, 1, 1", got.Health, got.Fleet.Active, got.Fleet.Failing)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("/api/status.json did not report the completed peerstatus tick")
		case <-ticker.C:
		}
	}

	if ready := do(admin, loopbackReq(http.MethodGet, "/readyz")); ready.Code != http.StatusOK {
		t.Errorf("/readyz after a completed peerstatus tick = %d %q, want 200", ready.Code, ready.Body.String())
	}
}
