package catalog_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/catalog"
	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
	tsemconv "github.com/rknightion/tailscale2otel/v5/internal/telemetry/semconv"
)

// TestRegistryAndCatalogAgreeBothWays compares the resolved Weaver registry,
// shared imports included, with the instruments the exporter declares. Every
// registry metric must be declared with the same kind, unit and attributes. In
// the other direction the registry does not yet cover the whole exporter, so it
// requires every collector scheduler metric and every shared io.m7kni name.
func TestRegistryAndCatalogAgreeBothWays(t *testing.T) {
	declared := make(map[string]metricdoc.Metric)
	for _, m := range catalog.Metrics() {
		declared[m.Name] = m
	}
	registry := make(map[string]bool, len(tsemconv.Metrics))
	for _, want := range tsemconv.Metrics {
		registry[want.Name] = true
		got, ok := declared[want.Name]
		if !ok {
			t.Errorf("%s is in the telemetry registry but the exporter does not emit it", want.Name)
			continue
		}
		if got.Unit != want.Unit || string(got.Instrument) != want.Instrument {
			t.Errorf("%s: emitted unit %q, instrument %q; registry unit %q, instrument %q",
				want.Name, got.Unit, got.Instrument, want.Unit, want.Instrument)
		}
		gotAttrs := slices.Sorted(slices.Values(got.Attributes))
		wantAttrs := slices.Sorted(slices.Values(want.Attributes))
		// The gen_ai keys belong to the separate GenAI registry, which is not a
		// dependency here; TestWeaverFeatureMetricsMatchCatalog pins them.
		if want.Name == tsemconv.TailscaleApertureModelRequestsName {
			wantAttrs = []string{"gen_ai.provider.name", "gen_ai.request.model"}
		}
		if !slices.Equal(gotAttrs, wantAttrs) {
			t.Errorf("%s: emitted attributes %v, registry attributes %v", want.Name, gotAttrs, wantAttrs)
		}
	}
	required := collector.Catalog()
	for name, m := range declared {
		if strings.HasPrefix(name, "io.m7kni.") {
			required = append(required, m)
		}
	}
	for _, m := range required {
		if !registry[m.Name] {
			t.Errorf("%s is emitted but is not in the telemetry registry", m.Name)
		}
	}
}
