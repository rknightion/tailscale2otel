package logstream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/apistate"
	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

type fakeAPI struct {
	fn       func(logType string) (*tsapi.LogStreamStatus, error)
	configFn func(logType string) (*tsapi.LogStreamConfiguration, error)
}

func (f *fakeAPI) LogStreamStatus(_ context.Context, logType string) (*tsapi.LogStreamStatus, error) {
	return f.fn(logType)
}

func (f *fakeAPI) LogStreamConfiguration(_ context.Context, logType string) (*tsapi.LogStreamConfiguration, error) {
	if f.configFn != nil {
		return f.configFn(logType)
	}
	return nil, &tsapi.StatusError{Code: http.StatusNotFound}
}

var _ collector.SnapshotCollector = (*Collector)(nil)

// sampleStatus is a configured-stream status; extra mutates it for a test.
func sampleStatus(extra func(*tsapi.LogStreamStatus)) *tsapi.LogStreamStatus {
	st := &tsapi.LogStreamStatus{
		LastActivity:       time.Date(2026, 6, 5, 10, 0, 0, 0, time.UTC),
		MaxBodySize:        1000,
		MaxNumEntries:      100,
		NumBytesSent:       1000,
		NumEntriesSent:     50,
		NumTotalRequests:   10,
		NumFailedRequests:  1,
		NumSpoofedEntries:  0,
		NumMaxBodyRequests: 2,
	}
	if extra != nil {
		extra(st)
	}
	return st
}

func byType(pts []telemetrytest.MetricPoint) map[string]float64 {
	out := map[string]float64{}
	for _, p := range pts {
		out[p.Attrs["tailscale.logstream.type"]] = p.Value
	}
	return out
}

// networkOnly returns a configured status for "network" and a 404 for the other
// log type (so tests can focus on one configured stream).
func networkOnly(extra func(*tsapi.LogStreamStatus)) *fakeAPI {
	return &fakeAPI{fn: func(lt string) (*tsapi.LogStreamStatus, error) {
		if lt == "network" {
			return sampleStatus(extra), nil
		}
		return nil, &tsapi.StatusError{Code: 404}
	}}
}

func TestNameAndDefaultInterval(t *testing.T) {
	c := New(&fakeAPI{}, 0)
	if c.Name() != "logstream" {
		t.Fatalf("Name() = %q, want logstream", c.Name())
	}
	if got := c.DefaultInterval(); got != 600*time.Second {
		t.Fatalf("DefaultInterval() = %v, want 600s", got)
	}
}

func TestIndependentProbeIntervals(t *testing.T) {
	var at = time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC)
	calls := map[string]int{}
	api := &fakeAPI{fn: func(logType string) (*tsapi.LogStreamStatus, error) {
		calls[logType]++
		return sampleStatus(nil), nil
	}}
	c := New(api, 10*time.Second,
		WithProbeIntervals(30*time.Second, 10*time.Second))
	c.now = func() time.Time { return at }
	if got := c.PollInterval(); got != 10*time.Second {
		t.Fatalf("PollInterval() = %v, want 10s", got)
	}

	if err := c.Collect(context.Background(), telemetrytest.New().Emitter()); err != nil {
		t.Fatalf("initial Collect: %v", err)
	}
	if calls["configuration"] != 1 || calls["network"] != 1 {
		t.Fatalf("initial calls = %v, want one probe of each type", calls)
	}

	at = at.Add(10 * time.Second)
	if err := c.Collect(context.Background(), telemetrytest.New().Emitter()); err != nil {
		t.Fatalf("10s Collect: %v", err)
	}
	if calls["configuration"] != 1 || calls["network"] != 2 {
		t.Fatalf("10s calls = %v, want configuration unchanged and network +1", calls)
	}

	at = at.Add(20 * time.Second)
	if err := c.Collect(context.Background(), telemetrytest.New().Emitter()); err != nil {
		t.Fatalf("30s Collect: %v", err)
	}
	if calls["configuration"] != 2 || calls["network"] != 3 {
		t.Fatalf("30s calls = %v, want both probes due", calls)
	}
}

