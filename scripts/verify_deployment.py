#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.15"
# ///
"""Post-deployment smoke verification: compare what is DEPLOYED with what this repo ships.

The verifier reads Grafana and prints a sanitised comparison. `gcx resources push` is
additive, so an orphaned rule keeps evaluating on the stack after it is removed from the
repo. The comparison identifies rules that still need to be removed from the stack.

Usage:
    uv run --locked python scripts/verify_deployment.py
    uv run --locked python scripts/verify_deployment.py --context NAME
    uv run --locked python scripts/verify_deployment.py --json
    uv run --locked python scripts/verify_deployment.py --keep <dir>

Exit codes:
    0  deployed state matches the repo
    1  drift found (missing, orphaned, or differing rules)
    2  could not talk to Grafana (gcx missing, not logged in, offline)

Requires `gcx` on PATH and an authenticated context (`gcx config check --context <name>`). Only stdlib
Python is used; there is no network access except through gcx itself.

Retention. The verifier removes the temporary raw pull on completion, failure or
interruption with Ctrl+C. --keep DIR saves only the sanitised comparison as
DIR/verify-summary.json after both pulls complete, even when the comparison finds drift.
The comparison contains the context name, verification counts, managed rule names
and the names of changed fields. Pulled expressions, annotation values and identifiers
such as folder and datasource UIDs are excluded from the comparison.
"""

import argparse
import glob
import json
import os
import shutil
import subprocess
import sys
import tempfile

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
SHIPPED = os.path.join(REPO, "deploy", "alerts", "grafana-managed")

# The repo's rules are all prefixed. Anything else on the stack belongs to another pack
# and is none of our business — an orphan check that flagged unrelated rules would be
# noise, and worse, would tempt someone into deleting someone else's alerting.
PREFIX = "ts2o-"

# Fields worth comparing between deployed and shipped. Deliberately NOT the whole spec:
# Grafana adds server-side fields (uid, version, timestamps, provenance) that differ on
# every pull and would make everything look drifted. These are the ones that change
# BEHAVIOUR, which is what a smoke check is for.
COMPARED = ("title", "noDataState", "execErrState", "for", "paused", "labels")


def die(msg, code=2):
    print(f"verify_deployment: {msg}", file=sys.stderr)
    raise SystemExit(code)


def run(cmd, cwd=None):
    try:
        return subprocess.run(cmd, cwd=cwd, capture_output=True, text=True, check=False)
    except FileNotFoundError:
        die(f"`{cmd[0]}` not found on PATH")
        raise  # unreachable; die() exits, but keeps control flow explicit


def gcx_command(context, *args):
    """Build a gcx command, pinning an explicit context when supplied."""
    command = ["gcx"]
    if context:
        command.extend(["--context", context])
    command.extend(args)
    return command


def current_context(context=None):
    """Return gcx's selected context, accepting plain and agent output."""
    p = run(gcx_command(context, "config", "current-context"))
    if p.returncode != 0:
        die(f"gcx could not determine the current context:\n{(p.stdout or p.stderr).strip()}")

    name = ""
    for line in p.stdout.splitlines():
        value = line.strip()
        if not value:
            continue
        try:
            doc = json.loads(value)
        except ValueError:
            # Normal gcx output is the context name on one line. Keep the
            # fallback deliberately conservative so an error/status sentence
            # cannot become a context argument by accident.
            if not value.startswith(("Error:", "WARNING:", "warn:")):
                name = value
            continue
        if isinstance(doc, dict):
            name = doc.get("current-context", doc.get("current_context", name))

    if not name:
        die("gcx returned no current context")
    return name


def check_gcx(context=None):
    if shutil.which("gcx") is None:
        die("gcx is not installed — see docs for the deployment workflow")
    name = current_context(context)
    if context:
        command = gcx_command(name, "config", "check")
    else:
        command = ["gcx", "config", "check", "--context", name]
    p = run(command)
    if p.returncode != 0 or "Connectivity: online" not in p.stdout:
        die(
            f"gcx cannot reach Grafana (not logged in, or offline):\n{(p.stdout or p.stderr).strip()}"
        )
    return name


def load_shipped():
    out = {}
    for path in glob.glob(os.path.join(SHIPPED, "*.json")):
        with open(path, encoding="utf-8") as f:
            doc = json.load(f)
        if doc.get("kind") not in ("AlertRule", "RecordingRule"):
            continue  # the folder manifest
        out[doc["metadata"]["name"]] = doc
    if not out:
        die(f"no shipped manifests under {SHIPPED} — run just gen", code=2)
    return out


