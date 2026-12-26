"""Generate the tailscale2otel alerting + recording-rule artifacts.

Emits one ``rules.alerting.grafana.app/v0alpha1`` manifest per rule (plus a
``folder.grafana.app/v1beta1`` folder manifest) into ``../grafana-managed/``. That
is the resource form ``gcx resources push`` consumes. Grafana evaluates these
itself (multi-datasource, ``noDataState``/``execErrState``, ``paused``); they are
NOT Prometheus/Loki *ruler* ("datasource-managed") rules. The generated,
committed Prometheus-compatible companion at
``deploy/alerts/prometheus/tailscale2otel.rules.yaml`` is for a Prometheus,
Mimir, or Cortex ruler. It contains only Prometheus-backed rules; Grafana's
per-rule ``paused`` state and Loki-backed rules remain Grafana-managed-only.

Dashboards-as-code style: edit this generator, regenerate, commit the manifests.
Only the Python standard library is required (PyYAML is intentionally NOT a
dependency — a tiny block-YAML emitter lives in ``yamlify`` below, used by the
Prometheus-compatible rendering).

Usage:
    uv run --locked python build_rules.py --out ../grafana-managed
    uv run --locked python build_rules.py --prom-out ../prometheus/tailscale2otel.rules.yaml

Deploy with (folder first, so the rules resolve it)::

    gcx resources push -p deploy/alerts/grafana-managed

**The two format traps this file exists to get right.** The manifest format is
NOT the ``apiVersion: 1`` file-provisioning format an earlier version of this
generator emitted, and the differences are silent ones:

  * ``noDataState`` and ``execErrState`` BOTH spell the OK state ``"Ok"``. The
    API accepts only ``["Error", "Ok", "Alerting", "KeepLast"]`` for either.
    CORRECTED 2026-07-27: this docstring previously claimed an asymmetry
    (``"OK"`` for ``execErrState``) and that belief cost 19 rules that passed
    every local check and were then rejected at push time. See the POLICY block.
  * Durations are Go-style strings (``"30m0s"``, ``"0s"``, ``"1h0m0s"``), not the
    integer seconds ``relativeTimeRange`` took in the provisioning format.
  * Panel links are the paired ``__dashboardUid__``/``__panelId__`` ANNOTATIONS
    (``__panelId__`` a string). The top-level ``dashboardUid``/``panelId`` fields
    are provisioning-only, and this API declares ``additionalProperties: false``,
    so emitting them is a hard rejection.
  * ``expressions`` is a MAP keyed by refId, and the node the rule reads carries
    ``"source": true`` — there is no separate ``condition`` field.
  * ``RecordingRule`` has no ``annotations``, ``for``, ``condition``,
    ``noDataState`` or ``execErrState`` at all. Its required spec is
    ``{title, trigger, metric, expressions, targetDatasourceUID}``.

Conventions baked in here:
  * Every rule is a 3-node Grafana pipeline: A (datasource query, range) ->
    B (reduce, last) -> C (threshold), C marked ``source``. This is exactly what
    the Grafana UI produces, so the rules round-trip cleanly through the UI.
  * Metric names are the OTLP->Prometheus *normalized* names (see ../README.md).
  * Gauge reads are wrapped in ``max by (<real dims>)`` so an alert instance is
    keyed only by the dimensions it is about, aggregating away the exporter's
    infra labels (job/instance/service_*). The exporter no longer emits a
    per-deploy ``service_version`` label (#187 — the version lives on
    ``tailscale2otel_build_info``), so a redeploy no longer forks these series;
    the ``max by`` is still required for the remaining infra labels.
  * Every alert declares an evaluation ``policy=`` (see POLICY below) which fixes
    its ``noDataState``/``execErrState`` pair. There is no global default: a rule
    that cannot say what absence and a query error mean is a rule nobody has
    thought about (#388).
  * Every alert declares a ``runbook=`` slug resolving to an anchored section of
    ``docs/runbooks.md``, and may declare a ``panel=`` title resolving to a panel
    in the generated flagship dashboard. Both are validated at generation time —
    a bad slug or an ambiguous panel title FAILS the build rather than emitting a
    dead link (#387).
  * Datasource UIDs default to the portable Grafana Cloud UIDs (grafanacloud-prom /
    grafanacloud-logs); override them with --prom-uid and --loki-uid when
    rendering --out for another stack.
  * Rules NOT in the recommended starter set ship ``paused: true`` (enable in
    the UI when you want them). Starter-set + the explicitly-requested 48h key
    tiers ship enabled.

``--prom-out`` renders the Prometheus-backed part of the same catalogue as a
plain, committed Prometheus rule file. It is the supported rule path for a
Prometheus, Mimir, or Cortex ruler, and is also what ``promtool test rules``
executes against synthetic series. Loki-backed rules are omitted because a
Prometheus ruler cannot parse LogQL. Prometheus has no equivalent of Grafana's
per-rule ``paused`` field, so loading this file evaluates every included rule.
"""

import argparse
import json
import os
import re
from collections.abc import Callable
from typing import Any, NotRequired, TypedDict

PROM = "grafanacloud-prom"
LOKI = "grafanacloud-logs"
FOLDER = "tailscale2otel"
INTERVAL = "1m"

# Repo-relative inputs this generator VALIDATES against. Both are read at
# generation time, so a rename on either side fails the build instead of shipping
# a link that 404s (runbook) or points at whatever panel inherited the id
# (dashboard). Resolved from __file__, never from the CWD.
_GEN_DIR = os.path.dirname(os.path.abspath(__file__))
_REPO_ROOT = os.path.dirname(os.path.dirname(os.path.dirname(_GEN_DIR)))
RUNBOOK_DOC = os.path.join(_REPO_ROOT, "docs", "runbooks.md")
# The dashboard FAMILY (#526). A panel title is resolved across every artifact,
# and the uid an alert links to is the uid of the dashboard the panel actually
# lives on — so an alert on an exporter-health signal opens the health dashboard
# rather than sending an on-call engineer to the tailnet one.
DASHBOARD_DOCS = (
    os.path.join(_REPO_ROOT, "deploy", "grafana", "tailscale2otel-tailnet.json"),
    os.path.join(_REPO_ROOT, "deploy", "grafana", "tailscale2otel-health.json"),
)

# The public docs site (zensical `site_url` + the runbooks page). Deliberately the
# PROJECT's own docs, not the operator's Grafana stack — an annotation must never
# carry a tenant-specific host, org id or stack slug.
RUNBOOK_BASE = "https://m7kni.io/tailscale2otel/runbooks/#"


# Evaluation policy: how a rule behaves when its query returns nothing, and when
# the query itself fails. (noDataState, execErrState).
#
# CASING — CORRECTED 2026-07-27 BY A REAL PUSH. This file previously claimed the
# two fields spelled their OK state differently ("Ok" for noDataState, "OK" for
# execErrState) and encoded that asymmetry here, in the validator, in the tests
# and in three docs. IT WAS WRONG IN ONE DIRECTION. The API accepts exactly
# ["Error", "Ok", "Alerting", "KeepLast"] for BOTH fields: "Ok" is right for both,
# and "OK" is rejected outright.
#
# The cost of believing otherwise was 19 rules — every `advisory` rule, the only
# policy that used "OK" — failing to deploy with
#   403 ... spec.execErrState: Invalid value: "OK": value is not one of the
#   allowed values ["Error","Ok","Alerting","KeepLast"]
# while validate_manifests.py, test_rules.py, promtool and `gcx resources
# validate` ALL passed. Nothing offline could catch it: the validator's allowed
# set was written from the same wrong belief, so it was checking the mistake
# against itself.
#
# The real lesson is not the casing, it is that `gcx resources validate` reports
# "does not support server-side dry-run ... did not validate the spec". Only an
# actual push exercises this schema. Do not trust an offline gate to prove a rule
# is deployable.
POLICY_STATES = ("Error", "Ok", "Alerting", "KeepLast", "NoData")
POLICY = {
    # The rule's entire job is to notice that something stopped. Absence IS the
    # alert, and a query error must never read as healthy.
    "coverage_critical": ("Alerting", "Alerting"),
    # The signal is always emitted whenever the exporter is running, so its
    # absence is genuinely abnormal and should surface as a distinct NoData
    # alert rather than silence. A query error surfaces as Error, not as OK.
    "core": ("NoData", "Error"),
    # Gated on an optional collector, source or provider capability. Absence
    # means "not configured", which is not a fault -- but a datasource error
    # still is.
    "optional": ("Ok", "Error"),
    # Hygiene/advisory. Neither absence nor a transient error is actionable at
    # this rule's severity, and surfacing them would be pure noise. Both values
    # are "Ok" — see the casing correction above; "OK" is rejected by the API.
    "advisory": ("Ok", "Ok"),
}

# Every state either field may carry. Asserted against the emitted manifests, so
# a value the API would reject cannot reach a file. Derived from the API's own
# 403 message rather than from documentation.
assert all(s in POLICY_STATES for pair in POLICY.values() for s in pair), POLICY

# uid -> declared policy name. Populated by alert() as the catalogue is built, so
# tests can assert the emitted pair against what the source DECLARED rather than
# just against the closed set of valid pairs. Not part of the emitted document.
POLICY_BY_UID = {}

# `optional` reads slightly wider than its name: it is the policy for any rule
# whose series is legitimately ABSENT in a healthy deployment. That covers the
# gated collectors it is named for, and also every rule keyed off a counter or a
# state-filtered series that simply has not happened yet — `rate(...errors...)`
# with no errors, `{state="credential_rejected"}` with a working credential. Both
# want (OK, Error): absence is fine, a datasource error is not.


# ---------------------------------------------------------------------------
# tiny stdlib block-YAML emitter (no PyYAML). All string scalars are double
# quoted + escaped, which is always valid YAML and sidesteps special-char rules.
# ---------------------------------------------------------------------------


def _scalar(v):
    if isinstance(v, bool):
        return "true" if v else "false"
    if v is None:
        return "null"
    if isinstance(v, (int, float)):
        return repr(v) if isinstance(v, float) else str(v)
    s = str(v).replace("\\", "\\\\").replace('"', '\\"').replace("\n", "\\n")
    return '"{}"'.format(s)


def yamlify(obj, indent=0):
    pad = "  " * indent
    if isinstance(obj, dict):
        lines = []
        for k, v in obj.items():
            if isinstance(v, dict) and v or isinstance(v, list) and v:
                lines.append("{}{}:".format(pad, k))
                lines.append(yamlify(v, indent + 1))
            elif isinstance(v, dict):
                lines.append("{}{}: {{}}".format(pad, k))
            elif isinstance(v, list):
                lines.append("{}{}: []".format(pad, k))
            else:
                lines.append("{}{}: {}".format(pad, k, _scalar(v)))
        return "\n".join(lines)
    if isinstance(obj, list):
        lines = []
        for item in obj:
            if isinstance(item, (dict, list)) and item:
                block = yamlify(item, indent + 1).split("\n")
                stripped = block[0][(indent + 1) * 2 :]
                block = ["{}- {}".format(pad, stripped)] + block[1:]
                lines.extend(block)
            else:
                lines.append("{}- {}".format(pad, _scalar(item)))
        return "\n".join(lines)
    return "{}{}".format(pad, _scalar(obj))


# ---------------------------------------------------------------------------
# rule builders
# ---------------------------------------------------------------------------


def _ds(uid):
    return {
        "type": ("loki" if uid == LOKI else ("__expr__" if uid == "__expr__" else "prometheus")),
        "uid": uid,
    }


# --- durations -------------------------------------------------------------
# rules.alerting.grafana.app takes Go duration STRINGS everywhere the
# provisioning format took integer seconds or a bare Prometheus duration. "5m"
# is not accepted; "5m0s" is. Round-tripping through seconds keeps the catalogue
# authored in the short form a human reads.

_DUR_UNITS = {"s": 1, "m": 60, "h": 3600, "d": 86400}
_DUR_RE = re.compile(r"^(\d+)([smhd])$")


def _seconds(dur):
    """Seconds for a short Prometheus-style duration string ("5m", "1h", "0m")."""
    if isinstance(dur, (int, float)):
        return int(dur)
    m = _DUR_RE.match(dur)
    if not m:
        raise ValueError("cannot parse duration {!r}; use <int><s|m|h|d>".format(dur))
    return int(m.group(1)) * _DUR_UNITS[m.group(2)]


def godur(dur):
    """Go duration string, formatted the way Grafana itself writes them."""
    total = _seconds(dur)
    if total <= 0:
        return "0s"
    h, rem = divmod(total, 3600)
    m, s = divmod(rem, 60)
    if h:
        return "{:d}h{:d}m{:d}s".format(h, m, s)
    if m:
        return "{:d}m{:d}s".format(m, s)
    return "{:d}s".format(s)


def _query_node(expr, ds_uid, lookback=3600, *, instant=False):
    model = {
        "datasource": _ds(ds_uid),
        "editorMode": "code",
        "expr": expr,
        "instant": instant,
        "range": not instant,
        "intervalMs": 1000,
        "maxDataPoints": 43200,
        "refId": "A",
    }
    if ds_uid == LOKI:
        model["queryType"] = "range"
    return {
        "datasourceUID": ds_uid,
        "relativeTimeRange": {"from": godur(lookback), "to": "0s"},
        "model": model,
    }


def _reduce_node():
    # Server-side expression nodes carry no datasourceUID or relativeTimeRange of
    # their own — the __expr__ datasource inside the model is the whole story.
    return {
        "model": {
            "datasource": _ds("__expr__"),
            "expression": "A",
            "reducer": "last",
            "type": "reduce",
            "refId": "B",
            "intervalMs": 1000,
            "maxDataPoints": 43200,
        }
    }


def _threshold_node(op, thr):
    # op: "gt" | "lt" | "within_range" (thr is [lo, hi] for within_range)
    params = list(thr) if isinstance(thr, list) else [thr]
    cond = {
        "type": "query",
        "evaluator": {"type": op, "params": params},
        "operator": {"type": "and"},
        "query": {"params": []},
        "reducer": {"type": "last", "params": []},
    }
    # `source: true` marks the node whose result IS the rule's verdict. This API
    # has no separate `condition` field, so without it the rule imports with no
    # condition at all.
    return {
        "model": {
            "datasource": _ds("__expr__"),
            "expression": "B",
            "type": "threshold",
            "conditions": [cond],
            "refId": "C",
            "intervalMs": 1000,
            "maxDataPoints": 43200,
        },
        "source": True,
    }


def _labels(severity, domain, page, hygiene):
    lbl = {"severity": severity, "service": "tailscale2otel", "domain": domain}
    if page is not None:
        lbl["page"] = "true" if page else "false"
    # worthy of auto-investigation iff critical OR phone-paging OR a (non-hygiene) security rule
    worthy = (severity == "critical") or bool(page) or (domain == "security" and not hygiene)
    if not worthy:
        lbl["skipinvestigation"] = "true"
    return lbl


# --- generation-time validation of the two cross-artifact links ------------

_RUNBOOK_ANCHOR = re.compile(r"^##\s+.*\{#([a-z0-9-]+)\}\s*$", re.MULTILINE)
_runbook_slugs_cache = None
_panel_index_cache = None


def runbook_slugs():
    """Anchored level-2 section slugs in docs/runbooks.md.

    Only ``## Heading {#slug}`` counts. Prose sections (the intro, the
    datasource/ruler-health caveat) deliberately carry no explicit anchor so they
    are not required to back a rule — zensical's toc still auto-slugs them for
    human navigation, they just are not part of this contract.
    """
    global _runbook_slugs_cache
    if _runbook_slugs_cache is None:
        try:
            with open(RUNBOOK_DOC, encoding="utf-8") as f:
                body = f.read()
        except OSError as err:
            raise ValueError("cannot read the runbook page {}: {}".format(RUNBOOK_DOC, err))
        _runbook_slugs_cache = set(_RUNBOOK_ANCHOR.findall(body))
        if not _runbook_slugs_cache:
            raise ValueError("{} declares no `## Heading {{#slug}}` sections".format(RUNBOOK_DOC))
    return _runbook_slugs_cache


def runbook_url(slug):
    if slug not in runbook_slugs():
        raise ValueError(
            "runbook slug {!r} has no `## ... {{#{}}}` section in docs/runbooks.md. Add the section (or fix the slug) — every alert must link somewhere a human can act on.".format(
                slug, slug
            )
        )
    return RUNBOOK_BASE + slug


def _panel_index():
    """title -> [(dashboard uid, panel id), ...] over EVERY generated dashboard.

    Resolution is by TITLE, never by a hard-coded id: ids come from a monotonic
    counter in deploy/grafana/gen/build.py and renumber whenever a panel is
    inserted, so a literal id in this file would rot silently into a link to
    whatever panel inherited the number. Since #526 the id is only unique WITHIN
    an artifact — the counter restarts per dashboard — so the uid has to travel
    with it rather than being read once from a single file.
    """
    global _panel_index_cache
    if _panel_index_cache is None:
        index = {}
        for path in DASHBOARD_DOCS:
            try:
                with open(path, encoding="utf-8") as f:
                    doc = json.load(f)
            except (OSError, ValueError) as err:
                raise ValueError("cannot read the generated dashboard {}: {}".format(path, err))
            uid = doc["metadata"]["name"]
            found = 0
            for element in doc["spec"]["elements"].values():
                if element.get("kind") != "Panel":
                    continue
                index.setdefault(element["spec"]["title"], []).append((uid, element["spec"]["id"]))
                found += 1
            if not found:
                raise ValueError("{} contains no panels".format(path))
        _panel_index_cache = index
    return _panel_index_cache


def _resolve_index(index, title):
    """The single (uid, id) `title` names, or raise. Split out from panel_ref so
    the ambiguity rule can be tested without a dashboard on disk."""
    refs = index.get(title, [])
    if not refs:
        raise ValueError(
            "no panel titled {!r} on any generated dashboard ({}). Panel titles are the link "
            "key, so a retitled or MOVED panel must be updated here too.".format(
                title, ", ".join(os.path.basename(p) for p in DASHBOARD_DOCS)
            )
        )
    if len(refs) > 1:
        # Ambiguity is an ERROR, not a pick-first: several titles are reused across
        # tabs ("Updates available" appears three times), and silently linking the
        # first match sends an on-call engineer to the wrong tab — or, since #526,
        # to the wrong DASHBOARD.
        raise ValueError(
            (
                "panel title {!r} is used by {:d} panels ({!s}). Pick a title unique to the canonical "
                "panel, or qualify the panel's title in deploy/grafana/gen/tabs/."
            ).format(title, len(refs), ", ".join("{}#{}".format(u, i) for (u, i) in refs))
        )
    return refs[0]


def panel_ref(title):
    """(dashboardUid, panelId) for exactly one panel titled `title`."""
    return _resolve_index(_panel_index(), title)


# `severity` is the routing key an operator keys their notification policy on, so
# a typo routes nowhere and fails silent. Closed set, enforced in alert() below.
#
# `advisory` is a real fourth tier here, not a mistake.
# Do not confuse it with the `advisory` EVALUATION POLICY in the POLICY table
# above, which is a different axis: policy sets
# noDataState/execErrState (Ok/Ok), severity is what an operator routes on, and
# most policy="advisory" rules report severity="warning". A count of one is not
# a count of the other. It was absent from
# the README's contract until 2026-09-18 while being used, which is the sort of
# gap that gets "tidied" into a breaking change by someone who assumes it was a
# typo. It is not. Anything below `warning` is non-paging in every routing model
# this pack documents, so `info` and `advisory` differ in meaning, not delivery.
SEVERITY_VALUES = {"critical", "warning", "info", "advisory"}


# Population for the auto-update coverage alert. The posture gauge carries `os` but no tags,
# so tags come from tailscale_device_online_ratio (emitted for every device) via
# `unless on (host_id)`: a device with no online series has no tag evidence and stays counted.
# Excluded: iOS/Android clients and Kubernetes-operator proxies (tag:k8s, tag:k8s-operator,
# tag:k8s-egress, ...), none of which have a client auto-update toggle. `os!~` also keeps a
# series with no `os` label. The tag label is comma-joined, so the regex matches anywhere in it.
# AUTOUPDATE_EXEMPT_TAGS adds deployment tags for devices that cannot self-update either:
# containerised tailscaled sidecars (updated by a new image) and Arch-based PiKVMs, where
# `tailscale set --auto-update` answers "Auto-updates are not supported on this platform".
# Each entry is matched as a whole tag inside the comma-joined label.
AUTOUPDATE_EXEMPT_TAGS = (
    "kvms",
    "ci-runner",
    "tailscale2otel",
    "portina-argocd",
    "arcane",
    "forgejo",
    "n8n",
    "n8n-funnel",
    "openbao",
    "sshrecorder",
)
_AUTOUPDATE_EXEMPT_RE = "(.*,)?tag:(k8s[^,]*|" + "|".join(AUTOUPDATE_EXEMPT_TAGS) + ")(,.*)?"
_AUTOUPDATE_ELIGIBLE = (
    'tailscale_device_posture_ratio{{{sel}os=~"macos|windows"}} '
    'unless on (host_id) tailscale_device_online_ratio{{tailscale_tags=~"'
    + _AUTOUPDATE_EXEMPT_RE
    + '"}}'
)


def alert(
    uid,
    title,
    expr,
    op,
    thr,
    dur,
    severity,
    summary,
    desc,
    *,
    policy,
    runbook,
    panel=None,
    ds=PROM,
    paused=True,
    lookback=3600,
    instant=False,
    domain="observability",
    page=None,
    hygiene=False,
):
    # `policy` is required and has no default on purpose (#388): the old global
    # fail-open default (execErrState: OK everywhere) is exactly the bug, and a
    # default would let the next rule inherit it without anyone deciding.
    if policy not in POLICY:
        raise ValueError(
            "unknown evaluation policy {!r} for {}; valid: {}".format(
                policy, uid, ", ".join(sorted(POLICY))
            )
        )
    if severity not in SEVERITY_VALUES:
        raise ValueError(
            "unknown severity {!r} for {}; valid: {}".format(
                severity, uid, ", ".join(sorted(SEVERITY_VALUES))
            )
        )
    nodata, execerr = POLICY[policy]
    POLICY_BY_UID[uid] = policy
    annotations = {"summary": summary, "description": desc, "runbook_url": runbook_url(runbook)}
    if panel is not None:
        # This API has no top-level dashboardUid/panelId — those are the
        # apiVersion: 1 provisioning form, and `additionalProperties: false`
        # rejects them outright. The paired __dashboardUid__/__panelId__
        # annotations are the mechanism here, and __panelId__ must be a STRING:
        # annotation values are typed as strings, so an int is dropped silently.
        dash_uid, panel_id = panel_ref(panel)
        annotations["__dashboardUid__"] = dash_uid
        annotations["__panelId__"] = str(panel_id)
    return {
        # `uid` and `_prom` are GENERATOR-INTERNAL. `uid` becomes metadata.name;
        # `_prom` carries what the Prometheus-compatible rendering needs and what
        # `rule_expr()` reads. Neither is emitted into a manifest.
        "uid": uid,
        "title": title,
        "trigger": {"interval": INTERVAL},
        "noDataState": nodata,
        "execErrState": execerr,
        "for": godur(dur),
        "labels": _labels(severity, domain, page, hygiene),
        "annotations": annotations,
        "paused": paused,
        "expressions": {
            "A": _query_node(expr, ds, lookback, instant=instant),
            "B": _reduce_node(),
            "C": _threshold_node(op, thr),
        },
        "_prom": {"expr": expr, "op": op, "thr": thr, "ds": ds, "dur": dur, "policy": policy},
    }