func TestProbeIntervalsZeroInheritSharedInterval(t *testing.T) {
	c := New(&fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
		return &tsapi.LogStreamStatus{}, nil
	}}, 15*time.Second, WithProbeIntervals(0, 0))
	if got := c.PollInterval(); got != 15*time.Second {
		t.Fatalf("PollInterval() = %v, want shared 15s", got)
	}
}

func TestGatingOn404(t *testing.T) {
	api := &fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
		return nil, &tsapi.StatusError{Code: 404}
	}}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect returned error for 404 (should be idle): %v", err)
	}
	cfg := byType(rec.MetricPoints("tailscale.logstream.configured"))
	if cfg["network"] != 0 || cfg["configuration"] != 0 {
		t.Fatalf("configured = %v, want both 0", cfg)
	}
	if got := rec.MetricPoints("tailscale.logstream.bytes_sent"); len(got) != 0 {
		t.Fatalf("health emitted when unconfigured: %d points", len(got))
	}
}

func TestScrapeErrorOn5xx(t *testing.T) {
	api := &fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
		return nil, &tsapi.StatusError{Code: 503}
	}}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err == nil {
		t.Fatal("Collect should return an error on 5xx")
	}
}

func TestEmpty200IsNotConfigured(t *testing.T) {
	api := &fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
		return &tsapi.LogStreamStatus{}, nil // 200 but all-zero
	}}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	cfg := byType(rec.MetricPoints("tailscale.logstream.configured"))
	if cfg["network"] != 0 || cfg["configuration"] != 0 {
		t.Fatalf("empty-200 configured = %v, want both 0", cfg)
	}
	if got := rec.MetricPoints("tailscale.logstream.bytes_sent"); len(got) != 0 {
		t.Fatalf("health emitted for empty 200: %d points", len(got))
	}
}

func TestConfigurationConfiguredEmitsOnlyBoundedDestinationLabels(t *testing.T) {
	api := &fakeAPI{
		fn: func(string) (*tsapi.LogStreamStatus, error) {
			return nil, &tsapi.StatusError{Code: http.StatusNotFound}
		},
		configFn: func(logType string) (*tsapi.LogStreamConfiguration, error) {
			return &tsapi.LogStreamConfiguration{LogType: logType, DestinationType: "elastic"}, nil
		},
	}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	points := rec.MetricPoints(metricDestinationConfigured)
	if len(points) != len(logTypes) {
		t.Fatalf("destination configured points = %d, want %d", len(points), len(logTypes))
	}
	seen := map[string]bool{}
	for _, p := range points {
		if p.Value != 1 {
			t.Errorf("destination configured value = %v, want 1", p.Value)
		}
		if p.Unit != "1" || p.Kind != "gauge" {
			t.Errorf("destination configured kind/unit = %s/%s, want gauge/1", p.Kind, p.Unit)
		}
		if len(p.Attrs) != 2 {
			t.Errorf("destination configured attrs = %v, want exactly log_type and destination_type", p.Attrs)
		}
		if got := p.Attrs[attrLogType]; got == "" {
			t.Errorf("destination configured missing %q: %v", attrLogType, p.Attrs)
		} else {
			seen[got] = true
		}
		if got := p.Attrs[attrDestinationType]; got != "elastic" {
			t.Errorf("destination type = %q, want elastic", got)
		}
		for key, value := range p.Attrs {
			if key != attrLogType && key != attrDestinationType {
				t.Errorf("destination configured emitted undeclared attr %q=%q", key, value)
			}
			if value == "https://sink.example.invalid/collect" || value == "sensitive-user" || value == "secret-token" {
				t.Errorf("destination configured emitted sensitive value %q", value)
			}
		}
	}
	for _, lt := range logTypes {
		if !seen[lt] {
			t.Errorf("destination configured missing log type %q", lt)
		}
	}
	for _, lr := range rec.LogRecords() {
		if lr.Body == "https://sink.example.invalid/collect" || lr.Body == "sensitive-user" || lr.Body == "secret-token" {
			t.Errorf("destination configuration leaked sensitive log body %q", lr.Body)
		}
	}

	states := availabilityStates(t, rec)
	for _, lt := range logTypes {
		if got := states[opConfigurationPrefix+"."+lt]; got != string(apistate.StateSupported) {
			t.Errorf("configuration availability[%s] = %q, want supported", lt, got)
		}
	}
}

