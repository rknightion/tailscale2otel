package devices_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v5/internal/enrich"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry/pii"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

const (
	publicKeyName    = "ip:publicAddress"
	changesMetric    = "tailscale.devices.public_address.changes"
	comparableMetric = "tailscale.devices.public_address.comparable"
)

// Protect the fake's call accounting while exercising the real worker pool.
type addressSource struct {
	*fakeAPI
	mu sync.Mutex
}

func (s *addressSource) DevicePostureAttributes(ctx context.Context, id string) (tsapi.DeviceAttributes, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fakeAPI.DevicePostureAttributes(ctx, id)
}

func TestPublicAddressComparison(t *testing.T) {
	const (
		v4    = "192.0.2.1"
		other = "192.0.2.2"
		v6    = "2001:db8::1"
	)
	api := &fakeAPI{}
	source := &addressSource{fakeAPI: api}
	var collector *devices.Collector
	restart := func() {
		collector = devices.New(source, enrich.NewDeviceCache(), 0, false, true, devices.WithAttributeNamespaces([]string{"*"}), devices.WithPublicAddressChanges(true), devices.WithSubrequestConcurrency(2))
	}
	restart()
	for _, step := range []struct {
		name                string
		a, b                any
		comparable, changes int
	}{
		{"first", v4, v6, 0, 0},
		{"equivalent", "::ffff:192.0.2.1", "2001:0db8:0:0:0:0:0:1", 2, 0},
		{"typed", map[string]any{"type": "IpAddr", "value": v4}, map[string]any{"type": "IpAddr", "value": v6}, 2, 0},
		{"typed rotation", map[string]any{"type": "IpAddr", "value": other}, map[string]any{"type": "IpAddr", "value": "::ffff:192.0.2.1"}, 2, 2},
		{"wrong type", map[string]any{"type": "Text", "value": v4}, map[string]any{"type": "IpAddr", "value": false}, 0, 0},
		{"new baseline", v4, v6, 0, 0},
		{"rotate", other, "2001:db8::2", 2, 2},
		{"shared", other, other, 2, 1},
		{"missing", nil, v4, 1, 1},
		{"returns", v4, v4, 1, 0},
		{"invalid", "bad", false, 0, 0},
		{"zoned", "2001:db8::1%example", "192.0.2.1:443", 0, 0},
		{"valid", other, v6, 0, 0},
		{"read failure", v4, v6, 1, 0},
		{"read restored", v4, v6, 1, 0},
		{"removed", nil, v6, 1, 0},
		{"reappears", other, v6, 1, 0},
		{"unattempted", v4, other, 0, 0},
		{"resumed", v4, other, 0, 0},
		{"inventory failure", nil, nil, 0, 0},
		{"visible", v4, other, 0, 0},
		{"restart", other, v6, 0, 0},
	} {
		if step.name == "restart" {
			restart()
		}
		api.devices = []tsapi.RichDevice{{ID: "a"}, {ID: "b"}}
		if step.name == "removed" {
			api.devices = api.devices[1:]
		}
		api.posture = map[string]map[string]any{"a": {}, "b": {publicKeyName: step.b}}
		if step.a != nil {
			api.posture["a"][publicKeyName] = step.a
		}
		api.postureFail = ""
		if step.name == "read failure" {
			api.postureFail = "a"
			api.postureErr = context.DeadlineExceeded
		}
		api.err = nil
		if step.name == "inventory failure" {
			api.err = context.DeadlineExceeded
		}
		api.postureIDs = nil

		rec := telemetrytest.New()
		ctx := t.Context()
		attempts := len(api.devices)
		if step.name == "unattempted" {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			cancel()
			attempts = 0
		}
		err := collector.Collect(ctx, rec.Emitter())
		if (err != nil) != (api.err != nil) {
			t.Fatalf("%s: unexpected inventory result: %v", step.name, err)
		}
		if err != nil {
			continue
		}
		if len(api.postureIDs) != attempts {
			t.Fatalf("%s: unexpected posture request count", step.name)
		}
		if (step.name == "rotate" || step.name == "typed rotation") && len(rec.LogRecords()) != 0 {
			t.Fatal("address-only rotation emitted a device event")
		}
		for metric, want := range map[string]int{changesMetric: step.changes, comparableMetric: step.comparable} {
			points := rec.MetricPoints(metric)
			if len(points) != 1 || len(points[0].Attrs) != 0 || points[0].Value != float64(want) || points[0].Monotonic != (metric == changesMetric) {
				t.Fatalf("%s: want one unlabelled %s point of %d", step.name, metric, want)
			}
		}
		output := fmt.Sprint(rec.LogRecords())
		for _, name := range rec.MetricNames() {
			output += fmt.Sprint(rec.MetricPoints(name))
		}
		for _, token := range []string{publicKeyName, "192.0.2.", "2001:", fmt.Sprintf("%x", collector.AddressKeyForTest())} {
			if strings.Contains(output, token) {
				t.Fatalf("%s: private data in output", step.name)
			}
		}
		for _, digest := range collector.AddressDigestsForTest() {
			if strings.Contains(output, fmt.Sprintf("%x", digest)) {
				t.Fatalf("%s: digest in output", step.name)
			}
		}
	}
}

