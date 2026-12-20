#!/usr/bin/env -S uv run --script
# /// script
# requires-python = ">=3.15"
# ///
"""Watch the Tailscale changelog for observability changes ahead of API drift.

The monthly report prioritises keyword matches and includes a small catch-up
batch so that capabilities described with unfamiliar terms can reach review.
Record decisions, including negative verdicts, in spec/changelog-reviewed.json.

Usage:
    scripts/review_changelog.py --report /tmp/r.md     # fetch and review
    scripts/review_changelog.py --feed FILE            # offline, from a saved feed
    scripts/review_changelog.py --sample-pre-baseline 3  # review three archived entries
    scripts/review_changelog.py --seed                 # record current entries as reviewed

Exit codes:
    0  nothing new to review
    2  the feed or the baseline could not be read
    3  new candidate surfaces found (the repository's drift-signal convention)
"""

import argparse
import json
import os
import re
import sys
import urllib.request
import xml.etree.ElementTree as ET
from datetime import UTC
from email.utils import parsedate_to_datetime
from typing import NoReturn

REPO = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
BASELINE = os.path.join(REPO, "spec", "changelog-reviewed.json")
FEED_URL = "https://tailscale.com/changelog/index.xml"
DEFAULT_CATCH_UP_LIMIT = 5

# Prefer specific capability names that could change an existing signal or
# expose a new one. General product releases can surface through catch-up.
RELEVANT = (
    # Log and metric surfaces — the things that become signals directly.
    "audit log",
    "flow log",
    "log stream",
    "webhook",
    "metric",
    "prometheus",
    "opentelemetry",
    "otel",
    # Collected entities whose shape or availability could change.
    "posture",
    "tailnet lock",
    "acl",
    "session recording",
    "derp",
    "exit node",
    "subnet router",
    "app connector",
    "oauth",
    "api key",
    "device approval",
    "declarative node sharing",
    "tailscale services",
    "workload identity federation",
)
# Bare "api" is deliberately NOT a term, despite being the most frequent match in
# the archive (26 of 287). Every published API operation is already classified
# daily against operation_dispositions.json, which forces a recorded decision on
# each one — matching "api" here duplicates a stronger signal with a weaker one,
# and it was by some margin the largest source of irrelevant hits. Same reasoning
# retires "grant" and "access control" as too generic to imply a signal.
#
# Terms subsumed by a shorter one are omitted rather than listed twice:
# "device posture" ⊂ "posture", "log streaming" ⊂ "log stream",
# "network flow log" ⊂ "flow log". Listing both only inflates the match list
# shown on the issue.

VERDICTS = ("adopted", "parked", "rejected", "not-relevant", "pre-baseline")

TAG_RE = re.compile(r"<[^>]+>")


# The feed is fetched over the network, so it is untrusted input to an XML
# parser. defusedxml is not available (this repository is stdlib-only), but both
# attacks that matter here — external entity expansion and the billion-laughs
# amplification — require a document type declaration, so refusing any input that
# carries one closes both without a dependency. A legitimate RSS feed has no DTD.
MAX_FEED_BYTES = 8 * 1024 * 1024
DTD_RE = re.compile(rb"<!\s*(DOCTYPE|ENTITY)", re.IGNORECASE)


def die(msg) -> NoReturn:
    print(f"review_changelog: {msg}", file=sys.stderr)
    raise SystemExit(2)


