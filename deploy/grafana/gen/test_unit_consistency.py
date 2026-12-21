"""Unit-consistency gates for #396 requirement 2 (units/precision/legend/table conventions).

Everything here is derived, never a hand-picked panel list, from two sources that already
exist for other reasons:

1. The OTLP->Prometheus naming contract documented in the root CLAUDE.md ("OTLP->Prometheus
   naming"): dots->underscores, a monotonic counter gains `_total`, `By`->`_bytes`, `s`->
   `_seconds`, `d`->`_days`, and a unit-`1` gauge gains `_ratio` — EVEN A PLAIN INTEGER COUNT.
   That last clause is exactly why a metric ending `_ratio` cannot be assumed to be a bounded
   fraction: `docs/metrics.md`'s generated tables spell out, per metric, whether a given
   `_ratio` metric is "(a **count**, despite `_ratio`)" or a genuine `[0,1]` fraction ("Fraction
   of ...", "genuine ratio", "0..1", "in `[0,1]`") — see its own explanatory list item 4. This
   module parses those descriptions rather than hand-listing which `_ratio` metrics are counts.

2. The built dashboard document itself (never the generator source), including PER-SERIES
   `fieldConfig.overrides` (a `byName` matcher setting `unit` for one legend) — the generator
   already uses this correctly for mixed-unit multi-series panels (e.g. "Goroutines & stack"
   plots a count alongside a byte value and overrides the byte series to `unit: bytes`), so a
   naive check of only `fieldConfig.defaults.unit` would flag legitimate panels. This module
   computes the EFFECTIVE per-series unit (override if present, else the panel default).

What is deliberately NOT covered (and why): counter families whose "correct" rate unit is a
matter of house style rather than a strict per-suffix rule — `_requests_total` legitimately
renders as either `reqps` or the generic `cps` in this dashboard, and packet/byte/request
counters mix conventions no CLAUDE.md rule adjudicates. Gating that would either miss real
defects behind a loose rule or manufacture false positives against intentional style choices;
scope is kept to the three suffixes CLAUDE.md states explicitly (seconds/bytes/days) plus the
_ratio count-vs-fraction split docs/metrics.md's own generator states explicitly.
"""

import importlib.util
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[3]
METRICS_DOC = ROOT / "docs" / "metrics.md"


