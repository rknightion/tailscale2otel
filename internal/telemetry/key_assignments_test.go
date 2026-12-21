package telemetry_test

import (
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector/keys"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

func TestWireHTTP_KeyAssignments(t *testing.T) {
	sink := newWireHTTPServer(t, nil)
	ctx := t.Context()
	p, err := telemetry.NewProvider(ctx, telemetry.Options{
		ServiceName: "tailscale2otel", InstanceID: "fixture",
		Protocol: "http", Endpoint: sink.ts.URL, MetricInterval: time.Hour,
		TracingEnabled: true, TraceSampler: "always_on",
	})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := p.Shutdown(stop); err != nil {
			t.Error(err)
		}
		var traces bool
		for _, req := range sink.rec.all() {
			traces = traces || req.traces != nil
			payload := fmt.Sprint(req.metrics, req.logs, req.traces)
			for _, secret := range []string{"custom:", "private-value", "private-id", "private-key"} {
				if strings.Contains(payload, secret) {
					t.Error("private assignment fixture reached OTLP")
				}
			}
		}
		if !traces {
			t.Error("no API traces captured")
		}
	}()
	var response atomic.Value
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := response.Load().(string)
		if body == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer api.Close()
	client, err := tsapi.NewClient(tsapi.Options{Tailnet: "example.com", APIKey: "fixture", BaseURL: api.URL, Tracer: p.Tracer()})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	c := keys.New(client, 0, 0, func() time.Time { return now }, keys.WithPerEntity(false))
	const first = `{"custom:token":"private-value","custom:seq":9007199254740992}`
	const reordered = `{"custom:seq":9007199254740992,"custom:token":"private-value"}`
	const changed = `{"custom:token":"private-value","custom:seq":9007199254740993}`
	list := func(a, b string) string {
		return fmt.Sprintf(`{"keys":[
 {"id":"private-id-a","key":"private-key","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":%s}}}},
 {"id":"private-id-b","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":%s}}}},
 {"keyType":"auth"},{"keyType":"client"},{"capabilities":{"devices":{"create":{"nodeAttributes":{}}}}}
 ]}`, a, b)
	}
	for _, step := range []struct {
		body                         string
		returned, reported, assigned float64
		changed                      int64
	}{
		{list(first, `{}`), 3, 2, 1, 0},
		{list(reordered, `{}`), 3, 2, 1, 0},
		{"", 0, 0, 0, 0},
		{list(changed, `{}`), 3, 2, 1, 1},
		{list(`{}`, first), 3, 2, 1, 2},
		{list("null", `{"custom:bad":[]}`), 3, 0, 0, 0},
		{list(first, `{}`), 3, 2, 1, 0},
		{`{"keys":[]}`, 0, 0, 0, 0},
		{list(changed, `{}`), 3, 2, 1, 0},
	} {
		response.Store(step.body)
		start := len(sink.rec.all())
		if err := c.Collect(ctx, p.Emitter()); (err != nil) != (step.body == "") {
			t.Fatalf("unexpected list result: %v", err)
		}
		if err := telemetry.CollectAndFlushForTest(ctx, p); err != nil {
			t.Fatal(err)
		}
		want := map[string]float64{"returned": step.returned, "reported": step.reported, "assigned": step.assigned}
		if step.body == "" {
			clear(want)
		}
		assertAssignmentExports(t, sink.rec.all()[start:], want, step.changed, now)
	}
}

func assertAssignmentExports(t *testing.T, requests []capturedRequest, want map[string]float64, changed int64, now time.Time) {
	t.Helper()
	got := map[string]float64{}
	var counts []int64
	const prefix = "tailscale.keys.assignments."
	for _, req := range requests {
		for _, rm := range req.metrics.GetResourceMetrics() {
			for _, sm := range rm.GetScopeMetrics() {
				for _, m := range sm.GetMetrics() {
					if name, ok := strings.CutPrefix(m.GetName(), prefix); ok {
						for _, point := range m.GetGauge().GetDataPoints() {
							if len(point.GetAttributes()) != 0 {
								t.Error("unexpected assignment gauge dimensions")
							}
							if _, exists := got[name]; exists {
								t.Error("duplicate assignment gauge")
							}
							got[name] = point.GetAsDouble()
						}
					}
				}
			}
		}
		for _, rl := range req.logs.GetResourceLogs() {
			for _, sl := range rl.GetScopeLogs() {
				for _, record := range sl.GetLogRecords() {
					if record.GetEventName() != prefix+"changed" {
						continue
					}
					attrs := record.GetAttributes()
					if len(attrs) != 1 || attrs[0].GetKey() != prefix+"changed_count" || record.GetBody().GetStringValue() != "Auth key registration assignments changed" {
						t.Fatal("expected count-only change event")
					}
					if record.GetTimeUnixNano() != uint64(now.UnixNano()) || record.GetObservedTimeUnixNano() != record.GetTimeUnixNano() {
						t.Error("wrong assignment observation time")
					}
					counts = append(counts, attrs[0].GetValue().GetIntValue())
				}
			}
		}
	}
	if !maps.Equal(got, want) {
		t.Errorf("coverage %v, want %v", got, want)
	}
	var expected []int64
	if changed > 0 {
		expected = []int64{changed}
	}
	if !slices.Equal(counts, expected) {
		t.Errorf("changed counts %v, want %v", counts, expected)
	}
}
