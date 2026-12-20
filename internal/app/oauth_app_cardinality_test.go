package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/config"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

func TestOAuthAppCardinality(t *testing.T) {
	for _, tc := range []struct {
		name, yamlSetting, envSetting string
		wantApps, wantPerApp, wantKey bool
	}{
		{name: "omitted_defaults_on", wantApps: true, wantPerApp: true},
		{name: "yaml_aggregate_only", yamlSetting: "    oauth_app: false\n", wantApps: true, wantKey: true},
		{name: "env_overrides_yaml", yamlSetting: "    oauth_app: true\n", envSetting: "false", wantApps: true, wantKey: true},
		{name: "collector_disabled", yamlSetting: "    oauth_app: true\n", wantKey: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TS2OTEL_CARDINALITY__PER_ENTITY__OAUTH_APP", tc.envSetting)
			path := filepath.Join(t.TempDir(), "config.yaml")
			data := fmt.Sprintf(`tailscale:
  tailnet: example.com
  auth:
    method: apikey
    apikey: synthetic
pii_filter:
  free_text_details: false
admin:
  enabled: false
self_observability:
  enabled: false
cardinality:
  per_entity:
    key: %t
%scollectors:
  keys:
    enabled: true
  oauth_apps:
    enabled: %t
`, tc.wantKey, tc.yamlSetting, tc.wantApps)
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
			cfg, err := config.Load(path)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}
			upstream := oauthInventoryFixture()
			defer upstream.Close()
			rec := telemetrytest.NewWithPII(piiCategories(cfg.PIIFilter))
			a := baseTestApp(t, cfg, upstream.URL, rec)
			keyCollector := oauthInventoryCollector(t, a, "keys")
			if keyCollector == nil {
				t.Fatal("keys collector is missing")
			}
			if err := keyCollector.Collect(t.Context(), rec.Emitter()); err != nil {
				t.Fatal(err)
			}
			if points := rec.MetricPoints("tailscale.keys.count"); len(points) != 1 || points[0].Value != 1 {
				t.Errorf("key count = %v, want 1", points)
			}
			if got := len(rec.MetricPoints("tailscale.key.scopes")) > 0; got != tc.wantKey {
				t.Errorf("key scope gauge emitted = %t, want %t", got, tc.wantKey)
			}

			appCollector := oauthInventoryCollector(t, a, "oauth_apps")
			if got := appCollector != nil; got != tc.wantApps {
				t.Fatalf("OAuth app collector registered = %t, want %t", got, tc.wantApps)
			}
			if appCollector != nil {
				for _, change := range []string{"first_seen", "", "redirect_uris"} {
					poll := telemetrytest.NewWithPII(piiCategories(cfg.PIIFilter))
					if err := appCollector.Collect(t.Context(), poll.Emitter()); err != nil {
						t.Fatal(err)
					}
					assertOAuthAppPoll(t, poll, tc.wantPerApp, change)
				}
			}
		})
	}
}

func oauthInventoryCollector(t *testing.T, a *App, name string) collector.SnapshotCollector {
	t.Helper()
	for _, entry := range a.runtimes[0].registry.Entries() {
		if entry.Collector.Name() == name {
			snapshot, ok := entry.Collector.(collector.SnapshotCollector)
			if !ok {
				t.Fatalf("%q registered as %T, want a snapshot collector", name, entry.Collector)
			}
			return snapshot
		}
	}
	return nil
}

func oauthInventoryFixture() *httptest.Server {
	var polls atomic.Int32
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/tailnet/example.com/keys":
			fmt.Fprint(w, `{"keys":[{"id":"sample-key","keyType":"client","scopes":["devices:read"]}]}`)
		case "/api/v2/tailnet/example.com/oauth-apps":
			callback := "one"
			if polls.Add(1) >= 3 {
				callback = "two"
			}
			fmt.Fprintf(w, `{"oauthApps":[
				{"id":"sample-app","name":"sample-private-name","scopes":["devices:read"],
				 "redirectURIs":["https://example.com/private-callback-%s"],
				 "allowedNodeAttributes":["custom:private-node-attribute"],"created":"2026-01-02T00:00:00Z"},
				{"id":"undated-app"}
			]}`, callback)
		default:
			http.NotFound(w, r)
		}
	}))
}

func assertOAuthAppPoll(t *testing.T, rec *telemetrytest.Recorder, perApp bool, change string) {
	t.Helper()
	if points := rec.MetricPoints("tailscale.oauth_apps.count"); len(points) != 1 || points[0].Value != 2 || len(points[0].Attrs) != 0 {
		t.Errorf("fleet count = %v, want 2 without app labels", points)
	}
	if points := rec.MetricPoints("tailscale.oauth_apps.age"); len(points) != 1 || points[0].Count != 1 || len(points[0].Attrs) != 0 {
		t.Errorf("fleet age = %v, want one sample without app labels", points)
	}
	for _, suffix := range []string{"scopes", "scope_class", "node_attributes", "redirect_uris"} {
		points := rec.MetricPoints("tailscale.oauth_app." + suffix)
		if (len(points) > 0) != perApp {
			t.Errorf("%s points = %v, want per-app telemetry = %t", suffix, points, perApp)
		}
		for _, point := range points {
			if strings.Contains(fmt.Sprint(point.Attrs), "private-") {
				t.Errorf("private OAuth app value in %s labels", suffix)
			}
		}
	}
	var events []string
	for _, record := range rec.LogRecords() {
		if record.EventName != "tailscale.oauth_app.info" {
			continue
		}
		if strings.Contains(fmt.Sprint(record.Body, record.Attrs), "private-") {
			t.Error("private OAuth app value in info event")
		}
		if _, ok := record.Attrs["tailscale.oauth_app.updated"]; ok {
			t.Error("info event includes an update timestamp absent from the API")
		}
		events = append(events, record.Attrs["tailscale.oauth_app.id"]+":"+record.Attrs["tailscale.oauth_app.change"])
	}
	slices.Sort(events)
	want := ""
	if perApp && change != "" {
		want = "sample-app:" + change
		if change == "first_seen" {
			want += ",undated-app:first_seen"
		}
	}
	if got := strings.Join(events, ","); got != want {
		t.Errorf("app events = %q, want %q", got, want)
	}
}
