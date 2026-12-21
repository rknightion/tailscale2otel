"""Trace searches render as selectable result tables rather than single traces."""

import unittest

import build
from test_selector_scope import trace_accepts


class TracePanelsTest(unittest.TestCase):
    def test_receiver_and_replay_queries_keep_historical_and_new_spans(self):
        doc = build.build(build.dashboards.HEALTH)
        panels = {el["spec"]["title"]: el["spec"] for el in doc["spec"]["elements"].values()}
        for title in ("Span class activity", "Receiver delivery & replay traces"):
            expr = panels[title]["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["query"]
            for name in ("stream.receive", "webhook.receive", "ingress.replay"):
                self.assertTrue(trace_accepts(expr, name))
            self.assertTrue(trace_accepts(expr, "POST /aperture-events", receiver="aperture"))
            self.assertTrue(
                trace_accepts(
                    expr,
                    "POST /webhook",
                    receiver="webhook",
                    tailnet="example.com",
                    selected_tailnet="example.com",
                )
            )
            self.assertFalse(
                trace_accepts(
                    expr,
                    "POST /webhook",
                    receiver="webhook",
                    tailnet="example.com",
                    selected_tailnet="other.example",
                )
            )
            self.assertFalse(trace_accepts(expr, "POST /healthz"))
        expr = panels["Aperture inference traces"]["data"]["spec"]["queries"][0]["spec"]["query"][
            "spec"
        ]["query"]
        self.assertFalse(trace_accepts(expr, "POST /aperture-events", receiver="aperture"))
        self.assertTrue(
            trace_accepts(expr, "chat example", records_generation=True, operation="chat")
        )

    def test_trace_search_results_are_actionable(self):
        panels = {
            p["spec"]["title"]: p["spec"] for p in build.build_family()["spec"]["elements"].values()
        }
        self.assertIn("Scrape → API traces", panels)
        panel = panels["Scrape → API traces"]
        self.assertEqual(panel["vizConfig"]["group"], "table")
        self.assertEqual(panel["data"]["spec"]["transformations"], [])
        self.assertIn("Select a trace ID to open its waterfall.", panel["description"])
        for panel in panels.values():
            for query in panel["data"]["spec"]["queries"]:
                spec = query["spec"]["query"]["spec"]
                if spec.get("queryType") == "traceql":
                    self.assertNotEqual(panel["vizConfig"]["group"], "traces", panel["title"])