def record(uid, metric, expr, desc, ds=PROM, paused=True, domain="observability"):
    # Grafana-managed recording rules must resolve to a single value per series, either via an
    # instant query or a range query + Reduce node. A (range) -> B (reduce, last) -> record B,
    # mirroring alert()'s pipeline; recording from a raw range node (no reduce) is invalid.
    #
    # The v0alpha1 RecordingRule spec is `additionalProperties: false` over exactly
    # {title, trigger, metric, expressions, targetDatasourceUID, labels, paused}.
    # So: no condition, no noDataState/execErrState, no notificationSettings, no
    # `for` — and, unlike the provisioning format, no `annotations` either. The
    # written reason for each recorded metric therefore lives in the internal
    # `_desc` key: it stays in the source (and in test_rules.py's checks) but is
    # never emitted.
    reduce_node = _reduce_node()
    reduce_node["source"] = True
    return {
        "uid": uid,
        "title": metric,
        "metric": metric,
        "targetDatasourceUID": ds,
        "trigger": {"interval": INTERVAL},
        "labels": {"service": "tailscale2otel", "domain": domain},
        "paused": paused,
        "expressions": {"A": _query_node(expr, ds), "B": reduce_node},
        "_desc": desc,
        "_prom": {"expr": expr, "ds": ds},
    }


def is_recording(rule):
    """True for a RecordingRule entry in the catalogue."""
    return "metric" in rule


def rules_by_uid():
    """uid -> catalogue entry, across every group. The stable read API for other
    generators' tests, which must not have to know how a rule is shaped."""
    return {r["uid"]: r for _, group in groups() for r in group}


def rule_expr(rule):
    """The datasource expression a rule queries (the A node's PromQL/LogQL)."""
    return rule["_prom"]["expr"]


_RECEIVER_REJECTIONS = {
    "stream": "tailscale_stream_rejected_total",
    "webhook": "tailscale_webhook_rejected_total",
    "aperture": "tailscale_aperture_rejected_total",
}

_INGEST_REJECTIONS = _RECEIVER_REJECTIONS | {
    "objectstore": 'tailscale2otel_objectstore_skipped_total{reason!="recorder_pending"}',
}

_RECEIVER_DURATION_BUCKETS = {
    "stream": "tailscale_stream_request_duration_seconds_bucket",
    "webhook": "tailscale_webhook_request_duration_seconds_bucket",
    "aperture": "tailscale_aperture_request_duration_seconds_bucket",
}


def _rates_by_source(selectors, window):
    """Keep independently enabled receivers separate when their labels coincide."""
    return " or ".join(
        f'label_replace(rate({selector}[{window}]), "source", "{source}", "", "")'
        for source, selector in selectors.items()
    )


def _path_byte_fraction(path, win="10m"):
    """Fleet fraction of bytes carried over `path`, robust to asymmetric inbound-/outbound-only series.

    `rate(in)+rate(out)` is a one-to-one join on all shared labels, so a node/path present in only
    one direction (asymmetric relay traffic) is silently dropped before the outer sum runs. Instead
    union the two directions (disambiguated with a synthetic `dir` label via label_replace) and then
    sum, so no series is lost. Numerator restricts to the requested path; denominator is all paths.

    Generalised from the DERP-only original in #406 so the direct-path fraction is the SAME
    construction rather than a second hand-written one that could drift from it. The DERP wrapper
    below must keep producing a byte-identical expression — its recorded rule is already shipped."""

    def _u(sel):
        return 'sum(label_replace(rate(tailscaled_inbound_bytes_total{}[{}]), "dir", "in", "", "") or label_replace(rate(tailscaled_outbound_bytes_total{}[{}]), "dir", "out", "", ""))'.format(
            sel, win, sel, win
        )

    return "{} / clamp_min({}, 1)".format(_u('{{path="{}"}}'.format(path)), _u(""))


def _derp_byte_fraction(win="10m"):
    """Fleet fraction of bytes relayed via DERP. See _path_byte_fraction."""
    return _path_byte_fraction("derp", win)


def _burn(sli, short, long, thr):
    """Multi-window error-budget burn: 1 only when BOTH windows breach `thr`.

    Written as a PRODUCT of two `> bool` comparisons rather than with `and`, and
    that is not a style choice. `a and b` returns a's VALUE where both sides have
    matching labels, so the rule's threshold would then depend on the magnitude of
    the short-window error rate instead of on the two windows agreeing — which is
    the entire point of a multi-window burn alert. The product is 1/0 and the
    condition is a clean `> 0`.

    Requiring both windows is what suppresses a single blip: the short window
    catches a fast burn early, the long window refuses to fire on one bad minute.
    """
    return "(1 - avg_over_time({}[{}]) > bool {}) * (1 - avg_over_time({}[{}]) > bool {})".format(
        sli, short, thr, sli, long, thr
    )


# ---------------------------------------------------------------------------
# the catalogue (star = recommended starter set -> enabled; rest paused)
# ---------------------------------------------------------------------------


