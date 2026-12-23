package collector_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// TestSelfObs_LastSuccessAbsentUntilFirstSuccess checks that a collector that
// has never succeeded has no last success series, never a 0, and that a later
// failure keeps the time of the earlier success.
func TestSelfObs_LastSuccessAbsentUntilFirstSuccess(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	fail := true
	c := snapFunc{name: "devices", def: time.Minute, fn: func(context.Context, telemetry.Emitter) error {
		if fail {
			return errors.New("boom")
		}
		return nil
	}}
	rec := telemetrytest.New()
	s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
		collector.WithClock(func() time.Time { return now }))
	entry := collector.Entry{Collector: c, Interval: time.Minute}
	baseline := now

	s.RunTick(context.Background(), entry, &baseline)
	if pts := rec.MetricPoints(collector.MetricCollectorLastSuccess); len(pts) != 0 {
		t.Fatalf("last success before any success = %+v, want no series", pts)
	}

	fail = false
	s.RunTick(context.Background(), entry, &baseline)
	succeeded := float64(now.Unix())
	fail = true
	now = now.Add(time.Minute)
	s.RunTick(context.Background(), entry, &baseline)

	p, ok := findPoint(rec, collector.MetricCollectorLastSuccess, "devices")
	if !ok || p.Value != succeeded {
		t.Fatalf("last success after a later failure = %+v (present %v), want %v", p, ok, succeeded)
	}
}

// TestSelfObs_CheckpointFromEarlierReleaseResumes checks the only persisted
// scheduler state across the metric rename: a checkpoint file an earlier release
// wrote is keyed by collector name, so the window resumes from its cursor.
func TestSelfObs_CheckpointFromEarlierReleaseResumes(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	cursor := now.Add(-10 * time.Minute)
	path := filepath.Join(t.TempDir(), "checkpoints.json")
	old := `{"auditlogs":"` + cursor.Format(time.RFC3339Nano) + `"}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := collector.NewFileStore(path)
	if err != nil {
		t.Fatalf("NewFileStore: %v", err)
	}
	var from time.Time
	c := winFunc{name: "auditlogs", def: time.Minute, fn: func(_ context.Context, f, to time.Time, _ telemetry.Emitter) (time.Time, error) {
		from = f
		return to, nil
	}}
	rec := telemetrytest.New()
	s := collector.NewScheduler(rec.Emitter(), store, collector.WithClock(func() time.Time { return now }))
	baseline := now
	s.RunTick(context.Background(), collector.Entry{Collector: c, Interval: time.Minute, InitialLookback: time.Hour}, &baseline)

	if !from.Equal(cursor) {
		t.Fatalf("window started at %v, want the persisted cursor %v", from, cursor)
	}
	if _, ok := findPoint(rec, collector.MetricCollectorDuration, "auditlogs"); !ok {
		t.Fatalf("%s not emitted", collector.MetricCollectorDuration)
	}
}
