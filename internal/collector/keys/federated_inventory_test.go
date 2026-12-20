package keys_test

import (
	"context"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector/keys"
	"github.com/rknightion/tailscale2otel/v5/internal/entityage"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
	"github.com/rknightion/tailscale2otel/v5/internal/tsscope"
)

const (
	prototypeObserved = "prototype.federated.observed"
	prototypeByClass  = "prototype.federated.by_class"
	prototypeAge      = "prototype.federated.age"
)

const federatedMixedResponse = `{"keys":[
	{"id":"fixture-auth","keyType":"auth","created":"2026-04-20T00:00:00Z"},
	{"id":"fixture-client","keyType":"client","scopes":["all"]},
	{"id":"fixture-token","keyType":"api","scopes":["all:read"]},
	{"id":"fixture-read","keyType":"federated","created":"2026-04-30T00:00:00Z",
	 "scopes":["devices:core:read"],"description":"fixture description",
	 "issuer":"https://issuer.example.com","subject":"fixture-subject",
	 "audience":"fixture-audience","customClaimRules":{"fixture-claim":"fixture-value"},
	 "key":"fixture-material","tags":["tag:fixture"]},
	{"id":"fixture-write","keyType":"federated","created":"2026-03-31T00:00:00Z",
	 "scopes":["devices:core:read","auth_keys"]},
	{"id":"fixture-all-read","keyType":"federated","scopes":["all:read"]},
	{"id":"fixture-all","keyType":"federated","scopes":["all"]},
	{"id":"fixture-no-scopes","keyType":"federated"},
	{"id":"fixture-empty-scopes","keyType":"federated","scopes":[]},
	{"id":"fixture-future","keyType":"future-type","created":"2026-02-01T00:00:00Z","scopes":["all"]}
]}`

// collectFederatedPrototype exercises the existing list request and decoder.
// This projection has one observed count, up to five privilege classes and
// one age histogram per tailnet. Neither permission nor coverage is inferred
// from the response contents.
func collectFederatedPrototype(ctx context.Context, api *tsapi.Client, now time.Time, e telemetry.Emitter) error {
	records, err := api.KeysRich(ctx)
	if err != nil {
		return err
	}

	observed := 0
	classes := map[tsscope.Class]int{}
	bounds := entityage.BucketsSeconds()
	for _, record := range records {
		if record.Type != "federated" {
			continue
		}
		observed++
		class := tsscope.Classify(record.Scopes)
		if class == tsscope.ClassNone {
			class = "unknown"
		}
		classes[class]++
		if seconds, ok := entityage.Seconds(record.Created, now); ok {
			e.Histogram(prototypeAge, "s", "Creation age of observed federated identities.", seconds, bounds, nil)
		}
	}
	e.GaugeSnapshot(prototypeObserved, "1", "Federated identities observed in the list response.",
		[]telemetry.GaugePoint{{Value: float64(observed)}})
	points := make([]telemetry.GaugePoint, 0, len(classes))
	for class, count := range classes {
		points = append(points, telemetry.GaugePoint{
			Value: float64(count),
			Attrs: telemetry.Attrs{"tailscale.key.scope_class": string(class)},
		})
	}
	e.GaugeSnapshot(prototypeByClass, "1", "Observed federated identities by reported privilege class.", points)
	return nil
}

