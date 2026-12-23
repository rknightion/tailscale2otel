package main

import (
	"fmt"

	"github.com/rknightion/tailscale2otel/v6/internal/collector/logstream"
	"github.com/rknightion/tailscale2otel/v6/internal/oas"
)

const unsupportedDestinationType oas.ChangeKind = "unsupported_destination_type"

// logStreamDestinationDrift checks the candidate schema against the runtime,
// so updating the vendored schema cannot acknowledge an unsupported value.
func logStreamDestinationDrift(spec *oas.Spec) []oas.Change {
	const operationID = "getLogStreamingConfiguration"
	op, ok := spec.Ops[operationID]
	if !ok {
		return nil // The compatibility check reports the missing operation.
	}

	var changes []oas.Change
	for _, value := range op.Response.Properties["destinationType"].Enum {
		if !logstream.SupportsDestinationType(value) {
			changes = append(changes, oas.Change{
				OpID:     operationID,
				Kind:     unsupportedDestinationType,
				Where:    "GET " + op.Path,
				Detail:   fmt.Sprintf("destinationType: published enum value %q maps to unknown in Delivery", value),
				Severity: oas.Warning,
			})
		}
	}
	return changes
}
