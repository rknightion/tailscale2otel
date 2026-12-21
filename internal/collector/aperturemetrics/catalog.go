package aperturemetrics

import (
	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
)

var (
	docSamples = metricdoc.Metric{
		Name:        "tailscale.aperture.gateway.samples",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Data points parsed from the latest Aperture gateway metrics scrape.",
		Group:       "Aperture",
	}
	docFamilies = metricdoc.Metric{
		Name:        "tailscale.aperture.gateway.families",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Metric families parsed from the latest Aperture gateway metrics scrape.",
		Group:       "Aperture",
	}
)

// Catalog describes the native gateway scrape metrics.
func Catalog() []metricdoc.Metric { return []metricdoc.Metric{docSamples, docFamilies} }
