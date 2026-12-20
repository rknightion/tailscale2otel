package oas_test

import (
	"reflect"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/oas"
)

func TestResponseAdditionsTypedMaps(t *testing.T) {
	const baseline = `{
		"paths":{"/dns":{"get":{"operationId":"getDNS","responses":{"200":{"content":{
			"application/json":{"schema":{"type":"object","properties":{
				"splitDNS":{"type":"object","additionalProperties":{
					"type":["array","null"],"items":{"$ref":"#/components/schemas/Resolver"}
				}},
				"resolvers":{"type":"array","items":{"$ref":"#/components/schemas/Resolver"}},
				"latency":{"type":"object","additionalProperties":{
					"type":"object","properties":{"latencyMs":{"type":"number"}}
				}}
			}}}
		}}}}}},
		"components":{"schemas":{"Resolver":{"type":"object","properties":{
			"address":{"type":"string"},
			"fallback":{"type":"object","additionalProperties":{"$ref":"#/components/schemas/Resolver"}}
		}}}}
	}`
	parse := func(doc string) *oas.Spec {
		t.Helper()
		spec, err := oas.ParseSpec([]byte(doc))
		if err != nil {
			t.Fatal(err)
		}
		return spec
	}
	old := parse(baseline)
	next := parse(strings.NewReplacer(
		`"latencyMs":`, `"preferred":{"type":"boolean"},"latencyMs":`,
		`"address":`, `"useWithExitNode":{"type":"boolean"},"address":`,
	).Replace(baseline))
	want := []oas.ResponseAddition{
		{Field: "Resolver.useWithExitNode", Reads: []string{"getDNS.resolvers[].useWithExitNode", "getDNS.splitDNS{}[].useWithExitNode"}},
		{Field: "getDNS.latency{}.preferred", Reads: []string{"getDNS.latency{}.preferred"}},
	}
	if got := oas.ResponseAdditions(old, next); !reflect.DeepEqual(got, want) {
		t.Fatalf("typed map additions = %+v, want %+v", got, want)
	}
	if got := oas.ResponseAdditions(next, old); len(got) != 0 {
		t.Fatalf("removals reported as additions: %+v", got)
	}
	if got := oas.ResponseAdditions(next, next); len(got) != 0 {
		t.Fatalf("unchanged maps reported: %+v", got)
	}
}
