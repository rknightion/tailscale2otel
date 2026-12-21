package aperture

import (
	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
)

const group = "Receivers"

var (
	requests = metricdoc.Metric{
		Name: "tailscale.aperture.requests", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Completed Aperture requests accepted after replay suppression.",
		Group:       group,
	}
	tokens = metricdoc.Metric{
		Name: "tailscale.aperture.tokens", Unit: "{token}", Instrument: metricdoc.Counter,
		Description: "Reported Aperture tokens by type (input, output, cached or reasoning). Types can overlap.",
		Attributes:  []string{"token_type"},
		Group:       group,
	}
	cost = metricdoc.Metric{
		Name: "tailscale.aperture.estimated_cost", Unit: "{USD}", Instrument: metricdoc.Counter,
		Description: "Estimated Aperture cost in US dollars when reported.",
		Group:       group,
	}
	completed = metricdoc.LogEvent{
		Name: "tailscale.aperture.completed", Severity: "INFO",
		Description: "One record per accepted Aperture completion with only the numeric fields reported.",
		Attributes:  []string{"input_tokens", "output_tokens", "cached_tokens", "reasoning_tokens", "estimated_dollars"},
		Group:       group,
	}
)

// Catalog lists the receiver counters.
func Catalog() []metricdoc.Metric { return []metricdoc.Metric{requests, tokens, cost} }

// LogCatalog describes the completion event.
func LogCatalog() []metricdoc.LogEvent { return []metricdoc.LogEvent{completed} }
