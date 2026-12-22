"""Exporter-wide Aperture usage on the Tailnet dashboard."""

from builder import (
    RI,
    bargauge_opts,
    logs_opts,
    loki_t,
    panel,
    prom_t,
    row,
    sentinel,
    stat_opts,
    ts_custom,
    ts_opts,
)

_COMPLETIONS = '{service_name="tailscale2otel"} | event_name=`tailscale.aperture.completed`'


def _snapshot(expr, collector):
    # A failed poll can leave a previous snapshot on the same exporter.
    return (
        f"({expr}) and on (job, instance, tailscale2otel_provider) "
        f'(tailscale2otel_scrape_success_ratio{{io_m7kni_exporter_collector_name="{collector}"}} == 1)'
    )


def tab_aperture_usage(scope):
    sentinel("has_usage_models", "tailscale_aperture_model_requests_total", scope)
    sentinel(
        "has_usage_gateway",
        'tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturemetrics"}',
        scope,
    )
    sentinel("has_usage_quota", "tailscale_aperture_quota_buckets_ratio", scope)

    # Count individual records so even the first receipt on a new exporter counts.
    totals = [
        (
            panel(
                "Aperture completions logged (summary)",
                "stat",
                [loki_t(f"sum(count_over_time({_COMPLETIONS} [$__range]))", instant=True)],
                unit="short",
                options=stat_opts(),
                novalue="No completion records",
                desc="Completion records delivered to Loki in this range. All Aperture panels "
                "cover the selected exporters, even when you select one tailnet. Check "
                "Exporter health for receiver and delivery problems.",
                late_slot=30,
            ),
            6,
            5,
        ),
        (
            panel(
                "Aperture tokens by type (this range)",
                "stat",
                [
                    prom_t(
                        "sum by (token_type) (increase(tailscale_aperture_tokens_total[$__range]))",
                        legend="{{token_type}}",
                        instant=True,
                    )
                ],
                unit="short",
                options=stat_opts(text="value_and_name"),
                novalue="No reported token counts",
                desc="Estimated token counts from counter increases. Cached and reasoning "
                "tokens can overlap other types. Do not add these figures together.",
                late_slot=31,
            ),
            8,
            5,
        ),
        (
            panel(
                "Aperture estimated cost (this range)",
                "stat",
                [
                    prom_t(
                        "sum(increase(tailscale_aperture_estimated_cost_total[$__range]))",
                        instant=True,
                    )
                ],
                unit="currencyUSD",
                options=stat_opts(),
                novalue="No reported cost samples",
                desc="Estimated USD spend from counter increases for completions with reported "
                "costs. A new counter needs two samples before an increase can be calculated.",
                late_slot=32,
            ),
            5,
            5,
        ),
        (
            panel(
                "Time since last Aperture completion (summary)",
                "stat",
                [
                    prom_t(
                        "clamp_min(time() - max(tailscale_aperture_last_received_timestamp_seconds), 0)",
                        instant=True,
                    )
                ],
                unit="s",
                options=stat_opts(),
                novalue="No unique receipt seen",
                desc="Age of the latest unique completion across reporting receivers. "
                "A restart clears the timestamp until the next receipt.",
                late_slot=33,
            ),
            5,
            5,
        ),
    ]
    traffic = panel(
        "Aperture completions per minute",
        "timeseries",
        [
            prom_t(
                f"60 * sum(rate(tailscale_aperture_requests_total[{RI}]))",
                legend="completions/min",
            )
        ],
        unit="short",
        custom=ts_custom(),
        options=ts_opts(),
        novalue="No completion rate samples",
        desc="Average accepted completions per minute after replay suppression. "
        "The rate window adapts to the selected time range.",
        late_slot=34,
    )
    models = panel(
        "Aperture completions by provider and model (this range)",
        "bargauge",
        [
            prom_t(
                "topk($topn, sum by (gen_ai_provider_name, gen_ai_request_model) "
                "(increase(tailscale_aperture_model_requests_total[$__range])))",
                legend="{{gen_ai_provider_name}} / {{gen_ai_request_model}}",
                instant=True,
            )
        ],
        unit="short",
        min_=0,
        options=bargauge_opts(),
        novalue="No model counts in range",
        desc="Estimated completions by configured provider and model. Unrecognised values "
        "appear as other. Top N limits the number of combinations.",
        late_slot=35,
    )
    outcomes = [
        (
            panel(
                "Aperture gateway responses & hooks by status (summary)",
                "timeseries",
                [
                    prom_t(
                        _snapshot(
                            "label_replace(tailscale_aperture_gateway_responses_lifetime_ratio, "
                            '"operation", "responses", "", "") or '
                            "label_replace(tailscale_aperture_gateway_hook_calls_lifetime_ratio, "
                            '"operation", "hooks", "", "")',
                            "aperturemetrics",
                        ),
                        legend="{{operation}} {{status_class}} · {{job}} / {{instance}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No successful gateway snapshot",
                desc="Lifetime counts per gateway as seen by each exporter. A gateway restart "
                "can reduce the totals. HTTP 429 has its own group.",
                late_slot=36,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway failures by kind (summary)",
                "timeseries",
                [
                    prom_t(
                        _snapshot(
                            "tailscale_aperture_gateway_failures_lifetime_ratio", "aperturemetrics"
                        ),
                        legend="{{failure_kind}} · {{job}} / {{instance}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No successful gateway snapshot",
                desc="Gateway lifetime failures by kind, shown separately for each exporter. "
                "Use Exporter health to investigate gaps in gateway polling.",
                late_slot=37,
            ),
            12,
            7,
        ),
    ]
    quotas = panel(
        "Aperture quota balances and paused buckets",
        "timeseries",
        [
            prom_t(
                _snapshot(
                    "tailscale_aperture_quota_buckets_ratio or "
                    'label_replace(tailscale_aperture_quota_paused_ratio, "balance_band", "paused", "", "")',
                    "aperturequota",
                ),
                legend="{{balance_band}} · {{job}} / {{instance}}",
            )
        ],
        unit="short",
        custom=ts_custom(),
        options=ts_opts(placement="right"),
        novalue="No successful quota snapshot",
        desc="Quota buckets per exporter after successful polls. Low means below 20% but "
        "above zero. Depleted means zero or less. Paused buckets can be in any band.",
        late_slot=38,
    )
    logs = panel(
        "Aperture completion logs (summary)",
        "logs",
        [loki_t(_COMPLETIONS, maxlines=100)],
        options=logs_opts(),
        desc="Up to 100 recent completion records across exporters. Expand a record for "
        "reported token counts and estimated cost.",
        late_slot=39,
    )
    return [
        row("Aperture usage · exporter-wide across all tailnets", totals),
        row("Aperture webhook traffic", [(traffic, 24, 7)]),
        row("Aperture model mix", [(models, 24, 7)], present="has_usage_models"),
        row("Aperture gateway outcomes", outcomes, present="has_usage_gateway"),
        row("Aperture quota summary", [(quotas, 24, 7)], present="has_usage_quota"),
        row("Recent Aperture completions", [(logs, 24, 8)]),
    ]
