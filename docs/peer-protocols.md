# Peer protocol coverage from a local observer

An opt-in collector can report the last protocol observed by one Tailscale node
for each peer in its local status. This assessment defines the measure and
provides a synthetic replay. Collection and dashboard delivery are proposed.

## What local status can tell you

Tailscale v1.106.5 introduced `Peer.LastProtocol`. The v1.106.6 and v1.106.7
status definitions preserve the behaviour. The observer's daemon fills the
field from the current session if one exists and otherwise retains the last
established session's protocol. A disconnected peer can therefore still
contribute a known observation while it remains in status. If no session has
been established since the observer's daemon started or since the peer's node
key changed, the field can be absent. The active-session `Protocol` appeared
in v1.106.4 and can be empty once the session ends. Interpret the historical
measure using `LastProtocol` alone, including when v1.106.4 returns only
`Protocol`. [Release notes](https://tailscale.com/changelog/#2026-12-11-client) ·
[v1.106.4 status](https://github.com/tailscale/tailscale/blob/v1.106.4/ipn/ipnstate/ipnstate.go) ·
[v1.106.5 status](https://github.com/tailscale/tailscale/blob/v1.106.5/ipn/ipnstate/ipnstate.go) ·
[v1.106.6 status](https://github.com/tailscale/tailscale/blob/v1.106.6/ipn/ipnstate/ipnstate.go) ·
[v1.106.7 status](https://github.com/tailscale/tailscale/blob/v1.106.7/ipn/ipnstate/ipnstate.go) ·
[Daemon status assembly](https://github.com/tailscale/tailscale/blob/v1.106.5/ipn/ipnlocal/local.go#L1553-L1617).

| Reported `LastProtocol` | Aggregate class |
| --- | --- |
| `wg-v1-ts-pqh-v1` | `hybrid` |
| `wg-v1` | `wireguard_v1` |
| Absent, empty, or any other string | `unknown` |

Count each entry in the status `Peer` map once per successful poll. The map
uses each peer's current public key and has a separate `Self` field. The
denominator includes offline peers present in the map and peers with unknown
observations. A peer absent from the map contributes nothing to that poll.
Different observers can see the same peer and report different last protocols.
The aggregate counts discard peer identity, so they cannot produce a
deduplicated count of devices across observers.
[Tailscale status model](https://github.com/tailscale/tailscale/blob/v1.106.5/ipn/ipnstate/ipnstate.go#L28-L84).

Changes in the trend can reflect session history, changes to the visible peer
set, daemon restarts or peer key changes. Read it as the observer's latest
reported history. It cannot establish tailnet-wide adoption, peer capability,
the protocol on a particular flow, or the number of active sessions.

## Access and deployment

The supported Tailscale Go client's `Status` method reads
`GET /localapi/v0/status` with peers enabled. The handler checks local read
permission and returns 403 when it is denied. On Linux, a permitted Unix socket
connection has read access and the daemon evaluates write permission
separately from the caller's local identity. Use a dedicated non-root identity
with read access and verify the effective permissions inside the deployment.
Granting operator privileges gives the caller broader daemon management access.
This source requires no extra control-plane API requests or authorisation
scopes. The Tailscale daemon version governs the field, and a Headscale control
plane alone cannot provide the signal.
[LocalAPI client](https://github.com/tailscale/tailscale/blob/v1.106.5/client/local/local.go#L730-L758) ·
[Status handler](https://github.com/tailscale/tailscale/blob/v1.106.5/ipn/localapi/localapi.go#L798-L813) ·
[Daemon permissions](https://github.com/tailscale/tailscale/blob/v1.106.5/ipn/ipnserver/server.go#L302-L332) ·
[Linux operator permissions](https://tailscale.com/docs/reference/troubleshooting/linux/linux-operator-permission).

Start with a Linux host process or a container co-located with the chosen
daemon. A container needs the daemon's Unix socket through a mount or a shared
volume with a companion daemon. The Tailscale container defaults to
`/var/run/tailscale/tailscaled.sock`. Deployments can override that path.
A read-only filesystem mount limits changes to the mounted files. The daemon
still authorises requests based on the connecting identity. Mount only the
socket location, without the daemon's state or credentials, and account for
socket replacement on restart. A Kubernetes host socket mount also requires
node placement and admission approval. Keep the first release Linux-only
until the permissions and transport for other client distributions are tested.
[Tailscale container socket settings](https://tailscale.com/docs/features/containers/docker/docker-params#ts_socket) ·
[Docker bind mounts](https://docs.docker.com/engine/storage/bind-mounts/) ·
[Kubernetes hostPath](https://kubernetes.io/docs/concepts/storage/volume-types/#hostpath).

Each poll reads a peer list whose size grows with the observer's visible peers.
Set a bounded timeout and response budget, and discard the snapshot after
classification. Export three aggregate series per observer, plus the
scheduler's existing scrape health. Use one publisher per observer and a
stable, non-identifying `self_observability.instance_id`. Hostnames, IP
addresses, public keys, user data, status bodies and unrecognised protocol
strings stay out of logs and metric labels. A successful poll with no peers
would emit three zero counts. A denied read, bad response or stopped observer
would clear the counts and report a failed scrape.
[Metric label cardinality guidance](https://prometheus.io/docs/practices/naming/#labels).

## Adoption and coverage queries

Publish the proposed `tailscale.peer.last_protocol.count` as an OpenTelemetry
gauge, with unit `1` and the fixed attribute `tailscale.peer.protocol_class`.
A gauge represents a sampled population that can rise or fall. With Grafana
Cloud's OTLP mapping the queries use
`tailscale_peer_last_protocol_count_ratio`, `tailscale_peer_protocol_class`,
and the observer's `job` and `instance` labels. The raw gauge's value is a
peer count. Compute shares in the panel query.
[OpenTelemetry gauge model](https://opentelemetry.io/docs/specs/otel/metrics/data-model/#gauge) ·
[Grafana Cloud OTLP mapping](https://grafana.com/docs/grafana-cloud/send-data/otlp/otlp-format-considerations/#metrics).

For a Grafana v2 dashboard, scope the view to one observer at a time. Keep
scrape self-observability enabled so the view can show gaps during failures
and after the exporter stops polling. The following is an example expression
for a recording rule named `tailscale:peer_last_protocol_count:fresh`. Use a
freshness limit that covers the poll interval and export delay. The example
uses 120 seconds. A stale sample can still be visible within the backend's
lookback window, so gate the counts on poll success and the age of the last
poll. Poll freshness describes the snapshot and does not date the sessions
recorded in it. [Scrape health metrics](metrics.md) ·
[Prometheus lookback and staleness](https://prometheus.io/docs/prometheus/latest/querying/basics/#staleness).

```promql
tailscale_peer_last_protocol_count_ratio
and on (job, instance)
  (tailscale2otel_scrape_success_ratio{tailscale_collector="peerstatus"} == 1)
and on (job, instance)
  (time() - tailscale2otel_scrape_last_timestamp_seconds{tailscale_collector="peerstatus"} < 120)
```

For **hybrid share of known last protocols**, divide the hybrid count by the
two known counts together. In the examples, `$job` and `$instance` are
single-select observer variables. The positive denominator filter leaves
undefined shares as gaps.

```promql
sum by (job, instance) (
  tailscale:peer_last_protocol_count:fresh{job="$job",instance="$instance",tailscale_peer_protocol_class="hybrid"}
)
/
(
  sum by (job, instance) (
    tailscale:peer_last_protocol_count:fresh{job="$job",instance="$instance",tailscale_peer_protocol_class=~"hybrid|wireguard_v1"}
  ) > 0
)
```

Show **known coverage of observed peers** next to it. Divide the two known
counts by the total including unknown. An observer with only unknown peers
has zero coverage and an undefined hybrid share. A successful empty poll has
two undefined shares. Display counts by class alongside both trends and leave
gaps unconnected, including failed or stale reads.
[PromQL comparison and vector matching](https://prometheus.io/docs/prometheus/latest/querying/operators/) ·
[Grafana time series gap settings](https://grafana.com/docs/grafana/latest/visualizations/panels-visualizations/visualizations/time-series/#connect-null-values).

```promql
sum by (job, instance) (
  tailscale:peer_last_protocol_count:fresh{job="$job",instance="$instance",tailscale_peer_protocol_class=~"hybrid|wireguard_v1"}
)
/
(
  sum by (job, instance) (
    tailscale:peer_last_protocol_count:fresh{job="$job",instance="$instance"}
  ) > 0
)
```

## Prototype and delivery

The [synthetic replay](https://github.com/rknightion/tailscale2otel/blob/main/internal/collector/peerstatus/replay_test.go)
registers a test-only snapshot collector on the existing scheduler. An
in-memory LocalAPI transport supplies HTTP status responses to the collector,
which emits through the existing OpenTelemetry emitter. The replay checks
counts and both denominators through mixed and unchanged observations, an older
daemon, an empty peer map, and failed reads followed by recovery. Scope of
proof is the scheduler and in-memory metric reader. Live socket permissions,
OTLP ingestion and Grafana rendering need delivery tests.

1. Add opt-in Linux collection through the snapshot scheduler and
   process-level metrics provider, once per local daemon. Use the local
   socket with a bounded context and response size. Register the bounded
   signal in the telemetry schema and document the deployment and socket
   permissions. Verify recovery and the absence of raw status data at the
   OTLP output.
2. Add a Grafana v2 view with an observer selector, health, counts and the two
   explicit denominators. Verify queries against synthetic series for two
   observers, empty and unknown-only snapshots, failed reads and staleness.
   Deliver the manifest through the repository's dashboard generator and
   Grafana Git Sync. [Grafana dashboard v2](https://grafana.com/docs/grafana/latest/developer-resources/api-reference/http-api/dashboard/#use-the-v2-schema) ·
   [Grafana Git Sync](https://grafana.com/docs/grafana-cloud/learn-and-build/as-code/).