func TestFederatedInventoryPrototype(t *testing.T) {
	now := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	const daySeconds = 24 * 60 * 60
	for _, tc := range []struct {
		name       string
		status     int
		body       string
		legacy     map[string]float64
		observed   float64
		classes    map[string]float64
		ageCount   uint64
		ageSum     float64
		legacyDays float64
		legacyAges uint64
	}{
		{
			name:       "mixed with future type and missing scopes",
			status:     http.StatusOK,
			body:       federatedMixedResponse,
			legacy:     map[string]float64{"auth": 1, "client": 1, "api": 1, "unknown": 7},
			observed:   6,
			classes:    map[string]float64{"read": 1, "write": 1, "all_read": 1, "all": 1, "unknown": 2},
			ageCount:   2,
			ageSum:     50 * daySeconds,
			legacyDays: 168,
			legacyAges: 4,
		},
		{
			name:   "restricted to machine auth keys",
			status: http.StatusOK,
			body:   `{"keys":[{"id":"fixture-auth","keyType":"auth"}]}`,
			legacy: map[string]float64{"auth": 1},
		},
		{
			name:   "empty list",
			status: http.StatusOK,
			body:   `{"keys":[]}`,
		},
		{
			name:   "denied list",
			status: http.StatusForbidden,
			body:   `{"message":"read denied"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/tailnet/example.com/keys" ||
					r.URL.RawQuery != "all=true" {
					t.Errorf("list request = %s %s, want GET keys?all=true", r.Method, r.URL)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)
			api, err := tsapi.NewClient(tsapi.Options{
				Tailnet: "example.com", BaseURL: server.URL, HTTPClient: server.Client(),
			})
			if err != nil {
				t.Fatal(err)
			}

			legacy := telemetrytest.New()
			collector := keys.New(api, 0, 0, func() time.Time { return now }, keys.WithPerEntity(false))
			legacyErr := collector.Collect(t.Context(), legacy.Emitter())

			prototype := telemetrytest.New()
			prototypeErr := collectFederatedPrototype(t.Context(), api, now, prototype.Emitter())
			switch tc.status {
			case http.StatusOK:
				if legacyErr != nil || prototypeErr != nil {
					t.Fatalf("list errors = (current: %v, prototype: %v), want both successful", legacyErr, prototypeErr)
				}
			case http.StatusForbidden:
				for _, err := range []error{legacyErr, prototypeErr} {
					if status, ok := tsapi.StatusCode(err); !ok || status != http.StatusForbidden {
						t.Errorf("list error = %v, want HTTP 403", err)
					}
				}
				if names := prototype.MetricNames(); len(names) != 0 {
					t.Errorf("denied read emitted prototype metrics %v", names)
				}
			}

			legacyCounts := map[string]float64{}
			for _, point := range legacy.MetricPoints(keys.MetricKeysCount) {
				legacyCounts[point.Attrs["tailscale.key.type"]] += point.Value
			}
			if !maps.Equal(legacyCounts, tc.legacy) {
				t.Errorf("current counts = %v, want %v", legacyCounts, tc.legacy)
			}
			if err := checkFederatedAge(legacy, keys.MetricKeysAge, tc.legacyAges, tc.legacyDays*daySeconds); err != nil {
				t.Error(err)
			}
			if tc.status == http.StatusOK {
				observed := prototype.MetricPoints(prototypeObserved)
				if len(observed) != 1 || observed[0].Kind != "gauge" || observed[0].Unit != "1" ||
					len(observed[0].Attrs) != 0 || observed[0].Value != tc.observed {
					t.Errorf("prototype observed = %+v, want one unlabelled gauge at %v", observed, tc.observed)
				}
			}
			gotClasses := map[string]float64{}
			for _, point := range prototype.MetricPoints(prototypeByClass) {
				if len(point.Attrs) != 1 || point.Kind != "gauge" || point.Unit != "1" {
					t.Errorf("prototype privilege point = %+v, want a gauge with only the class label", point)
				}
				gotClasses[point.Attrs["tailscale.key.scope_class"]] += point.Value
			}
			if !maps.Equal(gotClasses, tc.classes) {
				t.Errorf("prototype privilege counts = %v, want %v", gotClasses, tc.classes)
			}
			if err := checkFederatedAge(prototype, prototypeAge, tc.ageCount, tc.ageSum); err != nil {
				t.Error(err)
			}
			if logs := prototype.LogRecords(); len(logs) != 0 {
				t.Errorf("prototype emitted %d log records, want none", len(logs))
			}
		})
	}
}

func checkFederatedAge(rec *telemetrytest.Recorder, metric string, count uint64, sum float64) error {
	points := rec.MetricPoints(metric)
	if count == 0 && len(points) == 0 {
		return nil
	}
	if count == 0 || len(points) != 1 || points[0].Kind != "histogram" || points[0].Unit != "s" ||
		len(points[0].Attrs) != 0 || points[0].Count != count || points[0].Value != sum {
		return fmt.Errorf("%s points = %+v, want unlabelled histogram with count %d and sum %v or no points for a zero count",
			metric, points, count, sum)
	}
	return nil
}
