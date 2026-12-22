"""Aperture usage, quota health and traces."""

from builder import (
    DASHBOARD,
    RI,
    logs_opts,
    loki_t,
    panel,
    prom_t,
    raw_sentinel,
    row,
    sentinel,
    stat_opts,
    tempo_t,
    ts_custom,
    ts_opts,
)


def _series(expressions, legend="{{aperture_series}} {{job}} / {{instance}}"):
    """Keep each metric's series and give it a display label in one panel query."""
    return prom_t(
        " or ".join(
            f'label_replace({expr}, "aperture_series", "{label}", "", "")'
            for label, expr in expressions.items()
        ),
        legend=legend,
    )


def tab_aperture(scope):
    # A receiver, including an idle one, and a quota-only deployment both
    # warrant the tab. A failed first quota poll must remain visible.
    raw_sentinel(
        "has_aperture_features",
        "query_result(count(tailscale_aperture_inflight or tailscale_aperture_requests_total "
        'or tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturequota"} '
        'or tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturemetrics"}))',
        DASHBOARD,
    )
    sentinel(
        "has_aperture_quota",
        'tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturequota"}',
        scope,
    )
    sentinel("has_aperture_models", "tailscale_aperture_model_requests_total", scope)
    sentinel(
        "has_aperture_gateway",
        'tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturemetrics"}',
        scope,
    )
    sentinel("has_aperture", "tailscale_aperture_requests_total", scope)
    usage = [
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

    quota = [
        (
            panel(
                "Aperture quota buckets by balance band",
                "timeseries",
                [
                    prom_t(
                        "tailscale_aperture_quota_buckets_ratio",
                        legend="{{job}} / {{instance}} · {{balance_band}}",
                    )
                ],
                unit="short",
                custom=ts_custom(style="line"),
                options=ts_opts(placement="right"),
                novalue="No successful Aperture quota snapshot in view",
                desc="Last successful quota observation per exporter. Low means positive balance "
                "below 20% of capacity. Depleted means zero or less. Unknown means the "
                "fraction could not be determined. Check poll success and age before acting.",
                late_slot=8,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture paused quota buckets",
                "timeseries",
                [
                    prom_t(
                        "tailscale_aperture_quota_paused_ratio",
                        legend="{{job}} / {{instance}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No successful Aperture quota snapshot in view",
                desc="Paused quota buckets per exporter, across every balance band.",
                late_slot=9,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture quota poll success",
                "timeseries",
                [
                    prom_t(
                        'tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturequota"}',
                        legend="{{job}} / {{instance}}",
                    )
                ],
                unit="percentunit",
                min_=0,
                max_=1,
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                desc="Whether the most recent quota read succeeded. A failed poll can leave a "
                "previous quota snapshot visible.",
                late_slot=10,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture quota poll staleness",
                "timeseries",
                [
                    prom_t(
                        'tailscale2otel_scrape_staleness_seconds{io_m7kni_exporter_collector_name="aperturequota"}',
                        legend="{{job}} / {{instance}}",
                    )
                ],
                unit="s",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                desc="Elapsed time since the last successful quota scrape. Counts up from "
                "exporter startup until the first success.",
                late_slot=11,
            ),
            12,
            7,
        ),
    ]
    gateway = [
        (
            panel(
                "Aperture gateway metric inventory",
                "timeseries",
                [
                    _series(
                        {
                            "families": "tailscale_aperture_gateway_families_ratio",
                            "samples": "tailscale_aperture_gateway_samples_ratio",
                        }
                    ),
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                overrides=[
                    {
                        "matcher": {"id": "byRegexp", "options": "^samples .*$"},
                        "properties": [{"id": "custom.axisPlacement", "value": "right"}],
                    },
                ],
                novalue="No successful Aperture metrics scrape in view",
                desc="Metric families exposed by the gateway (left) and decoded sample points "
                "(right) per collector. Each histogram or summary contributes one point "
                "per series. A successful empty scrape reports zero.",
                late_slot=18,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway metrics poll health",
                "timeseries",
                [
                    prom_t(
                        'tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturemetrics"}',
                        legend="success {{job}} / {{instance}}",
                    ),
                    prom_t(
                        'tailscale2otel_scrape_staleness_seconds{io_m7kni_exporter_collector_name="aperturemetrics"}',
                        legend="staleness {{job}} / {{instance}}",
                    ),
                ],
                unit="percentunit",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                overrides=[
                    {
                        "matcher": {"id": "byRegexp", "options": "^staleness .*$"},
                        "properties": [
                            {"id": "unit", "value": "s"},
                            {"id": "custom.axisPlacement", "value": "right"},
                        ],
                    },
                ],
                desc="Last scrape outcome (left) and elapsed time since the last successful "
                "read (right). A failure can indicate a gateway, transport or access problem.",
                late_slot=19,
            ),
            12,
            7,
        ),
    ]
    activity = [
        (
            panel(
                "Aperture gateway activity",
                "timeseries",
                [
                    _series(
                        {
                            "in-flight": "tailscale_aperture_gateway_inflight_ratio",
                            "users": "tailscale_aperture_gateway_users_ratio",
                            "unknown models": "tailscale_aperture_gateway_unknown_models_ratio",
                        }
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No native Aperture activity samples in view",
                desc="Gateway-reported requests in flight, users and unknown models per exporter. "
                "Counts reflect the gateway's aggregate inventory. User and model identities are excluded.",
                late_slot=22,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway storage",
                "timeseries",
                [
                    prom_t(
                        "tailscale_aperture_gateway_storage_bytes",
                        legend="{{storage}} {{job}} / {{instance}}",
                    )
                ],
                unit="bytes",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No native Aperture storage samples in view",
                desc="Bytes in the gateway's database and its write-ahead log. This storage "
                "belongs to Aperture and is separate from the exporter's ingress WAL.",
                late_slot=23,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway responses & hooks by status",
                "timeseries",
                [
                    _series(
                        {
                            "model responses": "tailscale_aperture_gateway_responses_lifetime_ratio",
                            "hook calls": "tailscale_aperture_gateway_hook_calls_lifetime_ratio",
                        },
                        legend="{{aperture_series}} {{status_class}} · {{job}} / {{instance}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No native Aperture response samples in view",
                desc="Cumulative model responses and hook calls from the gateway, grouped by "
                "status class. HTTP 429 is separate from other 4xx responses. Values can fall "
                "after a gateway restart or a change in the set of upstream series.",
                late_slot=24,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway failures by kind",
                "timeseries",
                [
                    prom_t(
                        "tailscale_aperture_gateway_failures_lifetime_ratio",
                        legend="{{failure_kind}} · {{job}} / {{instance}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No native Aperture failure samples in view",
                desc="Cumulative gateway snapshots by failure kind. Absent input families are "
                "omitted. A change in the gateway's available series can lower these counts.",
                late_slot=25,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway & receiver mean duration",
                "timeseries",
                [
                    prom_t(
                        "(tailscale_aperture_gateway_duration_lifetime_sum_seconds "
                        "/ (tailscale_aperture_gateway_duration_lifetime_count_ratio > 0)) or "
                        "label_replace(tailscale_aperture_request_duration_seconds_sum "
                        "/ (tailscale_aperture_request_duration_seconds_count > 0), "
                        '"source", "receiver", "", "")',
                        legend="{{source}} · {{job}} / {{instance}}",
                    ),
                ],
                unit="s",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No positive duration counts in view",
                desc="Native gateway averages for model response and hook execution beside "
                "average time handling webhook HTTP requests in the exporter. Each value "
                "uses its source's cumulative duration and count. The operations and "
                "cumulative windows can differ.",
                late_slot=26,
            ),
            24,
            7,
        ),
    ]
    model = [
        (
            panel(
                "Aperture completions/s by model and provider",
                "timeseries",
                [
                    prom_t(
                        "sum by (gen_ai_provider_name, gen_ai_request_model) "
                        f"(rate(tailscale_aperture_model_requests_total[{RI}]))",
                        legend="{{gen_ai_provider_name}} / {{gen_ai_request_model}}",
                    )
                ],
                unit="reqps",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                desc="Accepted completions classified by the configured provider and model "
                "allowlists. Use total completions for all accepted requests.",
                late_slot=12,
            ),
            24,
            7,
        ),
    ]
    correlation = [
        (
            panel(
                "Aperture completion logs",
                "logs",
                [
                    loki_t(
                        '{service_name="tailscale2otel"} | event_name=`tailscale.aperture.completed`',
                        maxlines=100,
                    )
                ],
                options=logs_opts(),
                desc="Accepted completion records with numeric usage and cost when reported. "
                "Use the trace ID on records with context to find their delivery in Tempo.",
                late_slot=13,
            ),
            24,
            7,
        ),
        (
            panel(
                "Aperture inference traces",
                "table",
                [
                    tempo_t(
                        '{resource.service.name = "tailscale2otel" && span.agento11y.record = true '
                        '&& span.gen_ai.operation.name != ""}'
                    )
                ],
                novalue="No opt-in Aperture inference spans in Tempo for this range",
                desc="Inference spans emitted from trusted completion timing. Requires the "
                "optional Agent Observability integration and a Tempo destination receiving "
                "those traces. Select All tailnets to see process-level traces.",
                late_slot=14,
            ),
            24,
            8,
        ),
    ]

    return [
        row("Aperture completions", usage, present="has_aperture"),
        row("Quota balances & poll health", quota, present="has_aperture_quota"),
        row("Gateway metrics scrape", gateway, present="has_aperture_gateway"),
        row("Gateway activity & outcomes", activity, present="has_aperture_gateway"),
        row("Usage by model & provider", model, present="has_aperture_models"),
        row(
            "Completion logs & inference traces", correlation, present="has_aperture", collapse=True
        ),
    ]
