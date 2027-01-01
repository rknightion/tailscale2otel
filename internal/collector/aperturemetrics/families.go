package aperturemetrics

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

// keep maps one source label to the attribute that survives. Every source
// label not listed, including instance, node and revision identity, is dropped.
type keep struct{ from, to string }

// mapping forwards one source family. Rows sharing a metric form one snapshot.
type mapping struct {
	family  string
	counter bool // the source type; a family of any other type is omitted
	metric  metricdoc.Metric
	fixed   telemetry.Attrs
	labels  []keep
}

func gauge(family string, metric metricdoc.Metric, labels ...keep) mapping {
	return mapping{family: family, metric: metric, labels: labels}
}

func counter(family string, metric metricdoc.Metric, labels ...keep) mapping {
	return mapping{family: family, counter: true, metric: metric, labels: labels}
}

func (m mapping) with(key, value string) mapping {
	m.fixed = telemetry.Attrs{key: value}
	return m
}

var sandboxProvider = keep{"provider", providerAttr}

var scalars = []mapping{
	gauge("aperture_llm_requests_inflight", docInflight),
	gauge("aperture_active_users", docUsers),
	gauge("aperture_pricing_unknown_models", docUnknownModels),
	gauge("aperture_db_size_bytes", docStorage).with(storageAttr, "db"),
	gauge("aperture_wal_size_bytes", docStorage).with(storageAttr, "wal"),
	counter("aperture_llm_responses_total", docResponses, keep{"status", statusClassAttr}, keep{"model", modelAttr}),
	counter("aperture_hook_calls_total", docHookCalls, keep{"status", statusClassAttr}),
	counter("aperture_auth_rejections_total", docFailures).with(failureKindAttr, "auth"),
	counter("aperture_model_routing_failures_total", docFailures).with(failureKindAttr, "routing"),
	counter("aperture_quota_violations_total", docFailures).with(failureKindAttr, "quota"),
	counter("aperture_sqlite_locked_errors_total", docFailures).with(failureKindAttr, "sqlite_locked"),
	counter("aperture_usage_reporting_failures_total", docFailures).with(failureKindAttr, "usage_reporting"),
	counter("aperture_llm_tokens_total", docTokens, keep{"type", tokenTypeAttr}),
	counter("aperture_generations_tokens_total", docGenerationTokens, keep{"type", tokenTypeAttr}),
	gauge("aperture_build_info", docInfo, keep{"version", versionAttr}),
	gauge("aperture_instance_start_time_seconds", docStartTime),
	gauge("aperture_capture_json_bytes_total", docCaptureSize).with(storageAttr, "json"),
	gauge("aperture_capture_raw_bytes_total", docCaptureSize).with(storageAttr, "raw"),
	counter("aperture_captured_requests_total", docCaptured),
	counter("aperture_header_write_dropped_rows_total", docHeaderDrops),

	gauge("aperture_chat_active_users", docChatUsers),
	gauge("aperture_chat_turns_active", docChatTurnsActive),
	counter("aperture_chat_conversations_total", docChatConversations),
	counter("aperture_chat_messages_total", docChatMessages, keep{"role", typeAttr}),
	counter("aperture_chat_frozen_tool_drift_total", docChatEvents, keep{"kind", reasonAttr}).with(typeAttr, "tool_drift"),
	counter("aperture_chat_project_instruction_edits_total", docChatEvents).with(typeAttr, "project_instruction_edit"),
	counter("aperture_chat_project_turns_total", docChatEvents).with(typeAttr, "project_turn"),
	counter("aperture_chat_turn_prefix_mismatch_total", docChatEvents).with(typeAttr, "turn_prefix_mismatch"),
	counter("aperture_chat_turn_unrecorded_calls_total", docChatEvents).with(typeAttr, "turn_unrecorded_call"),
	counter("aperture_chat_tool_result_expired_notices_total", docChatEvents).with(typeAttr, "tool_result_expired_notice"),
	counter("aperture_chat_tool_result_files_expired_total", docChatEvents).with(typeAttr, "tool_result_file_expired"),
	counter("aperture_chat_tool_result_truncations_total", docChatEvents).with(typeAttr, "tool_result_truncation"),
	counter("aperture_chat_sandbox_drained_files_total", docChatEvents).with(typeAttr, "sandbox_drained_file"),
	counter("aperture_chat_sandbox_vms_created_total", docChatEvents).with(typeAttr, "sandbox_vm_created"),
	counter("aperture_chat_sandbox_skill_sync_bytes_total", docChatBytes).with(typeAttr, "skill_sync"),
	counter("aperture_chat_sandbox_tool_result_sync_bytes_total", docChatBytes).with(typeAttr, "tool_result_sync"),
	counter("aperture_chat_tool_result_file_bytes_total", docChatBytes).with(typeAttr, "tool_result_file"),
	counter("aperture_chat_tool_result_file_expired_bytes_total", docChatBytes).with(typeAttr, "tool_result_file_expired"),
	counter("aperture_chat_web_tool_calls_total", docChatWebTools, keep{"tool", toolAttr}),
	gauge("aperture_chat_resumable_turns_enabled", docChatFlags).with(typeAttr, "resumable_turns"),
	gauge("aperture_chat_sandbox_kill_switch", docChatFlags).with(typeAttr, "sandbox_kill_switch"),
	gauge("aperture_chat_turn_recovery_pending", docRecoveryPending),
	gauge("aperture_chat_turn_recovery_oldest_checkpoint_age_seconds", docRecoveryAge),
	gauge("aperture_chat_turn_recovery_last_scan_timestamp_seconds", docRecoveryScan),
	gauge("aperture_chat_sandbox_running", docSandboxVMs).with(stateAttr, "running"),
	gauge("aperture_chat_sandbox_suspended", docSandboxVMs, sandboxProvider).with(stateAttr, "suspended"),
	counter("aperture_chat_sandbox_probes_total", docSandboxProbes, keep{"outcome", outcomeAttr}, sandboxProvider),

	gauge("aperture_connector_active_authorizations", docAuthorizations),
	gauge("aperture_file_store_bytes", docFileStore, keep{"store", componentAttr}, keep{"location", storageAttr}),
	counter("aperture_file_orphan_blobs_removed_total", docOrphanBlobs),
	gauge("aperture_announcement_users", docAnnouncement, keep{"announcement", annAttr}, keep{"surface", surfaceAttr}, keep{"state", stateAttr}),
	gauge("aperture_pricing_revision", docPriceRevision),
	gauge("aperture_pricing_published_timestamp_seconds", docPricePublished),
	gauge("aperture_pricing_shared_resolver_construction_seconds", docPriceBuild),
	gauge("aperture_pricing_unknown_model_info", docPriceUnknown, keep{"model", modelAttr}, keep{"cost_basis", costBasisAttr}, keep{"cost_basis_source", costSourceAttr}),
	gauge("aperture_instance_has_unknown_pricing", docPriceHasUnknown),
	gauge("aperture_grants_total", docGrants),
	gauge("aperture_model_discovery_cache_bytes", docDiscoveryCache),
}

var histograms = []mapping{
	{family: "aperture_llm_response_duration_seconds", metric: docResponseDuration, fixed: telemetry.Attrs{sourceAttr: "llm"}, labels: []keep{{"model", modelAttr}}},
	{family: "aperture_hook_response_duration_seconds", metric: docResponseDuration, fixed: telemetry.Attrs{sourceAttr: "hook"}},
	{family: "aperture_chat_turn_envelope_bytes", metric: docTurnEnvelope},
	{family: "aperture_chat_turn_gap_seconds", metric: docTurnGap},
	{family: "aperture_chat_turn_recovery_delay_seconds", metric: docRecoveryDelay},
	{family: "aperture_pricing_resolve_duration_seconds", metric: docPriceResolve, labels: []keep{{"cost_basis", costBasisAttr}}},
}

// httpFamily supplies request counts and duration sums by route. Its buckets
// are deliberately not forwarded.
const httpFamily = "aperture_http_request_duration_seconds"
