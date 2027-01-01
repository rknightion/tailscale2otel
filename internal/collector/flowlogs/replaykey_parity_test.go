package flowlogs

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/flowlog"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// TestReplayCheckpointKeysAreStable pins the persisted replay keys so that
// state written by an earlier build still matches after a restart. The expected
// values were generated before the identity was hashed in a single pass.
func TestReplayCheckpointKeysAreStable(t *testing.T) {
	zone := time.FixedZone("fixture", -(5*60*60 + 30*60))
	now := time.Date(2026, 7, 26, 12, 0, 0, 0, time.UTC)
	conn := func(proto int, src string) flowlog.ConnectionCounts {
		return flowlog.ConnectionCounts{Proto: proto, Src: src, Dst: "100.64.0.2:443", TxPkts: 1, TxBytes: 2, RxPkts: 3, RxBytes: 4}
	}
	resp := flowlog.NetworkResponse{Logs: []flowlog.FlowLog{
		{
			NodeID: "n-one",
			Start:  time.Date(2026, 7, 26, 6, 29, 0, 123456789, zone),
			End:    time.Date(2026, 7, 26, 6, 29, 5, 100000000, zone),
			VirtualTraffic: []flowlog.ConnectionCounts{
				conn(6, "100.64.0.1:1000"), conn(17, "100.64.0.1:1001"),
			},
			SubnetTraffic:   []flowlog.ConnectionCounts{conn(6, "100.64.0.1:1000")},
			ExitTraffic:     []flowlog.ConnectionCounts{conn(6, "100.64.0.1:1000")},
			PhysicalTraffic: []flowlog.ConnectionCounts{conn(0, "100.64.0.1:1000")},
		},
		{
			NodeID:         "n-two",
			Start:          time.Date(2026, 7, 26, 11, 59, 0, 0, time.UTC),
			End:            time.Date(2026, 7, 26, 11, 59, 5, 0, time.UTC),
			VirtualTraffic: []flowlog.ConnectionCounts{conn(6, "[fd7a:115c:a1e0::1]:1000")},
		},
	}}
	store := collector.NewMemoryStore()
	c := New(&fakeAPI{resp: resp}, newProcessor(), 0, 0, nil, nil,
		WithReplay(5*time.Minute, 16, store), withClock(func() time.Time { return now }))
	if _, err := c.CollectWindow(context.Background(), now.Add(-time.Minute), now, telemetrytest.New().Emitter()); err != nil {
		t.Fatalf("CollectWindow() error = %v", err)
	}
	got := store.Keys()
	slices.Sort(got)
	want := []string{
		"flowlogs/replay/seen/188c173a22352fb90888c269a20933cd578a6452cf00931c747c7f22e0c2da8a",
		"flowlogs/replay/seen/308659c1e4cfcf8f7bff16061f6e15a61e8ed939df6b092a1787065ce168e58e",
		"flowlogs/replay/seen/98afdef84a7e133e85cbe9e1a170a0ca950f9ba3dc66cbfa1f39ec0ee3f5025b",
		"flowlogs/replay/seen/a35a61aa6a34427190e863bb4d4fcaa5198c336ee13b4dd6d0a6914845f56b8f",
		"flowlogs/replay/seen/b28b3a52d4188512c9af8f71c9b275fd9a34c7cd31e6abcdf409840268f9d33c",
		"flowlogs/replay/seen/d9efed557362bf743ab72fe1e241b8770a7dfb92c2ce30beb979ebbb5708e3df",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("replay keys = %#v, want %#v", got, want)
	}
}
