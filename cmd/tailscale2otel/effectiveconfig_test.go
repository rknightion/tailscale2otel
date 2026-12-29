package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/config"

	"go.yaml.in/yaml/v4"
)

// TestRun_PrintEffectiveConfigJSON is the #309 acceptance check: every key
// appears with its effective, redacted value, as one machine-readable JSON
// document on stdout.
func TestRun_PrintEffectiveConfigJSON(t *testing.T) {
	path := writeTempConfig(t, minimalValidYAML)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-config", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if stderr.String() != "" {
		t.Errorf("stderr = %q, want empty", stderr.String())
	}

	var entries []effectiveConfigEntry
	if err := json.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("stdout is not a JSON array: %v\nstdout=%s", err, stdout.String())
	}
	if len(entries) == 0 {
		t.Fatal("expected at least one entry")
	}

	byKey := map[string]effectiveConfigEntry{}
	for _, e := range entries {
		byKey[e.Key] = e
	}
	got, ok := byKey["tailscale.tailnet"]
	if !ok {
		t.Fatal("tailscale.tailnet missing from output")
	}
	if got.Value != "acme.org" {
		t.Errorf("tailscale.tailnet value = %v, want acme.org", got.Value)
	}

	// The secret must never appear as a value anywhere in the raw output.
	if strings.Contains(stdout.String(), "csecret") {
		t.Errorf("secret leaked into -print-effective-config output: %s", stdout.String())
	}
	secretEntry, ok := byKey["tailscale.auth.oauth.client_secret"]
	if !ok {
		t.Fatal("tailscale.auth.oauth.client_secret missing from output")
	}
	if !secretEntry.Secret || !secretEntry.Set {
		t.Errorf("client_secret entry = %+v, want Secret=true Set=true", secretEntry)
	}
	if secretEntry.Value != nil {
		t.Errorf("client_secret entry carries a Value (%v), want none", secretEntry.Value)
	}

	// Provenance must be absent (empty string, omitted from JSON) unless
	// -print-effective-config-provenance was passed.
	if got.Provenance != "" {
		t.Errorf("tailscale.tailnet provenance = %q, want empty (provenance not requested)", got.Provenance)
	}
}

// TestRun_PrintEffectiveConfigProvenance asserts -print-effective-config
// -provenance adds the winning-layer report without ever adding value
// content for a secret field.
func TestRun_PrintEffectiveConfigProvenance(t *testing.T) {
	path := writeTempConfig(t, minimalValidYAML)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-print-effective-config-provenance", "-config", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	var entries []effectiveConfigEntry
	if err := json.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("stdout is not a JSON array: %v\nstdout=%s", err, stdout.String())
	}
	byKey := map[string]effectiveConfigEntry{}
	for _, e := range entries {
		byKey[e.Key] = e
	}

	if got := byKey["tailscale.tailnet"].Provenance; got != "file" {
		t.Errorf("tailscale.tailnet provenance = %q, want %q", got, "file")
	}
	if got := byKey["admin.enabled"].Provenance; got != "default" {
		t.Errorf("admin.enabled provenance = %q, want %q", got, "default")
	}
	// The secret's provenance is reported, but never its value.
	if got := byKey["tailscale.auth.oauth.client_secret"].Provenance; got != "file" {
		t.Errorf("client_secret provenance = %q, want %q", got, "file")
	}
	if strings.Contains(stdout.String(), "csecret") {
		t.Errorf("secret leaked with -print-effective-config-provenance: %s", stdout.String())
	}
}

