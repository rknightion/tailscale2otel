package ci_test

import (
	"strings"
	"testing"
)

// The test job builds with -race, so its build cache holds nothing a non-race
// job can reuse: restoring it cost golangci-lint about a minute of download and
// cold compile. Non-race jobs share a second scope, and every scope has one
// owner that saves it.
func TestNonRaceJobsRestoreABuildCacheOfTheirOwn(t *testing.T) {
	doc := readWorkflow(t, "ci.yml")
	setup := func(job string) (scope string, save bool) {
		for _, step := range packedSteps(requiredJob(t, doc, job)) {
			uses, _ := step["uses"].(string)
			if !strings.HasPrefix(uses, "rknightion/.github/.github/actions/setup-go@") {
				continue
			}
			with, _ := step["with"].(map[string]any)
			scope, _ = with["scope"].(string)
			return scope, with["save"] == "true"
		}
		t.Fatalf("job %q does not set Go up with the shared action", job)
		return "", false
	}

	raceScope, _ := setup("build-test")
	nonRaceScope, _ := setup("lint")
	for _, job := range []string{"lint", "module-verify", "docs-catalog", "dashboards-drift", "govulncheck"} {
		scope, _ := setup(job)
		if scope == raceScope {
			t.Errorf("job %q restores the race test's build cache (scope %q)", job, scope)
		}
		if scope != nonRaceScope {
			t.Errorf("job %q uses scope %q, want the shared non-race scope %q", job, scope, nonRaceScope)
		}
	}

	savers := map[string][]string{}
	for name := range jobsOf(t, doc, "ci.yml") {
		for _, step := range packedSteps(requiredJob(t, doc, name)) {
			with, _ := step["with"].(map[string]any)
			if scope, ok := with["scope"].(string); ok && with["save"] == "true" {
				savers[scope] = append(savers[scope], name)
			}
		}
	}
	for _, scope := range []string{raceScope, nonRaceScope} {
		if len(savers[scope]) != 1 {
			t.Errorf("scope %q is saved by %v, want exactly one job", scope, savers[scope])
		}
	}
}
