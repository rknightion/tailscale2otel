package settings

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
)

// Catalog declarations are the SINGLE SOURCE OF TRUTH for this package's metric
// documentation: name, unit, instrument, description, and attribute keys. The
// emit sites (settings.go) reference these descriptors so a description/unit
// cannot drift from what is documented; the doc generator (tools/metricscatalog,
// via internal/catalog) renders them into docs/metrics.md, and catalog_test.go
// asserts what the collector emits matches these declarations.
const groupSettings = "Settings"

var (
	docSettingEnabled = metricdoc.Metric{
		Name:        metricEnabled,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "`1` if the named tailnet setting is enabled, else `0`. `regional_routing` is derived from `routeSelection` when present: regional-routing and regional-routing-failover are enabled; active-passive-failover and magicroute are disabled. Unknown modes, or an absent/null legacy boolean with no mode, emit no regional-routing point.",
		Attributes:  []string{attrSettingName},
		Group:       groupSettings,
	}
	docAdminTimeout = metricdoc.Metric{
		Name:        metricAdminTimeout,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Gauge,
		Description: "Admin console inactivity timeout in seconds. Zero disables the timeout. An absent or null setting emits no point.",
		Group:       groupSettings,
	}
	docSettingKeyDuration = metricdoc.Metric{
		Name:        metricKeyDuration,
		Unit:        semconv.UnitDays,
		Instrument:  metricdoc.Gauge,
		Description: "Configured device key expiry duration, in days.",
		Group:       groupSettings,
	}
	docSettingRole = metricdoc.Metric{
		Name:        metricSettingRole,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Info gauge (constant `1`); the user role allowed to join external tailnets, carried as the `tailscale.setting.role` label.",
		Attributes:  []string{attrSettingRole},
		Group:       groupSettings,
	}
	docRouteSelection = metricdoc.Metric{
		Name:        metricRouteSelection,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Info gauge (constant `1`); tailnet route-selection mode carried as `tailscale.setting.route_selection`: active-passive-failover, regional-routing, regional-routing-failover, magicroute, or unknown. Future values fold to unknown; absent/null mode emits no point.",
		Attributes:  []string{attrRouteSelection},
		Group:       groupSettings,
	}
	docSettingsSnapshot = metricdoc.LogEvent{
		Name:     EventSettingsSnapshot,
		Severity: "INFO",
		Description: "The complete safe tailnet-settings configuration as JSON, emitted only when " +
			"collectors.settings.snapshot_enabled is set and the configuration changes or " +
			"its daily heartbeat is due. The ACL external-link value is reduced to a " +
			"presence boolean; large bodies are UTF-8-safe chunks that MUST be grouped by " +
			"tailscale.snapshot.emission_id and sorted by tailscale.snapshot.seq before reassembly.",
		Attributes: []string{
			semconv.AttrSnapshotKind, semconv.AttrSnapshotReason,
			semconv.AttrSnapshotRevision, semconv.AttrSnapshotEmissionID,
			semconv.AttrSnapshotBytes, semconv.AttrSnapshotSeq,
			semconv.AttrSnapshotTotal,
		},
		Group: groupSettings,
	}
)

// Catalog returns the metrics this package emits, for the doc generator.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{docSettingEnabled, docAdminTimeout, docSettingKeyDuration, docSettingRole, docRouteSelection}
}

// LogCatalog returns the log events this package emits.
func LogCatalog() []metricdoc.LogEvent {
	return []metricdoc.LogEvent{docSettingsSnapshot}
}
