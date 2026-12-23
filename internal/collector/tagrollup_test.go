package collector_test

import (
	"context"
	"maps"
	"strconv"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/services"
	"github.com/rknightion/tailscale2otel/v6/internal/enrich"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
)

type tagRollupAPI struct {
	devices  []tsapi.RichDevice
	services []tsapi.VIPService
}

func (a tagRollupAPI) DevicesRich(context.Context) ([]tsapi.RichDevice, error) {
	return a.devices, nil
}

func (a tagRollupAPI) Services(context.Context) ([]tsapi.VIPService, error) {
	return a.services, nil
}

func (tagRollupAPI) DevicePostureAttributes(context.Context, string) (tsapi.DeviceAttributes, error) {
	panic("unexpected device posture request")
}

func (tagRollupAPI) DeviceInvites(context.Context, string) ([]tsapi.DeviceInvite, error) {
	panic("unexpected device invites request")
}

func (tagRollupAPI) ServiceHosts(context.Context, string) ([]tsapi.ServiceHost, error) {
	panic("unexpected service hosts request")
}

func (tagRollupAPI) ServiceAddrs(context.Context) ([]tsapi.ServiceAddr, error) {
	panic("unexpected service addresses request")
}

func TestCollectTagRollupParity(t *testing.T) {
	var api tagRollupAPI
	for i, tags := range [][]string{
		{"tag:zulu", "tag:bravo"},
		{"tag:zulu", "tag:bravo", "tag:alpha"},
		{"tag:zulu", "tag:alpha", "tag:charlie"},
	} {
		id := strconv.Itoa(i)
		api.devices = append(api.devices, tsapi.RichDevice{ID: "device-" + id, Tags: tags})
		api.services = append(api.services, tsapi.VIPService{Name: "svc:test-" + id, Tags: tags})
	}
	all := map[string]float64{"tag:alpha": 2, "tag:bravo": 2, "tag:charlie": 1, "tag:zulu": 3}
	for _, tc := range []struct {
		name    string
		enabled bool
		limit   int
		want    map[string]float64
	}{
		// Count outranks name (zulu); alpha beats bravo for the final slot.
		// The two discarded tags contribute 2+1, preserving all 8 memberships.
		{"capped", true, 2, map[string]float64{"tag:zulu": 3, "tag:alpha": 2, "__other__": 3}},
		{"at-limit", true, 4, all},
		{"zero-limit", true, 0, all},
		{"negative-limit", true, -1, all},
		{"disabled", false, 2, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, c := range []collector.SnapshotCollector{
				devices.New(api, enrich.NewDeviceCache(), 0, false, false,
					devices.WithPerEntity(false), devices.WithTagRollup(tc.enabled, tc.limit)),
				services.New(api, 0, services.WithPerEntity(false), services.WithTagRollup(tc.enabled, tc.limit)),
			} {
				t.Run(c.Name(), func(t *testing.T) {
					rec := telemetrytest.New()
					if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
						t.Fatalf("Collect: %v", err)
					}
					metric := "tailscale." + c.Name() + ".by_tag"
					points := rec.MetricPoints(metric)
					got := make(map[string]float64, len(points))
					for _, point := range points {
						got[point.Attrs["tailscale.tag"]] = point.Value
					}
					if len(points) != len(tc.want) || !maps.Equal(got, tc.want) {
						t.Fatalf("%s emitted %d points %v, want %v", metric, len(points), got, tc.want)
					}
					t.Logf("%s: %v", metric, got)
				})
			}
		})
	}
}