func TestConfigurationDestinationVocabulary(t *testing.T) {
	for _, tc := range []struct{ name, destination, want string }{
		{"supported", "crowdstrike", "crowdstrike"},
		{"unconfirmed", "azure", "unknown"},
		{"arbitrary destination", "https://other.example.invalid/private", "unknown"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/v2/tailnet/example.com/logging/{logType}/stream", func(w http.ResponseWriter, r *http.Request) {
				if err := json.NewEncoder(w).Encode(map[string]string{
					"logType":         r.PathValue("logType"),
					"destinationType": tc.destination,
					"url":             "https://sink.example.invalid/collect",
					"token":           "fixture-token",
					"gcsCredentials":  "fixture-provider-credentials",
				}); err != nil {
					t.Errorf("write stream configuration: %v", err)
				}
			})
			srv := httptest.NewServer(mux)
			defer srv.Close()

			client, err := tsapi.NewClient(tsapi.Options{
				Tailnet: "example.com", BaseURL: srv.URL, APIKey: "testkey",
				MaxAttempts: 1, Timeout: time.Second,
			})
			if err != nil {
				t.Fatal(err)
			}
			rec := telemetrytest.New()
			if err := New(client, 0).Collect(context.Background(), rec.Emitter()); err != nil {
				t.Fatalf("Collect: %v", err)
			}
			points := rec.MetricPoints("tailscale.logstream.destination.configured")
			if len(points) != 2 {
				t.Fatalf("destination points = %d, want one per log type", len(points))
			}
			got := make(map[string]string)
			for _, p := range points {
				if len(p.Attrs) != 2 || p.Value != 1 {
					t.Errorf("destination point = %+v, want a configured gauge with two bounded labels", p)
				}
				got[p.Attrs["tailscale.logstream.log_type"]] = p.Attrs["tailscale.logstream.destination_type"]
			}
			want := map[string]string{"configuration": tc.want, "network": tc.want}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("destination labels = %v, want %v", got, want)
			}
			if logs := rec.LogRecords(); len(logs) != 0 {
				t.Errorf("configuration lookup emitted logs: %+v", logs)
			}
		})
	}
}

func TestConfiguration404IsUnknownAndMakesNoDisabledAssertion(t *testing.T) {
	api := &fakeAPI{
		fn: func(string) (*tsapi.LogStreamStatus, error) {
			return nil, &tsapi.StatusError{Code: http.StatusNotFound}
		},
		configFn: func(string) (*tsapi.LogStreamConfiguration, error) {
			return nil, &tsapi.StatusError{Code: http.StatusNotFound}
		},
	}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect returned error for an ambiguous configuration 404: %v", err)
	}
	states := availabilityStates(t, rec)
	for _, lt := range logTypes {
		op := opConfigurationPrefix + "." + lt
		if got := states[op]; got != string(apistate.StateUnknown) {
			t.Errorf("configuration availability[%s] = %q, want unknown", lt, got)
		}
		if got := rec.MetricPoints(metricDestinationConfigured); len(got) != 0 {
			t.Errorf("destination configured emitted on ambiguous 404: %+v", got)
		}
	}
}

