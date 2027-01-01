package aperture_test

import (
	"fmt"
	"maps"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/aperture"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry/pii"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

const (
	requestsMetric = "tailscale.aperture.requests"
	noCostMetric   = "tailscale.aperture.no_cost_reported"
	costMetric     = "tailscale.aperture.estimated_cost"
	remaining      = "tailscale.aperture.quota.remaining"
	capacity       = "tailscale.aperture.quota.capacity"
)

// gateway posts synthetic deliveries to a receiver.
type gateway struct {
	t       *testing.T
	rec     *telemetrytest.Recorder
	handler http.Handler
}

func newGateway(t *testing.T, rec *telemetrytest.Recorder, opts aperture.Options) gateway {
	t.Helper()
	t.Cleanup(func() { telemetrytest.AssertCatalogAttrs(t, rec, aperture.Catalog(), aperture.LogCatalog()) })
	return gateway{t, rec, aperture.New("synthetic-hook", rec.Emitter(), func(fn func()) bool {
		if fn != nil {
			fn()
		}
		return true
	}, func(string, string, int, int) {}, opts)}
}

func (g gateway) post(want int, body string) {
	g.t.Helper()
	r := httptest.NewRequest(http.MethodPost, "/aperture-events", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer synthetic-hook")
	w := httptest.NewRecorder()
	g.handler.ServeHTTP(w, r)
	if w.Code != want {
		g.t.Errorf("POST returned %d, want %d for %s", w.Code, want, body)
	}
}

// delivery builds a payload. Both extras start with a comma when not empty.
func delivery(id, metadata, top string) string {
	return fmt.Sprintf(`{"metadata":{"stage":"post_complete","events":["entire_request"],"request_id":%q%s}%s}`, id, metadata, top)
}

// series returns the values of a metric keyed by its sorted labels.
func (g gateway) series(name string) map[string]float64 {
	got := map[string]float64{}
	for _, p := range g.rec.MetricPoints(name) {
		var labels []string
		for _, k := range slices.Sorted(maps.Keys(p.Attrs)) {
			labels = append(labels, p.Attrs[k])
		}
		got[strings.Join(labels, "|")] = p.Value
	}
	return got
}

func (g gateway) want(name string, want map[string]float64) {
	g.t.Helper()
	got := g.series(name)
	if !maps.EqualFunc(got, want, func(a, b float64) bool { return math.Abs(a-b) < 1e-9 }) {
		g.t.Errorf("%s = %v, want %v", name, got, want)
	}
}

const priced = `,"estimated_cost":{"dollars":0.5,"cost_basis":"example/model","usage":{"input_tokens":3}}`

func TestUsageDimensions(t *testing.T) {
	long := strings.Repeat("m", 200)
	for _, tt := range []struct {
		name, metadata string
		opts           aperture.Options
		want           string // labels in key order: provider, model, caller when enabled, client
	}{
		{"discovered", `,"provider":"acme","model":"@vendor/model-1[1m]","user_agent":"opencode/latest/2.7.0/cli","login_name":"alice@example.com"`, aperture.Options{}, "acme|@vendor/model-1[1m]|opencode"},
		{"no version", `,"provider":"acme","model":"m","user_agent":"agent-history-enrich"`, aperture.Options{}, "acme|m|agent-history-enrich"},
		{"comment", `,"provider":"acme","model":"m","user_agent":"example-cli (linux)"`, aperture.Options{}, "acme|m|example-cli"},
		{"identifying clients", `,"provider":"acme","model":"m","user_agent":"alice@example.com/1"`, aperture.Options{}, "acme|m|other"},
		{"address client", `,"provider":"acme","model":"m","user_agent":"192.0.2.1/1"`, aperture.Options{}, "acme|m|other"},
		{"absent", "", aperture.Options{}, "other|other|other"},
		{"unusable", `,"provider":"a\nb","model":"` + long + `","user_agent":7`, aperture.Options{}, "other|other|other"},
		{"restricted model only", `,"provider":"acme","model":"m"`, aperture.Options{Models: []string{"n"}}, "acme|other|other"},
		{"person", `,"provider":"acme","model":"m","login_name":"alice@example.com"`, aperture.Options{CallerDimension: true}, "acme|m|alice@example.com|other"},
		{"tag", `,"provider":"acme","model":"m","login_name":"tag:servers"`, aperture.Options{CallerDimension: true}, "acme|m|tag:servers|other"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.opts.CombinationLimit = 10
			g := newGateway(t, telemetrytest.New(), tt.opts)
			g.post(204, delivery("one", tt.metadata+priced, ""))
			g.post(204, delivery("two", tt.metadata, ""))
			g.want(requestsMetric, map[string]float64{tt.want: 1})
			g.want(costMetric, map[string]float64{tt.want: 0.5})
			g.want(noCostMetric, map[string]float64{tt.want: 1})
			if got := g.rec.MetricPoints("tailscale.aperture.tokens"); len(got) != 1 || got[0].Value != 3 || got[0].Attrs["token_type"] != "input" {
				t.Errorf("tokens = %v, want 3 input", got)
			}
			models := strings.Join(strings.Split(tt.want, "|")[:2], "|")
			g.want("tailscale.aperture.model.requests", map[string]float64{models: 1})
		})
	}
}

func TestNoCostReported(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 10})
	const who = `,"provider":"acme","model":"m","user_agent":"cli/1"`
	g.post(204, delivery("failed", who, ""))
	g.post(204, delivery("failed", who, ""))
	g.post(204, delivery("null", who+`,"estimated_cost":null`, ""))
	g.post(204, delivery("malformed", who+`,"estimated_cost":"free"`, ""))
	g.want(noCostMetric, map[string]float64{"acme|m|cli": 3})
	g.want("tailscale.aperture.duplicates", map[string]float64{"": 1})
	g.want(requestsMetric, map[string]float64{})

	// A no-cost delivery must not hide the spend of a later priced one.
	g.post(204, delivery("failed", who+priced, ""))
	g.post(204, delivery("failed", who+priced, ""))
	g.want(costMetric, map[string]float64{"acme|m|cli": 0.5})
	g.want("tailscale.aperture.duplicates", map[string]float64{"": 2})

	events := map[string]int{}
	for _, l := range g.rec.LogRecords() {
		events[l.EventName]++
	}
	if want := map[string]int{noCostMetric: 3, "tailscale.aperture.completed": 1}; !maps.Equal(events, want) {
		t.Errorf("log events = %v, want %v", events, want)
	}
}

