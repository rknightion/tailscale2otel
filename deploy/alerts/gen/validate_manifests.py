"""Validate the generated Grafana-managed manifests under deploy/alerts/grafana-managed/.

Exits 1 if any file is not well-formed JSON, carries the wrong apiVersion/kind, or
violates one of the field rules below — so a hand-edited or stale manifest cannot
ship silently. Wired into deploy/alerts/gen/test_rules.py, which CI already runs
via `uv run --locked python -m unittest discover -s deploy/alerts/gen`.

Expected shapes:
  * ``_folder.json``   -> folder.grafana.app/v1beta1, kind Folder
  * every other *.json -> rules.alerting.grafana.app/v0alpha1,
                          kind AlertRule or RecordingRule

The rules worth having a validator for at all — each one is a mistake that every
other local check accepts and the API rejects at push time, or worse, accepts and
then ignores:

  * **State casing.** BOTH ``noDataState`` and ``execErrState`` spell the OK state
    ``"Ok"``. ``"OK"`` is rejected outright. CORRECTED 2026-07-27: this file
    previously asserted the two fields differed, allowing ``"OK"`` for
    ``execErrState`` — so it validated the mistake against itself and 19 rules
    passed every offline check and then failed to deploy with
    ``spec.execErrState: Invalid value: "OK"``. A validator written from the same
    belief as the generator cannot catch that belief being wrong; only a real
    push can, because ``gcx resources validate`` explicitly does not check the
    spec server-side.
  * **``metadata.name`` must be a legal Grafana UID** — <=40 chars, ``[A-Za-z0-9_-]``.
    An over-long or oddly-punctuated slug is rejected per-resource, so a push
    "succeeds" having quietly skipped one rule.
  * **``__dashboardUid__``/``__panelId__`` come as a pair or not at all**, and
    ``__panelId__`` is a STRING. A lone half produces a dead "view panel" link.
  * **RecordingRule carries none of the alert-only fields.** Its v0alpha1 spec is
    ``additionalProperties: false`` over exactly
    ``{title, trigger, metric, expressions, targetDatasourceUID, labels, paused}``
    — notably it has no ``annotations`` and no ``for``.

Run from the repository: uv run --locked python deploy/alerts/gen/validate_manifests.py [DIR]
"""

import json
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
DEFAULT_DIR = os.path.join(os.path.dirname(HERE), "grafana-managed")

FOLDER_API = "folder.grafana.app/v1beta1"
RULE_API = "rules.alerting.grafana.app/v0alpha1"
RULE_KINDS = ("AlertRule", "RecordingRule")

NODATA_STATES = {"NoData", "Ok", "Alerting", "KeepLast"}
EXECERR_STATES = {"Error", "Alerting", "Ok", "KeepLast"}

# Grafana UID rules. 40 is a hard cap server-side.
UID_RE = re.compile(r"^[A-Za-z0-9_-]{1,40}$")

# Go duration strings, the only form this API accepts for `for` and for
# relativeTimeRange bounds.
GODUR_RE = re.compile(r"^(?:0s|(?:\d+h)?(?:\d+m)?\d+s)$")

ALERT_SPEC_KEYS = {
    "title",
    "trigger",
    "noDataState",
    "execErrState",
    "expressions",
    "for",
    "keepFiringFor",
    "labels",
    "annotations",
    "paused",
    "missingSeriesEvalsToResolve",
    "notificationSettings",
    "panelRef",
}
RECORDING_SPEC_KEYS = {
    "title",
    "trigger",
    "metric",
    "expressions",
    "targetDatasourceUID",
    "labels",
    "paused",
}
# Fields that mean "this is an alert" and are therefore nonsense on a recording
# rule. Listed explicitly (rather than relying on the key-set check alone) so the
# error message names the actual mistake.
ALERT_ONLY = (
    "condition",
    "noDataState",
    "execErrState",
    "for",
    "annotations",
    "notificationSettings",
    "keepFiringFor",
)


