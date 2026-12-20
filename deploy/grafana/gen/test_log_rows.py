"""Dense operational streams are single-line while detail remains available."""

import unittest

import build


class LogRowsTest(unittest.TestCase):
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