#: The apiVersion this repo emits. Ask for it explicitly because gcx's default
#: can select a newer version that cannot be compared with the shipped rules.
OUR_API = "rules.alerting.grafana.app/v0alpha1"


def pull_deployed(workdir, context):
    group, version = OUR_API.split("/", 1)
    for kind in ("alertrules", "recordingrules"):
        selector = f"{kind}.{version}.{group}"
        p = run(gcx_command(context, "resources", "pull", selector), cwd=workdir)
        if p.returncode != 0:
            die(f"gcx resources pull {selector} failed:\n{(p.stderr or p.stdout).strip()}")
    found = {}
    for path in glob.glob(os.path.join(workdir, "resources", "**", "*.json"), recursive=True):
        try:
            with open(path, encoding="utf-8") as f:
                doc = json.load(f)
        except OSError, ValueError:
            continue
        name = (doc.get("metadata") or {}).get("name", "")
        if name.startswith(PREFIX) and doc.get("apiVersion") == OUR_API:
            found[name] = doc
    return found


#: Fields Grafana OMITS from a pulled spec when they hold their default value.
#: Comparing a shipped explicit default against an absent field would report every
#: such rule as drifted forever — 57 false positives on the first real run, which
#: is exactly the noise that makes a drift checker get ignored. Normalise instead.
DEFAULTS = {"paused": False, "labels": {}, "for": "0s"}


def _norm(spec, field):
    value = spec.get(field)
    if value is None and field in DEFAULTS:
        return DEFAULTS[field]
    return value


def compare_specs(shipped, deployed):
    """Field names that differ, for the fields that change behaviour."""
    a, b = shipped.get("spec", {}), deployed.get("spec", {})
    return [f for f in COMPARED if f in a and _norm(a, f) != _norm(b, f)]


def main():
    ap = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    ap.add_argument(
        "--context",
        default=os.environ.get("TS2OTEL_GCX_CONTEXT") or None,
        help="gcx context to use (or TS2OTEL_GCX_CONTEXT)",
    )
    ap.add_argument("--json", action="store_true", help="emit a machine-readable summary")
    ap.add_argument(
        "--keep",
        metavar="DIR",
        help="save only verify-summary.json in DIR",
    )
    args = ap.parse_args()

    ctx = check_gcx(args.context)
    shipped = load_shipped()

    with tempfile.TemporaryDirectory(prefix="ts2o-verify-") as workdir:
        deployed = pull_deployed(workdir, ctx)

    missing = sorted(set(shipped) - set(deployed))
    orphaned = sorted(set(deployed) - set(shipped))
    drifted = {}
    for name in sorted(set(shipped) & set(deployed)):
        diff = compare_specs(shipped[name], deployed[name])
        if diff:
            drifted[name] = diff

    shipped_paused = sum(1 for d in shipped.values() if d["spec"].get("paused"))
    deployed_paused = sum(1 for d in deployed.values() if d["spec"].get("paused"))

    summary = {
        "context": ctx,
        "shipped": len(shipped),
        "deployed": len(deployed),
        "missing": missing,
        "orphaned": orphaned,
        "drifted": drifted,
        "paused_shipped": shipped_paused,
        "paused_deployed": deployed_paused,
    }

    if args.keep:
        os.makedirs(args.keep, exist_ok=True)
        with open(os.path.join(args.keep, "verify-summary.json"), "w", encoding="utf-8") as f:
            json.dump(summary, f, indent=2, sort_keys=True)
            f.write("\n")

    if args.json:
        json.dump(summary, sys.stdout, indent=2, sort_keys=True)
        sys.stdout.write("\n")
    else:
        print(f"context      : {ctx}")
        print(f"shipped      : {len(shipped):d} rules ({shipped_paused:d} paused)")
        print(f"deployed     : {len(deployed):d} rules ({deployed_paused:d} paused)")
        print(
            f"missing      : {len(missing):d}  (in repo, not on the stack — run `gcx resources push`)"
        )
        for n in missing:
            print(f"               - {n}")
        print(
            f"orphaned     : {len(orphaned):d}  (on the stack, deleted from the repo — push will NOT remove these)"
        )
        for n in orphaned:
            print(f"               - {n}")
        print(f"drifted      : {len(drifted):d}  (same name, different behaviour)")
        for n, fields in drifted.items():
            print("               - {}: {}".format(n, ", ".join(fields)))

    return 1 if (missing or orphaned or drifted) else 0


if __name__ == "__main__":
    raise SystemExit(main())
