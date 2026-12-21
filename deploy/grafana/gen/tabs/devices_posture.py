"""tab_devices_posture() — the "Posture & Security" sub-tab of the Devices leaf (#526).

Sentinel scoping (#526): has_device_flags, has_key_expiry_hist, has_posture and
pii_perdevice are declared HERE at TAB scope rather than at DASHBOARD scope — tabs/fleet.py
declared all four dashboard-wide and that module is gone. Two of them are referenced by rows
this module does NOT own: has_posture by tabs/events.py's "Posture logs" row and by
tabs/security.py's "Security posture" / "Device posture log" rows, and pii_perdevice by four
rows in tabs/security.py as well as by both sibling Devices sub-tabs. A row whose gate names
a sentinel that nothing declares in the same scope renders PERMANENTLY HIDDEN — on screen
indistinguishable from a correctly-gated empty row — so each of those modules must declare
the name at its OWN scope. The registry allows one name in two different TAB scopes; it
forbids only the dashboard+tab mix.
"""

from builder import (
    LOKI_TN,
    PII,
    WIN_SLOW,
    autogrid_row,
    barchart_opts,
    hq,
    loki_t,
    lot,
    organize,
    panel,
    pii_sentinel,
    prom_t,
    row,
    sentinel,
    stat_opts,
    thr,
    ts_custom,
    ts_opts,
)

from tabs._devices_common import NO_PER_DEVICE, TP, count_flag, host_drilldown

# Tailnet/provider selectors (#392). Both are real per-series metric LABELS (not resource
# attributes), so a panel filters them straight in the selector — see the note in builder.py.
# allValue ".*" also matches series that carry no such label, so a single-tailnet deployment
# reads exactly as it did before.

# Tailscale SSH and key-expiry state are not concepts every control plane has: Headscale
# emits neither metric at all. Zero-filling them would render "0 problems" for a question
# that was never asked (#385, #392).
_NO_SSH_STATE = (
    "Not reported — needs a control plane that reports Tailscale SSH "
    "state, and the devices collector."
)
_NO_KEY_EXPIRY_STATE = (
    "Not reported — needs a control plane that reports node-key "
    "expiry state, and the devices collector."
)


