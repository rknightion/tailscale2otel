"""The collector staleness panel must ship the query promtool replays."""

import json
import unittest
from pathlib import Path

import dashboards

ROOT = Path(__file__).resolve().parents[3]


class CollectorStalenessPanelTest(unittest.TestCase):
    def test_panel_ships_the_replayed_query(self):
        fixture = ROOT / "deploy/alerts/tests/collector_staleness_panel_test.yaml"
        (case,) = json.loads(fixture.read_text())["tests"]
        (check,) = case["promql_expr_test"]

        doc = json.loads((ROOT / dashboards.HEALTH.out).read_text())
        (panel,) = [
            element["spec"]
            for element in doc["spec"]["elements"].values()
            if element["spec"].get("title") == "Scrape staleness"
        ]
        (query,) = panel["data"]["spec"]["queries"]
        expr = query["spec"]["query"]["spec"]["expr"]
        for variable in ("$collector", "$tailnet"):
            expr = expr.replace(variable, ".*")
        self.assertEqual(expr, check["expr"])


if __name__ == "__main__":
    unittest.main()
