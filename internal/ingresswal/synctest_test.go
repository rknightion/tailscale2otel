package ingresswal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func mustEnvelope(t *testing.T, tailnet, source, signal string, accepted time.Time, body []byte) Envelope {
	t.Helper()
	id, err := NewID(tailnet, source, signal, body)
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	return Envelope{
		ID:       id,
		Tailnet:  tailnet,
		Source:   source,
		Signal:   signal,
		Accepted: accepted,
		Body:     body,
	}
}

// TestExpireBefore_SynctestVirtualClock drives ExpireBefore across multi-hour
// virtual clock advances inside testing/synctest, verifying exact cutoff
// semantics, prepared-generation protection, and crash-reopen persistence.
func TestExpireBefore_SynctestVirtualClock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "wal")
		opts := Options{Directory: dir, MaxBytes: 64 << 10, MaxEntries: 16}
		store, err := New(opts)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		// Entry 1 at T+0h, Entry 2 at T+2h, Entry 3 at T+5h.
		e1 := mustEnvelope(t, "example-tailnet", "stream", "flow", time.Now().UTC(), []byte("entry-1"))
		if err := store.Append(context.Background(), e1); err != nil {
			t.Fatalf("Append e1: %v", err)
		}

		time.Sleep(2 * time.Hour)
		e2 := mustEnvelope(t, "example-tailnet", "stream", "flow", time.Now().UTC(), []byte("entry-2"))
		if err := store.Append(context.Background(), e2); err != nil {
			t.Fatalf("Append e2: %v", err)
		}

		time.Sleep(3 * time.Hour)
		e3 := mustEnvelope(t, "example-tailnet", "stream", "flow", time.Now().UTC(), []byte("entry-3"))
		if err := store.Append(context.Background(), e3); err != nil {
			t.Fatalf("Append e3: %v", err)
		}

		// Prepare Entry 1 so it is held in the active window: ExpireBefore must not retire it.
		prepared, err := store.PrepareWindow(context.Background(), WindowLimits{MaxEntries: 1, MaxBytes: 64 << 10}, nil, nil)
		if err != nil || len(prepared) != 1 || prepared[0].Envelope.ID != e1.ID {
			t.Fatalf("PrepareWindow = %+v (err=%v), want [%s]", prepared, err, e1.ID)
		}

		// Advance to T+6h and expire everything older than 3h (cutoff = T+3h).
		// Entry 1 (T+0h) is held -> protected; Entry 2 (T+2h) -> expired; Entry 3 (T+5h) -> kept.
		time.Sleep(1 * time.Hour)
		cutoff := time.Now().UTC().Add(-3 * time.Hour)
		expired, err := store.ExpireBefore(context.Background(), cutoff, nil)
		if err != nil {
			t.Fatalf("ExpireBefore: %v", err)
		}
		if len(expired) != 1 || !expired[0].Accepted.Equal(e2.Accepted) {
			t.Fatalf("expired = %+v, want only e2 (accepted %v)", expired, e2.Accepted)
		}

		// Simulate crash/reopen: only e1 and e3 must survive in strict sequence order.
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		reopened, err := New(opts)
		if err != nil {
			t.Fatalf("reopen New: %v", err)
		}
		defer func() { _ = reopened.Close() }()

		var replayed [][]byte
		if err := reopened.Replay(context.Background(), func(_ context.Context, env Envelope) error {
			replayed = append(replayed, bytes.Clone(env.Body))
			return nil
		}, nil); err != nil {
			t.Fatalf("Replay: %v", err)
		}
		if len(replayed) != 2 || !bytes.Equal(replayed[0], e1.Body) || !bytes.Equal(replayed[1], e3.Body) {
			t.Fatalf("replayed = %q, want [entry-1 entry-3]", replayed)
		}
	})
}

