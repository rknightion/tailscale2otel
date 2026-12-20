package oas

import (
	"slices"
	"strings"
)

// ResponseAddition groups one new property with every GET response path
// that gained it. Inline fields are scoped to their operation.
type ResponseAddition struct {
	Field string
	Reads []string
}

// ResponseAdditions compares successful JSON responses on existing GETs.
// New endpoints belong to operation discovery. Request bodies never contribute.
func ResponseAdditions(old, candidate *Spec) []ResponseAddition {
	groups := make(map[string][]string)
	for id, op := range candidate.Ops {
		before, ok := old.Ops[id]
		if !ok {
			continue
		}
		collectAdditions(groups, before.Response, op.Response, id, id)
	}

	out := make([]ResponseAddition, 0, len(groups))
	for field, reads := range groups {
		slices.Sort(reads)
		out = append(out, ResponseAddition{Field: field, Reads: reads})
	}
	slices.SortFunc(out, func(a, b ResponseAddition) int { return strings.Compare(a.Field, b.Field) })
	return out
}

// Keep the full wire path for readers, resetting only the grouping key
// when crossing a component reference. ParseSpec already cuts reference cycles.
func collectAdditions(groups map[string][]string, old, next Schema, wire, field string) {
	if next.component != "" {
		field = next.component
	}
	for name, child := range next.Properties {
		before, exists := old.Properties[name]
		key, read := field+"."+name, wire+"."+name
		if !exists {
			groups[key] = append(groups[key], read)
		}
		collectAdditions(groups, before, child, read, key)
	}
	if next.AdditionalProperties != nil {
		var before Schema
		if old.AdditionalProperties != nil {
			before = *old.AdditionalProperties
		}
		collectAdditions(groups, before, *next.AdditionalProperties, wire+"{}", field+"{}")
	}
	if next.Items != nil {
		var before Schema
		if old.Items != nil {
			before = *old.Items
		}
		collectAdditions(groups, before, *next.Items, wire+"[]", field+"[]")
	}
}
