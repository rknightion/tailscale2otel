"""Contract tests for the Grafana-managed rule generator.

What this file exists to pin down, none of which any other gate covers:

  * **The manifest format.** The generator emits `rules.alerting.grafana.app`
    manifests consumed by `gcx resources push`, NOT the `apiVersion: 1` file-
    provisioning document it used to emit. The two formats disagree on nearly
    every field name and on the CASING of the state enums, and a wrong value is
    accepted by every local check and then rejected by the API at push time.
  * **The evaluation-policy matrix (#388).** Every alert rule must declare one of
    four named policies, and the ``(noDataState, execErrState)`` pair it emits
    must be exactly that policy's pair. The old generator defaulted every rule to
    a fail-open error state, so a broken datasource read as "healthy" fleet-wide.
  * **The ``coverage_critical`` allowlist.** A rule in that class alerts on
    *absence*, which is the one policy that can page on a Grafana-side problem
    rather than a tailnet-side one. Membership is asserted as an exact set with a
    written reason per member, so it cannot drift in silently either way.
  * **Runbook and panel links (#387).** Every alert carries a ``runbook_url``
    whose anchor exists in ``docs/runbooks.md`` (and every anchored section in
    that file is referenced by at least one rule — the reverse direction, which is
    what catches a renamed rule leaving a dead section behind). Panel links are
    emitted as the paired ``__dashboardUid__``/``__panelId__`` ANNOTATIONS, which
    is the only form this API has, and always resolve in the generated dashboard.
  * **The shipped Prometheus-compatible rendering.** ``promtool test rules``
    executes this committed artifact, so its alert names must be unique and its
    expressions must be renderable for every non-Loki rule.

Run: ``uv run --locked python -m unittest discover -s deploy/alerts/gen -t deploy/alerts/gen``
"""

import importlib.util
import json
import re
import subprocess
import sys
import tempfile
import unittest
from collections import Counter
from pathlib import Path
from typing import ClassVar

ROOT = Path(__file__).resolve().parents[3]
RUNBOOKS = ROOT / "docs" / "runbooks.md"
DASHBOARDS = [
    ROOT / "deploy" / "grafana" / "tailscale2otel-tailnet.json",
    ROOT / "deploy" / "grafana" / "tailscale2otel-health.json",
]
MANIFEST_DIR = ROOT / "deploy" / "alerts" / "grafana-managed"
PROM_RULES = ROOT / "deploy" / "alerts" / "prometheus" / "tailscale2otel.rules.yaml"
ALERT_README = ROOT / "deploy" / "alerts" / "README.md"


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


rules = load_module("tailscale2otel_rules", Path(__file__).with_name("build_rules.py"))
validate = load_module("tailscale2otel_validate", Path(__file__).with_name("validate_manifests.py"))


# The four documented policies, restated here rather than imported. A test that
# reads its expectations out of the code under test proves only self-consistency;
# this copy fails if the frozen seam is edited without a deliberate test change.
#
# CASING IS THE POINT — and the direction was WRONG here until 2026-07-27.
# rules.alerting.grafana.app accepts exactly ["Error", "Ok", "Alerting",
# "KeepLast"] for BOTH noDataState and execErrState. There is NO asymmetry: "Ok"
# is correct for both and "OK" is rejected. The old belief cost 19 un-deployable
# rules that passed every offline gate, because the validator encoded the same
# wrong set it was meant to police.
EXPECTED_POLICY_PAIRS = {
    "coverage_critical": ("Alerting", "Alerting"),
    "core": ("NoData", "Error"),
    "optional": ("Ok", "Error"),
    "advisory": ("Ok", "Ok"),
}

VALID_NODATA = {"NoData", "Alerting", "Ok", "KeepLast"}
VALID_EXECERR = {"Error", "Alerting", "Ok", "KeepLast"}

# Rules allowed to alert on absence. Keep this SMALL: a coverage_critical rule
# treats "no data" as a fault, so anything whose series is legitimately absent in
# a valid deployment must not be here. The value is the reason, kept so a future
# reader can judge an addition rather than just accept it.
COVERAGE_CRITICAL = {
    "ts2o-exporter-down": (
        "tailscale2otel_up_ratio is emitted unconditionally by every running "
        "exporter, on every provider, with no collector or feature gate. Its "
        "absence therefore has exactly one meaning — nothing is running — which "
        "is the fault this rule exists to report. It is also the rule that must "
        "survive a query error, because a datasource error reading as OK here "
        "silences the only signal that the whole pipeline stopped."
    ),
}


def alert_rules():
    return [r for _, group in rules.groups() for r in group if not rules.is_recording(r)]


def recording_rules():
    return [r for _, group in rules.groups() for r in group if rules.is_recording(r)]


def runbook_anchors():
    """Explicit ``{#slug}`` anchors on level-2 headings in docs/runbooks.md.

    Only ``##`` headings carrying an explicit attr_list anchor count as a rule
    family. Prose sections (the intro, the datasource/ruler-health caveat) are
    deliberately left without one so they are not required to back a rule.
    """
    pattern = re.compile(r"^##\s+.*\{#([a-z0-9-]+)\}\s*$", re.MULTILINE)
    return pattern.findall(RUNBOOKS.read_text())


class PolicyMatrixTest(unittest.TestCase):
    def test_every_policy_pair_is_a_documented_pair(self):
        self.assertEqual(EXPECTED_POLICY_PAIRS, rules.POLICY)

    def test_the_ok_state_is_spelled_Ok_in_BOTH_fields(self):
        # CORRECTED 2026-07-27 by a real push. This test previously asserted the
        # opposite for execErrState ("OK"), matching a wrong belief held by the
        # generator, the validator and three docs at once. The API accepts only
        # ["Error", "Ok", "Alerting", "KeepLast"] for BOTH fields; 19 advisory
        # rules failed to deploy with:
        #   spec.execErrState: Invalid value: "OK"
        # while every offline check passed, because the validator's allowed set
        # was written from the same belief it was supposed to be checking.
        self.assertEqual("Ok", rules.POLICY["optional"][0])
        self.assertEqual("Ok", rules.POLICY["advisory"][0])
        self.assertEqual("Ok", rules.POLICY["advisory"][1])

    def test_no_policy_uses_the_rejected_uppercase_OK(self):
        for name, pair in rules.POLICY.items():
            with self.subTest(policy=name):
                self.assertNotIn(
                    "OK",
                    pair,
                    f'{name!r} uses "OK", which the API rejects — see the casing '
                    "correction in build_rules.py",
                )

    def test_emitted_states_are_valid_grafana_values(self):
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertIn(rule["noDataState"], VALID_NODATA)
                self.assertIn(rule["execErrState"], VALID_EXECERR)

    def test_every_alert_declares_a_known_policy(self):
        declared = rules.POLICY_BY_UID
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertIn(rule["uid"], declared)
                self.assertIn(declared[rule["uid"]], EXPECTED_POLICY_PAIRS)

    def test_emitted_pair_matches_the_declared_policy(self):
        declared = rules.POLICY_BY_UID
        for rule in alert_rules():
            policy = declared[rule["uid"]]
            with self.subTest(uid=rule["uid"], policy=policy):
                self.assertEqual(
                    EXPECTED_POLICY_PAIRS[policy],
                    (rule["noDataState"], rule["execErrState"]),
                )

    def test_no_rule_is_globally_fail_open_by_accident(self):
        # The pre-#388 state: everything fail-open. Only the advisory class may be.
        declared = rules.POLICY_BY_UID
        for rule in alert_rules():
            if (rule["noDataState"], rule["execErrState"]) == ("Ok", "Ok"):
                with self.subTest(uid=rule["uid"]):
                    self.assertEqual("advisory", declared[rule["uid"]])

    def test_unknown_policy_name_is_rejected(self):
        with self.assertRaises(ValueError):
            rules.alert(
                "ts2o-bogus",
                "Bogus",
                "up",
                "gt",
                0,
                "5m",
                "info",
                "s",
                "d",
                policy="not-a-policy",
                runbook="exporter-down",
            )

    def test_coverage_critical_membership_is_exactly_the_allowlist(self):
        declared = rules.POLICY_BY_UID
        actual = {uid for uid, p in declared.items() if p == "coverage_critical"}
        self.assertEqual(
            set(COVERAGE_CRITICAL),
            actual,
            "coverage_critical is the only class that pages on absence and on a "
            "query error. Adding or removing a member is a deliberate act: update "
            "COVERAGE_CRITICAL above WITH a written reason.",
        )

    def test_coverage_critical_allowlist_has_no_stale_entries(self):
        # The staleness half: an allowlisted uid that no longer exists at all
        # would otherwise sit here forever looking like live coverage.
        live = {rule["uid"] for rule in alert_rules()}
        for uid, reason in COVERAGE_CRITICAL.items():
            with self.subTest(uid=uid):
                self.assertIn(uid, live)
                self.assertGreater(len(reason), 80, "reason must be a real justification")


class RecordingRuleTest(unittest.TestCase):
    def test_recording_rules_carry_no_alerting_fields(self):
        # rules.alerting.grafana.app/v0alpha1 RecordingRule declares
        # additionalProperties: false, and its property set is exactly
        # {title, trigger, metric, expressions, targetDatasourceUID, labels,
        # paused}. Anything else is rejected outright — including `annotations`,
        # which is why a recording rule's prose description is generator-internal
        # (`_desc`) and never emitted.
        for rule in recording_rules():
            with self.subTest(uid=rule["uid"]):
                for field in (
                    "condition",
                    "noDataState",
                    "execErrState",
                    "notificationSettings",
                    "annotations",
                    "for",
                ):
                    self.assertNotIn(field, rule)

    def test_recording_rules_carry_the_required_spec_fields(self):
        for rule in recording_rules():
            with self.subTest(uid=rule["uid"]):
                for field in ("title", "trigger", "metric", "expressions", "targetDatasourceUID"):
                    self.assertIn(field, rule)

    def test_recording_rules_carry_no_runbook_or_panel_link(self):
        for rule in recording_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertNotIn("dashboardUid", rule)
                self.assertNotIn("panelId", rule)
                self.assertTrue(rule["_desc"], "a recorded metric still needs a written reason")

    def test_recording_rule_source_node_is_marked(self):
        # Grafana records the value of the refId marked `source`. Without it the
        # rule imports but records nothing.
        for rule in recording_rules():
            with self.subTest(uid=rule["uid"]):
                sources = [k for k, v in rule["expressions"].items() if v.get("source")]
                self.assertEqual(1, len(sources), sources)


