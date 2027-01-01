package flowlogs

import (
	"fmt"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/flowlog"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// BenchmarkDedupeNewConnections measures poll-boundary de-duplication of one
// batch of 45,000 never-seen connections.
func BenchmarkDedupeNewConnections(b *testing.B) {
	const records, perRecord = 900, 50
	start := time.Date(2026, 7, 26, 12, 0, 0, 123456789, time.UTC)
	var resp flowlog.NetworkResponse
	for r := range records {
		fl := flowlog.FlowLog{NodeID: fmt.Sprintf("n-%d", r), Start: start, End: start.Add(5 * time.Second)}
		for i := range perRecord {
			fl.VirtualTraffic = append(fl.VirtualTraffic, flowlog.ConnectionCounts{
				Proto: 6, Src: fmt.Sprintf("100.64.0.1:%d", 1000+i), Dst: "100.64.0.2:443",
				TxPkts: 10, TxBytes: 1000, RxPkts: 8, RxBytes: 800,
			})
		}
		resp.Logs = append(resp.Logs, fl)
	}
	e := telemetrytest.New().Emitter()
	for _, replay := range []bool{false, true} {
		b.Run(fmt.Sprintf("replay=%t", replay), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				b.StopTimer()
				opts := []Option{WithDedupCapacity(records * perRecord)}
				if replay {
					opts = append(opts, WithReplay(5*time.Minute, records*perRecord, collector.NewMemoryStore()))
				}
				c := New(&fakeAPI{}, newProcessor(), 0, 0, nil, nil, opts...)
				b.StartTimer()
				c.dedupe(resp, e)
			}
		})
	}
}