func TestCombinationLimitKeepsTotals(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 2, CallerDimension: true})
	for i, model := range []string{"a", "b", "c", "d", "a"} {
		g.post(204, delivery(fmt.Sprint(i), fmt.Sprintf(`,"provider":"acme","model":%q,"user_agent":"cli/1","login_name":"tag:ci"`, model)+priced, ""))
	}
	g.want(requestsMetric, map[string]float64{"acme|a|tag:ci|cli": 2, "acme|b|tag:ci|cli": 1, "other|other|other|other": 2})
	g.want(costMetric, map[string]float64{"acme|a|tag:ci|cli": 1, "acme|b|tag:ci|cli": 0.5, "other|other|other|other": 1})
	// The limit protects series. Logs keep the reported model.
	if got := g.rec.LogRecords()[2].Attrs["gen_ai.request.model"]; got != "c" {
		t.Errorf("log model = %q, want c", got)
	}
}

func TestRejectionNamesTheFailedCheck(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 10})
	valid := delivery("x", priced, "")
	for _, body := range []string{
		"{", "[]", valid + "{}",
		`{}`, `{"metadata":[]}`, strings.Replace(valid, "post_complete", "pre_request", 1),
		strings.Replace(valid, `["entire_request"]`, `"entire_request"`, 1), strings.Replace(valid, "entire_request", "tool_call_entire_request", 1),
		delivery(" ", priced, ""),
		delivery("x", priced, priced),
		strings.Replace(valid, "0.5", "-0.5", 1),
		strings.Replace(valid, ":3", ":-3", 1),
	} {
		g.post(400, body)
	}
	g.want("tailscale.aperture.rejected", map[string]float64{
		"invalid_json": 3, "unexpected_stage": 3, "unexpected_events": 2, "missing_request_id": 1,
		"conflicting_cost": 1, "negative_cost": 1, "negative_tokens": 1,
	})
	if len(g.rec.LogRecords()) != 0 {
		t.Error("a rejected delivery was logged")
	}
}

func TestMalformedOptionalFieldsAreDropped(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 10, CallerDimension: true})
	g.post(204, delivery("x", `,"provider":{},"model":[],"login_name":1,"user_agent":null,"url":"%zz","stable_node_id":{},"session_id":7,
		"quotas":{"bad":"x","half":{"current":"y","capacity":2000000000}}`,
		`,"estimated_cost":{"dollars":0.25,"cost_basis":9,"usage":{"input_tokens":1.5,"output_tokens":"2","cached_tokens":4}}`))
	g.want(costMetric, map[string]float64{"other|other|other|other": 0.25})
	g.want(remaining, map[string]float64{})
	g.want(capacity, map[string]float64{"half": 2})
	want := map[string]string{"tailscale.aperture.request.id": "x", "estimated_dollars": "0.25", "cached_tokens": "4"}
	if got := g.rec.LogRecords()[0].Attrs; !maps.Equal(got, want) {
		t.Errorf("log attributes = %v, want %v", got, want)
	}
}

