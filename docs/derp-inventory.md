# Assessing DERP inventory changes

The public DERP map can put a change in device latency in context. This assessment
covers a test-only prototype for detecting changes in the public map and matching
them to the exporter’s existing device observations.

## Which map to use

Tailscale publishes its official default map as an anonymous JSON download. The map
keys regions by `RegionID`, with separate name, code and optional city coordinates.
A stable ID can cover a move. Tailscale announced that its India region moved from
Bengaluru to Mumbai on 5 November 2026 and kept ID 6. It announced the retirement of
Honolulu, ID 24, on 25 November 2026. [Tailscale DERP reference](https://tailscale.com/docs/reference/derp-servers#customize-your-derp-map) ·
[Public map](https://controlplane.tailscale.com/derpmap/default) ·
[Map schema](https://github.com/tailscale/tailscale/blob/main/tailcfg/derpmap.go) ·
[Relocation announcement](https://tailscale.com/changelog/#2026-11-05-service) ·
[Retirement announcement](https://tailscale.com/changelog/#2026-11-25-service)

One public read on 20 December 2026 returned 15,523 body bytes for 27 regions and 93
relay nodes. Start with one request every 24 hours per enabled exporter process,
shared across tailnets, with a five-second timeout and a 256 KiB body cap. At that
observed size, steady-state polling would transfer about 0.47 MB of response bodies
per process per 30 days. A daily schedule normally discovers additions and changes
within 24 hours and confirms removals within 48 hours. Startup, failures and
upstream publication lag can widen those windows.

Use the public map for public inventory. Enable correlation only for a Tailscale
tailnet known to use the default inventory. Tailscale can add or suppress regions
through policy and retain a last-known map on clients. Headscale can combine
external maps, local files and its embedded DERP server, or remove the public
inventory entirely. A custom-tailnet comparison needs an explicitly supplied
effective map for that scope. [Tailscale custom maps and availability](https://tailscale.com/docs/reference/derp-servers#customize-your-derp-map) ·
[Headscale DERP configuration](https://headscale.net/stable/ref/derp/)

## What comparisons can show

The [rich devices API](https://github.com/rknightion/tailscale2otel/blob/main/internal/tsapi/devices.go)
reads `GET /devices?fields=all`. In the vendored schema, `clientConnectivity.latency`
reports a latency in milliseconds and a preferred flag per region name. The
[devices collector](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/devices)
emits region rollups in seconds and counts. Its region series distinguish names,
so a rename can split the same region’s time series. Flow-rollup records can carry
numeric DERP region IDs and describe relayed traffic. Keep these observations
distinct when diagnosing a latency shift. [Vendored API schema](https://github.com/rknightion/tailscale2otel/blob/main/spec/tailscale-api.json)

The synthetic replay exercises the rich devices API and the real collector’s
OpenTelemetry metric output. The move keeps one region ID across two names.
The emitted minimum goes from 12 ms to 30 ms with two reporting devices on both
polls. The preferred count goes from one to zero. An independent region still
has one device reporting after its retirement. Both samples for the moved region
can be compared descriptively once their names resolve uniquely to the same ID.
Assess map adoption, the relay in use and the cause of a shift with independent
observations. Even equal counts can come from different devices,
and a minimum can move when just one device joins or leaves the reporting set.

Retain previous names for unambiguous matches. Leave unmatched names or names
claimed by multiple IDs unresolved. When one poll contains old and new names for
the same ID, the existing rollups cannot tell whether the same devices contributed
to both. Keep the series separate and withhold a combined comparison. Keep
reports for a retired region visible as such. A new inventory entry with no device
report has missing latency data.

## Refresh behaviour

The first valid map establishes the baseline. Later maps compare membership by ID
and track name, code and city-coordinate changes separately. The replay ignores
wire ordering and can detect a coordinate change under an unchanged name, code
and ID. A coordinate comparison needs a complete pair in both observations.
Coordinate changes may reflect corrections to city metadata. Endpoint-only
changes, outages and client path choice are outside this comparison.

Treat the first omission as provisional. Confirm it on a second valid map
showing the region absent. A valid map containing the region again clears the
pending omission. A fetch error, empty map or malformed response preserves the
last accepted state and never advances confirmation. Successful observations
can bracket a failure. Two consistent, valid but incomplete upstream snapshots
can still look like a retirement. Label the event as a confirmed absence from
the public map and show when the map was last refreshed.

## Implementation work

1. Add an opt-in public inventory poller with a fixed anonymous URL, independent of
   device collection. Limit delivery to the elected collector where high
   availability is enabled. Reuse the last good map on failures, surface
   freshness and bounded error categories, and cap and persist baseline and
   alias history where restart continuity is needed. Replay transport, restart
   and repeated-omission behaviour with a fake upstream.
2. Gate fleet correlation by known effective map scope. Register bounded
   OpenTelemetry change events carrying the public region ID, change kind and
   changed fields, plus map freshness. Keep hostnames, endpoint addresses,
   coordinates, raw maps and device identifiers out of new telemetry. Keep
   public names and codes in event details only if needed. For any new per-region
   metrics, budget the series by stable public region ID and cap the inventory
   and lifetime alias set. Preserve the existing name-labelled metric series.
   Prove private maps and ambiguous or overlapping aliases cannot produce false
   matches or device counts. [Prometheus label guidance](https://prometheus.io/docs/practices/instrumentation/#do-not-overuse-labels) ·
   [OpenTelemetry cardinality limits](https://opentelemetry.io/docs/specs/otel/metrics/sdk/#cardinality-limits)
3. Generate a Grafana v2 network dashboard view with public-map events from OTLP
   logs, using a Loki annotation query if the log data source is configured.
   Keep change fields out of Loki index labels. Show freshness, minimum latency,
   reporting-device counts and preferred counts together so you can compare
   equivalent time windows. Distinguish absent, retired and unresolved data.
   Verify the generated dashboard and a local OTLP replay before publication
   through the repository’s Grafana Git Sync workflow. [Loki annotations](https://grafana.com/docs/grafana/latest/datasources/loki/annotations/) ·
   [Loki label guidance](https://grafana.com/docs/loki/latest/get-started/labels/) ·
   [Grafana v2 annotation schema](https://grafana.com/docs/grafana/latest/as-code/observability-as-code/schema-v2/annotations-schema/)

Follow-up delivery is tracked from [#1518 (DERP region change and connectivity assessment)](https://github.com/rknightion/tailscale2otel/issues/1518).
The [prototype tests](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/devices/derp_inventory_test.go)
replay synthetic maps against loopback HTTP and make no tenant or backend calls.
The prototype keeps state in memory. Delivery still needs proof of restart
continuity, effective-map discovery, production scheduling and the Grafana query.
