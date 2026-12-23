package collector

import "time"

// ExpiryLogGate tracks expiry warnings for entities within a collector's warning
// window. Its zero value is ready to use. The owning collector serializes access.
type ExpiryLogGate[K comparable] struct {
	states map[K]expiryLogEntry
}

type expiryLogEntry struct {
	expiresAt   time.Time
	lastEmitted time.Time
}

// Due reports whether to warn for an eligible entity. Always and off bypass
// state; all other modes warn on entry, expiry changes and 24-hour reminders.
func (g *ExpiryLogGate[K]) Due(mode string, id K, expiresAt, now time.Time) bool {
	switch mode {
	case "always":
		return true
	case "off":
		return false
	}

	state, seen := g.states[id]
	due := !seen || !state.expiresAt.Equal(expiresAt) || now.Sub(state.lastEmitted) >= 24*time.Hour
	state.expiresAt = expiresAt
	if due {
		state.lastEmitted = now
	}
	if g.states == nil {
		g.states = make(map[K]expiryLogEntry)
	}
	g.states[id] = state
	return due
}

// Retain forgets entities outside the warning window after a complete observation.
func (g *ExpiryLogGate[K]) Retain(current map[K]struct{}) {
	for id := range g.states {
		if _, ok := current[id]; !ok {
			delete(g.states, id)
		}
	}
}
