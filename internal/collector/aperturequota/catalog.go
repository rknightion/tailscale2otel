package aperturequota

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
)

const balanceBandAttr = "balance_band"

var (
	docBuckets = metricdoc.Metric{
		Name:        "tailscale.aperture.quota.buckets",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Aperture quota buckets by remaining balance band.",
		Attributes:  []string{balanceBandAttr},
		Group:       "Aperture",
	}
	docPaused = metricdoc.Metric{
		Name:        "tailscale.aperture.quota.paused",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Aperture quota buckets reported as paused.",
		Group:       "Aperture",
	}
)

// Catalog describes the quota snapshot metrics.
func Catalog() []metricdoc.Metric { return []metricdoc.Metric{docBuckets, docPaused} }