class RunbookLinkTest(unittest.TestCase):
    def test_every_alert_has_a_runbook_url(self):
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                url = rule["annotations"].get("runbook_url", "")
                self.assertTrue(url.startswith(rules.RUNBOOK_BASE), url)
                self.assertGreater(len(url), len(rules.RUNBOOK_BASE))

    def test_every_runbook_anchor_resolves_to_a_section(self):
        anchors = set(runbook_anchors())
        self.assertTrue(anchors, "docs/runbooks.md declares no anchored sections")
        for rule in alert_rules():
            slug = rule["annotations"]["runbook_url"][len(rules.RUNBOOK_BASE) :]
            with self.subTest(uid=rule["uid"], slug=slug):
                self.assertIn(slug, anchors)

    def test_every_runbook_section_backs_at_least_one_rule(self):
        used = {r["annotations"]["runbook_url"][len(rules.RUNBOOK_BASE) :] for r in alert_rules()}
        orphans = sorted(set(runbook_anchors()) - used)
        self.assertEqual(
            [],
            orphans,
            "these runbook sections are referenced by no rule — either a rule was "
            "renamed/removed or the section is dead",
        )

    def test_runbook_anchors_are_unique(self):
        anchors = runbook_anchors()
        self.assertEqual(len(anchors), len(set(anchors)))

    def test_annotations_carry_no_tenant_specific_identifiers(self):
        # The runbook URL is the project's public docs site; nothing else in an
        # annotation may name a stack, org or tenant.
        banned = re.compile(
            r"grafana\.net|grafana\.com|orgId|/a/grafana-|\bstack[-_]?id\b", re.IGNORECASE
        )
        for rule in alert_rules():
            for key, value in rule["annotations"].items():
                with self.subTest(uid=rule["uid"], annotation=key):
                    self.assertIsNone(banned.search(value), value)
        for rule in recording_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertIsNone(banned.search(rule["_desc"]), rule["_desc"])


