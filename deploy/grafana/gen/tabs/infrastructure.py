"""External Prometheus scrapes and gateway probes for the exporter deployment."""

from builder import (
    DASHBOARD,
    RI,
    panel,
    prom_t,
    raw_sentinel,
    row,
    sentinel,
    stat_opts,
    thr,
    ts_custom,
    ts_opts,
    vmap,
)
from maps import UP_MAP, bool_map

PULL = '{job="tailscale2otel-pull"}'
SIDECAR = '{job="tailscale2otel-sidecar"}'
SCRAPES = '{job=~"tailscale2otel-(pull|sidecar)"}'
DNS = '{job="tailscale2otel-gateway-dns"}'
HTTPS = '{job="tailscale2otel-gateway-https"}'
PROBES = '{job=~"tailscale2otel-gateway-(dns|https)"}'

REPLICA = "{{cluster}} {{namespace}} {{pod}} {{instance}}"
GATEWAY = "{{cluster}} {{job}}"


def _rates(metric, dimension):
    """Keep both directions even if their other labels and values are identical."""
    return " or ".join(
        f"label_replace(sum by (cluster, namespace, pod, instance, {dimension}) "
        f"(rate(tailscaled_{direction}_{metric}{SIDECAR}[{RI}])), "
        f'"direction", "{direction}", "", "")'
        for direction in ("inbound", "outbound")
    )


def _probe(metric, jobs, aggregate):
    # A failed scrape may leave the previous result in the lookback window.
    # Match each target before dropping its address from the output labels.
    return (
        f"{aggregate} by (cluster, namespace, job) ({metric}{jobs} "
        f"and on (cluster, namespace, job, instance) (up{jobs} == 1))"
    )


def _status(slot, title, expr, legend, desc, mappings=UP_MAP):
    return (
        panel(
            title,
            "stat",
            [prom_t(expr, legend=legend, instant=True)],
            mappings=mappings,
            thresholds=thr([(None, "red"), (1, "green")]),
            options=stat_opts(text="value_and_name"),
            novalue="No observation",
            desc=desc,
            late_slot=slot,
        ),
        8,
        7,
    )


def _history(slot, title, expr, legend, unit, desc, width=8):
    return (
        panel(
            title,
            "timeseries",
            [prom_t(expr, legend=legend)],
            unit=unit,
            min_=0,
            custom=ts_custom(),
            options=ts_opts(),
            desc=desc,
            late_slot=slot,
        ),
        width,
        7,
    )


def tab_infrastructure(scope):
    # Test for series presence. A failed scrape (up == 0) still warrants the tab.
    raw_sentinel(
        "has_infrastructure",
        'query_result(count(up{job=~"tailscale2otel-(pull|sidecar|gateway-dns|gateway-https)"}))',
        DASHBOARD,
    )
    sentinel("has_infrastructure_scrapes", f"up{SCRAPES}", scope)
    sentinel("has_infrastructure_sidecar", f"up{SIDECAR}", scope)
    sentinel("has_infrastructure_probes", f"up{PROBES}", scope)

    scrapes = [
        _status(
            50,
            "Exporter metrics scrape",
            f"up{PULL}",
            REPLICA,
            "Latest Prometheus scrape of each exporter metrics listener. A missing target has no observation.",
        ),
        _status(
            51,
            "Sidecar metrics scrape",
            f"up{SIDECAR}",
            REPLICA,
            "Latest Prometheus scrape of each Tailscale sidecar. A failed scrape can leave the sidecar panels empty.",
        ),
        _history(
            52,
            "Exporter and sidecar scrape time",
            f"scrape_duration_seconds{SCRAPES}",
            "{{job}} " + REPLICA,
            "s",
            "Time Prometheus spent scraping each exporter and sidecar, including failed attempts.",
        ),
    ]
    sidecar = [
        _history(
            53,
            "Sidecar health messages",
            f"tailscaled_health_messages{SIDECAR}",
            "{{type}} " + REPLICA,
            "short",
            "Number of active health messages reported by each sidecar. Check the affected sidecar for details.",
            width=12,
        ),
        (
            panel(
                "Sidecar home DERP region ID",
                "stat",
                [prom_t(f"tailscaled_home_derp_region_id{SIDECAR}", legend=REPLICA, instant=True)],
                unit="none",
                decimals=0,
                options=stat_opts(text="value_and_name"),
                novalue="No observation",
                desc="Numeric ID of the preferred Tailscale relay region for each reporting sidecar.",
                late_slot=54,
            ),
            12,
            7,
        ),
        _history(
            55,
            "Sidecar traffic by path",
            _rates("bytes_total", "path"),
            "{{direction}} {{path}} " + REPLICA,
            "Bps",
            "Inbound and outbound bytes per second for each sidecar and network path.",
            width=12,
        ),
        _history(
            56,
            "Sidecar packet drops by reason",
            _rates("dropped_packets_total", "reason"),
            "{{direction}} {{reason}} " + REPLICA,
            "pps",
            "Packets dropped per second by direction and reason. A sidecar may omit counters until the first drop.",
            width=12,
        ),
    ]
    outcome = bool_map("Failed", "Passed")
    probes = [
        _status(
            57,
            "Gateway probe collection",
            f"min by (cluster, namespace, job) (up{PROBES})",
            GATEWAY,
            "Whether Prometheus could collect all probes for each job. A collection failure leaves the affected result unknown.",
        ),
        _status(
            58,
            "Gateway DNS resolution",
            _probe("probe_success", DNS, "min"),
            GATEWAY,
            "Whether all observed DNS checks passed. Check probe collection for missing results.",
            outcome,
        ),
        _status(
            59,
            "Gateway HTTPS reachability",
            _probe("probe_success", HTTPS, "min"),
            GATEWAY,
            "Whether all observed HTTPS checks passed. Check probe collection for missing results.",
            outcome,
        ),
        _history(
            60,
            "Gateway probe duration",
            _probe("probe_duration_seconds", PROBES, "max"),
            GATEWAY,
            "s",
            "Longest observed DNS or HTTPS check per cluster and probe job, including failed checks.",
        ),
        (
            panel(
                "Gateway HTTPS response code",
                "stat",
                [
                    prom_t(
                        _probe("probe_http_status_code", HTTPS, "max"), legend=GATEWAY, instant=True
                    )
                ],
                unit="none",
                decimals=0,
                mappings=vmap({"0": {"text": "No response", "color": "text", "index": 0}}),
                options=stat_opts(text="value_and_name"),
                novalue="No observation",
                desc="Highest current HTTP status code among collected HTTPS probes. Zero means the probe received no HTTP response.",
                late_slot=61,
            ),
            8,
            7,
        ),
        (
            panel(
                "Gateway certificate time remaining",
                "stat",
                [
                    prom_t(
                        f"clamp_min({_probe('probe_ssl_earliest_cert_expiry', HTTPS, 'min')} - time(), 0)",
                        legend=GATEWAY,
                        instant=True,
                    )
                ],
                unit="s",
                thresholds=thr([(None, "red"), (7 * 86400, "orange"), (30 * 86400, "green")]),
                options=stat_opts(text="value_and_name"),
                novalue="No certificate observed",
                desc="Time until the earliest observed certificate expires. Zero indicates expiry. A missing certificate has no observation.",
                late_slot=62,
            ),
            8,
            7,
        ),
    ]
    return [
        row("Prometheus scrape health", scrapes, present="has_infrastructure_scrapes"),
        row("Tailscale sidecars", sidecar, present="has_infrastructure_sidecar"),
        row("Gateway probes", probes, present="has_infrastructure_probes"),
    ]
