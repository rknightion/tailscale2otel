# Federated identity inventory coverage

The exporter can count explicit federated identities returned by the Tailscale keys
API and summarise their creation age and reported scopes. The published API
contract leaves complete inventory visibility unverified for the exporter's
request. This assessment describes the current collector and a test-only
prototype for observed inventory.

## What each caller can see

The keys collector sends `GET /api/v2/tailnet/{tailnet}/keys?all=true`. The current
public OpenAPI schema lists `federated` as a key type, with `created` and `scopes`
in the response model. The description of `all=true` names auth keys, API
access tokens and OAuth clients. The operation also describes caller-dependent
behaviour when `all` is omitted, even though the parameter declaration marks
it required. Treat the documented default and the exporter's request as
distinct cases. [Tailscale keys API schema](https://api.tailscale.com/api/v2?outputOpenapiSchema=true)

| Exporter authentication | Documented list when `all` is omitted | Federated visibility with `all=true` |
| --- | --- | --- |
| Personal API access token (`apikey`) | Keys owned by the token's user. | Unverified. The trust credential scope table does not define this caller's federated visibility. |
| OAuth client (`oauth`) | OAuth clients in the tailnet, subject to the caller's permissions. | The read scope grants access to federated records. The returned subset and completeness for this request are unverified. |
| Federated caller (`workload_identity`) | Federated identities in the tailnet, subject to the caller's permissions. | The read scope grants access to federated records. The returned subset and completeness for this request are unverified. |

Tailscale documents `federated_keys:read` as the narrow read scope for
federated identities and keys they generate. `federated_keys` includes those
reads and grants write access. The broader `all:read` and `all` include the read
permission. `auth_keys:read`, `oauth_keys:read` and `api_access_tokens:read`
cover their own key categories. OAuth requests scopes when obtaining a token.
A workload identity's exchanged token receives its configured scopes. Keep
the existing exporter permissions and request shape for observed-only
inventory. [Tailscale trust credential scopes](https://tailscale.com/docs/reference/trust-credentials#scopes) ·
[Tailscale API authentication](https://tailscale.com/docs/reference/tailscale-api#authentication) ·
[Tailscale token exchange](https://tailscale.com/docs/features/workload-identity-federation#token-exchange-api) ·
[Exporter authentication configuration](configuration.md#tailscaleauth)

A successful response can contain a caller-filtered subset. An empty response
means zero observed identities for that read. A denied read leaves the observed
count unavailable. Confirmed absence requires independent evidence that the
caller can enumerate the whole active federated identity population with the
same request. A successful scrape, a configured scope or the presence of a
known identity alone cannot establish that coverage. This assessment uses
public Tailscale material checked on 20 December 2026 and synthetic responses.
It covers Tailscale, with Headscale outside the federated inventory assessment.

## Counts, age and privilege

- **Observed counts.** Count records with explicit `keyType: federated`.
  Short-lived API tokens can originate from a federated identity and still
  have `keyType: api`. Count those in their own category. The current keys
  collector puts explicit federated records and unrecognised types together
  under `tailscale.key.type="unknown"`. A future classification change will
  move federated records out of that bucket. If you track `unknown` across the
  upgrade, include `federated` for comparison with the historical combined
  series. Historical points cannot be split retrospectively. Filter to
  `federated` for observed identity counts after the classification is
  available. [Current keys collector](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/keys/keys.go)
- **Creation age.** Reuse the source `created` timestamp and the shared
  explicit age buckets in seconds. Skip records with a missing timestamp.
  The current fleet age histogram includes all key types and has no type
  dimension. A separate bounded distribution can show age for observed
  federated identities. Each observation represents age at a poll. Keep the
  current observed inventory size on a gauge so repeat histogram observations
  do not become a count of identities. [OpenTelemetry metrics data model](https://opentelemetry.io/docs/specs/otel/metrics/data-model/)
- **Reported privilege.** Reuse the existing scope classifier for narrow read,
  tailnet-wide read, write and unrestricted grants. Put missing, empty or
  blank scope lists in `unknown`. The scopes describe the returned identity,
  independent of the caller's read scope. The class is a summary of reported
  API grants. Effective access also depends on tag restrictions, matching
  rules and applicable policy. [Tailscale trust credential scopes](https://tailscale.com/docs/reference/trust-credentials#scopes) ·
  [Tailscale workload identity federation](https://tailscale.com/docs/features/workload-identity-federation)
- **Privacy and series bounds.** Use one total, up to five privilege-class
  points and one age histogram per tailnet and exporter stream. The age
  histogram uses a fixed bucket set. The inventory adds no per-identity
  series or log records. Keep issuer URLs, subjects, audiences, claim rules,
  JWTs, credential material, descriptions, identifiers, raw scopes and tags
  out of these signals. The existing generic collector can emit per-key
  identifiers, descriptions and raw scopes, so review the federated path
  through those emitters before enabling production classification.
  [Prometheus metric and label naming](https://prometheus.io/docs/practices/naming/) ·
  [OpenTelemetry metric cardinality limits](https://opentelemetry.io/docs/specs/otel/metrics/sdk/#cardinality-limits)

## Synthetic proof

The [test-only prototype](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/keys/federated_inventory_test.go)
serves synthetic JSON over loopback to the real keys client. The current
collector and the prototype each read the same response through the existing
request and decoder. The test asserts OpenTelemetry metric points from each.

| Response | Current collector | Prototype |
| --- | --- | --- |
| Mixed types, including an unrecognised future type | Six federated identities and the future type share the `unknown` bucket. Four dated records contribute to fleet age. | Six identities observed, with two `unknown` privilege results. Only the two dated federated identities contribute to age. |
| Machine auth keys only | Emits the machine auth count. | Emits zero observed federated identities. |
| Empty list | Emits no key count points in the fresh reader. | Emits zero observed federated identities. |
| Read denied | Returns HTTP 403 as a collection failure, with no key counts. | Returns the same status, with no inventory points. |

The fixtures cover payload fields that must stay out of the prototype's
attributes and logs. They exercise classification, missing fields and HTTP
failure. They supply no evidence of how a real service filters callers,
whether any caller has complete inventory, or how a deployed backend handles
series freshness.

## Delivery work

1. **Ship bounded observed inventory.** Reuse the existing list call and add
   explicit federated classification. Preserve the future-type fallback.
   Register the aggregate count, privilege and age signals through the
   OpenTelemetry catalog. Test the same response at the exporter output,
   including privacy across the existing per-key metrics and log paths.
   Document the `unknown` transition for dashboard, query and alert owners.
2. **Render observed data in Grafana.** Generate Grafana v2 panels from the
   repository's dashboard sources. Query the deployed OTLP-to-Prometheus
   names and label the count as observed. Show a successful zero separately
   from missing, stale or denied data using the list operation's availability
   and freshness. Keep one inventory reading per selected exporter stream so
   overlapping callers or replicas do not inflate the count.
   [OpenTelemetry and Prometheus compatibility](https://opentelemetry.io/docs/specs/otel/compatibility/prometheus_and_openmetrics/) ·
   [Grafana dashboard schemas](https://grafana.com/docs/grafana/latest/developer-resources/api-reference/http-api/dashboard/) ·
   [Grafana missing data guidance](https://grafana.com/docs/grafana/latest/alerting/guides/missing-data/)
3. **Establish coverage before absence alerting.** In an authorised test
   tailnet, compare known positive and empty inventories against a trusted
   inventory using each caller type, with and without the narrow read scope
   where applicable. Check `all=true` and the documented caller default.
   Record only counts, HTTP outcomes and credential categories. Seek an
   upstream contract for completeness before using a zero or missing series
   as evidence that the tailnet has no federated identities.

Delivery is tracked from [#1527 (federated workload identity coverage assessment)](https://github.com/rknightion/tailscale2otel/issues/1527).