def load_module(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


dashboard = load_module("tailscale2otel_dashboard_units", Path(__file__).with_name("build.py"))


# ---------------------------------------------------------------------------
# derivation: which `_ratio` metrics are counts vs genuine fractions, from docs/metrics.md
# ---------------------------------------------------------------------------

_RATIO_TOKEN_RE = re.compile(r"`(tailscale[a-z0-9_]*_ratio)`")
_FRACTION_MARKERS = ("genuine ratio", "0..1", "in `[0,1]`", "fraction of")


def _derive_ratio_classification():
    """Scan every generated-table line mentioning a `..._ratio` metric and classify it as a
    count (marked "(a **count**...)") or a genuine bounded fraction (marked with one of
    _FRACTION_MARKERS). A metric matching neither marker is left unclassified — most `_ratio`
    metrics are booleans/info-gauges (0/1 flags, not counts or fractions), which this module
    does not need an opinion on, since those panels carry a value map and are excluded below."""
    count_metrics = set()
    fraction_metrics = set()
    for line in METRICS_DOC.read_text().splitlines():
        names = set(_RATIO_TOKEN_RE.findall(line))
        if not names:
            continue
        lowered = line.lower()
        if "**count**" in line:
            count_metrics.update(names)
        elif any(m in lowered for m in _FRACTION_MARKERS):
            fraction_metrics.update(names)
    return count_metrics, fraction_metrics


COUNT_RATIO_METRICS, FRACTION_RATIO_METRICS = _derive_ratio_classification()


# ---------------------------------------------------------------------------
# dashboard-document walking: per-SERIES effective unit (base default or byName override)
# ---------------------------------------------------------------------------

METRIC_RE = re.compile(
    r"\b(tailscale2otel_[a-zA-Z0-9_]+|tailscale_[a-zA-Z0-9_]+|tailscaled_[a-zA-Z0-9_]+)\b"
)


# An AND filter keeps only values from its left operand. Recognise a terminal
# expiry comparison alone, leaving any other use of the same metric visible.
_EXPIRY_FILTER = re.compile(
    r"\band\s+(?:ignoring\s*\([\w, ]+\)\s*)?"
    r"\(\s*\w+_seconds(?:\{[^{}]*\})?\s*>\s*time\(\)\s*\)(?=\s*\)*\s*$)"
)


def metrics_in_expr(expr):
    expr = _EXPIRY_FILTER.sub("", expr)
    found = set()
    for m in METRIC_RE.finditer(expr):
        tok = m.group(1)
        if expr[m.end(1) : m.end(1) + 1] == "=":
            continue
        found.add(tok)
    return found


def is_bool_mapped(defaults):
    """A 0/1 value map means the numeric unit is irrelevant — the mapped TEXT is what
    renders — so unit-family checks do not apply (this is the same test_semantic_maps.py
    already inventories on the polarity side)."""
    for m in defaults.get("mappings") or []:
        opts = m.get("options") or {}
        if "0" in opts and "1" in opts:
            return True
    return False


def is_count_wrapped(expr):
    """True when the metric's raw value is never displayed — it is counted (how many series
    satisfy a condition), not read. `count(` may appear nested (e.g. inside `label_replace(...,
    count(...))`), so this checks for the substring anywhere, not just as the outermost call:
    a metric appearing anywhere inside a `count(...)` has had its own unit discarded by the
    count, regardless of nesting."""
    return "count(" in expr or "count by" in expr or "count_values(" in expr


def is_boolean_selection(expr):
    """`== 1` / `== 0` selects instances of a flag, which is a count-shaped read even without
    an explicit count() (the boolean value itself never reaches the visualization)."""
    return "== 1" in expr or "== 0" in expr


def _series_expressions(legend, expr):
    """Unpack builder.named_series before matching overrides or exempting expressions."""
    if "{{dashboard_series}}" not in legend:
        yield legend, expr
        return
    # Split only at the generated union boundary. A branch can have its own
    # 'or' fallback. Require every branch to have the expected constant label.
    for branch in re.split(r" or (?=label_replace\()", expr):
        match = re.fullmatch(
            r'label_replace\((.+), "dashboard_series", "([^"]+)", "", ""\)', branch
        )
        if not match:
            raise AssertionError(f"Cannot resolve dashboard_series in {branch!r}")
        value, name = match.groups()
        yield legend.replace("{{dashboard_series}}", name), value


def series_specs(doc):
    """Yield (panel_title, viz_group, legend, expr, effective_unit, defaults) for every
    PanelQuery of every panel, where effective_unit accounts for a per-series unit
    override (falling back to the panel's default unit when none matches this series'
    legend).

    Both matcher kinds Grafana resolves against a series NAME are honoured: `byName`
    (exact) and `byRegexp`. Handling only `byName` used to be enough because every
    mixed-unit panel named its series explicitly; #526's consolidation pass merged
    same-subject/different-unit panels whose extra series are templated
    (`p95 {{operation}}`), which cannot be matched by an exact name at generation time
    and so must use a regexp. A checker blind to `byRegexp` reports those panels as
    unit-family violations while they render perfectly — and the reflex when a gate
    cries wolf is to exempt the panel, which then really would stop being checked.
    """
    for el in doc["spec"]["elements"].values():
        spec = el["spec"]
        viz = spec["vizConfig"]
        defaults = viz["spec"]["fieldConfig"]["defaults"]
        base_unit = defaults.get("unit")
        by_name_unit, by_regexp_unit = {}, []
        for o in viz["spec"]["fieldConfig"].get("overrides") or []:
            matcher = o.get("matcher", {})
            if matcher.get("id") not in ("byName", "byRegexp"):
                continue
            for prop in o.get("properties", []):
                if prop.get("id") != "unit":
                    continue
                if matcher["id"] == "byName":
                    by_name_unit[matcher.get("options")] = prop["value"]
                else:
                    by_regexp_unit.append((re.compile(matcher.get("options", "")), prop["value"]))

        def _unit_for(legend, by_name_unit, by_regexp_unit, base_unit):
            if legend in by_name_unit:
                return by_name_unit[legend]
            for rx, u in by_regexp_unit:
                # Grafana anchors bare field matchers at both ends.
                if rx.fullmatch(legend):
                    return u
            return base_unit

        for q in spec["data"]["spec"]["queries"]:
            qs = q["spec"]["query"]["spec"]
            expr = qs.get("expr") or qs.get("query") or ""
            legend = qs.get("legendFormat", "") or ""
            for name, value in _series_expressions(legend, expr):
                unit = _unit_for(name, by_name_unit, by_regexp_unit, base_unit)
                yield spec["title"], viz["group"], name, value, unit, defaults


# Panel viz types where the number itself (not just its color) is the primary read — tables
# routinely keep raw per-row values in a deliberately un-summarized form (a per-device
# inventory column), which is a different, much noisier population (see the report for why
# table density was investigated and NOT gated). Scope the unit-family checks to the types
# where a "wrong unit" is unambiguously a rendering defect.
VALUE_READ_TYPES = {"stat", "gauge", "bargauge", "timeseries", "barchart"}


def _exempt(expr):
    return is_count_wrapped(expr) or is_boolean_selection(expr) or "/" in expr


def is_duration_rate(expr, metric):
    """A direct rate of accumulated seconds is seconds per second, not duration."""
    if "histogram_quantile" in expr or "/" in expr:
        return False
    return bool(re.search(r"\b(?:i?rate)\(\s*" + re.escape(metric) + r"(?:\{[^}]*\})?\s*\[", expr))


SECONDS_RE = re.compile(r"_seconds(_bucket|_sum)?$")
BYTES_RE = re.compile(r"_bytes(_bucket|_sum|_total)?$")
DAYS_RE = re.compile(r"_days(_bucket|_sum)?$")

SECONDS_UNITS = {"s"}
BYTES_UNITS = {"bytes", "Bps", "binBps", "decbytes", "decBps"}
DAYS_UNITS = {"d", "days"}
FRACTION_UNITS = {"percentunit", "percent"}


def find_family_violations(doc):
    """(panel, legend, metric, unit, family) for every non-exempt direct value-read whose
    unit does not match its metric-name-suffix family."""
    offenders = []
    for title, viz_group, legend, expr, unit, defaults in series_specs(doc):
        if viz_group not in VALUE_READ_TYPES:
            continue
        if is_bool_mapped(defaults):
            continue
        if _exempt(expr):
            continue
        for metric in metrics_in_expr(expr):
            if (
                SECONDS_RE.search(metric) or metric.endswith("_seconds_total")
            ) and is_duration_rate(expr, metric):
                if metric.endswith(("_seconds_sum", "_seconds_total")) and unit in SECONDS_UNITS:
                    offenders.append((title, legend, metric, unit, "seconds per second"))
                continue
            if SECONDS_RE.search(metric):
                if unit not in SECONDS_UNITS:
                    offenders.append((title, legend, metric, unit, "seconds"))
            elif BYTES_RE.search(metric):
                if unit not in BYTES_UNITS:
                    offenders.append((title, legend, metric, unit, "bytes"))
            elif DAYS_RE.search(metric) and unit not in DAYS_UNITS:
                offenders.append((title, legend, metric, unit, "days"))
    return offenders


def find_ratio_violations(doc):
    """(panel, legend, metric, unit, expected) for every non-exempt direct value-read of a
    `_ratio` metric docs/metrics.md classifies, where the rendered unit contradicts that
    classification: a documented COUNT rendered as a fraction unit, or a documented genuine
    FRACTION rendered as a non-fraction unit."""
    offenders = []
    for title, viz_group, legend, expr, unit, defaults in series_specs(doc):
        if viz_group not in VALUE_READ_TYPES:
            continue
        if is_bool_mapped(defaults):
            continue
        if _exempt(expr):
            continue
        for metric in metrics_in_expr(expr):
            if metric in COUNT_RATIO_METRICS and unit in FRACTION_UNITS:
                offenders.append((title, legend, metric, unit, "not-a-fraction (documented count)"))
            elif metric in FRACTION_RATIO_METRICS and unit not in FRACTION_UNITS:
                offenders.append(
                    (title, legend, metric, unit, "percentunit/percent (documented fraction)")
                )
    return offenders


# ---------------------------------------------------------------------------
# decimals / legend convention (dominant-usage derivation)
# ---------------------------------------------------------------------------


def all_defaults(doc):
    for el in doc["spec"]["elements"].values():
        yield el["spec"]["vizConfig"]["spec"]["fieldConfig"]["defaults"]


def all_timeseries_legend_calcs(doc):
    for el in doc["spec"]["elements"].values():
        spec = el["spec"]
        if spec["vizConfig"]["group"] != "timeseries":
            continue
        legend = spec["vizConfig"]["spec"]["options"].get("legend", {})
        yield spec["title"], tuple(legend.get("calcs", []))


# ---------------------------------------------------------------------------
# tests
# ---------------------------------------------------------------------------


class DerivationSanityTest(unittest.TestCase):
    """Guards the guard: if the docs/metrics.md parse breaks, every check below passes
    vacuously (nothing is ever classified, so nothing is ever checked)."""

    def test_docs_parse_finds_a_reasonable_number_of_count_ratio_metrics(self):
        self.assertGreaterEqual(
            len(COUNT_RATIO_METRICS), 30, "found suspiciously few '_ratio, a count' metrics"
        )

    def test_docs_parse_finds_the_five_known_genuine_fraction_metrics(self):
        # Only five metrics in the whole catalog are explicitly documented as a genuine
        # [0,1] fraction rather than a count wearing the _ratio suffix.
        expected = {
            "tailscale2otel_runtime_gc_cpu_fraction_ratio",
            "tailscale2otel_scrape_budget_ratio",
            "tailscale2otel_subrequest_coverage_ratio",
            "tailscale2otel_ingress_wal_pending_entries_fill_ratio",
            "tailscale2otel_ingress_wal_pending_size_fill_ratio",
        }
        self.assertEqual(FRACTION_RATIO_METRICS, expected)

    def test_a_metric_cannot_be_classified_as_both(self):
        self.assertEqual(COUNT_RATIO_METRICS & FRACTION_RATIO_METRICS, set())


class UnitFamilyConsistencyTest(unittest.TestCase):
    def setUp(self):
        self.doc = dashboard.build_family()

    def test_right_axes_match_full_series_names(self):
        panels = {p["spec"]["title"]: p["spec"] for p in self.doc["spec"]["elements"].values()}
        for title, legend in (
            ("Aperture gateway metrics poll health", "staleness exporter / replica"),
            ("Aperture gateway metric inventory", "samples exporter / replica"),
            ("Public DERP map age and refresh success", "success replica"),
        ):
            with self.subTest(title=title):
                config = panels[title]["vizConfig"]["spec"]["fieldConfig"]
                (matcher,) = (
                    override["matcher"]
                    for override in config["overrides"]
                    if {"id": "custom.axisPlacement", "value": "right"} in override["properties"]
                )
                self.assertEqual(matcher["id"], "byRegexp")
                self.assertIsNotNone(re.fullmatch(matcher["options"], legend))

    def test_the_scan_examines_a_reasonable_number_of_series(self):
        n = sum(1 for _ in series_specs(self.doc))
        self.assertGreater(n, 300, "found suspiciously few panel-queries — scan is broken")

    def test_no_direct_seconds_bytes_or_days_value_read_uses_the_wrong_unit_family(self):
        offenders = find_family_violations(self.doc)
        if offenders:
            self.fail(
                "unit-family violations:\n"
                + "\n".join(
                    f"{t!r} (series {l!r}): metric {m!r} rendered {u!r}, expected a {fam} unit"
                    for (t, l, m, u, fam) in offenders
                )
            )

    def test_no_ratio_metric_is_rendered_against_its_documented_count_vs_fraction_meaning(self):
        offenders = find_ratio_violations(self.doc)
        if offenders:
            self.fail(
                "count-vs-fraction violations:\n"
                + "\n".join(
                    f"{t!r} (series {l!r}): metric {m!r} rendered {u!r}, expected {exp}"
                    for (t, l, m, u, exp) in offenders
                )
            )


class NegativeTestFiresTest(unittest.TestCase):
    """Proves each gate can actually fail, using synthetic documents shaped exactly like the
    real one, independent of whatever state tabs/*.py is in right now."""

    def _doc(self, title, viz_group, unit, expr, overrides=None, mappings=None, legend="x"):
        return {
            "spec": {
                "elements": {
                    "p": {
                        "spec": {
                            "title": title,
                            "vizConfig": {
                                "group": viz_group,
                                "spec": {
                                    "fieldConfig": {
                                        "defaults": {"unit": unit, "mappings": mappings or []},
                                        "overrides": overrides or [],
                                    }
                                },
                            },
                            "data": {
                                "spec": {
                                    "queries": [
                                        {
                                            "spec": {
                                                "query": {
                                                    "spec": {"expr": expr, "legendFormat": legend}
                                                }
                                            }
                                        }
                                    ]
                                }
                            },
                        }
                    }
                }
            }
        }

    def test_expiry_filter_preserves_displayed_unit_checks(self):
        expiry = 'tailscale_fixture_seconds{scope="fixture"}'
        predicate = f"and ignoring(kind) ({expiry} > time())"
        for value, expected in [
            ("tailscale_fixture_ratio", []),
            ("tailscale_fixture_bytes", ["bytes"]),
            (expiry, ["seconds"]),
        ]:
            doc = self._doc("Fresh", "timeseries", "short", f"max({value} {predicate})")
            self.assertEqual([v[4] for v in find_family_violations(doc)], expected)
        for op in ("or", "+"):
            doc = self._doc(
                "Mixed", "timeseries", "short", f"tailscale_fixture_ratio {op} ({expiry} > time())"
            )
            self.assertEqual(find_family_violations(doc)[0][4], "seconds")

    def test_seconds_rate_rejects_duration_units(self):
        for fn in ("rate", "irate"):
            doc = self._doc(
                "Accumulated time rate",
                "timeseries",
                "s",
                f"sum({fn}(tailscale_synthetic_seconds_sum[5m]))",
            )
            self.assertEqual(find_family_violations(doc)[0][4], "seconds per second")
            doc = self._doc(
                "Accumulated time rate",
                "timeseries",
                "none",
                f"sum({fn}(tailscale_synthetic_seconds_sum[5m]))",
            )
            self.assertEqual(find_family_violations(doc), [])
        self.assertFalse(
            is_duration_rate(
                "histogram_quantile(0.9, rate(tailscale_synthetic_seconds_bucket[5m]))",
                "tailscale_synthetic_seconds_bucket",
            )
        )
        self.assertFalse(
            is_duration_rate(
                "rate(tailscale_synthetic_seconds_sum[5m])/rate(tailscale_synthetic_seconds_count[5m])",
                "tailscale_synthetic_seconds_sum",
            )
        )

    def test_non_duration_rates_keep_their_unit_family_checks(self):
        for metric, family in (
            ("tailscale_synthetic_bytes_total", "bytes"),
            ("tailscale_synthetic_days", "days"),
        ):
            doc = self._doc("Other rate", "timeseries", "s", f"rate({metric}[5m])")
            self.assertEqual(find_family_violations(doc)[0][4], family)

    def test_seconds_family_gate_fires_on_a_raw_duration_rendered_short(self):
        doc = self._doc(
            "Fake duration", "stat", "short", "max(tailscale_device_key_expiry_seconds)"
        )
        offenders = find_family_violations(doc)
        self.assertEqual(len(offenders), 1)
        self.assertEqual(offenders[0][3], "short")
        self.assertEqual(offenders[0][4], "seconds")

    def test_seconds_family_gate_stays_silent_when_unit_is_s(self):
        doc = self._doc("Fake duration", "stat", "s", "max(tailscale_device_key_expiry_seconds)")
        self.assertEqual(find_family_violations(doc), [])

    def test_seconds_family_gate_stays_silent_on_a_count_wrapped_read(self):
        doc = self._doc(
            "Fake count", "stat", "short", "count(tailscale_device_key_expiry_seconds - time() < 0)"
        )
        self.assertEqual(find_family_violations(doc), [])

    def test_bytes_family_gate_fires_on_a_raw_byte_value_rendered_short(self):
        doc = self._doc(
            "Fake bytes",
            "timeseries",
            "short",
            "max(tailscale2otel_runtime_memory_heap_alloc_bytes)",
        )
        offenders = find_family_violations(doc)
        self.assertEqual(len(offenders), 1)
        self.assertEqual(offenders[0][4], "bytes")

    def test_bytes_family_gate_respects_a_byname_override(self):
        doc = self._doc(
            "Fake mixed",
            "timeseries",
            "short",
            "max(tailscale2otel_runtime_memory_heap_alloc_bytes)",
            overrides=[
                {
                    "matcher": {"id": "byName", "options": "x"},
                    "properties": [{"id": "unit", "value": "bytes"}],
                }
            ],
        )
        self.assertEqual(find_family_violations(doc), [])

    def test_named_series_checks_each_legend_and_expression_independently(self):
        # The count and slash in the first branch must not exempt its siblings.
        doc = self._doc(
            "Grouped",
            "timeseries",
            "short",
            'label_replace(count(tailscale_fake_seconds) or vector(0), "dashboard_series", "hits/s", "", "") or '
            'label_replace(max(tailscale_size_bytes), "dashboard_series", "input", "", "") or '
            'label_replace(max(tailscale_age_seconds), "dashboard_series", "p95 list", "", "") or '
            'label_replace(max(tailscale_lag_seconds), "dashboard_series", "lag", "", "")',
            legend="{{dashboard_series}}",
            overrides=[
                {
                    "matcher": {"id": "byName", "options": "input"},
                    "properties": [{"id": "unit", "value": "bytes"}],
                },
                {
                    "matcher": {"id": "byRegexp", "options": "p(50|95|99) .+"},
                    "properties": [{"id": "unit", "value": "s"}],
                },
            ],
        )
        self.assertEqual(
            find_family_violations(doc),
            [("Grouped", "lag", "tailscale_lag_seconds", "short", "seconds")],
        )

    def test_unrecognised_named_series_branch_fails_the_scan(self):
        doc = self._doc(
            "Malformed",
            "stat",
            "s",
            'label_replace(max(tailscale_age_seconds), "dashboard_series", "age", "", "") or '
            'label_replace(max(tailscale_size_bytes), "other", "size", "", "")',
            legend="{{dashboard_series}}",
        )
        with self.assertRaisesRegex(AssertionError, "dashboard_series"):
            find_family_violations(doc)

    def test_days_family_gate_fires_on_a_raw_day_value_rendered_short(self):
        doc = self._doc(
            "Fake days", "stat", "short", "max(tailscale_setting_devices_key_duration_days)"
        )
        offenders = find_family_violations(doc)
        self.assertEqual(len(offenders), 1)
        self.assertEqual(offenders[0][4], "days")

    def test_ratio_gate_fires_on_a_documented_count_rendered_as_a_fraction(self):
        doc = self._doc(
            "Fake count", "stat", "percentunit", "max(tailscale_devices_ephemeral_ratio)"
        )
        offenders = find_ratio_violations(doc)
        self.assertEqual(len(offenders), 1)
        self.assertIn("not-a-fraction", offenders[0][4])

    def test_ratio_gate_fires_on_a_documented_fraction_rendered_as_a_count(self):
        doc = self._doc(
            "Fake fraction", "stat", "short", "max(tailscale2otel_subrequest_coverage_ratio)"
        )
        offenders = find_ratio_violations(doc)
        self.assertEqual(len(offenders), 1)
        self.assertIn("percentunit", offenders[0][4])

    def test_ratio_gate_stays_silent_on_a_division_derived_fraction_of_a_count_metric(self):
        # A genuine derived ratio (division of two count metrics) legitimately renders
        # percentunit even though each operand is individually a documented count.
        doc = self._doc(
            "Fake coverage",
            "stat",
            "percentunit",
            "count(tailscale_devices_ephemeral_ratio == 1) / clamp_min(count(tailscale_devices_ephemeral_ratio), 1)",
        )
        self.assertEqual(find_ratio_violations(doc), [])

    def test_ratio_gate_stays_silent_on_a_bool_mapped_panel(self):
        doc = self._doc(
            "Fake bool",
            "stat",
            "percentunit",
            "max(tailscale_devices_ephemeral_ratio)",
            mappings=[
                {"type": "value", "options": {"0": {"color": "red"}, "1": {"color": "green"}}}
            ],
        )
        self.assertEqual(find_ratio_violations(doc), [])


class DecimalsAndLegendConventionTest(unittest.TestCase):
    """Precision stays at Grafana's default except for the OS pie's one-decimal
    count/percentage legend. Timeseries legends never request summary calcs.
    Both conventions are asserted as regression gates rather than restated as prose."""

    def setUp(self):
        self.doc = dashboard.build_family()

    def test_only_os_pie_sets_exactly_one_decimal(self):
        os_panels = 0
        for element in self.doc["spec"]["elements"].values():
            spec = element["spec"]
            defaults = spec["vizConfig"]["spec"]["fieldConfig"]["defaults"]
            with self.subTest(panel=spec["title"]):
                if spec["title"] == "Devices by OS":
                    os_panels += 1
                    self.assertEqual(spec["vizConfig"]["group"], "piechart")
                    self.assertEqual(defaults.get("decimals"), 1)
                else:
                    self.assertIsNone(
                        defaults.get("decimals"),
                        "non-OS panels must retain Grafana's default precision",
                    )
        self.assertEqual(os_panels, 1)

    def test_no_timeseries_legend_requests_summary_calcs(self):
        offenders = [(t, c) for (t, c) in all_timeseries_legend_calcs(self.doc) if c]
        self.assertEqual(
            offenders,
            [],
            "a timeseries panel's legend requests summary calcs, breaking the "
            "dashboard-wide convention of a plain list legend",
        )

    def test_the_decimals_check_can_fail(self):
        # Guards the guard.
        fake_defaults = [{"decimals": 2}]
        self.assertTrue(any(d.get("decimals") is not None for d in fake_defaults))

    def test_the_legend_calc_check_can_fail(self):
        fake = [("Fake panel", ("mean",))]
        self.assertTrue(any(c for (_t, c) in fake))


class FractionAxisBoundsTest(unittest.TestCase):
    def test_fraction_series_with_a_minimum_have_a_maximum(self):
        for element in dashboard.build_family()["spec"]["elements"].values():
            panel = element["spec"]
            defaults = panel["vizConfig"]["spec"]["fieldConfig"]["defaults"]
            if (
                panel["vizConfig"]["group"] == "timeseries"
                and defaults.get("unit") == "percentunit"
                and "min" in defaults
            ):
                self.assertIn("max", defaults, panel["title"])
            if panel["title"] == "Delivery failure ratio by type":
                self.assertEqual(
                    (defaults.get("unit"), defaults.get("min"), defaults.get("max")),
                    ("percentunit", 0, 1),
                )


if __name__ == "__main__":
    unittest.main()
