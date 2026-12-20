package devices_test

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"maps"
	"net/netip"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v5/internal/enrich"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry/pii"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

const (
	publicKeyName    = "ip:publicAddress"
	changesMetric    = "prototype.public_address.changes"
	comparableMetric = "prototype.public_address.comparable"
)

type observations map[string][sha256.Size]byte

// Opt in by wrapping the synthetic source. The fixture uses the collector's
// sequential default. Production should reduce worker results on the tick owner.
type addressSource struct {
	*fakeAPI
	key     [32]byte
	current observations
}

func (s *addressSource) DevicePostureAttributes(ctx context.Context, id string) (tsapi.DeviceAttributes, error) {
	data, err := s.fakeAPI.DevicePostureAttributes(ctx, id)
	if err != nil {
		return tsapi.DeviceAttributes{}, err
	}
	raw, _ := data.Attributes[publicKeyName].(string)
	data.Attributes = maps.Clone(data.Attributes)
	data.Expiries = maps.Clone(data.Expiries)
	delete(data.Attributes, publicKeyName)
	delete(data.Expiries, publicKeyName)
	addr, err := netip.ParseAddr(raw)
	if err == nil && addr.Zone() == "" && id != "" {
		mac := hmac.New(sha256.New, s.key[:])
		mac.Write(addr.Unmap().AsSlice())
		s.current[id] = [sha256.Size]byte(mac.Sum(nil))
	}
	return data, nil
}

func TestPublicAddressComparison(t *testing.T) {
	const (
		v4    = "192.0.2.1"
		other = "192.0.2.2"
		v6    = "2001:db8::1"
	)
	api := &fakeAPI{}
	source := &addressSource{fakeAPI: api}
	var previous observations
	var collector *devices.Collector
	restart := func() {
		rand.Read(source.key[:])
		previous = nil
		collector = devices.New(source, enrich.NewDeviceCache(), 0, false, true, devices.WithAttributeNamespaces([]string{"*"}))
	}
	restart()
	for _, step := range []struct {
		name                string
		a, b                any
		comparable, changes int
	}{
		{"first", v4, v6, 0, 0},
		{"equivalent", "::ffff:192.0.2.1", "2001:0db8:0:0:0:0:0:1", 2, 0},
		{"rotate", other, "2001:db8::2", 2, 2},
		{"shared", other, other, 2, 1},
		{"missing", nil, v4, 1, 1},
		{"returns", v4, v4, 1, 0},
		{"invalid", "bad", false, 0, 0},
		{"valid", other, v6, 0, 0},
		{"read failure", v4, v6, 1, 0},
		{"read restored", v4, v6, 1, 0},
		{"removed", nil, v6, 1, 0},
		{"reappears", other, v6, 1, 0},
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
		source.current = make(observations)
		rec := telemetrytest.New()
		err := collector.Collect(t.Context(), rec.Emitter())
		if (err != nil) != (api.err != nil) {
			t.Fatalf("%s: unexpected inventory result: %v", step.name, err)
		}
		if err != nil {
			previous = nil
			continue
		}
		if len(api.postureIDs) != len(api.devices) {
			t.Fatalf("%s: unexpected posture request count", step.name)
		}
		comparable, changed := 0, 0
		for id, digest := range source.current {
			if old, ok := previous[id]; ok {
				comparable++
				if !hmac.Equal(old[:], digest[:]) {
					changed++
				}
			}
		}
		previous = source.current
		rec.Emitter().Counter(changesMetric, "1", "Observed changes", float64(changed), nil)
		rec.Emitter().Gauge(comparableMetric, "1", "Comparable devices", float64(comparable), nil)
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
		for _, token := range []string{publicKeyName, "192.0.2.", "2001:", fmt.Sprintf("%x", source.key)} {
			if strings.Contains(output, token) {
				t.Fatalf("%s: private data in output", step.name)
			}
		}
		for _, digest := range previous {
			if strings.Contains(output, fmt.Sprintf("%x", digest)) {
				t.Fatalf("%s: digest in output", step.name)
			}
		}
	}
}

func TestPublicAddressPosturePrivacy(t *testing.T) {
	const raw = "192.0.2.3"
	for _, tc := range []struct {
		name, namespace, mode              string
		protect, filter, logRaw, metricRaw bool
	}{
		{"existing detail", "ip", "always", false, false, true, true},
		{"existing wildcard", "*", "off", false, false, false, true},
		{"existing filtered", "*", "always", false, true, false, false},
		{"protected", "*", "always", true, false, false, false},
		{"protected filtered", "ip", "always", true, true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			api := &fakeAPI{devices: []tsapi.RichDevice{{ID: "a"}}, posture: map[string]map[string]any{"a": {publicKeyName: raw, "ip:country": "GB"}}}
			opts := []devices.Option{devices.WithPostureLogMode(tc.mode), devices.WithAttributeNamespaces([]string{tc.namespace})}
			var c *devices.Collector
			if tc.protect {
				source := &addressSource{fakeAPI: api, current: make(observations)}
				rand.Read(source.key[:])
				c = devices.New(source, enrich.NewDeviceCache(), 0, false, true, opts...)
			} else {
				c = devices.New(api, enrich.NewDeviceCache(), 0, false, true, opts...)
			}
			rec := telemetrytest.New()
			if tc.filter {
				rec = telemetrytest.NewWithPII(devCatsOff(pii.CatFreeTextDetails))
			}
			if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
				t.Fatal(err)
			}
			logs := fmt.Sprint(rec.LogRecords())
			info := rec.MetricPoints("tailscale.device.attribute.info")
			if strings.Contains(logs, raw) != tc.logRaw || strings.Contains(fmt.Sprint(info), raw) != tc.metricRaw {
				t.Fatal("unexpected address exposure")
			}
			if _, ok := pointByAttr(info, map[string]string{"attribute": "ip:country"}); !ok {
				t.Fatal("lost unrelated country attribute")
			}
			if tc.protect && strings.Contains(fmt.Sprint(info), publicKeyName) {
				t.Fatal("address key promoted")
			}
			if tc.mode == "always" && strings.Contains(logs, "ip:country") == tc.filter {
				t.Fatal("unexpected posture detail filtering")
			}
		})
	}
}