func TestConfiguration403IsScopeDeniedAndMakesNoConfiguredAssertion(t *testing.T) {
	api := &fakeAPI{
		fn: func(string) (*tsapi.LogStreamStatus, error) {
			return nil, &tsapi.StatusError{Code: http.StatusNotFound}
		},
		configFn: func(string) (*tsapi.LogStreamConfiguration, error) {
			return nil, &tsapi.StatusError{Code: http.StatusForbidden}
		},
	}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err == nil {
		t.Fatal("Collect returned nil for a configuration 403")
	}
	states := availabilityStates(t, rec)
	for _, lt := range logTypes {
		op := opConfigurationPrefix + "." + lt
		if got := states[op]; got != string(apistate.StateScopeDenied) {
			t.Errorf("configuration availability[%s] = %q, want scope_denied", lt, got)
		}
	}
	if got := rec.MetricPoints(metricDestinationConfigured); len(got) != 0 {
		t.Fatalf("destination configured emitted on scope denial: %+v", got)
	}
}

func TestConfiguredGaugesAndCounterSeed(t *testing.T) {
	rec := telemetrytest.New()
	if err := New(networkOnly(nil), 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	cfg := byType(rec.MetricPoints("tailscale.logstream.configured"))
	if cfg["network"] != 1 || cfg["configuration"] != 0 {
		t.Fatalf("configured = %v, want network 1 / configuration 0", cfg)
	}
	la := rec.MetricPoints("tailscale.logstream.last_activity")
	if len(la) != 1 || la[0].Unit != "s" {
		t.Fatalf("last_activity = %+v, want one point unit s", la)
	}
	if want := float64(time.Date(2026, 6, 5, 10, 0, 0, 0, time.UTC).Unix()); la[0].Value != want {
		t.Errorf("last_activity = %v, want %v", la[0].Value, want)
	}
	if er := byType(rec.MetricPoints("tailscale.logstream.error")); er["network"] != 0 {
		t.Errorf("error gauge = %v, want 0 (no lastError)", er["network"])
	}
	// Counters seed on the first scrape — no cumulative emitted yet.
	if got := rec.MetricPoints("tailscale.logstream.bytes_sent"); len(got) != 0 {
		t.Fatalf("counters should seed (no emit) on first scrape, got %d points", len(got))
	}
}

func TestCounterDeltaAcrossScrapes(t *testing.T) {
	bytes := int64(1000)
	api := networkOnly(func(st *tsapi.LogStreamStatus) { st.NumBytesSent = bytes })
	c := New(api, 0)
	rec := telemetrytest.New()

	if err := c.Collect(context.Background(), rec.Emitter()); err != nil { // seed at 1000
		t.Fatalf("seed Collect: %v", err)
	}
	bytes = 1500
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil { // delta 500
		t.Fatalf("delta Collect: %v", err)
	}

	bs := rec.MetricPoints("tailscale.logstream.bytes_sent")
	if len(bs) != 1 {
		t.Fatalf("bytes_sent points = %d, want 1", len(bs))
	}
	if bs[0].Kind != "sum" || !bs[0].Monotonic {
		t.Errorf("bytes_sent kind=%q monotonic=%v, want sum/true", bs[0].Kind, bs[0].Monotonic)
	}
	if bs[0].Unit != "By" {
		t.Errorf("bytes_sent unit = %q, want By", bs[0].Unit)
	}
	if bs[0].Value != 500 {
		t.Errorf("bytes_sent delta = %v, want 500", bs[0].Value)
	}
}

func TestCounterReset(t *testing.T) {
	bytes := int64(1000)
	api := networkOnly(func(st *tsapi.LogStreamStatus) { st.NumBytesSent = bytes })
	c := New(api, 0)
	rec := telemetrytest.New()

	_ = c.Collect(context.Background(), rec.Emitter()) // seed at 1000
	bytes = 300                                        // cumulative dropped → stream recreated
	_ = c.Collect(context.Background(), rec.Emitter())

	bs := rec.MetricPoints("tailscale.logstream.bytes_sent")
	if len(bs) != 1 || bs[0].Value != 300 {
		t.Fatalf("bytes_sent after reset = %+v, want one point value 300 (current)", bs)
	}
}

// availabilityStates returns, per operation, the single state whose gauge is 1.
// The metric is zero-seeded across the whole state set, so exactly one point per
// operation must be 1 and every other point 0.
func availabilityStates(t *testing.T, rec *telemetrytest.Recorder) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range rec.MetricPoints(apistate.MetricAvailability) {
		op := p.Attrs["tailscale.api.operation"]
		st := p.Attrs["tailscale.api.state"]
		switch p.Value {
		case 1:
			if prev, dup := out[op]; dup {
				t.Fatalf("operation %q has two states at 1: %q and %q", op, prev, st)
			}
			out[op] = st
		case 0:
		default:
			t.Fatalf("availability gauge for %q/%q = %v, want 0 or 1", op, st, p.Value)
		}
	}
	return out
}

