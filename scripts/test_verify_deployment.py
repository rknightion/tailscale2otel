"""Regression tests for Grafana deployment reachability and rule comparison."""

import io
import json
import subprocess
import sys
import tempfile
import unittest
from contextlib import redirect_stderr, redirect_stdout
from pathlib import Path
from unittest import mock

import verify_deployment as verifier


class ReachabilityTest(unittest.TestCase):
    def test_broken_sibling_context_does_not_block_healthy_target(self):
        """Only the current context is checked; sibling failures are irrelevant."""
        calls = []

        def fake_run(cmd, cwd=None):
            calls.append(cmd)
            if cmd == ["gcx", "config", "current-context"]:
                return subprocess.CompletedProcess(cmd, 0, stdout="m7kni\n", stderr="")
            if cmd == ["gcx", "config", "check"]:
                # This is the sibling failure that made the old unscoped check
                # reject a healthy target.
                return subprocess.CompletedProcess(
                    cmd, 1, stdout="sibling: keychain locked\n", stderr=""
                )
            if cmd == ["gcx", "config", "check", "--context", "m7kni"]:
                return subprocess.CompletedProcess(
                    cmd, 0, stdout="Connectivity: online\n", stderr=""
                )
            self.fail(f"unexpected gcx command: {cmd!r}")

        with (
            mock.patch.object(verifier.shutil, "which", return_value="/usr/bin/gcx"),
            mock.patch.object(verifier, "run", side_effect=fake_run),
        ):
            self.assertEqual(verifier.check_gcx(), "m7kni")

        self.assertIn(["gcx", "config", "check", "--context", "m7kni"], calls)
        self.assertNotIn(["gcx", "config", "check"], calls)

    def test_explicit_context_scopes_discovery_and_check(self):
        calls = []

        def fake_run(cmd, cwd=None):
            calls.append(cmd)
            if cmd == ["gcx", "--context", "m7kni", "config", "current-context"]:
                return subprocess.CompletedProcess(cmd, 0, stdout="m7kni\n", stderr="")
            if cmd == ["gcx", "--context", "m7kni", "config", "check"]:
                return subprocess.CompletedProcess(
                    cmd, 0, stdout="Connectivity: online\n", stderr=""
                )
            self.fail(f"unexpected gcx command: {cmd!r}")

        with (
            mock.patch.object(verifier.shutil, "which", return_value="/usr/bin/gcx"),
            mock.patch.object(verifier, "run", side_effect=fake_run),
        ):
            self.assertEqual(verifier.check_gcx("m7kni"), "m7kni")

        self.assertEqual(
            calls,
            [
                ["gcx", "--context", "m7kni", "config", "current-context"],
                ["gcx", "--context", "m7kni", "config", "check"],
            ],
        )

    def test_resource_pulls_use_selected_context(self):
        context = "test-stack"
        calls = []

        def fake_run(cmd, cwd=None):
            calls.append((cmd, cwd))
            return subprocess.CompletedProcess(cmd, 0, stdout="", stderr="")

        with (
            tempfile.TemporaryDirectory() as workdir,
            mock.patch.object(verifier, "run", side_effect=fake_run),
        ):
            self.assertEqual(verifier.pull_deployed(workdir, context), {})

        pull = ["gcx", "--context", context, "resources", "pull"]
        self.assertEqual(
            calls,
            [
                ([*pull, "alertrules.v0alpha1.rules.alerting.grafana.app"], workdir),
                ([*pull, "recordingrules.v0alpha1.rules.alerting.grafana.app"], workdir),
            ],
        )


