package aperture

import (
	"context"
	"encoding/json"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// inference is an optional extension supplied by a trusted adapter. A normal
// Aperture completion has no model timing or operation information.
type inference struct {
	Operation string    `json:"operation"`
	Started   time.Time `json:"started_at"`
	Ended     time.Time `json:"ended_at"`
	Input     *int64    `json:"input_tokens"`
	Output    *int64    `json:"output_tokens"`
}

// observeInference starts a generation span for a provider and model that both
// matched a configured allowlist.
func observeInference(ctx context.Context, raw json.RawMessage, d dimensions, opts Options, received time.Time) {
	parent := trace.SpanContextFromContext(ctx)
	if !opts.AgentObservability || len(opts.Providers) == 0 || len(opts.Models) == 0 ||
		d.provider == other || d.model == other || !parent.IsSampled() || len(raw) == 0 {
		return
	}
	var call inference
	if json.Unmarshal(raw, &call) != nil || !call.valid(received) {
		return
	}

	attrs := []attribute.KeyValue{
		attribute.Bool("agento11y.record", true),
		attribute.String("gen_ai.operation.name", call.Operation),
		attribute.String(attrProvider, d.provider),
		attribute.String(attrModel, d.model),
	}
	// The webhook's token categories can overlap. Only the adapter can attest
	// that its counts meet the GenAI inclusive token definitions.
	if call.Input != nil {
		attrs = append(attrs, attribute.Int64("gen_ai.usage.input_tokens", *call.Input))
	}
	if call.Output != nil {
		attrs = append(attrs, attribute.Int64("gen_ai.usage.output_tokens", *call.Output))
	}

	// Inference predates delivery. Link their traces without making the earlier
	// client operation a child of an HTTP request which began after it ended.
	_, span := opts.Tracer.Start(ctx, call.Operation+" "+d.model,
		trace.WithNewRoot(), trace.WithLinks(trace.Link{SpanContext: parent}),
		trace.WithSpanKind(trace.SpanKindClient), trace.WithTimestamp(call.Started), trace.WithAttributes(attrs...))
	span.End(trace.WithTimestamp(call.Ended))
}

func (call inference) valid(received time.Time) bool {
	switch call.Operation {
	case "chat", "generate_content", "text_completion":
	default:
		return false
	}
	return !call.Started.Before(received.Add(-24*time.Hour)) && call.Started.Before(call.Ended) &&
		!call.Ended.After(received) && (call.Input == nil || *call.Input >= 0) && (call.Output == nil || *call.Output >= 0)
}