class PanelLinkTest(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        # (uid, panel id) pairs across the whole family. Since #526 the panel id
        # is only unique WITHIN a dashboard — the generator restarts its counter
        # per artifact — so an alert's link is only valid as a PAIR. Checking the
        # id alone against a merged set would accept an alert pointing at the
        # health dashboard's panel 7 while claiming the tailnet uid.
        cls.uids = set()
        cls.refs = set()
        for path in DASHBOARDS:
            doc = json.loads(path.read_text())
            uid = doc["metadata"]["name"]
            cls.uids.add(uid)
            for element in doc["spec"]["elements"].values():
                if element.get("kind") == "Panel":
                    cls.refs.add((uid, element["spec"]["id"]))

    def test_panel_link_annotations_are_emitted_as_a_pair(self):
        for rule in alert_rules():
            ann = rule["annotations"]
            with self.subTest(uid=rule["uid"]):
                self.assertEqual(
                    "__dashboardUid__" in ann,
                    "__panelId__" in ann,
                    "Grafana requires __dashboardUid__ and __panelId__ together",
                )

    def test_panel_links_resolve_in_the_generated_dashboards(self):
        linked = 0
        for rule in alert_rules():
            ann = rule["annotations"]
            if "__panelId__" not in ann:
                continue
            linked += 1
            with self.subTest(uid=rule["uid"]):
                self.assertIn(ann["__dashboardUid__"], self.uids)
                # Annotation values are strings; a bare int is silently dropped.
                self.assertIsInstance(ann["__panelId__"], str)
                # As a PAIR: the id alone is ambiguous across the family, so a link
                # naming one dashboard's uid and the other's panel id must fail.
                self.assertIn(
                    (ann["__dashboardUid__"], int(ann["__panelId__"])),
                    self.refs,
                    "panel {} does not exist on dashboard {}".format(
                        ann["__panelId__"], ann["__dashboardUid__"]
                    ),
                )
        self.assertGreater(linked, 0, "no rule links a panel; the resolver is not wired up")

    def test_both_dashboards_are_actually_linked_from_some_alert(self):
        # The point of resolving panel links across the family (#526): an alert on
        # an exporter-health signal must open the health dashboard. If every link
        # resolved to one uid, the resolver would be silently falling back to
        # whichever artifact it read first.
        got = {
            rule["annotations"]["__dashboardUid__"]
            for rule in alert_rules()
            if "__dashboardUid__" in rule["annotations"]
        }
        self.assertEqual(got, self.uids, f"no alert links to {sorted(self.uids - got)}")

    def test_provisioning_only_top_level_panel_fields_are_not_used(self):
        # dashboardUid/panelId as TOP-LEVEL rule fields belong to the apiVersion: 1
        # provisioning format. rules.alerting.grafana.app declares
        # additionalProperties: false, so emitting them is a hard rejection.
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertNotIn("dashboardUid", rule)
                self.assertNotIn("panelId", rule)

    def test_ambiguous_panel_title_is_rejected(self):
        # "Updates available" is used by three panels across three tabs.
        with self.assertRaises(ValueError):
            rules.panel_ref("Updates available")

    def test_unknown_panel_title_is_rejected(self):
        with self.assertRaises(ValueError):
            rules.panel_ref("No such panel exists anywhere")


class RuleShapeTest(unittest.TestCase):
    def test_uids_are_unique_and_within_grafana_limits(self):
        seen = set()
        for _, group in rules.groups():
            for rule in group:
                uid = rule["uid"]
                with self.subTest(uid=uid):
                    self.assertNotIn(uid, seen)
                    self.assertLessEqual(len(uid), 40)
                    self.assertRegex(uid, r"^[A-Za-z0-9_-]+$")
                seen.add(uid)

    def test_rule_counts_are_as_documented(self):
        self.assertEqual(126, len(alert_rules()))
        self.assertEqual(23, len(recording_rules()))

    def test_readme_policy_counts_match_the_catalogue(self):
        text = ALERT_README.read_text()
        documented = {
            name: int(count)
            for name, count in re.findall(
                r"^\| `(coverage_critical|core|optional|advisory)` \|.*\| (\d+) \|$",
                text,
                re.MULTILINE,
            )
        }
        rules.rules_by_uid()
        actual = Counter(rules.POLICY_BY_UID.values())
        self.assertEqual(dict(actual), documented)
        self.assertEqual(len(alert_rules()), sum(documented.values()))

    def test_readme_advisory_prose_counts_match_the_catalogue(self):
        text = ALERT_README.read_text()
        actual_severity = sum(rule["labels"]["severity"] == "advisory" for rule in alert_rules())
        rules.rules_by_uid()
        actual_policy = Counter(rules.POLICY_BY_UID.values())["advisory"]
        for pattern, expected in [
            (r"used as a severity by (\d+) rules", actual_severity),
            (r"\*\*severity label\*\* above \((\d+) rules\)", actual_severity),
            (r"POLICY table \((\d+) rules\)", actual_policy),
            (r"most of the (\d+) do", actual_policy),
        ]:
            with self.subTest(pattern=pattern):
                matches = re.findall(pattern, text)
                self.assertTrue(matches, "missing advisory count in README prose")
                self.assertEqual([expected] * len(matches), [int(n) for n in matches])

    def test_durations_are_go_style_strings(self):
        # `for` and relativeTimeRange are Go duration STRINGS in this API, not the
        # integer seconds the provisioning format used. "5m" alone is accepted by
        # nothing here; it has to be "5m0s".
        pattern = re.compile(r"^(?:0s|(?:\d+h)?(?:\d+m)?\d+s)$")
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertRegex(rule["for"], pattern)
                for ref, node in rule["expressions"].items():
                    if "relativeTimeRange" in node:
                        self.assertRegex(node["relativeTimeRange"]["from"], pattern, ref)
                        self.assertRegex(node["relativeTimeRange"]["to"], pattern, ref)

    def test_expressions_are_a_map_keyed_by_refid_with_one_source(self):
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertIsInstance(rule["expressions"], dict)
                self.assertEqual(["A", "B", "C"], sorted(rule["expressions"]))
                for ref, node in rule["expressions"].items():
                    self.assertEqual(ref, node["model"]["refId"])
                sources = [k for k, v in rule["expressions"].items() if v.get("source")]
                self.assertEqual(["C"], sources)

    def test_every_rule_has_a_trigger_interval(self):
        for _, group in rules.groups():
            for rule in group:
                with self.subTest(uid=rule["uid"]):
                    self.assertEqual({"interval": rules.INTERVAL}, rule["trigger"])


class IngestionCapacityAlertTest(unittest.TestCase):
    """The capacity alerts must consume the derived signals directly.

    The old dedup rule intentionally watches raw eviction rate only as a
    paused diagnostic: steady-state evictions are normal. These checks keep
    the actionable rules tied to the fill/age gauges added for TSO-0060 and
    TSO-0065 rather than allowing a future edit to regress to the old
    misleading counters.
    """

    def test_wal_alert_uses_both_fill_gauges_and_precliff_threshold(self):
        rule = rules.rules_by_uid()["ts2o-ingress-wal-near-capacity"]
        expr = rules.rule_expr(rule)
        self.assertIn("tailscale2otel_ingress_wal_pending_entries_fill_ratio", expr)
        self.assertIn("tailscale2otel_ingress_wal_pending_size_fill_ratio", expr)
        self.assertNotIn("tailscale2otel_ingress_wal_pending_entries_ratio", expr)
        self.assertNotIn("tailscale2otel_ingress_wal_pending_size_bytes", expr)
        self.assertEqual("gt", rule["_prom"]["op"])
        self.assertEqual(0.8, rule["_prom"]["thr"])
        self.assertFalse(rule["paused"])
        self.assertEqual("optional", rules.POLICY_BY_UID[rule["uid"]])

    def test_dedup_alert_uses_eviction_age_not_raw_eviction_rate(self):
        rule = rules.rules_by_uid()["ts2o-dedup-youngest-eviction"]
        expr = rules.rule_expr(rule)
        self.assertIn("tailscale2otel_dedup_youngest_eviction_age_seconds", expr)
        self.assertIn("tailscale2otel_dedup_overlap_horizon_seconds", expr)
        self.assertNotIn("tailscale2otel_dedup_evictions_total", expr)
        self.assertEqual("lt", rule["_prom"]["op"])
        self.assertEqual(1, rule["_prom"]["thr"])
        self.assertFalse(rule["paused"])
        self.assertEqual("optional", rules.POLICY_BY_UID[rule["uid"]])


class AlertNoiseTuningTest(unittest.TestCase):
    """Standing-noise exclusions found in live data (2026-12): each rule fired forever
    on something known and deliberate."""

    def test_probe_posture_is_excluded_from_impacting_posture_alert(self):
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-device-posture-impacting"])
        self.assertIn('tailscale_posture_name!="posture:ts2o-probe-linux"', expr)
        self.assertIn('tailscale_posture_impacting="true"', expr)

    def test_autoupdate_coverage_counts_only_desktop_os_devices(self):
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-posture-autoupdate-low"])
        self.assertIn('os=~"macos|windows"', expr)
        self.assertNotIn("ios|android", expr)

    def test_one_standing_config_warning_does_not_fire(self):
        rule = rules.rules_by_uid()["ts2o-config-warnings"]
        self.assertEqual("gt", rule["_prom"]["op"])
        self.assertEqual(1, rule["_prom"]["thr"])


class AlertableSignalCoverageTest(unittest.TestCase):
    """Signals that must stay referenced by at least one alert expression.

    These five were the entire alerting coverage of the hand-maintained
    Prometheus-ruler file (`deploy/alerts/tailscale2otel.rules.yaml`) that the
    move to Grafana-managed manifests deleted. Deleting that file silently took
    five behaviours with it while the signals kept claiming `alertable` in
    `internal/catalog`'s disposition data — a coverage regression no format,
    link or policy check above could see, because every remaining rule stayed
    perfectly valid.

    The Go-side disposition gate catches the same thing from the other end; this
    is the generator-side half, so a rule deleted here fails in the file that
    deleted it rather than three packages away.
    """

    # metric -> the uid that is expected to carry it.
    # ts2o-collector-scrape-error-rate reads the duration histogram count with
    # error_type!="" (.github/telemetry-names.md + #1673) so it keeps meaning
    # failed scrapes while collector_errors_total also counts non-fatal errors.
    REQUIRED: ClassVar[dict] = {
        "io_m7kni_exporter_collector_duration_seconds_count": "ts2o-collector-scrape-error-rate",
        "tailscale2otel_export_failures_total": "ts2o-otlp-export-failures",
        "tailscale_node_up_ratio": "ts2o-nodemetrics-target-down",
        "tailscale_network_flow_logs_dropped_total": "ts2o-flow-logs-dropped",
        "tailscale_webhook_events_total": "ts2o-node-ip-forwarding",
    }

    def test_each_signal_is_referenced_by_its_rule(self):
        by_uid = {r["uid"]: r for r in alert_rules()}
        for metric, uid in self.REQUIRED.items():
            with self.subTest(metric=metric, uid=uid):
                self.assertIn(uid, by_uid, f"the rule restoring {metric} is gone")
                self.assertIn(metric, rules.rule_expr(by_uid[uid]))

    def test_each_signal_reaches_a_shipped_manifest(self):
        # The end-to-end form of the check the disposition gate performs:
        # `rg -l <metric> deploy/alerts/grafana-managed/` must be non-empty.
        blobs = [p.read_text() for p in MANIFEST_DIR.glob("*.json")]
        for metric in self.REQUIRED:
            with self.subTest(metric=metric):
                self.assertTrue(
                    any(metric in b for b in blobs),
                    f"{metric} is referenced by no shipped manifest",
                )

    def test_the_webhook_rule_still_selects_both_ip_forwarding_types(self):
        # The rule's whole value is the two-type selector: these health events
        # arrive ONLY by webhook and are emitted at INFO, so nothing else
        # surfaces them. A widened selector would make it a generic webhook-rate
        # alert; a narrowed one would silently drop exit nodes or subnet routers.
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-node-ip-forwarding"])
        self.assertIn("exitNodeIPForwardingNotEnabled", expr)
        self.assertIn("subnetIPForwardingNotEnabled", expr)


class IngressPermanentLossAlertTest(unittest.TestCase):
    def test_any_increase_is_enabled_advisory_and_never_pages(self):
        rule = rules.rules_by_uid()["ts2o-ingress-wal-permanent-loss"]
        self.assertEqual(
            "sum by (tailscale_tailnet, signal) ("
            "(increase(tailscale2otel_ingress_wal_permanent_drops_total[5m]) > 0) or "
            "((tailscale2otel_ingress_wal_permanent_drops_total > 0) unless "
            "tailscale2otel_ingress_wal_permanent_drops_total offset 5m))",
            rules.rule_expr(rule),
        )
        self.assertEqual("gt", rule["_prom"]["op"])
        self.assertEqual(0, rule["_prom"]["thr"])
        self.assertEqual("0s", rule["_prom"]["dur"])
        self.assertFalse(rule["paused"])
        self.assertEqual("advisory", rule["labels"]["severity"])
        self.assertEqual("false", rule["labels"]["page"])
        self.assertEqual("advisory", rules.POLICY_BY_UID[rule["uid"]])
        self.assertIn("__panelId__", rule["annotations"])


class CoordinationAlertTest(unittest.TestCase):
    """The leadership gauge rules cover current-state failures only."""

    UIDS: ClassVar[dict] = {
        "ts2o-coordination-no-leader": "lt",
        "ts2o-coordination-split-brain": "gt",
    }
    EXPR = (
        "sum by (coordination_lease_name, coordination_namespace) "
        "(last_over_time(tailscale2otel_coordination_leader_ratio[3m]))"
    )

    def test_current_state_failures_are_enabled_advisory_rules(self):
        by_uid = rules.rules_by_uid()
        for uid, op in self.UIDS.items():
            with self.subTest(uid=uid):
                rule = by_uid[uid]
                self.assertEqual(self.EXPR, rules.rule_expr(rule))
                self.assertEqual(op, rule["_prom"]["op"])
                self.assertEqual(1, rule["_prom"]["thr"])
                self.assertEqual("5m", rule["_prom"]["dur"])
                self.assertFalse(rule["paused"])
                self.assertEqual("advisory", rules.POLICY_BY_UID[uid])
                self.assertEqual("advisory", rule["labels"]["severity"])
                self.assertEqual("observability", rule["labels"]["domain"])
                self.assertEqual("true", rule["labels"]["skipinvestigation"])
                self.assertNotIn("page", rule["labels"])
                self.assertIn("__dashboardUid__", rule["annotations"])
                self.assertIn("__panelId__", rule["annotations"])


class CoordinationNoStandbyAlertTest(unittest.TestCase):
    """No-standby counts zero-valued contender identities, not state labels.

    A promoted pod retains its old zero-valued standby series, so selecting
    `coordination_state="standby"` would mistake its own history for a live
    redundant replica. Summing every state per identity first makes any identity
    that has led non-zero; only an identity that remains wholly zero is standby.
    """

    EXPR = (
        "sum by (coordination_lease_name, coordination_namespace) "
        "(sum by (coordination_lease_name, coordination_namespace, coordination_identity) "
        "(last_over_time(tailscale2otel_coordination_leader_ratio[3m])) == bool 0)"
    )

    def test_no_standby_is_enabled_advisory_and_identity_aware(self):
        rule = rules.rules_by_uid()["ts2o-coordination-no-standby"]
        self.assertEqual(self.EXPR, rules.rule_expr(rule))
        self.assertEqual("lt", rule["_prom"]["op"])
        self.assertEqual(1, rule["_prom"]["thr"])
        self.assertEqual("10m", rule["_prom"]["dur"])
        self.assertFalse(rule["paused"])
        self.assertEqual("advisory", rules.POLICY_BY_UID[rule["uid"]])
        self.assertEqual("advisory", rule["labels"]["severity"])
        self.assertEqual("observability", rule["labels"]["domain"])
        self.assertEqual("true", rule["labels"]["skipinvestigation"])
        self.assertNotIn("page", rule["labels"])
        self.assertIn("__dashboardUid__", rule["annotations"])
        self.assertIn("__panelId__", rule["annotations"])


class MemoryLimitCurrentQueryTest(unittest.TestCase):
    def test_external_peer_addition_matches_provider_scoped_prometheus_rule(self):
        spec = json.loads((MANIFEST_DIR / "ts2o-acl-peer-added.json").read_text())["spec"]
        nodes = spec["expressions"]
        query = nodes["A"]
        self.assertTrue(query["model"]["instant"])
        self.assertFalse(query["model"]["range"])
        self.assertEqual("0s", query["relativeTimeRange"]["to"])
        self.assertEqual("last", nodes["B"]["model"]["reducer"])
        self.assertEqual(
            {"type": "gt", "params": [0]}, nodes["C"]["model"]["conditions"][0]["evaluator"]
        )
        self.assertEqual("0s", spec["for"])
        self.assertTrue(spec["paused"])
        expr = f"({query['model']['expr']}) > 0"
        self.assertIn(
            f'- alert: "ExternalTailnetAdded"\n        expr: {json.dumps(expr)}\n        for: "0s"',
            PROM_RULES.read_text(),
        )

    def test_admin_timeout_uses_current_value_and_inclusive_maximum(self):
        query = rules.rules_by_uid()["ts2o-admin-console-timeout"]["expressions"]["A"]
        self.assertEqual("0s", query["relativeTimeRange"]["to"])
        self.assertEqual(
            "(tailscale_setting_admin_console_session_timeout_seconds == bool 0) + "
            "(tailscale_setting_admin_console_session_timeout_seconds > bool 10800)",
            query["model"]["expr"],
        )

    def test_memory_limit_queries_current_state_without_changing_other_rules(self):
        by_uid = rules.rules_by_uid()
        memory = by_uid["ts2o-heap-near-memory-limit"]
        model = memory["expressions"]["A"]["model"]
        self.assertTrue(model["instant"])
        self.assertFalse(model["range"])
        self.assertEqual("0s", memory["expressions"]["A"]["relativeTimeRange"]["to"])
        self.assertEqual("last", memory["expressions"]["B"]["model"]["reducer"])
        self.assertEqual("Ok", memory["noDataState"])
        paused = {
            "ts2o-aperture-quota-low",
            "ts2o-receiver-latency-high",
            "ts2o-receiver-rejections",
            "ts2o-acl-peer-added",
            "ts2o-vip-service-no-hosts",
            "ts2o-vip-service-no-ha",
            "ts2o-admin-console-timeout",
        }
        enabled = {
            "ts2o-metric-cardinality-capped",
            "ts2o-subnet-backup-lost",
            "ts2o-webhook-uncovered",
            "ts2o-webhook-invalid",
            "ts2o-webhook-backup-lost",
        }
        self.assertEqual(
            paused | enabled | {memory["uid"]},
            {uid for uid, rule in by_uid.items() if rule["expressions"]["A"]["model"]["instant"]},
        )
        for uid, rule in by_uid.items():
            with self.subTest(uid=uid):
                if uid in paused or uid in enabled:
                    self.assertTrue(rule["expressions"]["A"]["model"]["instant"])
                    self.assertFalse(rule["expressions"]["A"]["model"]["range"])
                    self.assertEqual(uid in paused, rule["paused"])
                    self.assertEqual("Ok", rule["noDataState"])
                elif uid != memory["uid"]:
                    self.assertFalse(rule["expressions"]["A"]["model"]["instant"])
                    self.assertTrue(rule["expressions"]["A"]["model"]["range"])


class WebhookSubscriptionAlertTest(unittest.TestCase):
    def test_grafana_uses_the_current_query_and_threshold_exercised_by_promtool(self):
        prometheus = PROM_RULES.read_text()
        for suffix, name, panel, op, threshold in [
            ("uncovered", "WebhookSubscriptionMissing", "Desired-event coverage", "lt", 1),
            ("invalid", "WebhookDesiredEventsInvalid", "Unrecognized desired events", "gt", 0),
            ("backup-lost", "WebhookBackupLost", "Subscribers per event category", "gt", 0),
        ]:
            with self.subTest(name=name):
                manifest = MANIFEST_DIR / f"ts2o-webhook-{suffix}.json"
                spec = json.loads(manifest.read_text())["spec"]
                nodes = spec["expressions"]
                query = nodes["A"]["model"]
                self.assertTrue(query["instant"])
                self.assertFalse(query["range"])
                self.assertEqual("last", nodes["B"]["model"]["reducer"])
                self.assertEqual(
                    {"type": op, "params": [threshold]},
                    nodes["C"]["model"]["conditions"][0]["evaluator"],
                )
                self.assertEqual("10m0s", spec["for"])
                self.assertEqual("Ok", spec["noDataState"])
                self.assertEqual("Error", spec["execErrState"])
                annotations = spec["annotations"]
                dashboard, panel_id = rules.panel_ref(panel)
                self.assertEqual(dashboard, annotations["__dashboardUid__"])
                self.assertEqual(str(panel_id), annotations["__panelId__"])
                self.assertTrue(annotations["runbook_url"].endswith("#webhook-subscriptions"))
                comparison = "<" if op == "lt" else ">"
                expr = f"({query['expr']}) {comparison} {threshold}"
                self.assertIn(
                    f'- alert: "{name}"\n        expr: {json.dumps(expr)}\n        for: "10m"',
                    prometheus,
                )


class CoordinationFlappingAlertTest(unittest.TestCase):
    """Flapping comes from completed handovers, never gauge churn."""

    EXPR = (
        "sum by (coordination_lease_name, coordination_namespace) "
        "(increase(tailscale2otel_coordination_handovers_total[15m]))"
    )

    def test_flapping_is_enabled_advisory_and_handover_based(self):
        rule = rules.rules_by_uid()["ts2o-coordination-flapping"]
        self.assertEqual(self.EXPR, rules.rule_expr(rule))
        self.assertNotIn("changes(", rules.rule_expr(rule))
        self.assertEqual("gt", rule["_prom"]["op"])
        self.assertEqual(2, rule["_prom"]["thr"])
        self.assertEqual("5m", rule["_prom"]["dur"])
        self.assertEqual("1h0m0s", rule["expressions"]["A"]["relativeTimeRange"]["from"])
        self.assertFalse(rule["paused"])
        self.assertEqual("advisory", rules.POLICY_BY_UID[rule["uid"]])
        self.assertEqual("advisory", rule["labels"]["severity"])
        self.assertEqual("true", rule["labels"]["skipinvestigation"])
        self.assertNotIn("page", rule["labels"])
        self.assertIn("__dashboardUid__", rule["annotations"])
        self.assertIn("__panelId__", rule["annotations"])


class NewAlertRulesTest(unittest.TestCase):
    """Load-bearing properties of the 13 rules added for #399 #401 #402 #404 #405.

    Each of these guards something that would silently regress: a check that
    only looked at the rule's metric name or uid would not catch someone
    "simplifying" an expression away from the property that actually matters.
    """

    # uid -> policy, exactly as the frozen spec (ALERT_SPEC.md) declares it.
    NEW_RULE_POLICIES: ClassVar[dict] = {
        "ts2o-objectstore-undecodable": "optional",
        "ts2o-objectstore-gap-aging": "optional",
        "ts2o-objectstore-export-stale": "optional",
        "ts2o-objectstore-backlog-stuck": "optional",
        "ts2o-api-rate-limit-wait-high": "advisory",
        "ts2o-node-error-drops": "optional",
        "ts2o-peer-relay-stuck": "optional",
        "ts2o-rdns-cache-overflowing": "optional",
        "ts2o-stream-records-skipped": "optional",
        "ts2o-webhook-schema-drift": "optional",
        "ts2o-nodemetrics-name-budget": "optional",
        "ts2o-device-key-expiry-disabled-new": "optional",
        "ts2o-device-multiple-connections": "optional",
    }

    def test_every_new_uid_exists_with_a_panel_link_and_its_declared_policy(self):
        by_uid = rules.rules_by_uid()
        declared = rules.POLICY_BY_UID
        for uid, policy in self.NEW_RULE_POLICIES.items():
            with self.subTest(uid=uid):
                self.assertIn(uid, by_uid, "rule is missing from the catalogue")
                rule = by_uid[uid]
                ann = rule["annotations"]
                self.assertIn("__dashboardUid__", ann)
                self.assertIn("__panelId__", ann)
                self.assertEqual(policy, declared[uid])

    def test_objectstore_export_stale_keeps_both_the_clamp_and_sentinel_arms(self):
        # -1 is a no-discovery sentinel, not an age. A test that only checked
        # the metric name would not catch a "simplification" back to a plain
        # `> 3600`, which would silently exclude the worst case (nothing
        # discovered at all).
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-objectstore-export-stale"])
        self.assertIn("clamp_min(", expr)
        self.assertIn("== bool -1", expr)

    def test_node_error_drops_never_selects_acl(self):
        # #402: an ACL drop is the packet filter working, not a fault.
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-node-error-drops"])
        self.assertIn("error|unknown_protocol|other", expr)
        self.assertNotIn("acl", expr)

    def test_objectstore_undecodable_ships_enabled_the_other_three_paused(self):
        # Any non-zero value here means a broken feed (never acceptable), while
        # the object-store path is entirely absent unless configured — so this
        # one rule is safe to ship live and the rest ship paused.
        by_uid = rules.rules_by_uid()
        self.assertFalse(by_uid["ts2o-objectstore-undecodable"]["paused"])
        for uid in (
            "ts2o-objectstore-gap-aging",
            "ts2o-objectstore-export-stale",
            "ts2o-objectstore-backlog-stuck",
        ):
            with self.subTest(uid=uid):
                self.assertTrue(by_uid[uid]["paused"])

    def test_device_key_expiry_disabled_new_alerts_on_delta_not_level(self):
        # #401 forbids alerting on raw existence: a standing population of
        # never-expiring (tag-owned) keys is normal. Only a NEW one appearing
        # is actionable.
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-device-key-expiry-disabled-new"])
        self.assertIn("delta(tailscale_devices_key_expiry_disabled_ratio", expr)

    def test_rate_limit_wait_is_distinct_from_upstream_api_latency(self):
        # Client-side self-throttling vs upstream API/network slowness are
        # different faults with different fixes; they must not share a query.
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-api-rate-limit-wait-high"])
        self.assertIn("tailscale2otel_api_rate_limit_wait_seconds_bucket", expr)
        self.assertNotIn("api_duration_seconds", expr)

    def test_rate_limited_429_is_distinct_from_client_side_wait(self):
        # The server-side 429 rule must not have picked up the client-side
        # rate-limiter-wait signal either — they page on different faults.
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-api-rate-limited"])
        self.assertNotIn("rate_limit_wait", expr)

    def test_network_store_dropped_is_never_alerted(self):
        # The flow-view store drop only trims a local in-memory view; OTLP
        # emission is unaffected and nothing is lost, so it is deliberately
        # NOT alerted. Without this test a future pass could "fill the
        # coverage gap" and add an unactionable alert on it.
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertNotIn("tailscale_network_store_dropped_total", rules.rule_expr(rule))

    def test_webhook_duplicates_is_never_alerted(self):
        # A counted duplicate is the dedup failsafe working, not a fault.
        for rule in alert_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertNotIn("tailscale_webhook_duplicates_total", rules.rule_expr(rule))


class PausedRecordingGateTest(unittest.TestCase):
    """The load-bearing new gate for this wave (#406/#398/#410).

    ``record(...)`` defaults to ``paused=True``. An alert that queries a
    recorded metric whose recording rule is paused gets NO series at all — and
    under ``optional`` policy (``noDataState: Ok``) that alert is then
    silently dead forever while every offline check, including every OTHER
    test in this file, keeps passing. This is the same class of silent
    failure as the ``noDataState`` casing trap: nothing local can see it
    except a test that looks at both sides of the dependency.

    Derived entirely from the catalogue — never a hard-coded uid/metric list,
    because a hard-coded list is exactly the kind of thing that rots the
    moment a new alert starts consuming a new recording.
    """

    def test_every_recording_rule_consumed_by_an_alert_is_not_paused(self):
        alert_exprs = " ".join(rules.rule_expr(r) for r in alert_rules())
        for rec in recording_rules():
            if rec["metric"] in alert_exprs:
                with self.subTest(metric=rec["metric"], uid=rec["uid"]):
                    self.assertFalse(
                        rec["paused"],
                        "{} ({}) is paused but at least one alert expression queries it. "
                        "That alert would get NO series at all, and under `optional` "
                        "policy (noDataState: Ok) it would be silently dead forever while "
                        "every offline check still passes. Ship this recording rule "
                        "enabled (paused=False).".format(rec["metric"], rec["uid"]),
                    )


class NoRawRollupDoubleCountTest(unittest.TestCase):
    """#406: a recording rule must never ADD the rollup and raw flow-byte
    counters together.

    ``ts2o-rec-flow-throughput`` combines them with `or` (fall back to the raw
    counter only when the rollup series is entirely absent) — the correct
    construction, because a deployment that emits BOTH would have every flow
    byte counted twice under `+`. `or` picks one series set per label
    combination; `+` sums both unconditionally.
    """

    def test_recording_rules_combining_raw_and_rollup_flow_bytes_use_or_not_plus(self):
        rollup = "tailscale_network_io_rollup_bytes_total"
        raw = "tailscale_network_io_bytes_total"
        seen_both = False
        for rec in recording_rules():
            expr = rules.rule_expr(rec)
            if rollup in expr and raw in expr:
                seen_both = True
                with self.subTest(uid=rec["uid"]):
                    parts = expr.split(" or ")
                    self.assertEqual(
                        2,
                        len(parts),
                        "expected exactly one ` or ` splitting the rollup fallback from "
                        f"the raw fallback; got: {expr!r}",
                    )
                    self.assertIn(rollup, parts[0])
                    self.assertNotIn(raw, parts[0])
                    self.assertIn(raw, parts[1])
                    self.assertNotIn(rollup, parts[1])
        self.assertTrue(
            seen_both,
            "no recording rule references both raw and rollup "
            "flow-byte counters, so this guard is untested",
        )


class PathByteFractionConstructionTest(unittest.TestCase):
    """The DERP/direct byte-fraction pair share one construction (#406).

    ``_derp_byte_fraction`` was generalised into ``_path_byte_fraction``, and
    the DERP recording rule's shipped expression must come out byte-identical.
    Both directions must be unioned via `label_replace(...) or
    label_replace(...)`, never summed with `rate(in) + rate(out)` — a
    one-to-one join on that `+` silently drops any node present in only one
    direction (asymmetric relay traffic).
    """

    def test_derp_byte_fraction_delegates_to_path_byte_fraction(self):
        self.assertEqual(rules._derp_byte_fraction(), rules._path_byte_fraction("derp"))

    def test_derp_and_direct_recorded_expressions_use_label_replace_union(self):
        by_uid = rules.rules_by_uid()
        for uid, path in (
            ("ts2o-rec-derp-byte-fraction", "derp"),
            ("ts2o-rec-direct-byte-fraction", "direct"),
        ):
            with self.subTest(uid=uid):
                expr = rules.rule_expr(by_uid[uid])
                self.assertIn("label_replace(", expr)
                self.assertIn(") or label_replace(", expr)
                self.assertNotRegex(
                    expr,
                    r"rate\([^)]*inbound_bytes_total[^)]*\)\s*\+\s*rate\(",
                    "a one-to-one `+` join silently drops any node present in only one "
                    "direction (asymmetric relay traffic); the union construction exists "
                    "precisely to avoid that",
                )


class SLOBurnExpressionTest(unittest.TestCase):
    """#398: the four burn-rate alerts must use a PRODUCT of two `> bool`
    comparisons, never `and`.

    `a and b` (Prometheus vector matching) returns *a's value* wherever both
    sides have matching labels, so the alert's effective threshold would then
    depend on the magnitude of the short-window error rate instead of on both
    windows simply agreeing that they breached — which defeats the entire
    point of requiring two windows to suppress a single blip.
    """

    SLO_UIDS = (
        "ts2o-slo-availability-fast-burn",
        "ts2o-slo-availability-slow-burn",
        "ts2o-slo-freshness-fast-burn",
        "ts2o-slo-delivery-fast-burn",
    )
    SLI_METRICS = (
        "tailscale2otel:sli_availability:ratio",
        "tailscale2otel:sli_freshness:ratio",
        "tailscale2otel:sli_delivery:ratio",
    )

    def test_burn_expressions_are_a_bool_product_referencing_one_sli_over_two_windows(self):
        by_uid = rules.rules_by_uid()
        for uid in self.SLO_UIDS:
            expr = rules.rule_expr(by_uid[uid])
            with self.subTest(uid=uid):
                self.assertEqual(2, expr.count("> bool"), expr)
                self.assertNotIn(
                    " and ",
                    expr,
                    "`and` returns the left operand's VALUE, making the "
                    "threshold depend on the error rate's magnitude instead "
                    "of on both windows agreeing",
                )
                referenced = [m for m in self.SLI_METRICS if m in expr]
                self.assertEqual(1, len(referenced), expr)
                windows = re.findall(r"avg_over_time\([^\[]+\[(\w+)\]\)", expr)
                self.assertEqual(2, len(windows), expr)
                self.assertNotEqual(
                    windows[0],
                    windows[1],
                    "the two windows must differ; a burn alert with "
                    "identical short/long windows is not multi-window",
                )


class SLISeparationTest(unittest.TestCase):
    """#398: the three SLIs must stay three separate recording rules.

    Blending availability/freshness/delivery into one number makes a backend
    outage read as an exporter failure — a Grafana Cloud incident would then
    page whoever owns the tailnet, not whoever owns the OTLP backend. This is
    the failure #398 exists to prevent.
    """

    SLI_METRICS = (
        "tailscale2otel:sli_availability:ratio",
        "tailscale2otel:sli_freshness:ratio",
        "tailscale2otel:sli_delivery:ratio",
    )

    def test_three_slis_are_distinct_recording_rules_with_distinct_expressions(self):
        by_metric = {
            r["metric"]: rules.rule_expr(r)
            for r in recording_rules()
            if r["metric"] in self.SLI_METRICS
        }
        self.assertEqual(set(self.SLI_METRICS), set(by_metric))
        self.assertEqual(
            3,
            len(set(by_metric.values())),
            f"the three SLIs must not share an expression: {by_metric!r}",
        )

    def test_delivery_burn_alert_references_only_the_delivery_sli(self):
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-slo-delivery-fast-burn"])
        self.assertIn("tailscale2otel:sli_delivery:ratio", expr)
        self.assertNotIn("tailscale2otel:sli_availability:ratio", expr)
        self.assertNotIn("tailscale2otel:sli_freshness:ratio", expr)


class ApprovalWorkflowTest(unittest.TestCase):
    """#410: unauthorized-device / stale-invite approval alerts."""

    def test_devices_unauthorized_recording_excludes_external_devices(self):
        # A shared-in device from another tailnet is not yours to approve;
        # counting it as "awaiting approval" would produce an alert nobody
        # can action.
        expr = rules.rule_expr(rules.rules_by_uid()["ts2o-rec-devices-unauthorized"])
        self.assertIn('tailscale_external="false"', expr)
        self.assertIn('tailscale_authorized="false"', expr)

    def test_approval_alerts_are_not_page_tier(self):
        # #410 explicitly forbids a default page-level severity: an unapproved
        # device is a queue to work through, not an incident.
        by_uid = rules.rules_by_uid()
        for uid in ("ts2o-devices-unauthorized", "ts2o-user-invites-stale"):
            with self.subTest(uid=uid):
                self.assertEqual("false", by_uid[uid]["labels"].get("page"))


class WaveBNewAlertsTableTest(unittest.TestCase):
    """The 6 new alert uids exist with the policy the frozen spec declares,
    and the panel-link split (4 SLO rules with none, 2 approval rules with
    one) is asserted on BOTH halves so "no panel" stays a recorded decision
    rather than looking like an omission."""

    NEW_ALERT_POLICIES: ClassVar[dict] = {
        "ts2o-slo-availability-fast-burn": "core",
        "ts2o-slo-availability-slow-burn": "core",
        "ts2o-slo-freshness-fast-burn": "core",
        "ts2o-slo-delivery-fast-burn": "optional",
        "ts2o-devices-unauthorized": "optional",
        "ts2o-user-invites-stale": "optional",
    }
    NO_PANEL_UIDS = (
        "ts2o-slo-availability-fast-burn",
        "ts2o-slo-availability-slow-burn",
        "ts2o-slo-freshness-fast-burn",
        "ts2o-slo-delivery-fast-burn",
    )
    HAS_PANEL_UIDS = (
        "ts2o-devices-unauthorized",
        "ts2o-user-invites-stale",
    )

    def test_new_uids_exist_with_their_declared_policy(self):
        by_uid = rules.rules_by_uid()
        declared = rules.POLICY_BY_UID
        for uid, policy in self.NEW_ALERT_POLICIES.items():
            with self.subTest(uid=uid):
                self.assertIn(uid, by_uid, "rule is missing from the catalogue")
                self.assertEqual(policy, declared[uid])

    def test_the_four_slo_rules_deliberately_carry_no_panel_link(self):
        by_uid = rules.rules_by_uid()
        for uid in self.NO_PANEL_UIDS:
            with self.subTest(uid=uid):
                ann = by_uid[uid]["annotations"]
                self.assertNotIn("__panelId__", ann)
                self.assertNotIn("__dashboardUid__", ann)

    def test_the_two_approval_rules_carry_a_panel_link(self):
        by_uid = rules.rules_by_uid()
        for uid in self.HAS_PANEL_UIDS:
            with self.subTest(uid=uid):
                ann = by_uid[uid]["annotations"]
                self.assertIn("__panelId__", ann)
                self.assertIn("__dashboardUid__", ann)


class ManifestEmitTest(unittest.TestCase):
    """The emit layer, exercised into a temp dir so it never touches the tree."""

    def test_emitted_manifests_validate(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            errors = validate.validate_dir(Path(tmp))
        self.assertEqual([], errors)

    def test_committed_manifests_validate(self):
        # The shipped directory, not a fresh render: a hand-edited or stale file
        # is exactly what this catches. Drift against the generator is the CI
        # dashboards-drift job's job, not this one's.
        self.assertTrue(MANIFEST_DIR.is_dir(), f"{MANIFEST_DIR} is missing")
        self.assertEqual([], validate.validate_dir(MANIFEST_DIR))

    def test_one_file_per_rule_plus_the_folder(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            names = sorted(p.name for p in Path(tmp).glob("*.json"))
        expected = sorted(
            ["_folder.json"] + [f"{r['uid']}.json" for _, g in rules.groups() for r in g]
        )
        self.assertEqual(expected, names)

    def test_stale_manifests_are_deleted_before_writing(self):
        # A renamed or removed rule must not linger as a file that still pushes.
        with tempfile.TemporaryDirectory() as tmp:
            stale = Path(tmp) / "ts2o-rule-that-no-longer-exists.json"
            stale.write_text("{}\n")
            rules.emit_grafana_managed(tmp)
            self.assertFalse(stale.exists())

    def test_output_is_deterministic(self):
        with tempfile.TemporaryDirectory() as a, tempfile.TemporaryDirectory() as b:
            rules.emit_grafana_managed(a)
            rules.emit_grafana_managed(b)
            for pa in sorted(Path(a).glob("*.json")):
                pb = Path(b) / pa.name
                with self.subTest(name=pa.name):
                    self.assertEqual(pa.read_bytes(), pb.read_bytes())

    def test_every_manifest_ends_with_a_newline(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            for p in Path(tmp).glob("*.json"):
                with self.subTest(name=p.name):
                    self.assertTrue(p.read_bytes().endswith(b"}\n"))

    def test_folder_manifest_shape(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            doc = json.loads((Path(tmp) / "_folder.json").read_text())
        self.assertEqual("folder.grafana.app/v1beta1", doc["apiVersion"])
        self.assertEqual("Folder", doc["kind"])
        self.assertEqual(rules.FOLDER, doc["metadata"]["name"])
        self.assertTrue(doc["spec"]["title"])

    def test_every_rule_manifest_declares_its_folder_both_ways(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            for p in sorted(Path(tmp).glob("*.json")):
                if p.name == "_folder.json":
                    continue
                doc = json.loads(p.read_text())
                with self.subTest(name=p.name):
                    self.assertEqual(
                        rules.FOLDER, doc["metadata"]["annotations"]["grafana.app/folder"]
                    )
                    self.assertEqual(rules.FOLDER, doc["metadata"]["labels"]["grafana.app/folder"])

    def test_internal_keys_never_reach_a_manifest(self):
        # The catalogue dicts carry generator-internal keys (`uid`, `_prom`,
        # `_desc`) that the API's additionalProperties: false would reject.
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            for p in Path(tmp).glob("*.json"):
                doc = json.loads(p.read_text())
                with self.subTest(name=p.name):
                    self.assertNotIn("uid", doc)
                    for key in doc.get("spec", {}):
                        self.assertFalse(key.startswith("_"), key)
                        self.assertNotEqual("uid", key)

    def test_custom_datasource_uids_override_all_queries_and_recording_targets(self):
        loki_uids = {r["uid"] for r in alert_rules() if r["_prom"]["ds"] == rules.LOKI}
        self.assertTrue(loki_uids, "expected at least one Loki-backed rule")
        prom_uids = {r["uid"] for r in alert_rules() if r["_prom"]["ds"] == rules.PROM}
        self.assertTrue(prom_uids, "expected Prometheus-backed alert rules")
        rec_uids = {r["uid"] for r in recording_rules()}
        self.assertTrue(rec_uids, "expected recording rules")

        script = Path(__file__).with_name("build_rules.py")
        with tempfile.TemporaryDirectory() as tmp:
            subprocess.run(
                [
                    sys.executable,
                    str(script),
                    "--out",
                    tmp,
                    "--prom-uid",
                    "custom-prom",
                    "--loki-uid",
                    "custom-loki",
                ],
                check=True,
                capture_output=True,
                text=True,
            )
            self.assertEqual([], validate.validate_dir(Path(tmp)))

            seen_loki = set()
            seen_rec = set()
            for p in sorted(Path(tmp).glob("*.json")):
                text = p.read_text()
                with self.subTest(name=p.name):
                    self.assertNotIn("grafanacloud-", text)
                    if p.name == "_folder.json":
                        continue
                    doc = json.loads(text)
                    uid = doc["metadata"]["name"]
                    spec = doc["spec"]
                    exprs = spec["expressions"]
                    node_a = exprs["A"]
                    if uid in loki_uids:
                        seen_loki.add(uid)
                        self.assertEqual("custom-loki", node_a["datasourceUID"])
                        self.assertEqual(
                            {"type": "loki", "uid": "custom-loki"},
                            node_a["model"]["datasource"],
                        )
                        self.assertEqual("range", node_a["model"].get("queryType"))
                    else:
                        self.assertEqual("custom-prom", node_a["datasourceUID"])
                        self.assertEqual(
                            {"type": "prometheus", "uid": "custom-prom"},
                            node_a["model"]["datasource"],
                        )
                    for ref, node in exprs.items():
                        if ref == "A":
                            continue
                        self.assertEqual(
                            {"type": "__expr__", "uid": "__expr__"},
                            node["model"]["datasource"],
                        )
                    if doc["kind"] == "RecordingRule":
                        seen_rec.add(uid)
                        expected_target = "custom-loki" if uid in loki_uids else "custom-prom"
                        self.assertEqual(expected_target, spec["targetDatasourceUID"])
            self.assertEqual(loki_uids, seen_loki)
            self.assertEqual(rec_uids, seen_rec)

    def test_datasource_uid_flags_require_out_and_non_empty_values(self):
        script = Path(__file__).with_name("build_rules.py")
        with tempfile.TemporaryDirectory() as tmp:
            no_out = subprocess.run(
                [sys.executable, str(script), "--docs-out", f"{tmp}/p.md", "--prom-uid", "x"],
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(0, no_out.returncode)

            empty_uid = subprocess.run(
                [sys.executable, str(script), "--out", tmp, "--prom-uid", "   "],
                check=False,
                capture_output=True,
                text=True,
            )
            self.assertNotEqual(0, empty_uid.returncode)

            with self.assertRaises(ValueError):
                rules.emit_grafana_managed(tmp, prom_uid="")
            with self.assertRaises(ValueError):
                rules.emit_grafana_managed(tmp, loki_uid="")


class ValidatorTest(unittest.TestCase):
    """The validator must actually reject the things it claims to."""

    def _write(self, tmp, name, doc):
        p = Path(tmp) / name
        p.write_text(json.dumps(doc, indent=2, sort_keys=True) + "\n")
        return p

    def _good_alert(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            return json.loads((Path(tmp) / "ts2o-exporter-down.json").read_text())

    def _good_recording(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            return json.loads((Path(tmp) / "ts2o-rec-devices-online.json").read_text())

    def _errors_for(self, mutate, base=None, name="probe.json"):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            doc = base if base is not None else self._good_alert()
            mutate(doc)
            self._write(tmp, name, doc)
            return validate.validate_dir(Path(tmp))

    def test_rejects_uppercase_OK_nodatastate(self):
        errors = self._errors_for(lambda d: d["spec"].update(noDataState="OK"))
        self.assertTrue(any("noDataState" in e for e in errors), errors)

    def test_rejects_uppercase_OK_execerrstate(self):
        # Was `test_rejects_lowercase_ok_execerrstate`, asserting the exact
        # inverse — "Ok" is the VALID spelling and "OK" is what the API rejects.
        errors = self._errors_for(lambda d: d["spec"].update(execErrState="OK"))
        self.assertTrue(any("execErrState" in e for e in errors), errors)

    def test_rejects_bad_apiversion(self):
        errors = self._errors_for(lambda d: d.update(apiVersion="rules.alerting.grafana.app/v1"))
        self.assertTrue(any("apiVersion" in e for e in errors), errors)

    def test_rejects_unknown_kind(self):
        errors = self._errors_for(lambda d: d.update(kind="RuleGroup"))
        self.assertTrue(any("kind" in e for e in errors), errors)

    def test_rejects_overlong_metadata_name(self):
        errors = self._errors_for(lambda d: d["metadata"].update(name="x" * 41))
        self.assertTrue(any("metadata.name" in e for e in errors), errors)

    def test_rejects_illegal_metadata_name_charset(self):
        errors = self._errors_for(lambda d: d["metadata"].update(name="not a uid!"))
        self.assertTrue(any("metadata.name" in e for e in errors), errors)

    def test_rejects_a_lone_panel_annotation(self):
        errors = self._errors_for(
            lambda d: (
                d["spec"]["annotations"].pop("__panelId__", None)
                or d["spec"]["annotations"].update(__dashboardUid__="x")
            )
        )
        self.assertTrue(any("__panelId__" in e or "__dashboardUid__" in e for e in errors), errors)

    def test_rejects_non_string_panel_id(self):
        def mutate(d):
            d["spec"]["annotations"]["__dashboardUid__"] = "x"
            d["spec"]["annotations"]["__panelId__"] = 12

        errors = self._errors_for(mutate)
        self.assertTrue(any("__panelId__" in e for e in errors), errors)

    def test_rejects_alert_only_fields_on_a_recording_rule(self):
        errors = self._errors_for(
            lambda d: d["spec"].update(noDataState="Ok"), base=self._good_recording()
        )
        self.assertTrue(any("RecordingRule" in e for e in errors), errors)

    def test_rejects_a_missing_folder_manifest(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            (Path(tmp) / "_folder.json").unlink()
            errors = validate.validate_dir(Path(tmp))
        self.assertTrue(any("_folder.json" in e for e in errors), errors)

    def test_rejects_malformed_json(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp)
            (Path(tmp) / "broken.json").write_text("{not json")
            errors = validate.validate_dir(Path(tmp))
        self.assertTrue(any("broken.json" in e for e in errors), errors)

    def test_empty_directory_is_an_error_not_a_pass(self):
        with tempfile.TemporaryDirectory() as tmp:
            self.assertNotEqual([], validate.validate_dir(Path(tmp)))


class PrometheusRenderingTest(unittest.TestCase):
    """The committed Prometheus-compatible rendering, which promtool executes."""

    def test_committed_rules_match_the_generator(self):
        self.assertTrue(PROM_RULES.is_file(), f"{PROM_RULES} is missing")
        want = rules._PROM_HEADER + rules.yamlify(rules.build_prom_rules()) + "\n"
        self.assertEqual(
            want,
            PROM_RULES.read_text(),
            "committed Prometheus rules are out of date with the generator -- run "
            "'just gen promrules' and commit the result",
        )

    def test_shipped_groups_are_the_stable_public_names(self):
        doc = rules.build_prom_rules()
        self.assertEqual(
            [
                "tailscale2otel-health",
                "tailscale2otel-security",
                "tailscale2otel-integrations",
                "tailscale2otel-network",
                "tailscale2otel-recording",
            ],
            [group["name"] for group in doc["groups"]],
        )

    def test_rendered_alerts_keep_their_runbook_links(self):
        doc = rules.build_prom_rules()
        alerts = [rule for group in doc["groups"] for rule in group["rules"] if "alert" in rule]
        self.assertTrue(alerts)
        for alert in alerts:
            with self.subTest(alert=alert["alert"]):
                self.assertIn("runbook_url", alert["annotations"])

    def test_alert_names_are_unique_and_identifier_shaped(self):
        names = [rules.prom_alertname(r["title"]) for r in alert_rules()]
        self.assertEqual(len(names), len(set(names)), "duplicate promtool alertname")
        for n in names:
            with self.subTest(name=n):
                self.assertRegex(n, r"^[A-Za-z][A-Za-z0-9]*$")

    def test_loki_rules_are_excluded(self):
        doc = rules.build_prom_rules()
        rendered = json.dumps(doc)
        self.assertNotIn(
            "count_over_time({",
            rendered,
            "a LogQL expression reached the Prometheus rendering; promtool "
            "cannot parse it and the whole file fails to load",
        )
        loki = [r for r in alert_rules() if r["_prom"]["ds"] == rules.LOKI]
        self.assertTrue(loki, "no Loki-backed rule left, so this exclusion is untested")

    def test_every_prometheus_backed_rule_is_rendered(self):
        doc = rules.build_prom_rules()
        rendered = {r.get("alert") for g in doc["groups"] for r in g["rules"]}
        for rule in alert_rules():
            if rule["_prom"]["ds"] != rules.PROM:
                continue
            with self.subTest(uid=rule["uid"]):
                self.assertIn(rules.prom_alertname(rule["title"]), rendered)

    def test_recording_rules_are_rendered(self):
        doc = rules.build_prom_rules()
        recorded = {r.get("record") for g in doc["groups"] for r in g["rules"]}
        for rule in recording_rules():
            with self.subTest(uid=rule["uid"]):
                self.assertIn(rule["metric"], recorded)

    def test_coverage_critical_rules_gain_an_absent_arm(self):
        # Grafana expresses "absence is the alert" with noDataState: Alerting.
        # Prometheus has no such concept, so the only faithful rendering is an
        # explicit `or absent(...)`. Without it the shipped file would quietly
        # drop the exact semantics the absent() fixture case exists to prove.
        doc = rules.build_prom_rules()
        by_name = {r.get("alert"): r for g in doc["groups"] for r in g["rules"]}
        for uid in COVERAGE_CRITICAL:
            rule = next(r for r in alert_rules() if r["uid"] == uid)
            with self.subTest(uid=uid):
                self.assertIn("absent(", by_name[rules.prom_alertname(rule["title"])]["expr"])

    def test_non_coverage_rules_do_not_gain_an_absent_arm(self):
        doc = rules.build_prom_rules()
        by_name = {r["alert"]: r for g in doc["groups"] for r in g["rules"] if "alert" in r}
        for rule in alert_rules():
            if rule["uid"] in COVERAGE_CRITICAL or rule["_prom"]["ds"] != rules.PROM:
                continue
            name = rules.prom_alertname(rule["title"])
            with self.subTest(uid=rule["uid"]):
                self.assertNotIn("absent(", by_name[name]["expr"])

    def test_rendering_is_deterministic(self):
        self.assertEqual(
            rules.yamlify(rules.build_prom_rules()), rules.yamlify(rules.build_prom_rules())
        )


ALERT_PROFILES_DOC = ROOT / "docs" / "alert-profiles.md"


def _profile_enabled_uids(profile):
    return {r["uid"] for _, group in rules.apply_profile(profile) for r in group if not r["paused"]}


class InstallableProfilesTest(unittest.TestCase):
    """#389: --profile {baseline,recommended,strict} and declarative overrides.

    `recommended` MUST stay byte-identical to the committed manifests — that is
    the compatibility requirement the whole feature exists under, and it is the
    first thing every other assertion here builds on.
    """

    def test_recommended_is_byte_identical_to_committed_manifests(self):
        with tempfile.TemporaryDirectory() as tmp:
            rules.emit_grafana_managed(tmp, profile="recommended")
            got = sorted(Path(tmp).glob("*.json"))
            want = sorted(MANIFEST_DIR.glob("*.json"))
            self.assertEqual([p.name for p in got], [p.name for p in want])
            for g, w in zip(got, want):
                with self.subTest(name=g.name):
                    self.assertEqual(g.read_bytes(), w.read_bytes())

    def test_default_profile_is_recommended(self):
        with tempfile.TemporaryDirectory() as explicit, tempfile.TemporaryDirectory() as implicit:
            rules.emit_grafana_managed(explicit, profile="recommended")
            rules.emit_grafana_managed(implicit)
            for p in sorted(Path(explicit).glob("*.json")):
                with self.subTest(name=p.name):
                    self.assertEqual(p.read_bytes(), (Path(implicit) / p.name).read_bytes())

    def test_recommended_describes_current_catalogue_preservation(self):
        rationale = rules.PROFILES["recommended"]["rationale"]
        decision = rules._recommended_decide(rules.rules_by_uid()["ts2o-exporter-down"]).why
        for text in (rationale, decision):
            self.assertIn("authored", text)
            self.assertNotIn("always shipped", text)
            self.assertNotIn("unchanged", text)

    def test_every_profile_materializes_and_validates(self):
        for name in rules.profile_names():
            with self.subTest(profile=name):
                with tempfile.TemporaryDirectory() as tmp:
                    rules.emit_grafana_managed(tmp, profile=name)
                    errors = validate.validate_dir(Path(tmp))
                self.assertEqual([], errors)

    def test_every_rule_in_every_profile_yields_a_non_empty_explanation(self):
        for name in rules.profile_names():
            for _, group in rules.apply_profile(name):
                for rule in group:
                    with self.subTest(profile=name, uid=rule["uid"]):
                        self.assertTrue(rule["_profile_why"])

    def test_unknown_profile_name_is_rejected(self):
        with self.assertRaises(ValueError):
            rules.apply_profile("does-not-exist")

    def test_every_strict_exception_has_a_real_why(self):
        # Mandatory per the frozen spec: an explicit exception must carry a
        # reason, not just a bare uid.
        self.assertTrue(rules.STRICT_EXCEPTIONS, "strict declares no exceptions to test")
        for uid, why in rules.STRICT_EXCEPTIONS.items():
            with self.subTest(uid=uid):
                self.assertGreater(len(why), 30, why)

    def test_strict_exceptions_are_exactly_the_documented_four(self):
        # Membership is an exact set with a written reason per member, same
        # discipline as COVERAGE_CRITICAL above — adding or removing one is a
        # deliberate act, not a silent drift.
        self.assertEqual(
            {
                "ts2o-api-rate-limit-wait-high",
                "ts2o-ingest-data-stale",
                "ts2o-export-volume-high",
                "ts2o-admin-console-timeout",
            },
            set(rules.STRICT_EXCEPTIONS),
        )

    def test_strict_exceptions_stay_paused_and_everything_else_enabled(self):
        by_uid = rules.rules_by_uid()
        strict_groups = rules.apply_profile("strict")
        by_uid_strict = {r["uid"]: r for _, g in strict_groups for r in g}
        for uid in rules.STRICT_EXCEPTIONS:
            with self.subTest(uid=uid):
                self.assertIn(uid, by_uid)  # allowlist has no stale entries
                self.assertTrue(by_uid_strict[uid]["paused"])
        for uid, rule in by_uid_strict.items():
            if uid in rules.STRICT_EXCEPTIONS:
                continue
            with self.subTest(uid=uid):
                self.assertFalse(rule["paused"])

    def test_baseline_enables_only_coverage_critical_and_core_alerts(self):
        by_uid_baseline = {r["uid"]: r for _, g in rules.apply_profile("baseline") for r in g}
        declared = rules.POLICY_BY_UID
        for uid, rule in by_uid_baseline.items():
            if rules.is_recording(rule):
                continue
            with self.subTest(uid=uid):
                if declared[uid] in ("coverage_critical", "core"):
                    self.assertFalse(rule["paused"])
                else:
                    self.assertTrue(rule["paused"])

    def test_baseline_recording_rules_keep_the_recommended_paused_state(self):
        by_uid_recommended = rules.rules_by_uid()
        for _, group in rules.apply_profile("baseline"):
            for rule in group:
                if not rules.is_recording(rule):
                    continue
                with self.subTest(uid=rule["uid"]):
                    self.assertEqual(by_uid_recommended[rule["uid"]]["paused"], rule["paused"])

    def test_recommended_is_a_subset_of_strict(self):
        # strict enables everything except its 3 declared exceptions, and none
        # of those 3 is enabled in recommended either -- so this direction is a
        # true subset with no exceptions of its own.
        recommended = _profile_enabled_uids("recommended")
        strict = _profile_enabled_uids("strict")
        self.assertEqual(
            set(),
            recommended - strict,
            "recommended enables a rule that strict does not -- strict is "
            "supposed to be a superset",
        )

    def test_baseline_is_a_subset_of_strict(self):
        baseline = _profile_enabled_uids("baseline")
        strict = _profile_enabled_uids("strict")
        self.assertEqual(set(), baseline - strict)

    # baseline is NOT a strict subset of recommended's enabled set, and forcing
    # it to be would mean lying about what "core policy" means (per the frozen
    # spec: report this rather than force a false subset). These 7 core-policy
    # alerts ship PAUSED in `recommended` today even though their policy says
    # their signal is always present and therefore always actionable -- a real
    # inconsistency in today's authored paused= flags, not a profile bug. This
    # is a closed, reviewed list: an uid appearing here that ISN'T should fail,
    # and so should the set silently growing.
    # `ts2o-config-invalid` was on this list until 2026-07-27, when it was
    # resolved the other way: it now ships ENABLED in `recommended`, because an
    # invalid config needs no site-specific threshold and there is no deployment
    # where it firing is uninteresting. The remaining six are deliberate — the
    # three SLO rules wait on an agreed target, and the other three need a
    # per-deployment baseline before their thresholds mean anything.
    KNOWN_BASELINE_ENABLES_BEYOND_RECOMMENDED: ClassVar[set] = {
        "ts2o-export-latency-high",
        "ts2o-scrape-budget-overrun",
        "ts2o-scrape-staleness-high",
        "ts2o-slo-availability-fast-burn",
        "ts2o-slo-availability-slow-burn",
        "ts2o-slo-freshness-fast-burn",
    }

    def test_baseline_vs_recommended_deviation_is_the_documented_known_set(self):
        baseline = _profile_enabled_uids("baseline")
        recommended = _profile_enabled_uids("recommended")
        declared = rules.POLICY_BY_UID
        extra = baseline - recommended
        self.assertEqual(
            self.KNOWN_BASELINE_ENABLES_BEYOND_RECOMMENDED,
            extra,
            "baseline enables a different set of rules beyond recommended's "
            "than the reviewed list above -- update KNOWN_BASELINE_ENABLES_"
            "BEYOND_RECOMMENDED with a reason, don't just widen it",
        )
        # every uid on that list really is core policy, ships paused in
        # recommended today, and is enabled (not paused) under baseline -- i.e.
        # it is exactly the "core policy but authored paused=True" case.
        by_uid_recommended = rules.rules_by_uid()
        for uid in extra:
            with self.subTest(uid=uid):
                self.assertIn(declared[uid], ("coverage_critical", "core"))
                self.assertTrue(by_uid_recommended[uid]["paused"])

    def test_override_rejects_a_non_numeric_threshold(self):
        rule = rules.rules_by_uid()["ts2o-exporter-down"]
        with self.assertRaises(ValueError):
            rules._apply_override(rule, {"thr": "five", "why": "x" * 40})

    def test_override_rejects_a_within_range_pair_with_a_non_numeric_bound(self):
        rule = rules.rules_by_uid()["ts2o-device-key-expiring-critical"]
        with self.assertRaises(ValueError):
            rules._apply_override(rule, {"thr": [0, "high"], "why": "x" * 40})

    def test_override_rejects_a_short_why(self):
        rule = rules.rules_by_uid()["ts2o-exporter-down"]
        with self.assertRaises(ValueError):
            rules._apply_override(rule, {"thr": 5, "why": "too short"})

    def test_override_rejects_recording_rules(self):
        rec = next(r for r in rules.rules_by_uid().values() if rules.is_recording(r))
        with self.assertRaises(ValueError):
            rules._apply_override(rec, {"dur": "10m", "why": "x" * 40})

    def test_override_duration_and_threshold_round_trip_through_the_real_construction(self):
        # Prove the override mechanism actually produces the same shapes
        # alert() itself does -- a Go-style `for` and a numeric threshold node
        # -- rather than a hand-mutated dict that happens to look right.
        rule = rules.rules_by_uid()["ts2o-exporter-down"]
        overridden = rules._apply_override(
            rule,
            {"dur": "17m", "thr": 3, "why": "a synthetic override exercised only by this test"},
        )
        self.assertEqual("17m0s", overridden["for"])
        self.assertEqual(
            [3], overridden["expressions"]["C"]["model"]["conditions"][0]["evaluator"]["params"]
        )
        # Untouched fields carry over unchanged.
        self.assertEqual(rule["title"], overridden["title"])

    def test_override_with_no_why_is_rejected(self):
        rule = rules.rules_by_uid()["ts2o-exporter-down"]
        with self.assertRaises(ValueError):
            rules._apply_override(rule, {"thr": 5})

    def test_profile_decision_rejects_an_empty_explanation(self):
        with self.assertRaises(ValueError):
            rules.ProfileDecision(True, "")

    def test_profile_decision_rejects_a_too_short_explanation(self):
        with self.assertRaises(ValueError):
            rules.ProfileDecision(True, "too short")

    def test_internal_profile_keys_never_reach_a_manifest(self):
        for name in rules.profile_names():
            with self.subTest(profile=name), tempfile.TemporaryDirectory() as tmp:
                rules.emit_grafana_managed(tmp, profile=name)
                for p in Path(tmp).glob("*.json"):
                    doc = json.loads(p.read_text())
                    spec = doc.get("spec", {})
                    self.assertNotIn("_profile_why", spec)
                    self.assertNotIn("_profile_is_exception", spec)


class AlertProfilesDocTest(unittest.TestCase):
    """docs/alert-profiles.md is a GENERATED artifact (like docs/metrics.md,
    docs/env-vars.md, docs/signal-coverage.md) -- this is its drift check,
    run every time this suite runs (which CI already does)."""

    def test_doc_is_in_sync_with_the_generator(self):
        self.assertTrue(ALERT_PROFILES_DOC.is_file(), f"{ALERT_PROFILES_DOC} is missing")
        want = rules.generate_alert_profiles_doc()
        got = ALERT_PROFILES_DOC.read_text()
        self.assertEqual(
            want,
            got,
            "docs/alert-profiles.md is out of date with its generator -- run "
            "'uv run --locked python deploy/alerts/gen/build_rules.py "
            "--docs-out docs/alert-profiles.md' "
            "(or 'just gen dashboards') and commit the result",
        )

    def test_doc_mentions_every_profile(self):
        text = ALERT_PROFILES_DOC.read_text()
        for name in rules.profile_names():
            with self.subTest(profile=name):
                self.assertIn(f"`{name}`", text)

    def test_doc_does_not_claim_the_recommended_catalogue_never_changes(self):
        text = ALERT_PROFILES_DOC.read_text()
        self.assertNotIn("unchanged from every previous release", text)
        self.assertNotIn("what tailscale2otel has always shipped", text)

    def test_doc_mentions_every_strict_exception_and_its_reason(self):
        text = ALERT_PROFILES_DOC.read_text()
        for uid, why in rules.STRICT_EXCEPTIONS.items():
            with self.subTest(uid=uid):
                self.assertIn(uid, text)
                self.assertIn(why, text)

    def test_doc_records_coordination_detection_boundaries(self):
        text = ALERT_PROFILES_DOC.read_text()
        normalized = " ".join(text.split())
        self.assertIn("CoordinationFlapping", text)
        self.assertIn("tailscale2otel_coordination_handovers_total", text)
        self.assertIn("Initial Lease observations and process restarts emit zero", normalized)
        self.assertIn("TSO-0119", text)
        self.assertIn("CoordinationNoStandby", text)
        self.assertNotIn("No standby alert is deferred until TSO-0119 lands", text)


if __name__ == "__main__":
    unittest.main()
