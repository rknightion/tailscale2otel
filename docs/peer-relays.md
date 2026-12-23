---
description: Monitor Kubernetes PeerRelay replica coverage, scrape health and forwarded traffic with Prometheus or the tailscale2otel node metrics collector.
kind: guide
reader: operator
---

# Monitor Kubernetes peer relays

Use the operator's ServiceMonitor if you already run Prometheus Operator. For an OTLP-only
installation, use the existing `node_metrics` collector with one reachable metrics URL per
replica. Both paths can show scrape health and forwarded traffic. To detect a missing replica,
compare the observations with an independent list of expected replicas.

## Choose one scrape owner

With Tailscale v1.106 or later, set `spec.proxyClass` on the `PeerRelay` and enable
`spec.metrics.enable` on that `ProxyClass`. Each replica serves client metrics over HTTP at
`<pod-ip>:9002/metrics`. The operator creates `peerrelay-<name>-metrics` in its own namespace,
with a `metrics` port selecting all replica pods. With `spec.metrics.serviceMonitor.enable`, it
also creates a same-name ServiceMonitor. The `ts_proxy_type` Service label is `peerrelay` and
the monitor transfers it and `ts_proxy_parent_name` to target labels. The parent is cluster
scoped, so there is no `ts_proxy_parent_namespace` target label. Schedule a maintenance window
for enabling or disabling metrics, which restarts the replicas and can interrupt relay traffic.
[PeerRelay metrics setup](https://tailscale.com/docs/kubernetes-operator/manage-and-configure/expose-metrics#peerrelay-metrics) ·
[Operator release notes](https://tailscale.com/changelog/#2026-12-02-kubernetes-operator) ·
[Operator metrics implementation](https://github.com/tailscale/tailscale/commit/9eea2c890c)

| Scrape owner | Replica target and access |
|---|---|
| Prometheus Operator | Install the ServiceMonitor custom resource definition and ensure Prometheus selects the monitor by namespace and labels. Prometheus discovers the individual endpoints behind the Service. Allow the scraper to reach pod TCP port 9002 through your network policies and routing. The Prometheus Operator needs read access to the ServiceMonitors it reconciles. Prometheus needs `get`, `list` and `watch` on Services, Pods and the selected discovery resource (`endpoints` or `discovery.k8s.io/endpointslices`) in the operator namespace. |
| tailscale2otel over OTLP | Leave `serviceMonitor` disabled and configure `collectors.node_metrics.targets` with one replica-specific URL and stable `instance` alias per pod. Use a routable replica-specific address, such as an individually resolved pod address, and update the mapping on replacement if the address changes. Static HTTP targets need network access and zero Kubernetes API permissions. The standard tailnet node path uses `--webclient` and TCP port 5252 with a tailnet grant. The built-in tailnet device discovery and port overrides use tailnet addresses. Changing the port alone does not make a pod-IP listener reachable. |

[Prometheus RBAC](https://prometheus-operator.dev/docs/platform/rbac/) ·
[ServiceMonitor selectors and port](https://prometheus-operator.dev/docs/api-reference/api/#monitoring.coreos.com/v1.ServiceMonitor) ·
[Node metrics configuration](node-metrics.md#wiring-up-the-scraper)

For the OTLP path, replace the two example hosts with addresses that each reach a single replica
from the exporter. These aliases are used in the dashboard queries below. `metric_deny` keeps the
curated signals and avoids ingesting another copy of the raw `tailscaled_*` families.

```yaml
collectors:
  node_metrics:
    enabled: true
    metric_deny: ['tailscaled_.*']
    targets:
      - url: http://relay-0.metrics.example:9002/metrics
        instance: relay-0
      - url: http://relay-1.metrics.example:9002/metrics
        instance: relay-1
```

A scrape of the shared metrics Service address can reach different backends between requests.
Use per-replica targets so a stable identity tracks one counter and one scrape outcome. Check
Prometheus active targets for a single endpoint per replica, including on dual-stack clusters.
A static entry takes precedence over a discovered target at the same URL. Two static entries
with different effective instances scrape that URL separately and can double-count traffic.
Different URLs for the same pod and separate collectors can also double-count. Exclude these
replicas from other scrape jobs and from the exporter's broader tailnet discovery when
Prometheus already scrapes them.
[Prometheus jobs and instances](https://prometheus.io/docs/concepts/jobs_instances/) ·
[Prometheus active targets API](https://prometheus.io/docs/prometheus/latest/querying/api/#targets)

Use a bounded replica alias and stable cluster scope. IP addresses and pod UIDs churn between
rollouts. Keep addresses, node names and credentials out of shared dashboards and logs. In the
exporter, `metric_allow`, `metric_deny` and `drop_labels` trim raw forwarded series. Curated
series and scrape health remain available independently of those filters. Keep the bounded
transport and state dimensions when you need that breakdown. The OTLP `tailscale_node` label
holds the configured replica alias. Prometheus `instance` on OTLP-ingested metrics may instead
identify the exporter process. [Node metrics reference](metrics.md#node-metrics-scraper) ·
[OpenTelemetry name and resource mapping](https://opentelemetry.io/docs/specs/otel/compatibility/prometheus_and_openmetrics/#otlp-metric-points-to-prometheus)

## Interpret missing, failed and idle replicas

| Observation | Meaning and next check |
|---|---|
| Expected replica has no fresh health series | Check Prometheus Targets for a pending or dropped target, ServiceMonitor selectors and the Service's endpoints, or check the exporter's configured and active targets. Allow time for the first scrape and for a departed series to age out. |
| Target is present and `up` or `tailscale_node_up_ratio` is `0` | The last scrape failed. Check the target's address, network reachability and `/metrics` response. |
| Target is present and healthy with a counter rate of zero | The replica is idle over the measured window. A healthy target with no rate sample has unknown traffic. The exporter emits no delta for the first scrape or an unchanged counter. It may have no traffic series for a replica that has never forwarded a packet. |
| Discovery refresh failed | The exporter retains its prior active set while retrying. Check `tailscale2otel_nodemetrics_discovery_success_ratio` alongside target health if dynamic node discovery is enabled. `tailscale2otel_nodemetrics_discovery_targets` counts the whole active static and discovered union. |
| Inventory or telemetry source is unavailable | Show coverage as unknown. A list derived from the scrape targets omits exactly the replicas the comparison needs to detect. |

Use the desired replica count from `PeerRelay.spec.replicas` for a count comparison. To name
missing replicas, use an independent list of expected pod names or aliases from deployment
configuration. `PeerRelay.status.endpoints` can include several advertised addresses for one
replica and is unsuitable as a replica count. Confirm the collector and inventory source are
current before interpreting a missing time series as a discovery problem.
[Tailscale PeerRelay addressing](https://tailscale.com/docs/kubernetes-operator/peer-relay#static-endpoints) ·
[Prometheus staleness](https://prometheus.io/docs/prometheus/latest/querying/basics/#staleness)

## Use the Grafana dashboard

For OTLP, open **Tailscale2OTel / Tailnet → Network & service telemetry → Node Metrics**
and expand **PeerRelay replica coverage and traffic**. Select the Prometheus data source
that receives the exporter metrics and the desired replica inventory.

Publish a `peerrelay_expected_replica` gauge with value `1` for each desired replica.
Build this inventory from your deployment configuration, such as the planned pod
ordinals for `PeerRelay.spec.replicas`. Keep it independent of the current scrape targets.
Send the complete inventory to the data source on each refresh. The following example
uses the Prometheus exposition format.

```text
# TYPE peerrelay_expected_replica gauge
peerrelay_expected_replica{peerrelay_group="example",tailscale_tailnet="example.net",tailscale2otel_provider="tailscale",tailscale_node="relay-0"} 1
peerrelay_expected_replica{peerrelay_group="example",tailscale_tailnet="example.net",tailscale2otel_provider="tailscale",tailscale_node="relay-1"} 1
```

Use a stable `peerrelay_group` for the replica set. Match `tailscale_tailnet` and
`tailscale2otel_provider` to the exported labels, and match each `tailscale_node` to its
configured target alias. Use one authoritative exporter per tailnet and provider in the selected
data scope. Give each replica a unique alias within that scope. Keep the exporter and inventory
series visible under the same dashboard filters.

The row uses a 180-second freshness window for the inventory, target health and the
node-metrics collector's last completed run. Keep the collector, export and inventory refresh
cadences within that budget and leave `self_observability.enabled` on. If the inventory is
unavailable, the row has no replica counts. If only collection is stale, the desired count
remains visible and observed and healthy read **Unknown**.

- **Expected** counts the desired aliases. **Observed** counts those with a single fresh
  scrape result and includes failed scrapes. **Healthy** counts successful scrapes.
- **Missing** means a desired alias has no fresh health sample while the collector is current.
  **Down** means a fresh scrape failed. **Duplicate** means multiple fresh scrape series use
  the same alias. A duplicate contributes only to the expected count.
- Compare **Observed forwarded bytes/s** with the scrape state to identify an idle replica.
  A measured zero means idle traffic. A healthy replica without enough counter samples has
  no rate.
- **Share of observed traffic** compares only measurable traffic from healthy expected
  replicas within each relay group. A lone measured replica can account for 100%. A group
  has no share values when its measured total is zero.

Keep the Grafana Prometheus data source scrape interval aligned with the metric export
cadence so `$__rate_interval` includes enough counter samples. For native ServiceMonitor
scrapes, use the Prometheus queries below.

## PromQL examples

Use a data source scoped to one cluster and one scrape owner. For the Prometheus example, verify
that your active targets carry `ts_proxy_type`, `ts_proxy_parent_name` and a stable `pod` label.
Use the two expected pod names from your deployment in place of `relay-0` and `relay-1`. For
OTLP, use your configured replica aliases and add the exporter and tailnet selectors when the
data source holds multiple exporters or tailnets.

**Last scrape and coverage.** Use the following instant queries. Prometheus also reports
failed scrapes as `0`. Check duplicate targets with `count by (pod)` over the same `up` selector
and investigate counts above one.

```promql
up{ts_proxy_type="peerrelay",ts_proxy_parent_name="example",pod!="",tailscale_node=""}
```

```promql
tailscale_node_up_ratio{tailscale_node=~"relay-0|relay-1"}
```

For two fixed OTLP aliases, this lists missing observations while keeping a recent failed scrape
in the observed set. The `180` second threshold is an example for one-minute collection and
export. Adjust it to allow for your intervals and delivery delay. Use this result only while
exporter collection and delivery are known to be current. Replace the literal inventory with an independently
maintained metric for fleets that change. For native Prometheus, use the same expression shape
with the verified `pod` values, raw `up` selector and Prometheus scrape freshness budget.
[Prometheus set operators](https://prometheus.io/docs/prometheus/latest/querying/operators/#logical-set-binary-operators)

```promql
(
  label_replace(vector(1), "tailscale_node", "relay-0", "__name__", ".*")
  or label_replace(vector(1), "tailscale_node", "relay-1", "__name__", ".*")
)
unless on (tailscale_node)
  (time() - timestamp(tailscale_node_up_ratio{tailscale_node=~"relay-0|relay-1"}) < 180)
```

**Forwarded bytes per second by replica.** Use `rate` before summing the transport pairs so each
counter reset is handled independently. Configure Grafana's scrape interval for the data
source or Min step to match the scrape cadence (the metric export cadence on the OTLP path).
`$__rate_interval` provides room for the samples `rate` needs. Keep gaps for missing data.
[Prometheus `rate`](https://prometheus.io/docs/prometheus/latest/querying/functions/#rate) ·
[Grafana rate interval](https://grafana.com/docs/grafana/latest/datasources/prometheus/template-variables/#use-__rate_interval)

```promql
sum by (pod) (
  rate(tailscaled_peer_relay_forwarded_bytes_total{
    ts_proxy_type="peerrelay",ts_proxy_parent_name="example",pod!="",tailscale_node=""
  }[$__rate_interval])
)
```

```promql
sum by (tailscale_node) (
  rate(tailscale_node_peer_relay_io_bytes_total{tailscale_node=~"relay-0|relay-1"}[$__rate_interval])
)
```

For a traffic-share panel, divide the per-replica byte rates by their sum, with the denominator
filtered to positive totals. For example, if you record the OTLP expression as
`peer_relay:forwarded_bytes_per_second` using a fixed rate window, use this query for the share.

```promql
peer_relay:forwarded_bytes_per_second
/ scalar(sum(peer_relay:forwarded_bytes_per_second) > 0)
```

Scope the recording rule and the share panel to the same relay group. Show coverage alongside
the share and label the denominator as **observed relay traffic**. A lone visible replica can
account for 100% of observed traffic while a second target is missing. Use the analogous
`tailscaled_peer_relay_forwarded_packets_total` or `tailscale_node_peer_relay_packets_total`
for packet rate. Use `tailscaled_peer_relay_endpoints` grouped by `pod` and `state`, or
`tailscale_node_peer_relay_endpoints_ratio` grouped by `tailscale_node` and
`tailscale_peer_relay_state`, for open and connecting tunnel counts. Filter gauges and rates to
currently healthy targets for a live view to avoid showing old samples after a scrape failure.
[Tailscale client metrics](https://tailscale.com/docs/reference/tailscale-client-metrics#peer-relay-servers)

### Drops and saturation

The general client drop counters (`tailscaled_inbound_dropped_packets_total` and
`tailscaled_outbound_dropped_packets_total`) describe node packet drops by reason. The curated
`tailscale_node_packets_dropped_total` keeps direction and a bounded reason. Treat these as
node context, since they do not measure loss in the peer relay forwarding path. The documented
relay metrics report forwarded bytes, packets and endpoint state. They expose neither a relay
forwarding drop counter nor a capacity denominator. An uneven distribution or a growing
`connecting` count warrants investigation. Quantifying saturation requires independent resource
or network measurements such as CPU throttling or socket drops.
[Tailscale drop counters](https://tailscale.com/docs/reference/tailscale-client-metrics#dropped-packets)
