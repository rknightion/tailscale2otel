// Package catalog aggregates every emitting package's in-code telemetry catalog
// (the metricdoc.Metric / metricdoc.LogEvent descriptors declared next to each
// emit site) into the single, ordered source of truth that the docs generator
// renders into docs/metrics.md. It imports each emitting package and concatenates
// its Catalog()/LogCatalog(); Render() then fills the generated tables in
// docs/metrics.md between markers. Keeping this aggregation (and the marker
// engine) in the main module means it is unit-tested by `go test ./...`, while
// the thin tools/metricscatalog binary just wires it to the file.
package catalog

import (
	"github.com/rknightion/tailscale2otel/v6/internal/annotations"
	"github.com/rknightion/tailscale2otel/v6/internal/aperture"
	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/appcatalog"
	"github.com/rknightion/tailscale2otel/v6/internal/audit"
	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/acl"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/aperturemetrics"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/aperturequota"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/contacts"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/dns"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/flowlogs"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/keys"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/logstream"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/nodemetrics"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/oauthapps"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/objectstore"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/pam"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/peerstatus"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/postureintegrations"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/services"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/settings"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/users"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/webhooks"
	"github.com/rknightion/tailscale2otel/v6/internal/flowlog"
	"github.com/rknightion/tailscale2otel/v6/internal/geoip"
	"github.com/rknightion/tailscale2otel/v6/internal/k8saudit"
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/rdns"
	"github.com/rknightion/tailscale2otel/v6/internal/stream"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/webhook"
)

// metricSources is every package that declares emitted metrics. Order here only
// affects the pre-sort aggregate; Render() sorts each rendered table by name.
var metricSources = []func() []metricdoc.Metric{
	telemetry.Catalog,
	appcatalog.Catalog,
	appcatalog.CapabilityCatalog,
	annotations.Catalog,
	apistate.Catalog,
	collector.Catalog,
	devices.Catalog,
	users.Catalog,
	keys.Catalog,
	settings.Catalog,
	acl.Catalog,
	dns.Catalog,
	contacts.Catalog,
	webhooks.Catalog,
	postureintegrations.Catalog,
	logstream.Catalog,
	oauthapps.Catalog,
	pam.Catalog,
	pam.SessionCatalog,
	services.Catalog,
	flowlogs.Catalog,
	aperturemetrics.Catalog,
	aperturequota.Catalog,
	peerstatus.Catalog,
	nodemetrics.Catalog,
	objectstore.Catalog,
	flowlog.Catalog,
	audit.Catalog,
	k8saudit.Catalog,
	rdns.Catalog,
	geoip.Catalog,
	stream.Catalog,
	aperture.Catalog,
	webhook.Catalog,
}

// logSources is every package that declares emitted log events.
var logSources = []func() []metricdoc.LogEvent{
	telemetry.LogCatalog,
	appcatalog.LogCatalog,
	apistate.LogCatalog,
	collector.LogCatalog,
	devices.LogCatalog,
	users.LogCatalog,
	keys.LogCatalog,
	settings.LogCatalog,
	acl.LogCatalog,
	dns.LogCatalog,
	contacts.LogCatalog,
	webhooks.LogCatalog,
	postureintegrations.LogCatalog,
	logstream.LogCatalog,
	oauthapps.LogCatalog,
	pam.LogCatalog,
	services.LogCatalog,
	flowlogs.LogCatalog,
	nodemetrics.LogCatalog,
	flowlog.LogCatalog,
	audit.LogCatalog,
	k8saudit.LogCatalog,
	stream.LogCatalog,
	aperture.LogCatalog,
	webhook.LogCatalog,
}

// Metrics returns every emitted metric declared across the codebase.
func Metrics() []metricdoc.Metric {
	var out []metricdoc.Metric
	for _, src := range metricSources {
		out = append(out, src()...)
	}
	return out
}

// LogEvents returns every emitted log event declared across the codebase.
func LogEvents() []metricdoc.LogEvent {
	var out []metricdoc.LogEvent
	for _, src := range logSources {
		out = append(out, src()...)
	}
	return out
}
