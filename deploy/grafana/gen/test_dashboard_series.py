"""Bind the union replay in just rules-check to the generated range queries."""

import json
import re
import unittest
from pathlib import Path

import build
import dashboards


class DashboardSeriesTest(unittest.TestCase):
    def test_grouped_and_ungrouped_series(self):
        fixture = Path(__file__).resolve().parents[2] / "alerts/tests/dashboard_series_test.yaml"
        (case,) = json.loads(fixture.read_text())["tests"]
        p50, p95, p99, latency, target, heap, gc = case["promql_expr_test"]
        panels = {
            el["spec"]["title"]: el["spec"]["data"]["spec"]
            for el in build.build(dashboards.HEALTH)["spec"]["elements"].values()
        }

        def check(title, combined, originals, names):
            (request,) = panels[title]["queries"]
            query = request["spec"]["query"]["spec"]
            self.assertTrue(query["range"])
            self.assertFalse(query["instant"])
            expr = query["expr"].replace("$tailnet", "fixture").replace("$__rate_interval", "5m")
            self.assertEqual(expr, combined["expr"])
            for sample, original, name in zip(
                combined["exp_samples"], originals, names, strict=True
            ):
                (before,) = original["exp_samples"]
                self.assertEqual(sample["value"], before["value"])
                (label,) = re.findall(r'dashboard_series="([^"]+)"', sample["labels"])
                self.assertEqual(
                    sample["labels"]
                    .replace(f'dashboard_series="{label}",', "")
                    .replace(f'dashboard_series="{label}"', ""),
                    before["labels"],
                )
                self.assertEqual(query["legendFormat"].replace("{{dashboard_series}}", label), name)

        check(
            "API latency p50/p95/p99 by endpoint",
            latency,
            [p50, p95, p99],
            ["p50 {{endpoint}}", "p95 {{endpoint}}", "p99 {{endpoint}}"],
        )
        check("GC next-target vs live heap", gc, [target, heap], ["next GC target", "live heap"])
