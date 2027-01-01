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


def _gateway_panel(
    title,
    slot,
    targets,
    desc,
    unit="short",
    width=12,
    novalue="No native Aperture samples in view",
):
    """One native gateway timeseries that stays quiet until its series exist."""
    return (
        panel(
            title,
            "timeseries",
            targets,
            unit=unit,
            custom=ts_custom(),
            options=ts_opts(placement="right"),
            novalue=novalue,
            desc=desc,
            late_slot=slot,
        ),
        width,
        7,
    )


def _gateway(expressions, labels=""):
    """Several native gateway families in one query, named by series and labels."""
    return [
        _series(
            {name: f"tailscale_aperture_gateway_{metric}" for name, metric in expressions.items()},
            legend=f"{{{{aperture_series}}}} {labels} · {{{{instance}}}}",
        )
    ]


def _per_minute(metric, by, selector=""):
    """A gateway lifetime counter as calls per minute. rate() absorbs its resets."""
    return (
        f"60 * sum by ({by}) "
        f"(rate(tailscale_aperture_gateway_{metric}_lifetime_ratio{{{selector}}}[{RI}]))"
    )


def _quantiles(metric, by, legend=""):
    """p50 and p95 from the gateway's own coarse histogram buckets."""
    return [
        prom_t(
            f"histogram_quantile({q}, sum by ({by}) "
            f"(rate(tailscale_aperture_gateway_{metric}_bucket[{RI}]))) > 0",
            legend=f"p{int(q * 100)} {legend}",
            refid=refid,
        )
        for q, refid in ((0.5, "A"), (0.95, "B"))
    ]


