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
_ALL_COMPLETIONS = (
    '{service_name="tailscale2otel"} '
    "| event_name=~`tailscale.aperture.completed|tailscale.aperture.no_cost_reported` "
    "| line_format `{{ __line__ }}"
    "{{ if .gen_ai_request_model }} · {{ .gen_ai_provider_name }} / {{ .gen_ai_request_model }}{{ end }}"
    "{{ if .user_agent_name }} · {{ .user_agent_name }}{{ end }}"
    "{{ if .user_name }} · {{ .user_name }}{{ end }}"
    "{{ if .url_path }} · {{ .url_path }}{{ end }}"
    "{{ if .estimated_dollars }} · {{ .estimated_dollars }} USD{{ end }}`"
)


def _usage_by(what, labels, late_slot, selector=""):
    """Spend, tokens and calls for one breakdown, a third of the row each."""
    legend = " / ".join("{{" + label + "}}" for label in labels)
    measures = [
        ("spend", "estimated_cost", "", "currencyUSD", "Estimated spend in US dollars"),
        ("tokens", "tokens", 'token_type=~"input|output"', "short", "Input plus output tokens"),
        ("calls", "requests", "", "short", "Calls with a cost estimate"),
    ]
    panels = []
    for offset, (name, metric, matcher, unit, desc) in enumerate(measures):
        matchers = ", ".join(m for m in (matcher, selector) if m)
        expr = (
            f"sum by ({', '.join(labels)}) "
            f"(increase(tailscale_aperture_{metric}_total{{{matchers}}}[$__range]))"
        )
        for label in labels:
            # Samples from before this breakdown existed have no such label.
            expr = f'label_replace({expr}, "{label}", "not recorded", "{label}", "")'
        panels.append(
            (
                panel(
                    f"Aperture {name} by {what} (this range)",
                    "bargauge",
                    [prom_t(f"topk($topn, {expr})", legend=legend, instant=True)],
                    unit=unit,
                    min_=0,
                    options=bargauge_opts(),
                    novalue="No Aperture completions counted in this range",
                    desc=f"{desc}, from counter increases. The first call of a new combination "
                    "needs a second sample before it counts. Top N limits the bars.",
                    late_slot=late_slot + offset,
                ),
                8,
                7,
            )
        )
    return panels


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
    sentinel("has_usage_caller", 'tailscale_aperture_requests_total{user_name!=""}', scope)
    sentinel("has_usage_balance", "tailscale_aperture_quota_remaining", scope)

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
    no_cost = panel(
        "Aperture calls with no cost reported per minute",
        "timeseries",
        [
            prom_t(
                "60 * sum by (gen_ai_provider_name, gen_ai_request_model) "
                f"(rate(tailscale_aperture_no_cost_reported_total[{RI}]))",
                legend="{{gen_ai_provider_name}} / {{gen_ai_request_model}}",
            )
        ],
        unit="short",
        custom=ts_custom(),
        options=ts_opts(),
        novalue="No calls without a cost",
        desc="Accepted completions that carried no cost estimate. The gateway does not say why. "
        "Compare with its response status panel: the upstream call can have failed, or the "
        "model can be unpriced. Completions per minute excludes these calls.",
        late_slot=41,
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
        desc="Estimated completions by provider and model. Values outside a configured "
        "allowlist or the combination limit appear as other. Top N limits the bars.",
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
    balances = panel(
        "Aperture quota balance and capacity by bucket",
        "bargauge",
        [
            prom_t(
                "topk($topn, max by (tailscale_aperture_quota_name) "
                f"(tailscale_aperture_quota_{kind}))",
                legend="{{tailscale_aperture_quota_name}} " + kind,
                refid=refid,
                instant=True,
            )
            for refid, kind in (("A", "remaining"), ("B", "capacity"))
        ],
        unit="currencyUSD",
        options=bargauge_opts(),
        novalue="No quota state received",
        desc="Latest state of each bucket that applied to a recent call, in US dollars. A bucket "
        "changes here only when a call uses it, so a refill shows on the next call.",
        late_slot=42,
    )
    logs = panel(
        "Aperture completion logs (summary)",
        "logs",
        [loki_t(_ALL_COMPLETIONS, maxlines=100)],
        options=logs_opts(),
        desc="Up to 100 recent completion records across exporters, with or without a cost. "
        "Expand a record for the session, node, request ID, token counts and cost basis.",
        late_slot=39,
    )
    return [
        row("Aperture usage · exporter-wide across all tailnets", totals),
        row("Aperture webhook traffic", [(traffic, 12, 7), (no_cost, 12, 7)]),
        row("Aperture usage by model", _usage_by("model", ["gen_ai_request_model"], 43)),
        row("Aperture usage by client", _usage_by("client", ["user_agent_name"], 46)),
        row(
            "Aperture usage by caller",
            _usage_by("caller", ["user_name"], 49, 'user_name!=""'),
            present="has_usage_caller",
        ),
        row("Aperture model mix", [(models, 24, 7)], present="has_usage_models"),
        row("Aperture gateway outcomes", outcomes, present="has_usage_gateway"),
        row("Aperture quota summary", [(quotas, 24, 7)], present="has_usage_quota"),
        row("Aperture quota balances", [(balances, 24, 7)], present="has_usage_balance"),
        row("Recent Aperture completions", [(logs, 24, 8)]),
    ]
