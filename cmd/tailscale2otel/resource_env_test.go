package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// Start the real command in an isolated process so the SDK sees exactly the
// ambient resource input under test, including on the final export at exit.
func TestResourceEnvironmentOnExport(t *testing.T) {
	if cfg := os.Getenv("TEST_RESOURCE_ENV_CONFIG"); cfg != "" {
		os.Args = []string{"tailscale2otel", "-once", "-config", cfg}
		main()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	upstream := fakeHeadscaleServer(t, false)
	for _, enabled := range []bool{false, true} {
		t.Run(strconv.FormatBool(enabled), func(t *testing.T) {
			var mu sync.Mutex
			var payload strings.Builder
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/v1/metrics" {
					mu.Lock()
					_, err := io.Copy(&payload, r.Body)
					mu.Unlock()
					if err != nil {
						t.Error(err)
					}
				}
				w.Header().Set("Content-Type", "application/x-protobuf")
			}))
			defer sink.Close()
			cfg := writeTempConfig(t, headscaleDevicesYAML(upstream.URL, filepath.Join(t.TempDir(), "checkpoint.json"), sink.URL)+`
pii_filter:
  hostnames: false
resource:
  attributes:
    test.local: local-marker
`)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, exe, "-test.run=^TestResourceEnvironmentOnExport$")
			cmd.Env = []string{
				"TEST_RESOURCE_ENV_CONFIG=" + cfg,
				"TS2OTEL_RESOURCE__FROM_ENV=" + strconv.FormatBool(enabled),
				"TS2OTEL_OTLP__COMPRESSION=none",
				"OTEL_SERVICE_NAME=wrong-service",
				"OTEL_RESOURCE_ATTRIBUTES=test.remote=allowed%20marker,host.name=denied-host,service.version=denied-version,service.namespace=denied-namespace,oversized=" + strings.Repeat("z", 257),
			}
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("once failed: %v, %s", err, output)
			}
			mu.Lock()
			defer mu.Unlock()
			wire := payload.String()
			if !strings.Contains(wire, "local-marker") {
				t.Fatal("no configured resource on exported metrics")
			}
			if strings.Contains(wire, "allowed marker") != enabled {
				t.Errorf("ambient marker did not follow from_env=%t", enabled)
			}
			for _, denied := range []string{"wrong-service", "denied-host", "denied-version", "denied-namespace", strings.Repeat("z", 257)} {
				if strings.Contains(wire, denied) {
					t.Errorf("exported forbidden ambient resource value %q", denied)
				}
			}
		})
	}
}
