package ci_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestScheduledFuzzCorpusArtifacts(t *testing.T) {
	job := requiredJob(t, readWorkflow(t, "fuzz-scheduled.yml"), "fuzz")
	strategy, _ := job["strategy"].(map[string]any)
	matrix, _ := strategy["matrix"].(map[string]any)
	legs, _ := matrix["include"].([]any)
	if len(legs) == 0 {
		t.Fatal("scheduled fuzz matrix has no legs")
	}

	var upload, report map[string]any
	for _, raw := range requiredSteps(t, job) {
		step := raw.(map[string]any)
		switch step["name"] {
		case "upload the failing corpus":
			upload = step
		case "Build the report":
			report = step
		}
	}
	with, _ := upload["with"].(map[string]any)
	nameTemplate, _ := with["name"].(string)
	script, _ := report["run"].(string)
	if nameTemplate == "" || script == "" {
		t.Fatal("scheduled fuzz job must name its corpus upload and build a report")
	}

	// Run the actual report body with its log and output confined to a scratch directory.
	scratchScript := strings.NewReplacer("/tmp/fuzz.log", "fuzz.log", "/tmp/fuzz-report.md", "fuzz-report.md").Replace(script)
	seen := make(map[string]string, len(legs))
	for _, raw := range legs {
		leg := raw.(map[string]any)
		pair := leg["package"].(string) + " " + leg["target"].(string)
		jobEnv := scheduledFuzzEnv(t, job, leg, nil)
		name := renderScheduledFuzzValue(t, nameTemplate, leg, scheduledFuzzEnv(t, upload, leg, jobEnv))
		if previous, exists := seen[name]; exists {
			t.Errorf("duplicate corpus artifact %q for %s and %s", name, previous, pair)
		}
		seen[name] = pair

		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "fuzz.log"), []byte("synthetic crasher\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		cmd := exec.CommandContext(t.Context(), "bash", "-c", scratchScript)
		cmd.Dir = dir
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "GITHUB_SERVER_URL=https://example.invalid",
			"GITHUB_REPOSITORY=example/repo", "GITHUB_RUN_ID=1"}
		for key, value := range scheduledFuzzEnv(t, report, leg, jobEnv) {
			cmd.Env = append(cmd.Env, key+"="+value)
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("build report for %s: %v\n%s", pair, err, out)
		}
		reportBody, err := os.ReadFile(filepath.Join(dir, "fuzz-report.md"))
		if err != nil {
			t.Fatalf("read report for %s: %v", pair, err)
		}
		if refs := scheduledFuzzCorpusRef.FindAllString(string(reportBody), -1); len(refs) != 1 || refs[0] != "`"+name+"`" {
			t.Errorf("report for %s references %q, want its own upload %q", pair, refs, name)
		}
	}
}

var scheduledFuzzCorpusRef = regexp.MustCompile("`fuzz-corpus-[A-Za-z0-9_-]+`")
var scheduledFuzzExpression = regexp.MustCompile(`\$\{\{\s*(matrix|env)\.([A-Za-z0-9_-]+)\s*\}\}`)

func scheduledFuzzEnv(t *testing.T, scope, leg map[string]any, inherited map[string]string) map[string]string {
	t.Helper()
	env, _ := scope["env"].(map[string]any)
	out := make(map[string]string, len(inherited)+len(env))
	for key, value := range inherited {
		out[key] = value
	}
	for key, value := range env {
		out[key] = renderScheduledFuzzValue(t, value.(string), leg, inherited)
	}
	return out
}

// Resolve the matrix and env references used in this workflow. Fail closed on
// any other expression so the test never compares unevaluated templates.
func renderScheduledFuzzValue(t *testing.T, value string, leg map[string]any, env map[string]string) string {
	t.Helper()
	rendered := scheduledFuzzExpression.ReplaceAllStringFunc(value, func(expr string) string {
		match := scheduledFuzzExpression.FindStringSubmatch(expr)
		if match[1] == "env" {
			if value, ok := env[match[2]]; ok {
				return value
			}
		} else if value, ok := leg[match[2]].(string); ok {
			return value
		}
		t.Fatalf("scheduled fuzz references missing %s", expr)
		return ""
	})
	if strings.Contains(rendered, "${{") {
		t.Fatalf("unsupported scheduled fuzz expression in %q", value)
	}
	return rendered
}