// Test401And403AreDistinctAndNotUnconfigured is the core #420 regression. The
// collector used to fold ANY 4xx into "no stream configured", so a revoked
// credential (401) and a missing scope (403) both read as a healthy, deliberate
// zero — exactly the failure mode the issue exists to kill.
func Test401And403AreDistinctAndNotUnconfigured(t *testing.T) {
	tests := []struct {
		code      int
		wantState string
	}{
		{401, "credential_rejected"},
		{403, "scope_denied"},
	}
	seen := map[string]bool{}
	for _, tc := range tests {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			api := &fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
				return nil, &tsapi.StatusError{Code: tc.code}
			}}
			rec := telemetrytest.New()
			err := New(api, 0).Collect(context.Background(), rec.Emitter())
			if err == nil {
				t.Fatalf("Collect returned nil for a %d; a rejected credential must not read as success", tc.code)
			}
			// It must NOT claim the stream is unconfigured: we were denied, we
			// did not learn that no sink exists.
			if cfg := rec.MetricPoints("tailscale.logstream.configured"); len(cfg) != 0 {
				t.Errorf("configured emitted %d points on a %d; we never learned whether a stream exists", len(cfg), tc.code)
			}
			states := availabilityStates(t, rec)
			for _, lt := range logTypes {
				op := "getLogStreamingStatus." + lt
				if states[op] != tc.wantState {
					t.Errorf("availability[%s] = %q, want %q", op, states[op], tc.wantState)
				}
			}
			if !apistate.State(tc.wantState).Actionable() {
				t.Errorf("state %q must be Actionable — it is a real regression", tc.wantState)
			}
			seen[tc.wantState] = true
		})
	}
	if len(seen) != 2 {
		t.Fatalf("401 and 403 produced %d distinct states, want 2", len(seen))
	}
}

// Test404IsDisabledAndNotActionable pins the other half: an absent endpoint is
// benign and must never page anyone.
func Test404IsDisabledAndNotActionable(t *testing.T) {
	api := &fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
		return nil, &tsapi.StatusError{Code: 404}
	}}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect returned an error for a 404 (feature not configured): %v", err)
	}
	states := availabilityStates(t, rec)
	for _, lt := range logTypes {
		op := "getLogStreamingStatus." + lt
		if states[op] != string(apistate.StateDisabled) {
			t.Errorf("availability[%s] = %q, want disabled", op, states[op])
		}
	}
	if apistate.StateDisabled.Actionable() {
		t.Fatal("StateDisabled must not be Actionable — a feature being off is not a fault")
	}
	if cfg := byType(rec.MetricPoints("tailscale.logstream.configured")); cfg["network"] != 0 {
		t.Errorf("configured = %v, want 0 for a 404", cfg)
	}
}

// TestTransientFailureOn5xx keeps 5xx classified as retryable, distinct from
// both the credential states and disabled.
func TestTransientFailureOn5xx(t *testing.T) {
	api := &fakeAPI{fn: func(string) (*tsapi.LogStreamStatus, error) {
		return nil, &tsapi.StatusError{Code: 503}
	}}
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err == nil {
		t.Fatal("Collect should return an error on 5xx")
	}
	states := availabilityStates(t, rec)
	if got := states["getLogStreamingStatus.network"]; got != string(apistate.StateTransientFailure) {
		t.Errorf("availability = %q, want transient_failure", got)
	}
}

