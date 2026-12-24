"""tab_health_overview() — the tailscale2otel-health dashboard's "Overview" tab (#526).

Golden signals for the EXPORTER itself: is it up, is it collecting from the Tailscale
API, is it delivering to the OTLP/log backend, and — when something is wrong — a
degradation summary naming what. This is the first tab an operator opens when a panel
on the companion tailscale2otel-tailnet dashboard is empty and they need to know
"quiet tailnet, or broken exporter?" (the health dashboard's whole reason to exist —
see dashboards.py's HEALTH.description).

Every panel here is copied from tabs/diagnostics.py (which this tab, alongside its
four pipeline-stage siblings, supersedes on the health dashboard — see the wave-2
issue comment on #526) rather than invented fresh: queries, units, thresholds and
descriptions are kept as-is unless noted. Detail belongs on Collection/Ingestion/
Delivery/Runtime/Cost & Cardinality — this tab stays a summary.
"""

from builder import (
    RI,
    TBL_NOISE,
    WIN_SLOW,
    autogrid_row,
    hq,
    latency_series,
    lot,
    organize,
    panel,
    prom_t,
    raw_sentinel,
    row,
    sentinel,
    stat_opts,
    thr,
    ts_custom,
    ts_opts,
)
from maps import BOOL_HEALTHY_ON, UP_MAP

# Panel titles on this tab carry a "(summary)" qualifier where the same panel also
# appears in full on a detail tab (#526). That is not cosmetic: an alert rule links
# to a panel BY TITLE via the __dashboardUid__/__panelId__ annotation pair, and
# deploy/alerts/gen/build_rules.py treats a title matching more than one panel as a
# hard error rather than picking one — because picking one sends an on-call engineer
# to the wrong tab, or since the split, to the wrong dashboard. The summary/detail
# duplication is deliberate (this tab answers "is the exporter healthy?", the detail
# tabs answer "which stage broke?"), so the titles have to differ.


MISSING_TELEMETRY = "No exporter telemetry"


def summary_tile(title, targets, **kwargs):
    """No source is unknown, never a healthy-coloured zero or boolean."""
    kwargs["novalue"] = MISSING_TELEMETRY
    kwargs["mappings"] = list(kwargs.get("mappings") or []) + [
        {
            "type": "special",
            "options": {"match": "null", "result": {"text": MISSING_TELEMETRY, "color": "gray"}},
        },
    ]
    return panel(title, "stat", targets, **kwargs)


