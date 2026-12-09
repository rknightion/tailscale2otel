package ingresswal

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func genRouteToken(name string) *rapid.Generator[string] {
	return rapid.StringMatching(`[a-z][a-z0-9._-]{0,15}`).Filter(func(s string) bool {
		return s != ""
	})
}

func TestRecordFramingRoundTripAndBitFlip_Rapid(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		seq := rapid.Uint64Range(1, 1<<50).Draw(t, "seq")
		tailnet := genRouteToken("tailnet").Draw(t, "tailnet")
		source := rapid.SampledFrom([]string{"stream", "webhook"}).Draw(t, "source")
		signal := rapid.SampledFrom([]string{"flow", "audit", "webhook"}).Draw(t, "signal")
		// Cover empty, small, and multi-chunk (>48 KiB base64) payloads.
		maxLen := rapid.SampledFrom([]int{0, 64, 4096, 52000}).Draw(t, "bodyMax")
		body := rapid.SliceOfN(rapid.Byte(), 0, maxLen).Draw(t, "body")
		unixSec := rapid.Int64Range(1_700_000_000, 1_900_000_000).Draw(t, "sec")
		unixNano := rapid.Int64Range(0, 999_999_999).Draw(t, "nsec")
		accepted := time.Unix(unixSec, unixNano).UTC()

		id1, err := NewID(tailnet, source, signal, body)
		if err != nil {
			t.Fatalf("NewID: %v", err)
		}
		id2, err := NewID(tailnet, source, signal, body)
		if err != nil || id1 != id2 {
			t.Fatalf("NewID not deterministic: %q vs %q (err=%v)", id1, id2, err)
		}

		env := Envelope{
			ID:       id1,
			Tailnet:  tailnet,
			Source:   source,
			Signal:   signal,
			Accepted: accepted,
			Body:     body,
		}
		encoded, err := encodeRecord(env, seq)
		if err != nil {
			t.Fatalf("encodeRecord: %v", err)
		}

		decoded, err := decodeRecord(encoded)
		if err != nil {
			t.Fatalf("decodeRecord: %v", err)
		}
		if decoded.Sequence != seq ||
			decoded.Envelope.ID != env.ID ||
			decoded.Envelope.Tailnet != env.Tailnet ||
			decoded.Envelope.Source != env.Source ||
			decoded.Envelope.Signal != env.Signal ||
			!decoded.Envelope.Accepted.Equal(env.Accepted) ||
			!bytes.Equal(decoded.Envelope.Body, env.Body) {
			t.Fatalf("decoded record mismatch: got %+v, want seq=%d env=%+v", decoded, seq, env)
		}

		meta, bodyEq, ok := scanCanonicalRecord(bytes.NewReader(encoded), int64(len(encoded)), int64(len(encoded)), body, true)
		if !ok || !bodyEq || meta.Sequence != seq || meta.ID != id1 || !meta.Accepted.Equal(accepted) || meta.EncodedBytes != int64(len(encoded)) {
			t.Fatalf("scanCanonicalRecord failed on canonical record: ok=%v bodyEq=%v meta=%+v", ok, bodyEq, meta)
		}

		// Comparing against a different body must report bodyEqual=false.
		otherBody := append(bytes.Clone(body), 0x42)
		_, otherEq, ok := scanCanonicalRecord(bytes.NewReader(encoded), int64(len(encoded)), int64(len(encoded)), otherBody, true)
		if !ok || otherEq {
			t.Fatalf("scanCanonicalRecord with mismatched body: ok=%v bodyEq=%v, want ok=true bodyEq=false", ok, otherEq)
		}

		// Flipping any single bit in the framed record must fail both decoders.
		flipIdx := rapid.IntRange(0, len(encoded)-1).Draw(t, "flipIdx")
		flipBit := byte(1 << rapid.UintRange(0, 7).Draw(t, "flipBit"))
		corrupted := bytes.Clone(encoded)
		corrupted[flipIdx] ^= flipBit

		_, corruptErr := decodeRecord(corrupted)
		if corruptErr == nil || (!errors.Is(corruptErr, ErrCorrupt) && !errors.Is(corruptErr, ErrIncompatible)) {
			t.Fatalf("bit flip at byte %d (mask 0x%02x) was not rejected with ErrCorrupt/ErrIncompatible: err=%v", flipIdx, flipBit, corruptErr)
		}
		if _, _, scanOK := scanCanonicalRecord(bytes.NewReader(corrupted), int64(len(corrupted)), int64(len(corrupted)), nil, false); scanOK {
			t.Fatalf("scanCanonicalRecord accepted bit-flipped record at byte %d", flipIdx)
		}
	})
}

