package schemawarn_test

import (
	"bytes"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/audit"
	"github.com/rknightion/tailscale2otel/v6/internal/k8saudit"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestProcessorsKeepIndependentSchemaWarnings(t *testing.T) {
	const value = "FUTURE_VALUE"
	const digest = "387638862b48"
	clock := func() time.Time { return time.Time{} }
	for _, tc := range []struct {
		name, metric, field, message string
		process                      func(*slog.Logger) func(telemetry.Emitter)
	}{
		{
			name: "audit", metric: audit.MetricAuditSchemaDrift, field: "action",
			message: "unrecognized audit schema enum value",
			process: func(logger *slog.Logger) func(telemetry.Emitter) {
				p := audit.NewProcessor(audit.WithLogger(logger), audit.WithClock(clock))
				ev := audit.Event{Action: value, Origin: "ADMIN_CONSOLE", Actor: audit.Actor{Type: "USER"}}
				return func(e telemetry.Emitter) { p.Process(ev, e) }
			},
		},
		{
			name: "k8saudit", metric: "tailscale.k8s.schema_drift", field: "type",
			message: "unrecognized k8saudit schema value",
			process: func(logger *slog.Logger) func(telemetry.Emitter) {
				p := k8saudit.NewProcessor(k8saudit.WithLogger(logger), k8saudit.WithClock(clock))
				obj := k8saudit.Object{Event: k8saudit.Event{Type: value}}
				return func(e telemetry.Emitter) { p.Process(obj, e) }
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			process := tc.process(logger)
			other := tc.process(logger)
			rec := telemetrytest.New()
			warn := `level=WARN msg="` + tc.message + `" field=` + tc.field + ` digest=` + digest
			const calls = 16
			start := make(chan struct{})
			var wg sync.WaitGroup
			for range calls {
				wg.Go(func() {
					<-start
					process(rec.Emitter())
				})
			}
			close(start)
			wg.Wait()

			if got := strings.Count(logs.String(), warn); got != 1 {
				t.Fatalf("concurrent duplicate observations logged %d matching warnings, want 1: %s", got, &logs)
			}
			other(rec.Emitter())
			if got := strings.Count(logs.String(), warn); got != 2 {
				t.Errorf("independent processor did not log its own warning, got %d matching warnings: %s", got, &logs)
			}
			if output := logs.String(); strings.Count(output, "\n") != 2 || strings.Contains(output, value) {
				t.Errorf("want only the two digest warnings, got: %s", output)
			}

			var observations float64
			for _, point := range rec.MetricPoints(tc.metric) {
				if point.Attrs["field"] == tc.field && point.Attrs["status"] == "unknown" {
					observations += point.Value
				}
			}
			if want := float64(calls + 1); observations != want {
				t.Errorf("unknown observations = %v, want %v even with suppressed warnings", observations, want)
			}
		})
	}
}