func TestPublicAddressPosturePrivacy(t *testing.T) {
	const raw = "192.0.2.3"
	for _, tc := range []struct {
		name, namespace, mode string
		enabled, filter       bool
	}{
		{"existing detail", "ip", "always", false, false},
		{"existing wildcard", "*", "off", false, false},
		{"existing filtered", "*", "always", false, true},
		{"enabled", "*", "always", true, false},
		{"enabled filtered", "ip", "always", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeAPI{devices: []tsapi.RichDevice{{ID: "a"}}, posture: map[string]map[string]any{"a": {publicKeyName: raw, "ip:country": "GB"}}, postureExpiries: map[string]map[string]time.Time{"a": {publicKeyName: now.Add(time.Hour)}}}
			c := devices.New(api, enrich.NewDeviceCache(), 0, false, true, devices.WithClock(func() time.Time { return now }), devices.WithPostureLogMode(tc.mode), devices.WithAttributeNamespaces([]string{tc.namespace}), devices.WithPublicAddressChanges(tc.enabled))
			rec := telemetrytest.New()
			if tc.filter {
				rec = telemetrytest.NewWithPII(devCatsOff(pii.CatFreeTextDetails))
			}
			if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
				t.Fatal(err)
			}
			logs := fmt.Sprint(rec.LogRecords())
			info := rec.MetricPoints("tailscale.device.attribute.info")
			if strings.Contains(logs, raw) || strings.Contains(fmt.Sprint(info), raw) {
				t.Fatal("unexpected address exposure")
			}
			if _, ok := pointByAttr(info, map[string]string{"attribute": "ip:country"}); !ok {
				t.Fatal("lost unrelated country attribute")
			}
			for _, name := range rec.MetricNames() {
				if strings.Contains(fmt.Sprint(rec.MetricPoints(name)), publicKeyName) {
					t.Fatal("address key in metrics")
				}
			}
			if strings.Contains(logs, publicKeyName) || strings.Contains(c.PostureSignatureForTest("a"), raw) {
				t.Fatal("private posture data retained")
			}
			if strings.Contains(fmt.Sprint(info), publicKeyName) {
				t.Fatal("address key promoted")
			}
			if tc.mode == "always" && strings.Contains(logs, "ip:country") == tc.filter {
				t.Fatal("unexpected posture detail filtering")
			}
			for _, name := range []string{changesMetric, comparableMetric} {
				if (len(rec.MetricPoints(name)) > 0) != tc.enabled {
					t.Fatal("incorrect opt-in gating")
				}
			}
			api.posture["a"][publicKeyName] = "192.0.2.4"
			next := telemetrytest.New()
			if tc.filter {
				next = telemetrytest.NewWithPII(devCatsOff(pii.CatFreeTextDetails))
			}
			if err := c.Collect(t.Context(), next.Emitter()); err != nil {
				t.Fatal(err)
			}
			if tc.enabled {
				for _, name := range []string{changesMetric, comparableMetric} {
					if pts := next.MetricPoints(name); len(pts) != 1 || pts[0].Value != 1 || len(pts[0].Attrs) != 0 {
						t.Fatalf("expected one unlabelled %s", name)
					}
				}
			}
		})
	}
}