type modelEntry struct {
	seq          uint64
	env          Envelope
	encodedBytes int64
}

type walStateMachine struct {
	dir          string
	maxBytes     int64
	maxEntries   int
	store        *Store
	pending      map[string]modelEntry
	pendingBytes int64
	prepared     map[string]Generation
	nextSeq      uint64
	clock        time.Time
}

func rapidFileOps() fileOps {
	ops := realFileOps
	// Avoid 10k+ real disk fsync barriers across 100 rapid state-machine traces;
	// all directory/inode/link/lock/framing paths still execute against real files.
	ops.syncFile = func(*os.File) error { return nil }
	ops.syncDir = func(*os.File) error { return nil }
	return ops
}

func (m *walStateMachine) init(t *rapid.T, baseDir string) {
	m.dir = filepath.Join(baseDir, "wal")
	m.maxEntries = rapid.IntRange(2, 8).Draw(t, "maxEntries")
	m.maxBytes = rapid.Int64Range(1024, 16384).Draw(t, "maxBytes")
	m.pending = make(map[string]modelEntry)
	m.prepared = make(map[string]Generation)
	m.clock = time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)

	store, err := newStore(Options{Directory: m.dir, MaxBytes: m.maxBytes, MaxEntries: m.maxEntries}, rapidFileOps())
	if err != nil {
		t.Fatalf("newStore: %v", err)
	}
	m.store = store
}

func (m *walStateMachine) closeStore(t *rapid.T) {
	if m.store != nil {
		if err := m.store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		m.store = nil
	}
}

func (m *walStateMachine) Append(t *rapid.T) {
	tailnet := rapid.SampledFrom([]string{"tailnet-alpha", "tailnet-beta"}).Draw(t, "tailnet")
	source := rapid.SampledFrom([]string{"stream", "webhook"}).Draw(t, "source")
	signal := rapid.SampledFrom([]string{"flow", "audit"}).Draw(t, "signal")
	// Reuse existing bodies frequently to test idempotent duplicate appends.
	var body []byte
	if len(m.pending) > 0 && rapid.Bool().Draw(t, "duplicate") {
		keys := m.sortedPendingIDs()
		picked := m.pending[rapid.SampledFrom(keys).Draw(t, "existingID")]
		tailnet = picked.env.Tailnet
		source = picked.env.Source
		signal = picked.env.Signal
		body = bytes.Clone(picked.env.Body)
	} else {
		body = rapid.SliceOfN(rapid.Byte(), 0, 256).Draw(t, "body")
	}

	m.clock = m.clock.Add(time.Second)
	id, err := NewID(tailnet, source, signal, body)
	if err != nil {
		t.Fatalf("NewID: %v", err)
	}
	env := Envelope{
		ID:       id,
		Tailnet:  tailnet,
		Source:   source,
		Signal:   signal,
		Accepted: m.clock,
		Body:     body,
	}

	_, exists := m.pending[id]
	err = m.store.Append(context.Background(), env)
	if exists {
		if err != nil {
			t.Fatalf("duplicate Append(%s) failed: %v", id, err)
		}
		return
	}

	probe, encErr := encodeRecord(env, m.nextSeq+1)
	if encErr != nil {
		t.Fatalf("encodeRecord probe: %v", encErr)
	}
	size := int64(len(probe))
	wouldExceed := len(m.pending) >= m.maxEntries || size > m.maxBytes-m.pendingBytes
	if wouldExceed {
		if !errors.Is(err, ErrFull) {
			t.Fatalf("expected ErrFull (pending=%d/%d bytes=%d+%d/%d), got %v",
				len(m.pending), m.maxEntries, m.pendingBytes, size, m.maxBytes, err)
		}
		return
	}
	if err != nil {
		t.Fatalf("Append unexpected error: %v", err)
	}
	m.nextSeq++
	m.pending[id] = modelEntry{seq: m.nextSeq, env: env, encodedBytes: size}
	m.pendingBytes += size
}

