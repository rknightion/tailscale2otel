"""Bind the v2 inventory panels to the replay executed by just rules-check."""

import json
import unittest
from pathlib import Path

import build
import dashboards


class FederatedInventoryTest(unittest.TestCase):
    def test_inventory_replay(self):
        fixture = Path(__file__).resolve().parents[2] / "alerts/tests/federated_inventory_test.yaml"
        (case,) = json.loads(fixture.read_text())["tests"]
        dashboard = build.build(dashboards.TAILNET)
        panels = {e["spec"]["title"]: e["spec"] for e in dashboard["spec"]["elements"].values()}
        titles = (
            "Observed federated identities",
            "Observed federated identities by scope class",
            "Observed federated identity age (p50)",
        )
        for title, replay in zip(titles, case["promql_expr_test"], strict=True):
            panel = panels[title]
            (target,) = panel["data"]["spec"]["queries"]
            query = target["spec"]["query"]["spec"]
            expr = query["expr"].replace("$tailnet", "fixture").replace("$provider", "tailscale")
            self.assertEqual(expr, replay["expr"])
            self.assertTrue(query["instant"])
            self.assertFalse(query["range"])
            self.assertIn("{{instance}}", query["legendFormat"])
        defaults = panels[titles[0]]["vizConfig"]["spec"]["fieldConfig"]["defaults"]
        self.assertEqual(defaults["noValue"], "Unavailable")