def groups():
    vip_eligible = (
        "max by (tailscale_tailnet, tailscale2otel_provider, tailscale_service_name) "
        "((tailscale_service_eligible_hosts_ratio >= 0) and (tailscale_service_host_valid_until_seconds > time()))"
    )
    health = [
        alert(
            "ts2o-exporter-down",
            "Exporter down",
            "tailscale2otel_up_ratio",
            "lt",
            1,
            "10m",
            "critical",
            "tailscale2otel exporter is down",
            "tailscale2otel_up_ratio is 0 for 10m — the exporter is not running or not emitting "
            "telemetry, so no Tailscale metrics or logs are flowing. 10m rather than 5m because "
            "this rule's whole point (absence is the alert) also makes it the first thing to trip "
            "when the network between a running exporter and the stack goes away: rebooting the "
            "site's firewall takes 10-15 minutes, and every minute of that looks identical to a "
            "dead exporter from here. 10m costs five minutes of detection on a genuine outage and "
            "buys silence across the routine one. This is the pack's only "
            "coverage_critical rule: BOTH noDataState and execErrState are Alerting, so the series "
            "going fully absent — e.g. an OOM-killed pod — also fires it, matching the "
            "datasource-managed ExporterDown semantics "
            '(absent(tailscale2otel_up_ratio) or == 0). Check the "Up state" / build-info panels '
            "on the Exporter Health dashboard (uid ts2otel-exporter-health).",
            domain="observability",
            paused=False,
            policy="coverage_critical",
            runbook="exporter-down",
            panel="Uptime",
        ),
        # Lease coordination is a process-level gauge: every contender reports
        # 0 or 1, and these sums intentionally retain only the Lease boundary.
        # Identity and state diagnose the individual pod in the linked panel,
        # but would create one alert per contender rather than one per broken
        # election. The signal only changes when state changes, so it cannot
        # count handovers; the generated profile guide records why flapping is
        # deliberately not inferred from this last-value gauge.
        #
        # last_over_time(...[3m]) bounds how long a DEAD process keeps voting.
        # OTLP-pushed series carry no staleness marker, so a killed leader's
        # final leader=1 sample would otherwise count for the full five-minute
        # lookback while its replacement already reports a fresh standby series
        # under the same identity. Live processes push every metric_interval
        # (60s by default), so three minutes always holds a live sample and
        # drops a dead one two export intervals before the 5m for-window ends.
        # Observed on the lab on 2026-09-06: a forced takeover held the summed
        # gauge at 2 for four minutes and split-brain Pending for as long. With
        # staleness and the for-window both at 5m a false alert needs only
        # evaluation jitter; the shorter lookback restores a real margin.
        alert(
            "ts2o-coordination-no-leader",
            "Coordination no leader",
            "sum by (coordination_lease_name, coordination_namespace) "
            "(last_over_time(tailscale2otel_coordination_leader_ratio[3m]))",
            "lt",
            1,
            "5m",
            "advisory",
            "Lease {{ $labels.coordination_lease_name }} has no leader",
            "The Kubernetes Lease {{ $labels.coordination_lease_name }} in namespace "
            "{{ $labels.coordination_namespace }} has summed to zero leaders for 5m. No replica "
            "is running the collector lifecycle, so no new telemetry is being collected. This is "
            "advisory and non-paging while operators establish a baseline for expected handover "
            "time. Inspect the Lease leadership panel for each contender's identity and current "
            "state, then check the Lease object, API-server latency, and the election timing. "
            "Absence stays OK: coordination.mode=kubernetes is optional, and ExporterDown covers "
            "the separate case where no exporter emits at all.",
            domain="observability",
            paused=False,
            policy="advisory",
            runbook="checkpoint-health",
            panel="Lease leadership",
        ),
        alert(
            "ts2o-coordination-split-brain",
            "Coordination split brain",
            "sum by (coordination_lease_name, coordination_namespace) "
            "(last_over_time(tailscale2otel_coordination_leader_ratio[3m]))",
            "gt",
            1,
            "5m",
            "advisory",
            "Lease {{ $labels.coordination_lease_name }} has multiple leaders",
            "The Kubernetes Lease {{ $labels.coordination_lease_name }} in namespace "
            "{{ $labels.coordination_namespace }} has more than one replica reporting leadership "
            "for 5m. Multiple active replicas can duplicate collection and double-count logs. This "
            "is advisory and non-paging while operators establish a baseline for expected handover "
            "time. Inspect the Lease leadership panel for the identities reporting leader, then "
            "check the Lease object, API-server latency, and the election timing. Absence stays OK: "
            "coordination.mode=kubernetes is optional.",
            domain="observability",
            paused=False,
            policy="advisory",
            runbook="checkpoint-health",
            panel="Lease leadership",
        ),
        # A promoted contender retains its old zero-valued standby state under
        # the synchronous Gauge's last-value aggregation. Sum across every
        # state PER IDENTITY before comparing with bool 0: an identity which has
        # ever reported leader is non-zero, while a current standby remains
        # wholly zero. The outer sum therefore counts genuine zero-only
        # contenders, rather than a leader's retained standby label.
        alert(
            "ts2o-coordination-no-standby",
            "Coordination no standby",
            "sum by (coordination_lease_name, coordination_namespace) "
            "(sum by (coordination_lease_name, coordination_namespace, coordination_identity) "
            "(last_over_time(tailscale2otel_coordination_leader_ratio[3m])) == bool 0)",
            "lt",
            1,
            "10m",
            "advisory",
            "Lease {{ $labels.coordination_lease_name }} has no standby",
            "The Kubernetes Lease {{ $labels.coordination_lease_name }} in namespace "
            "{{ $labels.coordination_namespace }} has no zero-only contender for 10m. It has no "
            "ready standby to take over if its leader fails, so availability now depends on a new "
            "pod being scheduled and winning the Lease. The 10m window intentionally tolerates the "
            "backend's stale samples after a standby disappears. This is advisory and non-paging "
            "while operators establish their rescheduling baseline. Inspect the Lease leadership "
            "panel, then check replica availability, scheduling, and the Lease object. Absence stays "
            "OK: coordination.mode=kubernetes is optional.",
            domain="observability",
            paused=False,
            policy="advisory",
            runbook="checkpoint-health",
            panel="Lease leadership",
        ),
        # Count only the completed incoming handovers emitted by the reusable
        # Lease observer. One controlled replacement is ordinary, and a second
        # transition can be recovery from that replacement; three within 15m
        # is repeated churn. Keeping the condition true for another 5m avoids
        # notifying on a brief burst which has already settled.
        alert(
            "ts2o-coordination-flapping",
            "Coordination flapping",
            "sum by (coordination_lease_name, coordination_namespace) "
            "(increase(tailscale2otel_coordination_handovers_total[15m]))",
            "gt",
            2,
            "5m",
            "advisory",
            "Lease {{ $labels.coordination_lease_name }} is handing over repeatedly",
            "The Kubernetes Lease {{ $labels.coordination_lease_name }} in namespace "
            "{{ $labels.coordination_namespace }} completed at least three leadership handovers "
            "within 15m and remained above that threshold for 5m. One controlled leader "
            "replacement plus one recovery transition remains quiet; a third transition is "
            "repeated churn, commonly caused by a renew deadline too tight for observed API-server "
            "latency. This is advisory and non-paging while operators establish a live baseline. "
            "Inspect the leadership-handover panel, Lease events, API-server latency, and the "
            "configured election timings. Absence stays OK because Kubernetes coordination is "
            "optional and a process restart emits an initial zero rather than a handover.",
            domain="observability",
            paused=False,
            policy="advisory",
            runbook="checkpoint-health",
            panel="Leadership handovers (last 15m)",
        ),
        # Three signals the health dashboard already panels and nothing watched.
        # All three are `optional`: each is gated on an opt-in subsystem, so
        # absence means "not configured" rather than a fault, while a datasource
        # error still has to surface as an error rather than as silence.
        alert(
            "ts2o-pull-gather-errors",
            "Pull endpoint gather errors",
            "sum (rate(tailscale2otel_metrics_scrape_gather_errors_total[10m]))",
            "gt",
            0,
            "15m",
            "advisory",
            "The Prometheus pull endpoint is dropping series from every scrape",
            "The /metrics handler runs with ContinueOnError (#103), so a registry Gather error "
            "returns HTTP 200 carrying the REMAINING series. The scrape looks healthy from the "
            "outside and some series are silently missing from every single one, which is why "
            "this needs its own rule rather than showing up as a scrape failure. The usual cause "
            "is a duplicate-series collision after pii_filter.tailnet_name removed the label that "
            "distinguished them. Absence stays OK: the pull endpoint is opt-in and most "
            "deployments export over OTLP only.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="exporter-internal-errors",
            panel="Pull-endpoint gather errors/s",
        ),
        alert(
            "ts2o-processor-queue-drops",
            "Processor queue drops",
            "sum by (signal, reason) (rate(tailscale2otel_processor_dropped_total[10m]))",
            "gt",
            0,
            "10m",
            "advisory",
            "{{ $labels.signal }} records are being dropped ({{ $labels.reason }})",
            "This app's own log/trace batch processor queue was full when records or spans were "
            "offered, so they were dropped before any export was attempted. Nothing downstream "
            "sees them and no export-failure rule fires, because the loss happens upstream of the "
            "exporter. Split by signal and reason on purpose: deliberate load-shedding and a "
            "saturated queue need different answers, and collapsing them would hide which one is "
            "happening. Fix by raising the processor's capacity or by accepting the shedding "
            "policy as intended. Absence stays OK.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="otlp-export-health",
            panel="Processor queue drops/s by signal & reason",
        ),
        alert(
            "ts2o-profiling-upload-failing",
            "Profile upload failing",
            "max (tailscale2otel_profiling_upload_consecutive_failures_ratio)",
            "gt",
            2,
            "15m",
            "advisory",
            "Pyroscope profile uploads have failed more than twice in a row",
            "The consecutive-failure streak is above two for 15m. This is a streak, not a rate: "
            "any successful upload resets it to zero, so a sustained non-zero value means the "
            "failures are current and consecutive rather than historical, and that is what makes "
            "a threshold this low safe. Continuous profiling is off for as long as it lasts while "
            "everything else about the exporter looks healthy. Check the server address, the "
            "profiles:write access-policy token a hosted target needs, TLS, and backend rate "
            "limiting. Absence stays OK: profiling is opt-in.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="profiling-upload-health",
            panel="Profile upload consecutive failures",
        ),
        # TLS certificate health (#316). Both are `optional`: a listener without
        # TLS emits nothing, and absence there means "not configured", not a
        # fault. A datasource error is still an error.
        alert(
            "ts2o-tls-cert-expiring",
            "TLS certificate expiring",
            "min by (component) (tailscale2otel_tls_cert_not_after_seconds - time())",
            "lt",
            1209600,
            "1h",
            "warning",
            "TLS certificate for {{ $labels.component }} expires within 14 days",
            "The certificate served by the {{ $labels.component }} listener expires in under 14 "
            "days. The exporter reloads a rotated certificate without a restart, so this normally "
            "means renewal is not reaching the configured path — or that reloads are failing, in "
            "which case tailscale2otel_tls_cert_reload_failures_total is also non-zero and is the "
            "thing to fix first. A relative cert path resolves against the CONFIG FILE's "
            "directory, not the working directory, which is a common way for an issuer to renew "
            "a file the exporter never reads.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="tls-certificate-rotation",
            panel="TLS certificate expiry countdown",
        ),
        alert(
            "ts2o-tls-cert-reload-failing",
            "TLS certificate reload failing",
            "sum by (component) (increase(tailscale2otel_tls_cert_reload_failures_total[1h]))",
            "gt",
            0,
            "30m",
            "warning",
            "TLS certificate reload failing for {{ $labels.component }}",
            "A certificate replacement for the {{ $labels.component }} listener could not be "
            "loaded, so the PREVIOUS certificate is still being served — deliberately, since a "
            "cert-manager or certbot writing cert and key non-atomically will be observed "
            "mid-write and reloading eagerly into a partial file would cause the outage this "
            "avoids. It is therefore not an outage now, but the fallback stops being safe once "
            "the current certificate nears expiry. The status page carries the last failure "
            "reason per listener.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="tls-certificate-rotation",
            panel="TLS certificate reload failures",
        ),
        alert(
            "ts2o-collector-scrape-failing",
            "Collector scrape failing",
            "min by (io_m7kni_exporter_collector_name) (tailscale2otel_scrape_success_ratio)",
            "lt",
            1,
            "15m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} scrape failing",
            "tailscale2otel_scrape_success_ratio == 0 for collector {{ $labels.io_m7kni_exporter_collector_name }} "
            "for 15m — its last scrape failed and has not recovered, so that collector's series are "
            'stale. Complements CollectorScrapeStale (timestamp-based). See the "Scrape success / '
            'duration / errors by collector" panels on the Exporter Health dashboard '
            "(uid tailscale2otel-health).",
            domain="observability",
            paused=False,
            policy="core",
            runbook="collector-scrape-health",
            panel="Scrape success by collector",
        ),
        # Partial per-entity failures do not fail the enclosing scrape. Preserve
        # tailnet ownership and use the worst subrequest type in each collector.
        alert(
            "ts2o-subrequest-coverage-incomplete",
            "Subrequest coverage incomplete",
            "min by (io_m7kni_exporter_collector_name, tailscale_tailnet) (tailscale2otel_subrequest_coverage_ratio)",
            "lt",
            1,
            "15m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} subrequest coverage incomplete for {{ $labels.tailscale_tailnet }}",
            "Per-entity subrequest coverage has stayed below 1 for collector "
            "{{ $labels.io_m7kni_exporter_collector_name }} on {{ $labels.tailscale_tailnet }} for 15m. "
            "The enclosing scrape can succeed while posture or invite data is incomplete. "
            "Check subrequest failures by type and availability state for permissions or API "
            "failures. Complete coverage is 1, including when no entities need a subrequest; "
            "the alert resolves when all subrequest types recover to 1. Optional collectors "
            "without subrequests produce no series and stay quiet.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="tailscale-api-health",
            panel="Subrequest coverage (last pass)",
        ),
        alert(
            "ts2o-collector-scrape-stale",
            "Collector scrape stale",
            "max by (io_m7kni_exporter_collector_name) (time() - tailscale2otel_scrape_last_timestamp_seconds)",
            "gt",
            3600,
            "10m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} has not completed a scrape recently",
            "time() - tailscale2otel_scrape_last_timestamp_seconds > 1h for collector "
            "{{ $labels.io_m7kni_exporter_collector_name }} — it is wedged (the success gauge can stay stale at 1), "
            "so that collector's series are not refreshing. Complements CollectorScrapeFailing.",
            domain="observability",
            paused=False,
            policy="core",
            runbook="collector-scrape-health",
            panel="Last scrape age",
        ),
        # The flapping half of collector scrape health. NOT redundant with
        # ts2o-collector-scrape-failing above: that rule reads the LAST scrape's
        # success gauge, so a collector alternating fail/succeed presents a `1`
        # to most evaluations and never sustains the 15m `for` — while half its
        # scrapes are being lost. Reads the duration histogram count with
        # error_type!="" (defined by .github/telemetry-names.md as the count of
        # failed collections) rather than io_m7kni_exporter_collector_errors_total,
        # which also counts non-fatal subrequest errors within successful scrapes.
        alert(
            "ts2o-collector-scrape-error-rate",
            "Collector scrape error rate high",
            "sum by (io_m7kni_exporter_collector_name) "
            '(rate(io_m7kni_exporter_collector_duration_seconds_count{tailscale2otel_provider!="",error_type!=""}[5m]))',
            "gt",
            0,
            "15m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} scrape errors elevated",
            'rate(io_m7kni_exporter_collector_duration_seconds_count{error_type!=""}[5m]) > 0 for collector '
            "{{ $labels.io_m7kni_exporter_collector_name }} for 15m — scrapes are failing. Distinct from "
            "ts2o-collector-scrape-failing, which reads the last-scrape success gauge and therefore "
            "goes quiet for a collector that fails and recovers on alternating scrapes; this one "
            "catches that flap while ignoring non-fatal subrequest errors. Break down by error_type on "
            '"Scrape errors/s by collector / type". '
            "Failed-scrape series are absent until the first failed scrape, so the policy is optional, not core.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="collector-scrape-health",
            panel="Scrape errors/s by collector / type",
        ),
        alert(
            "ts2o-metric-cardinality-capped",
            "Metric cardinality capped",
            'count(count by (__name__) ({otel_metric_overflow="true", __name__=~"tailscale.*"}))',
            "gt",
            0,
            "5m",
            "warning",
            "A tailscale2otel metric hit the per-metric series cap",
            "The backend is receiving SDK overflow points. The configured per-metric series cap "
            "folds excess series into otel_metric_overflow, so their individual values are no "
            "longer distinguishable. Inspect the affected families and their label values on the "
            "Cost & Cardinality tab.",
            domain="observability",
            paused=False,
            instant=True,
            policy="optional",
            runbook="cardinality-and-series-budget",
            panel="Overflowing families",
        ),
        alert(
            "ts2o-series-budget-high",
            "Series budget high",
            "max by (metric_name)(tailscale2otel_series_active) / on() group_left() "
            "max(tailscale2otel_series_limit)",
            "gt",
            0.8,
            "10m",
            "warning",
            "Busiest tailscale2otel metric approaching the per-metric series cap",
            "A metric family is using >80% of its per-metric series budget "
            "(series_active / series_limit > 0.8); MetricCardinalityCapped fires once it overflows.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="cardinality-and-series-budget",
            panel="Per-metric utilization (top-N)",
        ),
        # Keyed off the classified availability state, not the raw status code
        # (#420). The old rule fired critical on ANY 401 or 403 and declared "all
        # polling fails" — but a legitimate 403 is how upstream reports an optional
        # feature the tailnet does not have, so a tailnet simply lacking premium
        # flow logs paged someone. 401 (credential rejected) is the tailnet-wide
        # emergency; 403 (scope denied) is a real but narrower misconfiguration.
        # Grouped by collector+operation rather than a bare max() (#524). Until
        # #524 only 8 of 17 collectors recorded an availability state at all, so
        # a bare max() was reading a minority of the fleet and an alert that did
        # fire could not say WHICH endpoint was refused — leaving the operator to
        # go find it on the status page. Now that every collector reports, the
        # grouping is what makes the extra coverage actionable: one instance per
        # denied operation, each naming itself.
        alert(
            "ts2o-api-credential-rejected",
            "Tailscale API credential rejected",
            "max by (io_m7kni_exporter_collector_name, tailscale_api_operation) "
            '(tailscale2otel_api_availability_ratio{tailscale_api_state="credential_rejected"})',
            "gt",
            0,
            "10m",
            "critical",
            "Tailscale API returning 401 for {{ $labels.io_m7kni_exporter_collector_name }} "
            "({{ $labels.tailscale_api_operation }}) — the credential is invalid, expired or revoked",
            "The Tailscale API is rejecting the exporter's credential outright (HTTP 401) on "
            "{{ $labels.tailscale_api_operation }}, so polling fails tailnet-wide and every metric "
            "goes stale. Rotate or re-issue the OAuth client or API key. This is distinct from a "
            "scope denial — see ts2o-api-scope-denied.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="tailscale-api-health",
            panel="API requests/s by status & endpoint",
        ),
        alert(
            "ts2o-api-scope-denied",
            "Tailscale API operation denied by scope",
            "max by (io_m7kni_exporter_collector_name, tailscale_api_operation) "
            '(tailscale2otel_api_availability_ratio{tailscale_api_state="scope_denied"})',
            "gt",
            0,
            "30m",
            "warning",
            "{{ $labels.tailscale_api_operation }} is returning 403 — the credential lacks its scope",
            "The credential is valid but is being refused {{ $labels.tailscale_api_operation }} "
            "(HTTP 403), so the {{ $labels.io_m7kni_exporter_collector_name }} collector's signals are silently "
            "missing while everything else keeps working. Widen the OAuth scope or disable the "
            "collector. Note this is NOT the same as a feature the tailnet does not have — that "
            "reports as `disabled` and is expected, not alertable.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="tailscale-api-health",
            panel="API requests/s by status & endpoint",
        ),
        alert(
            "ts2o-api-rate-limited",
            "Tailscale API rate limited",
            'sum(rate(tailscale2otel_api_requests_total{http_response_status_code="429"}[10m]))',
            "gt",
            0,
            "10m",
            "warning",
            "Tailscale API returning 429 (rate limited)",
            "Sustained HTTP 429 from the Tailscale API — polling is being throttled. Increase poll "
            "intervals or reduce the number of enabled collectors.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="tailscale-api-health",
            panel="API 429 / retries",
        ),
        alert(
            "ts2o-api-server-errors",
            "Tailscale API server errors",
            'sum(rate(tailscale2otel_api_requests_total{http_response_status_code=~"5.."}[10m]))',
            "gt",
            0.05,
            "15m",
            "warning",
            "Tailscale API returning 5xx",
            "Sustained HTTP 5xx from the Tailscale API (>0.05/s) — Tailscale-side instability; the "
            "exporter retries but data may be delayed.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="tailscale-api-health",
            panel="API requests/s by status & endpoint",
        ),
        alert(
            "ts2o-api-retries-elevated",
            "Tailscale API retries elevated",
            "sum(rate(tailscale2otel_api_retries_total[10m]))",
            "gt",
            0.1,
            "15m",
            "warning",
            "Elevated Tailscale API retry rate",
            "Sustained API retry rate (>0.1/s) — flakiness/backoff against the Tailscale API. Break down "
            "by endpoint on the Exporter Diagnostics tab.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="tailscale-api-health",
            panel="API retries/s by endpoint",
        ),
        alert(
            "ts2o-checkpoint-persist-errors",
            "Checkpoint persist errors",
            "sum by (io_m7kni_exporter_collector_name) (rate(tailscale2otel_checkpoint_persist_errors_total[15m]))",
            "gt",
            0,
            "15m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} cannot persist its checkpoint",
            "rate(tailscale2otel_checkpoint_persist_errors_total) > 0 for {{ $labels.io_m7kni_exporter_collector_name }} "
            "— the scrape window succeeded but its high-water mark could not be saved, risking replay/"
            "duplicate emission on restart. Check the checkpoint file path/permissions.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="checkpoint-health",
            panel="Checkpoint persist errors/s",
        ),
        alert(
            "ts2o-component-errors",
            "Component errors",
            "sum by (component) (rate(tailscale2otel_component_errors_total[15m]))",
            "gt",
            0,
            "15m",
            "warning",
            "tailscale2otel component {{ $labels.component }} erroring",
            "A non-collector subsystem ({{ $labels.component }} — receivers, admin server, streaming "
            "auto-configure) is logging errors. See the Reliability row on the Exporter Diagnostics tab.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="exporter-internal-errors",
            panel="Component errors/s",
        ),
        alert(
            "ts2o-ingress-wal-permanent-loss",
            "Ingress permanently rejected data lost",
            "sum by (tailscale_tailnet, signal) ("
            "(increase(tailscale2otel_ingress_wal_permanent_drops_total[5m]) > 0) or "
            "((tailscale2otel_ingress_wal_permanent_drops_total > 0) unless "
            "tailscale2otel_ingress_wal_permanent_drops_total offset 5m))",
            "gt",
            0,
            "0s",
            "advisory",
            "Permanently rejected {{ $labels.signal }} work was dropped for {{ $labels.tailscale_tailnet }}",
            "A pinned metrics collection or durable log batch reached ingress_wal.max_permanent_rejections "
            "consecutive permanent HTTP 4xx rejections (excluding 401, 403, 408 and 429). The unit was "
            "deliberately lost and its member WAL obligations resolved so later work can proceed. "
            "This counts collections/batches, not entries or records. Check destination timestamp and "
            "payload acceptance constraints; this advisory never pages. A first positive observation "
            "with no five-minute prior sample also alerts, so a monitoring gap can re-raise this advisory.",
            domain="observability",
            paused=False,
            page=False,
            policy="advisory",
            runbook="ingest-receivers",
            panel="Ingress permanently rejected units lost",
        ),
        alert(
            "ts2o-ingress-wal-expired-entries",
            "Ingress WAL expired entries",
            "sum by (tailscale_tailnet, source, signal) ("
            "(increase(tailscale2otel_ingress_wal_expired_entries_total[5m]) > 0) or "
            "((tailscale2otel_ingress_wal_expired_entries_total > 0) unless "
            "tailscale2otel_ingress_wal_expired_entries_total offset 5m))",
            "gt",
            0,
            "0s",
            "advisory",
            "Expired {{ $labels.source }} WAL entries lost {{ $labels.signal }} work for {{ $labels.tailscale_tailnet }}",
            "Accepted ingress WAL entries were retired without replay on startup or promotion because "
            "they were older than ingress_wal.max_replay_age. This is explicit data loss, counted per "
            "entry by receiver source and signal, not successful delivery. Check replay age, backlog "
            "and standby duration. This advisory never pages. A first positive observation with no "
            "five-minute prior sample also alerts, so a monitoring gap can re-raise this advisory.",
            domain="observability",
            paused=False,
            page=False,
            policy="advisory",
            runbook="ingest-receivers",
            panel="Ingress permanently rejected units lost",
        ),
        alert(
            "ts2o-ingress-wal-near-capacity",
            "Ingress WAL near capacity",
            "max by (limit) ("
            'label_replace(tailscale2otel_ingress_wal_pending_entries_fill_ratio, "limit", "entries", "", "") or '
            'label_replace(tailscale2otel_ingress_wal_pending_size_fill_ratio, "limit", "bytes", "", "")'
            ")",
            "gt",
            0.8,
            "10m",
            "warning",
            "Ingress WAL {{ $labels.limit }} capacity is above 80%",
            "The ingress WAL is using more than 80% of its configured {{ $labels.limit }} capacity. "
            "At 100% the receiver fails closed with HTTP 503, so processing must catch up or the "
            "configured ingress_wal limit must be raised before new payloads are refused. This rule "
            "is inert when ingress WAL is disabled because both fill gauges are absent.",
            domain="observability",
            paused=False,
            # The rule retains one UID because the limit label already identifies
            # byte vs entry pressure. Link to the first capacity drill-down; the
            # adjacent entry panel carries the other limit-specific view.
            policy="optional",
            runbook="ingest-receivers",
            panel="Ingress WAL byte capacity fill",
        ),
        alert(
            "ts2o-dedup-set-saturated",
            "Dedup set saturated",
            "sum by (dedup_set) (rate(tailscale2otel_dedup_evictions_total[15m]))",
            "gt",
            0,
            "15m",
            "warning",
            "Cross-source dedup set {{ $labels.dedup_set }} is evicting",
            "Cross-source dedup set {{ $labels.dedup_set }} is evicting keys. NOTE: steady-state "
            "evictions are normal — dedup keys are effectively unique, so a full fixed-size set evicts "
            "one key per insert forever even in a healthy deployment. This rule ships PAUSED precisely "
            "because a raw evictions rate > 0 is not actionable on its own. The real overflow signal is "
            "evictions approaching the set's capacity within a single poll interval (overlap keys aged "
            "out before the next poll dedups against them → boundary double-counting); only enable this "
            "with a threshold tuned to your poll interval and set size.",
            domain="observability",
            paused=True,
            policy="advisory",
            runbook="exporter-internal-errors",
            panel="Dedup hits & evictions/s",
        ),
        alert(
            "ts2o-dedup-youngest-eviction",
            "Dedup eviction younger than overlap horizon",
            "max by (dedup_set) (tailscale2otel_dedup_youngest_eviction_age_seconds) / "
            "on (dedup_set) max by (dedup_set) (tailscale2otel_dedup_overlap_horizon_seconds)",
            "lt",
            1,
            "15m",
            "warning",
            "Dedup set {{ $labels.dedup_set }} evicted a key younger than the overlap horizon",
            "The youngest key evicted from dedup set {{ $labels.dedup_set }} was retained for less "
            "than that set's exported configured overlap horizon. Boundary duplicates can therefore be "
            "re-admitted and counted twice. Raise that collector's dedup_capacity or reduce its "
            "configured overlap. The age gauge reports the smallest capacity-eviction residency age "
            "observed since the previous self-observability reporting interval and is absent during "
            "intervals with no capacity eviction, allowing the rule to resolve when pressure stops. "
            "Confirm the set is genuinely under pressure before changing any capacity. The horizon is "
            "a POLL-path quantity and is not exported "
            "at all for a stream- or objectstore-fed collector, so on those paths this rule has no "
            "denominator and never fires.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="exporter-internal-errors",
            panel="Youngest dedup eviction age & overlap horizon",
        ),
        alert(
            "ts2o-enrich-cache-stale",
            "Enrichment cache stale",
            "max(tailscale2otel_enrich_cache_age_seconds)",
            "gt",
            3600,
            "15m",
            "warning",
            "Device-enrichment cache is stale",
            "The IP/nodeID->name enrichment cache has not refreshed in over 1h — flow/audit name "
            "resolution is degrading to unknown/external. The devices collector populates this cache; "
            "check it is enabled and scraping.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="enrichment-and-discovery",
            panel="Enrich cache age",
        ),
        alert(
            "ts2o-nodemetrics-discovery-failing",
            "Node-metrics discovery failing",
            "max(tailscale2otel_nodemetrics_discovery_success_ratio)",
            "lt",
            1,
            "10m",
            "warning",
            "Node-metrics dynamic discovery is failing",
            "tailscale2otel_nodemetrics_discovery_success_ratio < 1 — the last dynamic target-discovery "
            "refresh failed, so the node-metrics target list is stale. (Absent when discovery is "
            "disabled => this never fires.)",
            domain="infra",
            paused=True,
            policy="optional",
            runbook="enrichment-and-discovery",
            panel="Discovery OK",
        ),
        alert(
            "ts2o-admin-auth-rejections-high",
            "Admin auth rejections high",
            "sum(rate(tailscale2otel_admin_auth_rejected_total[10m]))",
            "gt",
            0.2,
            "10m",
            "info",
            "Elevated admin auth rejections",
            "Sustained admin HTTP auth rejections (>0.2/s) on the status page / pprof endpoint — possible "
            "probing or a misconfigured admin token.",
            domain="observability",
            paused=True,
            policy="advisory",
            runbook="exporter-internal-errors",
            panel="Admin auth rejected/s",
        ),
        alert(
            "ts2o-heap-near-memory-limit",
            "Heap near Go memory limit",
            "tailscale2otel_runtime_memory_heap_alloc_bytes / "
            "(tailscale2otel_runtime_memory_limit_bytes > 0)",
            "gt",
            0.9,
            "10m",
            "warning",
            "Go heap is near its effective memory limit",
            "Allocated heap has exceeded 90% of the effective Go soft memory limit for 10 minutes. "
            "The comparison pairs heap and limit from the same process; unlimited (-1), zero and "
            "missing limits do not alert. Go-managed non-heap memory also consumes the limit. "
            "Inspect heap retention and ingestion backlog before adjusting GOMEMLIMIT or container memory.",
            # Filtering a changed limit out of a range leaves its old ratio in
            # the frame; Reduce(last) would keep it until the range expires.
            # Query only the current evaluation so unlimited/zero clears it.
            domain="observability",
            paused=False,
            instant=True,
            policy="optional",
            runbook="exporter-internal-errors",
            panel="Heap vs Go memory limit",
        ),
        alert(
            "ts2o-gc-cpu-fraction-high",
            "GC CPU fraction high",
            "max(tailscale2otel_runtime_gc_cpu_fraction_ratio)",
            "gt",
            0.25,
            "15m",
            "info",
            "Go GC using a high CPU fraction",
            "runtime gc.cpu_fraction > 0.25 — GC is taking a large share of CPU. Note: this exporter is "
            "near-idle, so the fraction can be high against a tiny absolute; check absolute CPU first.",
            domain="observability",
            paused=True,
            policy="advisory",
            runbook="exporter-internal-errors",
            panel="GC CPU fraction",
        ),
        # --- Task 2.2: new self-obs alerts (C2/C3/C9) ---
        alert(
            "ts2o-export-latency-high",
            "Export latency high",
            "histogram_quantile(0.99, sum by (le, signal) "
            "(rate(tailscale2otel_export_duration_seconds_bucket[10m])))",
            "gt",
            2,
            "10m",
            "warning",
            "OTLP export p99 latency is high",
            "p99 OTLP export duration > 2s for a signal — the backend is slow or unreachable, so exports "
            "are backing up. Break down by signal on the Exporter Diagnostics tab.",
            domain="observability",
            paused=True,
            policy="core",
            runbook="otlp-export-health",
            panel="Export latency p50/p95/p99 by signal",
        ),
        alert(
            "ts2o-export-failures",
            "Export failures",
            'sum by (outcome) (rate(tailscale2otel_export_duration_seconds_count{outcome="failure"}[10m]))',
            "gt",
            0,
            "10m",
            "warning",
            "OTLP exports are failing",
            "rate of failed OTLP export attempts > 0 — datapoints/logs are not reaching the backend. "
            "Complements export.failures; check OTLP endpoint/credentials.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="otlp-export-health",
            panel="Export failures/s by type",
        ),
        # The SDK-handler half of export health, restored from the deleted
        # datasource-managed OTLPExportFailures. ts2o-export-failures above reads
        # the export DECORATORS (export.duration{outcome="failure"}, keyed by
        # signal); this reads tailscale2otel.export.failures, incremented from
        # the OTEL global error handler, so it also sees failures that never came
        # from a decorated Export() call and classifies them by error_type
        # (timeout vs export) rather than by signal. selfobs.go is written
        # against the assumption that alerts watch THIS counter. Neither is a
        # superset of the other, so this is an addition, not a widening.
        alert(
            "ts2o-otlp-export-failures",
            "OTLP export failures",
            "sum by (error_type) (rate(tailscale2otel_export_failures_total[10m]))",
            "gt",
            0,
            "15m",
            "warning",
            "tailscale2otel OTLP export failures ({{ $labels.error_type }})",
            "rate(tailscale2otel_export_failures_total[10m]) > 0 for 15m — the exporter is failing "
            "to push OTLP to the collector/backend (error_type {{ $labels.error_type }}: `timeout` "
            "is a deadline, `export` is everything else), so metrics and logs are being lost in "
            "transit. This counter is fed by the OTEL SDK's global error handler, which deliberately "
            "does NOT count ErrInstrumentName (nothing is dropped there). Ships ENABLED: silent "
            "telemetry loss has no other symptom, and the counter is absent until the first failure, "
            "so a healthy deployment never sees it.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="otlp-export-health",
            panel="Export failures/s",
        ),
        alert(
            "ts2o-scrape-staleness-high",
            "Scrape staleness high",
            "max by (io_m7kni_exporter_collector_name) ("
            '(time() - io_m7kni_exporter_collector_last_success_timestamp_seconds{tailscale2otel_provider!=""}) '
            "or tailscale2otel_scrape_staleness_seconds)",
            "gt",
            1800,
            "10m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} scrape data is stale",
            "Time since the last successful scrape > 30m for {{ $labels.io_m7kni_exporter_collector_name }} "
            "(time() - io_m7kni_exporter_collector_last_success_timestamp_seconds, falling back to "
            "tailscale2otel_scrape_staleness_seconds before the first success) — its series have not "
            "refreshed recently, including when a scrape is stuck. Friendlier framing of CollectorScrapeStale.",
            domain="observability",
            paused=True,
            policy="core",
            runbook="collector-scrape-health",
            panel="Scrape staleness",
        ),
        alert(
            "ts2o-scrape-budget-overrun",
            "Scrape budget overrun",
            "max by (io_m7kni_exporter_collector_name) (tailscale2otel_scrape_budget_ratio)",
            "gt",
            1,
            "15m",
            "warning",
            "Collector {{ $labels.io_m7kni_exporter_collector_name }} is exceeding its scrape budget",
            "tailscale2otel_scrape_budget_ratio > 1 for {{ $labels.io_m7kni_exporter_collector_name }} — the scrape is "
            "taking longer than its interval, so it cannot keep up. Increase the interval or reduce work.",
            domain="observability",
            paused=True,
            policy="core",
            runbook="collector-scrape-health",
            panel="Scrape budget used",
        ),
        alert(
            "ts2o-config-warnings",
            "Config warnings present",
            "max(tailscale2otel_config_warnings_ratio)",
            "gt",
            1,
            "15m",
            "info",
            "tailscale2otel has configuration warnings",
            "tailscale2otel_config_warnings_ratio > 1 — the loaded config produced more than one advisory "
            "warning (e.g. API-key auth, poll+stream overlap). The metric is a count, and one "
            "standing warning is tolerated because a known, acknowledged warning (a deliberate "
            "metrics_mode=both on one deployment) would otherwise fire forever; a second, new "
            "warning after a config change still fires. Review startup logs / the Warnings() output.",
            domain="observability",
            paused=False,
            policy="core",
            runbook="exporter-config-health",
            panel="Config warnings",
        ),
        alert(
            "ts2o-config-invalid",
            "Config invalid",
            "max(tailscale2otel_config_valid_ratio)",
            "lt",
            1,
            "10m",
            "critical",
            "tailscale2otel config is invalid",
            "tailscale2otel_config_valid_ratio < 1 — the running config failed validation. This normally "
            "fails startup, so seeing it at runtime is rare and serious; inspect the config. Ships "
            "ENABLED: an invalid config is unambiguous, needs no site-specific threshold, and the "
            "signal is emitted by any running exporter — there is no deployment where this firing is "
            "not worth knowing about. 10m rather than 5m because config validity is only observable "
            "while the exporter is reachable, so this rule trips on a network outage between a "
            "healthy exporter and the stack — a firewall reboot takes 10-15 minutes. Nothing is lost "
            "by waiting: a config invalid at runtime has already been invalid since startup.",
            domain="observability",
            paused=False,
            policy="core",
            runbook="exporter-config-health",
            panel="Config valid",
        ),
        # Idle persistent stores checkpoint on the default hourly sweep. Allow
        # two hours plus a 15m hold, and keep the oldest replica per tailnet.
        # Memory stores and stores before their first checkpoint emit no series.
        alert(
            "ts2o-flow-store-checkpoint-stale",
            "Flow store checkpoint stale",
            "time() - min by (tailscale_tailnet) "
            "(tailscale2otel_flow_store_last_checkpoint_timestamp_seconds > 0)",
            "gt",
            7200,
            "15m",
            "warning",
            "Persistent flow-store checkpoint is stale for {{ $labels.tailscale_tailnet }}",
            "The persistent flow store has not completed a SQLite WAL checkpoint for over "
            "two hours, sustained for 15m. A stuck checkpoint can grow the write-ahead journal. "
            "Check flow-store errors, disk space, and long-running SQLite readers. The default "
            "idle maintenance cadence is hourly; tune the threshold if using a longer sweep "
            "interval. Absence is OK for memory stores and before the first checkpoint.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="flow-data-pipeline",
        ),
        alert(
            "ts2o-checkpoint-stalled",
            "Checkpoint persist stalled",
            "max(tailscale2otel_checkpoint_persist_age_seconds)",
            "gt",
            1800,
            "15m",
            "warning",
            "Checkpoint has not been persisted recently",
            "tailscale2otel_checkpoint_persist_age_seconds > 30m — the high-water-mark checkpoint is not "
            "being saved, risking replay/duplicate emission on restart. Check the checkpoint store.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="checkpoint-health",
            panel="Checkpoint persist age",
        ),
        alert(
            "ts2o-export-volume-high",
            "Export volume high",
            "rate(tailscale2otel_export_datapoints_total[10m])",
            "gt",
            5000,
            "15m",
            "info",
            "Exported datapoint rate is high",
            "Exported datapoints/s exceed the configured budget (default 5000/s here) — an ingest-cost "
            "signal. Tune this threshold to your Grafana Cloud plan; lower flow cardinality if needed.",
            domain="observability",
            paused=True,
            policy="advisory",
            runbook="cardinality-and-series-budget",
            panel="Ingest vs export cost (per minute)",
        ),
        alert(
            "ts2o-exporter-update-available",
            "Exporter update available",
            "max(tailscale2otel_update_available_ratio)",
            "gt",
            0,
            "1h",
            "info",
            "A tailscale2otel exporter update is available",
            "tailscale2otel_update_available_ratio > 0 — a newer tailscale2otel release is available. "
            "Informational; absent on dev builds.",
            domain="observability",
            paused=True,
            policy="advisory",
            runbook="exporter-config-health",
            panel="Exporter update available",
        ),
        # --- #404: client-side rate-limiter saturation -------------------------
        # Distinct from ts2o-api-rate-limited (server-side HTTP 429) and from
        # ts2o-export-latency-high (upstream API/network). This one says the
        # exporter is throttling ITSELF: the poller is asking for more than its
        # own configured rate allows, so the fix is an interval or a limiter
        # setting, not anything on Tailscale's side. The histogram only observes
        # requests that actually waited — a request delayed zero seconds is never
        # recorded — so the series is absent on an untuned deployment and this is
        # `advisory`: neither absence nor a transient query error is actionable at
        # this severity.
        alert(
            "ts2o-api-rate-limit-wait-high",
            "API rate-limiter wait high",
            "histogram_quantile(0.95, sum by (le) "
            "(rate(tailscale2otel_api_rate_limit_wait_seconds_bucket[10m])))",
            "gt",
            5,
            "30m",
            "warning",
            "API requests are waiting on the client-side rate limiter",
            "p95 client-side rate-limiter wait is over 5s for 30m — the exporter is blocking its own "
            "Tailscale API requests before they reach the wire. This is NOT upstream latency (that is "
            "tailscale2otel_api_duration_seconds) and NOT a server-side 429 (that is "
            "ts2o-api-rate-limited): it means the configured collector intervals are asking for more "
            "requests than the configured rate limit allows, so collectors run late. THE 5s THRESHOLD "
            'IS A PLACEHOLDER — take a baseline from the "Rate-limiter wait p50/p95/p99 by endpoint" '
            "panel over a representative week and set it above your own normal, because a healthy busy "
            "tailnet legitimately waits. Fix by lengthening the intervals of the endpoints at the top "
            "of that panel, or by raising the limit if the tailnet's own quota allows.",
            domain="observability",
            paused=True,
            policy="advisory",
            runbook="tailscale-api-health",
            panel="Rate-limiter wait p50/p95/p99 by endpoint",
        ),
        # --- #398: multi-window SLO burn-rate alerts ----------------------------
        # These query the tailscale2otel:sli_*:ratio RECORDED metrics, which ship
        # enabled for exactly that reason. Availability and freshness are `core`:
        # their SLIs are emitted by any running exporter, so absence is genuinely
        # abnormal and must surface as NoData rather than as silence. Delivery is
        # `optional` because export.duration is legitimately absent under the
        # stdout exporter or an idle pipeline.
        #
        # No panel= on these four: they burn against a recorded ratio over hours,
        # and there is no single panel that shows a burn rate. The runbook names
        # the panels to read instead.
        alert(
            "ts2o-slo-availability-fast-burn",
            "SLO availability fast burn",
            _burn("tailscale2otel:sli_availability:ratio", "5m", "1h", 0.0144),
            "gt",
            0,
            "2m",
            "critical",
            "Exporter availability is burning its error budget 14.4x too fast",
            "Both the 5m and the 1h window show availability error above 14.4x the 99.9% budget "
            "burn rate, which exhausts a 30-day budget in about two days. Requiring BOTH windows is "
            "what stops a single restart from paging. This is the exporter itself being down or "
            "flapping — it says nothing about the tailnet's health or the backend's. Depends on the "
            "tailscale2otel:sli_availability:ratio recording rule: if that is paused this alert has "
            "no series and cannot fire.",
            domain="observability",
            paused=True,
            policy="core",
            runbook="slo-burn-rate",
        ),
        alert(
            "ts2o-slo-availability-slow-burn",
            "SLO availability slow burn",
            _burn("tailscale2otel:sli_availability:ratio", "30m", "6h", 0.006),
            "gt",
            0,
            "15m",
            "warning",
            "Exporter availability is burning its error budget 6x too fast",
            "The slower companion to the fast-burn rule: 6x the 99.9% budget burn rate sustained "
            "across both a 30m and a 6h window. It catches a persistent low-grade problem — repeated "
            "short restarts, an OOM loop — that never breaches the fast threshold but still spends "
            "the month's budget. Lower severity on purpose: there is time to act.",
            domain="observability",
            paused=True,
            policy="core",
            runbook="slo-burn-rate",
        ),
        alert(
            "ts2o-slo-freshness-fast-burn",
            "SLO freshness fast burn",
            _burn("tailscale2otel:sli_freshness:ratio", "5m", "1h", 0.144),
            "gt",
            0,
            "5m",
            "warning",
            "Collector freshness is burning its error budget 14.4x too fast",
            "Collectors are failing their scrapes fast enough to burn the 99% freshness budget at "
            "14.4x. The exporter is RUNNING — this is collection failing, so look at the Tailscale "
            "API and at which collector is red rather than at the process. Distinct from "
            "availability on purpose: a healthy process that collects nothing is still an outage, "
            "and a blended SLO would hide it.",
            domain="observability",
            paused=True,
            policy="core",
            runbook="slo-burn-rate",
        ),
        alert(
            "ts2o-slo-delivery-fast-burn",
            "SLO delivery fast burn",
            _burn("tailscale2otel:sli_delivery:ratio", "5m", "1h", 0.144),
            "gt",
            0,
            "5m",
            "warning",
            "OTLP delivery is burning its error budget 14.4x too fast",
            "THIS IS A BACKEND FAULT, NOT A TAILNET FAULT. The OTLP endpoint is rejecting or timing "
            "out exports at 14.4x the 99% budget burn rate. The exporter is healthy and the tailnet "
            "is healthy — nothing is wrong with Tailscale, and this must NOT be routed to tailnet "
            "owners. Check the backend's own status, the endpoint URL and the auth credential. "
            "Keeping this separate from availability is the whole reason there are three SLIs: a "
            "single blended one would report a Grafana Cloud outage as an exporter failure. "
            "`optional` policy because export.duration is legitimately absent under the stdout "
            "exporter or an idle pipeline.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="slo-burn-rate",
        ),
    ]

    security = [
        alert(
            "ts2o-tailnet-lock-errors",
            "Tailnet-lock errors",
            "max(tailscale_tailnet_lock_errors_ratio)",
            "gt",
            0,
            "10m",
            "warning",
            "Devices have tailnet-lock errors",
            "tailscale_tailnet_lock_errors_ratio > 0 — one or more devices have a non-empty tailnet-lock "
            "error (e.g. an unsigned node); a signing node must sign the affected keys. See the Tailnet "
            "lock row on Risk & ACL.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="tailnet-lock",
            panel="Nodes with tailnet-lock errors",
        ),
        alert(
            "ts2o-audit-config-change-warn",
            "Audit config change (WARN)",
            'sum(count_over_time({service_name="tailscale2otel"} | event_name=`tailscale.config.audit` '
            "| severity_text=`WARN` [10m]))",
            "gt",
            0,
            "5m",
            "warning",
            "Configuration-audit event carried an error",
            "A tailscale.config.audit log was emitted at WARN (the change carried an error) in the last "
            "10m. Inspect the Configuration audit row on Audit Trail.",
            ds=LOKI,
            domain="security",
            paused=False,
            policy="optional",
            runbook="audit-events",
            panel="Failed changes — WARN (range)",
        ),
        alert(
            "ts2o-device-key-expiring-critical",
            "Tagged device key expiring (<48h)",
            "max by (host_name, host_id, tailscale_user, tailscale_tags) "
            '(tailscale_device_key_expiry_seconds{tailscale_tags!=""}) - time()',
            "within_range",
            [0, 172800],
            "1h",
            "critical",
            "Tagged device node key for {{ $labels.host_name }} expires in <48h",
            "The Tailscale node key for the TAGGED device {{ $labels.host_name }} "
            "(tags {{ $labels.tailscale_tags }}) expires within 48h. When it expires the device drops "
            "off the tailnet until re-authed, and a tagged node is typically headless/unattended — "
            "nobody is sitting in front of it to answer the client's reauth prompt, so this needs a "
            "human to go and re-auth it. Deliberately restricted to tagged devices: Tailscale disables "
            "key expiry on tagged devices by default, so a tagged device with a live expiry has had it "
            "re-enabled explicitly and is a real impending outage. UNTAGGED (user-owned) devices are "
            "excluded on purpose — there the Tailscale client warns the signed-in user and the fix is "
            "an interactive browser reauth, which is routine rather than pageable; they are covered by "
            "the warning-tier DeviceKeysExpiring7d instead. Note the underlying gauge is only emitted "
            "for devices WITHOUT key expiry disabled, so devices in the normal tagged default state "
            "never produce a series at all.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="credential-expiry",
            panel="Device key expiry (time until)",
        ),
        alert(
            "ts2o-auth-key-expiring-critical",
            "Auth/API key expiring (<48h)",
            "max by (tailscale_key_id, tailscale_key_type, tailscale_key_description) "
            '(tailscale_key_expiry_seconds{tailscale_key_auth_kind!="onetime"}) - time()',
            "within_range",
            [0, 172800],
            "1h",
            "critical",
            "Auth/API key {{ $labels.tailscale_key_id }} expires in <48h",
            "Tailscale key {{ $labels.tailscale_key_id }} ({{ $labels.tailscale_key_type }}) expires "
            "within 48h — rotate it before automation/devices using it lose access. Critical tier on top "
            "of the 7-day AuthKeyExpiringSoon warning. One-time keys are excluded: a device that joined "
            "with one does not need it again, so its expiry breaks nothing.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="credential-expiry",
            panel="Key expiry (time until)",
        ),
        alert(
            "ts2o-posture-autoupdate-low",
            "Posture: auto-update coverage low",
            # Default only the numerator so an absent eligible fleet stays absent.
            "(count(max by (host_id) ("
            + _AUTOUPDATE_ELIGIBLE.format(sel='auto_update="true", ')
            + ")) or vector(0)) / "
            "clamp_min(count(max by (host_id) (" + _AUTOUPDATE_ELIGIBLE.format(sel="") + ")), 1)",
            "lt",
            0.8,
            "1h",
            "warning",
            "Fleet auto-update coverage below 80%",
            "Fewer than 80% of AUTO-UPDATE-ELIGIBLE devices report Tailscale client auto-update "
            "enabled. Eligible is limited to desktop/user OS devices (os macos or windows): headless "
            "linux, FreeBSD and container devices update by image or package, and a device that "
            "reports no OS is not counted. Within that, it excludes Kubernetes-operator proxies (any "
            "device tagged tag:k8s*) and devices carrying an AUTOUPDATE_EXEMPT_TAGS tag "
            "(containerised sidecars, Arch PiKVMs), where the client auto-update toggle does not apply and which "
            "would otherwise pin the ratio low permanently. A device with no tag evidence "
            "(no tailscale_device_online_ratio series) stays counted. Gated by collect_posture; "
            "absent => not firing.",
            domain="security",
            hygiene=True,
            paused=False,
            policy="optional",
            runbook="device-posture-coverage",
            panel="Client posture population",
        ),
        alert(
            "ts2o-posture-encryption-low",
            "Posture: state-encryption coverage low",
            '(count(max by (host_id) (tailscale_device_posture_ratio{encrypted="true"})) or vector(0)) / '
            "clamp_min(count(max by (host_id) (tailscale_device_posture_ratio)), 1)",
            "lt",
            0.8,
            "1h",
            "warning",
            "Fleet state-encryption coverage below 80%",
            "Fewer than 80% of devices report an encrypted local state store. Gated by collect_posture.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="optional",
            runbook="device-posture-coverage",
            panel="Client posture population",
        ),
        alert(
            "ts2o-devices-needing-update",
            "Many devices need updates",
            "count(max by (host_id) (tailscale_device_update_available_ratio) == 1)",
            "gt",
            5,
            "30m",
            "info",
            "More than 5 devices have a client update available",
            "count(tailscale_device_update_available_ratio == 1) > 5 — several clients are behind on the "
            "Tailscale client. Informational; surfaces fleet update drift.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="advisory",
            runbook="fleet-version-hygiene",
            panel="Devices needing update",
        ),
        alert(
            "ts2o-contact-unverified",
            "Tailnet contact unverified",
            "max(tailscale_contact_needs_verification_ratio)",
            "gt",
            0,
            "30m",
            "warning",
            "A tailnet contact needs verification",
            "tailscale_contact_needs_verification_ratio > 0 — a tailnet contact (account/support/security) "
            "is unverified, so Tailscale security notifications to it may not be delivered. Verify it in "
            "the admin console.",
            domain="security",
            hygiene=True,
            paused=False,
            policy="optional",
            runbook="tailnet-settings-drift",
            panel="Contact needs verification",
        ),
        # --- Task 2.3: fleet-hygiene (security) ---
        # --- WU12b: version skew ---
        alert(
            "ts2o-device-version-skew-high",
            "Devices far behind latest version",
            "max(tailscale_device_version_skew_ratio)",
            "gt",
            3,
            "1h",
            "info",
            "At least one device is >3 minor versions behind the fleet latest",
            "at least one device is >3 minor versions behind the fleet latest.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="advisory",
            runbook="fleet-version-hygiene",
            panel="Most-behind devices (top-N)",
        ),
        alert(
            "ts2o-devices-outdated",
            "Many devices outdated",
            "max(tailscale_devices_outdated_ratio)",
            "gt",
            5,
            "1h",
            "info",
            "More than 5 devices are running an outdated client",
            "tailscale_devices_outdated_ratio > 5 — several clients are N+ minor versions behind the "
            "latest. Informational fleet hygiene; surfaces update drift.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="advisory",
            runbook="fleet-version-hygiene",
            panel="Outdated (≥N behind)",
        ),
        alert(
            "ts2o-device-keys-expiring-7d",
            "Device keys expiring (<7d)",
            "count((max by (host_id) (tailscale_device_key_expiry_seconds) - time() < 7*86400) and "
            "(max by (host_id) (tailscale_device_key_expiry_seconds) - time() > 0))",
            "gt",
            0,
            "1h",
            "warning",
            "Device node keys are expiring within 7 days",
            "One or more device node keys expire within 7 days (and are not already expired) — they will "
            "drop off the tailnet until re-authed. Computed from the per-device key-expiry gauge "
            "(expiry - now within (0, 7d]), so it clears after a key is rotated. Mirrors the "
            "ts2o-rec-keys-expiring-7d recording rule (NOT the cumulative key-expiry histogram buckets, "
            "which only grow and latch). Counts BOTH tagged and untagged devices — this is the only "
            "tier that covers untagged (user-owned) devices, whose reauth is an interactive prompt to "
            "the signed-in user and so is deliberately not pageable; the critical 48h tier "
            "(ts2o-device-key-expiring-critical) is restricted to tagged devices.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="credential-expiry",
            panel="Devices by days-to-expiry bucket",
        ),
        alert(
            "ts2o-device-posture-impacting",
            "Devices failing impacting postures",
            'max by (tailscale_tailnet, tailscale2otel_provider, tailscale_posture_name) (tailscale_devices_posture_failed_ratio{tailscale_posture_impacting="true", tailscale_posture_name!="posture:ts2o-probe-linux"})',
            "gt",
            0,
            "15m",
            "warning",
            "Devices fail impacting posture {{ $labels.tailscale_posture_name }}",
            "One or more devices have failed a server-evaluated impacting posture for 15 minutes. "
            "Inspect assertion change logs and repair the failing device posture. "
            "The rollup is available with per-device metrics disabled; absent when no posture verdicts are reported. "
            "Posture names are capped at 50 per poll. The posture:ts2o-probe-linux probe posture is "
            "excluded: it is always-true by design and exists to prove evaluation works, so a device "
            "that reports no OS fails it without anything being wrong.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="device-posture-coverage",
            panel="Devices failing impacting postures",
        ),
        alert(
            "ts2o-device-attribute-expiring-14d",
            "Device posture attribute expiring (<14d)",
            "count((max by (host_id, attribute) (tailscale_device_attribute_expiry_seconds) - time() < 14*86400) and "
            "(max by (host_id, attribute) (tailscale_device_attribute_expiry_seconds) - time() > 0))",
            "gt",
            0,
            "1h",
            "warning",
            "Device posture attributes are expiring within 14 days",
            "One or more device posture attributes (set with an expiry, e.g. a custom: namespace "
            "attribute) expire within 14 days (and are not already expired) — an expired attribute "
            "silently breaks posture-based ACLs. Matches the tailscale.device.attribute.expiring WARN "
            "log lead. Computed from the per-device-attribute expiry gauge (expiry - now within "
            "(0, 14d]), so it clears once the attribute is refreshed. Gated by collect_posture and "
            "attribute_namespaces; absent when no attribute carries an expiry.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="credential-expiry",
            panel="Posture attribute expiry — time remaining",
        ),
        alert(
            "ts2o-auth-keys-expiring-7d",
            "Auth/API keys expiring (<7d)",
            'count((max by (tailscale_key_id) (tailscale_key_expiry_seconds{tailscale_key_auth_kind!="onetime"}) - time() < 7*86400) and '
            '(max by (tailscale_key_id) (tailscale_key_expiry_seconds{tailscale_key_auth_kind!="onetime"}) - time() > 0))',
            "gt",
            0,
            "1h",
            "warning",
            "Auth/API keys are expiring within 7 days",
            "One or more auth/API keys expire within 7 days (and are not already expired) — rotate them "
            "before automation/devices using them lose access. Computed from the per-key expiry gauge "
            "(expiry - now within (0, 7d]), so it clears after a key is rotated. One-time keys are excluded, "
            "because their expiry breaks nothing once used. Warning tier below "
            "ts2o-auth-key-expiring-critical (48h) — the Grafana-managed equivalent of the "
            "datasource-managed AuthKeyExpiringSoon rule.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="credential-expiry",
            panel="API/auth keys ≤7d",
        ),
        # --- Task 2.4: security/governance (B1/B2/B7/A1/A2) ---
        alert(
            "ts2o-acl-unrestricted",
            "Unrestricted ACL rules present",
            "sum(tailscale_acl_unrestricted_rules_ratio)",
            "gt",
            0,
            "15m",
            "warning",
            "The tailnet policy has unrestricted (wide-open) rules",
            "sum(tailscale_acl_unrestricted_rules_ratio) > 0 — one or more ACL grants/rules are "
            "unrestricted (e.g. * to *). Review the ACL risk indicators on Risk & ACL.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="acl-policy-hygiene",
            panel="Unrestricted ACL rules",
        ),
        alert(
            "ts2o-acl-autoapprove-exit",
            "ACL auto-approves exit nodes",
            'sum(tailscale_acl_autoapprovers_ratio{tailscale_acl_autoapprover_kind="exit_node"})',
            "gt",
            0,
            "15m",
            "warning",
            "The tailnet policy auto-approves exit nodes",
            "An ACL autoApprovers stanza auto-approves exit nodes — new exit nodes go live without manual "
            "review. Confirm this is intended.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="acl-policy-hygiene",
            panel="Auto-approvers by kind",
        ),
        alert(
            "ts2o-secret-scanner-fired",
            "Secret scanner fired",
            'sum(rate(tailscale_config_audit_changes_total{tailscale_actor_type="SECRET_SCANNER"}[15m]))',
            "gt",
            0,
            "0m",
            "critical",
            "Tailscale secret scanner detected an exposed credential",
            "An audit change was attributed to the SECRET_SCANNER actor — Tailscale's secret scanner "
            "acted on a leaked credential (e.g. revoked an exposed key). Investigate immediately.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="audit-events",
            panel="Changes by actor type",
        ),
        alert(
            "ts2o-tailnet-lock-disabled",
            "Tailnet lock disabled",
            'sum(rate(tailscale_config_audit_changes_total{tailscale_audit_change="tailnet_lock", '
            'tailscale_audit_action="DISABLE"}[15m]))',
            "gt",
            0,
            "0m",
            "critical",
            "Tailnet lock was disabled",
            "An audit event disabled tailnet lock — node-key signing enforcement is off, weakening the "
            "tailnet's trust model. Confirm this was an authorized change.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="tailnet-lock",
            panel="Security/lifecycle changes/s",
        ),
        alert(
            "ts2o-user-role-escalation",
            "User role change",
            'sum(rate(tailscale_config_audit_changes_total{tailscale_audit_change="user_role"}[15m]))',
            "gt",
            0,
            "5m",
            "warning",
            "A user role was changed",
            "An audit event changed a user's role (e.g. member -> admin/owner) — a privilege change worth "
            "reviewing. Break down by actor on Audit Trail.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="audit-events",
            panel="Top $topn actors over time",
        ),
        alert(
            "ts2o-acl-peer-added",
            "External tailnet added",
            'max by (tailscale_tailnet, tailscale2otel_provider) (tailscale_acl_sharing_ratio{tailscale_acl_sharing_kind="peers_added"})',
            "gt",
            0,
            "0s",
            "info",
            "A new external tailnet appeared in the local policy",
            "Check the externalTailnets policy diff and review grants with external sources. "
            "A replacement also adds a peer. Both administrators must opt in for access to take effect.",
            domain="security",
            hygiene=True,
            paused=True,
            instant=True,
            policy="optional",
            runbook="acl-policy-hygiene",
            panel="ACL rules by section",
        ),
        alert(
            "ts2o-acl-changed",
            "ACL changed",
            'sum(rate(tailscale_config_audit_changes_total{tailscale_audit_change="acl"}[15m]))',
            "gt",
            0,
            "5m",
            "info",
            "The tailnet ACL policy was changed",
            "An audit event modified the ACL/policy file — informational change tracking. Pair with the "
            "config-change row to see who/what changed.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="advisory",
            runbook="acl-policy-hygiene",
            panel="ACL change evidence age",
        ),
        # Scope COUNT was the wrong signal and inverted the answer (#415): a single
        # `all` scope grants unrestricted read+write over the whole tailnet,
        # including APIs that do not exist yet, and scored 1 — never firing. Eleven
        # narrow `*:read` scopes scored 11 and fired, despite being far safer. Key
        # off the privilege CLASS instead; `all` is the only class that is both
        # tailnet-wide and write-capable.
        alert(
            "ts2o-key-broad-scope",
            "Key with unrestricted write scope",
            'max(tailscale_key_scope_class_ratio{tailscale_key_scope_class="all"})',
            "gt",
            0,
            "1h",
            "info",
            "A credential holds the unrestricted `all` scope",
            "A credential grants the `all` scope — unrestricted read AND write across the entire "
            "tailnet, including APIs Tailscale adds in future. This is the maximum blast radius a "
            "credential can have. Review credential scopes on Identity & Credentials and "
            "scope it down; `all:read` is the least-privilege equivalent for a read-only integration.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="advisory",
            runbook="credential-scope-hygiene",
            panel="Credential privilege class (blast radius)",
        ),
        # Companion hygiene signal: a credential that can create auth keys with no
        # tag restriction can mint a node with any tags at all (#416).
        alert(
            "ts2o-key-unrestricted-tags",
            "Trust credential has no tag restriction",
            'max(tailscale_key_tag_scope_ratio{tailscale_key_tag_scope="none"})',
            "gt",
            0,
            "1h",
            "info",
            "An OAuth client's trust credential is unrestricted by tags",
            "An OAuth client carries no top-level tag restriction, so auth keys it mints are not "
            "confined to a tag it owns. Scope it to the tags it actually needs.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="advisory",
            runbook="credential-scope-hygiene",
            panel="OAuth client tag restriction class",
        ),
        alert(
            "ts2o-device-share-exit-node",
            "Device share grants exit node",
            'sum(tailscale_device_invites_count_ratio{tailscale_device_invite_allow_exit_node="true"})',
            "gt",
            0,
            "30m",
            "warning",
            "A device share allows exit-node use",
            "An outstanding device invite/share allows the recipient to use the device as an exit node — "
            "review whether routing the recipient's traffic is intended.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="device-sharing",
            panel="Exit-node-granting shares",
        ),
        # --- #172: config-change / posture-state detection (audit + feature/setting gauges) ---
        alert(
            "ts2o-flow-logging-disabled",
            "Network flow logging disabled",
            'min(tailscale_feature_enabled_ratio{tailscale_feature="network_flow_logging"})',
            "lt",
            1,
            "30m",
            "warning",
            "Tailnet network flow logging is disabled",
            'tailscale_feature_enabled_ratio{tailscale_feature="network_flow_logging"} == 0 — the '
            "tailnet is not exporting network flow logs, so flow-based forensics/audit data is not "
            "being captured. Ships PAUSED because many tailnets legitimately run without flow logging "
            "(a paid feature); enable it if flow logging is expected for this tailnet. Absent "
            "(=> not firing) when the flowlogs collector is disabled entirely. Grafana-managed "
            "equivalent of the datasource-managed FlowLoggingDisabled rule.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="optional",
            runbook="tailnet-settings-drift",
            panel="Flow logging",
        ),
        alert(
            "ts2o-admin-console-timeout",
            "Admin console timeout outside policy",
            "(tailscale_setting_admin_console_session_timeout_seconds == bool 0) + "
            "(tailscale_setting_admin_console_session_timeout_seconds > bool 10800)",
            "gt",
            0,
            "10m",
            "warning",
            "Admin console inactivity timeout disabled or above policy for {{ $labels.tailscale_tailnet }}",
            "Set the maximum in query A to your organisation's limit in seconds before enabling. "
            "The example allows up to three hours. Zero disables the timeout. Missing settings "
            "produce no alert.",
            domain="security",
            hygiene=True,
            paused=True,
            instant=True,
            policy="optional",
            runbook="tailnet-settings-drift",
            panel="Admin console inactivity timeout",
        ),
        alert(
            "ts2o-device-approval-disabled",
            "Device approval disabled",
            'min(tailscale_setting_enabled_ratio{tailscale_setting_name="devices_approval"})',
            "lt",
            1,
            "30m",
            "warning",
            "Tailnet device approval is disabled",
            'tailscale_setting_enabled_ratio{tailscale_setting_name="devices_approval"} == 0 — new '
            "devices can join the tailnet without manual admin approval. Ships PAUSED because device "
            "approval is off by default in Tailscale and many tailnets run that way intentionally; "
            "enable this alert if your tailnet requires device approval. Absent (=> not firing) when "
            "the settings collector is disabled.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="optional",
            runbook="tailnet-settings-drift",
            panel="Tailnet scorecard",
        ),
        alert(
            "ts2o-logstream-config-changed",
            "Log-streaming (SIEM export) config changed",
            'sum(rate(tailscale_config_audit_changes_total{tailscale_audit_change="logstream_endpoint"}[15m]))',
            "gt",
            0,
            "0m",
            "warning",
            "A configuration-log / SIEM streaming endpoint was changed",
            "An audit event changed a LOGSTREAM_ENDPOINT setting — a tailnet log-streaming (SIEM) sink "
            "was added, reconfigured, or removed. Removing/disabling it is a forensics/compliance gap. "
            "Audit-driven, so it fires on the change itself (catching a disable even if quickly "
            "reverted); pair with ts2o-logstream-delivery-failing (delivery health). Ships PAUSED — "
            "enable where log-export changes must be reviewed.",
            domain="security",
            hygiene=True,
            paused=True,
            policy="optional",
            runbook="tailnet-settings-drift",
            panel="Streams configured",
        ),
        # --- #401: actionable SUSTAINED posture states, never raw existence -----
        # A standing population of never-expiring keys is normal (tag-owned
        # servers routinely disable key expiry), so alerting on the LEVEL is pure
        # noise on most tailnets. The delta is what is actionable: a device that
        # newly stopped expiring its node key is a key that has just become
        # invisible to the expiry alerts, and someone chose that.
        alert(
            "ts2o-device-key-expiry-disabled-new",
            "New device with key expiry disabled",
            "max(delta(tailscale_devices_key_expiry_disabled_ratio[1h]))",
            "gt",
            0,
            "15m",
            "warning",
            "A device had node-key expiry disabled in the last hour",
            "The count of devices with keyExpiryDisabled ROSE in the last hour — a node key was just "
            "set never to expire, so it will never appear in ts2o-device-keys-expiring-7d or "
            "ts2o-device-key-expiring-critical again. Deliberately keyed on the delta, not the level: "
            "a standing population of never-expiring keys is normal for tag-owned servers, and "
            "alerting on its existence trains people to ignore it. Confirm the change was intended "
            'and that the device is tag-owned rather than user-owned. See "Key expiry disabled '
            '(fleet)" for the level and "Key expiry disabled (devices)" for which ones.',
            domain="security",
            paused=True,
            policy="optional",
            runbook="credential-expiry",
            panel="Key expiry disabled (fleet)",
        ),
        alert(
            "ts2o-device-multiple-connections",
            "Device key used by multiple clients",
            "count(max by (host_id) (tailscale_device_multiple_connections_ratio) == 1)",
            "gt",
            0,
            "1h",
            "warning",
            "A node key has been used by more than one client simultaneously",
            "Tailscale reports at least one device where more than one client has connected "
            "simultaneously using the same node key, sustained for an hour — the key material has been "
            "copied to another machine. That is a credential-sharing signal, not a connectivity one: "
            "the second client inherits the first's ACL grants and tags. Identify the device on "
            '"Multiple simultaneous connections", then rotate by removing the device and '
            "re-authenticating it. The one-hour `for` is what makes this a sustained state rather "
            "than a transient re-auth overlap.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="device-posture-coverage",
            panel="Multiple simultaneous connections",
        ),
        # --- #410: approval workflow -------------------------------------------
        # Both are explicitly page=False. #410 forbids a default page-level
        # severity: an unapproved device is a queue to work through, not an
        # incident, and paging on it at 3am trains people to silence the channel.
        alert(
            "ts2o-devices-unauthorized",
            "Unauthorized devices awaiting approval",
            "sum(tailscale:devices_unauthorized:count)",
            "gt",
            0,
            "2h",
            "warning",
            "Devices have been awaiting admin approval for over 2h",
            "One or more INTERNAL devices have been sitting unapproved for two hours, so they are "
            "joined but cannot carry traffic. EXTERNAL (shared-in) devices are excluded by "
            'construction — the recorded metric filters tailscale_external="false", because a '
            "device shared in from another tailnet is not yours to approve and counting it would "
            "produce an alert nobody can action. The 2h `for` is what makes this a waiting device "
            "rather than one that merely appeared: firing on arrival would page during the normal "
            "minutes before an admin gets to it. Reads the tailscale:devices_unauthorized:count "
            "recording rule (#406), which ships enabled for that reason.",
            domain="security",
            paused=True,
            page=False,
            policy="optional",
            runbook="device-and-user-approval",
            panel="Unauthorized (internal)",
        ),
        alert(
            "ts2o-user-invites-stale",
            "User invites awaiting acceptance",
            "histogram_quantile(0.9, sum by (le) "
            "(rate(tailscale_user_invites_pending_age_seconds_bucket[6h])))",
            "gt",
            604800,
            "1h",
            "warning",
            "User invites have been outstanding for over 7 days",
            'The p90 outstanding user invite is more than seven days old. Seven days is a "nobody '
            'is going to accept this" horizon, not an SLA — a long-stale invite is usually an '
            "access-review and offboarding problem (an invite sent to someone who has since left, "
            "or to the wrong address) and should normally be REVOKED rather than chased. Every "
            "outstanding invite is a standing grant waiting to be claimed.",
            domain="security",
            paused=True,
            page=False,
            policy="optional",
            runbook="device-and-user-approval",
            panel="Pending user-invite age (p50 / p90)",
        ),
    ]

    # Only recognised desired categories get a coverage flag. Never infer a
    # requirement from the zero-seeded counts for the entire vocabulary.
    webhook_scope = "tailscale_tailnet, tailscale2otel_provider"
    webhook_event = f"{webhook_scope}, tailscale_webhook_event"
    webhook_ok = (
        f" and on ({webhook_scope}) "
        '(tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="webhooks"} == 1)'
    )
    covered = f"max by ({webhook_event}) (tailscale_webhook_endpoints_event_desired_covered_ratio)"
    subscriptions = "tailscale_webhook_endpoints_event_subscriptions_ratio"
    integrations = [
        alert(
            "ts2o-webhook-uncovered",
            "Webhook subscription missing",
            covered + webhook_ok,
            "lt",
            1,
            "10m",
            "warning",
            "Required webhook event {{ $labels.tailscale_webhook_event }} has no subscriber",
            "Subscribe an endpoint to this required category and verify delivery.",
            domain="observability",
            paused=False,
            policy="optional",
            instant=True,
            runbook="webhook-subscriptions",
            panel="Desired-event coverage",
        ),
        alert(
            "ts2o-webhook-invalid",
            "Webhook desired events invalid",
            f"max by ({webhook_scope}) (tailscale_webhook_endpoints_desired_unrecognized_ratio)"
            + webhook_ok,
            "gt",
            0,
            "10m",
            "warning",
            "Unrecognised webhook categories in desired_events",
            "Check the event_mismatch log and correct collectors.webhooks.desired_events.",
            domain="observability",
            paused=False,
            policy="optional",
            instant=True,
            runbook="webhook-subscriptions",
            panel="Unrecognized desired events",
        ),
        alert(
            "ts2o-webhook-backup-lost",
            "Webhook backup lost",
            f"max by ({webhook_event}) ({subscriptions}) == 1 "
            f"and {covered} == 1 "
            f"and max by ({webhook_event}) (max_over_time({subscriptions}[24h])) >= 2" + webhook_ok,
            "gt",
            0,
            "10m",
            "warning",
            "Required webhook event {{ $labels.tailscale_webhook_event }} lost redundancy",
            "One subscriber remains after at least two in the last day. Check endpoint changes.",
            domain="observability",
            paused=False,
            policy="optional",
            instant=True,
            runbook="webhook-subscriptions",
            panel="Subscribers per event category",
        ),
        alert(
            "ts2o-posture-integration-stale",
            "Posture integration sync stale",
            "max by (tailscale_posture_provider, tailscale_posture_integration) "
            "(time() - tailscale_posture_integration_last_sync_seconds)",
            "gt",
            86400,
            "1h",
            "warning",
            "Posture integration {{ $labels.tailscale_posture_provider }} sync is stale",
            "A device-posture (MDM/EDR) integration has not synced in over 24h "
            "({{ $labels.tailscale_posture_provider }}/{{ $labels.tailscale_posture_integration }}) — "
            "posture data from it is stale. Absent until an integration exists. NOTE: Tailscale updates "
            "last_sync on every sync *attempt*, including failures, so this alert cannot detect a "
            "persistently-failing-but-still-retrying integration (bad/revoked credentials) — see "
            "ts2o-posture-integration-error for that case (#99).",
            domain="security",
            paused=False,
            policy="optional",
            runbook="posture-integrations",
            panel="Oldest sync age",
        ),
        alert(
            "ts2o-posture-integration-error",
            "Posture integration sync failing",
            "max by (tailscale_posture_provider, tailscale_posture_integration) "
            "(tailscale_posture_integration_error_ratio)",
            "gt",
            0,
            "15m",
            "warning",
            "Posture integration {{ $labels.tailscale_posture_provider }} sync is failing",
            "The device-posture (MDM/EDR) integration {{ $labels.tailscale_posture_provider }}/"
            "{{ $labels.tailscale_posture_integration }} reported a sync error (e.g. revoked credentials, "
            "an expired OAuth grant) on its status.error field. Unlike the staleness alert, this fires "
            "even while Tailscale keeps retrying and refreshing last_sync, so it catches a "
            "broken-but-retrying integration the staleness alert structurally cannot (#99). Absent until "
            "an integration exists AND the collector decodes/emits status.error as this gauge.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="posture-integrations",
            panel="Posture integration last-sync errors",
        ),
        alert(
            "ts2o-logstream-delivery-failing",
            "Log-stream delivery failing",
            "sum by (tailscale_logstream_type) (rate(tailscale_logstream_requests_failed_total[15m]))",
            "gt",
            0,
            "15m",
            "warning",
            "Log streaming to the SIEM sink is failing ({{ $labels.tailscale_logstream_type }})",
            "rate(tailscale_logstream_requests_failed_total) > 0 for {{ $labels.tailscale_logstream_type }} "
            "logs — Tailscale is failing to deliver to the configured SIEM sink (a compliance/forensics "
            "gap). Absent until a log stream is configured.",
            domain="infra",
            paused=False,
            policy="optional",
            runbook="log-streaming",
            panel="Failed requests/s by type",
        ),
        alert(
            "ts2o-logstream-stalled",
            "Log-stream stalled",
            "max by (tailscale_logstream_type) (time() - tailscale_logstream_last_activity_seconds)",
            "gt",
            3600,
            "30m",
            "warning",
            "Log stream {{ $labels.tailscale_logstream_type }} has no recent delivery activity",
            "No log-stream delivery activity for over 1h while a stream is configured — delivery has "
            "stalled. Absent until a log stream is configured.",
            domain="infra",
            paused=True,
            policy="optional",
            runbook="log-streaming",
            panel="Last activity age by type",
        ),
        alert(
            "ts2o-logstream-backpressure",
            "Log-stream backpressure",
            "sum by (tailscale_logstream_type) (rate(tailscale_logstream_max_body_requests_total[15m]))",
            "gt",
            0,
            "15m",
            "info",
            "Log stream {{ $labels.tailscale_logstream_type }} hitting max body size",
            "Delivery requests are hitting the maximum body size — SIEM backpressure. Informational.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="log-streaming",
            panel="Backpressure: spoofed & max-body/s",
        ),
        alert(
            "ts2o-logstream-spoofed",
            "Log-stream spoofed entries",
            "sum by (tailscale_logstream_type) (rate(tailscale_logstream_spoofed_entries_total[15m]))",
            "gt",
            0,
            "15m",
            "warning",
            "Log stream {{ $labels.tailscale_logstream_type }} rejecting spoofed entries",
            "Tailscale is rejecting log entries as spoofed — investigate the source of the spoofed log "
            "traffic to the streaming endpoint.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="log-streaming",
            panel="Delivery errors",
        ),
        # --- WU12b: receiver health ---
        alert(
            "ts2o-receiver-rejections",
            "Receiver rejecting ingest",
            f"sum by (source) ({_rates_by_source(_RECEIVER_REJECTIONS, '10m')})",
            "gt",
            0,
            "10m",
            "warning",
            "The {{ $labels.source }} receiver is rejecting inbound ingest",
            "Check the sender and the rejection reason for the {{ $labels.source }} endpoint. "
            "Look for authentication, payload size and decoding errors.",
            domain="infra",
            paused=True,
            instant=True,
            policy="optional",
            runbook="ingest-receivers",
            panel="Receiver rejected/s",
        ),
        alert(
            "ts2o-receiver-latency-high",
            "Receiver request latency high (p99)",
            "histogram_quantile(0.99, sum by (source, le) "
            f"({_rates_by_source(_RECEIVER_DURATION_BUCKETS, '10m')})) >= 0",
            "gt",
            5,
            "10m",
            "warning",
            "The {{ $labels.source }} receiver p99 request latency is above 5s",
            "Check in-flight work and the delivery path for the {{ $labels.source }} receiver.",
            domain="observability",
            paused=True,
            instant=True,
            policy="optional",
            runbook="ingest-receivers",
            panel="Receiver p99 latency by source",
        ),
        alert(
            "ts2o-aperture-quota-low",
            "Aperture quota low",
            'sum(tailscale_aperture_quota_buckets_ratio{balance_band=~"low|depleted"} '
            "and on (job, instance) "
            '(tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="aperturequota"} == 1))',
            "gt",
            0,
            "10m",
            "advisory",
            "An Aperture quota bucket has less than 20% remaining",
            "Check the remaining allowance and refill schedule in the Aperture admin dashboard. "
            "This rule only evaluates quota reads that report the remaining balance.",
            domain="observability",
            paused=True,
            instant=True,
            policy="optional",
            runbook="aperture-quotas",
            panel="Aperture quota buckets by balance band",
        ),
        alert(
            "ts2o-ingest-data-stale",
            "Accepted ingest data stale",
            "clamp_min(time() - max by (source, signal) "
            "(last_over_time(tailscale2otel_ingest_last_event_timestamp_seconds[30d])), 0)",
            "gt",
            3600,
            "15m",
            "warning",
            "Accepted {{ $labels.source }}/{{ $labels.signal }} events are over 1h stale",
            "The receiver or poller may still be running, but the newest accepted event timestamp is "
            "over one hour old. This rule ships paused because quiet tailnets and sparse webhook/audit "
            "sources are legitimately idle; enable it only for source/signal pairs expected to deliver "
            "continuously, and add label filters or tune the threshold for that workload.",
            domain="observability",
            paused=True,
            lookback=2592000,
            policy="optional",
            runbook="ingest-receivers",
            panel="Accepted event freshness & age p95, timestamp skew/s",
        ),
        # --- WU12b: posture integration match rate ---
        alert(
            "ts2o-posture-match-low",
            "Posture integration match rate low",
            "min(tailscale_posture_integration_matched_ratio / "
            "(tailscale_posture_integration_possible_matched_ratio > 0))",
            "lt",
            0.8,
            "1h",
            "warning",
            "A posture integration is matching <80% of possible devices",
            "An MDM/EDR posture integration is matching <80% of possible devices — devices may be "
            "bypassing posture gates.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="device-posture-coverage",
            panel="Posture match rate",
        ),
        # --- #399: object-store (bucket log-export) ingestion health -----------
        # The whole path is off by default, so every series here is legitimately
        # absent and all four rules are `optional`.
        alert(
            "ts2o-objectstore-undecodable",
            "Object-store feed undecodable",
            'sum(increase(tailscale2otel_objectstore_skipped_total{reason="undecodable_object"}[15m]))',
            "gt",
            0,
            "5m",
            "critical",
            "An object-store object decoded no records at all",
            'objectstore.skipped{reason="undecodable_object"} counts whole objects that decoded ZERO '
            "records while at least one row failed. That is the signature of an export whose framing "
            "is not newline-delimited records, so ANY non-zero value means a broken FEED, not corrupt "
            "data — everything in the affected objects is being discarded. Reading subtlety: for a "
            "wholly-failed object the row-local decode_error/semantic_invalid reasons are deliberately "
            "NOT emitted, so this shows as ONE undecodable_object rather than N decode_error; the "
            "count understates the volume lost. Ships ENABLED — the object-store path is off by "
            "default, so this is inert unless you configured it, and if you did, this is the one "
            "object-store fault that is never acceptable. Check the export's format and compression "
            "against the configured decoder.",
            domain="observability",
            paused=False,
            policy="optional",
            runbook="object-store-ingestion",
            panel="Undecodable objects (broken feed)",
        ),
        alert(
            "ts2o-objectstore-gap-aging",
            "Object-store gap aging",
            "max(tailscale2otel_objectstore_gap_oldest_age_seconds)",
            "gt",
            86400,
            "30m",
            "warning",
            "The oldest unresolved object-store gap is over 24h old",
            "gap.oldest.age ages FAILED objects awaiting retry (pending.oldest.age is the different "
            "signal: objects merely not yet ingested). An aging gap while the gap COUNT holds steady "
            "means the same object is failing repeatedly, not that the backlog is recovering. The "
            "threshold is about permanent loss: once an object ages past the bucket's own retention "
            "it can never be recovered, so tune 24h to that retention rather than leaving it. Zero "
            "when no gaps remain, so this cannot fire on a healthy feed.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="object-store-ingestion",
            panel="Unresolved gaps & oldest gap age",
        ),
        alert(
            "ts2o-objectstore-export-stale",
            "Object-store export stale",
            # -1 is a NO-DISCOVERY SENTINEL, not an age. A plain `> 3600` would
            # silently exclude the worst case — nothing listed at all — so the
            # sentinel is folded to a day of apparent staleness and one
            # threshold covers both arms.
            "max(clamp_min(last_over_time("
            "tailscale2otel_objectstore_discovered_newest_age_seconds[10m]), 0) + 86400 * "
            "(last_over_time(tailscale2otel_objectstore_discovered_newest_age_seconds[10m]) == bool -1))",
            "gt",
            3600,
            "30m",
            "warning",
            "No recently-written object has been discovered in the bucket",
            "discovered.newest.age is how fresh the EXPORT's own writes are, independent of whether "
            "anything was ingested — objects skipped as already-ingested still count, so a caught-up "
            "feed keeps reporting a small age. Over an hour means Tailscale has stopped writing, or "
            "the configured prefix/credentials no longer see what it writes. The expression folds the "
            "-1 sentinel (nothing timestamped was listed at all) to a day of staleness on purpose: "
            "-1 is NOT an age, and a naive threshold would exclude the very case where discovery has "
            "stopped entirely.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="object-store-ingestion",
            panel="Object-store age (cursor & newest object)",
        ),
        alert(
            "ts2o-objectstore-backlog-stuck",
            "Object-store backlog stuck",
            "max(min_over_time(tailscale2otel_objectstore_backlog_ratio[1h]))",
            "gt",
            0,
            "30m",
            "warning",
            "The object-store backlog has not drained to zero in an hour",
            "min_over_time is what distinguishes a STUCK backlog from normal fill-and-drain: if the "
            "backlog ever reached zero in the window the minimum is zero and this cannot fire, so a "
            "busy feed that keeps catching up stays quiet. A backlog that never empties means "
            "ingestion is slower than the export writes — check the per-cycle object budget "
            '(objectstore.skipped{reason="per_cycle_budget"}) and the poll interval. Note backlog '
            "and pending age are LOWER BOUNDS while objectstore.scan.truncated is 1, because the "
            "listing itself was cut short.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="object-store-ingestion",
            panel="Backlog & oldest pending object age",
        ),
        # --- #405: receiver / rDNS / node-metrics loss signals ------------------
        # All `optional`: the receivers, the rDNS cache and the node-metrics
        # scraper are each off by default, so absence means "not configured".
        alert(
            "ts2o-rdns-cache-overflowing",
            "rDNS cache overflowing",
            "sum(rate(tailscale_rdns_cache_overflows_total[15m]))",
            "gt",
            0,
            "30m",
            "warning",
            "The reverse-DNS cache is too small for the address churn it sees",
            "An overflow is a hot-path miss for a NEW address that could not even be scheduled for "
            "lookup because the cache was already at enrichment.reverse_dns.max_entries. Those flows "
            "keep their raw external addresses instead of a PTR name, so the enrichment silently "
            "degrades rather than failing. Raise max_entries, or narrow what is submitted for "
            'lookup. Read it alongside the lookup rate on "rDNS cache overflows vs lookups/s" — a '
            "handful of overflows against a large lookup rate is a different problem from a cache "
            "that overflows on most misses.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="enrichment-and-discovery",
            panel="rDNS cache overflows vs lookups/s",
        ),
        # A stale GeoIP database degrades silently and indefinitely: lookups keep
        # succeeding, they just answer from data that no longer reflects the
        # internet. This is measured against MaxMind's BUILD date rather than the
        # last download, which is what makes it catch an updater that is still
        # running and no longer working — the failure mode a "did we download
        # recently" check misses entirely. GeoLite2 rebuilds twice a week, so 14
        # days is several missed builds, not one late one.
        alert(
            "ts2o-geoip-database-stale",
            "GeoIP database stale",
            "max by (geoip_database) (time() - tailscale_geoip_database_build_time_seconds)",
            "gt",
            1209600,
            "1h",
            "warning",
            "The {{ $labels.geoip_database }} GeoIP database has not been rebuilt in over 14 days",
            "The loaded database's MaxMind BUILD date is more than 14 days old. Enrichment has not "
            "failed — flow records still get country/ASN attributes — but they are increasingly "
            "answered from stale allocations, and address space that changed hands is attributed to "
            "the wrong country or network. Note this measures the build date, not the download: an "
            "updater that runs on schedule and quietly fails every fetch looks perfectly healthy to "
            'any "did we download recently" check, and shows up only here. Check '
            "tailscale_geoip_downloads_total by result — a run of `failure` points at expired "
            "MaxMind credentials or a blocked egress path, while `unmodified` throughout means the "
            "endpoint genuinely has nothing newer. With enrichment.geoip.download disabled, whatever "
            "supplies the files (a geoipupdate cron, a mounted volume) has stopped; confirm the file "
            "mtime changed and that enrichment.geoip.reload_interval is not 0.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="enrichment-and-discovery",
            panel="GeoIP database age since build",
        ),
        alert(
            "ts2o-stream-records-skipped",
            "Stream records skipped",
            "sum by (reason) (rate(tailscale_stream_skipped_total[15m]))",
            "gt",
            0,
            "15m",
            "warning",
            "Stream receiver is discarding {{ $labels.reason }} records",
            "Records were extracted from an otherwise-valid request body and then never routed to a "
            "processor. `unclassified` means the record matched neither the flow nor the audit shape "
            "— usually a sender pointed at the wrong log type, or Tailscale changed a payload. "
            '`unwrap_drop` means a non-object value (a scalar or null HEC "event") was dropped while '
            "unwrapping the envelope. Either way the request succeeded and the sender saw no error, "
            "so this rule is the only thing that reports the loss. Compare against accepted volume on "
            '"Stream records accepted vs skipped/s".',
            domain="observability",
            paused=True,
            policy="optional",
            runbook="ingest-receivers",
            panel="Stream records accepted vs skipped/s",
        ),
        alert(
            "ts2o-webhook-schema-drift",
            "Webhook payload schema drift",
            'sum by (field) (rate(tailscale_webhook_schema_drift_total{status="unknown"}[15m]))',
            "gt",
            0,
            "15m",
            "warning",
            "Webhook field {{ $labels.field }} moved to an unknown schema status",
            "A field in the webhook payload moved to `unknown` status, which means Tailscale changed "
            "the payload shape. The receiver KEEPS ACCEPTING, nothing is rejected, and no other rule "
            "goes red — whatever that field feeds is just quietly no longer populated. That silence "
            'is the entire reason this rule exists. Compare the field name on "Webhook payload '
            "schema drift/s by field\" against the receiver's expected shape and update the decoder.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="ingest-receivers",
            panel="Webhook accepted vs duplicates & schema drift/s",
        ),
        alert(
            "ts2o-nodemetrics-name-budget",
            "Node-metrics name budget exhausted",
            "sum(rate(tailscale2otel_nodemetrics_metric_names_dropped_total[15m]))",
            "gt",
            0,
            "30m",
            "warning",
            "Forwarded node metrics are being dropped by the metric-name budget",
            "Samples are being dropped because their metric name had not been seen before and the "
            "distinct forwarded-name budget (node_metrics.max_distinct_metrics) was already "
            "exhausted. The scrape still succeeds and the target still reports healthy, so nothing "
            "else surfaces the loss — the dropped names simply never appear in your backend. A "
            "sustained non-zero rate means either a target upgraded and now presents more names, or "
            "the budget is set below what the fleet actually emits. Raise the budget or filter at "
            "the target.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="nodemetrics-scrape-targets",
            panel="Forwarded metric-name drops/s by reason",
        ),
    ]

    network = [
        alert(
            "ts2o-flow-reporter-mismatch",
            "Flow reporter identity mismatch",
            'sum(rate(tailscale_network_reporter_observations_total{consistency="mismatch"}[10m]))',
            "gt",
            0,
            "15m",
            "warning",
            "Verified flow reporter disagrees with embedded source identity",
            "Flow records are arriving where the Tailscale-verified reporter node ID differs from "
            "the unverified embedded source reference. This bounded diagnostic ships paused: "
            "enable it where reporter/source agreement is expected.",
            domain="security",
            paused=True,
            policy="optional",
            runbook="flow-data-pipeline",
            panel="Reporter trust & consistency",
        ),
        # --- Flow security anomalies (runbook: flow-security-anomalies) ---
        # Both read families that exist under every metrics_mode: the rollup
        # and the unique.* gauges. The fan-out rule compares a node with
        # its OWN 7-day peak, so no fleet-specific threshold has to be tuned;
        # the clamp_min floor stops a quiet node (peak 1-2) from firing on a
        # handful of new peers. A node with no 7-day history has no baseline
        # and cannot fire here, which is the documented gap. There is
        # deliberately NO destination-port twin: flows are logged from the
        # reporting node's side, so a busy server's replies count its clients'
        # ephemeral ports as destination ports. Backtested on a lab tailnet, a
        # port-fanout rule fired 67x on a server answering one client burst.
        alert(
            "ts2o-flow-acl-rejection-burst",
            "ACL rejection burst from one source",
            'sum by (tailscale_src_node) (increase(tailscale_network_packets_rollup_total{network_transport="tsmp"}[15m]))',
            "gt",
            500,
            "15m",
            "warning",
            "{{ $labels.tailscale_src_node }} is hitting the tailnet policy's deny path",
            "More than 500 TSMP rejection packets in 15 minutes came from {{ $labels.tailscale_src_node }}. "
            "TSMP records are what a peer sends back when the tailnet policy refuses a connection, so a "
            "burst from one source means it is repeatedly trying peers or ports it is not allowed to "
            "reach: a scan, lateral movement, or a misconfigured client retrying forever. A source of "
            "__other__ means the attempts were spread over enough small conversations to fold out of the "
            "rollup's top-N, which is itself a scanning shape; use the flow logs to name it.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="flow-security-anomalies",
        ),
        alert(
            "ts2o-flow-peer-fanout-anomaly",
            "Node reaching far more peers than usual",
            "max by (tailscale_src_node) (max_over_time(tailscale_network_unique_dst_peers[15m])) / "
            "clamp_min(max by (tailscale_src_node) (max_over_time(tailscale_network_unique_dst_peers[7d] offset 1h)), 10)",
            "gt",
            3,
            "5m",
            "warning",
            "{{ $labels.tailscale_src_node }} is reaching over 3x its usual number of peers",
            "In the last 15 minutes {{ $labels.tailscale_src_node }} talked to more than three times as "
            "many distinct peers as its peak over the previous 7 days (with a floor of 10, so at least 31 "
            "peers). A sudden widening of who a node talks to is the classic lateral-movement shape. "
            "Needs cardinality.flow.node_dims, which emits the unique.* gauges.",
            domain="security",
            paused=False,
            policy="optional",
            runbook="flow-security-anomalies",
        ),
        alert(
            "ts2o-audit-schema-drift",
            "Audit schema drift detected",
            'sum by (field) (rate(tailscale_config_audit_schema_drift_total{status="unknown"}[10m]))',
            "gt",
            0,
            "15m",
            "warning",
            "Unknown configuration-audit {{ $labels.field }} values are arriving",
            "The current Tailscale audit stream contains enum values this collector version does "
            "not classify. Metrics remain bounded and raw values stay out of labels; inspect the "
            "once-per-value digest warning and update the vendored API contract.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="audit-events",
            panel="Audit schema drift",
        ),
        # The Kubernetes-audit twin of ts2o-audit-schema-drift above. Separate
        # signal, separate feature: that one watches the configuration audit
        # stream, this one the Kubernetes audit stream, and a single rule over
        # both would lose the field breakdown that says which parser to refresh.
        # Ships paused for the reason its runbook section gives: nobody has
        # watched it across a Tailscale upgrade yet, and a control-plane release
        # that adds one enum value lights it up everywhere at once.
        alert(
            "ts2o-k8s-audit-schema-drift",
            "Kubernetes audit schema drift",
            'sum by (field) (rate(tailscale_k8s_schema_drift_total{status="unknown"}[10m]))',
            "gt",
            0,
            "15m",
            "advisory",
            "Unknown Kubernetes-audit {{ $labels.field }} values are arriving",
            "The Kubernetes audit stream carries values for {{ $labels.field }} that this "
            "collector version does not classify. The feature is beta and unversioned upstream, so "
            "an unexpected event type or enum value increments this counter rather than being "
            "silently dropped or guessed at. Metrics stay bounded and raw values never become "
            "labels, so what drift costs is meaning, not cardinality control. Read the "
            "once-per-value digest warning in the logs for the actual value, then re-vendor "
            "spec/tailscale-api.json and classify it. Absence stays OK: the Kubernetes audit "
            "collector is optional.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="kubernetes-audit-schema-drift",
            panel="Schema drift events/s by field",
        ),
        alert(
            "ts2o-high-derp-relay-usage",
            "High DERP relay usage",
            _derp_byte_fraction(),
            "gt",
            0.5,
            "30m",
            "warning",
            "Most tailnet traffic is relayed via DERP, not direct",
            "Over 50% of fleet bytes are relayed via DERP rather than sent peer-to-peer for 30m — a "
            "NAT-traversal/connectivity problem adding latency. Requires the node-metrics scraper "
            "(absent => not firing).",
            domain="infra",
            paused=False,
            policy="optional",
            runbook="derp-and-connectivity",
            panel="Fleet DERP share (now)",
        ),
        alert(
            "ts2o-derp-region-latency-high",
            "DERP region latency high",
            "max by (tailscale_derp_region) (tailscale_derp_region_latency_min_seconds)",
            "gt",
            0.15,
            "15m",
            "info",
            "Best latency to DERP region {{ $labels.tailscale_derp_region }} is high",
            "Even the best device->DERP latency for region {{ $labels.tailscale_derp_region }} exceeds "
            "150ms — poor connectivity to that region. Gated by cardinality.derp_region_rollup.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="derp-and-connectivity",
            panel="Best latency per DERP region",
        ),
        alert(
            "ts2o-no-flow-data",
            "No flow data",
            "sum(rate(tailscale_network_flows_total[30m]))",
            "lt",
            0.0001,
            "1h",
            "info",
            "No network flow records for an hour",
            "sum(rate(tailscale_network_flows_total[30m])) ~ 0 for 1h while flow logging is on — the flow "
            "pipeline may be stalled (or the tailnet is genuinely idle; tune/disable as needed). Absent "
            "when flow logging is off.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="flow-data-pipeline",
            panel="Flows/s (now)",
        ),
        # --- Task 2.3: routing (infra) ---
        alert(
            "ts2o-subnet-routes-unapproved",
            "Unapproved subnet routes",
            "max(tailscale_subnet_routes_unapproved)",
            "gt",
            0,
            "30m",
            "warning",
            "Subnet routes are advertised but unapproved",
            "tailscale_subnet_routes_unapproved > 0 — a device is advertising subnet routes that an admin "
            "has not approved, so those subnets are not reachable. Approve or reject in the admin console.",
            domain="infra",
            paused=True,
            policy="optional",
            runbook="subnet-routing-and-services",
            panel="Subnet routes — advertised vs enabled",
        ),
        alert(
            "ts2o-exit-node-no-failover",
            "Subnet route has no failover",
            "count(tailscale_subnet_routes_routers_ratio == 1)",
            "gt",
            0,
            "30m",
            "info",
            "A subnet/CIDR is served by a single router (no failover)",
            "count(tailscale_subnet_routes_routers_ratio == 1) > 0 — one or more CIDRs are advertised by "
            "exactly one router, so there is no failover if it goes offline. Add a second subnet router.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="subnet-routing-and-services",
            panel="Subnet-route redundancy by CIDR",
        ),
        alert(
            "ts2o-subnet-backup-lost",
            "Subnet backup lost",
            "max by (tailscale_tailnet, tailscale2otel_provider, tailscale_route_cidr) "
            '(tailscale_subnet_routes_effective_routers_ratio{tailscale_route_cidr!=""}) >= 0 '
            "and max by (tailscale_tailnet, tailscale2otel_provider, tailscale_route_cidr) "
            '(max_over_time(tailscale_subnet_routes_effective_routers_ratio{tailscale_route_cidr!=""}[24h])) >= 2 '
            "unless on (tailscale_tailnet, tailscale2otel_provider) "
            '(tailscale2otel_scrape_success_ratio{io_m7kni_exporter_collector_name="devices"} == 0)',
            "lt",
            2,
            "10m",
            "warning",
            "Subnet lost its backup router",
            "Fewer than two online, approved advertisers remain for a prefix that had at least two "
            "in the last day. Check device connectivity and route approvals.",
            domain="infra",
            paused=False,
            policy="optional",
            instant=True,
            runbook="subnet-routing-and-services",
            panel="Subnet-route redundancy by CIDR",
        ),
        # --- WU12b: NAT / dropped-packets / HA ---
        alert(
            "ts2o-hard-nat-high",
            "Fleet hard-NAT fraction high",
            "sum(tailscale_devices_hard_nat_ratio) / sum(tailscale_devices_count_ratio)",
            "gt",
            0.5,
            "30m",
            "info",
            "More than 50% of fleet devices are behind hard NAT",
            ">50% of devices behind hard NAT — relay pressure / connectivity degradation.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="derp-and-connectivity",
            panel="Hard-NAT %",
        ),
        alert(
            "ts2o-node-dropped-packets",
            "tailscaled dropping outbound packets",
            "sum(rate(tailscaled_outbound_dropped_packets_total[10m]))",
            "gt",
            0,
            "15m",
            "info",
            "Nodes are dropping outbound packets (sustained)",
            "nodes are dropping outbound packets (sustained) — a connectivity-degradation signal.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="derp-and-connectivity",
            panel="Outbound dropped packets/s by node",
        ),
        alert(
            "ts2o-vip-service-no-hosts",
            "VIP service has no eligible hosts",
            vip_eligible,
            "lt",
            1,
            "15m",
            "warning",
            "VIP service has no eligible hosts",
            "No distinct approved, ready host is online. Check host approval, configuration and connectivity.",
            domain="infra",
            paused=True,
            instant=True,
            policy="advisory",
            runbook="subnet-routing-and-services",
            panel="VIP service host availability",
        ),
        alert(
            "ts2o-vip-service-no-ha",
            "VIP service has no host redundancy",
            f"{vip_eligible} == bool 1",
            "gt",
            0,
            "30m",
            "info",
            "VIP service has one eligible host",
            "Only one distinct approved, ready host is online. Check the backup hosts.",
            domain="infra",
            paused=True,
            policy="advisory",
            runbook="subnet-routing-and-services",
            instant=True,
            panel="VIP service host availability",
        ),
        # --- #172: curated client health (tailscale_node_* family) ---
        alert(
            "ts2o-node-health-warnings",
            "Node client health warnings",
            "max by (tailscale_node, tailscale_health_type) (tailscale_node_health_messages_ratio)",
            "gt",
            0,
            "15m",
            "warning",
            "Node {{ $labels.tailscale_node }} reporting health warnings ({{ $labels.tailscale_health_type }})",
            "tailscale_node_health_messages_ratio > 0 — the tailscaled client on "
            "{{ $labels.tailscale_node }} is self-reporting one or more active health warnings of type "
            "{{ $labels.tailscale_health_type }} (e.g. no-DERP-connection, key-expiry, network-down). "
            "Curated from the node-metrics scraper (absent => not firing). See the Client health row on "
            "the Node Metrics tab.",
            domain="infra",
            paused=True,
            policy="optional",
            runbook="node-client-health",
            panel="Active health warnings by type",
        ),
        # Restored from the deleted datasource-managed NodeMetricsTargetDown.
        # Nothing else in the pack covers per-target scrape reachability:
        # ts2o-nodemetrics-discovery-failing covers the target LIST, and
        # ts2o-node-health-warnings covers tailscaled's opinion of ITSELF, which
        # a node cannot report at all when we cannot reach it. Keyed on
        # tailscale_node, NOT `instance` — the deleted rule templated
        # {{ $labels.instance }}, which this metric does not carry (see
        # docs/metrics.md), so its summary would have rendered blank.
        alert(
            "ts2o-nodemetrics-target-down",
            "Node-metrics target down",
            "min by (tailscale_node) (tailscale_node_up_ratio)",
            "lt",
            1,
            "10m",
            "warning",
            "Node-metrics target {{ $labels.tailscale_node }} is down",
            "tailscale_node_up_ratio == 0 for target {{ $labels.tailscale_node }} for 10m — the "
            "node-metrics scraper could not reach tailscaled's metrics endpoint on that node, so "
            "every forwarded tailscaled_* series from it is frozen at its last value. Ships PAUSED: "
            "a sleeping laptop in the target list would fire this every night, so enable it once "
            "your targets are hosts expected to be up continuously. Gated on the node-metrics "
            "scraper (off by default) => the gauge is absent and the rule cannot fire without it.",
            domain="infra",
            paused=True,
            policy="optional",
            runbook="nodemetrics-scrape-targets",
            panel="Node-metrics scrape health by target",
        ),
        # Restored from the deleted datasource-managed FlowLogsDropped.
        alert(
            "ts2o-flow-logs-dropped",
            "Flow logs dropped",
            "sum(rate(tailscale_network_flow_logs_dropped_total[10m]))",
            "gt",
            0,
            "10m",
            "warning",
            "Tailscale flow log records being dropped by the volume guard",
            "rate(tailscale_network_flow_logs_dropped_total[10m]) > 0 for 10m — the per-window "
            "flow-log volume guard (collectors.flowlogs.max_log_records_per_window) is truncating "
            "flow LOG records. Metrics are NEVER capped, so throughput panels stay complete and "
            "correct while the log stream silently loses records; this rule is the only thing that "
            "makes that visible. Ships ENABLED for the same reason as the cardinality cap: the loss "
            "is silent and the counter is absent until the guard actually truncates. Raise the cap "
            "or narrow the flow-log scope (per_connection vs per_record) if this is unexpected.",
            domain="infra",
            paused=False,
            policy="optional",
            runbook="flow-data-pipeline",
            panel="Flow log records dropped/s",
        ),
        # Restored from the deleted datasource-managed NodeIPForwardingMisconfigured.
        # No other rule reads tailscale_webhook_events_total: ts2o-receiver-rejections
        # counts webhooks we REFUSED, which is the opposite population.
        alert(
            "ts2o-node-ip-forwarding",
            "Node IP forwarding misconfigured",
            "sum by (tailscale_webhook_type) (rate(tailscale_webhook_events_total"
            '{tailscale_webhook_type=~"exitNodeIPForwardingNotEnabled|'
            'subnetIPForwardingNotEnabled"}[15m]))',
            "gt",
            0,
            "5m",
            "warning",
            "Tailscale node IP forwarding misconfigured ({{ $labels.tailscale_webhook_type }})",
            "Tailscale delivered {{ $labels.tailscale_webhook_type }} webhook events in the last "
            "15m — a node that should route traffic (exit node or subnet router) has IP forwarding "
            "disabled on the host OS, so that routing is silently broken until it is fixed "
            "(net.ipv4.ip_forward=1 / net.ipv6.conf.all.forwarding=1 on the node). This signal "
            "exists ONLY as a webhook — there is no log-streaming or polling equivalent — and it is "
            "emitted at INFO severity, so this rule is the only thing that surfaces it. Ships "
            "ENABLED: the webhook receiver is off by default, so the series is absent and the rule "
            "is inert for anyone not using it. It clears once the events stop arriving.",
            domain="infra",
            paused=False,
            policy="optional",
            runbook="subnet-routing-and-services",
            panel="Webhook events by type & rejections by reason",
        ),
        # --- Task 2.5: per-tailnet API errors (F) ---
        alert(
            "ts2o-tailnet-api-errors",
            "Per-tailnet API errors",
            "sum by (tailscale_tailnet) (rate(tailscale2otel_api_requests_total"
            '{http_response_status_code=~"4..|5..", tailscale_tailnet!=""}[10m]))',
            "gt",
            0,
            "15m",
            "warning",
            "Tailscale API errors for tailnet {{ $labels.tailscale_tailnet }}",
            "Per-tailnet 4xx/5xx API error rate > 0 for {{ $labels.tailscale_tailnet }} — one tailnet's "
            "polling is failing without masking the others (MSP/multi-tailnet). Check that tailnet's "
            "credentials.",
            domain="observability",
            paused=True,
            policy="optional",
            runbook="tailscale-api-health",
            panel="Per-tailnet API errors",
        ),
        # --- #402: curated packet drops and peer-relay state --------------------
        # ACL is EXCLUDED by construction. An ACL drop is the packet filter doing
        # its job; alerting on it teaches operators to ignore drop signals, which
        # is exactly how the error drops below get missed. The bounded reason set
        # is acl, multicast, link_local_unicast, too_short, fragment,
        # unknown_protocol, error, other (internal/semconv/attrs.go) — `other` is
        # the fold bucket for a reason tailscaled emits that this exporter does
        # not recognise, i.e. the "unknown" arm.
        alert(
            "ts2o-node-error-drops",
            "Node error and malformed packet drops",
            "sum by (tailscale_drop_reason) (rate(tailscale_node_packets_dropped_total"
            '{tailscale_drop_reason=~"error|unknown_protocol|other"}[15m]))',
            "gt",
            0,
            "30m",
            "warning",
            "tailscaled is dropping {{ $labels.tailscale_drop_reason }} packets",
            "Sustained data-plane drops for a reason that is NOT policy. ACL drops are excluded from "
            "this rule deliberately — a packet dropped by the ACL is the filter working, and folding "
            "it in here would keep the alert permanently firing on any tailnet with a real policy. "
            "`error` is tailscaled failing to process a packet, `unknown_protocol` is traffic it will "
            "not carry, and `other` is a reason this exporter does not recognise (a tailscaled "
            "upgrade can introduce one). Requires the node-metrics scraper; absent and inert without "
            'it. See "Error & malformed drops by reason", and "Drop share by reason" for the '
            "proportion against offered packets.",
            domain="infra",
            paused=True,
            policy="optional",
            runbook="node-client-health",
            panel="Error & malformed drops by reason",
        ),
        alert(
            "ts2o-peer-relay-stuck",
            "Peer-relay endpoints stuck connecting",
            "sum(last_over_time(tailscale_node_peer_relay_endpoints_ratio"
            '{tailscale_peer_relay_state="connecting"}[15m]))',
            "gt",
            0,
            "1h",
            "warning",
            "A peer-relay endpoint has been connecting for over an hour",
            "`connecting` is a transient state: an endpoint that has not reached `open` after an hour "
            "is not going to, so traffic that expected to use that relay is falling back to DERP or "
            "not flowing at all. The one-hour `for` is what makes this a sustained fault rather than "
            "normal churn. Check the relay node's reachability on UDP and its own tailscaled health. "
            "The third bounded state, `other`, is a FOLD bucket for a state this exporter does not "
            'recognise — that is version drift rather than a fault, so it is visible on "Peer-relay '
            'endpoints by state" but deliberately not alerted here.',
            domain="infra",
            paused=True,
            policy="optional",
            runbook="node-client-health",
            panel="Peer-relay endpoints by state",
        ),
    ]

    recording = [
        record(
            "ts2o-rec-devices-online",
            "tailscale:devices_online:count",
            "count(max by (host_id) (tailscale_device_online_ratio) == 1)",
            "Fleet devices currently online (deploy-stable count).",
            domain="infra",
            paused=True,
        ),
        record(
            "ts2o-rec-posture-autoupdate",
            "tailscale:posture_autoupdate:ratio",
            'count(max by (host_id) (tailscale_device_posture_ratio{auto_update="true"})) / '
            "clamp_min(count(max by (host_id) (tailscale_device_posture_ratio)), 1)",
            "Fraction of ALL devices with client auto-update enabled (feeds the Security tab; PostureAutoUpdateLow uses a narrower auto-update-eligible population).",
            domain="security",
            paused=False,
        ),
        record(
            "ts2o-rec-posture-encrypted",
            "tailscale:posture_encrypted:ratio",
            'count(max by (host_id) (tailscale_device_posture_ratio{encrypted="true"})) / '
            "clamp_min(count(max by (host_id) (tailscale_device_posture_ratio)), 1)",
            "Fraction of devices reporting an encrypted local state store.",
            domain="security",
            paused=False,
        ),
        record(
            "ts2o-rec-derp-byte-fraction",
            "tailscale:derp_relay:byte_fraction",
            _derp_byte_fraction(),
            "Fleet fraction of bytes relayed via DERP (precomputes the heavy 4-rate dashboard/alert query).",
            domain="infra",
            paused=False,
        ),
        record(
            "ts2o-rec-flow-throughput",
            "tailscale:flow_throughput:bytes:rate5m",
            "sum(rate(tailscale_network_io_rollup_bytes_total[5m])) or "
            "sum(rate(tailscale_network_io_bytes_total[5m]))",
            "Total flow throughput (rollup if present, else raw).",
            domain="infra",
            paused=True,
        ),
        record(
            "ts2o-rec-series-active-sum",
            "tailscale2otel:series_active:sum",
            "sum(max by (metric_name) (tailscale2otel_series_active))",
            "Total active series across all tailscale2otel metrics — an ingest-cost proxy.",
            domain="observability",
            paused=False,
        ),
        record(
            "ts2o-rec-ingest-freshness",
            "tailscale2otel:ingest_event_freshness_seconds",
            "clamp_min(time() - max by (source, signal) "
            "(last_over_time(tailscale2otel_ingest_last_event_timestamp_seconds[30d])), 0)",
            "Seconds since the greatest accepted event timestamp per source/signal. Use only with "
            "workload-specific staleness thresholds; sparse sources can be legitimately idle.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-keys-expiring-7d",
            "tailscale:device_keys_expiring_7d:count",
            "count((max by (host_id) (tailscale_device_key_expiry_seconds) - time() < 7*86400) and "
            "(max by (host_id) (tailscale_device_key_expiry_seconds) - time() > 0))",
            "Device node keys expiring within 7 days (and not already expired).",
            domain="security",
            paused=True,
        ),
        # --- WU12b: new recording rules ---
        record(
            "ts2o-rec-series-by-group",
            "tailscale2otel:series_active:by_group",
            "sum by (metric_group) (tailscale2otel_series_by_group)",
            "Active series per metric group — the cardinality/cost driver view.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-hard-nat-fraction",
            "tailscale:devices_hard_nat:fraction",
            "sum(tailscale_devices_hard_nat_ratio) / sum(tailscale_devices_count_ratio)",
            "Fraction of fleet devices behind hard NAT.",
            domain="infra",
            paused=True,
        ),
        record(
            "ts2o-rec-api-error-ratio",
            "tailscale2otel:api_requests:error_ratio",
            'sum(rate(tailscale2otel_api_requests_total{http_response_status_code=~"5.."}[5m])) / '
            "clamp_min(sum(rate(tailscale2otel_api_requests_total[5m])), 1)",
            "Tailscale API 5xx error ratio (5m).",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-node-dropped-packets",
            "tailscale:node_dropped_packets:rate5m",
            "sum by (tailscale_node) (rate(tailscaled_outbound_dropped_packets_total[5m]))",
            "Per-node outbound dropped-packet rate (5m).",
            domain="infra",
            paused=True,
        ),
        # --- #406: canonical recordings -----------------------------------------
        # Dimensions here are DELIBERATE, not incidental. Each of these either keeps
        # exactly the label that makes the number actionable, or is aggregated
        # because no label is meaningful — see the per-rule notes.
        record(
            "ts2o-rec-devices-unauthorized",
            "tailscale:devices_unauthorized:count",
            "sum by (tailscale_tailnet) (last_over_time(tailscale_devices_count_ratio"
            '{tailscale_authorized="false", tailscale_external="false"}[10m]))',
            "Internal devices awaiting admin approval, per tailnet. Keeps tailscale_tailnet "
            "because on a multi-tailnet/MSP deployment a summed count hides WHICH tailnet has the "
            "unapproved device, which is the only actionable part. Excludes external (shared-in) "
            "devices on purpose: a device shared from another tailnet is not yours to approve. "
            "Consumed by ts2o-devices-unauthorized (#410), so it ships ENABLED.",
            domain="security",
            paused=False,
        ),
        record(
            "ts2o-rec-export-success-by-signal",
            "tailscale2otel:export:success_ratio",
            "sum by (signal) (rate(tailscale2otel_export_duration_seconds_count"
            '{outcome="success"}[5m])) / '
            "sum by (signal) (rate(tailscale2otel_export_duration_seconds_count[5m]))",
            "OTLP export success ratio per signal. Keeps `signal` because a backend can accept "
            "metrics while rejecting logs, and one blended number averages that away. This is the "
            "per-signal DIAGNOSTIC view; tailscale2otel:sli_delivery:ratio is the deliberately "
            "separate aggregate the SLO burns against.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-scrape-freshness",
            "tailscale2otel:scrape_freshness:seconds",
            "max by (io_m7kni_exporter_collector_name) ("
            '(time() - io_m7kni_exporter_collector_last_success_timestamp_seconds{tailscale2otel_provider!=""}) '
            "or tailscale2otel_scrape_staleness_seconds)",
            "Seconds since each collector's last SUCCESSFUL scrape, computed from "
            "time() - io_m7kni_exporter_collector_last_success_timestamp_seconds (falling back to "
            "tailscale2otel_scrape_staleness_seconds before the first success) so it keeps aging "
            "when a scrape gets stuck. Keeps io_m7kni_exporter_collector_name: bounded (~15 collectors) "
            'and useless aggregated, since "something is stale" is only actionable once it names '
            "the collector.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-objectstore-backlog",
            "tailscale2otel:objectstore_backlog:max",
            "max(tailscale2otel_objectstore_backlog_ratio)",
            "Objects listed but not yet ingested. Fully aggregated — the object-store path is a "
            "single pipeline, so no label is meaningful. A lower bound while "
            "objectstore.scan.truncated is 1.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-direct-byte-fraction",
            "tailscale:direct_path:byte_fraction",
            _path_byte_fraction("direct"),
            "Fleet fraction of bytes carried peer-to-peer. The complement view to "
            "tailscale:derp_relay:byte_fraction and built by the SAME helper, so the two cannot "
            "drift apart. Note the pair does not sum to 1: peer-relay is a third path.",
            domain="infra",
            paused=True,
        ),
        # --- #398: the three SLIs, deliberately SEPARATE ------------------------
        # Availability = the exporter is running. Freshness = collection is current.
        # Delivery = the BACKEND is accepting. Blending them is the failure this
        # issue exists to prevent: a backend outage drives delivery to zero while
        # the exporter and the tailnet are both perfectly healthy, and one blended
        # SLO reports that as "the exporter is failing" and pages the wrong people.
        #
        # All three ship ENABLED because the burn-rate alerts query them. A paused
        # recording rule feeding an alert is a silently dead alert — see
        # test_rules.py's paused-recording gate.
        record(
            "ts2o-rec-sli-availability",
            "tailscale2otel:sli_availability:ratio",
            "max(tailscale2otel_up_ratio)",
            "SLI: the exporter is running and emitting telemetry. Target 99.9%. This is NOT a "
            "statement about the tailnet or the backend.",
            domain="observability",
            paused=False,
        ),
        record(
            "ts2o-rec-sli-freshness",
            "tailscale2otel:sli_freshness:ratio",
            "avg(tailscale2otel_scrape_success_ratio)",
            "SLI: fraction of collectors whose last scrape succeeded — collection is current. "
            "Target 99%. Degrades when the Tailscale API or a single collector is failing, "
            "independently of whether the exporter is up or the backend is reachable.",
            domain="observability",
            paused=False,
        ),
        record(
            "ts2o-rec-sli-delivery",
            "tailscale2otel:sli_delivery:ratio",
            'sum(rate(tailscale2otel_export_duration_seconds_count{outcome="success"}[5m])) / '
            "sum(rate(tailscale2otel_export_duration_seconds_count[5m]))",
            "SLI: the OTLP backend is accepting exports. Target 99%. A drop here is a BACKEND "
            "fault — the exporter and the tailnet are healthy — which is exactly why it is a "
            "separate SLI rather than folded into availability.",
            domain="observability",
            paused=False,
        ),
        # --- #400: cross-source ingestion, with tailnet identity preserved ------
        # tailscale.tailnet is a provider-scoped CONST attribute appended to every
        # emitted metric (internal/telemetry/emitter.go), so it is available here
        # even though the flagship's ingest panels aggregate it away. On a
        # multi-tailnet deployment that aggregation is the problem: "ingest is
        # healthy" across five tailnets can hide one that has gone silent.
        record(
            "ts2o-rec-ingest-records-by-source",
            "tailscale2otel:ingest_records:rate5m",
            "sum by (source, signal, tailscale_tailnet) "
            "(rate(tailscale2otel_ingest_records_total[5m]))",
            "Accepted record rate per ingestion path, signal AND tailnet. `source`="
            "poll|stream|webhook|objectstore, `signal`=flow|audit|webhook. The canonical "
            "cross-source comparison: poll vs HEC vs webhook vs object store on one footing. "
            "Keeps tailscale_tailnet so a single silent tailnet cannot hide behind a healthy "
            "fleet total. Grouping by an absent label is harmless, so this still works when the "
            "operator has disabled the tailnet attribute category.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-ingest-rejected-by-source",
            "tailscale2otel:ingest_rejected:rate5m",
            f"sum by (source, tailscale_tailnet) ({_rates_by_source(_INGEST_REJECTIONS, '5m')})",
            "Rejections per second for each configured stream, webhook, Aperture or object-store "
            "source. The union preserves each source when the others are absent. An empty recorder "
            "placeholder waiting for data is excluded from the rejection rate.",
            domain="observability",
            paused=True,
        ),
        record(
            "ts2o-rec-ingest-freshness-by-tailnet",
            "tailscale2otel:ingest_freshness:by_tailnet",
            "clamp_min(time() - max by (source, signal, tailscale_tailnet) "
            "(last_over_time(tailscale2otel_ingest_last_event_timestamp_seconds[30d])), 0)",
            "Seconds since the newest accepted event, per source, signal AND tailnet. The "
            "per-tailnet companion to tailscale2otel:ingest_event_freshness_seconds, which stays "
            "as the fleet-wide view — both are kept because they answer different questions and "
            "the aggregate is the one an SLO should burn against. Same caveat as the aggregate: "
            "sparse sources are legitimately idle, so use it only with workload-specific "
            "thresholds.",
            domain="observability",
            paused=True,
        ),
    ]

    return [
        ("tailscale2otel-health", health),
        ("tailscale2otel-security", security),
        ("tailscale2otel-integrations", integrations),
        ("tailscale2otel-network", network),
        ("tailscale2otel-recording", recording),
    ]


