"""Deployment isolation contracts over rendered Node Metrics and DERP queries."""

import json
import re
import unittest
from pathlib import Path

import build
from test_query_budget import _collect_leaf_tabs, _refs


def network_queries(doc):
    refs = [
        ref
        for tab in _collect_leaf_tabs(doc)
        if tab["spec"]["title"] in {"Node Metrics", "DERP regions"}
        for ref in _refs(tab["spec"]["layout"])
    ]
    for ref in sorted(refs):
        panel = doc["spec"]["elements"][ref]["spec"]
        for query in panel["data"]["spec"]["queries"]:
            yield panel["title"], query["spec"]["query"]["spec"]["expr"]


# Ignore quoted label names in label_replace. Include inventory and the collector clock.
PEERRELAY_INPUTS = {"peerrelay_expected_replica", "tailscale2otel_scrape_last_timestamp_seconds"}
SELECTOR = re.compile(
    r'(?<!")\b((?:tailscaled_|tailscale_node_|tailscale_derp_region_|tailscale2otel_nodemetrics_)'
    r"[a-z_]+|" + "|".join(sorted(PEERRELAY_INPUTS)) + r")\b(\{[^}]*\})?"
)


DYNAMIC_HISTOGRAM = re.compile(r'\{__name__="\$node_histogram"[^}]*\}')


class NodeMetricsScopeTest(unittest.TestCase):
    def test_every_vector_selector_scopes_both_deployment_controls(self):
        queries = list(network_queries(build.build_family()))
        self.assertGreater(len(queries), 30)
        for title, expr in queries:
            selectors = [(m.group(0), m.group(2) or "") for m in SELECTOR.finditer(expr)]
            selectors.extend((m.group(0), m.group(0)) for m in DYNAMIC_HISTOGRAM.finditer(expr))
            self.assertTrue(selectors, title)
            for selector, labels in selectors:
                with self.subTest(panel=title, selector=selector):
                    self.assertIn('tailscale_tailnet=~"$tailnet"', labels)
                    self.assertIn('tailscale2otel_provider=~"$provider"', labels)

    def test_forwarded_histogram_selector_only_accepts_named_bucket_series(self):
        doc = build.build_family()
        (expr,) = [
            q for title, q in network_queries(doc) if title == "Forwarded node histogram p95"
        ]
        (matcher,) = DYNAMIC_HISTOGRAM.findall(expr)
        self.assertIn('le!=""', matcher)
        self.assertIn('tailscale_node!=""', matcher)
        tab = next(t for t in _collect_leaf_tabs(doc) if t["spec"]["title"] == "Node Metrics")
        (var,) = [
            v["spec"] for v in tab["spec"]["variables"] if v["spec"]["name"] == "node_histogram"
        ]
        self.assertFalse(var["multi"])
        self.assertFalse(var["includeAll"])
        self.assertFalse(var["allowCustomValue"])
        options_query = var["query"]["spec"]["query"]
        self.assertIn('__name__=~".+_bucket"', options_query)
        self.assertIn('tailscale_tailnet=~"$tailnet"', options_query)
        self.assertIn('tailscale2otel_provider=~"$provider"', options_query)

    def test_collector_label_contract_covers_exactly_the_queried_families(self):
        path = (
            Path(__file__).resolve().parents[3]
            / "internal/collector/nodemetrics/testdata/dashboard_metrics.json"
        )
        queried = {
            m.group(1)
            for _, expr in network_queries(build.build_family())
            for m in SELECTOR.finditer(expr)
        }
        self.assertEqual(queried, set(json.loads(path.read_text())) | PEERRELAY_INPUTS)


if __name__ == "__main__":
    unittest.main()
