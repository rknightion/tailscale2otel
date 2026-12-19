# internal/telemetry (+ semconv, metricdoc, catalog)

OTLP/OTel SDK facade and code-as-documentation catalog (`internal/archtest` + `depguard` enforce
that OTLP/SDK packages stay confined here). Always pass `name`/`unit`/`desc` from `metricdoc`
descriptors; Weaver generates `internal/telemetry/semconv` and `docs/telemetry.md` from
`telemetry/registry` (`just semconv-check` + `TestWeaverSemconvMatchesCatalogAndAttrs`).

## ProviderSet

`app.New` always constructs a `ProviderSet` with one **process** provider (no `tailscale.tailnet`)
plus one **tailnet** provider per tailnet stamping `tailscale.tailnet` as a per-signal const
attribute (`constLabelAttrs`), even for single-tailnet deployments. `provider: headscale` shares
the process provider directly.

- **`InstanceID` must be unique per tailnet:** Grafana Cloud maps non-`service_*` resource
  attributes to `target_info`, so shared `service.instance.id` values collide.
- `PromGatherer()` returns `mergedGatherer` (not bare `prometheus.Gatherers`) to deduplicate
  `target_info`, and returns nil when the Prometheus reader is off.
- `Shutdown` shuts providers and pipelines concurrently under one shared deadline.

## Metrics Resource and `build_info`

Grafana Cloud promotes the entire `service.*` resource namespace to every metric series label.
**Never put build/deploy-varying values on the metrics Resource** (old and new series transiently
coexist on redeploy, doubling sums).

- `buildResource(ctx, opts, signal)` builds three signal-specific resources: `resourceMetrics`
  omits `service.version` (#187) and keeps static OS/SDK/process detectors (for `target_info`);
  `resourceTraces` keeps `service.version` (accepted for Tempo RED canarying) and those detectors;
  `resourceLogs` keeps `service.version`, enrichment and `host.name` (subject to the hostnames
  PII gate) but omits static OS/SDK/process detectors so high-volume flow logs do not repeat
  boilerplate structured metadata on every record.
- Version lives on `tailscale2otel.build_info` under key `version` (not `service.version`); join
  with `group_left` **on `job`, not `instance`** because `build_info` is on the process provider.
- Keep `reservedPromotedLabels` (`resource.go`) aligned with the metrics resource (excluding
  `service_version`) so colliding datapoint labels are dropped instead of triggering
  `otlp_parse_error`.

## Naming, cardinality and gauges

- `metricdoc.PromName()` uses `otlptranslator` (`UnderscoreEscapingWithSuffixes`): existing suffix
  tokens are not duplicated and mid-name `total`/`ratio` moves to the end. `*_seconds` expiry and
  last-seen gauges store absolute epoch timestamps (dashboards subtract `time()`).
- `CardinalityTracker`: preserve self-exclusion for `tailscale2otel.series.*` (avoids recursion)
  and the `defaultSeriesCap` pin. `Snapshot()` is nil until the first `Report`.
- Churning gauges must use `GaugeSnapshot` / `GaugeSnapshotBuilder` so cumulative exports clear
  stale series (`internal/collector/gaugeguard_test.go` enforces this; nodemetrics passthrough is
  the sole exception).
- Call `telemetrytest.AssertCatalogAttrs` in package `catalog_test.go` when adding signals.