func (m *walStateMachine) Commit(t *rapid.T) {
	if len(m.pending) == 0 {
		t.Skip("no pending entries")
	}
	id := rapid.SampledFrom(m.sortedPendingIDs()).Draw(t, "commitID")
	if err := m.store.Commit(context.Background(), id); err != nil {
		t.Fatalf("Commit(%s): %v", id, err)
	}
	entry := m.pending[id]
	delete(m.pending, id)
	m.pendingBytes -= entry.encodedBytes
	delete(m.prepared, id)
}

func (m *walStateMachine) Replay(t *rapid.T) {
	expected := m.orderedPending()
	failAt := rapid.IntRange(0, len(expected)).Draw(t, "failAt")
	sentinel := errors.New("handler-stop")

	var seen []string
	var committed []string
	err := m.store.Replay(context.Background(), func(_ context.Context, env Envelope) error {
		if len(seen) == failAt && failAt < len(expected) {
			return sentinel
		}
		idx := len(seen)
		if idx >= len(expected) {
			t.Fatalf("Replay yielded more entries than model (%d)", len(expected))
		}
		want := expected[idx]
		if env.ID != want.env.ID ||
			env.Tailnet != want.env.Tailnet ||
			env.Source != want.env.Source ||
			env.Signal != want.env.Signal ||
			!env.Accepted.Equal(want.env.Accepted) ||
			!bytes.Equal(env.Body, want.env.Body) {
			t.Fatalf("Replay[%d] mismatch: got %+v, want %+v", idx, env, want.env)
		}
		seen = append(seen, env.ID)
		return nil
	}, func(id string) {
		committed = append(committed, id)
	})

	if failAt < len(expected) {
		if !errors.Is(err, sentinel) {
			t.Fatalf("Replay expected sentinel error at %d, got %v", failAt, err)
		}
	} else if err != nil {
		t.Fatalf("Replay unexpected error: %v", err)
	}

	if len(committed) != len(seen) {
		t.Fatalf("committed observer count %d != seen %d", len(committed), len(seen))
	}
	for _, id := range committed {
		entry, ok := m.pending[id]
		if !ok {
			t.Fatalf("observer reported unknown id %s", id)
		}
		delete(m.pending, id)
		m.pendingBytes -= entry.encodedBytes
		delete(m.prepared, id)
	}
}

func (m *walStateMachine) PrepareAndCommitWindow(t *rapid.T) {
	held := make([]Generation, 0, len(m.prepared))
	for _, g := range m.prepared {
		held = append(held, g)
	}
	maxEntries := rapid.IntRange(1, m.maxEntries).Draw(t, "winMaxEntries")
	entries, err := m.store.PrepareWindow(context.Background(), WindowLimits{
		MaxEntries: maxEntries,
		MaxBytes:   m.maxBytes,
	}, held, nil)
	if err != nil {
		t.Fatalf("PrepareWindow: %v", err)
	}
	for _, pe := range entries {
		m.prepared[pe.Envelope.ID] = pe.Generation
	}
	if len(entries) > 0 && rapid.Bool().Draw(t, "commitPrepared") {
		pick := entries[rapid.IntRange(0, len(entries)-1).Draw(t, "pick")]
		outcome, err := m.store.CommitPrepared(context.Background(), pick.Generation)
		if err != nil {
			t.Fatalf("CommitPrepared: %v", err)
		}
		if outcome != PreparedRetired {
			t.Fatalf("CommitPrepared outcome = %v, want PreparedRetired", outcome)
		}
		if err := m.store.ReleasePrepared(pick.Generation); err != nil {
			t.Fatalf("ReleasePrepared: %v", err)
		}
		if entry, ok := m.pending[pick.Envelope.ID]; ok {
			delete(m.pending, pick.Envelope.ID)
			m.pendingBytes -= entry.encodedBytes
		}
		delete(m.prepared, pick.Envelope.ID)
	}
}

