---
kind: explanation
reader: user
---

# Federated identity inventory coverage

The exporter can count explicit federated identities returned by the Tailscale keys
API and summarise their creation age and reported scopes. The published API
contract leaves complete inventory visibility unverified for the exporter's
request. The keys collector uses its existing request and permissions.
You can track what a caller sees without granting wider access.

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

## Upgrading queries and alerts

Earlier versions counted explicit `keyType: federated` records together with
unrecognised types under `tailscale.key.type="unknown"`. The keys collector now
uses `federated` for these records and keeps unrecognised types in `unknown`.
A token issued through a federated identity with `keyType: api` stays in `api`.

For continuity across the upgrade, use
`tailscale_keys_count_ratio{tailscale_key_type=~"unknown|federated"}` in
dashboards, recording rules and alerts. Sum over the type label within each
exporter stream to compare with the former combined count. Historical points
cannot be split. For new queries use the observed gauge below.

Federated records bypass owner counts, per-key gauges, lifecycle logs, expiry
warnings and raw scope logs, even when `cardinality.per_entity.key` is enabled.
Replace any previous reliance on those details with aggregate queries.

## Reading the metrics

- `tailscale.keys.federated.observed` counts all explicit federated records in
  the last successful list response, including any marked invalid or revoked.
  Use the existing `tailscale.keys.count` breakdown to distinguish these states.
  A denied read produces no new inventory. A previous reading can remain visible.
  Check availability and freshness for `listTailnetKeys` before interpreting a zero.
  Keep each exporter stream separate to avoid double-counting overlapping callers.
- `tailscale.keys.federated.by_class` counts observed records by
  `tailscale.key.scope_class`. Only populated classes appear. The values
  `read`, `all_read`, `write` and `all` summarise reported grants. Missing,
  empty and blank scope lists give `unknown`. Effective access also depends
  on tag restrictions, matching rules and policy.
- `tailscale.keys.federated.age` records seconds since `created` on each poll
  using the same buckets as `tailscale.keys.age`. Both histograms include
  dated federated records and skip missing timestamps. Repeated polls add
  observations, so use the gauge for inventory size.

## Reading the Grafana panels

Open **Tailnet → Security, identity & governance → Identity & Keys**.
The **Federated identity inventory** panels show each exporter stream separately. They
require a supported `listTailnetKeys` probe less than 15 minutes old. With
longer polling intervals the panels can go blank between successful polls.
An empty result or an unavailable panel gives no evidence of absence.

A successful empty list shows a count of zero. The scope and median age panels
require a positive observed count. The median uses histogram observations
from the last 15 minutes, so it can be missing when creation dates are absent
or the exporter has only just started.

See the [metrics catalogue](metrics.md) for the Prometheus names. The
[collector checks](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/keys/federated_inventory_test.go)
use synthetic HTTP responses. They cannot establish real caller coverage.
