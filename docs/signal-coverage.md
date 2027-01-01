---
title: Signal Coverage
description: Which emitted metrics and log events are charted, alerted on, recorded, or used by dashboard variables
kind: reference
reader: user
---

# Signal coverage

This page maps each catalog metric and log event to the shipped dashboards and rules. The table
is generated from [signal_dispositions.json](https://github.com/rknightion/tailscale2otel/blob/main/internal/catalog/signal_dispositions.json).
CI compares that manifest with the code catalog, dashboard queries and alert/recording rules.

## Dispositions

| Disposition | Meaning |
|---|---|
| `visualized` | Queried by at least one dashboard panel. |
| `alertable` | Queried by an alert expression. |
| `recorded` | Consumed by a recording-rule expression. |
| `drives_a_variable` | Queried by a dashboard variable, such as a presence sentinel or filter. |

A signal can have several dispositions. They are derived from the artifacts, not assigned by
hand. A variable reference does not count as a panel: it may control visibility without displaying
the signal itself.

Every signal must reach a panel unless it belongs to an individually justified structural class
in `catalog.StructuralExemptions()`:

| Class | Reason |
|---|---|
| `histogram_base` | Panels query histogram buckets, sums or counts rather than the base name. |
| `templated_event` | The emitted name varies, such as `tailscale.webhook.<type>`; a literal selector cannot equal it. |
| `recorded_only` | A recording rule consumes the signal and a panel queries the output. |

The templated webhook event is therefore included in the operational total but not its literal-name
`visualized` count. Its `UNASSIGNED` row is a structural exception, not an instruction to assign a
manual disposition. Operational and exporter-health totals are reported separately.

Regenerate the page with `just gen coverage`. Changing a dashboard or rule may also require
reconciling the manifest; see the repository's
[generated-artifact instructions](https://github.com/rknightion/tailscale2otel/blob/main/reference/generated-artifacts.md).
Signal units and attributes are in the [metrics catalog](metrics.md).

<!-- BEGIN GENERATED: signal-coverage -->

## Summary

A signal can carry more than one disposition, so the columns do not sum to the total.

| surface | signals | visualized | alertable | recorded | drives a variable |
| --- | ---: | ---: | ---: | ---: | ---: |
| operational | 350 | 349 | 73 | 12 | 74 |
| self_obs | 110 | 110 | 44 | 10 | 13 |

## Operational signals

| signal | kind | queried as | disposition | note |
| --- | --- | --- | --- | --- |
| `tailscale.acl.policy_diff` | log_event | `event_name="tailscale.acl.policy_diff"` | visualized |  |
| `tailscale.acl.policy_snapshot` | log_event | `event_name="tailscale.acl.policy_snapshot"` | visualized |  |
| `tailscale.acl.risky_rule` | log_event | `event_name="tailscale.acl.risky_rule"` | visualized | #526 wave 2/3: panel scheduled on tailnet/Security & Audit > Risk & ACL. |
| `tailscale.acl.validation_issue` | log_event | `event_name="tailscale.acl.validation_issue"` | visualized |  |
| `tailscale.aperture.completed` | log_event | `event_name="tailscale.aperture.completed"` | visualized |  |
| `tailscale.aperture.no_cost_reported` | log_event | `event_name="tailscale.aperture.no_cost_reported"` | visualized |  |
| `tailscale.config.audit` | log_event | `event_name="tailscale.config.audit"` | visualized, alertable, drives_a_variable |  |
| `tailscale.device.attribute.expiring` | log_event | `event_name="tailscale.device.attribute.expiring"` | visualized | #526 wave 2/3: panel scheduled on tailnet/Security & Audit > Posture & Compliance. |
| `tailscale.device.change` | log_event | `event_name="tailscale.device.change"` | visualized |  |
| `tailscale.device.key_expiring` | log_event | `event_name="tailscale.device.key_expiring"` | visualized | #526 wave 2/3: panel scheduled on tailnet/Security & Audit > Identity & Keys. |
| `tailscale.device.posture` | log_event | `event_name="tailscale.device.posture"` | visualized, drives_a_variable |  |
| `tailscale.device.posture.failing_assertions` | log_event | `event_name="tailscale.device.posture.failing_assertions"` | visualized |  |
| `tailscale.device.tailnet_lock_error` | log_event | `event_name="tailscale.device.tailnet_lock_error"` | visualized |  |
| `tailscale.device_invite` | log_event | `event_name="tailscale.device_invite"` | visualized | #526 wave 2/3: panel scheduled on tailnet/Devices > Inventory & Hygiene. |
| `tailscale.dns.snapshot` | log_event | `event_name="tailscale.dns.snapshot"` | visualized |  |
| `tailscale.k8s.api_request` | log_event | `event_name="tailscale.k8s.api_request"` | visualized | The per-request record carrying the high-cardinality detail kept off the metrics (object name, query-free path, selectors, pod/container, and the raw exec command line under pii_filter.command_text). Read in Loki by event_name; this is the SIEM surface for the feed. |
| `tailscale.k8s.session` | log_event | `event_name="tailscale.k8s.session"` | visualized | Per-session record from the .cast header: namespace, pod, container, session type, command and the recorder that holds the recording. Read in Loki by event_name. |
| `tailscale.key.created` | log_event | `event_name="tailscale.key.created"` | visualized |  |
| `tailscale.key.expiring` | log_event | `event_name="tailscale.key.expiring"` | visualized, drives_a_variable |  |
| `tailscale.key.revoked` | log_event | `event_name="tailscale.key.revoked"` | visualized |  |
| `tailscale.key.scopes` | log_event | `event_name="tailscale.key.scopes"` | visualized |  |
| `tailscale.keys.assignments.changed` | log_event | `event_name="tailscale.keys.assignments.changed"` | visualized |  |
| `tailscale.logstream.error` | log_event | `event_name="tailscale.logstream.error"` | visualized |  |
| `tailscale.network.flow` | log_event | `event_name="tailscale.network.flow"` | visualized, drives_a_variable |  |
| `tailscale.oauth_app.info` | log_event | `event_name="tailscale.oauth_app.info"` | visualized |  |
| `tailscale.pam.session` | log_event | `event_name="tailscale.pam.session"` | visualized |  |
| `tailscale.pam.snapshot` | log_event | `event_name="tailscale.pam.snapshot"` | visualized |  |
| `tailscale.posture_integrations.snapshot` | log_event | `event_name="tailscale.posture_integrations.snapshot"` | visualized |  |
| `tailscale.service.renamed` | log_event | `event_name="tailscale.service.renamed"` | visualized, drives_a_variable |  |
| `tailscale.settings.snapshot` | log_event | `event_name="tailscale.settings.snapshot"` | visualized |  |
| `tailscale.user_invite.no_longer_open` | log_event | `event_name="tailscale.user_invite.no_longer_open"` | visualized |  |
| `tailscale.user_invite.observed` | log_event | `event_name="tailscale.user_invite.observed"` | visualized |  |
| `tailscale.webhook.<type>` | log_event | `event_name="tailscale.webhook.<type>"` | **UNASSIGNED** | The event name is templated per webhook category, so no literal selector can name it. The dashboard's log-event picker does reach it, with the glob tailscale.webhook.*, which a literal-name gate cannot see. |
| `tailscale.webhook_endpoints.event_mismatch` | log_event | `event_name="tailscale.webhook_endpoints.event_mismatch"` | visualized |  |
| `tailscale.webhooks.snapshot` | log_event | `event_name="tailscale.webhooks.snapshot"` | visualized |  |
| `tailscale.acl.autoapprovers` | metric | `tailscale_acl_autoapprovers_ratio` | visualized, alertable |  |
| `tailscale.acl.last_audit_change` | metric | `tailscale_acl_last_audit_change_seconds` | visualized |  |
| `tailscale.acl.last_changed` | metric | `tailscale_acl_last_changed_seconds` | visualized |  |
| `tailscale.acl.posture_gated_rules` | metric | `tailscale_acl_posture_gated_rules_ratio` | visualized |  |
| `tailscale.acl.rules` | metric | `tailscale_acl_rules_ratio` | visualized |  |
| `tailscale.acl.sharing` | metric | `tailscale_acl_sharing_ratio` | visualized, alertable |  |
| `tailscale.acl.size` | metric | `tailscale_acl_size_bytes` | visualized |  |
| `tailscale.acl.ssh_wildcard` | metric | `tailscale_acl_ssh_wildcard_ratio` | visualized |  |
| `tailscale.acl.unrestricted_rules` | metric | `tailscale_acl_unrestricted_rules_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.acl.validation.errors` | metric | `tailscale_acl_validation_errors_ratio` | visualized |  |
| `tailscale.acl.validation.ok` | metric | `tailscale_acl_validation_ok_ratio` | visualized |  |
| `tailscale.acl.validation.test_failures` | metric | `tailscale_acl_validation_test_failures_ratio` | visualized |  |
| `tailscale.acl.validation.warnings` | metric | `tailscale_acl_validation_warnings_ratio` | visualized |  |
| `tailscale.acl.wildcard_rules` | metric | `tailscale_acl_wildcard_rules_ratio` | visualized |  |
| `tailscale.aperture.duplicates` | metric | `tailscale_aperture_duplicates_total` | visualized |  |
| `tailscale.aperture.estimated_cost` | metric | `tailscale_aperture_estimated_cost_total` | visualized |  |
| `tailscale.aperture.gateway.announcement.users` | metric | `tailscale_aperture_gateway_announcement_users_ratio` | visualized |  |
| `tailscale.aperture.gateway.capture.size` | metric | `tailscale_aperture_gateway_capture_size_bytes` | visualized |  |
| `tailscale.aperture.gateway.captured_requests.lifetime` | metric | `tailscale_aperture_gateway_captured_requests_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.conversations.lifetime` | metric | `tailscale_aperture_gateway_chat_conversations_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.data.lifetime` | metric | `tailscale_aperture_gateway_chat_data_lifetime_bytes` | visualized |  |
| `tailscale.aperture.gateway.chat.events.lifetime` | metric | `tailscale_aperture_gateway_chat_events_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.flags` | metric | `tailscale_aperture_gateway_chat_flags_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.messages.lifetime` | metric | `tailscale_aperture_gateway_chat_messages_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.recovery.last_scan_timestamp` | metric | `tailscale_aperture_gateway_chat_recovery_last_scan_timestamp_seconds` | visualized |  |
| `tailscale.aperture.gateway.chat.recovery.oldest_checkpoint_age` | metric | `tailscale_aperture_gateway_chat_recovery_oldest_checkpoint_age_seconds` | visualized |  |
| `tailscale.aperture.gateway.chat.recovery.pending` | metric | `tailscale_aperture_gateway_chat_recovery_pending_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.turn.envelope.size` | metric | `tailscale_aperture_gateway_chat_turn_envelope_size_bytes` | visualized |  |
| `tailscale.aperture.gateway.chat.turn.gap` | metric | `tailscale_aperture_gateway_chat_turn_gap_seconds` | visualized |  |
| `tailscale.aperture.gateway.chat.turn.recovery_delay` | metric | `tailscale_aperture_gateway_chat_turn_recovery_delay_seconds` | visualized |  |
| `tailscale.aperture.gateway.chat.turns_active` | metric | `tailscale_aperture_gateway_chat_turns_active_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.users` | metric | `tailscale_aperture_gateway_chat_users_ratio` | visualized |  |
| `tailscale.aperture.gateway.chat.web_tool_calls.lifetime` | metric | `tailscale_aperture_gateway_chat_web_tool_calls_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.connector.authorizations` | metric | `tailscale_aperture_gateway_connector_authorizations_ratio` | visualized |  |
| `tailscale.aperture.gateway.duration.lifetime_count` | metric | `tailscale_aperture_gateway_duration_lifetime_count_ratio` | visualized |  |
| `tailscale.aperture.gateway.duration.lifetime_sum` | metric | `tailscale_aperture_gateway_duration_lifetime_sum_seconds` | visualized |  |
| `tailscale.aperture.gateway.failures.lifetime` | metric | `tailscale_aperture_gateway_failures_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.families` | metric | `tailscale_aperture_gateway_families_ratio` | visualized |  |
| `tailscale.aperture.gateway.file_store.orphan_blobs_removed.lifetime` | metric | `tailscale_aperture_gateway_file_store_orphan_blobs_removed_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.file_store.size` | metric | `tailscale_aperture_gateway_file_store_size_bytes` | visualized |  |
| `tailscale.aperture.gateway.generation_tokens.lifetime` | metric | `tailscale_aperture_gateway_generation_tokens_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.grants` | metric | `tailscale_aperture_gateway_grants_ratio` | visualized |  |
| `tailscale.aperture.gateway.header_rows_dropped.lifetime` | metric | `tailscale_aperture_gateway_header_rows_dropped_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.hook_calls.lifetime` | metric | `tailscale_aperture_gateway_hook_calls_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.http.duration.lifetime_sum` | metric | `tailscale_aperture_gateway_http_duration_lifetime_sum_seconds` | visualized |  |
| `tailscale.aperture.gateway.http.requests.lifetime` | metric | `tailscale_aperture_gateway_http_requests_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.inflight` | metric | `tailscale_aperture_gateway_inflight_ratio` | visualized |  |
| `tailscale.aperture.gateway.info` | metric | `tailscale_aperture_gateway_info_ratio` | visualized |  |
| `tailscale.aperture.gateway.model_discovery_cache.size` | metric | `tailscale_aperture_gateway_model_discovery_cache_size_bytes` | visualized |  |
| `tailscale.aperture.gateway.pricing.has_unknown` | metric | `tailscale_aperture_gateway_pricing_has_unknown_ratio` | visualized |  |
| `tailscale.aperture.gateway.pricing.published_timestamp` | metric | `tailscale_aperture_gateway_pricing_published_timestamp_seconds` | visualized |  |
| `tailscale.aperture.gateway.pricing.resolve.duration` | metric | `tailscale_aperture_gateway_pricing_resolve_duration_seconds` | visualized |  |
| `tailscale.aperture.gateway.pricing.resolver_construction` | metric | `tailscale_aperture_gateway_pricing_resolver_construction_seconds` | visualized |  |
| `tailscale.aperture.gateway.pricing.revision` | metric | `tailscale_aperture_gateway_pricing_revision_ratio` | visualized |  |
| `tailscale.aperture.gateway.pricing.unknown_model` | metric | `tailscale_aperture_gateway_pricing_unknown_model_ratio` | visualized |  |
| `tailscale.aperture.gateway.response.duration` | metric | `tailscale_aperture_gateway_response_duration_seconds` | visualized |  |
| `tailscale.aperture.gateway.responses.lifetime` | metric | `tailscale_aperture_gateway_responses_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.samples` | metric | `tailscale_aperture_gateway_samples_ratio` | visualized |  |
| `tailscale.aperture.gateway.sandbox.probes.lifetime` | metric | `tailscale_aperture_gateway_sandbox_probes_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.sandbox.vms` | metric | `tailscale_aperture_gateway_sandbox_vms_ratio` | visualized |  |
| `tailscale.aperture.gateway.start_time` | metric | `tailscale_aperture_gateway_start_time_seconds` | visualized |  |
| `tailscale.aperture.gateway.storage` | metric | `tailscale_aperture_gateway_storage_bytes` | visualized |  |
| `tailscale.aperture.gateway.tokens.lifetime` | metric | `tailscale_aperture_gateway_tokens_lifetime_ratio` | visualized |  |
| `tailscale.aperture.gateway.unknown_models` | metric | `tailscale_aperture_gateway_unknown_models_ratio` | visualized |  |
| `tailscale.aperture.gateway.users` | metric | `tailscale_aperture_gateway_users_ratio` | visualized |  |
| `tailscale.aperture.inflight` | metric | `tailscale_aperture_inflight` | visualized, drives_a_variable |  |
| `tailscale.aperture.last_received_timestamp` | metric | `tailscale_aperture_last_received_timestamp_seconds` | visualized |  |
| `tailscale.aperture.model.requests` | metric | `tailscale_aperture_model_requests_total` | visualized, drives_a_variable |  |
| `tailscale.aperture.no_cost_reported` | metric | `tailscale_aperture_no_cost_reported_total` | visualized |  |
| `tailscale.aperture.quota.buckets` | metric | `tailscale_aperture_quota_buckets_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.aperture.quota.capacity` | metric | `tailscale_aperture_quota_capacity` | visualized |  |
| `tailscale.aperture.quota.paused` | metric | `tailscale_aperture_quota_paused_ratio` | visualized |  |
| `tailscale.aperture.quota.remaining` | metric | `tailscale_aperture_quota_remaining` | visualized, drives_a_variable |  |
| `tailscale.aperture.rejected` | metric | `tailscale_aperture_rejected_total` | visualized, alertable, recorded |  |
| `tailscale.aperture.request.duration` | metric | `tailscale_aperture_request_duration_seconds` | visualized, alertable, drives_a_variable |  |
| `tailscale.aperture.requests` | metric | `tailscale_aperture_requests_total` | visualized, drives_a_variable |  |
| `tailscale.aperture.tokens` | metric | `tailscale_aperture_tokens_total` | visualized |  |
| `tailscale.app_connector.apps` | metric | `tailscale_app_connector_apps_ratio` | visualized |  |
| `tailscale.config.audit.changes` | metric | `tailscale_config_audit_changes_total` | visualized, alertable, drives_a_variable |  |
| `tailscale.config.audit.deferred.delay` | metric | `tailscale_config_audit_deferred_delay_seconds` | visualized |  |
| `tailscale.config.audit.events` | metric | `tailscale_config_audit_events_total` | visualized, drives_a_variable |  |
| `tailscale.config.audit.processing.delay` | metric | `tailscale_config_audit_processing_delay_seconds` | visualized |  |
| `tailscale.config.audit.schema_drift` | metric | `tailscale_config_audit_schema_drift_total` | visualized, alertable |  |
| `tailscale.contact.needs_verification` | metric | `tailscale_contact_needs_verification_ratio` | visualized, alertable |  |
| `tailscale.derp.region.devices` | metric | `tailscale_derp_region_devices_ratio` | visualized, drives_a_variable |  |
| `tailscale.derp.region.latency_min` | metric | `tailscale_derp_region_latency_min_seconds` | visualized, alertable |  |
| `tailscale.derp.region.preferred` | metric | `tailscale_derp_region_preferred_ratio` | visualized |  |
| `tailscale.device.attribute` | metric | `tailscale_device_attribute_ratio` | visualized, drives_a_variable |  |
| `tailscale.device.attribute.expiry` | metric | `tailscale_device_attribute_expiry_seconds` | visualized, alertable | #526 wave 2/3: panel scheduled on tailnet/Security & Audit > Posture & Compliance - ALERTABLE-ONLY today. |
| `tailscale.device.attribute.info` | metric | `tailscale_device_attribute_info_ratio` | visualized |  |
| `tailscale.device.attributes.dropped` | metric | `tailscale_device_attributes_dropped_ratio` | visualized |  |
| `tailscale.device.blocks_incoming_connections` | metric | `tailscale_device_blocks_incoming_connections_ratio` | visualized, drives_a_variable | One series per device: deliberately query-only, for ad-hoc drill-down onto a named host rather than a default panel that would carry the whole fleet. |
| `tailscale.device.connectivity.direct_capable` | metric | `tailscale_device_connectivity_direct_capable_ratio` | visualized | One series per device, describing that device's NAT/transport situation; deliberately query-only for drill-down onto a host that is stuck on DERP. |
| `tailscale.device.connectivity.endpoints` | metric | `tailscale_device_connectivity_endpoints_ratio` | visualized | One series per device, describing that device's NAT/transport situation; deliberately query-only for drill-down onto a host that is stuck on DERP. |
| `tailscale.device.connectivity.hard_nat` | metric | `tailscale_device_connectivity_hard_nat_ratio` | visualized, drives_a_variable |  |
| `tailscale.device.connectivity.ipv6` | metric | `tailscale_device_connectivity_ipv6_ratio` | visualized | One series per device, describing that device's NAT/transport situation; deliberately query-only for drill-down onto a host that is stuck on DERP. |
| `tailscale.device.connectivity.udp` | metric | `tailscale_device_connectivity_udp_ratio` | visualized | One series per device, describing that device's NAT/transport situation; deliberately query-only for drill-down onto a host that is stuck on DERP. |
| `tailscale.device.derp.latency` | metric | `tailscale_device_derp_latency_seconds` | visualized, drives_a_variable |  |
| `tailscale.device.distro` | metric | `tailscale_device_distro_ratio` | visualized | #526 wave 2/3: panel scheduled on tailnet/Devices > Inventory & Hygiene. |
| `tailscale.device.exit_node` | metric | `tailscale_device_exit_node_ratio` | visualized, drives_a_variable |  |
| `tailscale.device.key.expiry` | metric | `tailscale_device_key_expiry_seconds` | visualized, alertable, recorded |  |
| `tailscale.device.key_expiry_disabled` | metric | `tailscale_device_key_expiry_disabled_ratio` | visualized | One series per device: deliberately query-only, for ad-hoc drill-down onto a named host rather than a default panel that would carry the whole fleet. |
| `tailscale.device.last_seen` | metric | `tailscale_device_last_seen_seconds` | visualized |  |
| `tailscale.device.multiple_connections` | metric | `tailscale_device_multiple_connections_ratio` | visualized, alertable | One series per device: deliberately query-only, for ad-hoc drill-down onto a named host rather than a default panel that would carry the whole fleet. |
| `tailscale.device.online` | metric | `tailscale_device_online_ratio` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale.device.posture` | metric | `tailscale_device_posture_ratio` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale.device.posture.impacting` | metric | `tailscale_device_posture_impacting_ratio` | visualized |  |
| `tailscale.device.posture.passing` | metric | `tailscale_device_posture_passing_ratio` | visualized |  |
| `tailscale.device.posture_identity.disabled` | metric | `tailscale_device_posture_identity_disabled_ratio` | visualized | One series per device: deliberately query-only, for ad-hoc drill-down onto a named host rather than a default panel that would carry the whole fleet. |
| `tailscale.device.routes.advertised` | metric | `tailscale_device_routes_advertised` | visualized, drives_a_variable |  |
| `tailscale.device.routes.enabled` | metric | `tailscale_device_routes_enabled` | visualized |  |
| `tailscale.device.ssh_enabled` | metric | `tailscale_device_ssh_enabled_ratio` | visualized | One series per device: deliberately query-only, for ad-hoc drill-down onto a named host rather than a default panel that would carry the whole fleet. |
| `tailscale.device.update_available` | metric | `tailscale_device_update_available_ratio` | visualized, alertable |  |
| `tailscale.device.version_skew` | metric | `tailscale_device_version_skew_ratio` | visualized, alertable |  |
| `tailscale.device_invites.count` | metric | `tailscale_device_invites_count_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.device_invites.pending_age` | metric | `tailscale_device_invites_pending_age_seconds` | visualized |  |
| `tailscale.devices.age` | metric | `tailscale_devices_age_seconds` | visualized |  |
| `tailscale.devices.by_country` | metric | `tailscale_devices_by_country_ratio` | visualized | #526 wave 2/3: panel scheduled on tailnet/Devices > Inventory & Hygiene. |
| `tailscale.devices.by_distro` | metric | `tailscale_devices_by_distro_ratio` | visualized |  |
| `tailscale.devices.by_tag` | metric | `tailscale_devices_by_tag_ratio` | visualized |  |
| `tailscale.devices.by_version` | metric | `tailscale_devices_by_version_ratio` | visualized |  |
| `tailscale.devices.client_supports` | metric | `tailscale_devices_client_supports_ratio` | visualized |  |
| `tailscale.devices.count` | metric | `tailscale_devices_count_ratio` | visualized, alertable, recorded |  |
| `tailscale.devices.direct_capable` | metric | `tailscale_devices_direct_capable_ratio` | visualized |  |
| `tailscale.devices.ephemeral` | metric | `tailscale_devices_ephemeral_ratio` | visualized |  |
| `tailscale.devices.hard_nat` | metric | `tailscale_devices_hard_nat_ratio` | visualized, alertable, recorded |  |
| `tailscale.devices.key_expiry` | metric | `tailscale_devices_key_expiry_days` | visualized, drives_a_variable |  |
| `tailscale.devices.key_expiry_disabled` | metric | `tailscale_devices_key_expiry_disabled_ratio` | visualized, alertable |  |
| `tailscale.devices.outdated` | metric | `tailscale_devices_outdated_ratio` | visualized, alertable |  |
| `tailscale.devices.posture.failed` | metric | `tailscale_devices_posture_failed_ratio` | visualized, alertable |  |
| `tailscale.devices.posture.names_dropped` | metric | `tailscale_devices_posture_names_dropped_ratio` | visualized |  |
| `tailscale.devices.posture_compliance.failed` | metric | `tailscale_devices_posture_compliance_failed_ratio` | visualized |  |
| `tailscale.devices.public_address.changes` | metric | `tailscale_devices_public_address_changes_total` | visualized |  |
| `tailscale.devices.public_address.comparable` | metric | `tailscale_devices_public_address_comparable_ratio` | visualized, drives_a_variable |  |
| `tailscale.devices.ssh_enabled` | metric | `tailscale_devices_ssh_enabled_ratio` | visualized |  |
| `tailscale.devices.untagged` | metric | `tailscale_devices_untagged_ratio` | visualized |  |
| `tailscale.dns.magic_dns` | metric | `tailscale_dns_magic_dns_ratio` | visualized |  |
| `tailscale.dns.nameservers.count` | metric | `tailscale_dns_nameservers_count_ratio` | visualized |  |
| `tailscale.dns.override_local` | metric | `tailscale_dns_override_local_ratio` | visualized |  |
| `tailscale.dns.resolver` | metric | `tailscale_dns_resolver_ratio` | visualized |  |
| `tailscale.dns.resolvers.use_with_exit_node` | metric | `tailscale_dns_resolvers_use_with_exit_node_ratio` | visualized |  |
| `tailscale.dns.search_path` | metric | `tailscale_dns_search_path_ratio` | visualized |  |
| `tailscale.dns.search_paths.count` | metric | `tailscale_dns_search_paths_count_ratio` | visualized |  |
| `tailscale.dns.split_zones.count` | metric | `tailscale_dns_split_zones_count_ratio` | visualized |  |
| `tailscale.exit_node.io` | metric | `tailscale_exit_node_io_bytes_total` | visualized, drives_a_variable |  |
| `tailscale.exit_node.packets` | metric | `tailscale_exit_node_packets_total` | visualized |  |
| `tailscale.exit_nodes.count` | metric | `tailscale_exit_nodes_count_ratio` | visualized |  |
| `tailscale.feature.enabled` | metric | `tailscale_feature_enabled_ratio` | visualized, alertable |  |
| `tailscale.fleet.latest_version` | metric | `tailscale_fleet_latest_version_ratio` | visualized |  |
| `tailscale.geoip.database.build_time` | metric | `tailscale_geoip_database_build_time_seconds` | visualized, alertable | #526 wave 2/3: panel scheduled on tailnet/Policy & Config > Integrations - ALERTABLE-ONLY today. |
| `tailscale.geoip.downloads` | metric | `tailscale_geoip_downloads_total` | visualized | #526 wave 2/3: panel scheduled on tailnet/Policy & Config > Integrations. |
| `tailscale.geoip.lookups` | metric | `tailscale_geoip_lookups_total` | visualized | #526 wave 2/3: panel scheduled on tailnet/Policy & Config > Integrations. |
| `tailscale.geoip.reloads` | metric | `tailscale_geoip_reloads_total` | visualized | #526 wave 2/3: panel scheduled on tailnet/Policy & Config > Integrations. |
| `tailscale.k8s.api.exec_sessions` | metric | `tailscale_k8s_api_exec_sessions_total` | visualized, drives_a_variable | kubectl exec/attach/port-forward attempts, dimensioned by the bounded command_class. Queried ad hoc in Loki alongside tailscale.k8s.api_request until a dashboard exists. |
| `tailscale.k8s.api.mutations` | metric | `tailscale_k8s_api_mutations_total` | visualized, drives_a_variable | create/update/patch/delete attempts. Counts what was REQUESTED, not what succeeded, so it cannot back a change-success panel and no rule uses it. |
| `tailscale.k8s.api.rbac_probes` | metric | `tailscale_k8s_api_rbac_probes_total` | visualized, drives_a_variable | SelfSubjectRulesReview/SelfSubjectAccessReview volume, the signature of permission enumeration. Charted by resource and namespace. Deliberately not alerted: it is normal for UI clients such as Freelens, so the interesting pattern is a burst from an unexpected user agent, which needs a cluster-specific baseline. |
| `tailscale.k8s.api.requests` | metric | `tailscale_k8s_api_requests_total` | visualized, drives_a_variable | Baseline Kubernetes API request volume, broken down by verb, namespace, resource and user agent on the Kubernetes Audit tab. Counts ATTEMPTS: the source carries no response status, so this is request volume, never a success or failure rate. |
| `tailscale.k8s.api.sensitive_reads` | metric | `tailscale_k8s_api_sensitive_reads_total` | visualized, drives_a_variable | Reads of secrets, service accounts and RBAC objects, charted by resource, namespace and user agent. A strong alerting candidate, but deliberately NOT wired to a rule: a useful threshold depends on the cluster's own baseline, and an arbitrary one would page on normal operator traffic. |
| `tailscale.k8s.schema_drift` | metric | `tailscale_k8s_schema_drift_total` | visualized, alertable, drives_a_variable | Guards an explicitly BETA upstream schema with no version field. Charted as a rate plus a range stat whose thresholds treat any drift as red, since a healthy feed reports nothing at all. Watch it after upgrading the operator or the recorder. |
| `tailscale.k8s.session.started` | metric | `tailscale_k8s_session_started_total` | visualized, drives_a_variable | Terminal sessions derived from .cast headers. Fires once at session start; session completeness is not observable from the bucket, so there is no duration metric to visualize alongside it. |
| `tailscale.key.allowed_tags` | metric | `tailscale_key_allowed_tags_ratio` | visualized, drives_a_variable |  |
| `tailscale.key.expiry` | metric | `tailscale_key_expiry_seconds` | visualized, alertable, drives_a_variable |  |
| `tailscale.key.preauthorized` | metric | `tailscale_key_preauthorized_ratio` | visualized, drives_a_variable |  |
| `tailscale.key.scope_class` | metric | `tailscale_key_scope_class_ratio` | visualized, alertable, drives_a_variable | #526 wave 2/3: panel scheduled on tailnet/Security & Audit > Identity & Keys - ALERTABLE-ONLY today. |
| `tailscale.key.scopes` | metric | `tailscale_key_scopes_ratio` | visualized, drives_a_variable |  |
| `tailscale.key.tag_scope` | metric | `tailscale_key_tag_scope_ratio` | visualized, alertable, drives_a_variable | #526 wave 2/3: panel scheduled on tailnet/Security & Audit > Identity & Keys - ALERTABLE-ONLY today. |
| `tailscale.keys.age` | metric | `tailscale_keys_age_seconds` | visualized |  |
| `tailscale.keys.assignments.assigned` | metric | `tailscale_keys_assignments_assigned_ratio` | visualized |  |
| `tailscale.keys.assignments.reported` | metric | `tailscale_keys_assignments_reported_ratio` | visualized |  |
| `tailscale.keys.assignments.returned` | metric | `tailscale_keys_assignments_returned_ratio` | visualized |  |
| `tailscale.keys.by_owner` | metric | `tailscale_keys_by_owner_ratio` | visualized |  |
| `tailscale.keys.count` | metric | `tailscale_keys_count_ratio` | visualized |  |
| `tailscale.keys.federated.age` | metric | `tailscale_keys_federated_age_seconds` | visualized |  |
| `tailscale.keys.federated.by_class` | metric | `tailscale_keys_federated_by_class_ratio` | visualized |  |
| `tailscale.keys.federated.observed` | metric | `tailscale_keys_federated_observed_ratio` | visualized |  |
| `tailscale.logstream.bytes_sent` | metric | `tailscale_logstream_bytes_sent_total` | visualized |  |
| `tailscale.logstream.configured` | metric | `tailscale_logstream_configured_ratio` | visualized, drives_a_variable |  |
| `tailscale.logstream.destination.configured` | metric | `tailscale_logstream_destination_configured_ratio` | visualized |  |
| `tailscale.logstream.entries_sent` | metric | `tailscale_logstream_entries_sent_total` | visualized |  |
| `tailscale.logstream.error` | metric | `tailscale_logstream_error_ratio` | visualized |  |
| `tailscale.logstream.last_activity` | metric | `tailscale_logstream_last_activity_seconds` | visualized, alertable |  |
| `tailscale.logstream.max_body_requests` | metric | `tailscale_logstream_max_body_requests_total` | visualized, alertable |  |
| `tailscale.logstream.requests` | metric | `tailscale_logstream_requests_total` | visualized |  |
| `tailscale.logstream.requests_failed` | metric | `tailscale_logstream_requests_failed_total` | visualized, alertable |  |
| `tailscale.logstream.spoofed_entries` | metric | `tailscale_logstream_spoofed_entries_total` | visualized, alertable |  |
| `tailscale.network.data_quality` | metric | `tailscale_network_data_quality_total` | visualized |  |
| `tailscale.network.dedup.conflicts` | metric | `tailscale_network_dedup_conflicts_total` | visualized |  |
| `tailscale.network.field.observations` | metric | `tailscale_network_field_observations_total` | visualized |  |
| `tailscale.network.flow.logs_dropped` | metric | `tailscale_network_flow_logs_dropped_total` | visualized, alertable |  |
| `tailscale.network.flows` | metric | `tailscale_network_flows_total` | visualized, alertable, drives_a_variable |  |
| `tailscale.network.io` | metric | `tailscale_network_io_bytes_total` | visualized, recorded, drives_a_variable |  |
| `tailscale.network.io.rollup` | metric | `tailscale_network_io_rollup_bytes_total` | visualized, recorded, drives_a_variable |  |
| `tailscale.network.packets` | metric | `tailscale_network_packets_total` | visualized |  |
| `tailscale.network.packets.rollup` | metric | `tailscale_network_packets_rollup_total` | visualized, alertable |  |
| `tailscale.network.reporter.observations` | metric | `tailscale_network_reporter_observations_total` | visualized, alertable |  |
| `tailscale.network.store.dropped` | metric | `tailscale_network_store_dropped_total` | visualized |  |
| `tailscale.network.unique.dst_peers` | metric | `tailscale_network_unique_dst_peers` | visualized, alertable, drives_a_variable |  |
| `tailscale.network.unique.dst_ports` | metric | `tailscale_network_unique_dst_ports` | visualized |  |
| `tailscale.node.derp.home_region` | metric | `tailscale_node_derp_home_region_ratio` | visualized, drives_a_variable |  |
| `tailscale.node.health_messages` | metric | `tailscale_node_health_messages_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.node.io` | metric | `tailscale_node_io_bytes_total` | visualized, drives_a_variable |  |
| `tailscale.node.packets` | metric | `tailscale_node_packets_total` | visualized, drives_a_variable | Packet counterpart of the visualized tailscale.node.io / tailscale.node.peer_relay.io byte counters; kept for ad-hoc PromQL rather than doubling every traffic panel. |
| `tailscale.node.packets.dropped` | metric | `tailscale_node_packets_dropped_total` | visualized, alertable, drives_a_variable |  |
| `tailscale.node.peer_relay.endpoints` | metric | `tailscale_node_peer_relay_endpoints_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.node.peer_relay.io` | metric | `tailscale_node_peer_relay_io_bytes_total` | visualized, drives_a_variable |  |
| `tailscale.node.peer_relay.packets` | metric | `tailscale_node_peer_relay_packets_total` | visualized, drives_a_variable | Packet counterpart of the visualized tailscale.node.io / tailscale.node.peer_relay.io byte counters; kept for ad-hoc PromQL rather than doubling every traffic panel. |
| `tailscale.node.service.io` | metric | `tailscale_node_service_io_bytes_total` | visualized, drives_a_variable |  |
| `tailscale.node.up` | metric | `tailscale_node_up_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.oauth_app.node_attributes` | metric | `tailscale_oauth_app_node_attributes_ratio` | visualized |  |
| `tailscale.oauth_app.redirect_uris` | metric | `tailscale_oauth_app_redirect_uris_ratio` | visualized |  |
| `tailscale.oauth_app.scope_class` | metric | `tailscale_oauth_app_scope_class_ratio` | visualized |  |
| `tailscale.oauth_app.scopes` | metric | `tailscale_oauth_app_scopes_ratio` | visualized |  |
| `tailscale.oauth_apps.age` | metric | `tailscale_oauth_apps_age_seconds` | visualized |  |
| `tailscale.oauth_apps.count` | metric | `tailscale_oauth_apps_count_ratio` | visualized |  |
| `tailscale.organization.tailnets.count` | metric | `tailscale_organization_tailnets_count_ratio` | visualized |  |
| `tailscale.pam.connector.connected` | metric | `tailscale_pam_connector_connected_ratio` | visualized |  |
| `tailscale.pam.connector.info` | metric | `tailscale_pam_connector_info_ratio` | visualized |  |
| `tailscale.pam.connector.last_seen_age` | metric | `tailscale_pam_connector_last_seen_age_seconds` | visualized |  |
| `tailscale.pam.connector.plugins` | metric | `tailscale_pam_connector_plugins_ratio` | visualized |  |
| `tailscale.pam.connector.sockets` | metric | `tailscale_pam_connector_sockets_ratio` | visualized |  |
| `tailscale.pam.connector.tokens` | metric | `tailscale_pam_connector_tokens_ratio` | visualized |  |
| `tailscale.pam.connectors` | metric | `tailscale_pam_connectors_ratio` | visualized, drives_a_variable |  |
| `tailscale.pam.identities` | metric | `tailscale_pam_identities_ratio` | visualized |  |
| `tailscale.pam.org.plan.info` | metric | `tailscale_pam_org_plan_info_ratio` | visualized |  |
| `tailscale.pam.org.setting.enabled` | metric | `tailscale_pam_org_setting_enabled_ratio` | visualized |  |
| `tailscale.pam.policies` | metric | `tailscale_pam_policies_ratio` | visualized |  |
| `tailscale.pam.policy.setting.enabled` | metric | `tailscale_pam_policy_setting_enabled_ratio` | visualized |  |
| `tailscale.pam.service.alive` | metric | `tailscale_pam_service_alive_ratio` | visualized |  |
| `tailscale.pam.service.setting.enabled` | metric | `tailscale_pam_service_setting_enabled_ratio` | visualized |  |
| `tailscale.pam.services` | metric | `tailscale_pam_services_ratio` | visualized |  |
| `tailscale.pam.session.duration` | metric | `tailscale_pam_session_duration_seconds` | visualized |  |
| `tailscale.pam.session.events` | metric | `tailscale_pam_session_events_total` | visualized |  |
| `tailscale.pam.sessions` | metric | `tailscale_pam_sessions_total` | visualized |  |
| `tailscale.pam.sessions.active` | metric | `tailscale_pam_sessions_active` | visualized |  |
| `tailscale.pam.sessions.killed` | metric | `tailscale_pam_sessions_killed_total` | visualized |  |
| `tailscale.pam.subscription.limit` | metric | `tailscale_pam_subscription_limit_ratio` | visualized |  |
| `tailscale.peer.last_protocol.count` | metric | `tailscale_peer_last_protocol_count_ratio` | visualized, drives_a_variable |  |
| `tailscale.posture_integration.error` | metric | `tailscale_posture_integration_error_ratio` | visualized, alertable | #526 wave 2/3: panel scheduled on tailnet/Policy & Config > Integrations - ALERTABLE-ONLY today. |
| `tailscale.posture_integration.last_sync` | metric | `tailscale_posture_integration_last_sync_seconds` | visualized, alertable |  |
| `tailscale.posture_integration.matched` | metric | `tailscale_posture_integration_matched_ratio` | visualized, alertable |  |
| `tailscale.posture_integration.possible_matched` | metric | `tailscale_posture_integration_possible_matched_ratio` | visualized, alertable |  |
| `tailscale.posture_integration.provider_hosts` | metric | `tailscale_posture_integration_provider_hosts_ratio` | visualized |  |
| `tailscale.posture_integrations.count` | metric | `tailscale_posture_integrations_count_ratio` | visualized, drives_a_variable |  |
| `tailscale.rdns.cache.capacity` | metric | `tailscale_rdns_cache_capacity_ratio` | visualized |  |
| `tailscale.rdns.cache.entries` | metric | `tailscale_rdns_cache_entries_ratio` | visualized, drives_a_variable |  |
| `tailscale.rdns.cache.evictions` | metric | `tailscale_rdns_cache_evictions_total` | visualized |  |
| `tailscale.rdns.cache.lookups` | metric | `tailscale_rdns_cache_lookups_total` | visualized |  |
| `tailscale.rdns.cache.overflows` | metric | `tailscale_rdns_cache_overflows_total` | visualized, alertable |  |
| `tailscale.rdns.queries` | metric | `tailscale_rdns_queries_total` | visualized |  |
| `tailscale.rdns.refreshes` | metric | `tailscale_rdns_refreshes_total` | visualized |  |
| `tailscale.service.eligible_hosts` | metric | `tailscale_service_eligible_hosts_ratio` | visualized, alertable |  |
| `tailscale.service.host.info` | metric | `tailscale_service_host_info_ratio` | visualized |  |
| `tailscale.service.host_count` | metric | `tailscale_service_host_count_ratio` | visualized |  |
| `tailscale.service.host_valid_until` | metric | `tailscale_service_host_valid_until_seconds` | visualized, alertable |  |
| `tailscale.service.hosts` | metric | `tailscale_service_hosts_ratio` | visualized |  |
| `tailscale.service.ports` | metric | `tailscale_service_ports` | visualized, drives_a_variable |  |
| `tailscale.services.by_tag` | metric | `tailscale_services_by_tag_ratio` | visualized |  |
| `tailscale.services.count` | metric | `tailscale_services_count_ratio` | visualized, drives_a_variable |  |
| `tailscale.setting.admin_console_session_timeout` | metric | `tailscale_setting_admin_console_session_timeout_seconds` | visualized, alertable |  |
| `tailscale.setting.devices_key_duration` | metric | `tailscale_setting_devices_key_duration_days` | visualized |  |
| `tailscale.setting.enabled` | metric | `tailscale_setting_enabled_ratio` | visualized, alertable |  |
| `tailscale.setting.route_selection` | metric | `tailscale_setting_route_selection_ratio` | visualized |  |
| `tailscale.setting.users_external_tailnets_role` | metric | `tailscale_setting_users_external_tailnets_role_ratio` | visualized |  |
| `tailscale.stream.decode_errors` | metric | `tailscale_stream_decode_errors_total` | visualized, drives_a_variable |  |
| `tailscale.stream.inflight` | metric | `tailscale_stream_inflight` | visualized |  |
| `tailscale.stream.records` | metric | `tailscale_stream_records_total` | visualized, drives_a_variable |  |
| `tailscale.stream.rejected` | metric | `tailscale_stream_rejected_total` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale.stream.request.duration` | metric | `tailscale_stream_request_duration_seconds` | visualized, alertable, drives_a_variable |  |
| `tailscale.stream.skipped` | metric | `tailscale_stream_skipped_total` | visualized, alertable |  |
| `tailscale.subnet_routes.advertised` | metric | `tailscale_subnet_routes_advertised` | visualized |  |
| `tailscale.subnet_routes.effective_routers` | metric | `tailscale_subnet_routes_effective_routers_ratio` | visualized, alertable |  |
| `tailscale.subnet_routes.enabled` | metric | `tailscale_subnet_routes_enabled` | visualized |  |
| `tailscale.subnet_routes.routers` | metric | `tailscale_subnet_routes_routers_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.subnet_routes.unapproved` | metric | `tailscale_subnet_routes_unapproved` | visualized, alertable |  |
| `tailscale.tailnet_lock.errors` | metric | `tailscale_tailnet_lock_errors_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale.user.connected` | metric | `tailscale_user_connected_ratio` | visualized, drives_a_variable |  |
| `tailscale.user.devices` | metric | `tailscale_user_devices_ratio` | visualized |  |
| `tailscale.user.last_seen` | metric | `tailscale_user_last_seen_seconds` | visualized |  |
| `tailscale.user_invites.count` | metric | `tailscale_user_invites_count_ratio` | visualized |  |
| `tailscale.user_invites.pending_age` | metric | `tailscale_user_invites_pending_age_seconds` | visualized, alertable |  |
| `tailscale.users.age` | metric | `tailscale_users_age_seconds` | visualized |  |
| `tailscale.users.count` | metric | `tailscale_users_count_ratio` | visualized |  |
| `tailscale.webhook.duplicates` | metric | `tailscale_webhook_duplicates_total` | visualized |  |
| `tailscale.webhook.events` | metric | `tailscale_webhook_events_total` | visualized, alertable, drives_a_variable |  |
| `tailscale.webhook.inflight` | metric | `tailscale_webhook_inflight` | visualized |  |
| `tailscale.webhook.rejected` | metric | `tailscale_webhook_rejected_total` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale.webhook.request.duration` | metric | `tailscale_webhook_request_duration_seconds` | visualized, alertable, drives_a_variable |  |
| `tailscale.webhook.schema_drift` | metric | `tailscale_webhook_schema_drift_total` | visualized, alertable |  |
| `tailscale.webhook_endpoint.age` | metric | `tailscale_webhook_endpoint_age_seconds` | visualized |  |
| `tailscale.webhook_endpoint.subscriptions` | metric | `tailscale_webhook_endpoint_subscriptions_ratio` | visualized |  |
| `tailscale.webhook_endpoints.count` | metric | `tailscale_webhook_endpoints_count_ratio` | visualized |  |
| `tailscale.webhook_endpoints.desired_unrecognized` | metric | `tailscale_webhook_endpoints_desired_unrecognized_ratio` | visualized, alertable |  |
| `tailscale.webhook_endpoints.event_desired_covered` | metric | `tailscale_webhook_endpoints_event_desired_covered_ratio` | visualized, alertable |  |
| `tailscale.webhook_endpoints.event_subscriptions` | metric | `tailscale_webhook_endpoints_event_subscriptions_ratio` | visualized, alertable |  |
| `tailscale2otel.nodemetrics.discovery.success` | metric | `tailscale2otel_nodemetrics_discovery_success_ratio` | visualized, alertable, drives_a_variable |  |
| `tailscale2otel.nodemetrics.discovery.targets` | metric | `tailscale2otel_nodemetrics_discovery_targets` | visualized, drives_a_variable |  |
| `tailscale2otel.nodemetrics.metric_names.dropped` | metric | `tailscale2otel_nodemetrics_metric_names_dropped_total` | visualized, alertable |  |
| `tailscale2otel.nodemetrics.scrape.failures` | metric | `tailscale2otel_nodemetrics_scrape_failures_total` | visualized, drives_a_variable |  |
| `tailscale2otel.objectstore.backlog` | metric | `tailscale2otel_objectstore_backlog_ratio` | visualized, alertable, recorded |  |
| `tailscale2otel.objectstore.bytes` | metric | `tailscale2otel_objectstore_bytes_total` | visualized |  |
| `tailscale2otel.objectstore.cursor.age` | metric | `tailscale2otel_objectstore_cursor_age_seconds` | visualized |  |
| `tailscale2otel.objectstore.decompressed.bytes` | metric | `tailscale2otel_objectstore_decompressed_bytes_total` | visualized |  |
| `tailscale2otel.objectstore.discovered.newest.age` | metric | `tailscale2otel_objectstore_discovered_newest_age_seconds` | visualized, alertable |  |
| `tailscale2otel.objectstore.expansion.limit_failures` | metric | `tailscale2otel_objectstore_expansion_limit_failures_total` | visualized |  |
| `tailscale2otel.objectstore.gap.healthy` | metric | `tailscale2otel_objectstore_gap_healthy_ratio` | visualized |  |
| `tailscale2otel.objectstore.gap.oldest.age` | metric | `tailscale2otel_objectstore_gap_oldest_age_seconds` | visualized, alertable |  |
| `tailscale2otel.objectstore.gaps` | metric | `tailscale2otel_objectstore_gaps_ratio` | visualized |  |
| `tailscale2otel.objectstore.objects` | metric | `tailscale2otel_objectstore_objects_total` | visualized |  |
| `tailscale2otel.objectstore.pending.oldest.age` | metric | `tailscale2otel_objectstore_pending_oldest_age_seconds` | visualized |  |
| `tailscale2otel.objectstore.records` | metric | `tailscale2otel_objectstore_records_total` | visualized |  |
| `tailscale2otel.objectstore.request.duration` | metric | `tailscale2otel_objectstore_request_duration_seconds` | visualized |  |
| `tailscale2otel.objectstore.requests` | metric | `tailscale2otel_objectstore_requests_total` | visualized |  |
| `tailscale2otel.objectstore.retries` | metric | `tailscale2otel_objectstore_retries_total` | visualized |  |
| `tailscale2otel.objectstore.scan.truncated` | metric | `tailscale2otel_objectstore_scan_truncated_ratio` | visualized |  |
| `tailscale2otel.objectstore.skipped` | metric | `tailscale2otel_objectstore_skipped_total` | visualized, alertable, recorded |  |

## Self-observability signals

| signal | kind | queried as | disposition | note |
| --- | --- | --- | --- | --- |
| `tailscale2otel.config.advisory` | log_event | `event_name="tailscale2otel.config.advisory"` | visualized |  |
| `tailscale2otel.derp.inventory.change` | log_event | `event_name="tailscale2otel.derp.inventory.change"` | visualized |  |
| `io.m7kni.exporter.collector.duration` | metric | `io_m7kni_exporter_collector_duration_seconds` | visualized, alertable | Distribution of collector scrape durations, recorded with the scrape span so an exemplar links a bucket back to the trace. Now visualized: #369's follow-up replaced the flagship dashboard's last-value scrape-duration panel with p50/p95/p99 over this histogram, which is what the issue's acceptance asked for. The pre-existing scrape.duration gauge is retained alongside it. |
| `io.m7kni.exporter.collector.errors` | metric | `io_m7kni_exporter_collector_errors_total` | visualized, drives_a_variable |  |
| `io.m7kni.exporter.collector.last_success.timestamp` | metric | `io_m7kni_exporter_collector_last_success_timestamp_seconds` | visualized, alertable, recorded |  |
| `process.cpu.time` | metric | `process_cpu_time_seconds_total` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (Go runtime). |
| `process.uptime` | metric | `process_uptime_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (Go runtime). |
| `tailscale2otel.admin.auth.rejected` | metric | `tailscale2otel_admin_auth_rejected_total` | visualized, alertable, drives_a_variable |  |
| `tailscale2otel.annotation.degraded` | metric | `tailscale2otel_annotation_degraded_ratio` | visualized | #526 wave 2/3: panel scheduled on health/Delivery (annotations). |
| `tailscale2otel.annotation.dropped` | metric | `tailscale2otel_annotation_dropped_total` | visualized | #526 wave 2/3: panel scheduled on health/Delivery (annotations). |
| `tailscale2otel.annotation.published` | metric | `tailscale2otel_annotation_published_total` | visualized | #526 wave 2/3: panel scheduled on health/Delivery (annotations). |
| `tailscale2otel.api.availability` | metric | `tailscale2otel_api_availability_ratio` | visualized, alertable |  |
| `tailscale2otel.api.duration` | metric | `tailscale2otel_api_duration_seconds` | visualized, drives_a_variable |  |
| `tailscale2otel.api.last_probe` | metric | `tailscale2otel_api_last_probe_seconds` | visualized |  |
| `tailscale2otel.api.rate_limit.utilization` | metric | `tailscale2otel_api_rate_limit_utilization_ratio` | visualized |  |
| `tailscale2otel.api.rate_limit.wait` | metric | `tailscale2otel_api_rate_limit_wait_seconds` | visualized, alertable |  |
| `tailscale2otel.api.requests` | metric | `tailscale2otel_api_requests_total` | visualized, alertable, recorded |  |
| `tailscale2otel.api.retries` | metric | `tailscale2otel_api_retries_total` | visualized, alertable, drives_a_variable |  |
| `tailscale2otel.build_info` | metric | `tailscale2otel_build_info_ratio` | visualized |  |
| `tailscale2otel.capability.scope_satisfied` | metric | `tailscale2otel_capability_scope_satisfied_ratio` | visualized |  |
| `tailscale2otel.capability.status` | metric | `tailscale2otel_capability_status_ratio` | visualized |  |
| `tailscale2otel.checkpoint.disk.size` | metric | `tailscale2otel_checkpoint_disk_size_bytes` | visualized |  |
| `tailscale2otel.checkpoint.persist.age` | metric | `tailscale2otel_checkpoint_persist_age_seconds` | visualized, alertable |  |
| `tailscale2otel.checkpoint.persist.errors` | metric | `tailscale2otel_checkpoint_persist_errors_total` | visualized, alertable, drives_a_variable |  |
| `tailscale2otel.component.errors` | metric | `tailscale2otel_component_errors_total` | visualized, alertable, drives_a_variable |  |
| `tailscale2otel.config.valid` | metric | `tailscale2otel_config_valid_ratio` | visualized, alertable |  |
| `tailscale2otel.config.warnings` | metric | `tailscale2otel_config_warnings_ratio` | visualized, alertable |  |
| `tailscale2otel.coordination.handovers` | metric | `tailscale2otel_coordination_handovers_total` | visualized, alertable |  |
| `tailscale2otel.coordination.leader` | metric | `tailscale2otel_coordination_leader_ratio` | visualized, alertable |  |
| `tailscale2otel.dedup.evictions` | metric | `tailscale2otel_dedup_evictions_total` | visualized, alertable |  |
| `tailscale2otel.dedup.hits` | metric | `tailscale2otel_dedup_hits_total` | visualized |  |
| `tailscale2otel.dedup.overlap_horizon` | metric | `tailscale2otel_dedup_overlap_horizon_seconds` | visualized, alertable |  |
| `tailscale2otel.dedup.size` | metric | `tailscale2otel_dedup_size_ratio` | visualized |  |
| `tailscale2otel.dedup.youngest_eviction_age` | metric | `tailscale2otel_dedup_youngest_eviction_age_seconds` | visualized, alertable |  |
| `tailscale2otel.derp.inventory.last_success_timestamp` | metric | `tailscale2otel_derp_inventory_last_success_timestamp_seconds` | visualized |  |
| `tailscale2otel.derp.inventory.refresh_success` | metric | `tailscale2otel_derp_inventory_refresh_success_ratio` | visualized |  |
| `tailscale2otel.enrich.cache_age` | metric | `tailscale2otel_enrich_cache_age_seconds` | visualized, alertable |  |
| `tailscale2otel.enrich.cache_size` | metric | `tailscale2otel_enrich_cache_size_ratio` | visualized |  |
| `tailscale2otel.export.datapoints` | metric | `tailscale2otel_export_datapoints_total` | visualized, alertable |  |
| `tailscale2otel.export.diagnostics.suppressed` | metric | `tailscale2otel_export_diagnostics_suppressed_total` | visualized | #526 wave 2/3: panel scheduled on health/Delivery (OTLP export). |
| `tailscale2otel.export.duration` | metric | `tailscale2otel_export_duration_seconds` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale2otel.export.failures` | metric | `tailscale2otel_export_failures_total` | visualized, alertable, drives_a_variable |  |
| `tailscale2otel.export.log_records` | metric | `tailscale2otel_export_log_records_total` | visualized |  |
| `tailscale2otel.export.spans` | metric | `tailscale2otel_export_spans_total` | visualized | #526 wave 2/3: panel scheduled on health/Delivery (OTLP export). |
| `tailscale2otel.flow_store.journal.size` | metric | `tailscale2otel_flow_store_journal_size_bytes` | visualized |  |
| `tailscale2otel.flow_store.last_checkpoint_timestamp` | metric | `tailscale2otel_flow_store_last_checkpoint_timestamp_seconds` | visualized, alertable |  |
| `tailscale2otel.ingest.capture.delay` | metric | `tailscale2otel_ingest_capture_delay_seconds` | visualized |  |
| `tailscale2otel.ingest.event.age` | metric | `tailscale2otel_ingest_event_age_seconds` | visualized |  |
| `tailscale2otel.ingest.last_event_timestamp` | metric | `tailscale2otel_ingest_last_event_timestamp_seconds` | visualized, alertable, recorded |  |
| `tailscale2otel.ingest.records` | metric | `tailscale2otel_ingest_records_total` | visualized, recorded, drives_a_variable |  |
| `tailscale2otel.ingest.size` | metric | `tailscale2otel_ingest_size_bytes_total` | visualized |  |
| `tailscale2otel.ingest.timestamp_skew` | metric | `tailscale2otel_ingest_timestamp_skew_total` | visualized |  |
| `tailscale2otel.ingress_wal.completion.markers` | metric | `tailscale2otel_ingress_wal_completion_markers_ratio` | visualized |  |
| `tailscale2otel.ingress_wal.expired.entries` | metric | `tailscale2otel_ingress_wal_expired_entries_total` | visualized, alertable |  |
| `tailscale2otel.ingress_wal.orphan.size` | metric | `tailscale2otel_ingress_wal_orphan_size_bytes` | visualized |  |
| `tailscale2otel.ingress_wal.orphan.stages` | metric | `tailscale2otel_ingress_wal_orphan_stages_ratio` | visualized |  |
| `tailscale2otel.ingress_wal.pending.entries` | metric | `tailscale2otel_ingress_wal_pending_entries_ratio` | visualized |  |
| `tailscale2otel.ingress_wal.pending.entries.fill` | metric | `tailscale2otel_ingress_wal_pending_entries_fill_ratio` | visualized, alertable |  |
| `tailscale2otel.ingress_wal.pending.size` | metric | `tailscale2otel_ingress_wal_pending_size_bytes` | visualized |  |
| `tailscale2otel.ingress_wal.pending.size.fill` | metric | `tailscale2otel_ingress_wal_pending_size_fill_ratio` | visualized, alertable |  |
| `tailscale2otel.ingress_wal.permanent.drops` | metric | `tailscale2otel_ingress_wal_permanent_drops_total` | visualized, alertable |  |
| `tailscale2otel.log.catchup.skipped` | metric | `tailscale2otel_log_catchup_skipped_seconds_total` | visualized |  |
| `tailscale2otel.log.record.truncated` | metric | `tailscale2otel_log_record_truncated_total` | visualized | #526 wave 2/3: panel scheduled on health/Ingestion (log truncation). |
| `tailscale2otel.log.truncated.bytes` | metric | `tailscale2otel_log_truncated_bytes_total` | visualized | #526 wave 2/3: panel scheduled on health/Ingestion (log truncation). |
| `tailscale2otel.metrics.auth.rejected` | metric | `tailscale2otel_metrics_auth_rejected_total` | visualized | #526 wave 2/3: panel scheduled on health/Collection (metrics endpoint). |
| `tailscale2otel.metrics.scrape.duration` | metric | `tailscale2otel_metrics_scrape_duration_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Collection (metrics endpoint). |
| `tailscale2otel.metrics.scrape.gather_errors` | metric | `tailscale2otel_metrics_scrape_gather_errors_total` | visualized, alertable | #526 wave 2/3: panel scheduled on health/Collection (metrics endpoint). |
| `tailscale2otel.metrics.scrape.in_flight` | metric | `tailscale2otel_metrics_scrape_in_flight` | visualized | #526 wave 2/3: panel scheduled on health/Collection (metrics endpoint). |
| `tailscale2otel.metrics.scrape.requests` | metric | `tailscale2otel_metrics_scrape_requests_total` | visualized | #526 wave 2/3: panel scheduled on health/Collection (metrics endpoint). |
| `tailscale2otel.pii_filter.category` | metric | `tailscale2otel_pii_filter_category_ratio` | visualized, drives_a_variable |  |
| `tailscale2otel.processor.dropped` | metric | `tailscale2otel_processor_dropped_total` | visualized, alertable | #526 wave 2/3: panel scheduled on health/Ingestion (processor queue). |
| `tailscale2otel.processor.queue.capacity` | metric | `tailscale2otel_processor_queue_capacity_ratio` | visualized | #526 wave 2/3: panel scheduled on health/Ingestion (processor queue). |
| `tailscale2otel.processor.queue.size` | metric | `tailscale2otel_processor_queue_size_ratio` | visualized | #526 wave 2/3: panel scheduled on health/Ingestion (processor queue). |
| `tailscale2otel.profiling.upload.attempts` | metric | `tailscale2otel_profiling_upload_attempts_total` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (profiling upload). |
| `tailscale2otel.profiling.upload.consecutive_failures` | metric | `tailscale2otel_profiling_upload_consecutive_failures_ratio` | visualized, alertable | #526 wave 2/3: panel scheduled on health/Runtime (profiling upload). |
| `tailscale2otel.profiling.upload.duration` | metric | `tailscale2otel_profiling_upload_duration_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (profiling upload). |
| `tailscale2otel.profiling.upload.failures` | metric | `tailscale2otel_profiling_upload_failures_total` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (profiling upload). |
| `tailscale2otel.profiling.upload.last_success` | metric | `tailscale2otel_profiling_upload_last_success_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (profiling upload). |
| `tailscale2otel.runtime.gc.count` | metric | `tailscale2otel_runtime_gc_count_total` | visualized |  |
| `tailscale2otel.runtime.gc.cpu_fraction` | metric | `tailscale2otel_runtime_gc_cpu_fraction_ratio` | visualized, alertable |  |
| `tailscale2otel.runtime.gc.next_target` | metric | `tailscale2otel_runtime_gc_next_target_bytes` | visualized |  |
| `tailscale2otel.runtime.gc.pause_time` | metric | `tailscale2otel_runtime_gc_pause_time_seconds_total` | visualized |  |
| `tailscale2otel.runtime.gomaxprocs` | metric | `tailscale2otel_runtime_gomaxprocs_ratio` | visualized |  |
| `tailscale2otel.runtime.goroutines` | metric | `tailscale2otel_runtime_goroutines_ratio` | visualized |  |
| `tailscale2otel.runtime.memory.alloc` | metric | `tailscale2otel_runtime_memory_alloc_bytes_total` | visualized |  |
| `tailscale2otel.runtime.memory.heap_alloc` | metric | `tailscale2otel_runtime_memory_heap_alloc_bytes` | visualized, alertable |  |
| `tailscale2otel.runtime.memory.heap_inuse` | metric | `tailscale2otel_runtime_memory_heap_inuse_bytes` | visualized |  |
| `tailscale2otel.runtime.memory.heap_objects` | metric | `tailscale2otel_runtime_memory_heap_objects_ratio` | visualized |  |
| `tailscale2otel.runtime.memory.heap_sys` | metric | `tailscale2otel_runtime_memory_heap_sys_bytes` | visualized |  |
| `tailscale2otel.runtime.memory.limit` | metric | `tailscale2otel_runtime_memory_limit_bytes` | visualized, alertable |  |
| `tailscale2otel.runtime.memory.stack_inuse` | metric | `tailscale2otel_runtime_memory_stack_inuse_bytes` | visualized |  |
| `tailscale2otel.runtime.memory.sys` | metric | `tailscale2otel_runtime_memory_sys_bytes` | visualized |  |
| `tailscale2otel.scrape.budget` | metric | `tailscale2otel_scrape_budget_ratio` | visualized, alertable |  |
| `tailscale2otel.scrape.duration` | metric | `tailscale2otel_scrape_duration_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Collection (scrape/poll). |
| `tailscale2otel.scrape.last_timestamp` | metric | `tailscale2otel_scrape_last_timestamp_seconds` | visualized, alertable |  |
| `tailscale2otel.scrape.staleness` | metric | `tailscale2otel_scrape_staleness_seconds` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale2otel.scrape.success` | metric | `tailscale2otel_scrape_success_ratio` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale2otel.series.active` | metric | `tailscale2otel_series_active` | visualized, alertable, recorded, drives_a_variable |  |
| `tailscale2otel.series.by_group` | metric | `tailscale2otel_series_by_group` | visualized, recorded |  |
| `tailscale2otel.series.limit` | metric | `tailscale2otel_series_limit` | visualized, alertable |  |
| `tailscale2otel.series.overflowing` | metric | `tailscale2otel_series_overflowing_ratio` | visualized |  |
| `tailscale2otel.subrequest.attempts` | metric | `tailscale2otel_subrequest_attempts_total` | visualized |  |
| `tailscale2otel.subrequest.coverage` | metric | `tailscale2otel_subrequest_coverage_ratio` | visualized, alertable |  |
| `tailscale2otel.subrequest.failures` | metric | `tailscale2otel_subrequest_failures_total` | visualized |  |
| `tailscale2otel.tls.cert.not_after` | metric | `tailscale2otel_tls_cert_not_after_seconds` | visualized, alertable | #526 wave 2/3: panel scheduled on health/Runtime (TLS cert reload) - ALERTABLE-ONLY today. |
| `tailscale2otel.tls.cert.not_before` | metric | `tailscale2otel_tls_cert_not_before_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (TLS cert reload). |
| `tailscale2otel.tls.cert.reload.failures` | metric | `tailscale2otel_tls_cert_reload_failures_total` | visualized, alertable | #526 wave 2/3: panel scheduled on health/Runtime (TLS cert reload) - ALERTABLE-ONLY today. |
| `tailscale2otel.tls.cert.reload.last_success` | metric | `tailscale2otel_tls_cert_reload_last_success_seconds` | visualized | #526 wave 2/3: panel scheduled on health/Runtime (TLS cert reload). |
| `tailscale2otel.up` | metric | `tailscale2otel_up_ratio` | visualized, alertable, recorded |  |
| `tailscale2otel.update_available` | metric | `tailscale2otel_update_available_ratio` | visualized, alertable |  |

<!-- END GENERATED -->
