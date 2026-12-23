// Package aperture accepts asynchronous Aperture completion notifications.
package aperture

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/rknightion/tailscale2otel/v6/internal/dedup"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

// Only decode the fields used for admission, replay suppression and accounting.
// Optional dimensions and timings never affect admission of the core payload.
type completion struct {
	Metadata struct {
		Stage     string          `json:"stage"`
		Events    []string        `json:"events"`
		RequestID string          `json:"request_id"`
		Provider  json.RawMessage `json:"provider"`
		Model     json.RawMessage `json:"model"`
		Cost      *estimate       `json:"estimated_cost"`
	} `json:"metadata"`
	Inference json.RawMessage `json:"inference"`
	Cost      *estimate       `json:"estimated_cost"`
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

var durationBounds = []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Options binds the owning process tracer and optional exact-match allowlists.
type Options struct {
	Tracer             trace.Tracer
	RemoteParent       string
	Providers, Models  []string
	AgentObservability bool
}

// New returns a process-wide receiver with its own bearer credential and replay window.
// admit(nil) checks availability. For a valid delivery admit runs the supplied
// accounting function synchronously if still active, or returns false.
// A nil onIngest turns off receiver diagnostics without disabling usage accounting.
func New(token string, emitter telemetry.Emitter, admit func(func()) bool, onIngest func(source, signal string, records, bytes int), opts Options) http.Handler {
	if opts.Tracer == nil {
		opts.Tracer = noop.NewTracerProvider().Tracer("aperture")
	}
	seen := dedup.New(4096)
	slots := make(chan struct{}, 16)
	var receiptMu sync.Mutex
	if onIngest != nil {
		// Make a configured but idle endpoint visible before the first delivery.
		emitter.UpDownCounter(inflight.Name, inflight.Unit, inflight.Description, 0, nil)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, span := telemetry.StartHTTPReceiver(r, "/aperture-events", "aperture", opts.Tracer, opts.RemoteParent)
		defer span.End()
		if onIngest != nil {
			start := time.Now()
			emitter.UpDownCounter(inflight.Name, inflight.Unit, inflight.Description, 1, nil)
			defer func() {
				emitter.UpDownCounter(inflight.Name, inflight.Unit, inflight.Description, -1, nil)
				emitter.HistogramCtx(ctx, duration.Name, duration.Unit, duration.Description, time.Since(start).Seconds(), durationBounds, nil)
			}()
		}
		reject := func(code int, reason string) {
			if onIngest != nil {
				emitter.Counter(rejected.Name, rejected.Unit, rejected.Description, 1, telemetry.Attrs{semconv.AttrReason: reason})
			}
			telemetry.SetHTTPServerStatus(span, code)
			w.WriteHeader(code)
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			reject(http.StatusMethodNotAllowed, "method")
			return
		}
		if token == "" || len(r.Header.Values("Authorization")) != 1 ||
			subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			reject(http.StatusUnauthorized, "unauthorized")
			return
		}
		if !admit(nil) {
			reject(http.StatusServiceUnavailable, "inactive")
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			reject(http.StatusTooManyRequests, "busy")
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 64<<10))
		if err != nil {
			var maxErr *http.MaxBytesError
			if errors.As(err, &maxErr) {
				reject(http.StatusRequestEntityTooLarge, "too_large")
			} else {
				reject(http.StatusBadRequest, "read_error")
			}
			return
		}
		var event completion
		if json.Unmarshal(body, &event) != nil || !event.normalizeAndValidate() {
			reject(http.StatusBadRequest, "invalid_body")
			return
		}
		if !admit(func() {
			if !seen.Add(event.Metadata.RequestID) {
				if onIngest != nil {
					emitter.Counter(duplicates.Name, duplicates.Unit, duplicates.Description, 1, nil)
				}
				return
			}
			if onIngest == nil {
				event.emit(ctx, emitter, opts, time.Now())
				return
			}
			// Serialize the timestamp and its publication so simultaneous deliveries
			// cannot move the gauge backwards. The payload has no upstream event time.
			receiptMu.Lock()
			received := time.Now()
			emitter.GaugeSnapshot(lastReceived.Name, lastReceived.Unit, lastReceived.Description,
				[]telemetry.GaugePoint{{Value: float64(received.Unix())}})
			receiptMu.Unlock()
			onIngest(semconv.IngestSourceAperture, semconv.IngestSignalCompletion, 1, len(body))
			event.emit(ctx, emitter, opts, received)
		}) {
			reject(http.StatusServiceUnavailable, "inactive")
			return
		}
		telemetry.SetHTTPServerStatus(span, http.StatusNoContent)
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

func (c completion) emit(ctx context.Context, e telemetry.Emitter, opts Options, received time.Time) {
	c.observeModel(ctx, e, opts, received)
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
	e.LogEventCtx(ctx, telemetry.Event{
		Name: completed.Name, Body: "Aperture request completed", Severity: telemetry.SeverityInfo,
		Timestamp: received, ObservedTimestamp: received, Attrs: attrs,
	})
}