func (m *walStateMachine) ExpireBefore(t *rapid.T) {
	if len(m.pending) == 0 {
		t.Skip("no pending entries")
	}
	ordered := m.orderedPending()
	pick := ordered[rapid.IntRange(0, len(ordered)-1).Draw(t, "cutoffIdx")]
	cutoff := pick.env.Accepted.Add(time.Nanosecond)

	expired, err := m.store.ExpireBefore(context.Background(), cutoff, nil)
	if err != nil {
		t.Fatalf("ExpireBefore: %v", err)
	}
	var wantCount int
	for _, entry := range ordered {
		if _, isHeld := m.prepared[entry.env.ID]; isHeld {
			continue
		}
		if !entry.env.Accepted.Before(cutoff) {
			continue
		}
		delete(m.pending, entry.env.ID)
		m.pendingBytes -= entry.encodedBytes
		wantCount++
	}
	if len(expired) != wantCount {
		t.Fatalf("ExpireBefore retired %d entries, model expected %d", len(expired), wantCount)
	}
}

func (m *walStateMachine) CrashAndReopen(t *rapid.T) {
	m.closeStore(t)
	// Optionally plant an orphan staging file to exercise startup sweep.
	if rapid.Bool().Draw(t, "plantOrphan") {
		orphan := filepath.Join(m.dir, appendStagePrefix+strings.Repeat("f", stageRandomBytes*2)+stageSuffix)
		if err := os.WriteFile(orphan, []byte("partial-write"), 0o600); err != nil {
			t.Fatalf("plant orphan stage: %v", err)
		}
	}
	store, err := newStore(Options{Directory: m.dir, MaxBytes: m.maxBytes, MaxEntries: m.maxEntries}, rapidFileOps())
	if err != nil {
		t.Fatalf("reopen newStore: %v", err)
	}
	m.store = store
	// On reopen, Store.load() reconstructs nextEntry as max sequence among
	// surviving entries and completion markers (none survive here).
	m.nextSeq = 0
	for _, entry := range m.pending {
		m.nextSeq = max(m.nextSeq, entry.seq)
	}
	// Prepared tokens are process-local and cleared across crash/reopen.
	clear(m.prepared)
}

func (m *walStateMachine) Check(t *rapid.T) {
	h := m.store.Health()
	if h.Closed {
		t.Fatal("Health reports closed while store is open")
	}
	if h.PendingEntries != len(m.pending) {
		t.Fatalf("Health.PendingEntries = %d, model = %d", h.PendingEntries, len(m.pending))
	}
	if h.PendingBytes != m.pendingBytes {
		t.Fatalf("Health.PendingBytes = %d, model = %d", h.PendingBytes, m.pendingBytes)
	}
	if h.PendingEntries > h.MaxEntries || h.PendingBytes > h.MaxBytes {
		t.Fatalf("Health exceeded limits: %+v", h)
	}
	if h.OrphanStages != 0 || h.CompletionMarkers != 0 {
		t.Fatalf("Health has unexpected leftover artifacts: %+v", h)
	}
}

func (m *walStateMachine) sortedPendingIDs() []string {
	ids := make([]string, 0, len(m.pending))
	for id := range m.pending {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	return ids
}

func (m *walStateMachine) orderedPending() []modelEntry {
	out := make([]modelEntry, 0, len(m.pending))
	for _, e := range m.pending {
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].seq < out[j].seq })
	return out
}

func TestStoreCrashRecoveryStateMachine_Rapid(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		dir, err := os.MkdirTemp("", "ingresswal-rapid-*")
		if err != nil {
			rt.Fatalf("MkdirTemp: %v", err)
		}
		defer func() { _ = os.RemoveAll(dir) }()

		sm := &walStateMachine{}
		sm.init(rt, dir)
		defer sm.closeStore(rt)

		rt.Repeat(rapid.StateMachineActions(sm))
	})
}
