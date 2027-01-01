---
title: Dashboards
description: Find tailnet activity, Aperture usage and exporter health in Grafana, and check which data sources make each view available.
tags:
  - Grafana
  - Dashboards
kind: guide
reader: user
---

# Dashboards

Use **Tailnet** to explore activity on your network and **Exporter health** to check how
tailscale2otel collects and delivers that data. Both dashboards use Grafana 13+ and the v2 schema.

## Two dashboards, two questions

Download the JSON files from
[`deploy/grafana/`](https://github.com/rknightion/tailscale2otel/tree/main/deploy/grafana)
and [import both dashboards](#importing). Use the controls menu to switch between them while
keeping the time range and selected tailnet.

| Dashboard | UID | File |
|---|---|---|
| **Tailnet** | `tailscale2otel-tailnet` | `tailscale2otel-tailnet.json` |
| **Exporter health** | `tailscale2otel-health` | `tailscale2otel-health.json` |

### `tailscale2otel-tailnet` tabs

Open **Aperture** beside **Overview** for [usage and cost](#aperture-usage-and-gateway-health).
For a device, network or policy question, open the group and choose its tab.

| Tab path | What to check |
|---|---|
| **Overview** | Fleet health, key expiry, recent changes, features, settings and comparisons across tailnets. |
| **Aperture** | Completions, tokens, estimated spend, model mix and speed, gateway outcomes, quota balances and recent logs. |
| **Fleet operations → Inventory & Hygiene** | Device status, sharing, stale or outdated clients, tags and version distribution. |
| **Fleet operations → Posture & Security** | SSH, key expiry, simultaneous connections and per-device posture. |
| **Fleet operations → Connectivity & Routing** | NAT, exit nodes, subnet routes, relay preference and latency. |
| **Network & service telemetry → Network & Flows** | Flow integrity, exit-node traffic, throughput, top talkers and flow logs. Rollups and raw series appear independently. |
| **Network & service telemetry → Node Metrics** | Scrape health, per-node traffic, drops, routing, histograms and [PeerRelay coverage](peer-relays.md). |
| **Network & service telemetry → DERP regions** | Latency and sample counts by region alongside [public map changes](derp-inventory.md#compare-inventory-changes-with-latency). |
| **Security, identity & governance → Audit Trail** | Audit rates, device churn, configuration changes, actors, targets and logs. |
| **Security, identity & governance → Risk & ACL** | Broad access grants, SSH rules, auto-approvers, posture requirements and tailnet lock. |
| **Security, identity & governance → Posture & Compliance** | Integration sync, device matches, attribute expiry, auto-update and encryption coverage. |
| **Security, identity & governance → Identity & Keys** | Key and invite risks, credential scopes, sharing and [observed federated identities](federated-identity-coverage.md#reading-the-grafana-panels). |
| **Security, identity & governance → Kubernetes Audit** | Operator audit events, sensitive reads, session activity, mutations and schema drift. |
| **Policy & configuration → Access & ACL** | ACL size, rules, validation, auto-approvers and app connector coverage. |
| **Policy & configuration → DNS & Settings** | MagicDNS, resolvers, split DNS, search paths and tailnet settings. |
| **Policy & configuration → Identity & Credentials** | Users, keys, scopes, expiry, OAuth applications and [auth key posture assignments](key-assignments.md#presence-and-coverage). |
| **Policy & configuration → Integrations** | VIP services, webhook endpoints, GeoIP enrichment and posture integration errors. |
| **Policy & configuration → PAM** | [PAM](pam.md) connectors, services, policy settings, subscription limits and sessions. Session logs and configuration snapshots require separate opt-ins. |

### `tailscale2otel-health` tabs

| Tab path | What to check |
|---|---|
| **Overview** | Exporter availability, build, configuration, uptime, checkpoints, degraded collectors and throttling. |
| **Data pipeline → Collection** | Scrape success, duration and freshness, API retries, OAuth scope checks, [peer protocols](peer-protocols.md#adoption-and-coverage-queries), caches and the Prometheus listener. |
| **Data pipeline → Ingestion** | Streams, webhooks, Aperture receipts, object storage, the ingress WAL, loss, deduplication, queues, audit schema changes and event freshness. |
| **Data pipeline → Delivery** | OTLP failures and latency, annotations, PII filtering, SIEM log shipping, receipt and replay traces. |
| **Runtime & capacity → Runtime** | CPU, memory, garbage collection, goroutines, profiles and TLS certificate rotation. |
| **Runtime & capacity → Cost & Cardinality** | Active series, caps, overflow, ingestion and export costs, flow labels and deduplication pressure. |
| **Aperture** | Receiver usage, quota and gateway poll health, gateway storage, response classes, failures, duration comparisons and optional inference traces. |
| **Infrastructure** | [External scrapes, Tailscale sidecars and gateway probes](#infrastructure-preflight). |

### Aperture usage and gateway health

**Tailnet → Aperture** stays visible even before the first completion. Aperture metrics and
completion logs cover the exporter as a whole. Selecting one tailnet leaves these figures
unchanged. The completion count uses records delivered to Loki in the selected range.
Prometheus estimates token counts, spend and the [model breakdown](aperture-tracing.md#break-down-requests-by-model)
from counter increases, along with breakdowns by model, client and, when enabled, caller. Range
panels include the first sample of a series when no sample was seen in the preceding day. A series
returning after a longer gap can therefore be overcounted; a restart within the range can leave an
undercount. Calls with no cost reported have their own panel and stay out of the completion and cost
totals. Token types can overlap, so avoid adding them together.

The [completion webhook](configuration.md#aperture-asynchronous-ai-request-completions),
[gateway metrics](aperture-metrics.md) and [quota poll](aperture-quotas.md) work independently.
The gateway needs to grant `read_metrics` for the exporter to scrape `/metrics`. Quota access
requires separate permission. A missing quota row gives no information about your balance.

When the webhook and gateway metrics are available, **Aperture model speed** compares output
tokens, including reasoning, with gateway response time by model. The time includes the wait for
the first token and failed calls, so this measure can be lower than the model's token generation
speed, especially for short replies. The time series uses ten-minute windows and can have gaps while
calls are still being timed; the bar chart covers the selected range.

**Exporter health → Aperture** appears when the receiver or an Aperture poll reports metrics.
Check the last poll and its age before interpreting gateway or quota values.
Gateway responses, hook calls and failures are shown per minute. Failed or timed-out hook calls can
leave completions missing from the usage totals.
The duration panel compares averages for model responses, gateway hook calls and HTTP receipt
by the exporter. Each operation has its own measurement window.

For missing completions, open **Data pipeline → Ingestion** and find
**Aperture webhook - POST /aperture-events**. Check rejections, duplicates and the time since
the last accepted completion.
Use **Data pipeline → Delivery** for export errors and receipt traces.
[Inference traces](aperture-tracing.md#send-timed-generations-to-grafana) require trusted generation
timestamps and explicit opt-in. Leave them off when your client SDK already sends generations.

### Infrastructure preflight

**Exporter health → Infrastructure** reads external Prometheus scrapes. Sending the exporter's
OTLP signals alone leaves this tab hidden. Send the scrape results, including `up`, to the same
Prometheus data source selected on the dashboard. Use these exact `job` labels or relabel the
targets at collection time.

| Job | What to collect |
|---|---|
| `tailscale2otel-pull` | Scrape the exporter's Prometheus listener. Preserve `up` and `scrape_duration_seconds`. |
| `tailscale2otel-sidecar` | Scrape each Tailscale sidecar. Preserve the `tailscaled_*` health, home DERP, traffic and drop series alongside scrape status and duration. |
| `tailscale2otel-gateway-dns` | Run a DNS probe from the network you want to check. Collect `probe_success` and `probe_duration_seconds`. |
| `tailscale2otel-gateway-https` | Run an HTTPS probe. Also collect `probe_http_status_code` and `probe_ssl_earliest_cert_expiry` for response and certificate panels. |

Keep `cluster`, `namespace` and `instance` consistent between each probe result and its `up`
series. Keep a unique instance per replica and retain `path` and `reason` on the relevant sidecar
series. External jobs are independent of the **Tailnet** selector. Clear **Instance / environment**
filters if they select labels missing from external jobs.

In Grafana Explore, select the dashboard's Prometheus data source and run this instant query.

```promql
min by (cluster, namespace, job) (up{job=~"tailscale2otel-(pull|sidecar|gateway-dns|gateway-https)"})
```

A missing job has no current observations. Check target discovery, job labels and forwarding.
A zero means at least one scrape failed. The tab can still appear because a failed scrape
reports `up`. For probes, check **Gateway probe collection** first. A successful scrape means
Prometheus collected the result. **Gateway DNS resolution** and **Gateway HTTPS reachability**
tell you whether the checks themselves passed. A successful probe does not establish that the
exporter has permission to read gateway metrics.

### Missing tabs and rows

Some tabs and rows depend on a Prometheus series being present when the dashboard loads.
Check the selected data source and widen the time range. Set **Collector** and **Provider** to
**All** where available, clear unrelated filters and reload after the first collection.
Expand collapsed rows for detailed diagnostics. An absent series alone cannot distinguish a
disabled feature from missing data.

On **Exporter health → Data pipeline → Collection**, open **Capability & scope preflight**.
Collector state requires `self_observability.enabled`. The advisory scope check requires OAuth.
For an API key, check actual scrape success and API errors. For an exporter rollout, follow the
[configuration preflight](getting-started.md#check-a-configuration-before-a-rollout).

### Annotations on the time series

Stored tailscale2otel events appear on every time series and state timeline as small markers on the
time axis. The dashed vertical lines and shaded regions are off (Grafana's "Hide lines and areas"
panel option), so a burst of events inside one interval cannot cover the series. Hover a marker for
that event's details, or open **Data pipeline → Delivery → Annotations → Stored annotation events** on
**Exporter health** for a list of every stored event in the selected time range, including historical rollup
regions and events the default layer does not draw. The category switches above the panels remain
opt-in overlays.

## Migrating from classic dashboards

If you provisioned `ts2otel-fleet`, `ts2otel-network` or `ts2otel-audit-events`, switch to
`tailscale2otel-tailnet`. Replace `ts2otel-exporter-health` with `tailscale2otel-health`.
Update any saved links and provisioning references to use the new UIDs.

## Importing

!!! warning "Grafana 13+ only"
    Both files are **v2 resources** (`apiVersion: dashboard.grafana.app/v2`), not classic
    dashboards. Grafana 12.4 accepts them with a `200` and then **renders nothing**, and
    Grafana 11.5 rejects them with the misleading error `Dashboard title cannot be empty`. Neither
    failure mode says "your Grafana is too old", so check the version first.

    This also means the **classic `POST /api/dashboards/db` endpoint does not apply** - it takes a
    v1 dashboard body. Use one of the paths below.

If you manage the dashboards through GitSync, commit both files to your configured source.
For a standalone deployment, run `gcx` from the directory containing the downloaded files.

```bash
gcx resources push -f tailscale2otel-tailnet.json
gcx resources push -f tailscale2otel-health.json
```

In the Grafana UI, choose **Dashboards → New → Import → Upload JSON file** and map the data
sources. For file provisioning, place the JSON files in a directory referenced by a
`dashboards` provider and restart Grafana.

## Datasource variables

Select the data sources that receive your telemetry. Both dashboards use Prometheus
(`ds_prometheus`) for metrics and Loki (`ds_loki`) for logs. **Exporter health** also uses Tempo
(`ds_tempo`) for traces and Pyroscope (`ds_pyroscope`) for profiles.

**Instance / environment** adds filters to Prometheus queries. For several installations in
one data source, select a shared deployment label such as `deployment_environment_name`
or narrow the view to a `service_instance_id`. This filter does not restrict Loki logs.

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
