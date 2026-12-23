package keys_test

import (
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector/keys"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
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

func TestFederatedInventory(t *testing.T) {
	now := time.Date(2026, 5, 10, 0, 0, 0, 0, time.UTC)
	const daySeconds = 24 * 60 * 60
	for _, tc := range []struct {
		name      string
		status    int
		body      string
		perEntity bool
		counts    map[string]float64
		observed  float64
		classes   map[string]float64
		ageCount  uint64
		ageSum    float64
		fleetDays float64
		fleetAges uint64
	}{
		{
			name:      "mixed with future type and missing scopes",
			status:    http.StatusOK,
			body:      federatedMixedResponse,
			counts:    map[string]float64{"auth": 1, "client": 1, "api": 1, "unknown": 1, "federated": 6},
			observed:  6,
			classes:   map[string]float64{"read": 1, "write": 1, "all_read": 1, "all": 1, "unknown": 2},
			ageCount:  2,
			ageSum:    50 * daySeconds,
			fleetDays: 168,
			fleetAges: 4,
		},
		{
			name:      "aggregate only even with per-key output and expiry warnings",
			status:    http.StatusOK,
			perEntity: true,
			body: `{"keys":[
                {"id":"private-key","userId":"private-owner","keyType":"federated",
                 "description":"private-description","scopes":["private:read"],
                 "created":"2026-05-09T00:00:00Z","expires":"2026-05-10T01:00:00Z",
                 "tags":["tag:private"],"capabilities":{"devices":{"create":{"tags":["tag:private"]}}}},
                {"id":"private-revoked","keyType":"federated","scopes":[" "],"revoked":"2026-05-09T00:00:00Z"}
            ]}`,
			counts:   map[string]float64{"federated": 2},
			observed: 2,
			classes:  map[string]float64{"read": 1, "unknown": 1},
			ageCount: 1, ageSum: daySeconds, fleetDays: 1, fleetAges: 1,
		},
		{
			name:   "restricted to machine auth keys",
			status: http.StatusOK,
			body:   `{"keys":[{"id":"fixture-auth","keyType":"auth"}]}`,
			counts: map[string]float64{"auth": 1},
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

			rec := telemetrytest.New()
			collector := keys.New(api, 0, 24*time.Hour, func() time.Time { return now }, keys.WithPerEntity(tc.perEntity))
			err = collector.Collect(t.Context(), rec.Emitter())
			if tc.status == http.StatusOK {
				if err != nil {
					t.Fatal(err)
				}
			} else {
				if status, ok := tsapi.StatusCode(err); !ok || status != http.StatusForbidden {
					t.Errorf("list error = %v, want HTTP 403", err)
				}
				if points := rec.MetricPoints(keys.MetricFederatedObserved); len(points) != 0 {
					t.Errorf("denied read emitted observed total %v", points)
				}
			}
			if tc.perEntity {
				for _, name := range rec.MetricNames() {
					if strings.HasPrefix(name, "tailscale.key.") || name == keys.MetricKeysByOwner {
						t.Errorf("federated inventory emitted %s", name)
					}
					for _, point := range rec.MetricPoints(name) {
						if strings.Contains(fmt.Sprint(point.Attrs), "private") {
							t.Errorf("private attributes on %s", name)
						}
					}
				}
			}

			gotCounts := map[string]float64{}
			for _, point := range rec.MetricPoints(keys.MetricKeysCount) {
				gotCounts[point.Attrs["tailscale.key.type"]] += point.Value
			}
			if !maps.Equal(gotCounts, tc.counts) {
				t.Errorf("current counts = %v, want %v", gotCounts, tc.counts)
			}
			if err := checkFederatedAge(rec, keys.MetricKeysAge, tc.fleetAges, tc.fleetDays*daySeconds); err != nil {
				t.Error(err)
			}
			if tc.status == http.StatusOK {
				observed := rec.MetricPoints(keys.MetricFederatedObserved)
				if len(observed) != 1 || observed[0].Kind != "gauge" || observed[0].Unit != "1" ||
					len(observed[0].Attrs) != 0 || observed[0].Value != tc.observed {
					t.Errorf("observed = %+v, want one unlabelled gauge at %v", observed, tc.observed)
				}
			}
			gotClasses := map[string]float64{}
			for _, point := range rec.MetricPoints(keys.MetricFederatedByClass) {
				if len(point.Attrs) != 1 || point.Kind != "gauge" || point.Unit != "1" {
					t.Errorf("privilege point = %+v, want a gauge with only the class label", point)
				}
				gotClasses[point.Attrs["tailscale.key.scope_class"]] += point.Value
			}
			if !maps.Equal(gotClasses, tc.classes) {
				t.Errorf("privilege counts = %v, want %v", gotClasses, tc.classes)
			}
			if err := checkFederatedAge(rec, keys.MetricFederatedAge, tc.ageCount, tc.ageSum); err != nil {
				t.Error(err)
			}
			if logs := rec.LogRecords(); len(logs) != 0 {
				t.Errorf("emitted %d log records, want none", len(logs))
			}
		})
	}
}

func checkFederatedAge(rec *telemetrytest.Recorder, metric string, count uint64, sum float64) error {
	points := rec.MetricPoints(metric)
	if count == 0 && len(points) == 0 {
		return nil
	}
	const day = 86400
	bounds := []float64{day, 7 * day, 30 * day, 90 * day, 180 * day, 365 * day, 730 * day}
	if count == 0 || len(points) != 1 || points[0].Kind != "histogram" || points[0].Unit != "s" ||
		len(points[0].Attrs) != 0 || points[0].Count != count || points[0].Value != sum || !slices.Equal(points[0].Bounds, bounds) {
		return fmt.Errorf("%s points = %+v, want unlabelled histogram with count %d and sum %v or no points for a zero count",
			metric, points, count, sum)
	}
	return nil
}

func TestFederatedInventoryClearsDepartedClasses(t *testing.T) {
	api := &fakeLister{keys: []tsapi.Key{{Type: "federated", Scopes: []string{"all"}}}}
	c := keys.New(api, 0, 0, nil)
	rec := telemetrytest.New()
	if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
		t.Fatal(err)
	}
	if got := rec.MetricPoints(keys.MetricFederatedByClass); len(got) != 1 || got[0].Value != 1 {
		t.Fatalf("initial class counts = %v, want one identity", got)
	}
	api.keys = nil
	if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
		t.Fatal(err)
	}
	if got := rec.MetricPoints(keys.MetricFederatedByClass); len(got) != 0 {
		t.Errorf("empty list retained classes %v", got)
	}
	if got := rec.MetricPoints(keys.MetricFederatedObserved); len(got) != 1 || got[0].Value != 0 {
		t.Errorf("empty list total = %v, want one zero point", got)
	}
	if api.calls != 2 {
		t.Errorf("list calls = %d, want one per poll", api.calls)
	}
}
