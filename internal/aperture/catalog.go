package aperture

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
)

const group = "Receivers"

// Attribute keys without a shared constant. The gen_ai keys come from the
// separate OpenTelemetry GenAI registry.
const (
	attrProvider  = "gen_ai.provider.name"
	attrModel     = "gen_ai.request.model"
	attrClient    = "user_agent.name"
	attrUserAgent = "user_agent.original"
	attrPath      = "url.path"
	attrSession   = "session.id"
	attrRequest   = "tailscale.aperture.request.id"
	attrCostBasis = "tailscale.aperture.cost_basis"
	attrQuotaName = "tailscale.aperture.quota.name"
)

var (
	usageAttrs   = []string{attrProvider, attrModel, attrClient, semconv.AttrUserName}
	requestAttrs = []string{
		attrProvider, attrModel, attrClient, attrUserAgent, attrPath, semconv.AttrUserName,
		semconv.AttrNodeID, attrSession, attrRequest,
	}
)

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
		Description: "Aperture HTTP requests rejected by the receiver, by the admission check that failed.",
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
		Description: "Completed Aperture requests with a cost estimate, accepted after replay suppression. `user.name` is opt-in.",
		Attributes:  usageAttrs, Group: group,
	}
	noCost = metricdoc.Metric{
		Name: "tailscale.aperture.no_cost_reported", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Completed Aperture requests with no cost reported, accepted after replay suppression. The delivery does not say why: the upstream call can have failed or the model can be unpriced. `tailscale.aperture.requests` excludes them. `user.name` is opt-in.",
		Attributes:  usageAttrs, Group: group,
	}
	modelRequests = metricdoc.Metric{
		Name: "tailscale.aperture.model.requests", Unit: semconv.UnitRequests, Instrument: metricdoc.Counter,
		Description: "Unique Aperture completions with a cost estimate, by provider and model. Values outside a configured allowlist or the combination limit use `other`.",
		Attributes:  []string{attrProvider, attrModel}, Group: group,
	}
	tokens = metricdoc.Metric{
		Name: "tailscale.aperture.tokens", Unit: "{token}", Instrument: metricdoc.Counter,
		Description: "Reported Aperture tokens by type (input, output, cached or reasoning). Types can overlap. `user.name` is opt-in.",
		Attributes:  append([]string{"token_type"}, usageAttrs...),
		Group:       group,
	}
	cost = metricdoc.Metric{
		Name: "tailscale.aperture.estimated_cost", Unit: "{USD}", Instrument: metricdoc.Counter,
		Description: "Estimated Aperture cost in US dollars when reported. `user.name` is opt-in.",
		Attributes:  usageAttrs, Group: group,
	}
	quotaRemaining = metricdoc.Metric{
		Name: "tailscale.aperture.quota.remaining", Unit: "{USD}", Instrument: metricdoc.Gauge,
		Description: "Latest remaining balance of an Aperture quota bucket in US dollars, as reported with a completion.",
		Attributes:  []string{attrQuotaName}, Group: group,
	}
	quotaCapacity = metricdoc.Metric{
		Name: "tailscale.aperture.quota.capacity", Unit: "{USD}", Instrument: metricdoc.Gauge,
		Description: "Latest capacity of an Aperture quota bucket in US dollars, as reported with a completion.",
		Attributes:  []string{attrQuotaName}, Group: group,
	}
	completed = metricdoc.LogEvent{
		Name: "tailscale.aperture.completed", Severity: "INFO",
		Description: "One record per accepted Aperture completion with a cost estimate, carrying only the request details and numbers reported.",
		Attributes: append([]string{
			"input_tokens", "output_tokens", "cached_tokens", "reasoning_tokens", "estimated_dollars", attrCostBasis,
		}, requestAttrs...),
		Group: group,
	}
	noCostLog = metricdoc.LogEvent{
		Name: "tailscale.aperture.no_cost_reported", Severity: "INFO",
		Description: "One record per accepted Aperture completion with no cost reported, carrying only the request details reported.",
		Attributes:  requestAttrs, Group: group,
	}
)

// Catalog lists accounting and HTTP receiver metrics.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{requests, noCost, modelRequests, tokens, cost, quotaRemaining, quotaCapacity, inflight, duration, rejected, duplicates, lastReceived}
}

// LogCatalog describes the completion events.
func LogCatalog() []metricdoc.LogEvent { return []metricdoc.LogEvent{completed, noCostLog} }