def posture_history(infra):
    # Selector scoping adds host and ownership matchers to both metrics and OS to
    # inventory. Match by identity so offline hosts count and OS churn cannot
    # multiply a verdict. A missing verdict contributes to neither passes nor fails.
    owner = "tailscale_tailnet, tailscale2otel_provider"
    device = f"{owner}, host_id, host_name"
    check = f"{owner}, tailscale_posture_name"

    def inventory(offset=""):
        return f"count by ({device}) (last_over_time(tailscale_device_online_ratio[10m]{offset}))"

    def evaluated(offset=""):
        return (
            f"min by ({device}, tailscale_posture_name) ("
            f"last_over_time(tailscale_device_posture_passing_ratio[10m]{offset})) "
            f"and on ({device}) {inventory(offset)}"
        )

    current = evaluated()
    coverage = f"count by ({check}) ({current}) / on ({owner}) group_left count by ({owner}) ({inventory()})"
    compliance = f"avg by ({check}) ({current})"
    trend = (
        f'label_replace({coverage}, "measure", "coverage", "", "") or '
        f'label_replace({compliance}, "measure", "compliance", "", "")'
    )
    limits = (
        " Requires cardinality.per_entity.device and server verdicts. Retention, "
        "collection gaps and the 50-name cap can hide observations."
    )
    panels = []
    for window in ("7d", "30d"):
        name = panel(
            f"Posture coverage and compliance ({window})",
            "timeseries",
            [
                prom_t(
                    trend,
                    "{{tailscale_tailnet}} {{tailscale2otel_provider}} {{tailscale_posture_name}} {{measure}}",
                )
            ],
            unit="percentunit",
            min_=0,
            max_=1,
            options=ts_opts(),
            custom=ts_custom(fill=0),
            desc="For each check, coverage is devices with a verdict divided by all selected "
            "devices reporting online or offline in the last ten minutes. This inventory is "
            "the eligible population because policy applicability is unknown. Compliance is "
            "passes divided by evaluated devices only. No evaluations leave a gap. "
            "An absolute dashboard range overrides this trend window." + limits,
            time_from=window,
            late=True,
        )
        panels.append((name, 12, 8))

    # Compare adjacent, non-overlapping buckets before summing. changes() over
    # the whole week would join observations across disappearances.
    delta = f"({current}) - ({evaluated(' offset 10m')})"
    for title, sign in (("New failures", -1), ("Recoveries", 1)):
        events = f"sum by ({check}) ({delta} == bool {sign})"
        ranked = f"sort_desc(sum_over_time(({events})[7d:10m]) > 0)"
        name = panel(
            f"{title} by posture (7d)",
            "table",
            [prom_t(ranked, instant=True, fmt="table")],
            transformations=[
                organize(
                    exclude=infra, rename={"Value": title, "tailscale_posture_name": "Posture"}
                )
            ],
            unit="short",
            desc="Checks ranked by observed transitions in the seven days ending at the "
            "dashboard end. Compares each device's last verdict in adjacent ten-minute "
            "buckets. First sightings, steady verdicts and gaps do not count. Changes "
            "inside a bucket can be missed. Only positive counts appear." + limits,
            late=True,
        )
        panels.append((name, 12, 7))

    duration = f"sort_desc(sum_over_time((1 - ({current}))[7d:10m]) * 600 > 0)"
    name = panel(
        "Time failing by device and posture (7d)",
        "table",
        [prom_t(duration, instant=True, fmt="table")],
        transformations=[
            organize(
                exclude=infra,
                rename={
                    "host_name": "Host",
                    "tailscale_posture_name": "Posture",
                    "Value": "Time failing",
                },
            )
        ],
        overrides=[host_drilldown()],
        unit="s",
        desc="Estimated total time failing in the seven days ending at the dashboard end. "
        "Each ten-minute bucket ending in an observed failure contributes ten minutes, "
        "including separate episodes. Missing buckets contribute nothing. Only devices "
        "with observed failures appear." + limits,
        late=True,
    )
    panels.append((name, 24, 8))
    return row("Posture history", panels, hide_when=["pii_perdevice"])


