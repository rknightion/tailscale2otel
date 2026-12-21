package config_test

import (
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/config"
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
