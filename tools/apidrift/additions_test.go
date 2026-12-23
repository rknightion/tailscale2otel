package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/oas"
)

const reviewPair = `{
 "openapi":"3.1.0",
 "paths":{
  "/settings":{"get":{"operationId":"getTailnetSettings","responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/TailnetSettings"}}}}}}},
  "/service":{"get":{"operationId":"getService","responses":{"200":{"content":{"application/json":{"schema":{"$ref":"#/components/schemas/VIPServiceInfo"}}}}}}},
  "/services":{"get":{"operationId":"listServices","responses":{"200":{"content":{"application/json":{"schema":{"type":"object","properties":{"vipServices":{"type":"array","items":{"$ref":"#/components/schemas/VIPServiceInfo"}}}}}}}}}},
  "/keys":{"get":{"operationId":"listTailnetKeys","responses":{"200":{"content":{"application/json":{"schema":{"type":"object","properties":{"keys":{"type":"array","items":{"type":"object","properties":{"capabilities":{"$ref":"#/components/schemas/KeyCapabilities"}}}}}}}}}}},
   "post":{"operationId":"createKey","requestBody":{"content":{"application/json":{"schema":{"type":"object","properties":{REQUEST}}}}}}}
 },
 "components":{"schemas":{
  "TailnetSettings":{"type":"object","properties":{SETTINGS"enabled":{"type":"boolean"}}},
  "VIPServiceInfo":{"type":"object","properties":{SERVICE"name":{"type":"string"},"peer":{"$ref":"#/components/schemas/VIPServiceInfo"}}},
  "KeyCapabilities":{"type":"object","properties":{"devices":{"type":"object","properties":{"create":{"type":"object","properties":{ATTRIBUTES"allowed":{"type":"boolean"}}}}}}}
 }}
}`

func TestCLI_ResponseAdditions(t *testing.T) {
	base := strings.NewReplacer("SETTINGS", "", "SERVICE", "", "ATTRIBUTES", "", "REQUEST", "").Replace(reviewPair)
	next := strings.NewReplacer(
		"SETTINGS", `"adminConsoleSessionTimeoutMinutes":{"type":"integer"},`,
		"SERVICE", `"id":{"type":"string"},`,
		"ATTRIBUTES", `"nodeAttributes":{"type":"object"},`,
		"REQUEST", `"requestOnly":{"type":"boolean"}`,
	).Replace(reviewPair)

	parse := func(doc string) *oas.Spec {
		t.Helper()
		spec, err := oas.ParseSpec([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		return spec
	}
	ids := []string{"getTailnetSettings", "listServices", "listTailnetKeys"}
	changes := oas.Classify(parse(base), parse(next), ids)
	if len(changes) != 3 || oas.HasActionable(changes) {
		t.Fatalf("consumed additions = %+v", changes)
	}
	for _, c := range changes {
		if c.Kind != oas.NewOptionalField || c.Severity != oas.Info {
			t.Fatalf("unexpected change %+v", c)
		}
	}
	reverse := oas.Classify(parse(next), parse(base), ids)
	if len(reverse) != 3 || reverse[0].Kind != oas.RemovedResponseField || !oas.HasActionable(reverse) {
		t.Fatalf("removals = %+v", reverse)
	}

	dir := t.TempDir()
	bin := filepath.Join(dir, "apidrift")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("build: %v\n%s", err, out)
	}
	report := func(old, newDoc string, want int) string {
		t.Helper()
		a, b := filepath.Join(dir, "old.json"), filepath.Join(dir, "new.json")
		for file, doc := range map[string]string{a: old, b: newDoc} {
			if err := os.WriteFile(file, []byte(doc), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, err := exec.Command(bin, "-additions", "-old", a, "-new", b).CombinedOutput()
		var exit *exec.ExitError
		if (err == nil && want != 0) || (err != nil && (!errors.As(err, &exit) || exit.ExitCode() != want)) {
			t.Fatalf("exit %v, want %d: %s", err, want, out)
		}
		return string(out)
	}
	want := `    "KeyCapabilities.devices.create.nodeAttributes"
      "listTailnetKeys.keys[].capabilities.devices.create.nodeAttributes"
    "TailnetSettings.adminConsoleSessionTimeoutMinutes"
      "getTailnetSettings.adminConsoleSessionTimeoutMinutes"
    "VIPServiceInfo.id"
      "getService.id"
      "listServices.vipServices[].id"
`
	got := report(base, next, 0)
	if strings.Count(got, "\n    \"") != 3 || !strings.HasSuffix(got, want) || !strings.Contains(got, "Informational") || got != report(base, next, 0) {
		t.Fatalf("unexpected summary:\n%s", got)
	}
	for _, doc := range []string{next, base} {
		if out := report(next, doc, 0); !strings.Contains(out, "No new response properties") {
			t.Fatalf("unexpected additions: %s", out)
		}
	}
	if out := report(base, "{", 2); !strings.Contains(out, "loading -new") {
		t.Fatalf("invalid input: %s", out)
	}
	report(base, "{}", 2)
}
