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
