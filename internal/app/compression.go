package app

import (
	"cmp"
	"os"
	"strings"

	"github.com/rknightion/tailscale2otel/v6/internal/config"
)

// EffectiveCompression reports the compression setting and the key that
// supplies it for an active OTLP signal. Never echo raw SDK input.
func EffectiveCompression(cfg *config.Config, signal string) (value, source string) {
	var c config.OTLPSignalConfig
	switch signal {
	case "metrics":
		c = cfg.OTLP.Metrics
	case "logs":
		c = cfg.OTLP.Logs
	case "traces":
		if !cfg.Tracing.Enabled {
			return "", ""
		}
		c = cfg.OTLP.Traces
	default:
		return "", ""
	}
	override := signalOverride
	if cfg.PrometheusOnly() {
		override = prometheusOnlySignal
	}
	ov := override(c)
	if (ov != nil && ov.Enabled != nil && !*ov.Enabled) || cmp.Or(c.Protocol, cfg.OTLP.Protocol) == "stdout" {
		return "", ""
	}
	// A per-signal transport replaces the entire common transport, even
	// when only the timeout is set. Use the runtime mapping for this test.
	if ov != nil && ov.Transport != nil {
		if c.Compression != "" {
			return c.Compression, "otlp." + signal + ".compression"
		}
	} else if cfg.OTLP.Compression != "" {
		return cfg.OTLP.Compression, "otlp.compression"
	}
	for _, key := range []string{"OTEL_EXPORTER_OTLP_" + strings.ToUpper(signal) + "_COMPRESSION", "OTEL_EXPORTER_OTLP_COMPRESSION"} {
		v := os.Getenv(key)
		// Only the metric and trace exporters trim whitespace in the
		// pinned SDK. All three ignore unknown enumerations.
		if signal != "logs" {
			v = strings.TrimSpace(v)
		}
		switch strings.ToLower(v) {
		case "none", "gzip":
			return strings.ToLower(v), key
		}
	}
	return "none", "sdk_default"
}
