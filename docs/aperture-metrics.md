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
It reports the number of metric families and data points in the latest successful scrape.
A histogram or summary counts as one data point per label set.
Raw metric names and labels are never promoted into exporter telemetry.
A failed scrape clears the aggregate snapshot.
Use the `aperturemetrics` scrape success and freshness alongside the counts.

## Gateway signals

The exporter maps verified native families into fixed gauges for in-flight requests,
active users, unknown model pricing and database and write-ahead log sizes.
Response and hook call totals are grouped as `2xx`, `3xx`, `4xx`, `429`, `5xx` or
`other`. HTTP 429 has its own band and is excluded from `4xx`.
A present status family supplies zero for any absent status band.
Failure totals distinguish authentication, routing, quota, SQLite lock and usage reporting failures.

Duration snapshots pair a sum in seconds with an observation count for each of
`llm` and `hook`. Divide the sum by a positive count for the gateway's lifetime mean.
The totals are gauges that reflect the gateway's current lifetime counters.
They can decrease when the gateway restarts or stops exporting part of a family.
A family that is missing or has the wrong type is omitted from that scrape.
Raw IDs, quota names, pricing revisions and model names are not exported.
