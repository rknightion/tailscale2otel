"""tab_policy_dns() — the "DNS & Settings" leaf of the Policy & Config sub-tab group (#526).

Split out of tabs/policy.py. Three rows: the tailnet's DNS configuration (MagicDNS, name
servers, search paths, split-DNS zones, resolvers), the tailnet-wide feature/setting
switches that sit alongside it, and opt-in configuration snapshot history.

Consolidation (#526 decision 7): the old single-panel "DNS resolvers" row is merged into
"DNS". It was gated `present="has_dns_resolver"`, and that gate is deliberately NOT carried
over — a hidden row is indistinguishable on screen from a correctly-gated empty one, so the
Resolvers table now states its own prerequisites in noValue prose instead. Nothing on this
leaf declares a sentinel as a result; there is no gated row left to consume one, and a
declared sentinel that gates nothing fails the build.
"""

from builder import (
    WIN_SLOW,
    barchart_opts,
    logs_opts,
    loki_t,
    lot,
    organize,
    panel,
    prom_t,
    row,
    stat_opts,
    vmap,
)
from maps import BOOL_NEUTRAL

DOCS = "https://m7kni.io/tailscale2otel"
CFG_DOC = DOCS + "/configuration/"

_INFRA_TBL = [
    "Time",
    "__name__",
    "job",
    "instance",
    "service_instance_id",
    "service_name",
    "service_namespace",
    "deployment_environment_name",
    "otel_scope_name",
    "otel_scope_version",
]

TNP = 'tailscale_tailnet=~"$tailnet", tailscale2otel_provider=~"$provider"'
LOKI_TN = (
    '{service_name="tailscale2otel"} | tailscale_tailnet=~"$tailnet" '
    '| tailscale2otel_provider=~"$provider"'
)


def sel(metric, extra=""):
    """`<metric>{<tailnet/provider filter>[, <extra>]}` — the filtered selector."""
    return "{}{{{}{}}}".format(metric, TNP, (", " + extra) if extra else "")


def snapshot_log(event, kind):
    """Loki selector for one source using the shared snapshot attribute shape."""
    return f"{LOKI_TN} | tailscale_snapshot_kind=`{kind}` | event_name=`{event}` |~ `$log_filter`"