def check_runbook_coverage():
    """The reverse of runbook_url()'s check: a section nobody links is dead weight
    that reads as coverage. Renaming or deleting a rule is the usual way one
    appears, and only this direction catches it."""
    used = set()
    for _, group in groups():
        for rule in group:
            url = rule.get("annotations", {}).get("runbook_url")
            if url:
                used.add(url[len(RUNBOOK_BASE) :])
    orphans = sorted(runbook_slugs() - used)
    if orphans:
        raise ValueError(
            (
                "docs/runbooks.md has {:d} section(s) no rule links to: {!s}. Either a rule was renamed or "
                "removed, or the section should go."
            ).format(len(orphans), ", ".join(orphans))
        )


# ---------------------------------------------------------------------------
# installable profiles (#389)
# ---------------------------------------------------------------------------
#
# A "profile" answers exactly one question for every rule in the catalogue:
# does it ship paused, and why. `recommended`'s predicate is "keep the
# author's own paused=... value from alert()/record() above", which makes an
# explicit recommended render byte-identical to the default render of the
# current catalogue.
# `baseline` and `strict` are declarative PREDICATES applied AFTER the
# catalogue is built — never a second hand-authored rule list — so a rule's
# classification lives in exactly one place (its `policy=`, and for strict's
# exceptions, STRICT_EXCEPTIONS below) and both the manifests and
# docs/alert-profiles.md read from it.
#
# Threshold/`for` overrides (declarative, keyed by uid; none of the three
# profiles below currently uses one) are routed through godur()/
# _threshold_node() — the SAME construction alert() itself uses — rather than
# mutating an emitted manifest dict, so an override can never produce a shape
# (a bare "5m", a non-numeric threshold) the schema rejects.


