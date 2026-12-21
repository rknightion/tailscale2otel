"""Bind the assembled v2 PeerRelay row to the expressions replayed by promtool."""

import json
import unittest
from pathlib import Path

import build
import dashboards
from test_query_budget import _collect_leaf_tabs, _refs


class PeerRelayDashboardTest(unittest.TestCase):
    def test_node_metrics_row_queries_and_display_match_the_replay(self):
        path = Path(__file__).resolve().parents[2] / "alerts/tests/peerrelay_dashboard_test.yaml"
        (case,) = json.loads(path.read_text())["tests"]
        dashboard = build.build(dashboards.TAILNET)
        self.assertEqual(dashboard["apiVersion"], "dashboard.grafana.app/v2")
        (tab,) = [
            tab for tab in _collect_leaf_tabs(dashboard) if tab["spec"]["title"] == "Node Metrics"
        ]
        (row,) = [
            row
            for row in tab["spec"]["layout"]["spec"]["rows"]
            if row["spec"]["title"] == case["name"]
        ]
        self.assertEqual(row["kind"], "RowsLayoutRow")

        panels = [dashboard["spec"]["elements"][ref]["spec"] for ref in _refs(row)]
        coverage, state, traffic, share = panels
        self.assertEqual(coverage["title"], "PeerRelay replica coverage")
        coverage_values = coverage["vizConfig"]["spec"]["fieldConfig"]["defaults"]["mappings"]
        self.assertEqual(coverage_values[0]["options"]["-1"]["text"], "Unknown")
        state_values = state["vizConfig"]["spec"]["fieldConfig"]["defaults"]["mappings"]
        self.assertEqual(
            {key: mapping["text"] for key, mapping in state_values[0]["options"].items()},
            {"-1": "Missing", "0": "Down", "1": "Healthy", "2": "Duplicate"},
        )
        self.assertEqual(traffic["vizConfig"]["spec"]["fieldConfig"]["defaults"]["unit"], "Bps")
        self.assertEqual(
            share["vizConfig"]["spec"]["fieldConfig"]["defaults"]["unit"], "percentunit"
        )
        queries = [
            q["spec"]["query"]["spec"] for panel in panels for q in panel["data"]["spec"]["queries"]
        ]
        for query, receipt in zip(queries, case["promql_expr_test"], strict=True):
            with self.subTest(legend=query["legendFormat"]):
                self.assertTrue(query["instant"])
                expr = (
                    query["expr"]
                    .replace("$tailnet", "fixture")
                    .replace("$provider", ".*")
                    .replace("$__rate_interval", "3m")
                )
                self.assertEqual(expr, receipt["expr"])
