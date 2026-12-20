"""Tests for the changelog review lane (#446)."""

import json
import unittest
from pathlib import Path
from tempfile import TemporaryDirectory
from unittest.mock import patch

import review_changelog as rc

FEED = """<?xml version="1.0" encoding="UTF-8"?>
<rss version="2.0"><channel>
  <item>
    <title>New network flow log destination</title>
    <link>https://example.invalid/a</link>
    <guid>changelog:2026-01-01-a</guid>
    <pubDate>Thu, 01 Jan 2026 00:00:00 GMT</pubDate>
    <description>&lt;ul&gt;&lt;li&gt;Flow log streaming to a new sink&lt;/li&gt;&lt;/ul&gt;</description>
  </item>
  <item>
    <title>Admin console button colour</title>
    <link>https://example.invalid/b</link>
    <guid>changelog:2026-01-02-b</guid>
    <pubDate>Fri, 02 Jan 2026 00:00:00 GMT</pubDate>
    <description>The button is now blue.</description>
  </item>
</channel></rss>
"""


def write(tmp, name, body):
    path = tmp / name
    path.write_text(body, encoding="utf-8")
    return str(path)


def release(guid, title, day):
    return f"""<item>
    <title>{title}</title>
    <guid>{guid}</guid>
    <pubDate>{day} Jan 2026 00:00:00 GMT</pubDate>
    </item>"""


class FeedTest(unittest.TestCase):
    def setUp(self):
        directory = TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        self.tmp = Path(directory.name)

    def test_it_parses_items(self):
        items = rc.load_feed(write(self.tmp, "f.xml", FEED))
        self.assertEqual(len(items), 2)
        self.assertEqual(items[0]["guid"], "changelog:2026-01-01-a")

    def test_report_and_follow_up_review(self):
        feed = write(self.tmp, "feed.xml", FEED)
        report = self.tmp / "report.md"
        baseline = self.tmp / "reviewed.json"
        argv = [
            "review_changelog.py",
            "--feed",
            feed,
            "--report",
            str(report),
            "--catch-up-limit",
            "0",
        ]
        with patch.object(rc, "BASELINE", str(baseline)), patch("sys.argv", argv):
            self.assertEqual(rc.main(), 3)
            text = report.read_text(encoding="utf-8")
            self.assertIn("changelog:2026-01-01-a", text)
            self.assertIn("even for an adopted feature", text)
            self.assertIn("follow_up_issues", text)
            self.assertIn("https://github.com/rknightion/tailscale2otel/issues?q=is%3Aissue", text)
            self.assertNotIn("changelog:2026-01-02-b", text)

            entry = {"verdict": "adopted", "note": "Delivery metrics exist."}
            for links, valid in (
                (None, True),
                ([123, 456], True),
                ("123", False),
                (["bad"], False),
                ([True], False),
                ([0], False),
            ):
                with self.subTest(links=links):
                    if links is not None:
                        entry["follow_up_issues"] = links
                    doc = {"reviewed": {"changelog:2026-01-01-a": entry}}
                    baseline.write_text(json.dumps(doc), encoding="utf-8")
                    if valid:
                        self.assertEqual(rc.main(), 0)
                        self.assertEqual(json.loads(baseline.read_text(encoding="utf-8")), doc)
                    else:
                        with self.assertRaises(SystemExit) as ctx:
                            rc.main()
                        self.assertEqual(ctx.exception.code, 2)

    def test_catch_up_advances_after_a_verdict(self):
        oldest = release("branding", "Branding update", "02")
        entries = [
            release("sharing", "Policy update", "03"),
            release("sharing", "Declarative node sharing", "03"),
            release("services", "Tailscale Services", "04"),
            release("federation", "Workload identity federation", "05"),
            release("colour", "Admin console colour", "06"),
            oldest,
            oldest,
            release("archive", "Tailscale Services preview", "01"),
            release("archive-later", "Manual update", "03"),
        ]
        feed = write(self.tmp, "feed.xml", f"<rss><channel>{''.join(entries)}</channel></rss>")
        report = self.tmp / "report.md"
        archive = {
            guid: {"verdict": "pre-baseline", "note": "Archive placeholder."}
            for guid in ("archive", "archive-later")
        }
        baseline = write(self.tmp, "reviewed.json", json.dumps({"reviewed": archive}))
        argv = ["review_changelog.py", "--feed", feed, "--report", str(report)]

        with patch.object(rc, "BASELINE", baseline), patch("sys.argv", argv):
            self.assertEqual(rc.main(), 3)
            text = report.read_text(encoding="utf-8")
            self.assertIn("- guid: `colour`", text)
            self.assertIn("- review: Unmatched catch-up", text)
            self.assertNotIn("- guid: `archive`", text)

            with patch("sys.argv", [*argv, "--catch-up-limit", "1"]):
                self.assertEqual(rc.main(), 3)
                text = report.read_text(encoding="utf-8")
                self.assertIn("- matched: `declarative node sharing`", text)
                self.assertIn("- matched: `tailscale services`", text)
                self.assertIn("- matched: `workload identity federation`", text)
                self.assertEqual(text.count("- guid: `sharing`"), 1)
                self.assertEqual(text.count("- guid: `branding`"), 1)
                self.assertIn("Unmatched catch-up: 1 of 2", text)
                self.assertNotIn("- guid: `colour`", text)
                self.assertNotIn("- guid: `archive`", text)

                verdict = {
                    "verdict": "rejected",
                    "note": "No new telemetry input.",
                    "follow_up_issues": [123],
                }
                reviewed = {"reviewed": archive | {"branding": verdict, "sharing": verdict}}
                write(self.tmp, "reviewed.json", json.dumps(reviewed))
                self.assertEqual(rc.main(), 3)
                text = report.read_text(encoding="utf-8")
                self.assertIn("- guid: `colour`", text)
                self.assertNotIn("- guid: `branding`", text)
                self.assertNotIn("- guid: `sharing`", text)
                self.assertEqual(json.loads(Path(baseline).read_text(encoding="utf-8")), reviewed)

            with patch("sys.argv", [*argv, "--sample-pre-baseline", "1"]):
                self.assertEqual(rc.main(), 3)
                text = report.read_text(encoding="utf-8")
                self.assertIn("- guid: `archive`", text)
                self.assertNotIn("- guid: `archive-later`", text)
                self.assertNotIn("- guid: `colour`", text)
                self.assertNotIn("- guid: `services`", text)

    def test_unreadable_local_feed_does_not_report_success(self):
        argv = ["review_changelog.py", "--feed", str(self.tmp)]
        with patch("sys.argv", argv), self.assertRaises(SystemExit) as ctx:
            rc.main()
        self.assertEqual(ctx.exception.code, 2)

    def test_an_empty_feed_is_an_error_not_a_clean_run(self):
        """'No entries' and 'nothing new' must not be the same outcome.

        A feed whose format changed would otherwise parse to zero items and the
        lane would report success forever while watching nothing.
        """
        empty = '<?xml version="1.0"?><rss version="2.0"><channel></channel></rss>'
        with self.assertRaises(SystemExit) as ctx:
            rc.load_feed(write(self.tmp, "e.xml", empty))
        self.assertEqual(ctx.exception.code, 2)

    def test_a_feed_with_a_dtd_is_refused(self):
        """Entity-expansion defence: both XXE and billion-laughs need a DTD.

        defusedxml is unavailable under the stdlib-only rule, so the parser is
        never handed a document carrying one.
        """
        bomb = (
            '<?xml version="1.0"?><!DOCTYPE lolz [<!ENTITY lol "lol">]>'
            '<rss version="2.0"><channel><item><title>x</title>'
            "<guid>g</guid></item></channel></rss>"
        )
        with self.assertRaises(SystemExit) as ctx:
            rc.load_feed(write(self.tmp, "bomb.xml", bomb))
        self.assertEqual(ctx.exception.code, 2)

    def test_a_non_https_url_is_refused(self):
        with self.assertRaises(SystemExit) as ctx:
            rc.load_feed("http://example.invalid/feed.xml")
        self.assertEqual(ctx.exception.code, 2)