func TestRun_PrintEffectiveConfigProvenanceLoadParity(t *testing.T) {
	const base = `
tailnets:
  - name: fleet-a
    auth:
      method: oauth
      oauth:
        client_id: fixture-a
        client_secret: fixture-file-value
  - name: fleet.b
    auth:
      method: oauth
      oauth:
        client_id: fixture-b
`
	const nullCapacity = "collectors:\n  flowlogs:\n    replay_seen_capacity: null\n"
	const capacityKey = "collectors.flowlogs.replay_seen_capacity"
	const capacityEnv = "TS2OTEL_COLLECTORS__FLOWLOGS__REPLAY_SEEN_CAPACITY"
	t.Setenv(capacityEnv, "")
	t.Setenv("TS2OTEL_TAILNET_FLEET_A__AUTH__OAUTH__CLIENT_SECRET", "fixture-overlay-a")
	t.Setenv("TS2OTEL_TAILNET_FLEET_B__AUTH__OAUTH__CLIENT_SECRET", "fixture-overlay-b")

	readEntries := func(path string) map[string]effectiveConfigEntry {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"-print-effective-config", "-print-effective-config-provenance", "-config", path}, &stdout, &stderr); code != 0 {
			t.Fatalf("exit code = %d, want 0; stderr=%s", code, stderr.String())
		}
		var entries []effectiveConfigEntry
		if err := json.Unmarshal(stdout.Bytes(), &entries); err != nil {
			t.Fatalf("stdout is not a JSON array: %v", err)
		}
		byKey := make(map[string]effectiveConfigEntry, len(entries))
		for _, e := range entries {
			byKey[e.Key] = e
		}
		return byKey
	}

	omitted := readEntries(writeTempConfig(t, base))[capacityKey]
	path := writeTempConfig(t, base+nullCapacity)
	entries := readEntries(path)
	if got := entries[capacityKey]; got.Provenance != "default" || got.Value != omitted.Value {
		t.Errorf("%s: null gives provenance %q and value %v, want default and omitted value %v", capacityKey, got.Provenance, got.Value, omitted.Value)
	}

	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	for i, tc := range []struct{ key, value string }{
		{"tailnets.0.auth.oauth.client_secret", "fixture-overlay-a"},
		{"tailnets.1.auth.oauth.client_secret", "fixture-overlay-b"},
	} {
		if cfg.Tailnets[i].Auth.OAuth.ClientSecret.Reveal() != tc.value {
			t.Errorf("%s: Load did not apply the named overlay", tc.key)
		}
		e := entries[tc.key]
		if !e.Secret || !e.Set || e.Value != nil {
			t.Errorf("%s: want a set, redacted secret", tc.key)
		}
		if e.Provenance != "env" {
			t.Errorf("%s: provenance = %q, want env", tc.key, e.Provenance)
		}
	}

	t.Setenv(capacityEnv, "1234")
	if got := readEntries(path)[capacityKey]; got.Provenance != "env" || got.Value != float64(1234) {
		t.Errorf("%s: override gives provenance %q and value %v, want env and 1234", capacityKey, got.Provenance, got.Value)
	}
}

// TestRun_PrintEffectiveConfigYAML asserts the -print-effective-config-format
// yaml path produces valid, parseable YAML with the same content.
func TestRun_PrintEffectiveConfigYAML(t *testing.T) {
	path := writeTempConfig(t, minimalValidYAML)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-print-effective-config-format", "yaml", "-config", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	var entries []effectiveConfigEntry
	if err := yaml.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("stdout is not valid YAML: %v\nstdout=%s", err, stdout.String())
	}
	found := false
	for _, e := range entries {
		if e.Key == "tailscale.tailnet" && e.Value == "acme.org" {
			found = true
		}
	}
	if !found {
		t.Errorf("tailscale.tailnet=acme.org not found in YAML output:\n%s", stdout.String())
	}
	if strings.Contains(stdout.String(), "csecret") {
		t.Errorf("secret leaked into YAML output: %s", stdout.String())
	}
}

// TestRun_PrintEffectiveConfigDeterministic guards the #309 acceptance line
// "output is deterministic": two runs against the same config must produce
// byte-identical stdout.
func TestRun_PrintEffectiveConfigDeterministic(t *testing.T) {
	path := writeTempConfig(t, minimalValidYAML)

	var a, b bytes.Buffer
	var stderr bytes.Buffer
	if code := run([]string{"-print-effective-config", "-config", path}, &a, &stderr); code != 0 {
		t.Fatalf("run 1: exit code = %d", code)
	}
	if code := run([]string{"-print-effective-config", "-config", path}, &b, &stderr); code != 0 {
		t.Fatalf("run 2: exit code = %d", code)
	}
	if a.String() != b.String() {
		t.Fatalf("output not deterministic across runs:\na=%s\nb=%s", a.String(), b.String())
	}
}