class ProfileDecision:
    """One rule's outcome under one profile: whether it ships paused, and the
    single sentence explaining why. Read verbatim by docs/alert-profiles.md,
    so it is required to be a real sentence, not a placeholder."""

    __slots__ = ("paused", "why")

    def __init__(self, paused, why):
        if not why or len(why) < 20:
            raise ValueError("profile decision needs a real explanation, got {!r}".format(why))
        self.paused = bool(paused)
        self.why = why


def _recommended_decide(rule):
    return ProfileDecision(
        rule["paused"],
        "recommended preserves this rule's authored paused= state from build_rules.py; "
        "the explicit profile and the default render are byte-identical for the current "
        "catalogue.",
    )


def _baseline_decide(rule):
    if is_recording(rule):
        return ProfileDecision(
            rule["paused"],
            "baseline classifies ALERT rules by evaluation policy; a recording rule never "
            "pages on its own, so baseline leaves it at its recommended paused state.",
        )
    policy = POLICY_BY_UID[rule["uid"]]
    if policy in ("coverage_critical", "core"):
        return ProfileDecision(
            False,
            "baseline enables only coverage_critical and core policy rules — this rule is policy={!r}, whose signal is emitted by any running exporter with no optional collector, feature, or site-specific threshold required, so it is actionable the moment tailscale2otel starts.".format(
                policy
            ),
        )
    return ProfileDecision(
        True,
        "baseline enables only coverage_critical and core policy rules — this rule is policy={!r}, which needs either an optional collector/feature turned on or a site-specific threshold tuned before it means anything, so baseline ships it paused.".format(
            policy
        ),
    )


