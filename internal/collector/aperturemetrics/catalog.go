package aperturemetrics

import (
	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
)

const (
	storageAttr     = "storage"
	statusClassAttr = "status_class"
	failureKindAttr = "failure_kind"
	sourceAttr      = "source"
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
	docInflight      = gatewayGauge("inflight", semconv.UnitDimensionless, "Requests currently in flight on the Aperture gateway.")
	docUsers         = gatewayGauge("users", semconv.UnitDimensionless, "Active users reported by the Aperture gateway.")
	docUnknownModels = gatewayGauge("unknown_models", semconv.UnitDimensionless, "Models with unknown pricing on the Aperture gateway.")
	docStorage       = gatewayGauge("storage", semconv.UnitBytes, "Aperture database and write-ahead log size.", storageAttr)
	docResponses     = gatewayGauge("responses.lifetime", semconv.UnitDimensionless, "Cumulative response totals reported by the Aperture gateway at scrape time, grouped by status class.", statusClassAttr)
	docHookCalls     = gatewayGauge("hook_calls.lifetime", semconv.UnitDimensionless, "Cumulative hook call totals reported by the Aperture gateway at scrape time, grouped by status class.", statusClassAttr)
	docFailures      = gatewayGauge("failures.lifetime", semconv.UnitDimensionless, "Cumulative failures reported by the Aperture gateway at scrape time, grouped by failure kind.", failureKindAttr)
	docDurationSum   = gatewayGauge("duration.lifetime_sum", semconv.UnitSeconds, "Cumulative request or hook response duration reported by the Aperture gateway at scrape time.", sourceAttr)
	docDurationCount = gatewayGauge("duration.lifetime_count", semconv.UnitDimensionless, "Cumulative number of duration observations reported by the Aperture gateway at scrape time.", sourceAttr)
)

// Catalog describes the native gateway scrape metrics.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{
		docSamples, docFamilies, docInflight, docUsers, docUnknownModels, docStorage,
		docResponses, docHookCalls, docFailures, docDurationSum, docDurationCount,
	}
}

func gatewayGauge(suffix, unit, description string, labels ...string) metricdoc.Metric {
	return metricdoc.Metric{
		Name:        "tailscale.aperture.gateway." + suffix,
		Unit:        unit,
		Instrument:  metricdoc.Gauge,
		Description: description,
		Attributes:  labels,
		Group:       "Aperture",
	}
}