// TestSupportedStateAndTracker checks the happy path records supported, and that
// an injected tracker sees both operations (the admin status page reads it).
func TestSupportedStateAndTracker(t *testing.T) {
	tr := apistate.NewTracker()
	rec := telemetrytest.New()
	c := New(networkOnly(nil), 0, WithAPIState(tr))
	c.now = func() time.Time { return time.Date(2026, 7, 25, 9, 0, 0, 0, time.UTC) }
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	states := availabilityStates(t, rec)
	if states["getLogStreamingStatus.network"] != string(apistate.StateSupported) {
		t.Errorf("network availability = %q, want supported", states["getLogStreamingStatus.network"])
	}
	// The other log type 404s in networkOnly.
	if states["getLogStreamingStatus.configuration"] != string(apistate.StateDisabled) {
		t.Errorf("configuration availability = %q, want disabled", states["getLogStreamingStatus.configuration"])
	}

	snap := tr.Snapshot()
	if len(snap) != 4 {
		t.Fatalf("tracker snapshot = %d entries, want 4 (two status and two configuration operations)", len(snap))
	}
	for _, e := range snap {
		if e.Collector != "logstream" {
			t.Errorf("tracker entry collector = %q, want logstream", e.Collector)
		}
		if e.LastProbe.IsZero() {
			t.Errorf("tracker entry %q has a zero LastProbe", e.Operation)
		}
	}
	lp := rec.MetricPoints(apistate.MetricLastProbe)
	if len(lp) != 4 {
		t.Fatalf("last_probe points = %d, want 4 (two status and two configuration operations)", len(lp))
	}
	want := float64(time.Date(2026, 7, 25, 9, 0, 0, 0, time.UTC).Unix())
	for _, p := range lp {
		if p.Value != want {
			t.Errorf("last_probe = %v, want %v (injected clock)", p.Value, want)
		}
	}
}

// TestStateLogsEmitOnChangeOnly exercises the stream error through Collect and
// checks that suppressing repeated logs never suppresses the error gauge.
func TestStateLogsEmitOnChangeOnly(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	message := "synthetic error"
	fail := false
	api := networkOnly(func(st *tsapi.LogStreamStatus) { st.LastError = message })
	original := api.fn
	api.fn = func(lt string) (*tsapi.LogStreamStatus, error) {
		if lt == "network" && fail {
			return nil, errors.New("synthetic failure")
		}
		return original(lt)
	}
	c := New(api, 0)
	c.now = func() time.Time { return at }
	collect := func(wantLogs int, wantGauge float64, wantErr bool) {
		t.Helper()
		rec := telemetrytest.New()
		err := c.Collect(context.Background(), rec.Emitter())
		if (err != nil) != wantErr {
			t.Errorf("Collect error = %v, want error %v", err, wantErr)
		}
		logs := 0
		for _, lr := range rec.LogRecords() {
			if lr.EventName == "tailscale.logstream.error" {
				logs++
				if lr.Body != message || lr.Attrs["tailscale.logstream.type"] != "network" {
					t.Errorf("unexpected log: %+v", lr)
				}
			}
		}
		if logs != wantLogs {
			t.Errorf("logs = %d, want %d", logs, wantLogs)
		}
		gauges := byType(rec.MetricPoints("tailscale.logstream.error"))
		if got, ok := gauges["network"]; !ok || got != wantGauge {
			t.Errorf("error gauge = %v (present %v), want %v", got, ok, wantGauge)
		}
	}
	collect(1, 1, false)
	collect(0, 1, false)
	message = "different synthetic error"
	collect(1, 1, false)
	fail = true
	collect(0, 1, true)
	fail = false
	collect(0, 1, false)
	at = at.Add(24 * time.Hour)
	collect(1, 1, false)
	message = ""
	collect(0, 0, false)
	message = "different synthetic error"
	collect(1, 1, false)
}

