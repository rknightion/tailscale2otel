---
kind: guide
reader: operator
---

# Aperture tracing and model usage

With [Aperture delivery](configuration.md) and tracing enabled, each HTTP
attempt starts a server span. Find `POST /aperture-events` in Tempo. Use
`http.response.status_code` to distinguish a rejection from a successful
delivery. A retried delivery can return 204 again. Only the first accepted
completion in the replay window produces a usage log, which carries the
delivery's trace and span IDs. The receiver uses the configured remote
parent and sampling policies. An unsampled trace can have a log without
a matching exported span.

The HTTP duration measures webhook handling. The upstream model can have
finished long before a notification arrives. The ordinary
[Aperture hook](https://tailscale.com/docs/aperture/how-to/build-custom-webhook)
supplies no reliable inference timing.

## Break down requests by model

The request, token, cost and no-cost counters carry these labels. New providers,
models and clients appear on their first call.

| Label | Value |
| --- | --- |
| `gen_ai.provider.name`, `gen_ai.request.model` | As reported by the gateway. |
| `user_agent.name` | First product in the user agent, without its version. `example-cli/2.7.0` becomes `example-cli`. |
| `user.name` | Caller login or tag. Only with `aperture.caller_dimension: true`. |

`tailscale.aperture.model.requests` counts requests with a cost estimate by provider and model alone.
An absent or unusable value becomes `other` on its own label. Provider and model
names can have up to 128 bytes of printable text and client names up to 64 ASCII characters.

`aperture.combination_limit` caps the distinct combinations for the process. Once the configured
limit is reached, a new one becomes `other` on every enabled label while known ones keep counting, so
totals stay correct. Tokens have four types, so the default allows about 4,000 token
series. A restart clears the set.

To export only some identifiers, list them. Other values become `other` in metrics
and logs.

```yaml
aperture:
  enabled: true
  providers: [openai]
  models: [gpt-4o]
```

## Send timed generations to Grafana

Leave `aperture.agent_observability` off if a client SDK already sends
generations. Counting both copies would duplicate usage. Enable this
option only for a trusted sender that knows the operation, canonical
provider, model and actual start and end times. It also requires
`tracing.enabled: true`, the two allowlists and a trace destination that
accepts [Grafana Agent Observability over OTLP](https://grafana.com/docs/grafana-cloud/observe-and-act/agent-observability/get-started/opentelemetry/).
No extra database connection is needed.

The sender must add a top-level `inference` object to its **single**
completion delivery. This is an exporter extension. Stock Aperture
notifications still produce the usual usage metrics and logs. Sending a
second enriched copy with the same request ID can trigger replay suppression.

This example shows the payload shape for a timed completion. Substitute
the actual UTC timestamps and a unique request ID for each call.

```json
{
  "metadata": {
    "stage": "post_complete",
    "events": ["entire_request"],
    "request_id": "example-request",
    "provider": "openai",
    "model": "gpt-4o"
  },
  "estimated_cost": {"usage": {"input_tokens": 16, "output_tokens": 4}},
  "inference": {
    "operation": "chat",
    "started_at": "2026-01-01T12:00:00Z",
    "ended_at": "2026-01-01T12:00:01Z",
    "input_tokens": 16,
    "output_tokens": 4
  }
}
```

Use `chat`, `generate_content` or `text_completion`. Both timestamps must
be RFC 3339. The call must start within the previous 24 hours and finish
after its start and by the time the receiver accepts it. Optional counts
are nonnegative integers. Include cached tokens in the input and reasoning
tokens in the output. Omit a count if the provider's categories cannot
establish the inclusive total. The exporter never infers these fields from
potentially overlapping estimated cost categories.

For a sampled delivery with matching allowlists and valid timing, the
exporter starts a separate client trace linked to the delivery. Its span
name combines the operation and model, for example `chat gpt-4o`. Only
this span carries `agento11y.record=true`. The trace sampler still applies.
The span omits request IDs, session IDs, messages, tools and URLs. Missing
or invalid extension data suppresses the generation while preserving
normal accounting for a valid completion. Verify a single generation in
Grafana and compare its duration with the sender's timing before enabling
the integration more widely.
