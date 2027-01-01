package aperturemetrics

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
)

const (
	storageAttr     = "storage"
	statusClassAttr = "status_class"
	failureKindAttr = "failure_kind"
	sourceAttr      = "source"
	typeAttr        = "type"
	reasonAttr      = "reason"
	stateAttr       = "state"
	outcomeAttr     = "outcome"
	componentAttr   = "component"
	versionAttr     = "version"
	tokenTypeAttr   = "token_type"
	providerAttr    = "sandbox_provider"
	annAttr         = "announcement"
	surfaceAttr     = "surface"
	costBasisAttr   = "cost_basis"
	costSourceAttr  = "cost_basis_source"
	modelAttr       = "gen_ai.request.model"
	toolAttr        = "gen_ai.tool.name"
	routeAttr       = "http.route"
	methodAttr      = "http.request.method"
	codeAttr        = "http.response.status_code"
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
	docResponses     = gatewayGauge("responses.lifetime", semconv.UnitDimensionless, "Cumulative response totals reported by the Aperture gateway at scrape time, grouped by status class and model.", statusClassAttr, modelAttr)
	docHookCalls     = gatewayGauge("hook_calls.lifetime", semconv.UnitDimensionless, "Cumulative hook call totals reported by the Aperture gateway at scrape time, grouped by status class.", statusClassAttr)
	docFailures      = gatewayGauge("failures.lifetime", semconv.UnitDimensionless, "Cumulative failures reported by the Aperture gateway at scrape time, grouped by failure kind.", failureKindAttr)
	docDurationSum   = gatewayGauge("duration.lifetime_sum", semconv.UnitSeconds, "Cumulative request or hook response duration reported by the Aperture gateway at scrape time.", sourceAttr)
	docDurationCount = gatewayGauge("duration.lifetime_count", semconv.UnitDimensionless, "Cumulative number of duration observations reported by the Aperture gateway at scrape time.", sourceAttr)

	docResponseDuration = gatewayHistogram("response.duration", semconv.UnitSeconds, "Aperture model response and hook durations observed between gateway scrapes.", sourceAttr, modelAttr)

	docTokens           = gatewayGauge("tokens.lifetime", semconv.UnitDimensionless, "Cumulative LLM tokens reported by the Aperture gateway. Input includes cache reads and output includes reasoning, so do not add types.", tokenTypeAttr)
	docGenerationTokens = gatewayGauge("generation_tokens.lifetime", semconv.UnitDimensionless, "Cumulative persisted generation tokens reported by the Aperture gateway. Types are disjoint and add up to the total.", tokenTypeAttr)
	docInfo             = gatewayGauge("info", semconv.UnitDimensionless, "Aperture build running on the gateway. The value is always 1.", versionAttr)
	docStartTime        = gatewayGauge("start_time", semconv.UnitSeconds, "Unix time at which the Aperture gateway instance started.")
	docCaptureSize      = gatewayGauge("capture.size", semconv.UnitBytes, "Bytes of request and response capture data stored by the Aperture gateway, by encoding.", storageAttr)
	docCaptured         = gatewayGauge("captured_requests.lifetime", semconv.UnitDimensionless, "LLM requests the Aperture gateway has ever captured.")
	docHeaderDrops      = gatewayGauge("header_rows_dropped.lifetime", semconv.UnitDimensionless, "Header rows the Aperture gateway dropped because its write queue was full.")
	docHTTPRequests     = gatewayGauge("http.requests.lifetime", semconv.UnitDimensionless, "Cumulative HTTP requests served by the Aperture gateway, by route template, method and status code.", routeAttr, methodAttr, codeAttr)
	docHTTPDuration     = gatewayGauge("http.duration.lifetime_sum", semconv.UnitSeconds, "Cumulative HTTP request duration on the Aperture gateway, by route template, method and status code.", routeAttr, methodAttr, codeAttr)

	docChatUsers         = gatewayGauge("chat.users", semconv.UnitDimensionless, "Distinct Aperture chat users in the gateway's rolling seven day window.")
	docChatTurnsActive   = gatewayGauge("chat.turns_active", semconv.UnitDimensionless, "Aperture chat assistant turns running now.")
	docChatConversations = gatewayGauge("chat.conversations.lifetime", semconv.UnitDimensionless, "Aperture chat conversations ever created.")
	docChatMessages      = gatewayGauge("chat.messages.lifetime", semconv.UnitDimensionless, "Aperture chat messages ever created, by role.", typeAttr)
	docChatEvents        = gatewayGauge("chat.events.lifetime", semconv.UnitDimensionless, "Cumulative Aperture chat and sandbox events, by type. Tool drift also carries a reason.", typeAttr, reasonAttr)
	docChatBytes         = gatewayGauge("chat.data.lifetime", semconv.UnitBytes, "Cumulative bytes moved by Aperture chat and sandbox operations, by type.", typeAttr)
	docChatWebTools      = gatewayGauge("chat.web_tool_calls.lifetime", semconv.UnitDimensionless, "Aperture chat web tool executions, by tool.", toolAttr)
	docChatFlags         = gatewayGauge("chat.flags", semconv.UnitDimensionless, "Aperture chat feature and safety switches. 1 is enabled.", typeAttr)
	docRecoveryPending   = gatewayGauge("chat.recovery.pending", semconv.UnitDimensionless, "Unfinished Aperture chat turns awaiting recovery.")
	docRecoveryAge       = gatewayGauge("chat.recovery.oldest_checkpoint_age", semconv.UnitSeconds, "Age of the oldest pending Aperture chat checkpoint.")
	docRecoveryScan      = gatewayGauge("chat.recovery.last_scan_timestamp", semconv.UnitSeconds, "Unix time of the last successful Aperture chat recovery scan, or 0 before the first.")
	docSandboxVMs        = gatewayGauge("sandbox.vms", semconv.UnitDimensionless, "Aperture sandbox virtual machines, by state and provider.", stateAttr, providerAttr)
	docSandboxProbes     = gatewayGauge("sandbox.probes.lifetime", semconv.UnitDimensionless, "Aperture sandbox health probes since process start, by outcome and provider.", outcomeAttr, providerAttr)
	docTurnEnvelope      = gatewayHistogram("chat.turn.envelope.size", semconv.UnitBytes, "Compressed size of the envelope written when an Aperture chat turn starts.")
	docTurnGap           = gatewayHistogram("chat.turn.gap", semconv.UnitSeconds, "Idle time between Aperture chat turns in one conversation.")
	docRecoveryDelay     = gatewayHistogram("chat.turn.recovery_delay", semconv.UnitSeconds, "Time from an Aperture chat turn's last checkpoint to its resumption.")

	docAuthorizations  = gatewayGauge("connector.authorizations", semconv.UnitDimensionless, "Active connector authorizations on the Aperture gateway.")
	docFileStore       = gatewayGauge("file_store.size", semconv.UnitBytes, "Bytes of file content stored by the Aperture gateway, by store and location.", componentAttr, storageAttr)
	docOrphanBlobs     = gatewayGauge("file_store.orphan_blobs_removed.lifetime", semconv.UnitDimensionless, "Orphaned blobs removed by the Aperture gateway.")
	docAnnouncement    = gatewayGauge("announcement.users", semconv.UnitDimensionless, "Aperture users by state for each product announcement.", annAttr, surfaceAttr, stateAttr)
	docPriceRevision   = gatewayGauge("pricing.revision", semconv.UnitDimensionless, "Pricing publication revision in use on the Aperture gateway.")
	docPricePublished  = gatewayGauge("pricing.published_timestamp", semconv.UnitSeconds, "Unix time the Aperture gateway's pricing revision was published.")
	docPriceBuild      = gatewayGauge("pricing.resolver_construction", semconv.UnitSeconds, "Time the Aperture gateway took to build its pricing resolver.")
	docPriceUnknown    = gatewayGauge("pricing.unknown_model", semconv.UnitDimensionless, "Models without usable pricing on the Aperture gateway. The value is always 1.", modelAttr, costBasisAttr, costSourceAttr)
	docPriceHasUnknown = gatewayGauge("pricing.has_unknown", semconv.UnitDimensionless, "1 when the Aperture gateway has at least one model without pricing data.")
	docPriceResolve    = gatewayHistogram("pricing.resolve.duration", semconv.UnitSeconds, "Time the Aperture gateway spent estimating request cost.", costBasisAttr)
	docGrants          = gatewayGauge("grants", semconv.UnitDimensionless, "Grants defined in the Aperture gateway configuration.")
	docDiscoveryCache  = gatewayGauge("model_discovery_cache.size", semconv.UnitBytes, "Bytes on disk of the Aperture model discovery snapshot.")
)

// Catalog describes the native gateway scrape metrics.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{
		docSamples, docFamilies, docInflight, docUsers, docUnknownModels, docStorage,
		docResponses, docHookCalls, docFailures, docDurationSum, docDurationCount,
		docResponseDuration, docTokens, docGenerationTokens, docInfo, docStartTime,
		docCaptureSize, docCaptured, docHeaderDrops, docHTTPRequests, docHTTPDuration,
		docChatUsers, docChatTurnsActive, docChatConversations, docChatMessages, docChatEvents,
		docChatBytes, docChatWebTools, docChatFlags, docRecoveryPending, docRecoveryAge,
		docRecoveryScan, docSandboxVMs, docSandboxProbes, docTurnEnvelope, docTurnGap,
		docRecoveryDelay, docAuthorizations, docFileStore, docOrphanBlobs, docAnnouncement,
		docPriceRevision, docPricePublished, docPriceBuild, docPriceUnknown, docPriceHasUnknown,
		docPriceResolve, docGrants, docDiscoveryCache,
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

func gatewayHistogram(suffix, unit, description string, labels ...string) metricdoc.Metric {
	m := gatewayGauge(suffix, unit, description, labels...)
	m.Instrument = metricdoc.Histogram
	return m
}
