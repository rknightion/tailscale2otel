package config_test

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/config"
)

func TestApertureConfig(t *testing.T) {
	c := config.Default()
	if c.Aperture.Enabled {
		t.Fatal("Aperture must be off by default")
	}
	c.Aperture.Enabled = true
	c.Admin.Auth.Token = "synthetic-admin"
	for _, tc := range []struct {
		admin bool
		token config.Secret
	}{
		{false, "synthetic-hook"}, {true, ""}, {true, "synthetic-admin"}, {true, "two words"},
	} {
		c.Admin.Enabled = tc.admin
		c.Aperture.Token = tc.token
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "aperture") || strings.Contains(err.Error(), "synthetic-") {
			t.Errorf("expected safe aperture validation error, got %v", err)
		}
	}
	t.Setenv("TS2OTEL_ADMIN__ENABLED", "true")
	t.Setenv("TS2OTEL_APERTURE__ENABLED", "true")
	t.Setenv("TS2OTEL_APERTURE__TOKEN", "synthetic-hook")
	cfg, err := config.Load("")
	if err != nil || !cfg.Aperture.Enabled || cfg.Aperture.Token != "synthetic-hook" {
		t.Fatalf("loading Aperture environment: %v", err)
	}
}

func TestApertureTelemetryConfigLoad(t *testing.T) {
	load := func(t *testing.T, contents string) (*config.Config, error) {
		t.Helper()
		file := filepath.Join(t.TempDir(), "config.yaml")
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		return config.Load(file)
	}
	t.Run("quota-only", func(t *testing.T) {
		cfg, err := load(t, "aperture:\n  quotas_url: https://gateway.example.test:8443/api/quotas\n")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Aperture.QuotasURL != "https://gateway.example.test:8443/api/quotas" || cfg.Aperture.Enabled ||
			cfg.Aperture.AgentObservability || cfg.Headscale.PropagateTraceContext || cfg.Collectors.NodeMetrics.NativeHistograms {
			t.Fatal("quota polling must be independent of the receiver and other opt-ins")
		}
	})
	t.Run("metrics-only", func(t *testing.T) {
		t.Setenv("TS2OTEL_APERTURE__METRICS_URL", "https://gateway.example.test/metrics")
		cfg, err := load(t, "{}")
		if err != nil {
			t.Fatal(err)
		}
		if cfg.Aperture.MetricsURL != "https://gateway.example.test/metrics" || cfg.Aperture.QuotasURL != "" ||
			cfg.Aperture.Enabled || cfg.Aperture.AgentObservability {
			t.Fatal("gateway metrics must work independently of quota polling and the receiver")
		}
	})
	t.Run("one restriction and the opt-in caller", func(t *testing.T) {
		cfg, err := load(t, "aperture:\n  providers: [provider-a]\n")
		if err != nil || cfg.Aperture.CallerDimension || cfg.Aperture.CombinationLimit < 1 {
			t.Fatalf("one allowlist alone must load with the caller off and a limit set, got %+v, %v", cfg, err)
		}
		t.Setenv("TS2OTEL_APERTURE__CALLER_DIMENSION", "true")
		t.Setenv("TS2OTEL_APERTURE__COMBINATION_LIMIT", "7")
		cfg, err = load(t, "{}")
		if err != nil || !cfg.Aperture.CallerDimension || cfg.Aperture.CombinationLimit != 7 {
			t.Fatalf("environment overrides were not applied: %v", err)
		}
	})
	t.Run("environment overlay", func(t *testing.T) {
		t.Setenv("TS2OTEL_APERTURE__MODELS", " one , vendor/model:beta ")
		t.Setenv("TS2OTEL_APERTURE__AGENT_OBSERVABILITY", "true")
		t.Setenv("TS2OTEL_APERTURE__TOKEN", "synthetic-hook")
		t.Setenv("TS2OTEL_HEADSCALE__PROPAGATE_TRACE_CONTEXT", "true")
		t.Setenv("TS2OTEL_COLLECTORS__NODE_METRICS__NATIVE_HISTOGRAMS", "true")
		cfg, err := load(t, "admin:\n  enabled: true\ntracing:\n  enabled: true\naperture:\n  enabled: true\n  providers: [provider-a]\n  models: [from-yaml]\n")
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Aperture.AgentObservability || !cfg.Headscale.PropagateTraceContext || !cfg.Collectors.NodeMetrics.NativeHistograms ||
			!slices.Equal(cfg.Aperture.Providers, []string{"provider-a"}) ||
			!slices.Equal(cfg.Aperture.Models, []string{"one", "vendor/model:beta"}) {
			t.Fatal("YAML allowlists and opt-in environment overrides were not applied")
		}
	})
	for _, tc := range []struct {
		name      string
		config    string
		key       string
		noTracing bool
	}{
		{"agent with one allowlist", "  enabled: true\n  token: synthetic-hook\n  agent_observability: true\n  providers: [provider-a]\n", "aperture.providers", false},
		{"zero combinations", "  combination_limit: 0\n", "aperture.combination_limit", false},
		{"too many combinations", "  combination_limit: 2501\n", "aperture.combination_limit", false},
		{"duplicates", "  providers: [provider-a, provider-a]\n  models: [model-a]\n", "aperture.providers", false},
		{"reserved label", "  providers: [provider-a]\n  models: [Other]\n", "aperture.models", false},
		{"long identifier", "  providers: [provider-a]\n  models: [" + strings.Repeat("x", 200) + "]\n", "aperture.models", false},
		{"unbounded list", "  providers: [" + strings.Repeat("provider-a,", 40) + "]\n  models: [model-a]\n", "aperture.providers", false},
		{"invalid identifier", "  providers: [provider-a]\n  models: ['private-value string']\n", "aperture.models", false},
		{"metrics rejects quota path", "  metrics_url: https://gateway.example.test/api/quotas\n", "aperture.metrics_url", false},
		{"metrics rejects escaped route", "  metrics_url: https://gateway.example.test/%6detrics\n", "aperture.metrics_url", false},
		{"metrics rejects a query", "  metrics_url: https://gateway.example.test/metrics?\n", "aperture.metrics_url", false},
		{"agent without webhook", "  agent_observability: true\n  providers: [provider-a]\n  models: [model-a]\n", "aperture.agent_observability", false},
		{"agent without tracing", "  enabled: true\n  token: synthetic-hook\n  agent_observability: true\n  providers: [provider-a]\n  models: [model-a]\n", "aperture.agent_observability", true},
		{"agent without lists", "  enabled: true\n  token: synthetic-hook\n  agent_observability: true\n", "aperture.providers", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			yaml := "admin:\n  enabled: true\naperture:\n" + tc.config
			if !tc.noTracing {
				yaml += "tracing:\n  enabled: true\n"
			}
			_, err := load(t, yaml)
			if err == nil || !strings.Contains(err.Error(), tc.key) || strings.Contains(err.Error(), "private-value") {
				t.Fatalf("expected a safe diagnostic for %s, got %v", tc.key, err)
			}
		})
	}
	withUserInfo := url.URL{Scheme: "https", Host: "gateway.example.test", Path: "/api/quotas", User: url.UserPassword("user", "private-value")}
	for _, endpoint := range []string{
		"http://gateway.example.test/api/quotas",
		withUserInfo.String(),
		"https://gateway.example.test/api/quotas?token=private-value",
		"https://gateway.example.test/api/quotas?",
		"https://gateway.example.test/api/quotas#",
		"https://gateway.example.test/api/%71uotas",
		"https://gateway.example.test/api/quotas/",
		"https://gateway.example.test:0/api/quotas",
		"https://gateway.example.test:65536/api/quotas",
	} {
		_, err := load(t, "aperture:\n  quotas_url: '"+endpoint+"'\n")
		if err == nil || !strings.Contains(err.Error(), "aperture.quotas_url") || strings.Contains(err.Error(), "private-value") {
			t.Fatalf("expected a safe quota URL diagnostic, got %v", err)
		}
	}
}