def load_feed(source):
    if source and os.path.exists(source):
        try:
            with open(source, "rb") as f:
                raw = f.read(MAX_FEED_BYTES + 1)
        except OSError as exc:
            die(f"cannot read {source}: {exc}")
    else:
        url = source or FEED_URL
        if not url.startswith("https://"):
            die(f"refusing to fetch a feed over a non-HTTPS URL: {url}")
        try:
            with urllib.request.urlopen(url, timeout=60) as resp:
                raw = resp.read(MAX_FEED_BYTES + 1)
        except Exception as exc:  # noqa: BLE001 - any transport failure is fatal here
            die(f"cannot fetch {url}: {exc}")
    if len(raw) > MAX_FEED_BYTES:
        die(f"feed exceeds {MAX_FEED_BYTES:d} bytes; refusing to parse")
    if DTD_RE.search(raw):
        die(
            "feed carries a DOCTYPE or ENTITY declaration. A legitimate RSS feed has "
            "neither, and both are the prerequisite for entity-expansion attacks against "
            "the stdlib XML parser — refusing to parse it."
        )
    try:
        root = ET.fromstring(raw)
    except ET.ParseError as exc:
        die(f"feed is not parseable XML: {exc}")
    items = []
    for item in root.findall(".//item"):
        guid = (item.findtext("guid") or "").strip()
        title = (item.findtext("title") or "").strip()
        if not guid or not title:
            continue
        items.append(
            {
                "guid": guid,
                "title": title,
                "link": (item.findtext("link") or "").strip(),
                "date": (item.findtext("pubDate") or "").strip(),
                "text": TAG_RE.sub(" ", item.findtext("description") or ""),
            }
        )
    if not items:
        die(
            "feed contained no usable entries; the format may have changed, and an empty "
            "result here would read as 'nothing new' forever"
        )
    return items


def load_baseline():
    try:
        with open(BASELINE, encoding="utf-8") as f:
            doc = json.load(f)
    except FileNotFoundError:
        return {}
    except (OSError, ValueError) as exc:
        die(f"cannot read {BASELINE}: {exc}")
    reviewed = doc.get("reviewed", {})
    for guid, entry in reviewed.items():
        verdict = entry.get("verdict")
        if verdict not in VERDICTS:
            die(
                "{}: entry {} has verdict {!r}, which is not one of {}. An unrecognised "
                "verdict must fail rather than be treated as reviewed.".format(
                    BASELINE, guid, verdict, ", ".join(VERDICTS)
                )
            )
        issues = entry.get("follow_up_issues", [])
        if not isinstance(issues, list) or any(type(n) is not int or n <= 0 for n in issues):
            die(f"{BASELINE}: {guid} follow_up_issues must be a list of positive issue numbers")
    return reviewed


def is_relevant(item):
    hay = (item["title"] + " " + item["text"]).lower()
    return sorted({term for term in RELEVANT if term in hay})


def review(items, reviewed, *, sample_pre_baseline=False):
    out = {}
    for item in items:
        guid = item["guid"]
        entry = reviewed.get(guid)
        if sample_pre_baseline:
            if entry is None or entry["verdict"] != "pre-baseline":
                continue
        elif entry is not None:
            continue
        hits = is_relevant(item)
        # A later copy can add a keyword to an otherwise unmatched entry.
        if guid not in out or (hits and not out[guid][1]):
            out[guid] = (item, hits)
    return list(out.values())


def oldest_first(candidate):
    item, _ = candidate
    try:
        date = parsedate_to_datetime(item["date"])
    except ValueError:
        return float("inf"), item["guid"]
    if date.tzinfo is None:
        date = date.replace(tzinfo=UTC)
    return date.timestamp(), item["guid"]


def write_baseline(items, reviewed, verdict, note):
    for item in items:
        reviewed.setdefault(
            item["guid"],
            {
                "title": item["title"],
                "verdict": verdict,
                "note": note,
            },
        )
    doc = {
        "//": [
            "Reviewed Tailscale changelog entries (#446).",
            "An entry listed here is NOT re-proposed. Recording the negative verdicts is the",
            "point: without them every run re-raises a surface already considered and declined.",
            "Use the note for coverage and gaps. Optional follow_up_issues lists repository issue numbers.",
            "verdict: adopted | parked | rejected | not-relevant | pre-baseline",
            "  adopted      - a signal was or will be built; the note names the issue",
            "  parked       - plausible, deferred; no plan, no objection",
            "  rejected     - deliberately not observed; the note must say why",
            "  not-relevant - matched a keyword but implies no signal we could emit",
            "  pre-baseline - predates this lane; never individually reviewed",
        ],
        "reviewed": dict(sorted(reviewed.items())),
    }
    os.makedirs(os.path.dirname(BASELINE), exist_ok=True)
    with open(BASELINE, "w", encoding="utf-8") as f:
        json.dump(doc, f, indent=2, sort_keys=False)
        f.write("\n")
    return len(reviewed)