# Rules `strict` does NOT enable, each with the reason it stays paused even
# though strict's whole point is "everything else enabled". Keep this list
# SMALL, and each reason a real justification — test_rules.py asserts a `why`
# length, and add others here only with one.
STRICT_EXCEPTIONS = {
    "ts2o-admin-console-timeout": (
        "The maximum inactivity period depends on local policy. Set it before enabling this rule."
    ),
    "ts2o-api-rate-limit-wait-high": (
        "the rule's own description says its 5s threshold IS A PLACEHOLDER pending a real "
        "per-site baseline; enabling it blind pages on a busy tailnet's normal "
        "rate-limiter wait time rather than on an actual problem."
    ),
    "ts2o-ingest-data-stale": (
        "it fires on any legitimately idle sparse ingestion source — a quiet webhook or "
        "audit stream with nothing to report is not a fault, and the rule ships paused "
        "specifically so it is enabled per source/signal pair with a threshold tuned to "
        "that workload."
    ),
    "ts2o-export-volume-high": (
        "its 5000/s threshold is a Grafana Cloud ingest-cost budget tied to one specific "
        "plan, not a correctness signal, so enabling it fleet-wide pages on someone else's "
        "billing tier rather than on a real export problem."
    ),
}


def _strict_decide(rule):
    if rule["uid"] in STRICT_EXCEPTIONS:
        return ProfileDecision(True, "strict exception: " + STRICT_EXCEPTIONS[rule["uid"]])
    return ProfileDecision(
        False,
        "strict enables every rule except the declared exceptions; this rule needs no "
        "optional collector, feature, or site-specific threshold beyond what it already "
        "ships with to be safely enabled.",
    )