def tab_devices_posture(scope):
    # Every sentinel this sub-tab's rows reference, declared at THIS tab's scope.
    sentinel("has_device_flags", "tailscale_device_blocks_incoming_connections_ratio", scope)
    sentinel("has_key_expiry_hist", "tailscale_devices_key_expiry_days_count", scope)
    sentinel("has_posture", "tailscale_device_posture_ratio", scope)
    # Both host identity labels can be filtered while fleet totals remain available.
    sentinel(
        "has_public_address_comparisons", "tailscale_devices_public_address_comparable_ratio", scope
    )
    pii_sentinel(
        "pii_perdevice",
        f'({PII}{{category="hostnames"}} == 0) and ignoring(category) ({PII}{{category="node_ids"}} == 0)',
        scope,
    )

    # os_type and host_name stay explicit dropdowns (#526 decision 3): an operator picks
    # from them constantly and a short known option list beats free-form typing. The
    # user/tag/posture-attribute filters they used to sit beside are gone from the query
    # entirely — they folded into the `device_filters` adhoc variable, which injects its
    # own matchers into every query against this datasource, so naming them here as well
    # would filter twice and pin the panel to whatever the deleted variables defaulted to.
    df = f'{{os_type=~"$os_type", host_name=~"$host_name", {TP}}}'

    # Shared infra label exclusion list for instant-vector tables
    _infra = [
        "Time",
        "__name__",
        "job",
        "instance",
        "host_id",
        "service_instance_id",
        "service_name",
        "service_namespace",
    ]

    # B2. Device security flags (#401). Two fleet roll-ups plus five aggregates over
    # per-device gauges. Every panel names its own prerequisite instead of zero-filling:
    # presence alone cannot tell "cardinality.per_entity.device is off" from "this
    # control plane has no such concept", so neither claim is made.
    # Seven same-size (4x5) stats -> AutoGrid, so the row reflows rather than being
    # pinned to a hand-written 24-column split (#526 decision 6).
    secflags = [
        panel(
            "Tailscale SSH enabled (fleet)",
            "stat",
            [prom_t("max({})".format(lot("tailscale_devices_ssh_enabled_ratio", WIN_SLOW)))],
            unit="short",
            options=stat_opts(color="value"),
            novalue=_NO_SSH_STATE,
            desc="Devices accepting Tailscale SSH sessions, from the fleet roll-up "
            "(emitted regardless of cardinality.per_entity.device).",
        ),
        panel(
            "Key expiry disabled (fleet)",
            "stat",
            [
                prom_t(
                    "max({})".format(lot("tailscale_devices_key_expiry_disabled_ratio", WIN_SLOW))
                )
            ],
            unit="short",
            thresholds=thr([(None, "green"), (1, "yellow")]),
            options=stat_opts(color="background"),
            novalue=_NO_KEY_EXPIRY_STATE,
            desc="Devices whose node key never expires. These are invisible to every "
            "key-expiry panel on this tab, so this is the only place they show up.",
        ),
        panel(
            "Tailscale SSH enabled (devices)",
            "stat",
            [prom_t(count_flag(lot("tailscale_device_ssh_enabled_ratio" + df)))],
            unit="short",
            options=stat_opts(color="value"),
            novalue=_NO_SSH_STATE,
            desc="Same count derived from the per-device gauge, so it honours the tab's "
            "OS/host/user/tag filters. Diverging from the fleet roll-up means the filters bite.",
        ),
        panel(
            "Key expiry disabled (devices)",
            "stat",
            [prom_t(count_flag(lot("tailscale_device_key_expiry_disabled_ratio" + df)))],
            unit="short",
            thresholds=thr([(None, "green"), (1, "yellow")]),
            options=stat_opts(color="background"),
            novalue=_NO_KEY_EXPIRY_STATE,
            desc="Per-device view of never-expiring node keys, filterable to a host or tag.",
        ),
        panel(
            "Blocking incoming connections",
            "stat",
            [prom_t(count_flag(lot("tailscale_device_blocks_incoming_connections_ratio" + df)))],
            unit="short",
            options=stat_opts(color="value"),
            novalue=NO_PER_DEVICE,
            desc="Devices refusing inbound tailnet connections. Protective, but it also makes a "
            "device unreachable for admin access — read it as configuration, not as a fault.",
        ),
        panel(
            "Multiple simultaneous connections",
            "stat",
            [prom_t(count_flag(lot("tailscale_device_multiple_connections_ratio" + df)))],
            unit="short",
            thresholds=thr([(None, "green"), (1, "red")]),
            options=stat_opts(color="background"),
            novalue=NO_PER_DEVICE,
            desc="Devices whose identity is in use by more than one client at once — a duplicated "
            "node key or a cloned state store.",
        ),
        panel(
            "Posture identity disabled",
            "stat",
            [prom_t(count_flag(lot("tailscale_device_posture_identity_disabled_ratio" + df)))],
            unit="short",
            thresholds=thr([(None, "green"), (1, "yellow")]),
            options=stat_opts(color="background"),
            novalue=NO_PER_DEVICE,
            desc="Devices exempted from posture-identity collection, so posture-gated ACL rules "
            "cannot evaluate them.",
        ),
        panel(
            "Posture attribute keys dropped",
            "stat",
            [prom_t("max({})".format(lot("tailscale_device_attributes_dropped_ratio", WIN_SLOW)))],
            unit="short",
            thresholds=thr([(None, "green"), (1, "red")]),
            options=stat_opts(color="background"),
            desc="Distinct posture attribute keys suppressed by attribute_key_limit on the latest "
            "collection tick. Zero means every promoted key fits; adjust the cap only after "
            "checking why the additional vendor-defined attributes are needed.",
        ),
    ]

    # C. Key-expiry distribution row (gate present="has_key_expiry_hist")
    # NB: the cumulative key-expiry histogram buckets (tailscale_devices_key_expiry_days_bucket) are
    # lifetime observation totals that only ever grow — using them as current device counts latches
    # and shows garbage after a key is rotated (issue #109). The expired stat and the distribution
    # barchart below are derived from the per-device expiry GAUGE instead, so they are point-in-time
    # and clear after re-auth. (The median panel keeps histogram_quantile(rate(_bucket)), which is a
    # correct use of the histogram.)
    _kexp = "max by (host_id) ({})".format(lot("tailscale_device_key_expiry_seconds", WIN_SLOW))
    _kdte = f"({_kexp} - time())"  # seconds-to-expiry per device
    _kbands = [
        ("expired", f"{_kdte} <= 0"),
        ("<=7d", f"{_kdte} > 0 and {_kdte} < 7*86400"),
        ("7-30d", f"{_kdte} >= 7*86400 and {_kdte} < 30*86400"),
        ("30-90d", f"{_kdte} >= 30*86400 and {_kdte} < 90*86400"),
        ("90-180d", f"{_kdte} >= 90*86400 and {_kdte} < 180*86400"),
        ("180-365d", f"{_kdte} >= 180*86400 and {_kdte} < 365*86400"),
        (">365d", f"{_kdte} >= 365*86400"),
    ]
    _kdist = " or ".join(
        f'label_replace(count({cond}), "band", "{name}", "", "")' for (name, cond) in _kbands
    )
    keylife = [
        (
            panel(
                "Keys already expired",
                "stat",
                [
                    prom_t(
                        "count(({} - time()) <= 0) or vector(0)".format(
                            lot("tailscale_device_key_expiry_seconds", WIN_SLOW)
                        )
                    )
                ],
                unit="short",
                thresholds=thr([(None, "green"), (1, "red")]),
                options=stat_opts(color="background"),
                desc="Devices whose node key has already expired (per-device expiry gauge; clears after re-auth).",
            ),
            6,
            5,
        ),
        (
            panel(
                "Median days-to-expiry",
                "timeseries",
                [prom_t(hq("0.5", "tailscale_devices_key_expiry_days"), legend="p50")],
                unit="d",
                custom=ts_custom(fill=10),
                options=ts_opts(),
                desc="Median days until device key expiry across the fleet.",
            ),
            18,
            5,
        ),
        (
            panel(
                "Devices by days-to-expiry bucket",
                "barchart",
                [prom_t(_kdist, instant=True, fmt="table")],
                options=barchart_opts(),
                transformations=[organize(exclude=["Time"])],
                desc="Current device count per days-to-key-expiry band, from the per-device expiry gauge "
                "(point-in-time, non-cumulative; clears after re-auth).",
            ),
            24,
            7,
        ),
    ]

    posture = [
        (
            panel(
                "Posture overview",
                "table",
                [
                    prom_t(
                        lot('tailscale_device_posture_ratio{host_name=~"$host_name"}', WIN_SLOW),
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[organize(exclude=_infra + ["Value"])],
                desc="Per-device posture: OS, client version, auto-update, encryption, track.",
            ),
            16,
            8,
        ),
        (
            panel(
                "Clients by version",
                "barchart",
                [
                    prom_t(
                        "count by (ts_version) (max by (ts_version, host_name) ({}))".format(
                            lot("tailscale_device_posture_ratio", WIN_SLOW)
                        ),
                        legend="{{ts_version}}",
                        instant=True,
                        fmt="table",
                    )
                ],
                unit="short",
                options=barchart_opts(),
                transformations=[organize(exclude=["Time"])],
                desc="Device count by reported Tailscale client version, from posture data.",
            ),
            8,
            8,
        ),
        (
            panel(
                "Compliance failures",
                "barchart",
                [
                    prom_t(
                        "max by (check) ({})".format(
                            lot("tailscale_devices_posture_compliance_failed_ratio", WIN_SLOW)
                        ),
                        legend="{{check}}",
                        instant=True,
                        fmt="table",
                    )
                ],
                unit="short",
                options=barchart_opts(),
                transformations=[organize(exclude=["Time"])],
                novalue="No compliance checks configured — set collectors.devices.posture_compliance_checks "
                "and collect_posture.",
                desc="Devices failing each configured exact-match posture check. A missing, non-scalar, "
                "or different attribute value fails; devices whose posture fetch failed are absent "
                "rather than counted as non-compliant.",
            ),
            24,
            8,
        ),
    ]

    changes = "increase(tailscale_devices_public_address_changes_total[$__rate_interval])"
    comparable = lot("tailscale_devices_public_address_comparable_ratio", WIN_SLOW)
    addresses = [
        (
            panel(
                "Public address changes and comparable devices",
                "timeseries",
                [
                    prom_t(
                        f'label_replace({changes}, "measure", "Changes", "", "") or '
                        f'label_replace({comparable}, "measure", "Comparable", "", "")',
                        legend="{{measure}} {{tailscale_tailnet}} {{tailscale2otel_provider}}",
                    ),
                ],
                unit="short",
                custom=ts_custom(fill=0),
                options=ts_opts(),
                desc="Estimated changes over the rate interval alongside devices comparable on "
                "the last poll. Zero comparable devices gives no evidence of stability. "
                "Requires collect_posture and public_address_changes.",
            ),
            24,
            8,
        ),
    ]

    status_rollups = [
        (
            panel(
                "Devices failing impacting postures",
                "timeseries",
                [
                    prom_t(
                        "max by (tailscale_tailnet, tailscale2otel_provider, tailscale_posture_name) ({})".format(
                            lot(
                                'tailscale_devices_posture_failed_ratio{tailscale_posture_impacting="true"}',
                                WIN_SLOW,
                            )
                        ),
                        legend="{{tailscale_tailnet}} {{tailscale_posture_name}}",
                    )
                ],
                unit="short",
                options=ts_opts(),
                desc="Server-evaluated failing device count per impacting posture, from fields=all. Available with per-device metrics disabled. Zero means a reported posture has no impacting failures; absence means no posture verdicts reported. Up to 50 lexical posture names per poll.",
            ),
            16,
            7,
        ),
        (
            panel(
                "Posture names dropped",
                "stat",
                [
                    prom_t(
                        "max({})".format(
                            lot("tailscale_devices_posture_names_dropped_ratio", WIN_SLOW)
                        )
                    )
                ],
                unit="short",
                thresholds=thr([(None, "green"), (1, "yellow")]),
                options=stat_opts(color="background"),
                desc="Posture names omitted beyond the fleet-wide 50-name cap on this poll. Dropped postures are absent from verdict gauges, rollups and assertion change logs.",
            ),
            8,
            7,
        ),
    ]
    status_devices = [
        (
            panel(
                "Server posture passing by device",
                "table",
                [
                    prom_t(
                        lot(
                            'tailscale_device_posture_passing_ratio{host_name=~"$host_name"}',
                            WIN_SLOW,
                        ),
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[organize(exclude=_infra)],
                desc="Server-evaluated posture verdict per device: 1 passing, 0 failing. Requires per-device metrics. Assertion text is log-only.",
            ),
            12,
            8,
        ),
        (
            panel(
                "Server posture impacting by device",
                "table",
                [
                    prom_t(
                        lot(
                            'tailscale_device_posture_impacting_ratio{host_name=~"$host_name"}',
                            WIN_SLOW,
                        ),
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[organize(exclude=_infra)],
                desc="Server-reported impacting flag per device and posture: 1 impacting, 0 non-impacting. Requires per-device metrics.",
            ),
            12,
            8,
        ),
    ]

    status_logs = [
        (
            panel(
                "Posture assertion changes",
                "logs",
                [
                    loki_t(
                        LOKI_TN
                        + ' | event_name=`tailscale.device.posture.failing_assertions` | host_name=~"$host_name"'
                    )
                ],
                desc="One record per device when its failing posture assertions change. Assertion text is in the free-text PII-filtered details attribute; posture_log_mode=off suppresses these logs.",
            ),
            24,
            8,
        ),
    ]

    return [
        row("Server posture assertion changes", status_logs, hide_when=["pii_perdevice"]),
        row("Server-evaluated posture failures", status_rollups),
        posture_history(_infra),
        row("Server-evaluated device verdicts", status_devices, hide_when=["pii_perdevice"]),
        autogrid_row("Device security flags", secflags, present="has_device_flags"),
        # Deliberate asymmetry (a 6-wide stat beside an 18-wide timeseries, then a
        # full-width barchart) — AutoGrid would flatten it to equal cells, so this row
        # keeps its explicit widths.
        row("Key-expiry distribution", keylife, present="has_key_expiry_hist"),
        row("Public address comparisons", addresses, present="has_public_address_comparisons"),
        row("Device posture", posture, present="has_posture", hide_when=["pii_perdevice"]),
    ]
