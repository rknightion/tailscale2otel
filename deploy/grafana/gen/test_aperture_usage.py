"""Aperture activity is discoverable independently of exporter diagnostics."""

import json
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
