package ingresswal

import (
	"context"
	"fmt"
	"math"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func BenchmarkAppendCommit(b *testing.B) {
	baseTime := time.Unix(1_700_000_000, 0).UTC()

	for _, writers := range []int{1, 8} {
		b.Run(fmt.Sprintf("writers=%d", writers), func(b *testing.B) {
			dir := filepath.Join(b.TempDir(), "wal")
			store, err := New(Options{
				Directory:  dir,
				MaxBytes:   64 << 20,
				MaxEntries: 1024,
			})
			if err != nil {
				b.Fatalf("New: %v", err)
			}
			defer func() { _ = store.Close() }()

			envelopes := make([]Envelope, b.N)
			for i := range b.N {
				body := fmt.Appendf(
					nil,
					`{"logged":"2026-06-02T19:00:01.346001489Z","nodeId":"nFlowSrc1BENCH","start":"2026-06-02T18:59:54.278418352Z","end":"2026-06-02T18:59:59.279306235Z","virtualTraffic":[{"proto":6,"src":"100.64.0.11:22","dst":"100.64.0.12:58544","txPkts":51,"txBytes":6420,"rxPkts":12,"rxBytes":1500}],"seq":%d}`,
					i,
				)
				id, err := NewID("bench-tailnet", "stream", "hec", body)
				if err != nil {
					b.Fatalf("NewID: %v", err)
				}
				envelopes[i] = Envelope{
					ID:       id,
					Tailnet:  "bench-tailnet",
					Source:   "stream",
					Signal:   "hec",
					Accepted: baseTime.Add(time.Duration(i) * time.Millisecond),
					Body:     body,
				}
			}

			perWorker := make([][]time.Duration, writers)
			for w := range writers {
				perWorker[w] = make([]time.Duration, 0, b.N/writers+1)
			}
			errCh := make(chan error, writers)

			var next atomic.Int64
			var readyWg sync.WaitGroup
			var doneWg sync.WaitGroup
			readyWg.Add(writers)
			doneWg.Add(writers)
			startCh := make(chan struct{})
			ctx := context.Background()

			for w := range writers {
				go func(worker int) {
					defer doneWg.Done()
					local := perWorker[worker]
					readyWg.Done()
					<-startCh
					for {
						idx := int(next.Add(1) - 1)
						if idx >= b.N {
							perWorker[worker] = local
							return
						}
						env := envelopes[idx]
						opStart := time.Now()
						if err := store.Append(ctx, env); err != nil {
							errCh <- fmt.Errorf("Append[%d]: %w", idx, err)
							return
						}
						if err := store.Commit(ctx, env.ID); err != nil {
							errCh <- fmt.Errorf("Commit[%d]: %w", idx, err)
							return
						}
						local = append(local, time.Since(opStart))
					}
				}(w)
			}

			readyWg.Wait()
			b.ReportAllocs()
			b.ResetTimer()
			wallStart := time.Now()
			close(startCh)
			doneWg.Wait()
			elapsed := time.Since(wallStart)
			b.StopTimer()

			close(errCh)
			for err := range errCh {
				b.Fatal(err)
			}

			latencies := make([]time.Duration, 0, b.N)
			for _, local := range perWorker {
				latencies = append(latencies, local...)
			}
			if len(latencies) != b.N {
				b.Fatalf("recorded %d latencies, want %d", len(latencies), b.N)
			}
			slices.Sort(latencies)
			p99Idx := min(len(latencies)-1, max(0, int(math.Ceil(0.99*float64(len(latencies))))-1))
			p99Ms := float64(latencies[p99Idx]) / float64(time.Millisecond)

			opsPerSec := 0.0
			if elapsed > 0 {
				opsPerSec = float64(b.N) / elapsed.Seconds()
			}
			b.ReportMetric(opsPerSec, "ops/s")
			b.ReportMetric(p99Ms, "p99-ms/op")
		})
	}
}
