package ci_test

import (
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func zizmorGateError(doc, prMetaDoc map[string]any) error {
	jobs, ok := doc["jobs"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing jobs")
	}
	job, ok := jobs["zizmor"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing zizmor job")
	}
	with, _ := job["with"].(map[string]any)
	if with["enforce"] != true {
		return fmt.Errorf("zizmor must enforce")
	}
	if job["if"] != "github.event_name == 'push'" {
		return fmt.Errorf("zizmor must be push only")
	}
	gate, ok := jobs["ci-success"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing ci-success")
	}
	needs, _ := gate["needs"].([]any)
	foundCI := false
	for _, need := range needs {
		if need == "zizmor" {
			foundCI = true
			break
		}
	}
	if !foundCI {
		return fmt.Errorf("ci-success must require zizmor")
	}

	prJobs, ok := prMetaDoc["jobs"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing pr-metadata jobs")
	}
	prJob, ok := prJobs["pr-metadata"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing pr-metadata job")
	}
	prWith, _ := prJob["with"].(map[string]any)
	if prWith["check-zizmor"] != true {
		return fmt.Errorf("pr-metadata must enable check-zizmor")
	}
	if _, exists := prJob["if"]; exists {
		return fmt.Errorf("pr-metadata must not be conditional")
	}
	prGate, ok := prJobs["pr-metadata-success"].(map[string]any)
	if !ok {
		return fmt.Errorf("missing pr-metadata-success")
	}
	prNeeds, _ := prGate["needs"].([]any)
	for _, need := range prNeeds {
		if need == "pr-metadata" {
			return nil
		}
	}
	return fmt.Errorf("pr-metadata-success must require pr-metadata")
}

func zizmorPolicyError(paths []string) error {
	for _, path := range paths {
		if path == ".github/zizmor.yml" || path == "zizmor.yml" {
			return fmt.Errorf("shared workflow owns zizmor policy; repository copy %s replaces it", path)
		}
	}
	return nil
}

var zizmorSuppressions = map[string]int{
	".github/workflows/arm-automerge.yml:dangerous-triggers": 1,
	".github/workflows/auto-rc.yml:dangerous-triggers":       1,
	".github/workflows/grafana-sync.yml:artipacked":          1,
}

func zizmorSuppressionError(files map[string]string) error {
	found := map[string]int{}
	pattern := regexp.MustCompile(`zizmor:\s*ignore\[([^\]]+)\]`)
	for path, content := range files {
		for _, match := range pattern.FindAllStringSubmatch(content, -1) {
			for _, rule := range strings.Split(match[1], ",") {
				found[path+":"+strings.TrimSpace(rule)]++
			}
		}
	}
	if !maps.Equal(found, zizmorSuppressions) {
		return fmt.Errorf("zizmor suppressions %v, want explicit allowlist %v", found, zizmorSuppressions)
	}
	return nil
}

func TestZizmorGateIsEnforcing(t *testing.T) {
	if err := zizmorGateError(readWorkflow(t, "ci.yml"), readWorkflow(t, "pr-metadata.yml")); err != nil {
		t.Fatal(err)
	}
}

func TestRepositorySuppliesNoZizmorPolicy(t *testing.T) {
	var existing []string
	for _, path := range []string{".github/zizmor.yml", "zizmor.yml"} {
		_, err := os.Stat(filepath.Join(repositoryRoot(t), path))
		if err == nil {
			existing = append(existing, path)
		} else if !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	if err := zizmorPolicyError(existing); err != nil {
		t.Fatal(err)
	}
}

func suppressionFiles(t *testing.T) map[string]string {
	t.Helper()
	root := repositoryRoot(t)
	files := map[string]string{}
	for _, dir := range []string{".github/workflows", ".github/actions"} {
		err := filepath.WalkDir(filepath.Join(root, dir), func(path string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			relative, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			files[filepath.ToSlash(relative)] = string(raw)
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(files) == 0 {
		t.Fatal("no workflow or action files")
	}
	return files
}

func TestZizmorSuppressionsAreAnExplicitAllowlist(t *testing.T) {
	if err := zizmorSuppressionError(suppressionFiles(t)); err != nil {
		t.Fatal(err)
	}
}

func TestZizmorChecksRejectViolations(t *testing.T) {
	for _, mutation := range []string{"missing job", "enforce", "condition", "needs"} {
		t.Run(mutation, func(t *testing.T) {
			doc := readWorkflow(t, "ci.yml")
			jobs := doc["jobs"].(map[string]any)
			job := jobs["zizmor"].(map[string]any)
			switch mutation {
			case "missing job":
				delete(jobs, "zizmor")
			case "enforce":
				delete(job["with"].(map[string]any), "enforce")
			case "condition":
				job["if"] = "false"
			case "needs":
				gate := jobs["ci-success"].(map[string]any)
				needs := gate["needs"].([]any)
				var filtered []any
				for _, need := range needs {
					if need != "zizmor" {
						filtered = append(filtered, need)
					}
				}
				gate["needs"] = filtered
			}
			if zizmorGateError(doc, readWorkflow(t, "pr-metadata.yml")) == nil {
				t.Fatal("gate mutation escaped check")
			}
		})
	}
	for _, mutation := range []string{"missing pr-metadata", "check-zizmor", "condition", "needs"} {
		t.Run("pr-metadata/"+mutation, func(t *testing.T) {
			prDoc := readWorkflow(t, "pr-metadata.yml")
			jobs := prDoc["jobs"].(map[string]any)
			job := jobs["pr-metadata"].(map[string]any)
			switch mutation {
			case "missing pr-metadata":
				delete(jobs, "pr-metadata")
			case "check-zizmor":
				job["with"].(map[string]any)["check-zizmor"] = false
			case "condition":
				job["if"] = "false"
			case "needs":
				gate := jobs["pr-metadata-success"].(map[string]any)
				needs := gate["needs"].([]any)
				var filtered []any
				for _, need := range needs {
					if need != "pr-metadata" {
						filtered = append(filtered, need)
					}
				}
				gate["needs"] = filtered
			}
			if zizmorGateError(readWorkflow(t, "ci.yml"), prDoc) == nil {
				t.Fatal("pr-metadata gate mutation escaped check")
			}
		})
	}
	for _, path := range []string{".github/zizmor.yml", "zizmor.yml"} {
		t.Run(path, func(t *testing.T) {
			if zizmorPolicyError([]string{path}) == nil {
				t.Fatal("policy mutation escaped check")
			}
		})
	}
	for _, mutation := range []string{"added workflow", "added action", "removed"} {
		t.Run(mutation, func(t *testing.T) {
			files := suppressionFiles(t)
			switch mutation {
			case "added workflow":
				files[".github/workflows/example.yml"] = "# zizmor: ignore[artipacked]"
			case "added action":
				files[".github/actions/example/action.yml"] = "# zizmor: ignore[artipacked]"
			case "removed":
				delete(files, ".github/workflows/auto-rc.yml")
			}
			if zizmorSuppressionError(files) == nil {
				t.Fatal("suppression mutation escaped check")
			}
		})
	}
}