def _check_rule_spec(name, kind, spec, errors):
    keys = ALERT_SPEC_KEYS if kind == "AlertRule" else RECORDING_SPEC_KEYS
    unknown = sorted(set(spec) - keys)
    if unknown:
        errors.append(
            "{}: {} spec carries unknown field(s) {} — the v0alpha1 schema is "
            "additionalProperties:false and rejects the whole resource".format(
                name, kind, ", ".join(unknown)
            )
        )
    if not spec.get("title"):
        errors.append("{}: spec.title is empty".format(name))
    trigger = spec.get("trigger")
    if not isinstance(trigger, dict) or not trigger.get("interval"):
        errors.append(
            "{}: spec.trigger.interval is missing — the rule would never evaluate".format(name)
        )
    exprs = spec.get("expressions")
    if not isinstance(exprs, dict) or not exprs:
        errors.append(
            "{}: spec.expressions must be a non-empty map keyed by refId (the provisioning format's `data` ARRAY is a different schema)".format(
                name
            )
        )
        return
    for ref, node in exprs.items():
        if not isinstance(node, dict) or "model" not in node:
            errors.append("{}: expression {} has no model".format(name, ref))
            continue
        if node["model"].get("refId") != ref:
            errors.append(
                "{}: expression {} has model.refId {!r} — the map key and the refId "
                "must agree".format(name, ref, node["model"].get("refId"))
            )
        rtr = node.get("relativeTimeRange")
        if rtr is not None:
            for bound in ("from", "to"):
                value = rtr.get(bound)
                if not isinstance(value, str) or not GODUR_RE.match(value):
                    errors.append(
                        "{}: expression {} relativeTimeRange.{} = {!r} is not a Go duration string (this API does not take integer seconds)".format(
                            name, ref, bound, value
                        )
                    )
    sources = [ref for ref, node in exprs.items() if isinstance(node, dict) and node.get("source")]
    if len(sources) != 1:
        errors.append(
            '{!s}: exactly one expression must carry "source": true (found {:d}) — this API has no separate `condition` field, so without it the rule imports with nothing to evaluate'.format(
                name, len(sources)
            )
        )


def _check_alert(name, spec, errors):
    nds = spec.get("noDataState")
    if nds not in NODATA_STATES:
        errors.append(
            '{}: invalid spec.noDataState {!r}, must be one of {}. Note the casing: "Ok", NOT "OK" — "OK" is the apiVersion:1 provisioning spelling and makes the rule un-deployable.'.format(
                name, nds, sorted(NODATA_STATES)
            )
        )
    ees = spec.get("execErrState")
    if ees not in EXECERR_STATES:
        errors.append(
            '{}: invalid spec.execErrState {!r}, must be one of {} (note this one IS "OK", not "Ok" — the two fields disagree)'.format(
                name, ees, sorted(EXECERR_STATES)
            )
        )
    dur = spec.get("for")
    if dur is not None and not GODUR_RE.match(str(dur)):
        errors.append(
            '{}: spec.for = {!r} is not a Go duration string ("5m" is not accepted; "5m0s" is)'.format(
                name, dur
            )
        )

    annotations = spec.get("annotations") or {}
    dash, panel = annotations.get("__dashboardUid__"), annotations.get("__panelId__")
    if (dash is None) != (panel is None):
        errors.append(
            "{}: __dashboardUid__ and __panelId__ must appear together or not at all (got __dashboardUid__={!r}, __panelId__={!r}); a lone half is a dead link".format(
                name, dash, panel
            )
        )
    if panel is not None and not isinstance(panel, str):
        errors.append(
            "{}: __panelId__ = {!r} must be a STRING; annotation values are typed as strings and a number is dropped".format(
                name, panel
            )
        )
    if not annotations.get("summary"):
        errors.append(
            "{}: no summary annotation — the notification would have no subject".format(name)
        )
    if not annotations.get("runbook_url"):
        errors.append("{}: no runbook_url annotation".format(name))
    for key, value in annotations.items():
        if not isinstance(value, str):
            errors.append("{}: annotation {} is {!r}, not a string".format(name, key, value))