// TestRun_PrintEffectiveConfigMultiTailnet is the #309 acceptance line
// "multi-tailnet and dynamic maps are covered".
func TestRun_PrintEffectiveConfigMultiTailnet(t *testing.T) {
	const y = `
tailnets:
  - name: "one"
    auth:
      method: apikey
      apikey: "tskey-one"
  - name: "two"
    auth:
      method: apikey
      apikey: "tskey-two"
`
	path := writeTempConfig(t, y)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-config", path}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}

	var entries []effectiveConfigEntry
	if err := json.Unmarshal(stdout.Bytes(), &entries); err != nil {
		t.Fatalf("stdout is not a JSON array: %v", err)
	}
	byKey := map[string]effectiveConfigEntry{}
	for _, e := range entries {
		byKey[e.Key] = e
	}
	for _, key := range []string{"tailnets.0.name", "tailnets.1.name"} {
		if _, ok := byKey[key]; !ok {
			t.Errorf("key %q missing — multi-tailnet entries must be covered individually", key)
		}
	}
	if strings.Contains(stdout.String(), "tskey-one") || strings.Contains(stdout.String(), "tskey-two") {
		t.Errorf("multi-tailnet secrets leaked: %s", stdout.String())
	}
}

// TestRun_PrintEffectiveConfigInvalidFormat rejects an unknown
// -print-effective-config-format value rather than silently defaulting.
func TestRun_PrintEffectiveConfigInvalidFormat(t *testing.T) {
	path := writeTempConfig(t, minimalValidYAML)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-print-effective-config-format", "toml", "-config", path}, &stdout, &stderr)
	if code != 2 {
		t.Fatalf("exit code = %d, want 2; stdout=%s stderr=%s", code, stdout.String(), stderr.String())
	}
	if stderr.String() == "" {
		t.Error("expected an error on stderr for an unknown format")
	}
}

// TestRun_PrintEffectiveConfigLoadError asserts a bad config still fails
// loudly (on stderr, non-zero exit) rather than printing a partial/garbage
// effective-config document.
func TestRun_PrintEffectiveConfigLoadError(t *testing.T) {
	path := writeTempConfig(t, invalidYAML)
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-config", path}, &stdout, &stderr)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if stderr.String() == "" {
		t.Error("expected an error on stderr")
	}
	if stdout.String() != "" {
		t.Errorf("stdout should be empty on error, got %q", stdout.String())
	}
}

// TestRun_PrintEffectiveConfigYAMLGolden pins the effective configuration output,
// including duration decoding, environment overrides, nested maps and redaction.
func TestRun_PrintEffectiveConfigYAMLGolden(t *testing.T) {
	// The diagnostic intentionally includes ambient SDK compression choices.
	for _, key := range []string{"OTEL_EXPORTER_OTLP_COMPRESSION", "OTEL_EXPORTER_OTLP_LOGS_COMPRESSION", "OTEL_EXPORTER_OTLP_METRICS_COMPRESSION", "OTEL_EXPORTER_OTLP_TRACES_COMPRESSION"} {
		t.Setenv(key, "")
	}
	t.Setenv("TS2OTEL_COLLECTORS__DEVICES__INTERVAL", "37s")
	path := writeTempConfig(t, minimalValidYAML+`
collectors:
  devices:
    interval: 19s
  users:
    interval: 7s
profiling:
  pyroscope:
    tags:
      zone: example-zone
      team: example-team
otlp:
  headers:
    X-Example: fixture-secret
`)
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Collectors.Devices.Interval.D() != 37*time.Second || cfg.Collectors.Users.Interval.D() != 7*time.Second {
		t.Fatal("file durations or environment override decoded incorrectly")
	}
	if cfg.Profiling.Pyroscope.Tags["zone"] != "example-zone" || cfg.Profiling.Pyroscope.Tags["team"] != "example-team" || cfg.OTLP.Headers["X-Example"].Reveal() != "fixture-secret" {
		t.Fatal("nested maps decoded incorrectly")
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"-print-effective-config", "-print-effective-config-provenance", "-print-effective-config-format", "yaml", "-config", path}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit=%d stderr=%s", code, &stderr)
	}
	golden, err := os.ReadFile(filepath.Join("testdata", "effectiveconfig.golden.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(stdout.Bytes(), golden) {
		t.Fatalf("effective config differs from golden:\n%s", &stdout)
	}
}

