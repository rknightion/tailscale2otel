package aperture

import (
	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
)

const group = "Receivers"

var (
	inflight = metricdoc.Metric{
		Name: "tailscale.aperture.inflight", Unit: semconv.UnitRequests, Instrument: metricdoc.UpDownCounter,
		Description: "HTTP requests currently being handled at the Aperture endpoint.", Group: group,
	}
	duration = metricdoc.Metric{
		Name: "tailscale.aperture.request.duration", Unit: semconv.UnitSeconds, Instrument: metricdoc.Histogram,
		Description: "Time spent handling each Aperture delivery, including rejections and replays.", Group: group,
	}
	rejected = metricdoc.Metric{
		Name: "tailscale.aperture.rejected", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Aperture HTTP requests rejected by the receiver, by bounded reason.",
		Attributes:  []string{semconv.AttrReason}, Group: group,
	}
	duplicates = metricdoc.Metric{
		Name: "tailscale.aperture.duplicates", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Aperture replays acknowledged without counting another completion.", Group: group,
	}
	lastReceived = metricdoc.Metric{
		Name: "tailscale.aperture.last_received_timestamp", Unit: semconv.UnitSeconds, Instrument: metricdoc.Gauge,
		Description: "Unix time of the last unique completion accepted by this process.", Group: group,
	}
	requests = metricdoc.Metric{
		Name: "tailscale.aperture.requests", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Completed Aperture requests accepted after replay suppression.",
		Group:       group,
	}
	modelRequests = metricdoc.Metric{
		Name: "tailscale.aperture.model.requests", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Unique Aperture completions by configured provider and model, with other for unmatched values.",
		Attributes:  []string{"gen_ai.provider.name", "gen_ai.request.model"}, Group: group,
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

// Catalog lists accounting and HTTP receiver metrics.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{requests, modelRequests, tokens, cost, inflight, duration, rejected, duplicates, lastReceived}
}

// LogCatalog describes the completion event.
func LogCatalog() []metricdoc.LogEvent { return []metricdoc.LogEvent{completed} }
