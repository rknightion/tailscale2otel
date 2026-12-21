"""Device-reported DERP observations beside public-map change markers."""

from builder import (
    DASHBOARD,
    bargauge_opts,
    panel,
    prom_t,
    row,
    sentinel,
    ts_custom,
    ts_opts,
)

LATENCY_PANEL = "Best latency per DERP region"
DEVICES_PANEL = "Devices per DERP region"

LATENCY = "tailscale_derp_region_latency_min_seconds"
DEVICES = "tailscale_derp_region_devices_ratio"
PREFERRED = "tailscale_derp_region_preferred_ratio"

LEGEND = "{{derp_display}} ({{tailscale_tailnet}})"


def observations(metric):
    # Drop superseded names and match states within the lookback window.
    # A device snapshot stamps all series of this metric at the same time.
    scope = "job, instance, tailscale_tailnet, tailscale2otel_provider"
    latest = (
        f"timestamp({metric}) == on ({scope}) group_left max by ({scope}) (timestamp({metric}))"
    )
    active = f'{metric}{{tailscale_derp_match="active", tailscale_derp_region_id!=""}}'
    # Keep ordinary name-only and unresolved observations separate. Only
    # active matches lose the reported name to form a continuous ID series.
    return (
        f"label_replace(max without (tailscale_derp_region) ({active} and ({latest})), "
        '"derp_display", "ID $1", "tailscale_derp_region_id", "(.+)") or '
        f'label_join(({metric}{{tailscale_derp_match!="active"}} and ({latest})), '
        '"derp_display", " ", "tailscale_derp_region", "tailscale_derp_match")'
    )


def tab_derp_regions(_scope):
    # Device rollups are available without node scraping or per-device gauges.
    sentinel("has_derp_rollup", DEVICES, DASHBOARD)
    return [
        row(
            "Device observations by region",
            [
                (
                    panel(
                        LATENCY_PANEL,
                        "timeseries",
                        [prom_t(observations(LATENCY), legend=LEGEND)],
                        unit="s",
                        custom={**ts_custom(), "spanNulls": False},
                        options=ts_opts(),
                        desc="Lowest latency reported by any device for each region. Only active public matches are compared by ID. "
                        "Read alongside the reporting device count. A public map change "
                        "marker shows when the exporter observed a change by region ID.",
                    ),
                    12,
                    8,
                ),
                (
                    panel(
                        DEVICES_PANEL,
                        "timeseries",
                        [prom_t(observations(DEVICES), legend=LEGEND)],
                        unit="short",
                        custom={**ts_custom(), "spanNulls": False},
                        options=ts_opts(),
                        desc="Number of devices reporting a latency for each region. Only active public matches are compared by ID. "
                        "Equal counts can represent different devices. Missing observations "
                        "leave gaps.",
                    ),
                    12,
                    8,
                ),
                (
                    panel(
                        "Preferred DERP region distribution",
                        "bargauge",
                        [prom_t(observations(PREFERRED), legend=LEGEND, instant=True)],
                        unit="short",
                        options=bargauge_opts(),
                        desc="Latest count of devices reporting each region as preferred. "
                        "The gauge can reach zero while devices still report latency.",
                    ),
                    24,
                    6,
                ),
            ],
        )
    ]
