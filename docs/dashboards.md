---
title: Dashboards
description: Import and configure the Grafana dashboards supplied with tailscale2otel to explore tailnet devices, users, and health.
tags:
  - Grafana
  - Dashboards
---

# Dashboards

tailscale2otel ships ready-to-use Grafana dashboards in the
[`deploy/grafana/`](https://github.com/rknightion/tailscale2otel/tree/main/deploy/grafana)
directory: two v2-schema dashboards for Grafana 13+, generated from code, and nothing else - the
four legacy single-purpose dashboards were removed (see below).

## Two dashboards, two questions

The dashboards split on the question they answer, not on data source:

| Dashboard | uid | File | Question it answers |
|---|---|---|---|
| **Tailscale2OTel — Tailnet** | `tailscale2otel-tailnet` | `tailscale2otel-tailnet.json` | Is my tailnet healthy - devices, network, security, policy? |
| **Tailscale2OTel — Exporter health** | `tailscale2otel-health` | `tailscale2otel-health.json` | Is the exporter itself healthy - collection, ingestion, delivery, runtime, cost? |

Open **Tailnet** for anything about the fleet, its network traffic, or its security posture. Open
**Exporter health** when you suspect data is missing, stale, or wrong, and you need to know whether
that's the exporter's fault rather than the tailnet's. Each dashboard carries a cross-link to the
other in its controls menu (**Exporter health →** / **← Tailnet**), so you don't need to remember
both uids.

Both use the **Grafana v2 dashboard schema** (`dashboard.grafana.app/v2`, Grafana 13+) with tabbed,
often nested navigation and **conditional rendering** - a tab or row only appears when its
underlying data is actually present, so each dashboard adapts to whichever optional collectors and
features you have enabled.

Both are **generated from code** (`gen/build.py` + `gen/dashboards.py`, standard-library Python).
Edit the generator, not the JSON, and regenerate with:

```bash
uv run --locked python gen/build.py --out-dir .
```

### `tailscale2otel-tailnet` tabs

Fleet & Network and Security & Policy are nested domains - each has sub-tabs, and one of them
(Devices, Security & Audit, Policy & Config) is nested a level deeper still.

| Tab path | What it covers |
|---|---|
| **Overview** | At-a-glance health: device counts, key expiry, ACL age, flow-logging state, audit/event rates, a features/settings matrix, an MSP multi-tailnet summary, and a security scorecard. |
| **Fleet & Network > Devices > Inventory & Hygiene** | Inventory, authorization/sharing split, trends, fleet hygiene roll-ups (stale, untagged, ephemeral, outdated, version/tag distributions), and device health tables. |
| **Fleet & Network > Devices > Posture & Security** | Per-device security flags (SSH, key-expiry-disabled, shared connections), key-expiry distribution, and device posture overview. |
| **Fleet & Network > Devices > Connectivity & Routing** | Connectivity/NAT quality, exit nodes, subnet routes, and DERP latency/region preference, at both fleet and per-device granularity. |
| **Fleet & Network > Network & Flows** | Flow summary, integrity and ingestion hygiene, exit-node I/O, bounded-rollup and raw throughput/top-talker sections (each shown only when present), and the flow log stream. |
| **Network & service telemetry > Node Metrics** | Scraper health, per-node `tailscaled_*` traffic/drops/DERP-path series, routing and health messages, and native histogram percentiles when enabled. See [PeerRelay monitoring](peer-relays.md) for replica coverage and traffic. |
| **Network & service telemetry > DERP regions** | Device-reported latency and sample counts by region, with optional public map change markers. See [Monitor public DERP inventory](derp-inventory.md#compare-inventory-changes-with-latency). |
| **Security & Policy > Security & Audit > Audit Trail** | Audit change rates, device churn, configuration-audit tables, actor/target correlation, and a Loki log explorer. |
| **Security & Policy > Security & Audit > Risk & ACL** | ACL-hygiene risk indicators (wildcard/unrestricted/auto-approver/SSH/posture-gated) and tailnet-lock status. |
| **Security & Policy > Security & Audit > Posture & Compliance** | MDM/EDR integration sync and match rate, device posture snapshot and attribute expiry, and security-posture coverage (auto-update, encryption). |
| **Security & Policy > Security & Audit > Identity & Keys** | Key and access expiry risk, device-share invites, key inventory/age, credential scope/blast-radius, user/invite hygiene, and [observed federated identities](federated-identity-coverage.md#reading-the-grafana-panels). |
| **Policy & configuration > Access & ACL** | ACL size, rules-by-section, auto-approver and posture-gated inventory, policy validation status, and app connector coverage by online candidates. |
| **Security & Policy > Policy & Config > DNS & Settings** | DNS (MagicDNS, resolvers, split-DNS, search paths) and tailnet settings/features. |
| **Security & Policy > Policy & Config > Identity & Credentials** | Users (by role/status/type), API keys and credential scopes, key expiry detail, OAuth application inventory, and [auth key posture assignments](key-assignments.md#presence-and-coverage). |
| **Security & Policy > Policy & Config > Integrations** | VIP services, webhook endpoint inventory, GeoIP enrichment, and posture-integration last-sync errors. |
| **Security & Policy > Kubernetes Audit** | Kubernetes API request volume, sensitive-resource reads, exec/attach/portforward and terminal sessions, mutating requests, RBAC probes, schema drift, and investigation-focused log views (conditionally rendered - Kubernetes operator audit only). |

### `tailscale2otel-health` tabs

| Tab | What it covers |
|---|---|
| **Overview** | Golden signals (exporter up, collectors OK, goroutines, build info), collecting/delivering summaries, application health (config valid/warnings, uptime, checkpoint), a degradation summary, and API throttling. |
| **Collection** | Node-metrics scraper health, [local peer protocol coverage](peer-protocols.md#adoption-and-coverage-queries), per-collector scrape duration/success/errors/staleness, API request/retry/latency and rate-limiter wait, capability & scope preflight, the Prometheus pull endpoint, the enrichment and rDNS caches, and per-tailnet API errors. |
| **Ingestion** | Object-store ingestion status/throughput/faults, the ingress WAL, per-entity subrequest fan-out, stream, webhook and Aperture ingestion, receiver health and loss detail, ingestion volume, accepted-data freshness, cross-source dedup, processor queues, log truncation, and audit pipeline state/latency/schema drift. |
| **Delivery** | Annotation delivery and the stored annotation events list, OTLP export health (latency/outcome/failures/spans), PII filter status, SIEM log-shipping health, and receipt and replay traces. |
| **Runtime** | Go runtime (goroutines, GOMAXPROCS, uptime, CPU), GC & memory, profiling upload health, and TLS certificate rotation. |
| **Cost & Cardinality** | Cardinality cap & overflow, active series by group, series budget vs cap, ingest-vs-export cost, node-metrics name budget, flow-cardinality drivers, and cross-source dedup set size and evictions. |
| **Aperture** | Completion usage and estimated spend, quota balances, gateway scrape health, activity, storage, response status, failures, duration comparisons, and optional inference traces. |

### Aperture usage and gateway health

The Aperture tab appears when the exporter receives completion telemetry or
collects quota or gateway metrics. Usage panels show accepted completions,
reported tokens and estimated cost. Quota snapshots carry only balance bands
and aggregate paused counts.

The gateway panels show data from a separate native scrape. The mean duration
panel compares cumulative averages for model responses, gateway hook calls and
HTTP receipt by the exporter. The time windows follow each source and can
differ after a restart. Use **Ingestion** for receiver latency percentiles and
**Delivery** for receipt and replay traces. Optional inference traces need real
generation timestamps and explicit opt-in.

### Annotations on the time series

Stored tailscale2otel events appear on every time series and state timeline as small markers on the
time axis. The dashed vertical lines and shaded regions are off (Grafana's "Hide lines and areas"
panel option), so a burst of events inside one interval cannot cover the series. Hover a marker for
that event's details, or open **Delivery > Annotations > Stored annotation events** on the health
dashboard for a list of every stored event in the selected time range, including historical rollup
regions and events the default layer does not draw. The category switches above the panels remain
opt-in overlays.

## Removed: the four classic-schema dashboards

`tailscale-fleet.json` (`ts2otel-fleet`), `tailscale-network.json` (`ts2otel-network`),
`tailscale-audit-events.json` (`ts2otel-audit-events`) and `tailscale-exporter-health.json`
(`ts2otel-exporter-health`) have been **removed**. They were hand-maintained `schemaVersion: 39`
JSON, duplicated content the v2 dashboards already cover, and were excluded from every generator and
drift gate - so they drifted silently and were the only dashboards nothing tested.

tailscale2otel targets **Grafana 13+ and the v2 dashboard schema only**. The v2 dynamic layout
(tabs, nested navigation, conditional rendering) cannot be expressed in the classic schema, so a
compatibility copy could not have shown the same thing anyway.

If you had one of those UIDs provisioned, point at the two dashboards above instead. The tab that
replaces each is:

| Legacy dashboard | Now lives at |
|---|---|
| fleet | `tailscale2otel-tailnet`'s **Fleet & Network > Devices** sub-tabs |
| network | `tailscale2otel-tailnet`'s **Fleet & Network > Network & Flows** |
| audit events | `tailscale2otel-tailnet`'s **Security & Policy > Security & Audit > Audit Trail** (plus **Risk & ACL** and **Posture & Compliance** for the security-scoped panels) |
| exporter health | `tailscale2otel-health`'s **Collection**, **Ingestion**, **Delivery**, **Runtime** and **Cost & Cardinality** tabs |

Both dashboards' tabs hide themselves when their backing signal is absent, so you see less than the
old dashboards showed only where the old ones were rendering empty panels.

## Importing

!!! warning "Grafana 13+ only"
    Both files are **v2 resources** (`apiVersion: dashboard.grafana.app/v2`), not classic
    dashboards. Grafana 12.4 accepts them with a `200` and then **renders nothing**, and
    Grafana 11.5 rejects them with the misleading error `Dashboard title cannot be empty`. Neither
    failure mode says "your Grafana is too old", so check the version first.

    This also means the **classic `POST /api/dashboards/db` endpoint does not apply** - it takes a
    v1 dashboard body. Use one of the paths below.

**`gcx` (recommended):**

```bash
gcx resources push -f tailscale2otel-tailnet.json
gcx resources push -f tailscale2otel-health.json
```

**Grafana UI:** Dashboards → New → Import → Upload JSON file, then map the datasources.

**File provisioning:** drop the JSON into a path referenced by a `dashboards` provider and restart
Grafana.

## Datasource variables

All dashboards resolve datasources by template variable - no pinned UIDs - so they are portable across stacks:

- `${DS_PROM}` / `ds_prometheus` - a Prometheus datasource (Grafana Cloud default UID: `grafanacloud-prom`)
- `${DS_LOKI}` / `ds_loki` - a Loki datasource (Grafana Cloud default UID: `grafanacloud-logs`)

Both dashboards also expose one **Instance / environment** ad-hoc control. In a stack receiving
several exporter installations, add `service_instance_id` and/or
`deployment_environment_name` filters there to keep every Prometheus panel on the intended install.

## OTLP → Prometheus naming

Grafana Cloud's OTLP ingest pipeline normalizes metric names before they reach PromQL. The dashboard
queries use the **normalized** names, not the raw OTEL names. The key rules:

- Dots become underscores in both metric names and label keys.
- Monotonic counters gain a `_total` suffix.
- Units are appended: `By` → `_bytes`, `s` → `_seconds`, `d` → `_days`.
- A gauge with unit `"1"` gets a `_ratio` suffix - including plain integer counts, so
  `tailscale_devices_count` becomes `tailscale_devices_count_ratio`.

See [Metrics](metrics.md) for the full naming rules and the complete metric catalog.

!!! note "Slowly-scraped gauges"
    Config gauges (ACL, DNS, settings, keys, users) are read through
    `last_over_time(<metric>[<window>])` so panels show the latest known value even when the
    most recent sample is older than Prometheus' 5-minute staleness window.

### Trace and profile ownership

Delivery trace panels apply the Tailnet selector to emitted `tailscale.tailnet` span attributes.
All preserves process-global release checks as well as runtime spans. A selected tailnet includes
only that runtime; process-global spans and spans whose ownership is removed by the PII policy
are excluded. API, scheduler, node-discovery and routed receiver spans use their runtime provider.

Runtime profile panels remain service-scoped and show the whole process. They do not apply the
dashboard Tailnet selector. Profiling ownership is off by default and omitted in multi-tailnet
mode. In single-tailnet mode, `profiling.pyroscope.tailnet_label=name` emits the configured name
as `tailscale_tailnet`; `hashed` emits its 12-hex SHA-256 prefix. These optional labels describe
process ownership, not per-tailnet attribution of samples. Explore may filter the emitted label;
a raw-name matcher would erase default, hashed and multi-tailnet profiles. The profile label is
separately opt-in from `pii_filter`; see the configuration key reference.