// TestConcurrentAppendReplayAndTimeout_Synctest verifies deterministically that:
//   - Append proceeds without blocking while Replay is suspended inside its handler;
//   - a context timeout cancels the blocked Replay on the fake clock;
//   - crash recovery after the canceled Replay preserves both the interrupted
//     entry and the concurrently appended entry intact.
func TestConcurrentAppendReplayAndTimeout_Synctest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "wal")
		opts := Options{Directory: dir, MaxBytes: 64 << 10, MaxEntries: 16}
		store, err := New(opts)
		if err != nil {
			t.Fatalf("New: %v", err)
		}

		e1 := mustEnvelope(t, "example-tailnet", "stream", "flow", time.Now().UTC(), []byte("first"))
		if err := store.Append(context.Background(), e1); err != nil {
			t.Fatalf("Append e1: %v", err)
		}

		replayCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		entered := make(chan struct{})
		replayErr := make(chan error, 1)
		go func() {
			replayErr <- store.Replay(replayCtx, func(ctx context.Context, _ Envelope) error {
				close(entered)
				<-ctx.Done()
				return ctx.Err()
			}, nil)
		}()

		<-entered
		synctest.Wait()

		// While Replay is blocked inside its handler, Append must still succeed immediately.
		e2 := mustEnvelope(t, "example-tailnet", "stream", "flow", time.Now().UTC(), []byte("second-concurrent"))
		if err := store.Append(context.Background(), e2); err != nil {
			t.Fatalf("concurrent Append failed while Replay blocked in handler: %v", err)
		}

		// Advance fake clock past the 5s Replay deadline.
		time.Sleep(5 * time.Second)
		synctest.Wait()

		if err := <-replayErr; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("Replay err = %v, want context.DeadlineExceeded", err)
		}

		// Crash and reopen: both e1 and e2 must still be durable and replay oldest-first.
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		reopened, err := New(opts)
		if err != nil {
			t.Fatalf("reopen New: %v", err)
		}
		defer func() { _ = reopened.Close() }()

		var got []string
		if err := reopened.Replay(context.Background(), func(_ context.Context, env Envelope) error {
			got = append(got, string(env.Body))
			return nil
		}, nil); err != nil {
			t.Fatalf("reopened Replay: %v", err)
		}
		if len(got) != 2 || got[0] != "first" || got[1] != "second-concurrent" {
			t.Fatalf("reopened Replay got %v, want [first second-concurrent]", got)
		}
	})
}

// TestAmbiguousCommitMarkerRecovery_Synctest simulates a crash immediately
// after a completion marker is published (before the entry is unlinked) and
// verifies that recovery retries under virtual time retire the entry cleanly
// without re-invoking the replay handler.
func TestAmbiguousCommitMarkerRecovery_Synctest(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		dir := filepath.Join(t.TempDir(), "wal")
		opts := Options{Directory: dir, MaxBytes: 64 << 10, MaxEntries: 16}

		ops := realFileOps
		var failEntryRemove atomic.Bool
		injectedRemoveErr := errors.New("simulated-crash-removing-entry")
		ops.removeAt = func(dirFile *os.File, name string) error {
			if failEntryRemove.Load() && filepath.Ext(name) == entrySuffix {
				return injectedRemoveErr
			}
			return realFileOps.removeAt(dirFile, name)
		}

		store, err := newStore(opts, ops)
		if err != nil {
			t.Fatalf("newStore: %v", err)
		}

		e1 := mustEnvelope(t, "example-tailnet", "webhook", "webhook", time.Now().UTC(), []byte("commit-crash"))
		if err := store.Append(context.Background(), e1); err != nil {
			t.Fatalf("Append: %v", err)
		}

		// Arm failure on entry removal so Commit publishes the completion marker then fails cleanup.
		failEntryRemove.Store(true)
		if err := store.Commit(context.Background(), e1.ID); !errors.Is(err, injectedRemoveErr) {
			t.Fatalf("Commit expected injected error, got %v", err)
		}
		if h := store.Health(); h.CompletionMarkers != 1 || h.PendingEntries != 1 {
			t.Fatalf("after interrupted commit Health = %+v, want 1 marker and 1 pending entry", h)
		}
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}

		// Reopen with realFileOps after a virtual restart backoff and run Replay.
		time.Sleep(30 * time.Second)
		reopened, err := New(opts)
		if err != nil {
			t.Fatalf("reopen New: %v", err)
		}
		defer func() { _ = reopened.Close() }()

		var handlerCalls int
		var observed []string
		if err := reopened.Replay(context.Background(), func(_ context.Context, _ Envelope) error {
			handlerCalls++
			return nil
		}, func(id string) {
			observed = append(observed, id)
		}); err != nil {
			t.Fatalf("reopened Replay: %v", err)
		}
		if handlerCalls != 0 {
			t.Fatalf("handler invoked %d times for already-completed entry, want 0", handlerCalls)
		}
		if len(observed) != 1 || observed[0] != e1.ID {
			t.Fatalf("commit observer got %v, want [%s]", observed, e1.ID)
		}
		if h := reopened.Health(); h.PendingEntries != 0 || h.CompletionMarkers != 0 || h.PendingBytes != 0 {
			t.Fatalf("post-recovery Health = %+v, want empty clean store", h)
		}
	})
}