def _gateway_rows():
    models = [
        _gateway_panel(
            "Aperture gateway latency by model (p50 / p95)",
            70,
            _quantiles(
                "response_duration_seconds",
                "le, source, gen_ai_request_model",
                "{{source}} {{gen_ai_request_model}}",
            ),
            "Model response and hook latency between gateway scrapes. The gateway's buckets "
            "are 0.1, 1, 5 and 30 seconds, so percentiles are approximate and cannot exceed 30.",
            unit="s",
        ),
        _gateway_panel(
            "Aperture gateway responses per minute by model & status",
            71,
            [
                prom_t(
                    _per_minute("responses", "gen_ai_request_model, status_class") + " > 0",
                    legend="{{gen_ai_request_model}} {{status_class}}",
                )
            ],
            "From the gateway's own counters. Only models and outcomes with traffic are shown.",
        ),
        _gateway_panel(
            "Aperture failed hook calls per minute",
            72,
            [
                prom_t(
                    _per_minute(
                        "hook_calls", "status_class", 'status_class=~"timed_out|4xx|429|5xx|other"'
                    ),
                    legend="{{status_class}}",
                )
            ],
            "Hook calls that timed out or failed. Completions from these calls can be missing "
            "from the usage totals.",
        ),
        _gateway_panel(
            "Aperture gateway tokens per minute by type",
            73,
            [
                prom_t(_per_minute("generation_tokens", "token_type"), legend="{{token_type}}"),
                prom_t(
                    _per_minute("tokens", "token_type"),
                    legend="request {{token_type}}",
                    refid="B",
                ),
            ],
            "Persisted types are disjoint and can be added. In the request series, input includes "
            "cache reads and output includes reasoning.",
        ),
    ]
    inventory = [
        (
            panel(
                "Aperture gateway uptime & pricing age",
                "stat",
                [
                    _series(
                        {
                            "uptime": "(time() - tailscale_aperture_gateway_start_time_seconds) "
                            "* on (job, instance) group_left (version) "
                            "tailscale_aperture_gateway_info_ratio",
                            "pricing age": "time() - "
                            "tailscale_aperture_gateway_pricing_published_timestamp_seconds",
                        },
                        legend="{{aperture_series}} {{version}} · {{instance}}",
                    )
                ],
                unit="s",
                options=stat_opts(color="value", graph="none"),
                novalue="No native Aperture samples in view",
                desc="Time since the gateway instance started, labelled with its build version, "
                "and since its pricing revision was published.",
                late_slot=74,
            ),
            12,
            7,
        ),
        _gateway_panel(
            "Aperture capture & stored file size",
            75,
            _gateway(
                {
                    "capture": "capture_size_bytes",
                    "files": "file_store_size_bytes",
                    "model discovery cache": "model_discovery_cache_size_bytes",
                },
                "{{component}} {{storage}}",
            ),
            "Bytes of stored captures, files and model discovery data on the gateway.",
            unit="bytes",
        ),
        _gateway_panel(
            "Aperture captured requests, drops & inventory",
            76,
            _gateway(
                {
                    "captured requests": "captured_requests_lifetime_ratio",
                    "dropped header rows": "header_rows_dropped_lifetime_ratio",
                    "orphan blobs removed": "file_store_orphan_blobs_removed_lifetime_ratio",
                    "connector authorizations": "connector_authorizations_ratio",
                    "grants": "grants_ratio",
                    "announcement users": "announcement_users_ratio",
                },
                "{{announcement}} {{surface}} {{state}}",
            ),
            "Gateway totals and announcement users by state. Dropped header rows can make "
            "same-day header filtering incomplete.",
        ),
        _gateway_panel(
            "Aperture gateway HTTP requests per minute by route",
            77,
            [
                prom_t(
                    _per_minute(
                        "http_requests",
                        "http_request_method, http_route, http_response_status_code",
                    )
                    + " > 0",
                    legend="{{http_request_method}} {{http_route}} {{http_response_status_code}}",
                )
            ],
            "Requests by route template, method and status code. Only routes with traffic are shown.",
        ),
        _gateway_panel(
            "Aperture gateway mean HTTP duration by route",
            78,
            [
                prom_t(
                    "sum by (http_route) "
                    f"(rate(tailscale_aperture_gateway_http_duration_lifetime_sum_seconds[{RI}])) "
                    "/ (sum by (http_route) "
                    f"(rate(tailscale_aperture_gateway_http_requests_lifetime_ratio[{RI}])) > 0)",
                    legend="{{http_route}}",
                )
            ],
            "Mean in each interval for routes with traffic. Streamed model responses count until "
            "they finish.",
            unit="s",
        ),
    ]
    pricing = [
        _gateway_panel(
            "Aperture pricing state",
            79,
            _gateway(
                {
                    "unpriced": "pricing_unknown_model_ratio",
                    "any unpriced": "pricing_has_unknown_ratio",
                    "revision": "pricing_revision_ratio",
                },
                "{{gen_ai_request_model}} {{cost_basis}} {{cost_basis_source}}",
            ),
            "The pricing revision in use and models the gateway cannot price.",
        ),
        _gateway_panel(
            "Aperture pricing estimate latency (p50 / p95)",
            80,
            _quantiles("pricing_resolve_duration_seconds", "le, cost_basis", "{{cost_basis}}")
            + [
                prom_t(
                    "tailscale_aperture_gateway_pricing_resolver_construction_seconds",
                    legend="resolver construction · {{instance}}",
                    refid="C",
                )
            ],
            "Time spent estimating request cost and building the resolver. Coarse buckets make "
            "percentiles approximate.",
            unit="s",
        ),
    ]
    chat = [
        _gateway_panel(
            "Aperture chat activity",
            81,
            _gateway(
                {
                    "users": "chat_users_ratio",
                    "active turns": "chat_turns_active_ratio",
                    "conversations": "chat_conversations_lifetime_ratio",
                    "messages": "chat_messages_lifetime_ratio",
                    "web tool calls": "chat_web_tool_calls_lifetime_ratio",
                },
                "{{type}} {{gen_ai_tool_name}}",
            ),
            "Gateway chat aggregates. No prompts, replies or identities are exported.",
        ),
        _gateway_panel(
            "Aperture chat events & sandboxes",
            82,
            _gateway(
                {
                    "events": "chat_events_lifetime_ratio",
                    "enabled": "chat_flags_ratio",
                    "pending recovery": "chat_recovery_pending_ratio",
                    "sandboxes": "sandbox_vms_ratio",
                    "probes": "sandbox_probes_lifetime_ratio",
                },
                "{{type}} {{reason}} {{state}} {{outcome}} {{sandbox_provider}}",
            ),
            "Chat and sandbox events, safety switches, virtual machines and health probes.",
        ),
        _gateway_panel(
            "Aperture chat bytes moved",
            83,
            _gateway({"bytes": "chat_data_lifetime_bytes"}, "{{type}}"),
            "Cumulative bytes synchronised, saved or expired by chat and sandbox operations.",
            unit="bytes",
        ),
        _gateway_panel(
            "Aperture chat turn gaps & recovery",
            84,
            _quantiles("chat_turn_gap_seconds", "le", "gap")
            + [
                prom_t(
                    "histogram_quantile(0.95, sum by (le) (rate("
                    f"tailscale_aperture_gateway_chat_turn_recovery_delay_seconds_bucket[{RI}])))",
                    legend="p95 recovery delay",
                    refid="C",
                ),
                prom_t(
                    "tailscale_aperture_gateway_chat_recovery_oldest_checkpoint_age_seconds",
                    legend="oldest checkpoint age · {{instance}}",
                    refid="D",
                ),
                prom_t(
                    "time() - "
                    "(tailscale_aperture_gateway_chat_recovery_last_scan_timestamp_seconds > 0)",
                    legend="since recovery scan · {{instance}}",
                    refid="E",
                ),
            ],
            "Idle time between turns and the state of interrupted turn recovery.",
            unit="s",
        ),
        _gateway_panel(
            "Aperture chat turn envelope size (p50 / p95)",
            85,
            _quantiles("chat_turn_envelope_size_bytes", "le"),
            "Compressed size of the request context written when a chat turn starts.",
            unit="bytes",
        ),
    ]
    return [
        row("Gateway models, latency & tokens", models, present="has_aperture_gateway"),
        row("Gateway inventory & routes", inventory, present="has_aperture_gateway"),
        row("Gateway pricing", pricing, present="has_aperture_gateway", collapse=True),
        row("Gateway chat & sandbox", chat, present="has_aperture_gateway", collapse=True),
    ]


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
                "Aperture gateway responses & hooks per minute by status",
                "timeseries",
                [
                    _series(
                        {
                            "model responses": _per_minute("responses", "status_class") + " > 0",
                            "hook calls": _per_minute("hook_calls", "status_class") + " > 0",
                        },
                        legend="{{aperture_series}} {{status_class}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No native Aperture response samples in view",
                desc="Model responses and hook calls per minute from the gateway, grouped by "
                "status class. HTTP 429 is separate from other 4xx responses. Only outcomes "
                "that occurred are shown.",
                late_slot=24,
            ),
            12,
            7,
        ),
        (
            panel(
                "Aperture gateway failures per minute by kind",
                "timeseries",
                [
                    prom_t(
                        _per_minute("failures", "failure_kind"),
                        legend="{{failure_kind}}",
                    )
                ],
                unit="short",
                custom=ts_custom(),
                options=ts_opts(placement="right"),
                novalue="No native Aperture failure samples in view",
                desc="Gateway failures per minute by kind. Absent input families are omitted.",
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
        *_gateway_rows(),
        row("Usage by model & provider", model, present="has_aperture_models"),
        row(
            "Completion logs & inference traces", correlation, present="has_aperture", collapse=True
        ),
    ]
