package catalog_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/catalog"
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	tsemconv "github.com/rknightion/tailscale2otel/v6/internal/telemetry/semconv"
)

// TestRegistryAndCatalogAgreeBothWays compares the resolved Weaver registry,
// shared and upstream OTel imports included, with every instrument declared in
// the in-code telemetry catalog. Both directions must match completely: every
// registry metric must be declared with the same instrument, unit and
// attributes, and every declared catalog metric must appear in the registry.
func TestRegistryAndCatalogAgreeBothWays(t *testing.T) {
	if errs := compareRegistryAndCatalog(catalog.Metrics(), tsemconv.Metrics); len(errs) > 0 {
		for _, msg := range errs {
			t.Error(msg)
		}
	}
}

func compareRegistryAndCatalog(declaredSlice []metricdoc.Metric, regSlice []tsemconv.Metric) []string {
	var errs []string
	declared := make(map[string]metricdoc.Metric, len(declaredSlice))
	for _, m := range declaredSlice {
		declared[m.Name] = m
	}

	registry := make(map[string]bool, len(regSlice))
	for _, want := range regSlice {
		if registry[want.Name] {
			errs = append(errs, fmt.Sprintf("%s appears more than once in the telemetry registry", want.Name))
			continue
		}
		registry[want.Name] = true

		got, ok := declared[want.Name]
		if !ok {
			errs = append(errs, fmt.Sprintf("%s is in the telemetry registry but the exporter does not emit it", want.Name))
			continue
		}
		if got.Unit != want.Unit || string(got.Instrument) != want.Instrument {
			errs = append(errs, fmt.Sprintf("%s: emitted unit %q, instrument %q; registry unit %q, instrument %q",
				want.Name, got.Unit, got.Instrument, want.Unit, want.Instrument))
		}

		gotAttrs := slices.Sorted(slices.Values(got.Attributes))
		wantAttrs := slices.Sorted(slices.Values(want.Attributes))
		// The gen_ai keys belong to the separate GenAI registry, which is not a
		// dependency here; TestWeaverFeatureMetricsMatchCatalog pins them.
		if strings.HasPrefix(want.Name, "tailscale.aperture.") {
			gotAttrs = slices.DeleteFunc(gotAttrs, func(key string) bool { return strings.HasPrefix(key, "gen_ai.") })
		}
		gotAttrs = slices.DeleteFunc(gotAttrs, func(key string) bool {
			return strings.HasPrefix(key, "gen_ai.") && want.Name != tsemconv.TailscaleApertureModelRequestsName
		})
		if !slices.Equal(gotAttrs, wantAttrs) {
			errs = append(errs, fmt.Sprintf("%s: emitted attributes %v, registry attributes %v", want.Name, gotAttrs, wantAttrs))
		}
	}

	for _, m := range declaredSlice {
		if !registry[m.Name] {
			errs = append(errs, fmt.Sprintf("%s is emitted but is not in the telemetry registry", m.Name))
		}
	}
	return errs
}

func TestCompareRegistryAndCatalog_CatchesDrift(t *testing.T) {
	baseCatalog := []metricdoc.Metric{
		{
			Name:       "example.metric",
			Unit:       "s",
			Instrument: metricdoc.Histogram,
			Attributes: []string{"b", "a"},
		},
	}
	baseRegistry := []tsemconv.Metric{
		{
			Name:       "example.metric",
			Unit:       "s",
			Instrument: "histogram",
			Attributes: []string{"a", "b"},
		},
	}

	if errs := compareRegistryAndCatalog(baseCatalog, baseRegistry); len(errs) != 0 {
		t.Fatalf("matching inputs produced errors: %v", errs)
	}

	cases := map[string]struct {
		declared []metricdoc.Metric
		registry []tsemconv.Metric
		wantSub  string
	}{
		"missing from registry": {
			declared: append(slices.Clone(baseCatalog), metricdoc.Metric{
				Name:       "example.only_in_catalog",
				Unit:       "1",
				Instrument: metricdoc.Gauge,
			}),
			registry: baseRegistry,
			wantSub:  "example.only_in_catalog is emitted but is not in the telemetry registry",
		},
		"missing from catalog": {
			declared: baseCatalog,
			registry: append(slices.Clone(baseRegistry), tsemconv.Metric{
				Name:       "example.only_in_registry",
				Unit:       "1",
				Instrument: "gauge",
			}),
			wantSub: "example.only_in_registry is in the telemetry registry but the exporter does not emit it",
		},
		"duplicate in registry": {
			declared: baseCatalog,
			registry: append(slices.Clone(baseRegistry), baseRegistry[0]),
			wantSub:  "appears more than once",
		},
		"mismatched unit": {
			declared: baseCatalog,
			registry: []tsemconv.Metric{{
				Name:       "example.metric",
				Unit:       "By",
				Instrument: "histogram",
				Attributes: []string{"a", "b"},
			}},
			wantSub: `emitted unit "s", instrument "histogram"; registry unit "By", instrument "histogram"`,
		},
		"mismatched instrument": {
			declared: baseCatalog,
			registry: []tsemconv.Metric{{
				Name:       "example.metric",
				Unit:       "s",
				Instrument: "gauge",
				Attributes: []string{"a", "b"},
			}},
			wantSub: `emitted unit "s", instrument "histogram"; registry unit "s", instrument "gauge"`,
		},
		"mismatched attributes": {
			declared: baseCatalog,
			registry: []tsemconv.Metric{{
				Name:       "example.metric",
				Unit:       "s",
				Instrument: "histogram",
				Attributes: []string{"a", "c"},
			}},
			wantSub: "emitted attributes [a b], registry attributes [a c]",
		},
	}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			errs := compareRegistryAndCatalog(tc.declared, tc.registry)
			if len(errs) == 0 {
				t.Fatalf("expected drift error containing %q, got none", tc.wantSub)
			}
			joined := strings.Join(errs, "\n")
			if !strings.Contains(joined, tc.wantSub) {
				t.Errorf("drift errors %q do not contain %q", joined, tc.wantSub)
			}
		})
	}
}