def tab_policy_dns(scope):
    del scope  # no tab-scoped sentinels on this leaf; see module docstring

    dns = [
        (
            panel(
                "MagicDNS",
                "stat",
                [prom_t("max({})".format(lot(sel("tailscale_dns_magic_dns_ratio"), WIN_SLOW)))],
                mappings=BOOL_NEUTRAL,
                options=stat_opts(),
                novalue="No DNS configuration data. Requires collectors.dns.enabled and a "
                "credential that can read tailnet DNS settings.",
                desc="Whether MagicDNS is turned on for the tailnet. With it off, devices "
                "resolve each other by address only and every search-path and split-DNS "
                "setting below has no effect.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Nameservers and search paths",
                "stat",
                [
                    prom_t(
                        'label_replace(max({}), "setting", "Nameservers", "", "") or '
                        'label_replace(max({}), "setting", "Search paths", "", "")'.format(
                            lot(sel("tailscale_dns_nameservers_count_ratio"), WIN_SLOW),
                            lot(sel("tailscale_dns_search_paths_count_ratio"), WIN_SLOW),
                        ),
                        "{{setting}}",
                    )
                ],
                unit="short",
                options=stat_opts(text="value_and_name"),
                desc="Global nameservers and search domains appended to unqualified names. "
                "Zero nameservers keeps local resolvers. Each search domain adds a resolution attempt.",
            ),
            12,
            5,
        ),
        (
            panel(
                "Split-DNS zones",
                "stat",
                [
                    prom_t(
                        "max({})".format(
                            lot(sel("tailscale_dns_split_zones_count_ratio"), WIN_SLOW)
                        )
                    )
                ],
                unit="short",
                options=stat_opts(),
                desc="Zones routed to a specific resolver rather than the global nameservers. "
                "The per-zone resolver addresses are in the Resolvers table below.",
            ),
            6,
            5,
        ),
        # Task 1.6 Step 1 — A3 DNS additions (stats; ungated)
        (
            panel(
                "Override local DNS",
                "stat",
                [
                    prom_t(
                        "max({})".format(lot(sel("tailscale_dns_override_local_ratio"), WIN_SLOW))
                    )
                ],
                mappings=BOOL_NEUTRAL,
                options=stat_opts(),
                novalue="No DNS configuration data. Requires collectors.dns.enabled and a "
                "credential that can read tailnet DNS settings.",
                desc="Whether the tailnet's nameservers replace each device's local resolvers "
                "outright, rather than being added alongside them.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Exit-node resolvers",
                "stat",
                [
                    prom_t(
                        "max({})".format(
                            lot(sel("tailscale_dns_resolvers_use_with_exit_node_ratio"), WIN_SLOW)
                        )
                    )
                ],
                unit="short",
                options=stat_opts(),
                desc="Configured resolvers marked usable while a device is routing through an "
                "exit node.",
            ),
            6,
            5,
        ),
        # Task 1.6 Step 1 — Search domains barchart (no resolver-presence gate needed)
        (
            panel(
                "Search domains",
                "barchart",
                [
                    prom_t(
                        "count by (tailscale_dns_search_path_domain) ({})".format(
                            lot(sel("tailscale_dns_search_path_ratio"), WIN_SLOW)
                        ),
                        legend="{{tailscale_dns_search_path_domain}}",
                        instant=True,
                        fmt="table",
                    )
                ],
                unit="short",
                options=barchart_opts(),
                transformations=[organize(exclude=["Time"])],
                desc="The individual search domains behind the Search paths count, one bar "
                "each — the fastest way to spot a stale or duplicated entry.",
            ),
            12,
            6,
        ),
        # Merged in from the old single-panel "DNS resolvers" row (#526 decision 7).
        (
            panel(
                "Resolvers",
                "table",
                [
                    prom_t(
                        "{}".format(lot(sel("tailscale_dns_resolver_ratio"), WIN_SLOW)),
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[
                    organize(
                        exclude=_INFRA_TBL + ["Value"],
                        rename={
                            "tailscale_dns_resolver_address": "Address",
                            "tailscale_dns_resolver_kind": "Kind",
                            "tailscale_dns_resolver_use_with_exit_node": "ExitNode",
                        },
                    )
                ],
                novalue="No resolver series. Prerequisites: collectors.dns.enabled and a tailnet "
                "with at least one global or split-DNS resolver configured. See " + CFG_DOC,
                desc="DNS resolver configuration: each resolver's address, kind (global or "
                "split-DNS) and whether it stays in use behind an exit node. FIX-3: no "
                "domain label on the live wire, so a split-DNS resolver is identified by "
                "address rather than by the zone it serves.",
            ),
            24,
            6,
        ),
    ]

    settings = [
        # Neutral map: a tailnet setting being off is a fact, not a verdict — the risky
        # ones have their own colour-coded panels.
        (
            panel(
                "Tailnet settings",
                "table",
                [
                    prom_t(
                        lot(sel("tailscale_setting_enabled_ratio"), WIN_SLOW),
                        instant=True,
                        fmt="table",
                    )
                ],
                mappings=BOOL_NEUTRAL,
                transformations=[
                    organize(
                        exclude=_INFRA_TBL,
                        rename={"tailscale_setting_name": "Setting", "Value": "Enabled"},
                    )
                ],
                desc="Per-setting enabled (1) / disabled (0). Regional routing includes in-region "
                "failover, but not MagicRoute. Unknown route-selection modes or null legacy "
                "values leave regional_routing absent rather than manufacturing a zero.",
            ),
            8,
            7,
        ),
        (
            panel(
                "Device key duration",
                "stat",
                [
                    prom_t(
                        "max({})".format(
                            lot(sel("tailscale_setting_devices_key_duration_days"), WIN_SLOW)
                        )
                    )
                ],
                unit="d",
                options=stat_opts(),
                desc="How long a device key stays valid before the device must re-authenticate. "
                "The tailnet-wide default; individual devices may have key expiry turned "
                "off, which the Fleet view reports.",
            ),
            4,
            7,
        ),
        (
            panel(
                "Tailnet features",
                "table",
                [
                    prom_t(
                        lot(sel("tailscale_feature_enabled_ratio"), WIN_SLOW),
                        instant=True,
                        fmt="table",
                    )
                ],
                mappings=BOOL_NEUTRAL,
                transformations=[
                    organize(
                        exclude=_INFRA_TBL,
                        rename={"tailscale_feature": "Feature", "Value": "Enabled"},
                    )
                ],
                desc="Per-feature enabled (1) / disabled (0).",
            ),
            12,
            7,
        ),
        # Task 1H.8 — External-tailnets role
        (
            panel(
                "External-tailnets role",
                "table",
                [
                    prom_t(
                        lot(sel("tailscale_setting_users_external_tailnets_role_ratio"), WIN_SLOW),
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[
                    organize(
                        exclude=_INFRA_TBL + ["Value"], rename={"tailscale_setting_role": "Role"}
                    )
                ],
                desc="Role granted to users joining from external tailnets. "
                "Values: none / member / admin. This is configuration, not a health verdict.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Route-selection mode",
                "table",
                [
                    prom_t(
                        lot(sel("tailscale_setting_route_selection_ratio"), WIN_SLOW),
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[
                    organize(
                        exclude=_INFRA_TBL + ["Value"],
                        rename={"tailscale_setting_route_selection": "Mode"},
                    )
                ],
                novalue="No route-selection observations in the last two hours — needs the "
                "settings collector, feature_settings:read scope, and a provider "
                "exposing routeSelection.",
                desc="Historical observations from the last two hours, not a current-state inventory. "
                "A mode change can show prior and current modes together; loss of current "
                "mode support can show only a prior mode. The mode gauge clears obsolete "
                "runtime series, but stored history retains earlier observations. "
                "Tailnet routing algorithm: active-passive-failover, regional-routing, "
                "regional-routing-failover, or magicroute. Future values appear as unknown. "
                "MagicRoute is distinct from DERP-region routing. This is configuration, "
                "not a health verdict; absent mode is not inferred from the legacy boolean.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Admin console inactivity timeout",
                "stat",
                [
                    prom_t(
                        sel("tailscale_setting_admin_console_session_timeout_seconds"),
                        "{{tailscale_tailnet}} / {{tailscale2otel_provider}}",
                        instant=True,
                    )
                ],
                unit="s",
                mappings=vmap({"0": {"text": "Disabled", "index": 0}}),
                options=stat_opts(text="value_and_name"),
                novalue="Unknown. Requires the settings collector and a provider exposing the timeout.",
                desc="Time before an inactive admin console session expires. Only an explicit "
                "zero means disabled. Missing or inaccessible settings are unknown.",
            ),
            6,
            5,
        ),
        # Task 1H.8 — Webhook endpoints
        # No zero-fill: the collector emits an explicit 0 when the tailnet exposes no
        # webhook surface, but emits NOTHING when the credential is rejected or
        # under-scoped — so a manufactured 0 hides a permissions problem.
        (
            panel(
                "Webhook endpoints",
                "stat",
                [
                    prom_t(
                        "max({})".format(
                            lot(sel("tailscale_webhook_endpoints_count_ratio"), WIN_SLOW)
                        )
                    )
                ],
                unit="short",
                options=stat_opts(),
                novalue="No webhook data — needs the webhooks collector and a credential "
                "scoped to read webhooks.",
                desc="Configured webhook endpoints on the tailnet. The Integrations sub-tab "
                "breaks the same population down by subscribed event category and by "
                "endpoint.",
            ),
            6,
            5,
        ),
    ]

    snapshots = [
        (
            panel(
                "DNS configuration snapshots",
                "logs",
                [loki_t(snapshot_log("tailscale.dns.snapshot", "dns"), maxlines=500)],
                options=logs_opts(),
                desc="Opt-in DNS configuration snapshots. Group chunks by the shared "
                "tailscale_snapshot_emission_id, require one matching "
                "tailscale_snapshot_revision, then sort tailscale_snapshot_seq before "
                "reassembly. The snapshot includes resolver addresses and search domains, "
                "so it is disabled unless collectors.dns.snapshot_enabled is explicitly "
                "set.",
            ),
            24,
            10,
        ),
        (
            panel(
                "Tailnet settings snapshots",
                "logs",
                [loki_t(snapshot_log("tailscale.settings.snapshot", "settings"), maxlines=500)],
                options=logs_opts(),
                desc="Opt-in tailnet-settings snapshots with the same canonical snapshot "
                "attributes and chunk-reassembly contract as DNS. The ACL external-link "
                "value is reduced to a presence boolean; it is never emitted. Enable with "
                "collectors.settings.snapshot_enabled.",
            ),
            24,
            10,
        ),
    ]

    return [
        row("DNS", dns),
        row("Settings & features", settings),
        row("Configuration history (explicit snapshot opt-in)", snapshots),
    ]
