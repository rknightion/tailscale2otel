---
kind: guide
reader: operator
---

# Monitoring public DERP inventory

Enable [public relay inventory](configuration.md#public_derp-public-relay-inventory)
to see map age, refresh status and changes under
**Exporter health > Runtime & capacity > Runtime > Public DERP inventory**.
The first successful refresh establishes a silent baseline. Expand a change
in Grafana to see its region ID, kind and changed fields. A public map
change alone cannot establish a change in the relays your devices use.

The active exporter rejects redirects, responses over 256 KiB and maps with
more than 256 regions. The request times out after five seconds. On failure,
check the error category in the process log. Map age keeps growing until the
next successful refresh. A missing age series with a failed refresh means the
exporter has no successful timestamp yet.

The exporter keeps up to four earlier names per region while tracking it.
The baseline and pending omissions use `checkpoint.evidence_store` with
the configured checkpoint file. Use a persistent writable volume for
restart continuity. Memory storage or a fallback to memory starts afresh
after each restart. With `checkpoint.store: kubernetes`, the active replica
uses a shared checkpoint shard so the next leader can resume.

## Compare inventory changes with latency

Open **Tailnet > Network & service telemetry > DERP regions**. The tab appears
when the devices collector reports region rollups. Keep
[`cardinality.derp_region_rollup`](configuration.md#top-level-cardinality-keys) enabled.
Each region has a minimum-latency series and a reporting-device count.
Select a single tailnet and check both series around the time of a change.

In the dashboard annotation controls, turn on **Public DERP map changes**.
The overlay uses the selected Loki data source and shows the time the
exporter observed each change, the region ID, and any changed fields. The
events apply across tailnet selections. Widen the dashboard time range if
the event predates the visible interval. If the marker is missing, check
that the same Loki data source shows **Public DERP inventory changes** on
the exporter health dashboard in the same time range.
[Grafana Loki annotations](https://grafana.com/docs/grafana/latest/datasources/loki/annotations/)

For [verified default maps](#matching-device-reports), compare the same
**ID** series before and after each event. Only active matches form an ID
series. A rename can keep that series continuous. An overlap, ambiguous
name or retirement leaves a gap in the comparison. The tab shows those
reports separately by name and match state. Tailnets without matching
keep their ordinary name series. Public events alone cannot establish
the cause of a latency change or identify a private relay.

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
relay nodes. The exporter makes one request every 24 hours per active process,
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

## Matching device reports

If you have verified that a tailnet uses the public default map, list its
exact configured name from `tailscale.tailnet` or `tailnets[].name`. For
the default tailnet placeholder, use the quoted value `"-"` only if you
have verified the account's default tailnet. Check this again when changing
credentials. There is no wildcard or automatic policy detection.

```yaml
public_derp:
  enabled: true
  default_map_tailnets: ["example.com"]
```

Keep the devices collector and `cardinality.derp_region_rollup` enabled.
Leave custom maps out of the list. Headscale, unlisted tailnets and polls
before a successful refresh or after a failed refresh keep name-only rollups.

The three `tailscale.derp.region.*` gauges keep the reported name and values.
When matching is enabled, `tailscale.derp.match` describes each report.
Only unique matches carry `tailscale.derp.region_id`.

| Match | Meaning |
| --- | --- |
| `active` | One reported name for this current ID, including a retained earlier name. |
| `overlap` | More than one name for this active ID in the poll. Keep counts separate. |
| `pending` | The ID was absent from one valid map. |
| `retired` | The device still reports an ID absent from two consecutive valid maps. |
| `ambiguous` | Multiple IDs claim this exact name. |
| `unknown` | No retained name matches. |

For comparisons, filter on `tailscale_derp_match="active"` and group by
tailnet and `tailscale_derp_region_id`. Each ID keeps its four most recent
distinct earlier names. Retired IDs stay in the checkpoint for up to seven
successful refreshes including confirmation, with a limit of 256 retired IDs.
Expired names lose their historical association. A reappearing ID becomes
active again.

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

The [synthetic device replay](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/devices/derp_inventory_test.go)
illustrates the limits of matching device reports to public regions. The
inventory monitor leaves device latency and preferred counts unchanged.
