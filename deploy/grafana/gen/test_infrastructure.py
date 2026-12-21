"""External scrape and probe data must survive exporter-specific filters."""

import unittest

import build
from test_query_budget import _refs


class InfrastructureTest(unittest.TestCase):
    def setUp(self):
        self.doc = build.build(build.dashboards.HEALTH)["spec"]
        (self.tab,) = (
            tab["spec"]
            for tab in self.doc["layout"]["spec"]["tabs"]
            if tab["spec"]["title"] == "Infrastructure"
        )
        self.queries = {}
        for ref in _refs(self.tab["layout"]):
            panel = self.doc["elements"][ref]["spec"]
            (query,) = panel["data"]["spec"]["queries"]
            self.queries[panel["title"]] = query["spec"]["query"]["spec"]

    def test_failed_scrapes_still_show_the_tab(self):
        (condition,) = self.tab["conditionalRendering"]["spec"]["items"]
        gate = condition["spec"]["variable"]
        (variable,) = (v["spec"] for v in self.doc["variables"] if v["spec"]["name"] == gate)
        self.assertEqual(
            variable["query"]["spec"]["query"],
            'query_result(count(up{job=~"tailscale2otel-(pull|sidecar|gateway-dns|gateway-https)"}))',
        )
        for title, query in self.queries.items():
            expr = query["expr"]
            for unwanted in ("$tailnet", "$provider", "$collector", "namespace=", "vector(0)"):
                self.assertNotIn(unwanted, expr, title)

    def test_sidecar_rates_keep_replicas_and_both_directions(self):
        for title, dimension in (
            ("Sidecar traffic by path", "path"),
            ("Sidecar packet drops by reason", "reason"),
        ):
            inbound, outbound = self.queries[title]["expr"].split(" or ")
            for branch, direction in ((inbound, "inbound"), (outbound, "outbound")):
                self.assertIn(f"rate(tailscaled_{direction}_", branch)
                self.assertIn(f"by (cluster, namespace, pod, instance, {dimension})", branch)
                self.assertIn(f'"direction", "{direction}"', branch)

    def test_probes_only_display_collected_results_and_hide_destinations(self):
        for title in (
            "Gateway probe collection",
            "Gateway DNS resolution",
            "Gateway HTTPS reachability",
            "Gateway probe duration",
            "Gateway HTTPS response code",
            "Gateway certificate time remaining",
        ):
            query = self.queries[title]
            self.assertIn("by (cluster, namespace, job)", query["expr"], title)
            self.assertNotIn("instance", query["legendFormat"], title)
            if title != "Gateway probe collection":
                self.assertIn(
                    "and on (cluster, namespace, job, instance) (up{", query["expr"], title
                )
                self.assertIn("== 1", query["expr"], title)