def _check_recording(name, spec, errors):
    present = [f for f in ALERT_ONLY if f in spec]
    if present:
        errors.append(
            "{}: RecordingRule carries alert-only field(s) {}. A recording rule has no "
            "alert state, no runbook and no notification, and the v0alpha1 spec has no "
            "`annotations` at all.".format(name, ", ".join(present))
        )
    if not spec.get("metric"):
        errors.append("{}: RecordingRule has no spec.metric".format(name))
    if not spec.get("targetDatasourceUID"):
        errors.append(
            "{}: RecordingRule has no spec.targetDatasourceUID (required — it is where the recorded series is written)".format(
                name
            )
        )


def validate_dir(directory):
    """Return a list of human-readable problems. Empty list means valid."""
    directory = str(directory)
    try:
        names = sorted(n for n in os.listdir(directory) if n.endswith(".json"))
    except OSError as err:
        return ["cannot read {}: {}".format(directory, err)]
    if not names:
        return [
            "no manifests found in {} — an empty directory must not read as a pass".format(
                directory
            )
        ]

    errors = []
    saw_folder = False
    seen_uids = {}
    for name in names:
        path = os.path.join(directory, name)
        try:
            with open(path, encoding="utf-8") as f:
                doc = json.load(f)
        except (OSError, ValueError) as err:
            errors.append("{}: not well-formed JSON: {}".format(name, err))
            continue
        if not isinstance(doc, dict):
            errors.append("{}: top level is {}, not an object".format(name, type(doc).__name__))
            continue

        api, kind = doc.get("apiVersion"), doc.get("kind")
        metadata = doc.get("metadata") or {}
        uid = metadata.get("name")

        if name == "_folder.json":
            saw_folder = True
            if api != FOLDER_API or kind != "Folder":
                errors.append(
                    "{}: expected apiVersion {} / kind Folder, got {} / {}".format(
                        name, FOLDER_API, api, kind
                    )
                )
            if not (doc.get("spec") or {}).get("title"):
                errors.append("{}: folder has no spec.title".format(name))
            if not uid or not UID_RE.match(str(uid)):
                errors.append("{}: metadata.name {!r} is not a legal folder UID".format(name, uid))
            continue

        if api != RULE_API:
            errors.append("{}: expected apiVersion {}, got {!r}".format(name, RULE_API, api))
        if kind not in RULE_KINDS:
            errors.append("{}: expected kind in {}, got {!r}".format(name, list(RULE_KINDS), kind))
            continue

        if not uid or not UID_RE.match(str(uid)):
            errors.append(
                "{}: metadata.name {!r} is not a legal Grafana UID (<=40 chars, [A-Za-z0-9_-])".format(
                    name, uid
                )
            )
        else:
            if uid in seen_uids:
                errors.append(
                    "{}: metadata.name {!r} is already used by {}".format(name, uid, seen_uids[uid])
                )
            seen_uids[uid] = name
            if name != "{}.json".format(uid):
                errors.append(
                    "{}: filename does not match metadata.name {!r}; the emitter names files after the uid so a rename cannot leave a stale twin".format(
                        name, uid
                    )
                )
        for where in ("annotations", "labels"):
            if (metadata.get(where) or {}).get("grafana.app/folder") is None:
                errors.append(
                    "{}: metadata.{} is missing grafana.app/folder — the rule would land in the default folder".format(
                        name, where
                    )
                )

        spec = doc.get("spec")
        if not isinstance(spec, dict):
            errors.append("{}: spec is missing or not an object".format(name))
            continue
        _check_rule_spec(name, kind, spec, errors)
        if kind == "AlertRule":
            _check_alert(name, spec, errors)
        else:
            _check_recording(name, spec, errors)

    if not saw_folder:
        errors.append(
            "_folder.json is missing — the folder manifest must be present, and it must "
            "be pushed before the rules that reference it"
        )
    return errors


def main(argv):
    directory = argv[1] if len(argv) > 1 else DEFAULT_DIR
    errors = validate_dir(directory)
    if errors:
        print("Grafana-managed manifest validation failed:", file=sys.stderr)
        for e in errors:
            print("  - {}".format(e), file=sys.stderr)
        return 1
    count = len([n for n in os.listdir(directory) if n.endswith(".json")])
    print("validated {:d} grafana-managed manifests in {!s}: OK".format(count, directory))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
