"""tab_cardinality() — moved out of build.py in the module split.

#526 second pass (dissolving the 7th "Exporter internals" leaf, tabs/health_internals.py):
that tab's "Cardinality & dedup" row (3 panels) belongs here — this tab is the dashboard's
one home for cardinality/cost signals. All three panels turned out to be near- or exact
duplicates of panels already on this tab, so nothing was added:
  - "Dedup set size" and "Dedup evictions/s" (tailscale2otel_dedup_size_ratio /
    tailscale2otel_dedup_evictions_total) were BYTE-IDENTICAL (same title, query, unit,
    viz options) to the two panels already in the "Cross-source dedup" row below — dropped,
    the existing row already charts both metrics.
  - "Active series by metric (top $topn)" was the same query, legend, unit and viz config as
    the existing "Series cap utilization over time (top $topn)" panel in the "Series budget" row
    below (just a different title) — dropped as a duplicate. That existing panel was
    missing its `desc=` (a pre-existing gap predating #526); fixed here as part of this
    consolidation since it's the panel now doing double duty.
"""

from builder import (
    RI,
    TBL_NOISE,
    WIN_FAST,
    barchart_opts,
    loki_t,
    organize,
    panel,
    prom_t,
    row,
    sentinel,
    stat_opts,
    thr,
    ts_custom,
    ts_opts,
)

_NO_CAP = (
    "Capacity uncertain — missing limit or reporter telemetry; "
    "absence cannot establish unlimited capacity."
)

# Report emits active/overflow with metric_name and limit without it; all other
# provider/resource labels are shared. Reject an aggregate capacity calculation
# when a visible reporter has no positive limit. Entirely unseen reporters cannot
# be detected: even a finite result describes only observed reports, not coverage.
_UNMATCHED = (
    "count((tailscale2otel_series_active or tailscale2otel_series_overflowing_ratio) "
    "unless ignoring(metric_name) (tailscale2otel_series_limit > 0)) > 0"
)
_CAPACITY_GUARD = " unless on() (" + _UNMATCHED + ")"


