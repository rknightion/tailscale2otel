"""Aperture activity is discoverable independently of exporter diagnostics."""

import json
import re
import unittest

import build
from test_query_budget import _refs


class ApertureUsageTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.doc = build.build(build.dashboards.TAILNET)["spec"]
        tabs = cls.doc["layout"]["spec"]["tabs"]
        cls.overview, cls.usage = [tab["spec"] for tab in tabs[:2]]

    def queries(self, tab):
        panels = [self.doc["elements"][ref]["spec"] for ref in _refs(tab["layout"])]
        return {
            p["id"]: p["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
            for p in panels
            if 10030 <= p["id"] <= 10040
        }

    def test_usage_is_next_to_overview_even_before_the_first_receipt(self):
        self.assertEqual(self.usage["title"], "Aperture")
        self.assertFalse(self.usage.get("conditionalRendering", {}).get("spec", {}).get("items"))
        self.assertEqual(set(self.queries(self.usage)), set(range(10030, 10040)))
        self.assertEqual(set(self.queries(self.overview)), {10040})
        self.assertIn("tailscale_aperture_requests_total", self.queries(self.overview)[10040])

    def test_breakdowns_work_before_the_labels_exist(self):
        rows = {r["spec"]["title"]: r["spec"] for r in self.usage["layout"]["spec"]["rows"]}
        for what, label in (
            ("model", "gen_ai_request_model"),
            ("client", "user_agent_name"),
            ("caller", "user_name"),
        ):
            refs = _refs(rows[f"Aperture usage by {what}"]["layout"])
            exprs = [
                self.doc["elements"][ref]["spec"]["data"]["spec"]["queries"][0]["spec"]["query"][
                    "spec"
                ]["expr"]
                for ref in refs
            ]
            self.assertEqual(len(exprs), 3)
            for expr in exprs:
                self.assertIn(f"sum by ({label})", expr)
                self.assertIn(f'"{label}", "not recorded", "{label}", ""', expr)
                self.assertNotIn("tailscale_tailnet", expr)
        # Only the caller is opt-in, so only its row depends on the label.
        self.assertIn("has_usage_caller", json.dumps(rows["Aperture usage by caller"]))
        self.assertNotIn("conditionalRendering", rows["Aperture usage by client"])

    def test_range_counts_include_a_series_first_sample(self):
        """increase() alone reads zero for a model whose calls all precede its second sample."""
        exprs = [
            q["spec"]["query"]["spec"]["expr"]
            for ref in _refs(self.usage["layout"])
            for q in self.doc["elements"][ref]["spec"]["data"]["spec"]["queries"]
        ]
        ranged = [
            e for e in exprs if "_total{" in e and "[$__range]" in e and "count_over_time" not in e
        ]
        self.assertGreaterEqual(len(ranged), 13)
        for expr in ranged:
            new = r"max_over_time\([^\[]+\[\$__range\]\) unless max_over_time\([^\[]+\[1d\] offset \$__range\)"
            self.assertEqual(len(re.findall(new, expr)), expr.count("increase("), expr)

    def test_logs_and_quota_balances_are_scoped_to_the_process(self):
        queries = [
            q["spec"]["query"]["spec"]["expr"]
            for ref in _refs(self.usage["layout"])
            for q in self.doc["elements"][ref]["spec"]["data"]["spec"]["queries"]
        ]
        (logs,) = [q for q in queries if "no_cost_reported|" in q or "|tailscale.aperture.no" in q]
        self.assertNotIn("tailscale_tailnet", logs)
        self.assertIn('tailscale2otel_provider=~"$provider"', logs)
        for kind in ("remaining", "capacity"):
            self.assertTrue(
                any(
                    f'tailscale_aperture_quota_{kind}{{tailscale2otel_provider=~"$provider"}}' in q
                    for q in queries
                )
            )

    def test_pickers_do_not_shadow_globals_or_require_a_tailnet_label(self):
        names = [v["spec"]["name"] for v in self.doc["variables"] + self.usage["variables"]]
        for key in ("provider", "log_filter", "topn"):
            self.assertEqual(names.count(key), 1, key)
        self.assertNotIn("tailscale_tailnet", json.dumps(self.usage["variables"]))
        for expr in self.queries(self.usage).values():
            self.assertNotIn("tailscale_tailnet", expr)
            self.assertIn('tailscale2otel_provider=~"$provider"', expr)

    def test_count_records_over_the_range_and_filter_stale_poll_snapshots(self):
        queries = self.queries(self.usage)
        self.assertIn("count_over_time(", queries[10030])
        self.assertIn("tailscale.aperture.completed", queries[10030])
        for slot in (10030, 10031, 10032, 10035):
            self.assertIn("[$__range]", queries[slot])
        for slot in (10036, 10037, 10038):
            expr = queries[slot]
            collector = "aperturequota" if slot == 10038 else "aperturemetrics"
            self.assertIn(f'io_m7kni_exporter_collector_name="{collector}"', expr)
            self.assertIn("and on (job, instance, tailscale2otel_provider)", expr)
            self.assertIn("== 1", expr)
