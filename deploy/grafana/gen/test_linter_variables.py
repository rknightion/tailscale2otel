"""Variables a PromQL linter must be able to resolve.

gcx `dev lint` expands a dashboard variable only when the dashboard itself
declares it. It does not read tab-scoped variables, so it leaves their name in
the query, and `topk(topn, ...)` does not parse.
"""

import re
import unittest

import build

_TOPK_VARIABLE = re.compile(r"\b(?:topk|bottomk)\(\s*\$\{?(\w+)")


class ScalarVariableScopeTest(unittest.TestCase):
    def test_topk_parameters_are_declared_on_the_dashboard(self):
        for spec in (build.dashboards.TAILNET, build.dashboards.HEALTH):
            with self.subTest(dashboard=spec.uid):
                doc = build.build(spec)["spec"]
                declared = {v["spec"]["name"] for v in doc["variables"]}
                used = {
                    name
                    for element in doc["elements"].values()
                    for q in element["spec"].get("data", {}).get("spec", {}).get("queries", [])
                    for name in _TOPK_VARIABLE.findall(
                        q["spec"]["query"]["spec"].get("expr", "")
                    )
                }
                self.assertLessEqual(used, declared)
