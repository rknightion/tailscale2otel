package ingresswal

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// TestExpireBeforeRetiresOnlyStaleEntriesDurably pins the replay-age policy at
// the storage seam: entries accepted before the cutoff are retired through the
// durable completion path (so they never replay after a restart), newer
// entries are untouched, and the caller gets each retired entry's route for
// loss accounting.
func TestExpireBeforeRetiresOnlyStaleEntriesDurably(t *testing.T) {
	t.Parallel()

	opts := Options{Directory: filepath.Join(t.TempDir(), "wal"), MaxBytes: 1 << 20, MaxEntries: 10}
	store := mustNew(t, opts)
	t0 := time.Date(2026, 10, 11, 8, 32, 0, 0, time.UTC)
	stale1 := testEnvelope(t, t0, "tail-a", "stream", "network", []byte("stale-1"))
	stale2 := testEnvelope(t, t0.Add(time.Hour), "tail-b", "webhook", "events", []byte("stale-2"))
	fresh := testEnvelope(t, t0.Add(10*time.Hour), "tail-a", "stream", "network", []byte("fresh"))
	for _, e := range []Envelope{stale1, stale2, fresh} {
		if err := store.Append(context.Background(), e); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened := mustNew(t, opts)
	expired, err := reopened.ExpireBefore(context.Background(), t0.Add(2*time.Hour), nil)
	if err != nil {
		t.Fatalf("ExpireBefore: %v", err)
	}
	if len(expired) != 2 {
		t.Fatalf("expired = %+v, want 2 entries", expired)
	}
	if expired[0].Tailnet != "tail-a" || expired[0].Source != "stream" || expired[0].Signal != "network" ||
		!expired[0].Accepted.Equal(t0) || expired[0].EncodedBytes <= 0 {
		t.Errorf("expired[0] = %+v, want the oldest stream entry with its size", expired[0])
	}
	if expired[1].Tailnet != "tail-b" || expired[1].Source != "webhook" {
		t.Errorf("expired[1] = %+v, want the webhook entry", expired[1])
	}
	if h := reopened.Health(); h.PendingEntries != 1 {
		t.Fatalf("pending after expiry = %d, want 1", h.PendingEntries)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("Close reopened: %v", err)
	}

	again := mustNew(t, opts)
	var replayed []Envelope
	if err := again.Replay(context.Background(), func(_ context.Context, e Envelope) error {
		replayed = append(replayed, e)
		return nil
	}, nil); err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if len(replayed) != 1 || replayed[0].ID != fresh.ID {
		t.Fatalf("replayed after restart = %+v, want only the fresh entry", replayed)
	}
}

// TestExpireBeforeSkipsPreparedAndZeroCutoff pins that expiry never retires an
// entry this process already holds in its replay window, and that a zero
// cutoff (policy disabled) retires nothing.
func TestExpireBeforeSkipsPreparedAndZeroCutoff(t *testing.T) {
	t.Parallel()

	store := mustNew(t, Options{Directory: filepath.Join(t.TempDir(), "wal"), MaxBytes: 1 << 20, MaxEntries: 10})
	t0 := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	held := testEnvelope(t, t0, "tail-a", "stream", "network", []byte("held"))
	if err := store.Append(context.Background(), held); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if expired, err := store.ExpireBefore(context.Background(), time.Time{}, nil); err != nil || len(expired) != 0 {
		t.Fatalf("zero cutoff expired = %+v, %v; want none", expired, err)
	}
	prepared, err := store.PrepareWindow(context.Background(), WindowLimits{MaxEntries: 4, MaxBytes: 1 << 20}, nil, nil)
	if err != nil || len(prepared) != 1 {
		t.Fatalf("PrepareWindow = %d, %v; want 1", len(prepared), err)
	}
	expired, err := store.ExpireBefore(context.Background(), t0.Add(time.Hour), nil)
	if err != nil {
		t.Fatalf("ExpireBefore: %v", err)
	}
	if len(expired) != 0 {
		t.Fatalf("expired a prepared entry: %+v", expired)
	}
	if h := store.Health(); h.PendingEntries != 1 {
		t.Fatalf("pending = %d, want the held entry kept", h.PendingEntries)
	}
}

// TestExpireBeforeKeepsIneligibleRoutes pins that an entry the caller cannot
// account for is left for replay (which fails closed on an unknown route)
// while a newer stale eligible entry is still retired.
func TestExpireBeforeKeepsIneligibleRoutes(t *testing.T) {
	t.Parallel()

	store := mustNew(t, Options{Directory: filepath.Join(t.TempDir(), "wal"), MaxBytes: 1 << 20, MaxEntries: 10})
	t0 := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	unknown := testEnvelope(t, t0, "tail-gone", "stream", "network", []byte("unknown"))
	known := testEnvelope(t, t0.Add(time.Minute), "tail-a", "stream", "network", []byte("known"))
	for _, e := range []Envelope{unknown, known} {
		if err := store.Append(context.Background(), e); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}
	expired, err := store.ExpireBefore(context.Background(), t0.Add(time.Hour), func(tailnet, _, _ string) bool {
		return tailnet == "tail-a"
	})
	if err != nil {
		t.Fatalf("ExpireBefore: %v", err)
	}
	if len(expired) != 1 || expired[0].Tailnet != "tail-a" {
		t.Fatalf("expired = %+v, want only the eligible entry", expired)
	}
	if h := store.Health(); h.PendingEntries != 1 {
		t.Fatalf("pending = %d, want the ineligible entry kept", h.PendingEntries)
	}
}

// TestExpireBeforeSkipsNonDurableEntries pins that an in-process entry whose
// Append directory sync failed (durable=false) is skipped by ExpireBefore just
// as Replay and PrepareWindow skip it, until durability is established.
func TestExpireBeforeSkipsNonDurableEntries(t *testing.T) {
	t.Parallel()

	store := mustNew(t, Options{Directory: filepath.Join(t.TempDir(), "wal"), MaxBytes: 1 << 20, MaxEntries: 10})
	t0 := time.Date(2026, 10, 11, 0, 0, 0, 0, time.UTC)
	durableOld := testEnvelope(t, t0, "tail-a", "stream", "network", []byte("durable-old"))
	if err := store.Append(context.Background(), durableOld); err != nil {
		t.Fatalf("Append durableOld: %v", err)
	}

	realSync := store.ops.syncDir
	boom := errors.New("simulated append directory fsync ambiguity")
	store.ops.syncDir = func(*os.File) error { return boom }
	nondurableOld := testEnvelope(t, t0.Add(time.Minute), "tail-a", "stream", "network", []byte("nondurable-old"))
	if err := store.Append(context.Background(), nondurableOld); !errors.Is(err, boom) {
		t.Fatalf("Append nondurableOld = %v, want %v", err, boom)
	}
	store.ops.syncDir = realSync

	expired, err := store.ExpireBefore(context.Background(), t0.Add(time.Hour), nil)
	if err != nil {
		t.Fatalf("ExpireBefore: %v", err)
	}
	if len(expired) != 1 || !expired[0].Accepted.Equal(t0) {
		t.Fatalf("expired = %+v, want only durableOld (accepted %v)", expired, t0)
	}
	if h := store.Health(); h.PendingEntries != 1 {
		t.Fatalf("pending = %d, want non-durable entry retained", h.PendingEntries)
	}
	if entry, ok := store.pending[nondurableOld.ID]; !ok || entry.durable {
		t.Fatalf("nondurable entry state = (%+v, %v), want present with durable=false", entry, ok)
	}

	// Once an exact Append retry proves durability, ExpireBefore retires it.
	if err := store.Append(context.Background(), nondurableOld); err != nil {
		t.Fatalf("Append durability retry: %v", err)
	}
	expired, err = store.ExpireBefore(context.Background(), t0.Add(time.Hour), nil)
	if err != nil {
		t.Fatalf("ExpireBefore after durability retry: %v", err)
	}
	if len(expired) != 1 || !expired[0].Accepted.Equal(nondurableOld.Accepted) {
		t.Fatalf("expired after retry = %+v, want nondurableOld", expired)
	}
	if h := store.Health(); h.PendingEntries != 0 {
		t.Fatalf("pending after retry expiry = %d, want 0", h.PendingEntries)
	}
}

// TestExpireBeforeHandlesOutOfOrderAcceptedTimestamps pins that a newer
// Accepted timestamp at an earlier sequence number does not stop ExpireBefore
// from retiring older durable entries appended after it.
func TestExpireBeforeHandlesOutOfOrderAcceptedTimestamps(t *testing.T) {
	t.Parallel()

	opts := Options{Directory: filepath.Join(t.TempDir(), "wal"), MaxBytes: 1 << 20, MaxEntries: 10}
	store := mustNew(t, opts)
	t0 := time.Date(2026, 10, 11, 8, 0, 0, 0, time.UTC)
	cutoff := t0.Add(2 * time.Hour)

	newer := testEnvelope(t, t0.Add(5*time.Hour), "tail-a", "stream", "network", []byte("newer-seq1"))
	olderA := testEnvelope(t, t0, "tail-a", "stream", "network", []byte("older-seq2"))
	atCutoff := testEnvelope(t, cutoff, "tail-a", "stream", "network", []byte("at-cutoff-seq3"))
	olderB := testEnvelope(t, t0.Add(time.Hour), "tail-b", "webhook", "events", []byte("older-seq4"))
	for _, e := range []Envelope{newer, olderA, atCutoff, olderB} {
		if err := store.Append(context.Background(), e); err != nil {
			t.Fatalf("Append: %v", err)
		}
	}

	expired, err := store.ExpireBefore(context.Background(), cutoff, nil)
	if err != nil {
		t.Fatalf("ExpireBefore: %v", err)
	}
	if len(expired) != 2 {
		t.Fatalf("expired = %+v, want 2 out-of-order stale entries", expired)
	}
	if !expired[0].Accepted.Equal(olderA.Accepted) || expired[0].Tailnet != "tail-a" {
		t.Errorf("expired[0] = %+v, want olderA (%v)", expired[0], olderA.Accepted)
	}
	if !expired[1].Accepted.Equal(olderB.Accepted) || expired[1].Tailnet != "tail-b" {
		t.Errorf("expired[1] = %+v, want olderB (%v)", expired[1], olderB.Accepted)
	}
	if h := store.Health(); h.PendingEntries != 2 {
		t.Fatalf("pending after expiry = %d, want 2", h.PendingEntries)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	reopened := mustNew(t, opts)
	var replayed []string
	if err := reopened.Replay(context.Background(), func(_ context.Context, e Envelope) error {
		replayed = append(replayed, e.ID)
		return nil
	}, nil); err != nil {
		t.Fatalf("Replay: %v", err)
	}
	if len(replayed) != 2 || replayed[0] != newer.ID || replayed[1] != atCutoff.ID {
		t.Fatalf("replayed = %v, want [%s %s]", replayed, newer.ID, atCutoff.ID)
	}
}

// A pending duplicate keeps the original preparation. After Commit, the
// same content gets a new generation even while the old token is registered.
func TestExpireBeforePreparedSameID(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name        string
		commit      bool
		wantExpired int
	}{
		{"pending_duplicate", false, 0},
		{"reappend_after_commit", true, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			store := mustNew(t, Options{Directory: filepath.Join(t.TempDir(), "wal"), MaxBytes: 1024, MaxEntries: 2})
			first := testEnvelope(t, time.Date(2026, 4, 10, 0, 0, 1, 0, time.UTC), "tailnet-beta", "webhook", "audit", nil)
			if err := store.Append(ctx, first); err != nil {
				t.Fatalf("Append: %v", err)
			}
			prepared, err := store.PrepareWindow(ctx, WindowLimits{MaxEntries: 1, MaxBytes: 1024}, nil, nil)
			if err != nil || len(prepared) != 1 {
				t.Fatalf("PrepareWindow = %d, %v, want one entry", len(prepared), err)
			}
			if tc.commit {
				if err := store.Commit(ctx, first.ID); err != nil {
					t.Fatalf("Commit: %v", err)
				}
			}
			second := first
			second.Accepted = first.Accepted.Add(time.Second)
			if err := store.Append(ctx, second); err != nil {
				t.Fatalf("second Append: %v", err)
			}
			expired, err := store.ExpireBefore(ctx, second.Accepted.Add(time.Nanosecond), nil)
			if err != nil {
				t.Fatalf("ExpireBefore: %v", err)
			}
			if len(expired) != tc.wantExpired {
				t.Fatalf("ExpireBefore retired %d entries, want %d", len(expired), tc.wantExpired)
			}
			if tc.commit && !expired[0].Accepted.Equal(second.Accepted) {
				t.Fatalf("expired acceptance = %v, want %v", expired[0].Accepted, second.Accepted)
			}
			if got := store.Health().PendingEntries; got != 1-tc.wantExpired {
				t.Fatalf("pending = %d, want %d", got, 1-tc.wantExpired)
			}
		})
	}
}
