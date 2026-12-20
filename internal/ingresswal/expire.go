package ingresswal

import (
	"context"
	"sort"
	"time"
)

// ExpiredEntry is the payload-free route of one entry retired by ExpireBefore,
// for loss accounting. It carries no body.
type ExpiredEntry struct {
	Tailnet      string
	Source       string
	Signal       string
	Accepted     time.Time
	EncodedBytes int64
}

// ExpireBefore retires, in oldest-first sequence order, every durable pending
// entry accepted before cutoff through the same durable completion path as a
// delivered entry, so it never replays again. It scans all eligible candidates
// rather than stopping at the first newer timestamp, so out-of-order
// caller-supplied Accepted timestamps cannot strand older durable entries.
// Non-durable in-process entries, entries already registered in this process's
// prepared window, and entries already completed are never touched; nor is an
// entry for which eligible (when non-nil) reports false, so a route the caller
// cannot account for keeps its existing fail-closed replay behavior. A zero
// cutoff retires nothing.
//
// This is deliberate data loss for work too old to be worth replaying (the
// WAL is a short-horizon buffer ahead of delivery, not a historical store);
// callers must account for every returned entry.
func (s *Store) ExpireBefore(
	ctx context.Context,
	cutoff time.Time,
	eligible func(tailnet, source, signal string) bool,
) ([]ExpiredEntry, error) {
	if cutoff.IsZero() {
		return nil, nil
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.replayMu.Lock()
	defer s.replayMu.Unlock()

	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil, ErrClosed
	}
	type candidate struct {
		id    string
		entry pendingEntry
	}
	candidates := make([]candidate, 0, len(s.pending))
	for id, entry := range s.pending {
		// A registered token can outlive Commit and a same-ID reappend.
		_, held := s.prepared[Generation{owner: s, id: id, sequence: entry.sequence}]
		if _, done := s.completed[id]; !entry.durable || done || held {
			continue
		}
		candidates = append(candidates, candidate{id: id, entry: entry})
	}
	s.mu.Unlock()
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].entry.sequence < candidates[j].entry.sequence })

	var expired []ExpiredEntry
	for _, c := range candidates {
		if err := ctx.Err(); err != nil {
			return expired, err
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			return expired, ErrClosed
		}
		current, ok := s.pending[c.id]
		_, done := s.completed[c.id]
		if !ok || !current.durable || current.sequence != c.entry.sequence || done {
			s.mu.Unlock()
			continue
		}
		meta, _, err := s.readRecordMeta(current.name, nil, false)
		s.mu.Unlock()
		if err != nil {
			return expired, err
		}
		if meta.ID != c.id || meta.Sequence != c.entry.sequence {
			return expired, newCorruptError("expiry entry identity mismatch")
		}
		if !meta.Accepted.Before(cutoff) {
			continue
		}
		if eligible != nil && !eligible(meta.Tailnet, meta.Source, meta.Signal) {
			continue
		}
		committed, err := s.commitGeneration(ctx, c.id, c.entry.sequence)
		if err != nil {
			return expired, err
		}
		if !committed {
			continue
		}
		expired = append(expired, ExpiredEntry{
			Tailnet:      meta.Tailnet,
			Source:       meta.Source,
			Signal:       meta.Signal,
			Accepted:     meta.Accepted,
			EncodedBytes: meta.EncodedBytes,
		})
	}
	return expired, nil
}
