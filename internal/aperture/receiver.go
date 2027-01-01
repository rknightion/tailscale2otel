// Package aperture accepts asynchronous Aperture completion notifications.
package aperture

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/rknightion/tailscale2otel/v6/internal/dedup"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

var durationBounds = []float64{0.001, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Options binds the owning process tracer and the usage dimensions.
type Options struct {
	Tracer       trace.Tracer
	RemoteParent string
	// Providers and Models restrict their dimension to exact values. Empty
	// accepts every reported value.
	Providers, Models  []string
	AgentObservability bool
	// CallerDimension adds the caller's login to the usage counters.
	CallerDimension bool
	// CombinationLimit caps the distinct label combinations for the process.
	CombinationLimit int
}

// New returns a process-wide receiver with its own bearer credential and replay window.
// admit(nil) checks availability. For a valid delivery admit runs the supplied
// accounting function synchronously if still active, or returns false.
// A nil onIngest turns off receiver diagnostics without disabling usage accounting.
func New(token string, emitter telemetry.Emitter, admit func(func()) bool, onIngest func(source, signal string, records, bytes int), opts Options) http.Handler {
	if opts.Tracer == nil {
		opts.Tracer = noop.NewTracerProvider().Tracer("aperture")
	}
	usage := &accounting{
		emitter: emitter, opts: opts,
		combinations: map[dimensions]struct{}{}, quotas: map[string]quotaBucket{},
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
		if json.Unmarshal(body, &event) != nil {
			reject(http.StatusBadRequest, "invalid_json")
			return
		}
		if reason := event.admit(); reason != "" {
			reject(http.StatusBadRequest, reason)
			return
		}
		// A no-cost delivery reserves its request ID separately, so it can never
		// suppress the spend of a priced delivery for the same request.
		replayKey := event.Metadata.value.RequestID.value
		if !event.Cost.ok {
			replayKey = "no cost\x00" + replayKey
		}
		if !admit(func() {
			if !seen.Add(replayKey) {
				if onIngest != nil {
					emitter.Counter(duplicates.Name, duplicates.Unit, duplicates.Description, 1, nil)
				}
				return
			}
			if onIngest == nil {
				usage.record(ctx, &event, time.Now())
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
			usage.record(ctx, &event, received)
		}) {
			reject(http.StatusServiceUnavailable, "inactive")
			return
		}
		telemetry.SetHTTPServerStatus(span, http.StatusNoContent)
		w.WriteHeader(http.StatusNoContent)
	})
}
