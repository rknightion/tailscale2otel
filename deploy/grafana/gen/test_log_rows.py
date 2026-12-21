"""Dense operational streams are single-line while detail remains available."""

import json
import re
import unittest
from pathlib import Path

import build
from test_query_budget import _collect_leaf_tabs


class LogRowsTest(unittest.TestCase):
    def test_log_presets_cover_runtime_events_without_webhook_collisions(self):
        doc = build.build(build.dashboards.TAILNET)
        (tab,) = (t["spec"] for t in _collect_leaf_tabs(doc) if t["spec"]["title"] == "Audit Trail")
        (picker,) = (v["spec"] for v in tab["variables"] if v["spec"]["name"] == "log_event")
        presets = {o["text"]: o["value"] for o in picker["options"] if o["text"] != "All"}
        catalog = Path(__file__).resolve().parents[3] / "internal/catalog/signal_dispositions.json"
        for signal in json.loads(catalog.read_text())["signals"]:
            name = signal["name"]
            if signal["kind"] != "log_event" or name.startswith(
                ("tailscale2otel.", "tailscale.aperture.")
            ):
                continue  # Process events have their own views.
            self.assertTrue(any(re.fullmatch(p, name) for p in presets.values()), name)
        self.assertTrue(re.fullmatch(presets["webhook"], "tailscale.webhook.nodeCreated"))
        for event in ("tailscale.webhooks.snapshot", "tailscale.webhook_endpoints.event_mismatch"):
            self.assertIsNone(re.fullmatch(presets["webhook"], event))

    def test_service_rename_filter_sees_both_names_and_id(self):
        panels = build.build_family()["spec"]["elements"].values()
        stream = next(p["spec"] for p in panels if p["spec"]["title"] == "Log stream — $log_event")
        (query,) = stream["data"]["spec"]["queries"]
        expr = query["spec"]["query"]["spec"]["expr"]
        formatted, log_filter = expr.split("| line_format")[1].split("|~")
        self.assertIn("$log_filter", log_filter)
        self.assertIn("tailscale.service.renamed", formatted)
        self.assertIn("tailscale_service_id", formatted)
        self.assertIn("tailscale_service_previous_name", formatted)
        self.assertIn("tailscale_service_name", formatted)
        self.assertIn("__line__", formatted)

    def test_only_dense_streams_disable_wrapping(self):
        compact = {"Flow log stream", "Recent configuration changes", "Log stream — $log_event"}
        found = set()
        for element in build.build_family()["spec"]["elements"].values():
            panel = element["spec"]
            if panel["vizConfig"]["group"] != "logs":
                continue
            options = panel["vizConfig"]["spec"]["options"]
            if panel["title"] == "Posture assertion changes":
                self.assertEqual(options, {})
                continue
            self.assertEqual(
                options["wrapLogMessage"],
                panel["title"] not in compact | {"Policy snapshots (chunked)"},
                panel["title"],
            )
            self.assertTrue(options["enableLogDetails"])
            if panel["title"] in compact:
                found.add(panel["title"])
        self.assertEqual(found, compact)