def tab_health_overview(scope):
    # Presence sentinels this tab declares — all tab-scoped (#526): each name below
    # is already in builder._SENTINEL_ORDER from tabs/diagnostics.py's prior use, so
    # no new name is being invented here, only re-declared at this tab's own scope
    # (registration is keyed by (scope, name), so a tab-scoped declaration here does
    # not collide with a same-named declaration any sibling tab makes at ITS scope).
    sentinel("has_export_hist", "tailscale2otel_export_duration_seconds_count", scope)
    # A successful scrape says nothing about checkpoint, process or admin
    # errors. Only the first two counters carry tailnet and collector labels.
    raw_sentinel(
        "has_scrape_err",
        "query_result(count("
        "present_over_time(io_m7kni_exporter_collector_errors_total[$__range]) or "
        "present_over_time(tailscale2otel_checkpoint_persist_errors_total[$__range]) or "
        "present_over_time(tailscale2otel_component_errors_total[$__range]) or "
        "present_over_time(tailscale2otel_admin_auth_rejected_total[$__range])))",
        scope,
    )

    # --- "is it up?" ---------------------------------------------------------
    golden = [
        (
            summary_tile(
                "Exporter up",
                [prom_t("max({})".format(lot("tailscale2otel_up_ratio")))],
                mappings=UP_MAP,
                thresholds=thr([(None, "red"), (1, "green")]),
                options=stat_opts(color="background"),
                desc="Whether the exporter is sending a heartbeat. Compare with Infrastructure "
                "for independent scrapes and probes. For a missing feature, start with "
                "Data pipeline → Collection → Capability & scope preflight.",
            ),
            4,
            5,
        ),
        (
            summary_tile(
                "Collectors OK",
                [
                    prom_t(
                        "count({} == 1) or (0 * count({}))".format(
                            lot("tailscale2otel_scrape_success_ratio"),
                            lot("tailscale2otel_scrape_success_ratio"),
                        )
                    )
                ],
                unit="short",
                thresholds=thr([(None, "green")]),
                options=stat_opts(color="value"),
                desc="Count of enabled collectors whose last scrape succeeded. Zero requires "
                "scrape samples in the selected scope; no samples means missing telemetry.",
            ),
            4,
            5,
        ),
        (
            summary_tile(
                "Goroutines (summary)",
                [prom_t("max({})".format(lot("tailscale2otel_runtime_goroutines_ratio")))],
                unit="short",
                options=stat_opts(graph="area"),
                desc="Current goroutine count — a runaway climb usually means a stuck collector "
                "or a leaking retry loop.",
            ),
            4,
            5,
        ),
        (
            summary_tile(
                "GOMAXPROCS (summary)",
                [prom_t("max({})".format(lot("tailscale2otel_runtime_gomaxprocs_ratio")))],
                unit="short",
                options=stat_opts(),
                desc="Go scheduler's configured max OS threads — mostly a deployment sanity check.",
            ),
            4,
            5,
        ),
        (
            panel(
                "Build info",
                "table",
                [
                    prom_t(
                        lot("tailscale2otel_build_info_ratio", WIN_SLOW), instant=True, fmt="table"
                    )
                ],
                transformations=[
                    organize(
                        exclude=TBL_NOISE, rename={"version": "Version", "go_version": "Go version"}
                    )
                ],
                desc="Running version / Go toolchain version (label values).",
            ),
            8,
            5,
        ),
        (
            panel(
                "Lease leadership",
                "table",
                [
                    prom_t(
                        "max by (coordination_identity, coordination_lease_name, "
                        "coordination_namespace, coordination_state) "
                        "(tailscale2otel_coordination_leader_ratio)",
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[
                    organize(
                        exclude=TBL_NOISE,
                        rename={
                            "coordination_identity": "Pod identity",
                            "coordination_lease_name": "Lease",
                            "coordination_namespace": "Namespace",
                            "coordination_state": "State",
                        },
                    )
                ],
                novalue="No lease-coordination series. Requires coordination.mode: kubernetes.",
                desc="Current active-passive Lease holder and transition state. Leader=1; standby "
                "or stepped-down=0, so an API-server renewal failure remains visible.",
            ),
            8,
            5,
        ),
    ]

    # --- "is it collecting?" --------------------------------------------------
    collecting = [
        panel(
            "Scrape success by collector (summary)",
            "timeseries",
            [
                prom_t(
                    "max by (io_m7kni_exporter_collector_name) (tailscale2otel_scrape_success_ratio)",
                    legend="{{io_m7kni_exporter_collector_name}}",
                )
            ],
            unit="short",
            min_=0,
            max_=1,
            custom=ts_custom(style="line", fill=10),
            options=ts_opts(placement="right"),
            desc="1/0 success flag per enabled collector's most recent scrape attempt.",
        ),
        panel(
            "Last scrape age (summary)",
            "table",
            [
                prom_t(
                    "time() - {}".format(lot("tailscale2otel_scrape_last_timestamp_seconds")),
                    instant=True,
                    fmt="table",
                )
            ],
            unit="s",
            transformations=[
                organize(
                    exclude=[n for n in TBL_NOISE if n != "Value"],
                    rename={"io_m7kni_exporter_collector_name": "Collector", "Value": "Age"},
                )
            ],
            desc="Seconds since each collector's last scrape — a row aging past its configured "
            "interval means that collector stopped running.",
        ),
        panel(
            "API requests/s by status (summary)",
            "timeseries",
            [
                prom_t(
                    f"sum by (http_response_status_code) (rate(tailscale2otel_api_requests_total[{RI}]))",
                    legend="{{http_response_status_code}}",
                )
            ],
            unit="reqps",
            custom=ts_custom(stack="normal"),
            options=ts_opts(placement="right"),
            desc="Tailscale API call volume by HTTP status — a rising non-2xx share is the "
            "exporter losing its ability to collect, before any collector shows it as down.",
        ),
    ]

    # --- "is it delivering?" (present="has_export_hist") ---------------------
    delivering = [
        panel(
            "Export outcome rate (summary)",
            "timeseries",
            [
                prom_t(
                    f"sum by (outcome) (rate(tailscale2otel_export_duration_seconds_count[{RI}]))",
                    legend="{{outcome}}",
                )
            ],
            unit="cps",
            custom=ts_custom(),
            options=ts_opts(),
            desc="OTLP export attempts completed per second, by outcome (success/failure). "
            "Requires self_observability.enabled — absent otherwise.",
        ),
        panel(
            "Export latency by signal (summary)",
            "timeseries",
            [
                latency_series(
                    lambda q: hq(q, "tailscale2otel_export_duration_seconds", by="signal"),
                    " {{signal}}",
                )
            ],
            unit="s",
            custom=ts_custom(),
            options=ts_opts(placement="right"),
            desc="OTLP export latency quantiles, by signal (metrics/logs/traces). Requires "
            "self_observability.enabled — absent otherwise.",
        ),
    ]

    # --- application health (always visible, including source absence) --------
    apphealth = [
        (
            summary_tile(
                "Config valid",
                [prom_t("max(tailscale2otel_config_valid_ratio)")],
                mappings=BOOL_HEALTHY_ON,
                thresholds=thr([(None, "red"), (1, "green")]),
                options=stat_opts(color="background"),
                desc="Whether the running config passed validation at startup.",
            ),
            4,
            5,
        ),
        (
            summary_tile(
                "Config warnings",
                [prom_t("max(tailscale2otel_config_warnings_ratio)")],
                unit="short",
                thresholds=thr([(None, "green"), (1, "yellow")]),
                options=stat_opts(color="value"),
                desc="Active configuration advisories from startup (a count, despite the "
                "_ratio suffix).",
            ),
            4,
            5,
        ),
        (
            summary_tile(
                "Uptime",
                [prom_t("max(process_uptime_seconds)")],
                unit="s",
                options=stat_opts(),
                desc="Time since the process started.",
            ),
            4,
            5,
        ),
        # No zero-fill: emitCheckpointStats() deliberately emits nothing when the file is
        # absent (in-memory store, or nothing persisted yet), so a zero here would invent
        # a healthy-looking answer out of "not applicable" (#385).
        (
            panel(
                "Checkpoint disk",
                "stat",
                [prom_t("max(tailscale2otel_checkpoint_disk_size_bytes)")],
                unit="bytes",
                options=stat_opts(),
                novalue="No checkpoint file",
                desc="On-disk size of the file-backed checkpoint store. When empty: "
                "No checkpoint file — the store is not file-backed, or nothing has persisted yet.",
            ),
            4,
            5,
        ),
        (
            panel(
                "Process CPU (summary)",
                "timeseries",
                [
                    prom_t(
                        f"sum by (cpu_mode) (rate(process_cpu_time_seconds_total[{RI}]))",
                        legend="{{cpu_mode}}",
                    )
                ],
                unit="percentunit",
                custom=ts_custom(),
                options=ts_opts(),
                desc="CPU seconds/s by mode (~cores).",
            ),
            12,
            6,
        ),
        (
            panel(
                "Checkpoint persist age",
                "timeseries",
                [
                    prom_t(
                        "max(tailscale2otel_checkpoint_persist_age_seconds)", legend="persist age"
                    )
                ],
                unit="s",
                custom=ts_custom(),
                options=ts_opts(),
                novalue="No checkpoint file — the store is not file-backed, or nothing has "
                "persisted yet.",
                desc="Absent when the checkpoint store is not file-backed (in-memory).",
            ),
            12,
            6,
        ),
    ]

    # --- degradation summary (present="has_scrape_err") ------------------------
    #
    # The detail behind each of these lives on the pipeline-stage tabs; here they
    # exist purely so "something is degraded" is visible without leaving Overview.
    degraded = [
        panel(
            "Scrape errors/s",
            "timeseries",
            [
                prom_t(
                    f"sum by (io_m7kni_exporter_collector_name) (rate(io_m7kni_exporter_collector_errors_total[{RI}]))",
                    legend="{{io_m7kni_exporter_collector_name}}",
                )
            ],
            unit="cps",
            custom=ts_custom(),
            options=ts_opts(),
            desc="Collector errors per second (failed scrapes and non-fatal subrequest errors), by collector.",
        ),
        panel(
            "Checkpoint persist errors/s",
            "timeseries",
            [
                prom_t(
                    f"sum by (io_m7kni_exporter_collector_name) (rate(tailscale2otel_checkpoint_persist_errors_total[{RI}]))",
                    legend="{{io_m7kni_exporter_collector_name}}",
                )
            ],
            unit="cps",
            custom=ts_custom(),
            options=ts_opts(),
            desc="Checkpoint-store writes that failed, by collector.",
        ),
        panel(
            "Component errors/s",
            "timeseries",
            [
                prom_t(
                    f"sum by (component) (rate(tailscale2otel_component_errors_total[{RI}]))",
                    legend="{{component}}",
                )
            ],
            unit="cps",
            custom=ts_custom(),
            options=ts_opts(),
            desc="Internal component errors, by component.",
        ),
        panel(
            "Admin auth rejected/s",
            "timeseries",
            [
                prom_t(
                    f"sum by (reason) (rate(tailscale2otel_admin_auth_rejected_total[{RI}]))",
                    legend="{{reason}}",
                )
            ],
            unit="cps",
            custom=ts_custom(),
            options=ts_opts(),
            desc="Admin-endpoint requests rejected by auth, by reason.",
        ),
    ]

    # --- API-throttling degradation (request-aware event zeros) ---------------
    api_degraded = [
        (
            panel(
                "API 429 / retries (summary)",
                "timeseries",
                [
                    prom_t(
                        (
                            f'sum(rate(tailscale2otel_api_requests_total{{http_response_status_code="429"}}[{RI}])) '
                            f"or (0 * sum(rate(tailscale2otel_api_requests_total[{RI}])))"
                        ),
                        legend="429/s",
                    ),
                    prom_t(
                        (
                            f"sum(rate(tailscale2otel_api_retries_total[{RI}])) "
                            f"or (0 * sum(rate(tailscale2otel_api_requests_total[{RI}])))"
                        ),
                        legend="retries/s",
                        refid="B",
                    ),
                ],
                unit="cps",
                novalue=MISSING_TELEMETRY,
                custom=ts_custom(),
                options=ts_opts(),
                desc="Rate-limit responses and the retries they trigger in the selected scope. "
                "Zero requires API request rate samples; no request samples means missing "
                "telemetry, not evidence of no throttling.",
            ),
            12,
            7,
        ),
    ]

    # Keep this row last so the established Overview panel IDs stay stable.
    # Panel IDs are global, so panels in later tabs are still renumbered.
    coordination_churn = [
        (
            panel(
                "Leadership handovers (last 15m)",
                "stat",
                [
                    prom_t(
                        "sum by (coordination_lease_name, coordination_namespace) "
                        "(increase(tailscale2otel_coordination_handovers_total[15m]))"
                    )
                ],
                unit="short",
                options=stat_opts(graph="area"),
                novalue="No handover series. Requires coordination.mode: kubernetes.",
                desc="Completed Kubernetes Lease handovers observed in the last 15 minutes. "
                "Initial observations and process restarts do not increment this counter; "
                "a rising value indicates leadership churn.",
            ),
            8,
            5,
        ),
    ]

    return [
        row("Golden signals", golden),
        autogrid_row("Collecting", collecting),
        autogrid_row("Delivering", delivering, present="has_export_hist"),
        # Summary tiles must remain visible when the source disappears. Optional
        # checkpoint panels retain their own file-backed-store absence contract.
        row("Application health", apphealth),
        autogrid_row("Degradation summary", degraded, present="has_scrape_err"),
        row("API throttling", api_degraded),
        row("Coordination churn", coordination_churn),
        # No scrape-error sentinel: successful recovery can still skip history.
        row(
            "Log acceptance horizon",
            [
                (
                    panel(
                        "Log catch-up skipped duration",
                        "timeseries",
                        [
                            prom_t(
                                "sum by (io_m7kni_exporter_collector_name) (tailscale2otel_log_catchup_skipped_seconds_total)",
                                legend="{{io_m7kni_exporter_collector_name}}",
                            )
                        ],
                        unit="s",
                        custom=ts_custom(),
                        options=ts_opts(),
                        novalue="No skipped-history samples in the selected range.",
                        desc="Cumulative history duration deliberately skipped beyond delivery.log_max_record_age, by collector. Includes the first exported positive sample after a cold start; resets when the process restarts. This is a time span, not a record estimate.",
                    ),
                    12,
                    6,
                ),
                (
                    panel(
                        "Log catch-up skipped seconds/s",
                        "timeseries",
                        [
                            prom_t(
                                f"sum by (io_m7kni_exporter_collector_name) (rate(tailscale2otel_log_catchup_skipped_seconds_total[{RI}]))",
                                legend="{{io_m7kni_exporter_collector_name}}",
                            )
                        ],
                        unit="none",
                        custom=dict(ts_custom(), axisLabel="seconds per second"),
                        options=ts_opts(),
                        novalue="No skipped-history rate samples in the selected range.",
                        desc="Rate of history duration deliberately skipped beyond delivery.log_max_record_age, by collector. The absolute duration panel also shows a first positive sample with no earlier sample for a rate.",
                    ),
                    12,
                    6,
                ),
            ],
        ),
    ]