class RelevanceTest(unittest.TestCase):
    def test_an_observability_surface_matches(self):
        item = {
            "title": "New network flow log destination",
            "text": "Flow log streaming to a new sink",
        }
        self.assertIn("flow log", rc.is_relevant(item))

    def test_an_unrelated_entry_does_not(self):
        item = {"title": "Admin console button colour", "text": "The button is now blue."}
        self.assertEqual(rc.is_relevant(item), [])

    def test_bare_api_is_not_a_term(self):
        """Deliberate: the daily operation-set lane already forces a decision on
        every published API operation, so matching "api" here would duplicate a
        stronger signal — and it was the single largest source of noise."""
        item = {"title": "API rate limits adjusted", "text": "The API now allows more."}
        self.assertEqual(rc.is_relevant(item), [])


class BaselineTest(unittest.TestCase):
    def test_reviewed_entries_are_not_re_proposed(self):
        items = [{"guid": "g1", "title": "flow log thing", "text": "flow log"}]
        self.assertEqual(len(rc.review(items, {})), 1)
        reviewed = {"g1": {"verdict": "rejected", "note": "no operator use case"}}
        self.assertEqual(
            rc.review(items, reviewed),
            [],
            "a recorded NEGATIVE verdict must suppress the entry; otherwise "
            "every run re-raises a decision already made",
        )

    def test_the_real_baseline_is_fully_and_validly_dispositioned(self):
        reviewed = rc.load_baseline()
        self.assertGreater(len(reviewed), 100)
        for guid, entry in reviewed.items():
            self.assertIn(entry.get("verdict"), rc.VERDICTS, f"bad verdict on {guid}")

    def test_an_unknown_verdict_is_rejected(self):
        # load_baseline() reads a fixed path, so exercise the validation rule it
        # applies rather than the file read.
        self.assertNotIn("looks-fine", rc.VERDICTS)
        self.assertIn("rejected", rc.VERDICTS)
        self.assertIn("not-relevant", rc.VERDICTS)


if __name__ == "__main__":
    unittest.main()