def tab_cardinality(scope):
    # Declared HERE, at this tab's own scope. It gates the "Ingest vs export cost" row
    # below, and until #526 wave 3 this module declared nothing at all and rode on a
    # DASHBOARD-scoped declaration made by a module that no longer exists.
    #
    # A sibling tab's declaration would NOT do. Grafana resolves a tab-scoped variable
    # per tab (verified live), which is exactly what makes the scoping useful and also
    # what makes borrowing one from a neighbour fail — silently, as a row that renders
    # permanently hidden and looks identical to one correctly hidden for want of data.
    # The registry gate did not catch this because it only asked whether the name was
    # declared SOMEWHERE; test_sentinel_registry now checks resolution per scope.
    sentinel("has_selfobs", "tailscale2otel_series_active", scope)

    OVF = '{otel_metric_overflow="true", __name__=~"tailscale.*"}'
    overflow = [
        (
            panel(
                "Metrics over cardinality cap",
                "stat",
                [prom_t(f"count(count by (__name__) ({OVF}))", instant=True)],
                unit="short",
                thresholds=thr([(None, "green"), (1, "red")]),
                options=stat_opts(color="background"),
                novalue="Overflow unknown — no overflow-labelled series observed; absence is not proof of zero overflow.",
                desc="Metric families that exceeded the configured per-metric series cap and are "
                "now collapsing excess series into one otel_metric_overflow "
                "series — SILENT per-series detail loss. >0 means raise metric_limit or lower flow "
                "cardinality (ephemeral source_port is the biggest driver).",
            ),
            6,
            5,
        ),
        (
            panel(
                "Busiest metric — % of cap",
                "stat",
                [
                    prom_t(
                        "max(tailscale2otel_series_active) / on() group_left() "
                        "(max(tailscale2otel_series_limit) > 0)" + _CAPACITY_GUARD,
                        instant=True,
                    )
                ],
                unit="percentunit",
                min_=0,
                max_=1,
                thresholds=thr([(None, "green"), (0.8, "yellow"), (1, "red")]),
                options=stat_opts(color="background"),
                novalue=_NO_CAP,
                desc="Highest per-metric active-series count as a fraction of the configured "
                "tailscale2otel_series_limit, for observed reporters only. Capacity is uncertain when a "
                "visible reporter lacks a positive limit; completely missing reporters cannot be detected.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Total active series",
                "stat",
                [prom_t("sum(tailscale2otel_series_active)", instant=True)],
                unit="short",
                options=stat_opts(graph="area", color="value"),
                desc="Sum of active series across all tailscale2otel metrics (a proxy for ingest cost).",
            ),
            6,
            5,
        ),
        (
            panel(
                "Metric families tracked",
                "stat",
                [
                    prom_t(
                        "count(count by (metric_name) (tailscale2otel_series_active))", instant=True
                    )
                ],
                unit="short",
                options=stat_opts(),
                desc="Distinct metric_name values in the active-series reports, deduplicated across "
                "reporters and runtimes. Scoped to the selected tailnets, not per runtime. "
                "All includes all tailnet runtimes and process reporters without a tailnet label. "
                "Counts reports visible to this instant query, not a latest-state inventory; "
                "Total active series separately sums reporter series counts as a cost proxy.",
            ),
            6,
            5,
        ),
    ]
    budget = [
        (
            panel(
                "Series cap utilization over time (top $topn)",
                "timeseries",
                [
                    prom_t(
                        "topk($topn, max by (metric_name) (tailscale2otel_series_active) "
                        "/ on() group_left() (max(tailscale2otel_series_limit) > 0))"
                        + _CAPACITY_GUARD,
                        legend="{{metric_name}}",
                    )
                ],
                unit="percentunit",
                min_=0,
                max_=1,
                custom=dict(ts_custom(), axisLabel="share of series cap"),
                options=ts_opts(placement="right"),
                novalue=_NO_CAP,
                desc="Per-metric utilization of the configured series cap over time, top-N. "
                "Watch the flow families. Observed reporters only; a visible reporter without a positive "
                "limit makes capacity uncertain, and completely missing reporters cannot be detected.",
            ),
            24,
            8,
        ),
    ]
    flow = [
        (
            panel(
                "Flow series: raw vs bounded rollup",
                "timeseries",
                [
                    prom_t(
                        'max(tailscale2otel_series_active{metric_name="tailscale.network.io"})',
                        legend="io raw",
                    ),
                    prom_t(
                        'max(tailscale2otel_series_active{metric_name="tailscale.network.io.rollup"})',
                        legend="io rollup",
                    ),
                    prom_t(
                        'max(tailscale2otel_series_active{metric_name="tailscale.network.packets"})',
                        legend="packets raw",
                    ),
                    prom_t(
                        'max(tailscale2otel_series_active{metric_name="tailscale.network.packets.rollup"})',
                        legend="packets rollup",
                    ),
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                desc="Reported active-series counts for raw and bounded-rollup flow families. Compare raw "
                "counts with the configured limit exported as tailscale2otel_series_limit; "
                "cardinality.metric_limit <= 0 means unlimited, with no limit gauge emitted. "
                "When raw families overflow a positive cap, use the ROLLUP talker panels on the Network tab.",
            ),
            12,
            7,
        ),
        (
            panel(
                "__other__ rollup share",
                "stat",
                [
                    prom_t(
                        f'(sum(rate(tailscale_network_io_rollup_bytes_total{{tailscale_dst_node="__other__"}}[{RI}])) or vector(0)) / '
                        f"clamp_min(sum(rate(tailscale_network_io_rollup_bytes_total[{RI}])), 1)",
                        instant=True,
                    )
                ],
                unit="percentunit",
                thresholds=thr([(None, "green"), (0.5, "yellow"), (0.8, "red")]),
                options=stat_opts(color="background"),
                desc="Fraction of rollup bytes folded into the bounded __other__ bucket. High = many small talkers.",
            ),
            6,
            7,
        ),
        (
            panel(
                "Flow log records dropped/s",
                "timeseries",
                [
                    prom_t(
                        f"sum(rate(tailscale_network_flow_logs_dropped_total[{RI}])) or vector(0)",
                        legend="dropped/s",
                    )
                ],
                unit="cps",
                custom=ts_custom(),
                options=ts_opts(),
                desc="Flow LOG records suppressed by the per-window volume guard "
                "(collectors.flowlogs.max_log_records_per_window). Metrics are never dropped, only logs.",
            ),
            6,
            7,
        ),
    ]
    dedup = [
        (
            panel(
                "Dedup set size",
                "timeseries",
                [
                    prom_t(
                        "max by (dedup_set) (tailscale2otel_dedup_size_ratio)",
                        legend="{{dedup_set}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(),
                desc="Keys held in each cross-source de-duplication set (a count).",
            ),
            12,
            6,
        ),
        (
            panel(
                "Dedup evictions/s",
                "timeseries",
                [
                    prom_t(
                        f"sum by (dedup_set) (rate(tailscale2otel_dedup_evictions_total[{RI}]))",
                        legend="{{dedup_set}}",
                    )
                ],
                unit="cps",
                custom=ts_custom(),
                options=ts_opts(),
                desc="Steady-state evictions are normal: dedup keys are effectively unique, so a full set evicts one key per insert forever even when healthy. Only evictions approaching a set's capacity within one poll interval indicate real overlap loss (boundary double-counting).",
            ),
            12,
            6,
        ),
    ]

    # C5: additional headroom panels added to the overflow row (Task 1.8 Step 1)
    overflow += [
        # No zero-fill: the gauge is emitted only for a positive limit. Missing
        # limits cannot distinguish unlimited configuration from telemetry loss.
        (
            panel(
                "Series limit",
                "stat",
                [prom_t("max(tailscale2otel_series_limit)" + _CAPACITY_GUARD, instant=True)],
                unit="short",
                options=stat_opts(),
                novalue=_NO_CAP,
                desc="Configured positive per-metric series limit (cardinality.metric_limit), exported as "
                "tailscale2otel_series_limit. A value <= 0 configures unlimited mode and the "
                "limit gauge is not emitted; absence can also mean self-observability is unavailable. "
                "Maximum observed positive limit, not proof of full reporter coverage. A visible reporter "
                "without a positive limit suppresses this aggregate as uncertain.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Overflowing now",
                "stat",
                [prom_t("sum(tailscale2otel_series_overflowing_ratio)", instant=True)],
                unit="short",
                thresholds=thr([(None, "green"), (1, "red")]),
                options=stat_opts(color="background"),
                novalue="Overflow unknown — no reporter telemetry observed.",
                desc="Sum of reported per-family overflow indicators across process/runtime reporters. "
                "Zero means observed reporters reported zero, not that missing reporters are healthy. "
                "Coverage of partial or entirely missing reporters remains unknown. "
                "Replicas can report the same family; this is not a distinct-family inventory. "
                ">0 means reported detail loss under a configured positive series cap.",
            ),
            6,
            5,
        ),
        (
            panel(
                "Per-metric utilization (top-N)",
                "table",
                [
                    prom_t(
                        "topk($topn, max by (metric_name) (tailscale2otel_series_active) / on() group_left() (max(tailscale2otel_series_limit) > 0))"
                        + _CAPACITY_GUARD,
                        instant=True,
                        fmt="table",
                    )
                ],
                transformations=[
                    organize(
                        exclude=[
                            "Time",
                            "job",
                            "instance",
                            "service_instance_id",
                            "service_name",
                            "service_namespace",
                        ],
                        rename={"metric_name": "Metric", "Value": "Utilization"},
                    )
                ],
                unit="percentunit",
                novalue=_NO_CAP,
                desc="Per-metric active-series count divided by the series limit — utilization as a fraction. "
                "1.0 = at cap relative to the maximum observed positive limit. Uses / on() group_left() "
                "for the aggregate limit. Observed reporters only: a visible reporter without a positive "
                "limit makes capacity uncertain; completely missing reporters cannot be detected.",
            ),
            12,
            5,
        ),
    ]

    # Keep the two overflow evidence sources side by side, without joining or hiding
    # disagreements: self-reports use a lookback; overflow labels are an instant view.
    diagnostics = [
        (
            panel(
                "Overflowing families",
                "table",
                [prom_t(f"count by (__name__) ({OVF})", instant=True, fmt="table")],
                novalue="No overflow-labelled families observed — overflow unknown, not proof all series are resolved.",
                transformations=[
                    organize(
                        exclude=[
                            "Time",
                            "Value",
                            "job",
                            "instance",
                            "service_instance_id",
                            "service_name",
                            "service_namespace",
                        ],
                        rename={"__name__": "Metric"},
                    )
                ],
                desc="Metric families with otel_metric_overflow=true series visible to the instant query. "
                "Compare with Metrics overflowing now: backend Prometheus names differ from "
                "self-reported metric_name values, and the sources can disagree because of "
                "lookback, ingestion delay, or reporter scope. Neither inventory replaces the other.",
            ),
            12,
            6,
        ),
        (
            panel(
                "Metrics overflowing now",
                "table",
                [
                    prom_t(
                        f"max by (metric_name) (last_over_time(tailscale2otel_series_overflowing_ratio[{WIN_FAST}])) == 1",
                        instant=True,
                        fmt="table",
                    )
                ],
                novalue="No overflowing families observed — missing reporter coverage remains unknown; see Overflowing now for observed zero.",
                transformations=[
                    organize(
                        exclude=[
                            "Time",
                            "job",
                            "instance",
                            "service_instance_id",
                            "service_name",
                            "service_namespace",
                            "Value",
                        ],
                        rename={"metric_name": "Metric"},
                    )
                ],
                desc="Metric families whose last observed sample within the lookback window indicates overflow "
                "(overflowing_ratio == 1) for at least one process/runtime reporter. Reported families vary with "
                "enabled collectors and reporters; this is not a live backend inventory. "
                "Overflow indicates detail loss under a configured positive series cap. "
                "Compare with Overflowing families: self-reported metric_name values differ from "
                "backend Prometheus names, and the sources can disagree because of lookback, "
                "ingestion delay, or reporter scope. Neither inventory replaces the other.",
            ),
            12,
            6,
        ),
    ]

    # Active-series cost drivers, by group and by metric family.
    bygroup = [
        (
            panel(
                "Active series by group",
                "barchart",
                [
                    prom_t(
                        f"sum by (metric_group) (last_over_time(tailscale2otel_series_by_group[{WIN_FAST}]))",
                        legend="{{metric_group}}",
                        instant=True,
                        fmt="table",
                    )
                ],
                unit="short",
                options=barchart_opts(),
                transformations=[organize(exclude=["Time"])],
                desc="Reported active-series counts summed by metric_group across process/runtime reporters "
                "over the lookback window — a cost-driver view, not a live backend inventory. "
                "Groups reflect logical metric domains and vary with enabled collectors and reporting replicas.",
            ),
            24,
            8,
        ),
        (
            panel(
                "Active series by metric family",
                "barchart",
                [
                    prom_t(
                        "topk($topn, max by (metric_name) (tailscale2otel_series_active))",
                        instant=True,
                        fmt="table",
                    )
                ],
                unit="short",
                options=barchart_opts(),
                transformations=[
                    organize(
                        exclude=[name for name in TBL_NOISE if name != "Value"],
                        index={"metric_name": 0, "Value": 1},
                    )
                ],
                novalue="No active-series inventory from exporter self-observability.",
                desc="Top-$topn metric families by active-series count, using the maximum reported "
                "count per family across visible reporters.",
            ),
            24,
            9,
        ),
    ]

    # New row: ingest vs export cost (Task 1.8 Step 3 + 1H.3)
    cost = [
        (
            panel(
                "Ingest vs export cost (per minute)",
                "timeseries",
                [
                    prom_t(
                        f"sum(rate(tailscale2otel_export_datapoints_total[{RI}]))*60",
                        legend="exported datapoints/min",
                    ),
                    prom_t(
                        f"sum(rate(tailscale2otel_export_log_records_total[{RI}]))*60",
                        legend="exported log records/min",
                    ),
                    prom_t(
                        f"sum by (source, signal) (rate(tailscale2otel_ingest_records_total[{RI}]))*60",
                        legend="{{source}}/{{signal}} ingested records/min",
                    ),
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                desc="Exported datapoints, exported log records and per-source ingested records, all per minute. "
                "Rising DPM driven by a single source → check that group in 'Active series by group'.",
            ),
            24,
            8,
        ),
    ]

    # #405: the node-metrics DISTINCT-NAME budget. This lives here rather than on the
    # Node Metrics tab because the thing being exhausted is a cardinality budget, and
    # the loss it causes is silent: over-budget samples are dropped, the scrape still
    # succeeds, and the target never learns.
    #
    # There is no accepted-sample counter to pair the drop rate against — the scraper
    # forwards verbatim and counts nothing — so the honest denominator is the active
    # series the budget actually governs: forwarded passthrough names are uncataloged
    # and therefore bucket under metric_group="other".
    namebudget = [
        (
            panel(
                "Forwarded metric-name drops/s by reason",
                "timeseries",
                [
                    prom_t(
                        f"sum by (reason) (rate(tailscale2otel_nodemetrics_metric_names_dropped_total[{RI}]))",
                        legend="dropped {{reason}}",
                    ),
                    prom_t(
                        f'sum(last_over_time(tailscale2otel_series_by_group{{metric_group="other"}}[{WIN_FAST}]))',
                        legend="forwarded/uncataloged series active",
                        refid="B",
                    ),
                ],
                unit="cps",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                overrides=[
                    {
                        "matcher": {
                            "id": "byName",
                            "options": "forwarded/uncataloged series active",
                        },
                        "properties": [
                            {"id": "unit", "value": "short"},
                            {"id": "custom.axisPlacement", "value": "right"},
                        ],
                    }
                ],
                novalue="No node-metrics name-budget series. Requires node_metrics.enabled with at "
                "least one target, and self_observability.enabled.",
                desc="Samples dropped because their metric NAME had not been seen before and the "
                "distinct-name budget (node_metrics.max_distinct_metrics, default 2000) was "
                "already exhausted. Targets choose their own names and each new one creates a "
                "permanent instrument, so the budget is a hard bound on a node-controlled "
                "input. Read the drop rate against the active uncataloged series count on the "
                "right axis: that is the population the budget governs. Sustained drops mean "
                "raising max_distinct_metrics or tightening metric_allow/metric_deny.",
            ),
            12,
            7,
        ),
        (
            panel(
                "Metric names dropped over the window",
                "stat",
                [
                    prom_t(
                        "sum(increase(tailscale2otel_nodemetrics_metric_names_dropped_total[$__range])) or vector(0)",
                        instant=True,
                    )
                ],
                unit="short",
                thresholds=thr([(None, "green"), (1, "yellow")]),
                options=stat_opts(color="background"),
                novalue="No node-metrics name-budget series. Requires node_metrics.enabled with at "
                "least one target, and self_observability.enabled.",
                desc="Total forwarded samples lost to the distinct-name budget over the dashboard's "
                "time range. Any non-zero value means a scrape target is presenting more "
                "distinct metric names than the budget allows.",
            ),
            12,
            7,
        ),
    ]

    sentinel("has_aperture", "tailscale_aperture_requests_total", scope)
    aperture = [
        (
            panel(
                "Aperture completions/s",
                "timeseries",
                [
                    prom_t(
                        f"sum(rate(tailscale_aperture_requests_total[{RI}]))", legend="requests/s"
                    )
                ],
                unit="reqps",
                custom=ts_custom(),
                options=ts_opts(),
                desc="Accepted completions across the process after replay suppression.",
            ),
            6,
            7,
        ),
        (
            panel(
                "Aperture tokens/s",
                "timeseries",
                [
                    prom_t(
                        f"sum by (token_type) (rate(tailscale_aperture_tokens_total[{RI}]))",
                        legend="{{token_type}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(),
                desc="Reported token rates across the process. Types can overlap, so do not add them.",
            ),
            6,
            7,
        ),
        (
            panel(
                "Aperture estimated cost (USD/hour)",
                "timeseries",
                [
                    prom_t(
                        f"3600 * sum(rate(tailscale_aperture_estimated_cost_total[{RI}]))",
                        legend="USD/hour",
                    )
                ],
                unit="currencyUSD",
                custom=ts_custom(),
                options=ts_opts(),
                desc="Estimated hourly spend at the current rate across the process. Excludes missing costs.",
            ),
            6,
            7,
        ),
        (
            panel(
                "Aperture completions in Loki (this range)",
                "stat",
                [
                    loki_t(
                        'sum(count_over_time({service_name="tailscale2otel"} | event_name=`tailscale.aperture.completed` [$__range]))',
                        instant=True,
                    )
                ],
                unit="short",
                options=stat_opts(color="value", graph="none"),
                desc="Completion records delivered to Loki across the process during the selected range.",
            ),
            6,
            7,
        ),
    ]

    return [
        row("Cardinality cap & overflow", overflow),
        row("Overflow diagnostics — self-report vs backend labels", diagnostics),
        row("Active series by group", bygroup),
        row("Series budget", budget),
        row("Ingest vs export cost", cost, present="has_selfobs"),
        row("Node-metrics name budget", namebudget),
        row("Flow cardinality drivers", flow),
        row("Cross-source dedup", dedup),
        row("Aperture completions", aperture, present="has_aperture"),
    ]
