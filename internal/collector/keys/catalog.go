package keys

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
)

// Catalog declarations are the SINGLE SOURCE OF TRUTH for this package's metric
// and log-event documentation: name, unit, instrument, description, and
// attribute keys. The emit sites (keys.go) reference these descriptors so a
// description/unit cannot drift from what is documented; the doc generator
// (tools/metricscatalog, via internal/catalog) renders them into
// docs/metrics.md, and catalog_test.go asserts what the collector emits matches
// these declarations. The key.expiring log is emitted only when a key expires
// within the configured expiry_warn window; gating is documented in prose.
const groupKeys = "Keys"

const attrChangedKeys = "tailscale.keys.assignments.changed_count"

var (
	docAssignmentsChanged = metricdoc.LogEvent{
		Name:        "tailscale.keys.assignments.changed",
		Severity:    "INFO",
		Group:       groupKeys,
		Description: "Count of auth keys with changed registration posture assignments across successive successful observations with known maps.",
		Attributes:  []string{attrChangedKeys},
	}
	docAssigned = metricdoc.Metric{
		Name:        "tailscale.keys.assignments.assigned",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Group:       groupKeys,
		Description: "Returned auth keys with a non-empty registration posture map.",
	}
	docReported = metricdoc.Metric{
		Name:        "tailscale.keys.assignments.reported",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Group:       groupKeys,
		Description: "Returned auth keys with a reported registration posture map, including empty maps.",
	}
	docReturned = metricdoc.Metric{
		Name:        "tailscale.keys.assignments.returned",
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Group:       groupKeys,
		Description: "Returned Tailscale keys with explicit auth type.",
	}
	docKeyExpiry = metricdoc.Metric{
		Name:        MetricKeyExpiry,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Gauge,
		Description: "Unix timestamp a Tailscale key expires; one series per key.",
		Attributes:  []string{attrID, attrType, attrAuthKind, attrDescription, attrOwner, attrTags},
		Group:       groupKeys,
		TimeSource:  metricdoc.TimestampSource,
	}
	docKeysCount = metricdoc.Metric{
		Name:        MetricKeysCount,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Key count (a **count**), bucketed by type/auth_kind/revoked/invalid.",
		Attributes:  []string{attrType, attrAuthKind, attrRevoked, attrInvalid},
		Group:       groupKeys,
	}

	docKeyExpiring = metricdoc.LogEvent{
		Name:        EventExpiring,
		Severity:    "WARN",
		Description: "Emitted when a key expires within the configured `expiry_warn` window. Carries `tailscale.key.expires_in_seconds` (seconds *until* expiry, a remaining duration — not an absolute timestamp).",
		Attributes:  []string{attrID, attrType, attrAuthKind, attrDescription, attrExpiresIn, attrLifecycleTransition, attrOwner, attrTags},
		Group:       groupKeys,
	}
	docKeyCreated = metricdoc.LogEvent{
		Name:        EventKeyCreated,
		Severity:    "INFO",
		Description: "Emitted once for each key with a non-zero source `created` timestamp. The log timestamp is the source creation time and the observed timestamp is when the successful inventory snapshot was collected. The newest announced creation time is kept in the semantic evidence store, so a restart does not re-announce keys; a creation more than six days old when first seen is recorded as baseline without a record, because log backends reject records that old.",
		Attributes:  []string{attrID, attrType, attrAuthKind, attrDescription, attrLifecycleTransition, attrOwner, attrTags},
		Group:       groupKeys,
	}
	docKeyRevoked = metricdoc.LogEvent{
		Name:        EventKeyRevoked,
		Severity:    "INFO",
		Description: "Emitted once when a key has a non-zero source `revoked` timestamp. The log timestamp is the source revocation time and the observed timestamp is when the successful inventory snapshot was collected; key disappearance or invalid state is not treated as revocation. Like `tailscale.key.created`, the newest announced revocation time survives restarts in the semantic evidence store, and a revocation more than six days old when first seen is recorded as baseline without a record.",
		Attributes:  []string{attrID, attrType, attrAuthKind, attrDescription, attrLifecycleTransition, attrOwner, attrTags},
		Group:       groupKeys,
	}

	docKeyScopes = metricdoc.Metric{
		Name:        MetricKeyScopes,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Number of OAuth scopes granted to a credential (scope-sprawl signal); one series per OAuth-client/API credential. Gated by `cardinality.per_entity.key`.",
		Attributes:  []string{attrID, attrType, attrDescription, attrOwner},
		Group:       groupKeys,
	}

	docKeyPreauthorized = metricdoc.Metric{
		Name:        MetricKeyPreauthorized,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Whether an auth key is preauthorized (1) or not (0); one series per auth key. Gated by `cardinality.per_entity.key`.",
		Attributes:  []string{attrID, attrType, attrDescription, attrOwner, attrTags},
		Group:       groupKeys,
	}

	docKeyScopesLog = metricdoc.LogEvent{
		Name:        MetricKeyScopes,
		Severity:    "INFO",
		Description: "Emitted for each OAuth-client/API credential that carries scopes on first sight, on change and daily (scope-sprawl audit log). `tailscale.key.scope_values` is a comma-separated list of the granted capability strings. Gated by `cardinality.per_entity.key`.",
		Attributes:  []string{attrID, attrScopeValues, attrDescription},
		Group:       groupKeys,
	}

	docKeysByOwner = metricdoc.Metric{
		Name:        MetricKeysByOwner,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Key count (a **count**) bucketed by owning user and type — the \"who holds the keys\" breakdown. Emitted only for keys with a non-empty owner (userId); stays available when `cardinality.per_entity.key` is off.",
		Attributes:  []string{attrOwner, attrType},
		Group:       groupKeys,
	}

	docKeyScopeClass = metricdoc.Metric{
		Name:       MetricKeyScopeClass,
		Unit:       semconv.UnitDimensionless,
		Instrument: metricdoc.Gauge,
		Description: "Credential privilege class (info gauge, value 1 for the current class / 0 for the rest), replacing a raw scope count as the blast-radius signal (#415): `none`|`read`|`all_read`|`write`|`all`, ranked by `internal/tsscope`. " +
			"A single `all` scope (unrestricted read+write, including future APIs) now reads as `all`, distinct from many narrow `*:read` scopes (`read`) or `all:read` (`all_read`, read-only tailnet-wide). " +
			"Zero-seeded across every class for each scoped credential. Emitted for the same population as `tailscale.key.scopes` (credentials that carry scopes). Gated by `cardinality.per_entity.key`.",
		Attributes: []string{attrID, attrType, attrDescription, attrOwner, attrScopeClass},
		Group:      groupKeys,
	}

	docKeyTagScope = metricdoc.Metric{
		Name:       MetricKeyTagScope,
		Unit:       semconv.UnitDimensionless,
		Instrument: metricdoc.Gauge,
		Description: "Top-level trust-credential tag-authority class (info gauge, value 1 for the current class / 0 for the rest, #416): `none` (no tag restriction — the credential may create devices with ANY tag, the broadest authority) or `restricted` (one or more allowed tags constrain it). " +
			"This is the credential's OWN tag restriction (wire: top-level `tags`), NOT the tags it auto-applies to devices it creates (see `tailscale.key.tags`, from `capabilities.devices.create.tags`) — the two are unrelated fields. " +
			"Only OAuth clients carry this restriction. Zero-seeded across both classes. Gated by `cardinality.per_entity.key`.",
		Attributes: []string{attrID, attrType, attrDescription, attrOwner, attrTagScope},
		Group:      groupKeys,
	}

	docKeyAllowedTags = metricdoc.Metric{
		Name:       MetricKeyAllowedTags,
		Unit:       semconv.UnitDimensionless,
		Instrument: metricdoc.Gauge,
		Description: "Number of tags an OAuth client's trust credential is restricted to (a **count**; 0 means unrestricted — see `tailscale.key.tag_scope`, #416). " +
			"Always emitted for OAuth clients (never omitted at 0, unlike most optional-array counts elsewhere: 0 is the security-relevant case here). Gated by `cardinality.per_entity.key`.",
		Attributes: []string{attrID, attrType, attrDescription, attrOwner},
		Group:      groupKeys,
	}

	docFederatedObserved = metricdoc.Metric{
		Name:        MetricFederatedObserved,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Federated identities observed in the last successful keys response. Zero means none returned. Caller visibility may be limited.",
		Group:       groupKeys,
	}
	docFederatedByClass = metricdoc.Metric{
		Name:        MetricFederatedByClass,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Observed federated identities by reported scope class (read, all_read, write, all or unknown). Only populated classes appear.",
		Attributes:  []string{attrScopeClass},
		Group:       groupKeys,
	}
	docFederatedAge = metricdoc.Metric{
		Name:        MetricFederatedAge,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Histogram,
		Description: "Creation age in seconds at each poll for observed federated identities with a known creation time. Uses the fleet age buckets.",
		Group:       groupKeys,
	}

	docKeysAge = metricdoc.Metric{
		Name:        MetricKeysAge,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Histogram,
		Description: "Fleet age distribution of tailnet keys, in seconds since `created` (#426). A single bounded histogram across every key with a known Created timestamp — not a per-entity series, so it is unconditional on `cardinality.per_entity.key`. Bucket bounds: `internal/entityage.BucketsSeconds()`.",
		Group:       groupKeys,
	}
)

// Catalog returns the metrics this package emits, for the doc generator.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{
		docKeyExpiry, docKeysCount, docKeyScopes, docKeyPreauthorized, docKeysByOwner,
		docKeyScopeClass, docKeyTagScope, docKeyAllowedTags, docKeysAge, docReturned, docReported, docAssigned,
		docFederatedObserved, docFederatedByClass, docFederatedAge,
	}
}

// LogCatalog returns the log events this package emits, for the doc generator.
func LogCatalog() []metricdoc.LogEvent {
	return []metricdoc.LogEvent{docAssignmentsChanged, docKeyCreated, docKeyRevoked, docKeyExpiring, docKeyScopesLog}
}