ProfileOverride = TypedDict(
    "ProfileOverride",
    {"why": str, "dur": NotRequired[str], "thr": NotRequired[int | float | list[int | float]]},
)
Profile = TypedDict(
    "Profile",
    {
        "decide": Callable[[dict[str, Any]], ProfileDecision],
        "overrides": dict[str, ProfileOverride],
        "exceptions": dict[str, str],
        "rationale": str,
    },
)


def _profiles(profiles: dict[str, Profile]) -> dict[str, Profile]:
    return profiles


PROFILES = _profiles(
    {
        "recommended": {
            "decide": _recommended_decide,
            "overrides": {},
            "exceptions": {},
            "rationale": (
                "Preserves every rule's authored paused state from the current catalogue. An "
                "explicit recommended render is byte-identical to what `--out` produces with "
                "no `--profile` flag."
            ),
        },
        "baseline": {
            "decide": _baseline_decide,
            "overrides": {},
            "exceptions": {},
            "rationale": (
                "The smallest set worth waking someone up to. Enables only coverage_critical "
                "(the exporter itself is down) and core-policy rules (a signal every running "
                "exporter always emits, so its absence is always abnormal) — nothing that "
                "needs an optional collector or feature turned on, and nothing that needs a "
                "site-specific threshold tuned first. Recording rules keep their recommended "
                "paused state; they never page on their own."
            ),
        },
        "strict": {
            "decide": _strict_decide,
            "overrides": {},
            "exceptions": STRICT_EXCEPTIONS,
            "rationale": (
                "Enables every alert and every recording rule EXCEPT the explicit exceptions "
                "below, which stay paused because enabling them blind is actively misleading "
                "rather than merely noisy — a documented placeholder threshold, a per-plan "
                "ingest-cost budget, or a signal that is legitimately absent on a healthy, "
                "idle deployment."
            ),
        },
    }
)


def profile_names():
    return sorted(PROFILES)


