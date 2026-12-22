"""Replica coverage from deployment inventory and verified OTLP observations."""

from builder import RI, bargauge_opts, panel, prom_t, row, sel, stat_opts, vmap

EXPECTED_METRIC = "peerrelay_expected_replica"
UP_METRIC = "tailscale_node_up_ratio"
BYTES_METRIC = "tailscale_node_peer_relay_io_bytes_total"
FRESH_SECONDS = 180
SCOPE = "tailscale_tailnet, tailscale2otel_provider"
REPLICA = f"{SCOPE}, tailscale_node"
GROUP = f"{SCOPE}, peerrelay_group"
GROUP_LEGEND = "{{tailscale_tailnet}} / {{tailscale2otel_provider}} / {{peerrelay_group}}"
REPLICA_LEGEND = GROUP_LEGEND + " / {{tailscale_node}}"
NODE_LABELS = 'tailscale_tailnet!="", tailscale2otel_provider!="", tailscale_node!=""'


def fresh(metric):
    return f"({metric} and (time() - timestamp({metric}) < {FRESH_SECONDS}))"


def peerrelay_row():
    selector = sel(EXPECTED_METRIC, NODE_LABELS + ', peerrelay_group!=""')
    expected = f"(max by ({GROUP}, tailscale_node) ({fresh(selector)} == 1))"
    heartbeat = sel(
        "tailscale2otel_scrape_last_timestamp_seconds",
        'io_m7kni_exporter_collector_name="nodemetrics"',
    )
    source = f"(time() - {heartbeat} < {FRESH_SECONDS})"
    current = f"({expected} and on ({SCOPE}) {source})"
    up = fresh(sel(UP_METRIC, NODE_LABELS))
    duplicates = f"(count by ({REPLICA}) ({up}) > 1)"
    unique = f"({up} unless on ({REPLICA}) {duplicates})"
    observed = f"({current} and on ({REPLICA}) {unique})"
    healthy = f"({current} and on ({REPLICA}) ({unique} == 1))"
    zero = f"(count by ({GROUP}) ({current}) * 0)"
    unknown = f"(count by ({GROUP}) ({expected} unless on ({SCOPE}) {source}) * 0 - 1)"
    coverage = " or ".join(
        f'label_replace({expr}, "peerrelay_coverage", "{kind}", "__name__", ".*")'
        for kind, expr in (
            ("Expected", f"count by ({GROUP}) ({expected})"),
            ("Observed", f"count by ({GROUP}) ({observed}) or {zero} or {unknown}"),
            ("Healthy", f"count by ({GROUP}) ({healthy}) or {zero} or {unknown}"),
        )
    )
    # Preserve the inventory labels. Map only real scrape observations to up/down.
    state = (
        f"({current} * on ({REPLICA}) group_left() max by ({REPLICA}) ({unique})) "
        f"or (({current} * 2) and on ({REPLICA}) {duplicates}) or ({current} * -1)"
    )
    # Match the full scrape series identity before summing transports, so traffic
    # from a different exporter cannot ride on the current owner's healthy scrape.
    bytes_rate = (
        f"rate({sel(BYTES_METRIC, NODE_LABELS)}[{RI}]) "
        "and ignoring (tailscale_peer_relay_transport_in, tailscale_peer_relay_transport_out) "
        f"({unique} == 1)"
    )
    traffic = f"({current} * on ({REPLICA}) group_left() sum by ({REPLICA}) ({bytes_rate}))"
    share = f"{traffic} / on ({GROUP}) group_left() (sum by ({GROUP}) ({traffic}) > 0)"

    return row(
        "PeerRelay replica coverage and traffic",
        [
            (
                panel(
                    "PeerRelay replica coverage",
                    "stat",
                    [
                        prom_t(
                            coverage,
                            legend="{{peerrelay_coverage}} · " + GROUP_LEGEND,
                            instant=True,
                        )
                    ],
                    mappings=vmap({"-1": {"text": "Unknown"}}),
                    options=stat_opts(color="none", text="value_and_name"),
                    novalue="Unknown",
                    desc="Expected counts require fresh deployment inventory. Observed includes "
                    "failed scrapes. Observed and healthy counts require a current node-metrics "
                    "collector run and exclude aliases with multiple fresh health series. "
                    "When empty: Publish fresh desired replica inventory for the selected scope.",
                    late=True,
                ),
                12,
                5,
            ),
            (
                panel(
                    "PeerRelay replica scrape state",
                    "stat",
                    [prom_t(state, legend=REPLICA_LEGEND, instant=True)],
                    mappings=vmap(
                        {
                            "-1": {"text": "Missing", "color": "orange"},
                            "0": {"text": "Down", "color": "red"},
                            "1": {"text": "Healthy", "color": "green"},
                            "2": {"text": "Duplicate", "color": "orange"},
                        }
                    ),
                    options=stat_opts(text="value_and_name"),
                    novalue="Unknown",
                    desc="Missing means the expected alias has no fresh health series. Down "
                    "means a fresh scrape failed. Duplicate means multiple fresh series used "
                    "the same alias. Healthy describes scrape success. When empty: Check "
                    "desired replica inventory and recent node-metrics collector runs.",
                    late=True,
                ),
                12,
                5,
            ),
            (
                panel(
                    "PeerRelay observed forwarded bytes/s",
                    "bargauge",
                    [prom_t(traffic, legend=REPLICA_LEGEND, instant=True)],
                    unit="Bps",
                    min_=0,
                    options=bargauge_opts(mode="basic"),
                    novalue="Unknown",
                    desc="Forwarded byte rate for expected replicas with one fresh, successful "
                    "scrape. A measured zero indicates idle traffic. Replicas without enough "
                    "counter samples are omitted. When empty: Check replica coverage and "
                    "the number of counter samples in the rate window.",
                    late=True,
                ),
                12,
                6,
            ),
            (
                panel(
                    "PeerRelay share of observed traffic",
                    "bargauge",
                    [prom_t(share, legend=REPLICA_LEGEND, instant=True)],
                    unit="percentunit",
                    min_=0,
                    max_=1,
                    options=bargauge_opts(mode="basic"),
                    desc="Each measured replica's fraction of forwarded bytes per second in its "
                    "relay group. A lone reporting replica can carry all observed traffic. "
                    "Share is undefined when the group's measured total is zero.",
                    late=True,
                ),
                12,
                6,
            ),
        ],
        collapse=True,
    )
