---
kind: guide
reader: operator
---

# Aperture gateway metrics

Enable native gateway scraping by giving the exporter an exact HTTPS endpoint.

```yaml
aperture:
  metrics_url: https://gateway.example.com/metrics
```

With Helm, place this block under `config`. Leave the URL empty to disable the scrape.
The exporter needs reachability and an identity granted `read_metrics` by the gateway.
See the [Aperture configuration reference](https://tailscale.com/docs/aperture/configuration).
The scrape uses the source network identity with no HTTP credentials, proxies or redirects.
For a configured Tailscale DNS hostname, the exporter retries a system DNS failure via [MagicDNS](https://tailscale.com/docs/features/magicdns).
The TLS connection still verifies the gateway hostname against the system trust store.
The same transport is used for quota polling.

The collector reads Prometheus text once per minute with a ten-second timeout and a 1 MiB response limit.
Only the source families listed below are mapped. Every other family is ignored and counts only towards
the reported number of families and data points.
A histogram or summary counts as one data point per label set.
A failed scrape clears the gauge snapshots. A family that is missing or has the wrong type is omitted.

## Gateway signals

Names below follow `tailscale.aperture.gateway.`. The [metrics catalogue](metrics.md) lists units and attributes.

| Metrics | Contents |
| --- | --- |
| `inflight`, `users`, `unknown_models`, `storage`, `grants`, `connector.authorizations` | Gateway activity and inventory |
| `responses.lifetime`, `hook_calls.lifetime`, `failures.lifetime` | Outcomes. Responses also carry `gen_ai.request.model` |
| `response.duration`, `duration.lifetime_sum`, `duration.lifetime_count` | Model response and hook latency |
| `generation_tokens.lifetime`, `tokens.lifetime` | Token totals by type |
| `info`, `start_time` | Build version and instance start time |
| `capture.size`, `captured_requests.lifetime`, `header_rows_dropped.lifetime` | Captures and dropped header rows |
| `http.requests.lifetime`, `http.duration.lifetime_sum` | Requests and time by route template, method and status code |
| `chat.*`, `sandbox.*` | Chat and sandbox aggregates |
| `file_store.*`, `model_discovery_cache.size`, `announcement.users`, `pricing.*` | Files, discovery cache, announcements and pricing |

### Status classes

HTTP statuses are grouped as `2xx`, `3xx`, `4xx`, `429` and `5xx`. HTTP 429 is excluded from `4xx`.
Model responses also report `client_canceled`, `other_error` and `upstream_transport_error`.
Hook calls also report `timed_out`. Anything else is `other`.
A present status family supplies zero for absent HTTP bands, for each model.
Summing over model and status gives the gateway's total.

### Token totals

The gateway publishes two views. `generation_tokens.lifetime` is the persisted record: `input`,
`cache_read`, `output` and `reasoning` are disjoint, so their sum is the total.
`tokens.lifetime` counts request usage as `input`, `output` and `cache_read`, where `input` includes
cache reads and `output` includes reasoning. Do not add its types or add the two metrics together.

### Latency percentiles

`response.duration`, the pricing estimate histogram and the chat histograms keep the gateway's buckets.
They hold observations made between successful scrapes. The first successful scrape only records
baselines; a series first seen on a later scrape contributes its full distribution. After a successful
scrape, baselines for series absent for more than one hour are discarded. A gateway restart is detected
when a bucket falls, and the new distribution is taken as it stands.
The response buckets are 0.1, 1, 5 and 30 seconds, so p50 and p95 are approximate. A percentile above
30 seconds reads as 30.

### Totals and restarts

`*.lifetime` metrics and the lifetime duration pair are gauges holding the gateway's own counters. They can
fall when the gateway restarts, so they do not produce false rate spikes in the exporter.
With gateway v0.0.102, saving the gateway configuration also reset the HTTP counters, while `start_time`
and the model response counters carried on.
Divide a positive duration count into its sum for the lifetime mean.
HTTP request buckets are not forwarded.

## Label limits

Instance, node, domain name and pricing revision labels are dropped, as are the build commit and the full
upstream model ID. Model names are checked for length and characters, and at most 64 distinct names are kept
for the life of the exporter. Set `aperture.models` to export only the names you list. A route must look like a template, without query strings or identifiers, and at
most 100 are kept. Other label values are limited to 32 distinct short names each. Anything rejected
becomes `other`. No prompts, replies, tool arguments, user names or quota names are read into telemetry.
