"""Bind the v2 panels to the Prometheus replay run by just rules-check."""

import json
import unittest
from pathlib import Path

import build
import dashboards


class PostureHistoryTest(unittest.TestCase):
    def test_history_uses_replayed_queries(self):
        fixture = Path(__file__).resolve().parents[2] / "alerts/tests/posture_history_test.yaml"
        (case,) = json.loads(fixture.read_text())["tests"]
        trend, failures, recoveries, duration, missing, age = case["promql_expr_test"]
        self.assertEqual(missing["expr"], trend["expr"])
        self.assertEqual(missing["exp_samples"], [])
        dashboard = build.build(dashboards.TAILNET)
        panels = {
            e["spec"]["title"]: e["spec"]["data"]["spec"]
            for e in dashboard["spec"]["elements"].values()
        }

        def check(title, replay, instant):
            (target,) = panels[title]["queries"]
            query = target["spec"]["query"]["spec"]
            expr = query["expr"].replace("$tailnet", "fixture").replace("$provider", "tailscale")
            expr = (
                expr.replace("$host_name", ".*")
                .replace("$os_type", "linux")
                .replace("$__rate_interval", "30m")
            )
            self.assertEqual(expr, replay["expr"])
            self.assertEqual(query["instant"], instant)
            self.assertEqual(query["format"], "table" if instant else "time_series")
            return query["legendFormat"]

        for window in ("7d", "30d"):
            title = f"Posture coverage and compliance ({window})"
            self.assertEqual(panels[title]["queryOptions"]["timeFrom"], window)
            self.assertIn("{{measure}}", check(title, trend, False))
        check("New failures by posture (7d)", failures, True)
        check("Recoveries by posture (7d)", recoveries, True)
        check("Time failing by device and posture (7d)", duration, True)
        self.assertEqual(check("Device age (p50 / p90)", age, False), "{{percentile}}")
