package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLI_LogStreamDestinationDrift(t *testing.T) {
	base, err := filepath.Abs("../../spec/tailscale-api.json")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(base)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	schema := doc
	for _, key := range []string{"components", "schemas", "LogstreamEndpointConfiguration", "properties", "destinationType"} {
		next, ok := schema[key].(map[string]any)
		if !ok {
			t.Fatalf("missing schema node %s", key)
		}
		schema = next
	}
	enum, ok := schema["enum"].([]any)
	if !ok || len(enum) == 0 {
		t.Fatal("missing destinationType enumeration")
	}
	schema["enum"] = append(enum, "future-siem")
	candidate, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	added := filepath.Join(dir, "added.json")
	if err := os.WriteFile(added, candidate, 0o600); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(dir, "apidrift")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build apidrift: %v\n%s", err, out)
	}

	for _, tc := range []struct {
		name, old, new string
		wantExit       int
	}{
		{"unchanged supported enumeration", base, base, 0},
		{"added destination on existing endpoint", base, added, 3},
		{"unsupported even after baseline refresh", added, added, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			out, err := exec.Command(bin, "-old", tc.old, "-new", tc.new, "-format", "md").CombinedOutput()
			var exit *exec.ExitError
			if (err == nil && tc.wantExit != 0) || (err != nil && (!errors.As(err, &exit) || exit.ExitCode() != tc.wantExit)) {
				t.Fatalf("exit = %v, want %d:\n%s", err, tc.wantExit, out)
			}
			report := string(out)
			const wantWarning = "| warning | getLogStreamingConfiguration | `GET /tailnet/{tailnet}/logging/{logType}/stream` | unsupported_destination_type | destinationType: published enum value \"future-siem\" maps to unknown in Delivery |"
			if tc.wantExit == 0 && report != "No drift detected on consumed operations.\n" {
				t.Fatalf("unchanged enumeration produced drift:\n%s", report)
			}
			if tc.wantExit == 3 && !strings.Contains(report, wantWarning) {
				t.Fatalf("missing unsupported destination warning:\n%s", report)
			}
		})
	}
}
