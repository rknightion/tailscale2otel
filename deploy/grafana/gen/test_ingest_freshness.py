import importlib.util
import json
import unittest
from pathlib import Path

from test_query_budget import _collect_leaf_tabs, _refs

ROOT = Path(__file__).resolve().parents[3]


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


dashboard = load_module("tailscale2otel_dashboard", Path(__file__).with_name("build.py"))
rules = load_module("tailscale2otel_rules", ROOT / "deploy" / "alerts" / "gen" / "build_rules.py")


class IngestFreshnessArtifactsTest(unittest.TestCase):
    def test_health_dashboard_carries_freshness_panels(self):
        # #526 moved accepted-data freshness off the product "Events & Logs" tab to
        # the health dashboard's Ingestion stage. It always described whether the
        # EXPORTER was keeping up, not what happened on the tailnet, so it belongs
        # beside the rest of the ingest pipeline. The panels were also merged, so
        # this asserts on the METRIC names rather than the panel titles — those are
        # what the alert rules and the staleness guidance below actually depend on,
        # and they survive a consolidation that a title does not.
        doc = dashboard.build(dashboard.dashboards.HEALTH, True, only="Ingestion")
        rendered = json.dumps(doc)
        for expected in (
            # Both readings now share one two-axis panel, "Accepted event freshness &
            # age p95, timestamp skew/s" — which is why these assert on SUBSTRINGS and
            # on the metric names rather than on whole titles.
            "Accepted event freshness",
            "timestamp skew/s",
            "tailscale2otel_ingest_last_event_timestamp_seconds",
            "tailscale2otel_ingest_event_age_seconds_bucket",
            "tailscale2otel_ingest_capture_delay_seconds_bucket",
            "tailscale2otel_ingest_timestamp_skew_total",
        ):
            self.assertIn(expected, rendered)

    def test_rules_ship_paused_staleness_guidance_and_recording_rule(self):
        all_rules = rules.rules_by_uid()
        stale = all_rules["ts2o-ingest-data-stale"]
        self.assertTrue(stale["paused"])
        self.assertIn(
            "tailscale2otel_ingest_last_event_timestamp_seconds",
            rules.rule_expr(stale),
        )
        recording = all_rules["ts2o-rec-ingest-freshness"]
        self.assertTrue(recording["paused"])
        self.assertEqual(
            recording["metric"],
            "tailscale2otel:ingest_event_freshness_seconds",
        )

    def test_ingest_integrity_metrics_are_operationally_visible(self):
        network = json.dumps(
            dashboard.build(dashboard.dashboards.TAILNET, True, only="Network & Flows")
        )
        for expected in (
            "Reporter trust & consistency",
            "Observed field omissions",
            "tailscale_network_reporter_observations_total",
            "tailscale_network_field_observations_total",
        ):
            self.assertIn(expected, network)

        # Audit schema drift moved to tailscale2otel-health's Ingestion tab in #526
        # (decision 9): it measures whether the EXPORTER decoded the audit feed's
        # fields, not what happened on the tailnet, and it sat on a tab an operator
        # opened to read the latter.
        ingestion = json.dumps(dashboard.build(dashboard.dashboards.HEALTH, True, only="Ingestion"))
        self.assertIn("Audit schema drift", ingestion)
        self.assertIn("tailscale_config_audit_schema_drift_total", ingestion)

    def test_integrity_alerts_are_paused_and_bounded(self):
        all_rules = rules.rules_by_uid()
        for uid, metric in (
            ("ts2o-flow-reporter-mismatch", "tailscale_network_reporter_observations_total"),
            ("ts2o-audit-schema-drift", "tailscale_config_audit_schema_drift_total"),
        ):
            rule = all_rules[uid]
            self.assertTrue(rule["paused"])
            self.assertIn(metric, rules.rule_expr(rule))


class ApertureIngestionTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        doc = dashboard.build(dashboard.dashboards.HEALTH)
        cls.tab = next(
            t["spec"] for t in _collect_leaf_tabs(doc) if t["spec"]["title"] == "Ingestion"
        )
        cls.rows = cls.tab["layout"]["spec"]["rows"]
        cls.panels = doc["spec"]["elements"]

    def queries(self, row):
        return [
            q["spec"]["query"]["spec"]
            for name in _refs(row)
            for q in self.panels[name]["spec"]["data"]["spec"]["queries"]
        ]

    def test_aperture_receiver_visible_before_first_delivery(self):
        matching = [r for r in self.rows if "POST /aperture-events" in r["spec"]["title"]]
        self.assertEqual(len(matching), 1)
        row = matching[0]
        self.assertFalse(row["spec"]["collapse"])
        group = row["spec"]["conditionalRendering"]["spec"]
        self.assertEqual(group["visibility"], "show")
        self.assertEqual(len(group["items"]), 1)
        gate = group["items"][0]["spec"]
        self.assertEqual((gate["operator"], gate["value"]), ("matches", ".+"))
        sentinel = next(
            v["spec"] for v in self.tab["variables"] if v["spec"]["name"] == gate["variable"]
        )
        # Zero in flight is still present. No HEC, HMAC or successful POST is required.
        self.assertEqual(
            sentinel["query"]["spec"]["query"],
            "label_values(tailscale_aperture_inflight{"
            'tailscale2otel_provider=~"$provider"}, __name__)',
        )
        queries = self.queries(row)
        expressions = " ".join(q["expr"] for q in queries)
        for metric in (
            "requests_total",
            "duplicates_total",
            "rejected_total",
            "inflight",
            "request_duration_seconds_bucket",
            "last_received_timestamp_seconds",
        ):
            self.assertIn(
                f'tailscale_aperture_{metric}{{tailscale2otel_provider=~"$provider"', expressions
            )
        self.assertNotIn("tailscale_tailnet", expressions)
        self.assertIn("sum by (reason)", expressions)
        self.assertIn("rejected {{reason}}", [q["legendFormat"] for q in queries])
        self.assertNotIn("vector(0)", expressions)
        age = next(q for q in queries if "last_received_timestamp_seconds" in q["expr"])
        self.assertTrue(age["instant"])
        self.assertIn("time() - max(", age["expr"])
        age_stat = next(
            self.panels[name]["spec"]["vizConfig"]["spec"]
            for name in _refs(row)
            if self.panels[name]["spec"]["vizConfig"]["group"] == "stat"
        )
        self.assertEqual(age_stat["fieldConfig"]["defaults"]["noValue"], "No unique receipt seen")

    def test_cross_source_volume_includes_aperture_losses(self):
        row = next(r for r in self.rows if r["spec"]["title"] == "Ingestion volume")
        queries = {q["legendFormat"]: q["expr"] for q in self.queries(row)}
        accepted = queries["accepted {{source}}/{{signal}}"]
        self.assertIn("sum by (source, signal) (rate(tailscale2otel_ingest_records_total", accepted)
        self.assertIn(
            "sum by (source) (rate(tailscale2otel_ingest_size_bytes_total",
            queries["bytes {{source}}"],
        )
        rejected = queries["rejected {{source}}"]
        self.assertIn("rate(tailscale_aperture_rejected_total", rejected)
        self.assertIn('"source", "aperture"', rejected)
        self.assertNotIn("duplicates_total", rejected)


class CapacityPanelSeparationTest(unittest.TestCase):
    """Budget-driven merges must not hide distinct operator decisions."""

    @staticmethod
    def assert_separate(titles):
        expected = {
            "Ingress WAL byte capacity fill",
            "Ingress WAL entry capacity fill",
            "Dedup set fill",
            "Youngest dedup eviction age & overlap horizon",
        }
        missing = expected - titles
        if missing:
            raise AssertionError(f"missing separate capacity diagnostics: {sorted(missing)}")
        retired = {"Ingress WAL capacity fill", "Dedup set fill & eviction age"}
        overlap = titles & retired
        if overlap:
            raise AssertionError(f"retired merged capacity diagnostics remain: {sorted(overlap)}")

    def test_wal_and_dedup_capacity_questions_have_distinct_panels(self):
        doc = dashboard.build(dashboard.dashboards.HEALTH)
        self.assert_separate({p["spec"]["title"] for p in doc["spec"]["elements"].values()})

    def test_negative_merged_capacity_panels_are_rejected(self):
        with self.assertRaisesRegex(AssertionError, "missing separate capacity diagnostics"):
            self.assert_separate({"Ingress WAL capacity fill", "Dedup set fill & eviction age"})


if __name__ == "__main__":
    unittest.main()
