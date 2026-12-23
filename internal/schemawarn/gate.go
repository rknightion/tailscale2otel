// Package schemawarn suppresses repeated warnings for unknown audit schema values.
package schemawarn

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"sync"
	"time"
)

const (
	warningLimit  = 128
	warningWindow = 24 * time.Hour
)

// Gate limits schema warnings to 128 distinct (field, value) pairs per 24-hour
// window. Its zero value is ready to use. Keep one Gate per processor; it is
// safe for concurrent use and must not be copied after first use.
type Gate struct {
	mu    sync.Mutex
	start time.Time
	seen  map[string]struct{}
}

// Warn logs the caller's message and a short digest, never the raw value.
// A nil logger disables warnings without starting or advancing the window.
func (g *Gate) Warn(logger *slog.Logger, now func() time.Time, message, field, value string) {
	if logger == nil || !g.admit(field+"\x00"+value, now()) {
		return
	}
	sum := sha256.Sum256([]byte(value))
	logger.Warn(message, "field", field, "digest", hex.EncodeToString(sum[:6]))
}

func (g *Gate) admit(key string, now time.Time) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.seen == nil {
		g.seen = make(map[string]struct{})
		g.start = now
	} else if !now.Before(g.start.Add(warningWindow)) {
		clear(g.seen)
		g.start = now
	}
	if len(g.seen) >= warningLimit {
		return false
	}
	if _, seen := g.seen[key]; seen {
		return false
	}
	g.seen[key] = struct{}{}
	return true
}