def main():
    ap = argparse.ArgumentParser(
        description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter
    )
    ap.add_argument("--feed", help="feed URL or a local file (default: the live feed)")
    ap.add_argument("--report", help="write a markdown report here when candidates are found")
    ap.add_argument(
        "--catch-up-limit",
        type=int,
        default=DEFAULT_CATCH_UP_LIMIT,
        help="maximum unmatched entries in the regular report (default: %(default)s, 0 disables)",
    )
    mode = ap.add_mutually_exclusive_group()
    mode.add_argument(
        "--sample-pre-baseline",
        type=int,
        metavar="COUNT",
        help="show only this many entries marked pre-baseline, oldest first",
    )
    mode.add_argument(
        "--seed", action="store_true", help="record every current entry as reviewed and exit"
    )
    args = ap.parse_args()
    if args.catch_up_limit < 0:
        ap.error("--catch-up-limit must be non-negative")
    if args.sample_pre_baseline is not None and args.sample_pre_baseline < 1:
        ap.error("--sample-pre-baseline must be positive")

    items = load_feed(args.feed)
    reviewed = load_baseline()

    if args.seed:
        total = write_baseline(
            items,
            reviewed,
            "pre-baseline",
            "predates the changelog review lane; not individually reviewed",
        )
        print(f"baseline now records {total:d} entries")
        return 0

    sampling = args.sample_pre_baseline is not None
    pending = review(items, reviewed, sample_pre_baseline=sampling)
    if sampling:
        keyword = []
        additional = pending
        limit = args.sample_pre_baseline
        batch_label = "Pre-baseline sample"
        heading = "Pre-baseline Tailscale changelog sample"
    else:
        keyword = [candidate for candidate in pending if candidate[1]]
        additional = [candidate for candidate in pending if not candidate[1]]
        limit = args.catch_up_limit
        batch_label = "Unmatched catch-up"
        heading = "New Tailscale changelog entries that may be observability surfaces"
    batch = sorted(additional, key=oldest_first)[:limit]
    candidates = keyword + batch
    summary = [f"{batch_label}: {len(batch)} of {len(additional)}"]
    if not sampling:
        summary.insert(0, f"Keyword matches: {len(keyword)}")
    print(f"feed: {len(items)} entries, {len(reviewed)} in ledger. {'. '.join(summary)}.")
    if not candidates:
        return 0

    lines = [
        f"## {heading}",
        "",
        f"Entries awaiting review: {len(candidates)}",
        "",
        *(f"- {line}" for line in summary),
        "",
        "For each entry, record a verdict and note in `spec/changelog-reviewed.json`.",
        "Include negative decisions so the next run skips reviewed entries.",
        "",
        "1. What do the collectors, dashboards and alerts already cover?",
        "2. What question could an operator still need answered, even for an adopted feature?",
        "   Can existing signals answer it, or is another data source needed?",
        "3. [Search the repository issues](https://github.com/rknightion/tailscale2otel/issues?q=is%3Aissue)",
        "   before filing work. List relevant issue numbers in `follow_up_issues` alongside",
        "   the verdict. If no work is warranted, explain why in the note.",
        "",
        "For example, reporting a routing mode leaves open whether a backup router is online.",
        "",
    ]
    for item, hits in candidates:
        reason = (
            "- matched: {}".format(", ".join(f"`{h}`" for h in hits))
            if hits
            else f"- review: {batch_label}"
        )
        lines += [
            "### {}".format(item["title"]),
            "",
            "- guid: `{}`".format(item["guid"]),
            "- date: {}".format(item["date"]),
            "- link: {}".format(item["link"]),
            reason,
            "",
            "> {}".format(" ".join(item["text"].split())[:600]),
            "",
        ]
    report = "\n".join(lines)
    if args.report:
        with open(args.report, "w", encoding="utf-8") as f:
            f.write(report)
    else:
        print(report)
    return 3


if __name__ == "__main__":
    raise SystemExit(main())
