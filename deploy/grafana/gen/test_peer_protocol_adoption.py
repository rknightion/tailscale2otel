"""Bind the Grafana v2 peer protocol charts to the two-observer PromQL replay."""

import json
import unittest
from collections import defaultdict
from pathlib import Path

import dashboards
from test_query_budget import _collect_leaf_tabs, _refs

ROOT = Path(__file__).resolve().parents[3]


class PeerProtocolAdoptionTest(unittest.TestCase):
    def test_shipped_charts_use_the_replayed_queries_and_leave_gaps(self):
        fixture = ROOT / "deploy/alerts/tests/peer_protocol_panels_test.yaml"
        (case,) = json.loads(fixture.read_text())["tests"]
        evaluations = defaultdict(dict)
        for check in case["promql_expr_test"]:
            evaluations[check["expr"]][check["eval_time"]] = check["exp_samples"]

        doc = json.loads((ROOT / dashboards.HEALTH.out).read_text())
        (collection,) = [
            tab["spec"] for tab in _collect_leaf_tabs(doc) if tab["spec"]["title"] == "Collection"
        ]
        (row,) = [
            row
            for row in collection["layout"]["spec"]["rows"]
            if row["spec"]["title"] == "Local peer status"
        ]
        elements = doc["spec"]["elements"]
        panels = {elements[ref]["spec"]["title"]: elements[ref]["spec"] for ref in _refs(row)}
        shown = set()
        for title, unit, legend, unknown_only in (
            (
                "Peers by last observed protocol",
                "short",
                "{{job}} / {{instance}} / {{tailscale_peer_protocol_class}}",
                [0, 0, 4],
            ),
            ("Hybrid share of known protocols", "percentunit", "{{job}} / {{instance}}", []),
            ("Known protocol coverage", "percentunit", "{{job}} / {{instance}}", [0]),
        ):
            with self.subTest(panel=title):
                panel = panels[title]
                viz = panel["vizConfig"]
                self.assertEqual(viz["group"], "timeseries")
                defaults = viz["spec"]["fieldConfig"]["defaults"]
                self.assertEqual(defaults["unit"], unit)
                self.assertIs(defaults["custom"]["spanNulls"], False)

                (target,) = panel["data"]["spec"]["queries"]
                query = target["spec"]["query"]["spec"]
                self.assertTrue(query["range"])
                self.assertFalse(query["instant"])
                self.assertEqual(query["legendFormat"], legend)
                expr = query["expr"].replace("$collector", "peerstatus")
                replay = evaluations[expr]
                self.assertEqual(set(replay), {"0m", "1m", "2m", "4m"})
                # At 1m the live observer has unknown peers only. This also
                # catches the two percentage queries being swapped.
                self.assertEqual(sorted(sample["value"] for sample in replay["1m"]), unknown_only)
                shown.add(expr)

        self.assertEqual(shown, set(evaluations))
