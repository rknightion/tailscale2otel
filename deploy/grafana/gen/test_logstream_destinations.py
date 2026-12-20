"""Keep unknown destinations visible in the generated delivery table."""

import json
import unittest
from pathlib import Path

import build
import dashboards


class LogStreamDestinationsTest(unittest.TestCase):
    def test_delivery_table_uses_the_query_replayed_by_promtool(self):
        # Promtool reads this JSON as YAML during just rules-check.
        fixture_path = (
            Path(__file__).resolve().parents[2]
            / "alerts/tests/logstream_destination_panel_test.yaml"
        )
        (case,) = json.loads(fixture_path.read_text())["tests"]
        dashboard = build.build(dashboards.HEALTH, only="Delivery")
        panels = [
            element["spec"]
            for element in dashboard["spec"]["elements"].values()
            if element["spec"]["title"] == case["name"]
        ]
        self.assertEqual(len(panels), 1)
        (panel,) = panels
        self.assertEqual(panel["vizConfig"]["group"], "table")
        data = panel["data"]["spec"]
        (query,) = data["queries"]
        (replay,) = case["promql_expr_test"]
        query_spec = query["spec"]["query"]["spec"]
        self.assertEqual(query_spec["expr"].replace("$tailnet", "fixture"), replay["expr"])
        self.assertTrue(query_spec["instant"])
        self.assertEqual(query_spec["format"], "table")

        columns = next(t for t in data["transformations"] if t["group"] == "organize")
        options = columns["spec"]["options"]
        for label, title in {
            "tailscale_logstream_log_type": "Log type",
            "tailscale_logstream_destination_type": "Destination",
        }.items():
            self.assertEqual(options["renameByName"][label], title)
            self.assertFalse(options["excludeByName"].get(label, False))
