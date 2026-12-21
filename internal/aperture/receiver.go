// Package aperture accepts asynchronous Aperture completion notifications.
package aperture

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/dedup"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

// Only decode the fields used for admission, replay suppression and accounting.
// No incoming string is forwarded, including the provider and model.
type completion struct {
	Metadata struct {
		Stage     string    `json:"stage"`
		Events    []string  `json:"events"`
		RequestID string    `json:"request_id"`
		Cost      *estimate `json:"estimated_cost"`
	} `json:"metadata"`
	Cost *estimate `json:"estimated_cost"`
}

type estimate struct {
	Dollars *float64 `json:"dollars"`
	Usage   struct {
		Input     *int64 `json:"input_tokens"`
		Output    *int64 `json:"output_tokens"`
		Cached    *int64 `json:"cached_tokens"`
		Reasoning *int64 `json:"reasoning_tokens"`
	} `json:"usage"`
}

// New returns a process-wide receiver with its own bearer credential and replay window.
// admit(nil) checks availability. For a valid delivery admit runs the supplied
// accounting function synchronously if still active, or returns false.
func New(token string, emitter telemetry.Emitter, admit func(func()) bool) http.Handler {
	seen := dedup.New(4096)
	slots := make(chan struct{}, 16)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if token == "" || len(r.Header.Values("Authorization")) != 1 ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if !admit(nil) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				w.WriteHeader(http.StatusRequestEntityTooLarge)
			} else {
				w.WriteHeader(http.StatusBadRequest)
			}
			return
		}
		var event completion
		if json.Unmarshal(body, &event) != nil || !event.normalizeAndValidate() {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if !admit(func() {
			if seen.Add(event.Metadata.RequestID) {
				event.emit(emitter, time.Now())
			}
		}) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

// The webhook guide puts the estimate beside metadata, while the configuration
// reference nests it inside metadata. Reject competing estimates before dedup.
func (c *completion) normalizeAndValidate() bool {
	m := c.Metadata
	if m.Cost != nil {
		if c.Cost != nil {
			return false
		}
		c.Cost = m.Cost
	}
	if m.Stage != "post_complete" || len(m.Events) != 1 || m.Events[0] != "entire_request" ||
		strings.TrimSpace(m.RequestID) == "" || c.Cost == nil {
		return false
	}
	if d := c.Cost.Dollars; d != nil && *d < 0 {
		return false
	}
	for _, n := range c.tokens() {
		if n != nil && *n < 0 {
			return false
		}
	}
	return true
}

func (c completion) tokens() map[string]*int64 {
	u := c.Cost.Usage
	return map[string]*int64{"input": u.Input, "output": u.Output, "cached": u.Cached, "reasoning": u.Reasoning}
}

func (c completion) emit(e telemetry.Emitter, received time.Time) {
	attrs := telemetry.Attrs{}
	e.Counter(requests.Name, requests.Unit, requests.Description, 1, nil)
	for kind, n := range c.tokens() {
		if n != nil {
			attrs[kind+"_tokens"] = *n
			e.Counter(tokens.Name, tokens.Unit, tokens.Description, float64(*n), telemetry.Attrs{"token_type": kind})
		}
	}
	if d := c.Cost.Dollars; d != nil {
		attrs["estimated_dollars"] = *d
		e.Counter(cost.Name, cost.Unit, cost.Description, *d, nil)
	}
	e.LogEvent(telemetry.Event{
		Name: completed.Name, Body: "Aperture request completed", Severity: telemetry.SeverityInfo,
		Timestamp: received, Attrs: attrs,
	})
}