func TestErrorGaugeAndLog(t *testing.T) {
	api := networkOnly(func(st *tsapi.LogStreamStatus) { st.LastError = "splunk: connection refused" })
	rec := telemetrytest.New()
	if err := New(api, 0).Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if er := byType(rec.MetricPoints("tailscale.logstream.error")); er["network"] != 1 {
		t.Errorf("error gauge = %v, want 1", er["network"])
	}

	var found bool
	for _, lr := range rec.LogRecords() {
		if lr.EventName != "tailscale.logstream.error" {
			continue
		}
		found = true
		if lr.Attrs["tailscale.logstream.type"] != "network" {
			t.Errorf("error log type attr = %q, want network", lr.Attrs["tailscale.logstream.type"])
		}
		if lr.Body == "" {
			t.Errorf("error log body is empty, want the error text")
		}
	}
	if !found {
		t.Fatal("no tailscale.logstream.error log event emitted")
	}
}

func TestLogStreamGaugesClearWhenUnconfigured(t *testing.T) {
	at := time.Unix(1700000000, 0)
	mode := "configured"
	destination := "s3"
	api := &fakeAPI{
		configFn: func(lt string) (*tsapi.LogStreamConfiguration, error) {
			if lt == "network" && mode == "absent" {
				return nil, &tsapi.StatusError{Code: 404}
			}
			if lt == "network" && mode == "failed" {
				return nil, errors.New("synthetic config failure")
			}
			return &tsapi.LogStreamConfiguration{LogType: lt, DestinationType: destination}, nil
		},
		fn: func(lt string) (*tsapi.LogStreamStatus, error) {
			if lt == "network" {
				switch mode {
				case "absent":
					return nil, &tsapi.StatusError{Code: 404}
				case "empty":
					return &tsapi.LogStreamStatus{}, nil
				case "failed":
					return nil, errors.New("synthetic status failure")
				}
			}
			return sampleStatus(nil), nil
		},
	}
	c := New(api, time.Second, WithProbeIntervals(time.Hour, time.Second))
	c.now = func() time.Time { return at }
	rec := telemetrytest.New()
	collect := func() {
		t.Helper()
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatal(err)
		}
	}
	collect()
	names := []string{metricDestinationConfigured, metricLastActivity, metricError}
	snapshot := func(name string) map[string]telemetrytest.MetricPoint {
		out := map[string]telemetrytest.MetricPoint{}
		for _, point := range rec.MetricPoints(name) {
			out[fmt.Sprint(point.Attrs)] = point
		}
		return out
	}
	before := map[string]map[string]telemetrytest.MetricPoint{}
	for _, name := range names {
		before[name] = snapshot(name)
		if len(before[name]) != 2 {
			t.Fatalf("initial %s = %v", name, before[name])
		}
	}
	at = at.Add(time.Second)
	mode = "failed"
	if err := c.Collect(context.Background(), rec.Emitter()); err == nil {
		t.Fatal("expected error")
	}
	for _, name := range names {
		if !reflect.DeepEqual(snapshot(name), before[name]) {
			t.Errorf("%s changed for failed or not-due probe", name)
		}
	}
	at = at.Add(time.Second)
	mode = "configured"
	destination = "splunk"
	collect()
	for _, point := range rec.MetricPoints(metricDestinationConfigured) {
		if point.Attrs[attrLogType] == "network" && point.Attrs[attrDestinationType] != "splunk" {
			t.Errorf("old destination remains: %v", point)
		}
	}
	at = at.Add(time.Second)
	mode = "absent"
	collect()
	for _, name := range names {
		for _, point := range rec.MetricPoints(name) {
			if point.Attrs[attrType] == "network" || point.Attrs[attrLogType] == "network" {
				t.Errorf("%s retains absent network stream: %v", name, point)
			}
		}
	}
	if got := byType(rec.MetricPoints(metricConfigured))["network"]; got != 0 {
		t.Errorf("configured = %v, want 0", got)
	}
	// An empty status is also authoritative absence for delivery health.
	at = at.Add(time.Second)
	mode = "configured"
	collect()
	at = at.Add(time.Second)
	mode = "empty"
	collect()
	for _, name := range names[1:] {
		for _, point := range rec.MetricPoints(name) {
			if point.Attrs[attrType] == "network" {
				t.Errorf("%s retains empty-status network stream", name)
			}
		}
	}
}
