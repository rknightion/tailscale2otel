package annotations

import "github.com/rknightion/tailscale2otel/v6/internal/telemetry"

// AddHistogram preserves the optional aggregate sink when annotations are enabled.
func (e *teeEmitter) AddHistogram(d telemetry.HistogramDelta) bool {
	sink, ok := e.Emitter.(telemetry.HistogramSink)
	return ok && sink.AddHistogram(d)
}
