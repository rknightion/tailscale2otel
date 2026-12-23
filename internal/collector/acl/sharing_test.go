package acl_test

import (
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"

	tsclient "tailscale.com/client/tailscale/v2"

	"github.com/rknightion/tailscale2otel/v6/internal/collector/acl"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestDeclarativeSharing(t *testing.T) {
	const receiving = `{
        "externalTailnets":{"private-a":{"externalID":"private-one","allowIncomingConnections":false,
            "allowExternalReferencesTo":["group:private-users","tag:private-hosts"]}}
    }`
	const sharing = `{
        "externalTailnets":{
            "private-a":{"externalID":"private-one","allowIncomingConnections":true},
            "private-b":{"externalID":"private-two","allowIncomingConnections":true},
        },
        "grants":[
            {"src":["group://private-a/private-users","group://private-b/private-users"],"dst":["tag:private-service"],"ip":["*"]},
            {"src":["tag://private-b/private-hosts"],"dst":["tag:private-service"],"ip":["*"]},
            {"src":["group:private-users"],"dst":["tag:private-service"],"ip":["*"]},
            {"src":["tag://private-unknown/private-hosts"],"dst":["tag://private-b/private-hosts"]}
        ]
    }`
	api := &fakeAPI{acl: &tsclient.RawACL{}}
	c := acl.New(api, 0, nil)
	check := func(policy string, definitions, grants, added, removed int) {
		t.Helper()
		api.acl.HuJSON = policy
		rec := telemetrytest.New()
		if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
			t.Fatal(err)
		}
		if got := ruleCounts(t, rec)["externalTailnets"]; got != float64(definitions) {
			t.Fatalf("externalTailnets = %v, want %d", got, definitions)
		}
		want := map[string]float64{"external_grants": float64(grants), "peers_added": float64(added), "peers_removed": float64(removed)}
		got := map[string]float64{}
		for _, point := range rec.MetricPoints("tailscale.acl.sharing") {
			if len(point.Attrs) != 1 {
				t.Fatalf("unexpected sharing labels: %v", point.Attrs)
			}
			got[point.Attrs["tailscale.acl.sharing_kind"]] = point.Value
		}
		if !maps.Equal(got, want) {
			t.Fatalf("sharing = %v, want %v", got, want)
		}
		for _, name := range rec.MetricNames() {
			if strings.Contains(fmt.Sprint(name, rec.MetricPoints(name)), "private-") {
				t.Fatal("policy data in metrics")
			}
		}
		if len(rec.LogRecords()) != 0 {
			t.Fatal("unexpected policy logs")
		}
	}
	check(receiving, 1, 0, 0, 0)
	check(sharing, 2, 2, 1, 0)
	reordered := strings.Replace(sharing, `"private-a":{"externalID":"private-one","allowIncomingConnections":true},
            "private-b":{"externalID":"private-two","allowIncomingConnections":true},`, `"private-b":{"externalID":"private-two","allowIncomingConnections":true},
            "private-a":{"externalID":"private-one","allowIncomingConnections":true},`, 1)
	if reordered == sharing {
		t.Fatal("fixture did not reorder")
	}
	check(reordered, 2, 2, 0, 0)
	api.err = errors.New("synthetic failed read")
	if err := c.Collect(t.Context(), telemetrytest.New().Emitter()); err == nil {
		t.Fatal("expected fetch failure")
	}
	api.err = nil
	for _, invalid := range []string{"{", `{"externalTailnets":{"private-a":{}}}`} {
		api.acl.HuJSON = invalid
		rec := telemetrytest.New()
		if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
			t.Fatal(err)
		}
		if len(rec.MetricPoints("tailscale.acl.sharing")) != 0 {
			t.Fatal("invalid policy produced a comparison")
		}
	}
	replaced := strings.ReplaceAll(reordered, "private-two", "private-three")
	check(replaced, 2, 2, 1, 1)
	check(replaced, 2, 2, 0, 0)
	check("{}", 0, 0, 0, 2)
	check(receiving, 1, 0, 1, 0)
	c = acl.New(api, 0, nil)
	check(receiving, 1, 0, 0, 0)
}