def _apply_override(rule, override: ProfileOverride):
    """Return a copy of `rule` with a declarative threshold/`for` override applied.

    Routed through the SAME godur()/_threshold_node() construction alert() itself
    uses for those fields — never a hand-mutated manifest dict — so an override
    can't produce a shape (a bare "5m", a non-numeric threshold) the schema
    rejects. `override` is ``{"why": str, "dur": <short duration>, "thr": <number
    or [lo, hi]>}``; `dur`/`thr` are each optional but `why` is mandatory and must
    be a real sentence, not a placeholder.
    """
    why = override.get("why", "")
    if len(why) <= 30:
        raise ValueError(
            "override for {!r} needs a `why` longer than 30 characters, got {!r}".format(
                rule["uid"], why
            )
        )
    if is_recording(rule):
        raise ValueError(
            "override for {!r}: recording rules have no threshold or `for` to override".format(
                rule["uid"]
            )
        )
    new_rule = dict(rule)
    prom = dict(rule["_prom"])
    if "dur" in override:
        prom["dur"] = override["dur"]
        new_rule["for"] = godur(override["dur"])
    if "thr" in override:
        thr = override["thr"]

        def _is_num(v):
            return isinstance(v, (int, float)) and not isinstance(v, bool)

        thr_ok = _is_num(thr) or (
            isinstance(thr, list) and len(thr) == 2 and all(_is_num(t) for t in thr)
        )
        if not thr_ok:
            raise ValueError(
                "override for {!r}: thr must be a number (or [lo, hi] for within_range), "
                "got {!r} — a non-numeric threshold is exactly the malformed-pipeline shape "
                "this generator exists to make impossible".format(rule["uid"], thr)
            )
        prom["thr"] = thr
        expressions = dict(rule["expressions"])
        expressions["C"] = _threshold_node(prom["op"], thr)
        new_rule["expressions"] = expressions
    new_rule["_prom"] = prom
    return new_rule


def apply_profile(profile_name):
    """``groups()``, with every rule's paused state (and any declared override)
    decided by `profile_name`.

    Returns the same ``[(group_name, [rule, ...]), ...]`` shape as ``groups()``;
    each returned rule additionally carries the generator-internal
    ``_profile_why`` (why it ships enabled/paused under this profile) and
    ``_profile_is_exception`` (True for one of the profile's explicit per-uid
    exceptions) — both stripped before emission like every other ``_``-prefixed
    key (see ``_INTERNAL``).
    """
    if profile_name not in PROFILES:
        raise ValueError(
            "unknown profile {!r}; valid: {}".format(profile_name, ", ".join(profile_names()))
        )
    profile = PROFILES[profile_name]
    decide = profile["decide"]
    overrides = profile["overrides"]
    exceptions = profile["exceptions"]

    out = []
    for group_name, group in groups():
        new_group = []
        for rule in group:
            decision = decide(rule)
            new_rule = dict(rule)
            new_rule["paused"] = decision.paused
            why = decision.why
            override = overrides.get(rule["uid"])
            if override is not None:
                new_rule = _apply_override(new_rule, override)
                new_rule["paused"] = decision.paused
                why = why + " OVERRIDE: " + override["why"]
            new_rule["_profile_why"] = why
            new_rule["_profile_is_exception"] = rule["uid"] in exceptions
            new_group.append(new_rule)
        out.append((group_name, new_group))
    return out


def _profile_report(profile_name):
    """Everything docs/alert-profiles.md needs for one profile, computed from
    ``apply_profile()`` so the page can never drift from the generator's own
    decisions."""
    alerts_enabled = alerts_paused = rec_enabled = rec_paused = 0
    exceptions, overrides, rows = [], [], []
    profile = PROFILES[profile_name]
    for _, group in apply_profile(profile_name):
        for rule in group:
            kind = "recording" if is_recording(rule) else "alert"
            enabled = not rule["paused"]
            if kind == "alert":
                if enabled:
                    alerts_enabled += 1
                else:
                    alerts_paused += 1
            else:
                if enabled:
                    rec_enabled += 1
                else:
                    rec_paused += 1
            why = rule["_profile_why"]
            if not why:
                raise ValueError(
                    "{}: profile {!r} produced an empty explanation".format(
                        rule["uid"], profile_name
                    )
                )
            rows.append((rule["uid"], rule["title"], kind, enabled, why))
            if rule["_profile_is_exception"]:
                exceptions.append((rule["uid"], rule["title"], why))
            if rule["uid"] in profile["overrides"]:
                overrides.append(
                    (rule["uid"], rule["title"], profile["overrides"][rule["uid"]]["why"])
                )
    return {
        "rationale": profile["rationale"],
        "alerts_enabled": alerts_enabled,
        "alerts_paused": alerts_paused,
        "recording_enabled": rec_enabled,
        "recording_paused": rec_paused,
        "exceptions": sorted(exceptions),
        "overrides": sorted(overrides),
        "rows": sorted(rows),
    }


_DOC_HEADER = """\
---
title: Alert Profiles
description: Installable alert profiles (baseline/recommended/strict) and how to materialize one
kind: reference
reader: operator
---

# Alert installation profiles

<!-- GENERATED FILE. Do not hand-edit — regenerate with:
       uv run --locked python deploy/alerts/gen/build_rules.py --docs-out docs/alert-profiles.md
     (or `just gen dashboards`, which regenerates this alongside
     deploy/alerts/grafana-managed/). Content is derived entirely from the PROFILES
     table and each rule's evaluation policy in deploy/alerts/gen/build_rules.py; a
     unittest in deploy/alerts/gen/test_rules.py fails the build if this file drifts.

     Recording-rule descriptions are surfaced in the generated catalogue below. The
     Grafana RecordingRule schema deliberately has no description/annotations field,
     so the manifests retain their exact schema while this page remains operator-visible.

     The deploy/alerts/README.md link below is ABSOLUTE on purpose: this page is published
     to the docs hub, which builds Zensical with strict = true, and deploy/ is outside docs/
     so a relative ../deploy/... target is a broken link there and fails that build. It has
     been hand-fixed in the generated file and silently regenerated away twice (18f38cb,
     45e489c, 3843477) — fix it HERE, never in docs/alert-profiles.md. -->

tailscale2otel's Grafana-managed alert catalogue (see
[deploy/alerts/README.md](https://github.com/rknightion/tailscale2otel/blob/main/deploy/alerts/README.md)) ships one committed manifest set:
the **recommended** profile below, which is also the default render of the current catalogue. `baseline` and
`strict` are alternative *installable* profiles — materialize either on demand with:

```sh
uv run --locked python deploy/alerts/gen/build_rules.py --profile <name> --out <dir>
gcx resources push -p <dir>
```

Neither `baseline` nor `strict` is committed to this repository: three near-duplicate
copies of ~120 manifests would bury every real diff behind profile-only churn, so
materializing another profile is a command, not a checked-in directory.
"""


def _recording_doc_rows():
    """Return recording-rule descriptions and profile states for the generated docs."""
    recordings = {
        rule["uid"]: rule for _, group in groups() for rule in group if is_recording(rule)
    }
    states = {}
    for profile_name in profile_names():
        states[profile_name] = {
            rule["uid"]: ("enabled" if not rule["paused"] else "paused")
            for _, group in apply_profile(profile_name)
            for rule in group
            if is_recording(rule)
        }
    return [
        (uid, rule["metric"], rule["_desc"], [states[name][uid] for name in profile_names()])
        for uid, rule in sorted(recordings.items())
    ]


_COORDINATION_COVERAGE_DOC = """\
## Lease coordination coverage

`CoordinationNoLeader`, `CoordinationSplitBrain`, and `CoordinationNoStandby`
aggregate the current leadership gauge by Lease and namespace.
`CoordinationFlapping` aggregates the completed-handover counter on the same
boundary. All four are enabled advisory rules with no `page` label: observe their
behaviour before raising their notification tier. The dashboard retains the
identity and state detail needed to identify the contenders.

`CoordinationFlapping` uses the explicit monotonic
`tailscale2otel_coordination_handovers_total` counter rather than applying `changes()`
to the synchronous last-value leadership gauge. It fires after three completed
handovers within 15m remain above threshold for 5m: one controlled replacement plus
one recovery transition stays quiet, while a third is repeated churn. Initial Lease
observations and process restarts emit zero and do not count as handovers.

TSO-0119 now exposes process-level coordination telemetry on standby and stepped-down
Prometheus pull endpoints while keeping collector telemetry leader-only. `CoordinationNoStandby`
therefore counts identities whose all-state leader-gauge sum remains zero; it does not
select a raw `coordination_state="standby"` series, because a promoted leader retains
that old zero-valued state under synchronous last-value aggregation. Its 10m `for`
window deliberately waits through the backend's stale samples after a replica loss.
"""


def generate_alert_profiles_doc():
    """The full docs/alert-profiles.md content, as a string."""
    lines = [_DOC_HEADER]
    for name in profile_names():
        report = _profile_report(name)
        lines.append("\n## `{}`\n".format(name))
        lines.append("\n{}\n".format(report["rationale"]))
        lines.append(
            (
                "\n- Alert rules: **{:d} enabled**, {:d} paused\n"
                "- Recording rules: **{:d} enabled**, {:d} paused\n"
            ).format(
                report["alerts_enabled"],
                report["alerts_paused"],
                report["recording_enabled"],
                report["recording_paused"],
            )
        )
        if report["exceptions"]:
            lines.append("\nExplicit exceptions (stay paused, with a reason):\n\n")
            for uid, title, why in report["exceptions"]:
                lines.append("- `{}` ({}) — {}\n".format(uid, title, why))
        if report["overrides"]:
            lines.append("\nThreshold/`for` overrides:\n\n")
            for uid, title, why in report["overrides"]:
                lines.append("- `{}` ({}) — {}\n".format(uid, title, why))
    lines.append("\n" + _COORDINATION_COVERAGE_DOC)
    lines.append("\n## Recording rules\n\n")
    lines.append(
        "These derived series are written by the recording-rule catalogue. The descriptions "
        "below explain what each series means; profile state is shown so an operator can tell "
        "whether it is active after materializing a profile.\n\n"
    )
    lines.append("| UID | Recorded metric | baseline | recommended | strict | Description |\n")
    lines.append("|---|---|---|---|---|---|\n")
    for uid, metric, desc, states in _recording_doc_rows():
        # Descriptions are authored as prose, but escaping a pipe here keeps a future
        # description from silently corrupting the generated table.
        safe_desc = desc.replace("|", "\\|").replace("\n", " ")
        lines.append(
            "| `{}` | `{}` | {} | {} | {} | {} |\n".format(
                uid, metric, states[0], states[1], states[2], safe_desc
            )
        )
    return "".join(lines)


def emit_alert_profiles_doc(path):
    text = generate_alert_profiles_doc()
    with open(path, "w", encoding="utf-8") as f:
        f.write(text)
    return text


# ---------------------------------------------------------------------------
# emit: the shipped artifact — one manifest per rule under grafana-managed/
# ---------------------------------------------------------------------------

RULE_API = "rules.alerting.grafana.app/v0alpha1"
FOLDER_API = "folder.grafana.app/v1beta1"
FOLDER_TITLE = "tailscale2otel Alerts"

# Keys in a catalogue entry that are generator-internal and must never be
# emitted. `_profile_why`/`_profile_is_exception` are attached by
# apply_profile(), never by alert()/record() themselves, so they are only ever
# present on a profile-applied rule — but they are listed here too so
# emit_grafana_managed() (which always goes through apply_profile()) never
# leaks them.
_INTERNAL = ("uid", "_prom", "_desc", "_profile_why", "_profile_is_exception")


def _retarget_datasources(spec, prom_uid, loki_uid):
    uid_map = {PROM: prom_uid, LOKI: loki_uid}
    if "targetDatasourceUID" in spec and spec["targetDatasourceUID"] in uid_map:
        spec["targetDatasourceUID"] = uid_map[spec["targetDatasourceUID"]]

    expressions = spec.get("expressions")
    if not isinstance(expressions, dict):
        return
    new_expressions = {}
    for ref_id, node in expressions.items():
        if isinstance(node, dict) and node.get("datasourceUID") in uid_map:
            new_uid = uid_map[node["datasourceUID"]]
            new_node = dict(node)
            new_node["datasourceUID"] = new_uid
            model = new_node.get("model")
            if isinstance(model, dict):
                new_model = dict(model)
                ds = new_model.get("datasource")
                if isinstance(ds, dict) and ds.get("uid") in uid_map:
                    new_ds = dict(ds)
                    new_ds["uid"] = new_uid
                    new_model["datasource"] = new_ds
                new_node["model"] = new_model
            new_expressions[ref_id] = new_node
        else:
            new_expressions[ref_id] = node
    spec["expressions"] = new_expressions


def _manifest(rule, prom_uid=PROM, loki_uid=LOKI):
    kind = "RecordingRule" if is_recording(rule) else "AlertRule"
    spec = {k: v for k, v in rule.items() if k not in _INTERNAL}
    if prom_uid != PROM or loki_uid != LOKI:
        _retarget_datasources(spec, prom_uid, loki_uid)
    return {
        "apiVersion": RULE_API,
        "kind": kind,
        "metadata": {
            "name": rule["uid"],
            # The folder is addressed twice on purpose: gcx routes on the label,
            # the API stores the annotation. Emitting only one lands the rule in
            # the default folder without complaint.
            "annotations": {"grafana.app/folder": FOLDER},
            "labels": {"grafana.app/folder": FOLDER},
        },
        "spec": spec,
    }


def _write_json(path, doc):
    # sort_keys + a trailing newline: two runs must be byte-identical, and a
    # file without a final newline makes every future diff touch the last line.
    with open(path, "w", encoding="utf-8") as f:
        json.dump(doc, f, indent=2, sort_keys=True)
        f.write("\n")


def emit_grafana_managed(outdir, profile="recommended", prom_uid=PROM, loki_uid=LOKI):
    """Write the manifest directory for `profile`. Returns the list of paths written.

    `profile="recommended"` (the default) reproduces exactly what this generator
    has always emitted — see `_recommended_decide`.
    """
    if not prom_uid or not prom_uid.strip():
        raise ValueError("prom_uid must be a non-empty datasource UID")
    if not loki_uid or not loki_uid.strip():
        raise ValueError("loki_uid must be a non-empty datasource UID")
    check_runbook_coverage()
    os.makedirs(outdir, exist_ok=True)
    # Clear first, so a renamed or deleted rule cannot linger as a stale file
    # that `gcx resources push` would happily keep re-creating.
    for stale in os.listdir(outdir):
        if stale.endswith(".json"):
            os.remove(os.path.join(outdir, stale))

    written = []
    folder_path = os.path.join(outdir, "_folder.json")
    _write_json(
        folder_path,
        {
            "apiVersion": FOLDER_API,
            "kind": "Folder",
            "metadata": {"name": FOLDER},
            "spec": {"title": FOLDER_TITLE},
        },
    )
    written.append(folder_path)

    for _, group in apply_profile(profile):
        for rule in group:
            path = os.path.join(outdir, "{}.json".format(rule["uid"]))
            _write_json(path, _manifest(rule, prom_uid=prom_uid, loki_uid=loki_uid))
            written.append(path)
    return written


# ---------------------------------------------------------------------------
# emit: the supported Prometheus-compatible rendering (--prom-out)
# ---------------------------------------------------------------------------
#
# This is committed at deploy/alerts/prometheus/tailscale2otel.rules.yaml for
# Prometheus, Mimir, and Cortex rulers. It also lets `promtool test rules`
# execute the shipped expressions against synthetic series. It has already
# earned its keep — it proved that dropping the `> 0` guard on a key-expiry rule
# makes every long-dead host alert forever.

_WORD = re.compile(r"[A-Za-z0-9]+")


def prom_alertname(title):
    """CamelCase alert name for a rule title.

    promtool fixtures address a rule by name, and the manifest `title` ("Exporter
    down") is prose. Derived rather than hand-listed so a retitled rule cannot
    quietly stop being covered by its fixture — the fixture fails to match instead.
    """
    parts = []
    for word in _WORD.findall(title):
        parts.append(word if word[:1].isupper() else word[:1].upper() + word[1:])
    name = "".join(parts)
    if not name or not name[0].isalpha():
        raise ValueError("cannot derive a promtool alert name from {!r}".format(title))
    return name


def _num(v):
    return str(int(v)) if isinstance(v, (int, float)) and float(v).is_integer() else repr(v)


def _prom_expr(rule):
    p = rule["_prom"]
    expr, op, thr = p["expr"], p["op"], p["thr"]
    if op == "gt":
        out = "({}) > {}".format(expr, _num(thr))
    elif op == "lt":
        out = "({}) < {}".format(expr, _num(thr))
    elif op == "within_range":
        lo, hi = thr
        out = "(({}) > {}) < {}".format(expr, _num(lo), _num(hi))
    else:
        raise ValueError("no Prometheus rendering for threshold op {!r}".format(op))
    if p["policy"] == "coverage_critical":
        # Grafana says "absence is the alert" with noDataState: Alerting, which
        # Prometheus has no equivalent for. `or absent(...)` is the faithful
        # translation; without it the rendering silently drops the semantics the
        # absent() fixture case exists to prove.
        out = "({}) or absent({})".format(out, expr)
    return out


def build_prom_rules(profile="recommended"):
    check_runbook_coverage()
    out = []
    for name, group in apply_profile(profile):
        rendered = []
        for rule in group:
            if rule["_prom"]["ds"] != PROM:
                continue  # LogQL: promtool cannot parse it
            if is_recording(rule):
                rendered.append(
                    {
                        "record": rule["metric"],
                        "expr": rule["_prom"]["expr"],
                        "labels": rule["labels"],
                    }
                )
            else:
                # Only `summary` and `runbook_url` are carried. promtool's
                # exp_annotations is an EXACT match over the whole map, so every
                # annotation here has to be restated verbatim in every fixture:
                #  * the panel links renumber whenever a panel is inserted into
                #    the generated dashboard, which would break every fixture on
                #    an unrelated dashboard edit;
                #  * `description` is a paragraph of prose, and pasting it into a
                #    fixture buys nothing the summary does not already prove
                #    (both carry the same `{{ $labels.* }}` templating).
                # The shipped manifests keep all of it; this file is a fixture.
                annotations = {
                    k: v for k, v in rule["annotations"].items() if k in ("summary", "runbook_url")
                }
                rendered.append(
                    {
                        "alert": prom_alertname(rule["title"]),
                        "expr": _prom_expr(rule),
                        "for": rule["_prom"]["dur"],
                        "labels": rule["labels"],
                        "annotations": annotations,
                    }
                )
        if rendered:
            out.append({"name": name, "rules": rendered})
    return {"groups": out}


_PROM_HEADER = """\
# GENERATED — supported Prometheus-compatible alert and recording rules.
#
# This is the committed recommended-profile artifact for Prometheus, Mimir, and
# Cortex rulers. Regenerate it with:
#   just gen promrules
#
# It contains every Prometheus-backed rule in the catalogue, including recording
# rules and runbook_url annotations. Loki-backed rules are omitted because a
# Prometheus ruler cannot parse LogQL. Prometheus has no Grafana-equivalent
# per-rule `paused` field, so loading this file evaluates every included rule.
# Use deploy/alerts/grafana-managed/ when you need Grafana's paused state or
# Loki-backed rules.
"""


def emit_prom_rules(path, profile="recommended"):
    doc = build_prom_rules(profile)
    with open(path, "w", encoding="utf-8") as f:
        f.write(_PROM_HEADER)
        f.write(yamlify(doc) + "\n")
    return doc


def main():
    ap = argparse.ArgumentParser(
        description="Generate the tailscale2otel Grafana-managed rule manifests."
    )
    ap.add_argument(
        "--out",
        metavar="DIR",
        help="directory to write the rules.alerting.grafana.app manifests into "
        "(one JSON per rule + _folder.json). Existing *.json are deleted first.",
    )
    ap.add_argument(
        "--prom-out",
        metavar="FILE",
        help="ALSO render the supported Prometheus-compatible rule file to FILE. "
        "Commit the recommended artifact at deploy/alerts/prometheus/; Loki "
        "rules are omitted and Prometheus cannot represent per-rule pauses.",
    )
    ap.add_argument(
        "--docs-out",
        metavar="FILE",
        help="write the generated docs/alert-profiles.md installation-profile guide "
        "to FILE. Independent of --profile: it always documents all profiles.",
    )
    ap.add_argument(
        "--profile",
        choices=profile_names(),
        default="recommended",
        help="which installable profile --out/--prom-out materialize (default: "
        "%(default)s, today's shipped starter set — this is the compatibility "
        "profile and is byte-identical to the default render of the current catalogue).",
    )
    ap.add_argument(
        "--prom-uid",
        metavar="UID",
        default=None,
        help="Prometheus datasource UID to emit into --out manifests (default: {!s}).".format(PROM),
    )
    ap.add_argument(
        "--loki-uid",
        metavar="UID",
        default=None,
        help="Loki datasource UID to emit into --out manifests (default: {!s}).".format(LOKI),
    )
    args = ap.parse_args()
    if not args.out and not args.prom_out and not args.docs_out:
        ap.error(
            "nothing to do: pass --out (the shipped manifests), --prom-out (test fixture) "
            "and/or --docs-out (the alert-profiles.md page)"
        )
    if (args.prom_uid is not None or args.loki_uid is not None) and not args.out:
        ap.error("--prom-uid and --loki-uid require --out")
    prom_uid = PROM if args.prom_uid is None else args.prom_uid
    loki_uid = LOKI if args.loki_uid is None else args.loki_uid
    if not prom_uid.strip():
        ap.error("--prom-uid must be non-empty")
    if not loki_uid.strip():
        ap.error("--loki-uid must be non-empty")

    n_alert = sum(1 for _, rs in groups() for r in rs if not is_recording(r))
    n_rec = sum(1 for _, rs in groups() for r in rs if is_recording(r))

    if args.out:
        written = emit_grafana_managed(args.out, args.profile, prom_uid=prom_uid, loki_uid=loki_uid)
        profiled = apply_profile(args.profile)
        n_paused = sum(1 for _, rs in profiled for r in rs if r["paused"])
        n_panel = sum(
            1 for _, rs in profiled for r in rs if "__panelId__" in r.get("annotations", {})
        )
        tally = {name: 0 for name in POLICY}
        for policy in POLICY_BY_UID.values():
            tally[policy] += 1
        print(
            "wrote {:d} manifests to {!s}  (profile={!s}, {:d} alert rules, {:d} recording rules, {:d} paused)".format(
                len(written), args.out, args.profile, n_alert, n_rec, n_paused
            )
        )
        print("  policy: {}".format(", ".join(("{!s}={:d}".format(k, tally[k])) for k in POLICY)))
        print(
            "  links:  runbook={:d}/{:d} over {:d} sections, panel={:d}/{:d}".format(
                n_alert, n_alert, len(runbook_slugs()), n_panel, n_alert
            )
        )
        print("  push:   gcx resources push -p {}".format(args.out))

    if args.prom_out:
        doc = emit_prom_rules(args.prom_out, args.profile)
        n = sum(len(g["rules"]) for g in doc["groups"])
        print(
            "wrote {!s}  (profile={!s}, {:d} Prometheus-compatible rules)".format(
                args.prom_out, args.profile, n
            )
        )

    if args.docs_out:
        emit_alert_profiles_doc(args.docs_out)
        print(
            "wrote {}  (alert-profile installation guide, documents all profiles)".format(
                args.docs_out
            )
        )


if __name__ == "__main__":
    main()
