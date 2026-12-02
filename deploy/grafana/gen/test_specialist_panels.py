#!/usr/bin/env python3
"""Contracts for specialist dashboard visualisations.

These tests exercise the emitted Grafana schema rather than implementation text.  A
wrong panel group, plugin version, location field, value field, or column order makes
the generated dashboard unusable even though the JSON still parses.
"""

import importlib.util
from pathlib import Path
import unittest

import build as dashboard


def load_builder():
    path = Path(__file__).with_name("builder.py")
    spec = importlib.util.spec_from_file_location("specialist_builder", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


builder = load_builder()


def panel_spec(doc, title):
    found = [
        element["spec"]
        for element in doc["spec"]["elements"].values()
        if element["spec"]["title"] == title
    ]
    if len(found) != 1:
        raise AssertionError("expected one panel titled %r, found %d" % (title, len(found)))
    return found[0]


def rows(doc):
    found = {}

    def walk(node):
        if isinstance(node, dict):
            if node.get("kind") == "RowsLayoutRow":
                found[node["spec"]["title"]] = node["spec"]
            for value in node.values():
                walk(value)
        elif isinstance(node, list):
            for value in node:
                walk(value)

    walk(doc["spec"]["layout"])
    return found


def conditions(row_spec):
    present, hidden = None, set()
    group = row_spec.get("conditionalRendering") or {}
    for item in group.get("spec", {}).get("items", []):
        if item["spec"]["operator"] == "notMatches":
            hidden.add(item["spec"]["variable"])
        else:
            present = item["spec"]["variable"]
    return present, hidden


class SpecialistOptionContracts(unittest.TestCase):
    def test_specialist_options_encode_the_field_contracts(self):
        self.assertEqual(
            builder.pie_opts(),
            {
                "displayLabels": ["name", "percent"],
                "legend": {"displayMode": "table", "placement": "right", "showLegend": True},
            },
        )
        self.assertEqual(
            builder.geomap_opts(),
            {
                "view": {"id": "fit", "lat": 0, "lon": 0, "zoom": 1},
                "controls": {"showZoom": True, "showAttribution": True},
                "layers": [
                    {
                        "type": "markers",
                        "name": "Devices",
                        "location": {
                            "mode": "lookup",
                            "lookup": "lookup",
                            "gazetteer": "public/gazetteer/countries.json",
                        },
                        "config": {
                            "showLegend": True,
                            "style": {
                                "size": {"field": "Devices", "fixed": 5, "min": 4, "max": 20}
                            },
                        },
                    }
                ],
            },
        )
        self.assertEqual(
            builder.state_timeline_opts(),
            {
                "mergeValues": True,
                "showValue": "auto",
                "alignValue": "left",
                "legend": {"displayMode": "list", "placement": "bottom", "showLegend": True},
                "tooltip": {"mode": "single", "sort": "none"},
                "annotations": {"lines": {"width": 0}, "regions": {"opacity": 0}},
            },
        )
        self.assertEqual(
            builder.heatmap_opts(),
            {
                "calculate": False,
                "cellValues": {"unit": "cps"},
                "yAxis": {"axisPlacement": "left", "unit": "s"},
                "legend": {"show": True},
                "tooltip": {"show": True, "yHistogram": False},
            },
        )
        self.assertEqual(
            builder.sankey_opts("Bytes/s"),
            {
                "monochrome": False,
                "nodeColor": "grey",
                "nodeWidth": 30,
                "nodePadding": 24,
                "labelSize": 12,
                "iteration": 7,
                "valueField": "Bytes/s",
            },
        )
        self.assertEqual(
            builder.treemap_opts("Metric", "Series", "Group"),
            {
                "labelBy": "Metric",
                "sizeBy": "Series",
                "colorBy": "Series",
                "groupBy": "Group",
                "tiling": "squarify",
                "separator": "",
            },
        )

    def test_ordered_organize_defaults_to_declared_columns(self):
        legacy = builder.organize(exclude=["Time"], rename={"Value": "Count"})
        self.assertEqual(legacy["spec"]["options"]["indexByName"], {"Value": 0})

        ordered = builder.organize(
            exclude=["Time"],
            rename={"src": "Source", "dst": "Destination", "Value": "Bytes/s"},
            index={"src": 0, "dst": 1, "Value": 2},
        )
        self.assertEqual(
            ordered["spec"]["options"]["indexByName"],
            {
                "src": 0,
                "dst": 1,
                "Value": 2,
            },
        )

    def test_panel_preserves_optional_plugin_identity(self):
        name = builder.panel(
            "Traffic topology",
            "netsage-sankey-panel",
            [builder.prom_t("vector(1)")],
            options=builder.sankey_opts("Bytes/s"),
            version="1.1.4",
        )
        viz = builder.ELEMENTS[name]["spec"]["vizConfig"]
        self.assertEqual(viz["group"], "netsage-sankey-panel")
        self.assertEqual(viz["version"], "1.1.4")
        self.assertEqual(viz["spec"]["options"]["valueField"], "Bytes/s")


class FleetAndRelationshipPanelContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.doc = dashboard.build_family()
        cls.rows = rows(cls.doc)

    def test_country_geomap_uses_iso_lookup_and_keeps_empty_state(self):
        spec = panel_spec(self.doc, "Devices by country")
        self.assertEqual(spec["vizConfig"]["group"], "geomap")
        layer = spec["vizConfig"]["spec"]["options"]["layers"][0]
        self.assertEqual(layer["type"], "markers")
        self.assertEqual(
            layer.get("location"),
            {"mode": "lookup", "lookup": "lookup", "gazetteer": "public/gazetteer/countries.json"},
        )
        for element in self.doc["spec"]["elements"].values():
            viz = element["spec"]["vizConfig"]
            if viz["group"] != "geomap":
                continue
            for layer in viz["spec"]["options"]["layers"]:
                self.assertNotIn("location", layer.get("config", {}))
                size = layer.get("config", {}).get("style", {}).get("size", {})
                if layer["type"] == "markers" and size.get("field"):
                    self.assertIsInstance(size.get("min"), (int, float))
                    self.assertIsInstance(size.get("max"), (int, float))
                    self.assertLess(size["min"], size["max"])
        self.assertIn(
            "tailscale_devices_by_country_ratio",
            spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"],
        )
        transform = spec["data"]["spec"]["transformations"][0]["spec"]["options"]
        self.assertEqual(
            transform["renameByName"],
            {
                "geo_country_iso_code": "lookup",
                "Value": "Devices",
            },
        )
        self.assertEqual(
            transform["indexByName"],
            {
                "geo_country_iso_code": 0,
                "Value": 1,
            },
        )
        self.assertIn(
            "No device geolocation series",
            spec["vizConfig"]["spec"]["fieldConfig"]["defaults"]["noValue"],
        )

    def test_fleet_composition_panels_are_native_pies(self):
        cases = {
            "Devices by OS": "tailscale_devices_count_ratio",
            "Compliance distribution": "tailscale_device_attribute_info_ratio",
        }
        for title, metric in cases.items():
            spec = panel_spec(self.doc, title)
            self.assertEqual(spec["vizConfig"]["group"], "piechart")
            if title == "Devices by OS":
                self.assertEqual(
                    spec["vizConfig"]["spec"]["options"],
                    {
                        "displayLabels": [],
                        "legend": {
                            "displayMode": "table",
                            "placement": "bottom",
                            "showLegend": True,
                            "values": ["value", "percent"],
                        },
                    },
                )
                self.assertEqual(
                    spec["vizConfig"]["spec"]["fieldConfig"]["defaults"]["decimals"], 1
                )
            else:
                self.assertEqual(spec["vizConfig"]["spec"]["options"], builder.pie_opts())
            self.assertIn(
                metric, spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
            )

    def test_device_online_history_is_a_pii_gated_state_timeline(self):
        spec = panel_spec(self.doc, "Device online state by node")
        self.assertEqual(spec["vizConfig"]["group"], "state-timeline")
        self.assertIn(
            "tailscale_device_online_ratio",
            spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"],
        )
        self.assertIn("Device online state by node", self.rows)
        self.assertEqual(
            conditions(self.rows["Device online state by node"]), (None, {"pii_perdevice"})
        )

    def test_kubernetes_request_paths_are_bounded_and_gated(self):
        spec = panel_spec(self.doc, "Kubernetes request paths")
        self.assertEqual(spec["vizConfig"]["group"], "netsage-sankey-panel")
        self.assertEqual(spec["vizConfig"]["version"], "1.1.4")
        self.assertIn("netsage-sankey-panel", spec["description"])
        self.assertIn(
            "https://grafana.com/grafana/plugins/netsage-sankey-panel/", spec["description"]
        )
        query = spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
        self.assertIn("topk($topn,", query)
        self.assertIn("tailscale_k8s_api_requests_total", query)
        order = spec["data"]["spec"]["transformations"][0]["spec"]["options"]["indexByName"]
        self.assertEqual(
            order,
            {
                "tailscale_k8s_user": 0,
                "tailscale_k8s_verb": 1,
                "tailscale_k8s_resource": 2,
                "Value": 3,
            },
        )
        self.assertEqual(
            conditions(self.rows["Kubernetes request paths"]), ("has_k8s_audit", {"pii_emails"})
        )

    def test_vip_service_topology_is_bounded_and_gated(self):
        spec = panel_spec(self.doc, "VIP service topology")
        self.assertEqual(spec["vizConfig"]["group"], "table")
        query = spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
        self.assertIn("topk($topn,", query)
        self.assertIn("tailscale_service_host_info_ratio", query)
        order = spec["data"]["spec"]["transformations"][0]["spec"]["options"]["indexByName"]
        self.assertEqual(order, {"tailscale_service_display_name": 0, "host_name": 1, "Value": 2})
        excluded = spec["data"]["spec"]["transformations"][0]["spec"]["options"]["excludeByName"]
        self.assertIn("tailscale_tailnet", excluded)
        self.assertIn("tailscale2otel_provider", excluded)
        self.assertEqual(conditions(self.rows["VIP service topology"]), (None, {"pii_perdevice"}))


class HealthAndCostPanelContracts(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.doc = dashboard.build_family()

    def test_health_state_panels_keep_their_source_metrics(self):
        cases = {
            "Scrape success by collector": "tailscale2otel_scrape_success_ratio",
            "Capability availability history": "tailscale2otel_capability_status_ratio",
        }
        for title, metric in cases.items():
            spec = panel_spec(self.doc, title)
            self.assertEqual(spec["vizConfig"]["group"], "state-timeline")
            expr = spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
            self.assertIn(metric, expr)
        capability = panel_spec(self.doc, "Capability availability history")
        expr = capability["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
        self.assertIn("tailscale_collector", expr)
        self.assertIn("tailscale_api_state", expr)

    def test_scrape_duration_heatmap_keeps_histogram_buckets(self):
        spec = panel_spec(self.doc, "Scrape duration distribution")
        self.assertEqual(spec["vizConfig"]["group"], "heatmap")
        expr = spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
        self.assertIn("tailscale2otel_scrape_duration_histogram_seconds_bucket", expr)
        self.assertIn("sum by (le)", expr)
        self.assertIn("rate(", expr)

    def test_scrape_heatmap_distinguishes_bucket_duration_from_frequency(self):
        spec = panel_spec(self.doc, "Scrape duration distribution")
        query = spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]
        self.assertEqual(query["format"], "heatmap")
        viz = spec["vizConfig"]["spec"]
        self.assertEqual(viz["fieldConfig"]["defaults"]["unit"], "cps")
        self.assertEqual(viz["options"]["cellValues"]["unit"], "cps")
        self.assertEqual(viz["options"]["yAxis"]["unit"], "s")
        self.assertIn("observations per second in each duration bucket", spec["description"])

    def test_active_series_family_view_is_native_and_bounded(self):
        spec = panel_spec(self.doc, "Active series by metric family")
        viz = spec["vizConfig"]
        self.assertEqual(viz["group"], "barchart")
        query = spec["data"]["spec"]["queries"][0]["spec"]["query"]["spec"]["expr"]
        self.assertIn("topk($topn,", query)
        self.assertIn(
            'max by (metric_name) (tailscale2otel_series_active{tailscale_tailnet=~"$tailnet"})',
            query,
        )
        order = spec["data"]["spec"]["transformations"][0]["spec"]["options"]["indexByName"]
        self.assertEqual(order, {"metric_name": 0, "Value": 1})
        excluded = spec["data"]["spec"]["transformations"][0]["spec"]["options"]["excludeByName"]
        self.assertIn("deployment_environment_name", excluded)
        self.assertIn("otel_scope_name", excluded)


if __name__ == "__main__":
    unittest.main()
