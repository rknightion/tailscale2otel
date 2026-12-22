"""A missing sibling signal must not make an otherwise populated view disappear."""

import re
import unittest

import build
import dashboards
from test_query_budget import _collect_leaf_tabs
from test_specialist_panels import conditions, panel_spec, rows


def presence_query(doc, tab, row=None):
    """Follow the actual rendering condition to its scoped Grafana variable."""
    leaf = next(t for t in _collect_leaf_tabs(doc) if t["spec"]["title"] == tab)
    target = leaf["spec"] if row is None else rows(leaf)[row]
    name, _ = conditions(target)
    variables = doc["spec"]["variables"] + leaf["spec"].get("variables", [])
    (gate,) = [v["spec"] for v in variables if v["spec"]["name"] == name]
    return gate["query"]["spec"]["query"]


class IndependentSignals(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.health = build.build(dashboards.HEALTH)
        cls.tailnet = build.build(dashboards.TAILNET)

    def test_each_family_can_open_its_view_alone(self):
        tailnet_cases = {
            ("Kubernetes Audit", None): [
                "tailscale_k8s_api_requests_total",
                "tailscale_k8s_session_started_total",
                "tailscale_k8s_schema_drift_total",
            ],
            ("Identity & Credentials", "Key expiry detail"): [
                "tailscale_key_expiry_seconds",
                "tailscale_key_preauthorized_ratio",
            ],
            ("Identity & Keys", "Credential scope & blast radius"): [
                "tailscale_key_scope_class_ratio",
                "tailscale_key_tag_scope_ratio",
                "tailscale_key_allowed_tags_ratio",
            ],
            ("Node Metrics", None): [
                "tailscale_node_up_ratio",
                "peerrelay_expected_replica",
                "tailscale2otel_nodemetrics_discovery_success_ratio",
            ],
            ("Node Metrics", "Client health (curated)"): [
                "tailscale_node_health_messages_ratio",
                "tailscale_node_io_bytes_total",
                "tailscale_node_derp_home_region_ratio",
            ],
            ("Node Metrics", "Packet drops & peer relay (curated)"): [
                "tailscale_node_packets_dropped_total",
                "tailscale_node_peer_relay_endpoints_ratio",
            ],
        }
        health_cases = {
            ("Collection", "Scraper health"): [
                "tailscale_node_up_ratio",
                "tailscale2otel_nodemetrics_discovery_success_ratio",
                "tailscale2otel_nodemetrics_discovery_targets",
                "tailscale2otel_nodemetrics_scrape_failures_total",
            ],
            ("Ingestion", "Stream ingestion"): [
                "tailscale_stream_records_total",
                "tailscale_stream_rejected_total",
                "tailscale_stream_decode_errors_total",
            ],
            ("Ingestion", "Webhook ingestion"): [
                "tailscale_webhook_events_total",
                "tailscale_webhook_rejected_total",
            ],
        }
        for doc, cases in ((self.tailnet, tailnet_cases), (self.health, health_cases)):
            for (tab, row), samples in cases.items():
                with self.subTest(tab=tab, row=row):
                    query = presence_query(doc, tab, row)
                    match = re.search(r'__name__=~"([^"]+)"', query)
                    pattern = (
                        match[1] if match else query.removeprefix("label_values(").split("{")[0]
                    )
                    for metric in samples:
                        self.assertIsNotNone(re.fullmatch(pattern, metric), metric)
                    self.assertIsNone(re.fullmatch(pattern, "tailscale_devices_count_ratio"))
                    self.assertIn('tailscale_tailnet=~"$tailnet"', query)
                    if doc is self.tailnet or tab == "Ingestion":
                        self.assertIn('tailscale2otel_provider=~"$provider"', query)

    def test_shared_rows_keep_process_signals_visible_with_tailnet_selected(self):
        cases = {
            ("Overview", "Degradation summary"): {
                "io_m7kni_exporter_collector_errors_total": {"tailnet", "collector"},
                "tailscale2otel_checkpoint_persist_errors_total": {"tailnet", "collector"},
                "tailscale2otel_component_errors_total": set(),
                "tailscale2otel_admin_auth_rejected_total": set(),
            },
            ("Ingestion", "Receiver health"): {
                "tailscale_stream_request_duration_seconds_count": {"tailnet", "provider"},
                "tailscale_webhook_request_duration_seconds_count": {"tailnet", "provider"},
                "tailscale_aperture_request_duration_seconds_count": {"provider"},
            },
        }
        for (tab, row), metrics in cases.items():
            query = presence_query(self.health, tab, row)
            for metric, expected in metrics.items():
                with self.subTest(row=row, metric=metric):
                    # A receiver or process may have restarted since the error.
                    self.assertIn(metric, query)
                    (branch,) = [b for b in query.split(" or ") if metric in b]
                    self.assertIn("[$__range]", branch)
                    self.assertEqual(set(re.findall(r'=~"\$(\w+)"', branch)), expected)

    def test_zero_flags_are_visible_and_missing_targets_are_unknown(self):
        for doc, title in (
            (self.tailnet, "Preauthorized auth keys"),
            (self.tailnet, "Unrestricted OAuth clients"),
            (self.tailnet, "Targets up / total"),
            (self.health, "Node-metrics targets up"),
            (self.health, "Node-metrics targets total"),
        ):
            with self.subTest(title=title):
                (query,) = panel_spec(doc, title)["data"]["spec"]["queries"]
                expr = query["spec"]["query"]["spec"]["expr"]
                self.assertNotIn("vector(0)", expr)
                self.assertNotRegex(expr, r"==\s*[01]\b")
