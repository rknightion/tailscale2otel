# Registration-time posture assignments on auth keys

Tailscale's published key-list schema includes custom posture assignments. The exporter can
measure assignments reported on the auth keys returned by that list. This assessment describes
candidate telemetry. Live response coverage is still unverified.

## Read contract

The 20 December 2026 public OpenAPI document describes
`GET /api/v2/tailnet/{tailnet}/keys?all=true` as `listTailnetKeys`. Its HTTP 200 response
links `keys.items` through `Key` and `KeyCapabilities` to
`capabilities.devices.create.nodeAttributes`. This optional object maps `custom:` attribute
names to strings, integers or booleans, with a documented maximum of 100 entries per key.
The public list example omits the field. The snapshot of the schema in
[`spec/tailscale-api.json`](https://github.com/rknightion/tailscale2otel/blob/main/spec/tailscale-api.json)
also lacks the field. The current public schema establishes response eligibility and leaves
the conditions for population unspecified.
[Published Tailscale OpenAPI schema](https://api.tailscale.com/api/v2?outputOpenapiSchema=true)

The operation documents `auth_keys:read` for machine auth keys. Other listed credential
families have their own read scopes. The write scope `devices:posture_attributes` applies
when creating an auth key with assignments. The candidate uses the existing `all=true` list
request, which the exporter sends through `tsapi.Client.KeysRich` and its bounded JSON decoder.
[Tailscale trust credential scopes](https://tailscale.com/docs/reference/trust-credentials#scopes),
[Current key client](https://github.com/rknightion/tailscale2otel/blob/main/internal/tsapi/keys.go)

These are assignments intended for devices registered with an auth key. Effective device
posture also includes other sources, and the list covers active keys visible to the caller.
Coverage for consumed keys, other registration flows and the posture of registered devices
remains unknown. The Headscale provider has a separate
pre-auth key model with no equivalent field in the adapter.
[Tailscale posture attributes](https://tailscale.com/docs/features/device-posture/postures-and-attributes),
[Tailscale OAuth device provisioning](https://tailscale.com/docs/features/oauth-apps/device-provisioning),
[Headscale adapter](https://github.com/rknightion/tailscale2otel/blob/main/internal/hsapi/adapt.go)

## Presence and coverage

| Observation | Interpretation |
| --- | --- |
| List forbidden, unavailable or failed | No valid snapshot for this poll. Use the list operation's availability signal. |
| Auth key with no map, a missing parent, or `null` | Assignment status unknown. The response cannot distinguish selective omission from a provider or API version that does not support the field. |
| Auth key with a map of an unexpected shape | Assignment status unknown. Keep the other key inventory data. |
| Auth key with `{}` | The API reported zero assignments. |
| Auth key with a populated map | The API reported assignments. The number of entries is the assignment count. |

Use explicit `keyType: auth` for this population. Keep three aggregate gauges for each valid
Tailscale snapshot. Count returned auth keys, auth keys with a reported map, and auth keys with
a non-empty map. Reporting coverage is reported divided by returned. Assignment coverage is
non-empty divided by reported. Leave a ratio undefined when its denominator is zero. For example,
12 returned keys with 3 reported maps, of which 2 are populated, give 25% reporting coverage and
67% assignment coverage among reporting keys, rounded to whole percentages. If 12 are returned
and all omit the field, reporting coverage is 0% and assignment coverage is unknown. Show both
ratios alongside the underlying counts. Publish known zeros on successful snapshots. Preserve
missing data in the query and display for an undefined ratio or unavailable snapshot.
[Prometheus instrumentation practices](https://prometheus.io/docs/practices/instrumentation/),
[PromQL operators and vector filtering](https://prometheus.io/docs/prometheus/latest/querying/operators/)

Start with the aggregates. A later per-key count can help investigate a coverage gap when
`cardinality.per_entity.key` permits the additional series. Emit one gauge per reported key
with an eligible inventory ID, including zero for an explicit empty map. Use the existing
key-ID privacy controls and omit descriptions, owners and tags from this series. Keep the
counts independent of the per-key setting. The snapshot must retire per-key series when the
map is no longer reported or the key disappears.
[Prometheus label cardinality guidance](https://prometheus.io/docs/practices/instrumentation/),
[OpenTelemetry data minimisation](https://opentelemetry.io/docs/security/handling-sensitive-data/)

## Observed changes

Compare typed maps by key ID across successive successful lists. Ignore JSON member order.
An explicit clear, a new name replacing an old one, or a typed value replacement can change
the map while the list remains healthy. Comparing only the entry count misses same-count
replacements. Use the first known observation as a baseline and discard it when the key
disappears or its map becomes unknown. A failed list leaves the prior successful baseline
available for comparison. Polling can miss changes between observations and cannot establish
when an assignment was edited. A process restart starts a new baseline.

Emit one named OpenTelemetry log event per poll that detects a change, with the observation
time and the count of changed keys. Keep comparison state bounded to the last successful
snapshot in memory. Exclude assignment names, values, fingerprints and key material from
logs, metrics, traces, labels, errors and persisted state. The event also needs no key ID.
[OpenTelemetry logs data model](https://opentelemetry.io/docs/specs/otel/logs/data-model/),
[OpenTelemetry data minimisation](https://opentelemetry.io/docs/security/handling-sensitive-data/),
[Loki label cardinality](https://grafana.com/docs/loki/latest/get-started/labels/cardinality/)

## Evidence and follow-up

The [synthetic HTTP prototype](https://github.com/rknightion/tailscale2otel/blob/main/internal/tsapi/key_assignments_test.go)
exercises the production key-list URL and bounded decoder. The existing `KeysRich` method
reads the mixed inventory fixture. A test-only decoder reads the candidate field from the
same endpoint. The checks cover omitted parents and fields, explicit null and empty maps,
populated typed maps, a wrong shape, non-auth records, and a forbidden list. Change checks
cover reordered maps, same-count replacements, explicit clears and loss or recovery of
visibility. The prototype keeps plain integer tokens exact, including integers beyond
floating-point precision. It treats alternate numeric spellings as unreported.

- Verify live visibility using an authorised read-only list of existing keys with known
  assignments. Retain only aggregate counts for present, empty, null and missing fields,
  plus the scope and observation date. If assigned keys still omit the field, record the
  limitation and leave coverage unknown.
- Extend the existing key decoder and collector to publish the aggregate gauges and the
  count-only change event over the OpenTelemetry Protocol (OTLP). Prove the emitted payload
  on a synthetic exporter run, including availability, privacy, and same-count changes.
  Add registry and catalog entries with the generated telemetry references.
- Show reporting and assignment coverage together in the existing Grafana v2 dashboard for
  policy and identity. Use normalised Prometheus metric names, including the repository's
  `_ratio` suffix for unit-`1` gauges. Filter out zero denominators in PromQL, keep the explicit
  no-data state, and deliver the generated dashboard via the repository's Git Sync workflow.
  [Grafana v2 dashboard model](https://grafana.com/docs/grafana-cloud/learn-and-build/visualizations/dashboards/build-dashboards/view-dashboard-json-model/),
  [Grafana Cloud OTLP mapping](https://grafana.com/docs/grafana-cloud/send-data/otlp/otlp-format-considerations/),
  [Grafana Git Sync](https://grafana.com/docs/grafana/latest/as-code/git-sync/)
