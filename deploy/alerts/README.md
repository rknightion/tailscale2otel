# tailscale2otel - Alerting rules

Alerting + recording rules that complement the Grafana dashboards in
[`../grafana/`](../grafana/).

The committed default is the **recommended** profile; see
[`docs/alert-profiles.md`](../../docs/alert-profiles.md) before choosing a
smaller baseline or a locally materialized strict profile. An alert rule opens
an incident when its condition remains true; a recording rule writes a derived
series for other queries and does not notify by itself. Grafana's `paused` state
retains a rule without evaluating it.

**Grafana-managed rules.** [`grafana-managed/`](grafana-managed/) holds one
`rules.alerting.grafana.app` JSON manifest per rule plus a folder manifest, and
the whole directory is pushed with [`gcx`](https://github.com/grafana/gcx):

```bash
gcx resources push -p deploy/alerts/grafana-managed
```

Grafana evaluates these itself, so they can span Prometheus and Loki in one
ruleset and carry `noDataState` / `execErrState` / `paused`.

**Prometheus-compatible rules.**
[`prometheus/tailscale2otel.rules.yaml`](prometheus/tailscale2otel.rules.yaml)
is the generated, committed, supported rule file for Prometheus, Mimir, and
Cortex rulers. Load it through that ruler's normal rule-file configuration. It
contains normalized Prometheus metric names, alert and recording rules, and
`runbook_url` annotations. It deliberately omits Loki-backed rules; Prometheus
also has no equivalent of Grafana's per-rule `paused` field, so every included
rule evaluates when loaded.

## Important: metric names assume OTLP → Prometheus normalization

Every `expr` queries the **normalized Prometheus names** that Grafana Cloud
(Mimir) produces when it ingests our OTLP metrics - *not* the raw OTEL source
names. The relevant rules (see [`../grafana/README.md`](../grafana/README.md)
and [`../../docs/metrics.md`](../../docs/metrics.md)):

- Dots become underscores, in both metric names **and** label keys.
- Monotonic counters get a `_total` suffix.
- Units are appended: `s` → `_seconds`, `By` → `_bytes`, `d` → `_days`.
- A gauge with unit `1` gets a `_ratio` suffix - so boolean 0/1 flag gauges
  (and even plain counts) land as `*_ratio`. That is why the liveness, scrape,
  feature and node-up gauges are queried as `*_up_ratio`, `*_success_ratio`,
  `*_enabled_ratio`, etc.

If you run a non-Grafana OTEL backend with different translation rules, adjust
the metric names accordingly.

## Permanent ingress rejection loss

`ts2o-ingress-wal-permanent-loss` is enabled, advisory, and explicitly `page=false`.
It fires on any five-minute increase in `tailscale2otel_ingress_wal_permanent_drops_total`,
broken down by tailnet and `signal=metrics|logs`. Each increment is one deliberately lost
pinned metric collection or durable log batch after the configured consecutive permanent
HTTP rejection threshold, not a count of lost WAL entries, points or log records. Member
WAL obligations resolve rather than poisoning replay so later data can proceed. Check
backend timestamp/payload acceptance requirements; authentication, transient responses
and 5xx never trigger this drop policy. This is not a paging availability alarm.

## Grafana-managed rules (recommended)

[`grafana-managed/`](grafana-managed/) is **generated** by
[`gen/build_rules.py`](gen/build_rules.py) (stdlib Python, no PyYAML) - edit the
generator, not the JSON:

```bash
uv run --locked python gen/build_rules.py --out grafana-managed
```

One manifest per rule (`<uid>.json`), plus `_folder.json`. Every `*.json` in the
directory is **deleted before writing**, so a renamed or removed rule cannot
linger as a stale file that `gcx resources push` keeps re-creating. Output is
sorted-key JSON with a trailing newline, so two runs are byte-identical and the
CI drift gate is meaningful.

| kind | apiVersion | file |
|---|---|---|
| `Folder` | `folder.grafana.app/v1beta1` | `_folder.json` |
| `AlertRule` | `rules.alerting.grafana.app/v0alpha1` | `ts2o-*.json` |
| `RecordingRule` | `rules.alerting.grafana.app/v0alpha1` | `ts2o-rec-*.json` |

`metadata.name` is the rule uid - that becomes the Grafana UID, so it is capped
at 40 chars and `[A-Za-z0-9_-]`. The folder is named in `metadata.labels` **and**
`metadata.annotations` (`grafana.app/folder`); push the folder first.

Every rule is the canonical Grafana 3-node pipeline - **A** (datasource query) →
**B** (reduce, `last`) → **C** (threshold) - expressed as the `spec.expressions`
MAP keyed by refId, with `C` marked `"source": true`. This API has no separate
`condition` field: the `source` marker is what makes the threshold the verdict.
Datasource UIDs default to the portable Grafana Cloud UIDs (`grafanacloud-prom`
and `grafanacloud-logs`). For a self-hosted stack or custom datasource UIDs,
render to a directory outside the repository tree with `--prom-uid` and
`--loki-uid` and push from there:

```bash
uv run --locked python deploy/alerts/gen/build_rules.py \
  --out /tmp/ts2otel-alerts \
  --prom-uid <prom-uid> \
  --loki-uid <loki-uid>
gcx resources push -p /tmp/ts2otel-alerts
```

Every rule carries
`service: tailscale2otel`, a `severity`, and a **`domain`** label (`security` /
`infra` / `observability`); rules not worthy of automatic investigation
(non-critical, non-paging, non-security) also carry `skipinvestigation: "true"`
so IRM routing / auto-investigation stays focused. The generated set currently
has **126 alert rules + 23 recording rules** across five groups (`-health`,
`-security`, `-integrations`, `-network`, `-recording`); the tables below are an
illustrative guide - `gen/build_rules.py` is the source of truth.

**Default-disabled by design.** Only a high-signal *starter set* ships enabled
(`spec.paused: false`); the rest are `spec.paused: true` - enable them in the UI
when you want them.

### Format traps (why this is worth reading before editing)

Three of these are silent: the manifest looks fine everywhere locally and the API
rejects it - or accepts it and ignores the field - at push time.

- **`noDataState` spells its OK value `"Ok"`. `execErrState` spells its own
  `"Ok"` as well.** Corrected 2026-07-27: this README previously claimed the two
  fields differed. They do not - the API accepts only `["Error", "Ok",
  "Alerting", "KeepLast"]` for both, and `"OK"` is rejected. Believing otherwise
  cost 19 rules that passed every offline gate and failed at push time.
- **Durations are Go-style strings** - `"30m0s"`, `"1h0m0s"`, `"0s"`. `"5m"` is
  not accepted, and `relativeTimeRange.from`/`to` are durations here rather than
  the integer seconds provisioning took.
- **Panel links are the paired `__dashboardUid__` / `__panelId__` annotations**,
  and `__panelId__` is a **string**. The top-level `dashboardUid`/`panelId`
  fields are provisioning-only; `additionalProperties: false` rejects them.
- **`RecordingRule` has no `annotations`, `for`, `condition`, `noDataState` or
  `execErrState`.** Its spec is exactly
  `{title, trigger, metric, expressions, targetDatasourceUID, labels, paused}`.
  Each recorded metric's written reason therefore lives in the generator's
  internal `_desc` and is deliberately not emitted.

[`gen/validate_manifests.py`](gen/validate_manifests.py) enforces all four (and
the UID charset/length rule) over the emitted directory, and runs as part of the
generator test suite.

**Every alert declares an evaluation policy** (#388), which fixes its
`noDataState`/`execErrState` pair. There is no global default - the generator's
`alert()` requires `policy=`, so a new rule cannot inherit someone else's
semantics:

| Policy | `noDataState` | `execErrState` | Used for | Count |
|---|---|---|---|---|
| `coverage_critical` | `Alerting` | `Alerting` | absence **is** the fault | 1 |
| `core` | `NoData` | `Error` | always emitted while the exporter runs | 10 |
| `optional` | `Ok` | `Error` | legitimately absent (gated collector, optional source, a counter that has not incremented) | 89 |
| `advisory` | `Ok` | `Ok` | hygiene; neither absence nor a transient error is actionable | 26 |

Before this, *every* rule was fail-open on error, so a broken datasource read
as "healthy" across the whole pack. Only the `advisory` class still is, and that
is a per-rule decision.

**Every alert also carries a `runbook_url` annotation** pointing at a section of
[`docs/runbooks.md`](../../docs/runbooks.md), and 119 of the 126 carry the
`__dashboardUid__`/`__panelId__` annotation pair for their canonical panel in the
generated flagship dashboard. Both are resolved and validated **at generation
time**: an unknown runbook slug, an unreferenced runbook section, a missing panel
title, or a title matching more than one panel each **fail the build**. Panels
are resolved by **title**, never by a literal id - ids come from a counter in
`../grafana/gen/build.py` and renumber whenever a panel is inserted. This is why
`build.py` must run before `build_rules.py` (`just gen
dashboards` already does, in that order).

Nothing in this repo monitors Grafana's own ruler or datasource health, and a
rule structurally cannot alert on its own non-evaluation. See
[the runbook page](../../docs/runbooks.md) for the honest version and the three
external mechanisms that do cover it.

### Prometheus-compatible rules

`prometheus/tailscale2otel.rules.yaml` is the supported, committed rendering of
the Prometheus-backed rule groups. `promtool test rules` executes this exact
artifact against synthetic series - it already caught a rule that was valid
PromQL and semantically wrong (dropping the lower bound on the key-expiry window
makes every long-dead host alert forever):

```bash
just gen promrules
promtool check rules deploy/alerts/prometheus/tailscale2otel.rules.yaml
promtool test rules deploy/alerts/tests/*.yaml
```

The file omits Loki-backed rules (a Prometheus ruler cannot parse LogQL), carries
the `summary` and `runbook_url` annotations, and renders `coverage_critical`'s
"absence is the alert" semantics as an explicit `or absent(...)` arm, which
Grafana expresses as `noDataState: Alerting`. Alert names are the CamelCased rule
titles.

Generator tests live in [`gen/test_rules.py`](gen/test_rules.py) - they pin the
manifest format (including the two state casings), the policy matrix, the
`coverage_critical` allowlist (with a written reason per member), the
recording-rule field contract, both link contracts, emit determinism, and the
Prometheus rendering:

```bash
uv run --locked python -m unittest discover -s deploy/alerts/gen -t deploy/alerts/gen
```

### `tailscale2otel-health` - exporter self-health

| Rule | Severity | Default | Fires when |
|---|---|---|---|
| `ExporterDown` | critical | ✅ on | `tailscale2otel_up_ratio` is `0` **or absent** for 5m - the exporter process died or stopped emitting entirely. The pack's only `coverage_critical` rule: a query error pages too |
| `CoordinationNoLeader` | advisory | ✅ on | the summed current leader flags for one Kubernetes Lease/namespace stay below 1 for 5m - no replica is collecting; no `page` label while the handover baseline is observed |
| `CoordinationSplitBrain` | advisory | ✅ on | the summed current leader flags for one Kubernetes Lease/namespace stay above 1 for 5m - multiple replicas can collect and double-count logs; no `page` label while the handover baseline is observed |
| `CoordinationNoStandby` | advisory | ✅ on | zero standby identities remain for one Kubernetes Lease/namespace for 10m - the current leader has no ready failover; the window tolerates stale samples after replica loss and has no `page` label |
| `CoordinationFlapping` | advisory | ✅ on | more than two completed Lease handovers occur within 15m and remain above threshold for 5m - one controlled replacement plus one recovery stays quiet; no `page` label while the live baseline is established |
| `CollectorScrapeFailing` | warning | ✅ on | `tailscale2otel_scrape_success_ratio == 0` (per collector) for 15m - the last scrape failed and hasn't recovered |
| `CollectorScrapeStale` | warning | ✅ on | a collector hasn't completed a scrape in >1h (wedged; success gauge can stay stale at 1) |
| `CollectorScrapeErrorRateHigh` | warning | ✅ on | `rate(io_m7kni_exporter_collector_duration_seconds_count{error_type!=""}[5m]) > 0` per collector for 15m - catches a **flapping** collector, whose last-scrape success gauge reads `1` at every evaluation so `CollectorScrapeFailing` never fires (ignores non-fatal subrequest errors) |
| `OTLPExportFailures` | warning | ✅ on | `rate(export_failures_total[10m]) > 0` by `error_type` for 15m - the OTEL SDK's global error handler is seeing export failures; broader than `ExportFailures` (which reads the per-signal export decorators) |
| `MetricCardinalityCapped` | warning | ✅ on | a metric family has an SDK overflow series with `otel_metric_overflow="true"` |
| `SeriesBudgetHigh` | warning | ✅ on | a metric's active-series / `series_limit` headroom ratio > 0.8 (approaching its cap) |
| `TailscaleAPIAuthFailing` | critical | ✅ on | API returns 401/403 → credentials broken, all polling fails |
| `TailscaleAPIRateLimited` | warning | ⏸ off | API returns 429 (throttled) |
| `APIRateLimiterWaitHigh` | warning | ⏸ off | p95 client-side rate-limiter wait > 5s (placeholder threshold, tune from your baseline) - the exporter throttling *itself*, distinct from `TailscaleAPIRateLimited` (server-side 429) and genuine upstream latency |
| `TailscaleAPIServerErrors` | warning | ⏸ off | API 5xx rate > 0.05/s |
| `APIRetriesElevated` | warning | ⏸ off | API retry rate > 0.1/s |
| `CheckpointPersistErrors` | warning | ✅ on | a collector can't persist its high-water mark (replay/dup risk) |
| `ComponentErrors` | warning | ✅ on | a non-collector subsystem (receiver/admin/auto-configure) is erroring |
| `DedupSetSaturated` | warning | ⏸ off | a dedup set is evicting (undersized → double-count risk) |
| `EnrichCacheStale` | warning | ✅ on | enrichment cache > 1h old → flow/audit names degrade to `unknown` |
| `NodeMetricsDiscoveryFailing` | warning | ⏸ off | dynamic node-target discovery failing |
| `AdminAuthRejectionsHigh` | info | ⏸ off | elevated admin-auth rejections (probing/misconfig) |
| `GCCPUFractionHigh` | info | ⏸ off | GC CPU fraction > 0.25 (low value - near-idle service) |
| `SLOAvailabilityFastBurn` | critical | ⏸ off | multi-window burn on `tailscale2otel:sli_availability:ratio` - 5m+1h both over 14.4x burns a 30-day 99.9% budget in ~2 days |
| `SLOAvailabilitySlowBurn` | warning | ⏸ off | slower companion to the above - 30m+6h both over 6x |
| `SLOFreshnessFastBurn` | warning | ⏸ off | multi-window burn on `tailscale2otel:sli_freshness:ratio` (collection currency), 5m+1h at 14.4x against a 99% target |
| `SLODeliveryFastBurn` | warning | ⏸ off | multi-window burn on `tailscale2otel:sli_delivery:ratio` (backend acceptance), 5m+1h at 14.4x against a 99% target - a **backend** fault, not a tailnet one; do not route to tailnet owners |

### `tailscale2otel-security` - security & governance

| Rule | Severity | Default | Fires when |
|---|---|---|---|
| `TailnetLockErrors` | warning | ✅ on | a device has a tailnet-lock error (e.g. unsigned node) |
| `AuditConfigChangeWARN` (Loki) | warning | ✅ on | a `tailscale.config.audit` log was emitted at WARN (change carried an error) |
| `DeviceKeysExpiring7d` | warning | ✅ on | one or more device node keys expire within **7 days** - tagged **and** untagged; the only tier covering untagged devices |
| `DeviceKeyExpiringCritical` | critical | ✅ on | a **tagged** device's node key expires within **48h** (`tailscale_tags!=""`). Untagged/user-owned devices are excluded by design - see the note below |
| `AuthKeysExpiring7d` | warning | ✅ on | one or more auth/API keys expire within **7 days** (baseline warning tier below `AuthKeyExpiringCritical`) |
| `AuthKeyExpiringCritical` | critical | ✅ on | an auth/API key expires within **48h** |
| `PostureAutoUpdateCoverageLow` | warning | ✅ on | < 80% of devices have client auto-update enabled |
| `PostureEncryptionCoverageLow` | warning | ⏸ off | < 80% of devices report an encrypted state store |
| `DevicesNeedingUpdate` | info | ⏸ off | > 5 devices have a client update available |
| `TailnetContactUnverified` | warning | ✅ on | a tailnet contact is unverified (security notices may not be delivered) |
| `NewDeviceWithKeyExpiryDisabled` | warning | ⏸ off | a new device with key expiry disabled appeared in the last hour (delta, not level - a standing population of tag-owned never-expiring keys is normal) |
| `DeviceKeyUsedByMultipleClients` | warning | ⏸ off | one or more device node keys are in simultaneous use by more than one client - a key is being shared across machines |
| `UnauthorizedDevicesAwaitingApproval` | warning | ⏸ off | one or more internal (non-external) devices unauthorized for 2h+ - excludes shared-in devices, which are not yours to approve |
| `UserInvitesAwaitingAcceptance` | warning | ⏸ off | p90 pending-invite age > 7 days - an access-review signal, usually resolved by revoking rather than chasing |

> **Why `DeviceKeyExpiringCritical` only pages on tagged devices.** Node-key expiry is
> real either way - a Tailscale node key does **not** silently auto-renew, and the
> device drops off the tailnet at expiry until someone completes an interactive
> re-auth. What differs is who is there to do it. An untagged, user-owned device
> warns its signed-in user in the client (and Tailscale emails them); re-authing is
> routine, self-service, and recurs every key lifetime - not worth a page. A **tagged**
> device is typically headless: nobody sees the prompt, so expiry becomes an outage.
> Tailscale also disables key expiry on tagged devices by default, and the
> `tailscale.device.key.expiry` gauge is only emitted when key expiry is *enabled*
> (`internal/collector/devices/devices.go`) - so a tagged device with a live expiry
> series has had expiry explicitly re-enabled, which makes it the high-signal case.
> Untagged devices remain covered by the warning-tier `DeviceKeysExpiring7d`.

### `tailscale2otel-integrations` - integration & delivery health

| Rule | Severity | Default | Fires when |
|---|---|---|---|
| `PostureIntegrationSyncStale` | warning | ✅ on | an MDM/EDR posture integration hasn't synced in >24h |
| `PostureIntegrationSyncFailing` | warning | ✅ on | an MDM/EDR posture integration's `status.error` is set (fires even while `last_sync` stays fresh - see #99) |
| `LogStreamDeliveryFailing` | warning | ✅ on | SIEM log delivery is failing (`requests_failed` rate > 0) |
| `LogStreamStalled` | warning | ⏸ off | a configured stream has no delivery activity for >1h |
| `LogStreamBackpressure` | info | ⏸ off | delivery requests hitting the max body size |
| `LogStreamSpoofedEntries` | warning | ⏸ off | log entries rejected as spoofed |
| `ReceiverRejectingIngest` | warning | ⏸ off | one receiver keeps rejecting requests, grouped by stream, signed webhook or Aperture |
| `ReceiverRequestLatencyHighP99` | warning | ⏸ off | one receiver's p99 request handling time exceeds 5s |
| `ApertureQuotaLow` | advisory | ⏸ off | a successful Aperture quota scrape reports a low or depleted balance |
| `AcceptedIngestDataStale` | warning | ⏸ off | newest accepted event timestamp is >1h old; enable only for source/signal pairs expected to be continuous |
| `ObjectStoreFeedUndecodable` | critical | ✅ on | one or more whole objects decoded zero records with at least one row failing - a broken feed (wrong framing), not a few bad rows |
| `ObjectStoreGapAging` | warning | ⏸ off | oldest failed-and-awaiting-retry object gap > 24h - tune to the bucket's own retention |
| `ObjectStoreExportStale` | warning | ⏸ off | newest discovered export object > 1h old (folds the `-1` no-discovery sentinel to a day of apparent staleness) |
| `ObjectStoreBacklogStuck` | warning | ⏸ off | backlog never reached zero across a full hour (`min_over_time`) |
| `RDNSCacheOverflowing` | warning | ⏸ off | non-zero rDNS cache overflow rate - the cache is too small for `enrichment.reverse_dns.max_entries` |
| `StreamRecordsSkipped` | warning | ⏸ off | non-zero rate of stream records skipped (`unclassified` or `unwrap_drop`) |
| `WebhookSubscriptionMissing` | warning | ✅ on | a recognised required event has no subscriber |
| `WebhookDesiredEventsInvalid` | warning | ✅ on | [check the desired categories](../../docs/runbooks.md#webhook-subscriptions) for unrecognised entries |
| `WebhookBackupLost` | warning | ✅ on | a required event has one subscriber after at least two in the past day |
| `WebhookPayloadSchemaDrift` | warning | ⏸ off | a webhook payload field moved to `unknown` status - Tailscale changed the payload shape and whatever consumes that field goes quietly unpopulated |
| `NodeMetricsNameBudgetExhausted` | warning | ⏸ off | non-zero rate of forwarded metric names dropped against `node_metrics.max_distinct_metrics` |

### `tailscale2otel-network` - connectivity

| Rule | Severity | Default | Fires when |
|---|---|---|---|
| `SubnetBackupLost` | warning | ✅ on | a prefix with at least two eligible routers in the previous day has fewer than two for 10 minutes |
| `HighDERPRelayUsage` | warning | ✅ on | > 50% of fleet bytes relayed via DERP (NAT-traversal problems) |
| `DERPRegionLatencyHigh` | info | ⏸ off | best latency to a DERP region > 150ms |
| `NoFlowData` | info | ⏸ off | ~0 flow records for an hour while flow logging is on |
| `FlowReporterIdentityMismatch` | warning | ⏸ off | the verified reporter node ID disagrees with the unverified embedded source reference |
| `AuditSchemaDriftDetected` | warning | ⏸ off | an audit enum field carries a value unknown to this collector version |
| `FlowLogsDropped` | warning | ✅ on | the per-window flow-log volume guard is truncating log records (metrics are never capped, so nothing else shows the loss) |
| `NodeMetricsTargetDown` | warning | ⏸ off | `tailscale_node_up_ratio == 0` for a target for 10m - tailscaled's metrics endpoint is unreachable. Paused: a sleeping laptop in the target list fires it nightly |
| `NodeIPForwardingMisconfigured` | warning | ✅ on | an exit node or subnet router reported IP forwarding disabled on the host. Webhook-only signal (no poll/log-stream equivalent) and emitted at INFO, so this rule is the only thing that surfaces it |
| `NodeErrorAndMalformedPacketDrops` | warning | ⏸ off | non-zero rate of `error`/`unknown_protocol`/`other` packet drops for 30m. `acl` is excluded by construction - an ACL drop is the packet filter working as intended |
| `PeerRelayEndpointsStuckConnecting` | warning | ⏸ off | one or more peer-relay endpoints stuck in `connecting` state for 1h |

### `tailscale2otel-recording` - recording rules

| Recorded metric | Default | Definition |
|---|---|---|
| `tailscale:devices_online:count` | ⏸ off | devices currently online (deploy-stable) |
| `tailscale:posture_autoupdate:ratio` | ✅ on | fraction of devices with auto-update on |
| `tailscale:posture_encrypted:ratio` | ✅ on | fraction of devices with encrypted state |
| `tailscale:derp_relay:byte_fraction` | ✅ on | fleet DERP byte fraction (precomputes the heavy 4-rate query) |
| `tailscale:flow_throughput:bytes:rate5m` | ⏸ off | total flow throughput (rollup or raw) |
| `tailscale2otel:series_active:sum` | ✅ on | total active series (ingest-cost proxy) |
| `tailscale2otel:ingest_event_freshness_seconds` | ⏸ off | seconds since the greatest accepted event timestamp per source/signal |
| `tailscale:device_keys_expiring_7d:count` | ⏸ off | device keys expiring within 7 days |
| `tailscale:devices_unauthorized:count` | ✅ on | unauthorized internal (non-external) devices by tailnet - consumed by `UnauthorizedDevicesAwaitingApproval` |
| `tailscale2otel:export:success_ratio` | ⏸ off | export success ratio by signal (metrics vs logs) - the per-signal diagnostic view |
| `tailscale2otel:scrape_freshness:seconds` | ⏸ off | staleness by collector |
| `tailscale2otel:objectstore_backlog:max` | ⏸ off | object-store ingestion backlog |
| `tailscale:direct_path:byte_fraction` | ⏸ off | fleet direct-path (non-DERP) byte fraction |
| `tailscale2otel:sli_availability:ratio` | ✅ on | availability SLI (exporter up) - consumed by `SLOAvailabilityFastBurn`/`SLOAvailabilitySlowBurn` |
| `tailscale2otel:sli_freshness:ratio` | ✅ on | freshness SLI (collection current) - consumed by `SLOFreshnessFastBurn` |
| `tailscale2otel:sli_delivery:ratio` | ✅ on | delivery SLI (backend accepting) - consumed by `SLODeliveryFastBurn` |
| `tailscale2otel:ingest_records:rate5m` | ⏸ off | accepted records/s by source, signal **and tailnet** - the cross-source comparison (poll vs HEC vs webhook vs object store) |
| `tailscale2otel:ingest_rejected:rate5m` | ⏸ off | rejections/s by source for stream, signed webhook, Aperture and object store |
| `tailscale2otel:ingest_freshness:by_tailnet` | ⏸ off | seconds since the newest accepted event per source/signal/tailnet - the per-tailnet companion to the fleet-wide freshness rule |

> **Heads-up on recording rules:** Grafana-managed recording rules need the
> recording-rules feature + a writable Prometheus/Mimir target on your stack;
> they write `tailscale:*` series back to it. Leave them paused if your stack
> doesn't support them.

### Deploying the manifests

```bash
# whole directory in one go (the folder manifest sorts first, so it lands first)
gcx resources push -p deploy/alerts/grafana-managed

# client-side sanity check before pushing
gcx resources validate -p deploy/alerts/grafana-managed
```

> `gcx resources validate` reports that `alertrules.rules.alerting.grafana.app`
> **does not support server-side dry-run** - it only confirms the manifests parse
> and that the kind is served by the target instance. It does not check the spec.
> `gen/validate_manifests.py` is what checks the spec, offline, and it is the one
> wired into CI.

Anything that speaks the Grafana app-platform API works too - `kubectl` against
the Grafana API server, or the Terraform
`grafana_apps_rules_alertrule_v0alpha1` / `..._recordingrule_v0alpha1` resources,
which take the same spec.

Wire the `severity` label into your notification policy. The closed set is
`critical` / `warning` / `info` / `advisory`, enforced by `alert()` in
`gen/build_rules.py` -- a value outside it is a build error rather than a rule
that silently routes nowhere. `advisory` is used as a severity by 11 rules. Treat
the `advisory` and `info` severities as non-paging.

The pack uses "advisory" for the **severity label** above (11 rules) and the
**evaluation policy**
`advisory` in `gen/build_rules.py`'s POLICY table (26 rules), which sets
noDataState/execErrState to Ok/Ok because neither absence nor a transient error
is actionable for that rule. A rule can carry `policy="advisory"` and report
`severity="warning"`, and most of the 26 do.

Thresholds, `for:` windows and the enabled/paused split all live in
`gen/build_rules.py`.

## Validating locally

```bash
# 1. regenerate + validate the shipped manifests
uv run --locked python deploy/alerts/gen/build_rules.py --out deploy/alerts/grafana-managed
uv run --locked python deploy/alerts/gen/validate_manifests.py

# 2. generator + manifest contract tests
uv run --locked python -m unittest discover -s deploy/alerts/gen -t deploy/alerts/gen

# 3. EXECUTE the committed Prometheus-compatible rules
just gen promrules
promtool check rules deploy/alerts/prometheus/tailscale2otel.rules.yaml
promtool test rules deploy/alerts/tests/*.yaml
```

Step 3 is the only one that runs the expressions rather than reading them. Add a
case to [`tests/`](tests/) whenever a rule's *semantics* - not just its threshold
- are the thing that could be wrong: absence handling, counter resets, label
preservation, and "healthy zero versus absent" are the four classes already
covered.

## Verifying what is actually deployed

`gcx resources push` is **additive**. It creates and updates, but it never deletes - so a rule
removed from this repo keeps evaluating on the stack indefinitely, firing against an expression
nobody maintains any more. Nothing in the normal workflow tells you that happened.

```sh
uv run --locked python scripts/verify_deployment.py          # read-only, against the current gcx context
uv run --locked python scripts/verify_deployment.py --json   # machine-readable summary
```

It compares the deployed rules with the manifests in `grafana-managed/` and reports three kinds of
drift:

| finding | meaning | fix |
| --- | --- | --- |
| **missing** | in this repo, not on the stack | `gcx resources push -p deploy/alerts/grafana-managed` |
| **orphaned** | on the stack, deleted from this repo | delete by hand - push will not remove it |
| **drifted** | same rule name, different behaviour | push (re-applies the repo's definition) |

Drift compares only the fields that change behaviour - `title`, `noDataState`, `execErrState`,
`for`, `paused`, `labels`. Grafana adds server-side fields (uid, version, timestamps, provenance)
that differ on every pull, and comparing those would report everything as drifted forever.

Exit code is `0` when the deployment matches, `1` on drift, `2` when Grafana cannot be reached.
The script is **read-only** - it never pushes and never mutates. Output is safe to paste into an
issue: only rule names, counts and field names are printed, never expressions, annotations,
datasource UIDs or folder UIDs.

A worked example of why this matters: the first run against a real stack found one orphaned rule
left over from an earlier release, and 77 rules still carrying the old global fail-open
`execErrState` from before per-rule evaluation policy (#388) - meaning a query error was still
being read as OK on the deployed copies long after the repo had fixed it.

### Verifying post-publication evaluation

The deployment comparison above checks desired state only. It does not prove that Grafana's ruler
has scheduled the newly published rules. `gen/verify_evaluations.py` consumes a direct ruler
read-back and gates every shipped, unpaused rule on a nonzero evaluation timestamp at or after the
publication boundary and within a bounded freshness window. It records `state`, `health`,
`lastEvaluation`, and `lastError` for every shipped rule, including paused rules and fresh no-data
results.

The root deployment wrapper owns the authenticated read-back and should call
`wait_for_evaluations` after recording the publication completion time. Use Grafana's
Prometheus-compatible runtime endpoint, not the ruler configuration endpoint (which has no
evaluation timestamps):

```text
/api/prometheus/grafana/api/v1/rules
```

That runtime model declares `lastError` with `omitempty`, so a complete Prometheus runtime rule
that omits the field records an empty error. Other response shapes must carry the field explicitly
and still fail closed when it is missing.

The supported task-surface form verifies one saved JSON response and fails closed when the
publication boundary is omitted:

```bash
just verify-rule-evaluations \
  2026-09-01T19:00:00Z \
  /tmp/grafana-ruler-rules.json
```

An initial zero timestamp is an expected transient observation immediately after a push, not a
pass. The bounded polling wrapper retries it; if any required rule is still missing, zero, stale,
pre-publication, invalid, or runtime-paused when the deadline expires, the result is nonzero.
