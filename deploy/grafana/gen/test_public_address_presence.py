"""The aggregate address comparison must remain visible with device identity redacted."""

import unittest

import build


def panel_paths(node, panel_name, path=()):
    if isinstance(node, dict):
        if node.get("kind") == "ElementReference" and node["name"] == panel_name:
            yield path
        for child in node.values():
            yield from panel_paths(child, panel_name, (*path, node))
    elif isinstance(node, list):
        for child in node:
            yield from panel_paths(child, panel_name, path)


class PublicAddressPresenceTest(unittest.TestCase):
    def test_comparison_visibility_uses_its_fleet_metric(self):
        doc = build.build(build.dashboards.TAILNET)["spec"]
        (panel_name,) = [
            name
            for name, element in doc["elements"].items()
            if element["spec"]["title"] == "Public address changes and comparable devices"
        ]
        (path,) = panel_paths(doc["layout"], panel_name)

        # Follow the actual panel placement, including its domain and leaf tab gates.
        gated = [index for index, node in enumerate(path) if "conditionalRendering" in node]
        self.assertEqual(len(gated), 1, "the address comparison must have just one visibility gate")
        (gate_index,) = gated
        gate = path[gate_index]["conditionalRendering"]["spec"]
        self.assertEqual(gate["visibility"], "show")
        self.assertEqual(len(gate["items"]), 1, "presence must be the only condition")
        (condition,) = gate["items"]
        self.assertEqual(condition["kind"], "ConditionalRenderingVariable")
        self.assertEqual(condition["spec"]["operator"], "matches")
        self.assertEqual(condition["spec"]["value"], ".+")

        variables = {
            var["spec"]["name"]: var["spec"]
            for scope in (doc, *path[:gate_index])
            for var in scope.get("variables", [])
        }
        sentinel = variables[condition["spec"]["variable"]]
        query = sentinel["query"]["spec"]["query"]
        prefix = "label_values(tailscale_devices_public_address_comparable_ratio{"
        self.assertTrue(
            query.startswith(prefix) and query.endswith("}, __name__)"),
            f"expected address comparison visibility to use the comparable fleet metric, got {query!r}",
        )
        self.assertCountEqual(
            query.removeprefix(prefix).removesuffix("}, __name__)").split(", "),
            ['tailscale_tailnet=~"$tailnet"', 'tailscale2otel_provider=~"$provider"'],
            "fleet presence must resolve without device labels",
        )
