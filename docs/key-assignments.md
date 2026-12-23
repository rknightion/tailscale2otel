---
kind: explanation
reader: user
---

# Registration-time posture assignments on auth keys

Tailscale's published key-list schema includes custom posture assignments. The exporter can
measure assignments reported on the auth keys returned by that list. Enable `collectors.keys.enabled` to collect the three gauges and change event below.
Live response coverage is still unverified.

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
when creating an auth key with assignments. The collector uses the existing `all=true` list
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

Only keys with an explicit `keyType: auth` count. In Grafana, open
**Tailnet → Policy & configuration → Identity & Credentials**. Check **Auth key registration
posture** for counts and **Auth key posture coverage** for the two ratios. All three
gauges remain available when `cardinality.per_entity.key` is off.

| Gauge | Count |
| --- | --- |
| `tailscale.keys.assignments.returned` | Returned auth keys |
| `tailscale.keys.assignments.reported` | Auth keys with a valid map, including an empty one |
| `tailscale.keys.assignments.assigned` | Auth keys with at least one assignment |

Reporting coverage is reported divided by returned. Assignment coverage is
non-empty divided by reported. A zero denominator leaves a gap. For example,
12 returned keys with 3 reported maps, of which 2 are populated, give 25% reporting coverage and
67% assignment coverage among reporting keys, rounded to whole percentages. If 12 are returned
and all omit the field, reporting coverage is 0% and assignment coverage is unknown. A successful
list with no auth keys reports three zeros. A failed list leaves a gap.
[Prometheus instrumentation practices](https://prometheus.io/docs/practices/instrumentation/),
[PromQL operators and vector filtering](https://prometheus.io/docs/prometheus/latest/querying/operators/)

## Observed changes

The collector compares typed maps by key ID across successive successful lists. JSON member order has no effect.
An explicit clear, a new name replacing an old one, or a typed value replacement can change
the map while the list remains healthy. Comparing only the entry count misses same-count
replacements. The first known map establishes a baseline. The collector forgets it when the key
disappears or its map becomes unknown. A failed list leaves the prior successful baseline
available for comparison. Polling can miss changes between observations and cannot establish
when an assignment was edited. A process restart starts a new baseline.

When a poll detects changes, the collector emits one `tailscale.keys.assignments.changed`
log event. Its timestamp is the observation time. The `tailscale.keys.assignments.changed_count`
attribute counts changed keys. The collector keeps only the last successful snapshot in
memory. The event contains no key ID. Assignment names, values and fingerprints stay
out of telemetry and persisted state.
[OpenTelemetry logs data model](https://opentelemetry.io/docs/specs/otel/logs/data-model/),
[OpenTelemetry data minimisation](https://opentelemetry.io/docs/security/handling-sensitive-data/),
[Loki label cardinality](https://grafana.com/docs/loki/latest/get-started/labels/cardinality/)

## Visibility limits

The collector accepts `custom:` names with string, boolean or plain integer values. It
preserves large integers exactly. A decimal or exponent, a nested object or an invalid
name makes the whole map unknown. Headscale emits none of these signals.

The [synthetic OTLP check](https://github.com/rknightion/tailscale2otel/blob/main/internal/telemetry/key_assignments_test.go)
covers successful, forbidden and empty lists, changes without a count difference, and the
absence of private fixture data from exported metrics, logs and traces. Whether a given
tailnet reports assignments depends on the key list returned to the caller.