func TestPrintCompressionProvenance(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_COMPRESSION", "gzip")
	t.Setenv("OTEL_EXPORTER_OTLP_LOGS_COMPRESSION", "invalid-private-value")
	t.Setenv("OTEL_EXPORTER_OTLP_METRICS_COMPRESSION", "none")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_COMPRESSION", "none")
	path := writeTempConfig(t, minimalValidYAML+`
tracing:
  enabled: true
otlp:
  protocol: http
  compression: none
  logs:
    timeout: 20s
  traces:
    compression: gzip
`)
	var out, stderr bytes.Buffer
	if run([]string{"-print-effective-config", "-print-effective-config-provenance", "-config", path}, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	if strings.Contains(out.String(), "invalid-private-value") {
		t.Fatal("raw SDK input in diagnostics")
	}
	var entries []effectiveConfigEntry
	if err := json.Unmarshal(out.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	got := map[string][2]string{}
	for _, entry := range entries {
		if entry.CompressionSource != "" {
			got[entry.Key] = [2]string{entry.EffectiveCompression, entry.CompressionSource}
		}
	}
	for signal, want := range map[string][2]string{
		"metrics": {"none", "otlp.compression"},
		"logs":    {"gzip", "OTEL_EXPORTER_OTLP_COMPRESSION"},
		"traces":  {"gzip", "otlp.traces.compression"},
	} {
		if v := got["otlp."+signal+".compression"]; v != want {
			t.Errorf("%s compression %v, want %v", signal, v, want)
		}
	}
}

func TestPrintCompressionProvenancePrometheus(t *testing.T) {
	var received atomic.Bool
	sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/metrics" || r.Header.Get("Content-Encoding") != "gzip" {
			t.Errorf("unexpected export to %s with encoding %q", r.URL.Path, r.Header.Get("Content-Encoding"))
		} else {
			received.Store(true)
		}
		w.Header().Set("Content-Type", "application/x-protobuf")
	}))
	defer sink.Close()
	upstream := fakeHeadscaleServer(t, false)
	path := writeTempConfig(t, headscaleDevicesYAML(upstream.URL, filepath.Join(t.TempDir(), "checkpoint.json"), sink.URL))
	// Metrics explicitly opts back in, logs inherit only the common endpoint
	// and traces explicitly opt out despite having their own endpoint.
	t.Setenv("TS2OTEL_DELIVERY__MODE", "prometheus")
	t.Setenv("TS2OTEL_OTLP__METRICS__ENDPOINT", sink.URL)
	t.Setenv("TS2OTEL_OTLP__METRICS__COMPRESSION", "gzip")
	t.Setenv("TS2OTEL_TRACING__ENABLED", "true")
	t.Setenv("TS2OTEL_OTLP__TRACES__ENDPOINT", sink.URL)
	t.Setenv("TS2OTEL_OTLP__TRACES__ENABLED", "false")

	var out, stderr bytes.Buffer
	if run([]string{"-once", "-config", path}, &out, &stderr) != 0 || !received.Load() {
		t.Fatalf("no successful compressed OTLP metric export: %s", &stderr)
	}
	out.Reset()
	if run([]string{"-print-effective-config", "-print-effective-config-provenance", "-config", path}, &out, &stderr) != 0 {
		t.Fatal(stderr.String())
	}
	var entries []effectiveConfigEntry
	if err := json.Unmarshal(out.Bytes(), &entries); err != nil {
		t.Fatal(err)
	}
	got := map[string][2]string{}
	for _, entry := range entries {
		if entry.CompressionSource != "" || entry.EffectiveCompression != "" {
			got[entry.Key] = [2]string{entry.EffectiveCompression, entry.CompressionSource}
		}
	}
	const key = "otlp.metrics.compression"
	if len(got) != 1 || got[key] != [2]string{"gzip", key} {
		t.Errorf("compression diagnostics = %v, want gzip from %s for metrics only", got, key)
	}
}