var gatewayURL = url.URL{
	Scheme: "https", User: url.UserPassword("user", "credential"), Host: "gateway.example.com",
	Path: "/v1/chat", RawQuery: "key=credential", Fragment: "x",
}

var identified = `,"provider":"acme","model":"m","user_agent":"cli/1 (build)","login_name":"alice@example.com",
	"url":"` + gatewayURL.String() + `","stable_node_id":"nExample","session_id":"session-1",
	"quotas":{"daily:alice@example.com":{"current":7250000000,"capacity":10000000000,"rate":"$5.00/day"}}`

func TestCompletionLogDetails(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 10})
	g.post(204, delivery("x", identified+priced, `,"request_body":"prompt"`))
	want := map[string]string{
		"gen_ai.provider.name": "acme", "gen_ai.request.model": "m", "user_agent.name": "cli", "user_agent.original": "cli/1 (build)",
		"user.name": "alice@example.com", "url.path": "/v1/chat", "tailscale.node.id": "nExample", "session.id": "session-1",
		"tailscale.aperture.request.id": "x", "tailscale.aperture.cost_basis": "example/model", "estimated_dollars": "0.5", "input_tokens": "3",
	}
	if got := g.rec.LogRecords()[0].Attrs; !maps.Equal(got, want) {
		t.Errorf("log attributes = %v, want %v", got, want)
	}
}

func TestPIIFilterCoversUsageAndQuotas(t *testing.T) {
	cats := pii.Categories{}
	for _, c := range pii.AllCategories {
		cats[c] = false
	}
	g := newGateway(t, telemetrytest.NewWithPII(cats), aperture.Options{CombinationLimit: 10, CallerDimension: true})
	g.post(204, delivery("x", identified+priced, ""))
	g.want(costMetric, map[string]float64{"acme|m|cli": 0.5})
	g.want(remaining, map[string]float64{})
	g.want(capacity, map[string]float64{})
	got := g.rec.LogRecords()[0].Attrs
	for _, key := range []string{"user.name", "url.path", "tailscale.node.id", "session.id", "user_agent.original"} {
		if _, found := got[key]; found {
			t.Errorf("filtered log still carries %s", key)
		}
	}
	if got["gen_ai.request.model"] != "m" {
		t.Errorf("filtered log lost the model: %v", got)
	}
}

func TestQuotaBalances(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 10})
	const bucket = `,"quotas":{"team":{"current":%d,"capacity":10000000000}}`
	g.post(204, delivery("nested", fmt.Sprintf(bucket, 7250000000), ""))
	g.post(204, delivery("top", priced, fmt.Sprintf(bucket, -500000000)))
	g.post(204, delivery("none", priced, ""))
	g.post(204, delivery("nested", fmt.Sprintf(bucket, 1), "")) // a replay changes nothing
	g.want(remaining, map[string]float64{"team": -0.5})
	g.want(capacity, map[string]float64{"team": 10})

	for i := range 300 {
		g.post(204, delivery(fmt.Sprint(i), "", fmt.Sprintf(`,"quotas":{"b%d":{"current":1000000000}}`, i)))
	}
	g.post(204, delivery("full", "", fmt.Sprintf(bucket, 2000000000)))
	got := g.series(remaining)
	if len(got) != 256 || got["team"] != 2 {
		t.Errorf("full quota set has %d buckets with team at %v, want 256 and 2", len(got), got["team"])
	}
}

func TestConcurrentDeliveriesCountOnce(t *testing.T) {
	g := newGateway(t, telemetrytest.New(), aperture.Options{CombinationLimit: 3})
	var wg sync.WaitGroup
	for worker := range 8 {
		wg.Go(func() {
			for i := range 25 {
				g.post(204, delivery(fmt.Sprintf("%d-%d", worker, i),
					fmt.Sprintf(`,"provider":"acme","model":"m%d","user_agent":"cli/1","quotas":{"team":{"current":1000000000}}`, i)+priced, ""))
			}
		})
	}
	wg.Wait()
	got := g.series(requestsMetric)
	var sum float64
	for _, v := range got {
		sum += v
	}
	if sum != 200 || len(got) != 4 {
		t.Errorf("requests = %v, want 200 over three combinations and other", got)
	}
}