class DeploymentVerificationTest(unittest.TestCase):
    def test_compares_rules_in_the_shipped_api_version(self):
        group = "rules.alerting.grafana.app"
        api = f"{group}/v0alpha1"
        context = "test-stack"

        def rule(kind, name, title):
            return {
                "apiVersion": api,
                "kind": kind,
                "metadata": {"name": name},
                "spec": {"title": title},
            }

        def write_manifest(directory, doc):
            directory.mkdir(parents=True, exist_ok=True)
            name = doc["metadata"]["name"]
            (directory / f"{name}.json").write_text(json.dumps(doc), encoding="utf-8")

        alert = rule("AlertRule", "ts2o-alert", "Test alert")
        pulled_alert = {
            **alert,
            "metadata": {**alert["metadata"], "uid": "fixture-rule-uid"},
            "spec": {
                **alert["spec"],
                "folderUID": "fixture-folder-uid",
                "annotations": {"summary": "Fixture annotation"},
                "data": [
                    {
                        "datasourceUID": "fixture-datasource-uid",
                        "model": {"expr": "fixture_metric_total > 1"},
                    }
                ],
            },
        }
        recording = rule("RecordingRule", "ts2o-record", "Test recording")
        missing = rule("AlertRule", "ts2o-missing", "Missing alert")
        orphaned = rule("RecordingRule", "ts2o-orphaned", "Retired recording")
        unrelated = rule("AlertRule", "other-alert", "Other pack's alert")
        stub = {
            "apiVersion": "alerting.ext.grafana.app/v1alpha1",
            "kind": "AlertRule",
            "metadata": missing["metadata"],
            "spec": {},
        }
        deployed = {
            "alertrules": [pulled_alert, unrelated],
            "recordingrules": [{**recording, "spec": {"title": "Changed title"}}, orphaned],
        }

        def fake_gcx(cmd, *, cwd, **_kwargs):
            self.assertEqual(cmd[:3], ["gcx", "--context", context])
            args = cmd[3:]
            if args == ["config", "current-context"]:
                return subprocess.CompletedProcess(cmd, 0, stdout=f"{context}\n")
            if args == ["config", "check"]:
                return subprocess.CompletedProcess(cmd, 0, stdout="Connectivity: online\n")

            self.assertEqual(args[:2], ["resources", "pull"])
            (selector,) = args[2:]
            kind = selector.split(".", 1)[0]
            if selector == kind:
                returned_api = f"{group}/v1beta1"
            else:
                self.assertEqual(selector, f"{kind}.v0alpha1.{group}")
                returned_api = api
            manifests = [{**doc, "apiVersion": returned_api} for doc in deployed[kind]]
            if kind == "alertrules":
                manifests.append(stub)
            for doc in manifests:
                doc_group, version = doc["apiVersion"].split("/")
                directory = Path(cwd) / "resources" / f"{doc['kind']}.{version}.{doc_group}"
                write_manifest(directory, doc)
            if kind == "recordingrules":
                if outcome == "failed":
                    return subprocess.CompletedProcess(cmd, 1, stderr="Synthetic pull error")
                if outcome == "interrupted":
                    raise KeyboardInterrupt
            return subprocess.CompletedProcess(cmd, 0, stdout="")

        with tempfile.TemporaryDirectory() as fixture:
            root = Path(fixture)
            shipped = root / "shipped"
            for doc in (alert, recording, missing):
                write_manifest(shipped, doc)

            cases = (
                ("completed", False),
                ("completed", True),
                ("failed", True),
                ("interrupted", True),
            )
            for outcome, keep in cases:
                with self.subTest(outcome=outcome, keep=keep):
                    case = root / f"{outcome}-{keep}"
                    raw = case / "tmp"
                    raw.mkdir(parents=True)
                    retained = case / "retained"
                    argv = ["verify_deployment.py", "--context", context, "--json"]
                    if keep:
                        argv.extend(["--keep", str(retained)])

                    with (
                        mock.patch.object(verifier, "SHIPPED", str(shipped)),
                        mock.patch.object(tempfile, "tempdir", str(raw)),
                        mock.patch.object(verifier.shutil, "which", return_value="/usr/bin/gcx"),
                        mock.patch.object(verifier.subprocess, "run", side_effect=fake_gcx),
                        mock.patch.object(sys, "argv", argv),
                        redirect_stderr(io.StringIO()) as stderr,
                        redirect_stdout(io.StringIO()) as stdout,
                    ):
                        if outcome == "interrupted":
                            with self.assertRaises(KeyboardInterrupt):
                                verifier.main()
                        elif outcome == "failed":
                            with self.assertRaises(SystemExit) as error:
                                verifier.main()
                            self.assertEqual(error.exception.code, 2)
                            self.assertIn("Synthetic pull error", stderr.getvalue())
                        else:
                            self.assertEqual(verifier.main(), 1)

                    if outcome == "completed":
                        self.assertEqual(
                            json.loads(stdout.getvalue()),
                            {
                                "context": context,
                                "shipped": 3,
                                "deployed": 3,
                                "missing": ["ts2o-missing"],
                                "orphaned": ["ts2o-orphaned"],
                                "drifted": {"ts2o-record": ["title"]},
                                "paused_shipped": 0,
                                "paused_deployed": 0,
                            },
                        )
                    else:
                        self.assertEqual(stdout.getvalue(), "")

                    if outcome == "completed" and keep:
                        self.assertEqual(
                            sorted(path.name for path in retained.iterdir()),
                            ["verify-summary.json"],
                        )
                        self.assertEqual(
                            (retained / "verify-summary.json").read_text(encoding="utf-8"),
                            stdout.getvalue(),
                        )
                    else:
                        self.assertFalse(retained.exists())
                    self.assertFalse(any(raw.iterdir()), "raw Grafana pull directory was retained")


if __name__ == "__main__":
    unittest.main()
