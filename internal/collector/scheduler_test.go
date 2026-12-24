package collector_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"runtime/pprof"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/flowlogs"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// --- test doubles ---

type snapFunc struct {
	name string
	def  time.Duration
	fn   func(context.Context, telemetry.Emitter) error
}

func (s snapFunc) Name() string                                           { return s.name }
func (s snapFunc) DefaultInterval() time.Duration                         { return s.def }
func (s snapFunc) Collect(ctx context.Context, e telemetry.Emitter) error { return s.fn(ctx, e) }

type winFunc struct {
	name string
	def  time.Duration
	lag  time.Duration
	fn   func(context.Context, time.Time, time.Time, telemetry.Emitter) (time.Time, error)
}

func (w winFunc) Name() string                   { return w.name }
func (w winFunc) DefaultInterval() time.Duration { return w.def }
func (w winFunc) Lag() time.Duration             { return w.lag }
func (w winFunc) CollectWindow(ctx context.Context, from, to time.Time, e telemetry.Emitter) (time.Time, error) {
	return w.fn(ctx, from, to, e)
}

type noopEmitter struct{}

func (noopEmitter) Counter(string, string, string, float64, telemetry.Attrs)              {}
func (noopEmitter) Gauge(string, string, string, float64, telemetry.Attrs)                {}
func (noopEmitter) GaugeSnapshot(string, string, string, []telemetry.GaugePoint)          {}
func (noopEmitter) UpDownCounter(string, string, string, float64, telemetry.Attrs)        {}
func (noopEmitter) Histogram(string, string, string, float64, []float64, telemetry.Attrs) {}
func (noopEmitter) HistogramCtx(context.Context, string, string, string, float64, []float64, telemetry.Attrs) {
}
func (noopEmitter) LogEvent(telemetry.Event)                     {}
func (noopEmitter) LogEventCtx(context.Context, telemetry.Event) {}

func waitFor(t *testing.T, cond func() bool, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("condition not met within timeout")
}

func runScheduler(t *testing.T, r *collector.Registry, store collector.CheckpointStore, opts ...collector.SchedulerOption) context.CancelFunc {
	t.Helper()
	s := collector.NewScheduler(noopEmitter{}, store, append([]collector.SchedulerOption{collector.WithStaggerWindow(0)}, opts...)...)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { _ = s.Run(ctx, r); close(done) }()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	return cancel
}

// --- tests ---

func TestScheduler_StatusTrackerRecordsOutcomes(t *testing.T) {
	tr := collector.NewStatusTracker()
	r := collector.NewRegistry()
	r.Register(snapFunc{name: "ok", def: time.Millisecond, fn: func(context.Context, telemetry.Emitter) error {
		return nil
	}}, time.Millisecond)
	r.Register(snapFunc{name: "bad", def: time.Millisecond, fn: func(context.Context, telemetry.Emitter) error {
		return errors.New("nope")
	}}, time.Millisecond)
	r.Register(snapFunc{name: "boom", def: time.Millisecond, fn: func(context.Context, telemetry.Emitter) error {
		panic("kaboom")
	}}, time.Millisecond)

	runScheduler(t, r, collector.NewMemoryStore(), collector.WithStatusTracker(tr))

	waitFor(t, func() bool {
		s := tr.Snapshot()
		return s["ok"].Runs > 0 && s["bad"].Runs > 0 && s["boom"].Runs > 0
	}, 2*time.Second)

	s := tr.Snapshot()
	if !s["ok"].LastSuccess {
		t.Errorf("ok.LastSuccess = false, want true")
	}
	if s["bad"].LastSuccess || s["bad"].LastError != "nope" {
		t.Errorf("bad = %+v, want failure with error %q", s["bad"], "nope")
	}
	if s["boom"].LastSuccess || !strings.Contains(s["boom"].LastError, "kaboom") {
		t.Errorf("boom = %+v, want panic error containing %q", s["boom"], "kaboom")
	}
}

func TestScheduler_StatusTrackerRecordsFeatureProbeError(t *testing.T) {
	// The independent feature probe must surface a failed check as a scheduler
	// failure instead of looking like a successful disabled-feature sample.
	tr := collector.NewStatusTracker()
	r := collector.NewRegistry()
	r.Register(flowlogs.NewFeatureProbe(func(context.Context) (bool, error) {
		return false, errors.New("feature check unavailable")
	}, time.Millisecond), time.Millisecond)

	runScheduler(t, r, collector.NewMemoryStore(), collector.WithStatusTracker(tr))
	waitFor(t, func() bool {
		s, ok := tr.Snapshot()["flowlogs-feature"]
		return ok && s.Runs > 0
	}, 2*time.Second)

	s := tr.Snapshot()["flowlogs-feature"]
	if s.LastSuccess || s.LastError != "feature check unavailable" {
		t.Fatalf("feature probe status = %+v, want failed original check error", s)
	}
}

func TestScheduler_RunsFirstTickPromptly(t *testing.T) {
	var calls atomic.Int64
	r := collector.NewRegistry()
	// A long interval: the first tick must NOT wait a full interval. With the
	// old "stagger, then block on the first ticker tick" loop, the first run
	// wouldn't happen for an hour — fresh data must land promptly at startup.
	r.Register(snapFunc{name: "slow", def: time.Hour, fn: func(context.Context, telemetry.Emitter) error {
		calls.Add(1)
		return nil
	}}, time.Hour)

	runScheduler(t, r, collector.NewMemoryStore())
	waitFor(t, func() bool { return calls.Load() > 0 }, 2*time.Second)
}

func TestScheduler_InvokesSnapshotCollector(t *testing.T) {
	var calls atomic.Int64
	r := collector.NewRegistry()
	r.Register(snapFunc{name: "snap", def: time.Millisecond, fn: func(context.Context, telemetry.Emitter) error {
		calls.Add(1)
		return nil
	}}, time.Millisecond)

	runScheduler(t, r, collector.NewMemoryStore())
	waitFor(t, func() bool { return calls.Load() > 0 }, 2*time.Second)
}

func TestScheduler_IsolatesPanickingCollector(t *testing.T) {
	var healthy atomic.Int64
	r := collector.NewRegistry()
	r.Register(snapFunc{name: "bad", def: time.Millisecond, fn: func(context.Context, telemetry.Emitter) error {
		panic("boom")
	}}, time.Millisecond)
	r.Register(snapFunc{name: "good", def: time.Millisecond, fn: func(context.Context, telemetry.Emitter) error {
		healthy.Add(1)
		return nil
	}}, time.Millisecond)

	runScheduler(t, r, collector.NewMemoryStore())
	// The healthy collector must keep ticking despite the other panicking.
	waitFor(t, func() bool { return healthy.Load() > 3 }, 2*time.Second)
}

func TestScheduler_WindowAdvancesCheckpointOnSuccess(t *testing.T) {
	now := time.Unix(2_000_000, 0).UTC()
	store := collector.NewMemoryStore()
	var calls atomic.Int64
	r := collector.NewRegistry()
	r.RegisterWindow(winFunc{name: "win", def: time.Millisecond, lag: time.Minute,
		fn: func(_ context.Context, from, to time.Time, _ telemetry.Emitter) (time.Time, error) {
			calls.Add(1)
			return to, nil
		}}, time.Millisecond, 5*time.Minute, time.Hour)

	runScheduler(t, r, store, collector.WithClock(func() time.Time { return now }))
	waitFor(t, func() bool {
		_, ok := store.Get("win")
		return ok
	}, 2*time.Second)

	got, _ := store.Get("win")
	if want := now.Add(-time.Minute); !got.Equal(want) {
		t.Fatalf("checkpoint = %v, want %v (to = now-lag)", got, want)
	}
}

func TestScheduler_NamespacesCheckpointKeys(t *testing.T) {
	now := time.Unix(2_000_000, 0).UTC()
	store := collector.NewMemoryStore()
	mk := func() *collector.Registry {
		r := collector.NewRegistry()
		r.RegisterWindow(winFunc{name: "auditlogs", def: time.Millisecond, lag: time.Minute,
			fn: func(_ context.Context, _, to time.Time, _ telemetry.Emitter) (time.Time, error) {
				return to, nil
			}}, time.Millisecond, 5*time.Minute, time.Hour)
		return r
	}
	clock := collector.WithClock(func() time.Time { return now })
	runScheduler(t, mk(), store, clock, collector.WithCheckpointNamespace("acme"))
	runScheduler(t, mk(), store, clock, collector.WithCheckpointNamespace("beta"))

	waitFor(t, func() bool {
		_, a := store.Get("acme/auditlogs")
		_, b := store.Get("beta/auditlogs")
		return a && b
	}, 2*time.Second)

	if _, ok := store.Get("auditlogs"); ok {
		t.Error("bare key auditlogs should not be set when a namespace is configured")
	}
}

func TestScheduler_WindowDoesNotAdvanceCheckpointOnError(t *testing.T) {
	now := time.Unix(2_000_000, 0).UTC()
	store := collector.NewMemoryStore()
	var calls atomic.Int64
	r := collector.NewRegistry()
	r.RegisterWindow(winFunc{name: "win", def: time.Millisecond, lag: time.Minute,
		fn: func(_ context.Context, from, to time.Time, _ telemetry.Emitter) (time.Time, error) {
			calls.Add(1)
			return time.Time{}, context.DeadlineExceeded
		}}, time.Millisecond, 5*time.Minute, time.Hour)

	runScheduler(t, r, store, collector.WithClock(func() time.Time { return now }))
	waitFor(t, func() bool { return calls.Load() > 2 }, 2*time.Second)

	if _, ok := store.Get("win"); ok {
		t.Fatal("checkpoint advanced despite collector error")
	}
}

// --- span test helpers ---

// fakeOK returns a SnapshotCollector that always succeeds, identified by name.
func fakeOK(name string) collector.SnapshotCollector {
	return snapFunc{name: name, def: time.Minute, fn: func(context.Context, telemetry.Emitter) error {
		return nil
	}}
}

// fakeErr returns a SnapshotCollector that always returns the given error.
func fakeErr(name string, err error) collector.SnapshotCollector {
	return snapFunc{name: name, def: time.Minute, fn: func(context.Context, telemetry.Emitter) error {
		return err
	}}
}

// spanNames extracts the Name() of each ended ReadOnlySpan for readable assertions.
func spanNames(spans []sdktrace.ReadOnlySpan) []string {
	names := make([]string, len(spans))
	for i, s := range spans {
		names[i] = s.Name()
	}
	return names
}

// TestRunTick_EmitsScrapeSpan verifies that a single runTick call emits exactly
// one root span named "scrape <collector>", and that a failing collector's span
// carries Error status.
func TestRunTick_EmitsScrapeSpan(t *testing.T) {
	t.Run("ok collector emits Unset-status span", func(t *testing.T) {
		sr := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
		t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

		s := collector.NewScheduler(noopEmitter{}, collector.NewMemoryStore(),
			collector.WithTracer(tp.Tracer("test")),
			collector.WithStaggerWindow(0),
			collector.WithSelfObs(false), // suppress metric emission; only span matters here
		)
		last := time.Now()
		s.RunTick(context.Background(),
			collector.Entry{Collector: fakeOK("dev"), Interval: time.Minute},
			&last)

		spans := sr.Ended()
		if len(spans) != 1 {
			t.Fatalf("got %d spans %v, want exactly 1", len(spans), spanNames(spans))
		}
		if got := spans[0].Name(); got != "scrape dev" {
			t.Errorf("span name = %q, want %q", got, "scrape dev")
		}
		// A successful run must not set Error status.
		if code := spans[0].Status().Code; code != codes.Unset {
			t.Errorf("ok run span status code = %v, want Unset", code)
		}
		// Confirm the span kind is Internal.
		if spans[0].SpanKind() != trace.SpanKindInternal {
			t.Errorf("span kind = %v, want Internal", spans[0].SpanKind())
		}
	})

	t.Run("failing collector marks span Error", func(t *testing.T) {
		sr := tracetest.NewSpanRecorder()
		tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
		t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

		boom := errors.New("api unavailable")
		s := collector.NewScheduler(noopEmitter{}, collector.NewMemoryStore(),
			collector.WithTracer(tp.Tracer("test")),
			collector.WithStaggerWindow(0),
			collector.WithSelfObs(false),
		)
		last := time.Now()
		s.RunTick(context.Background(),
			collector.Entry{Collector: fakeErr("keys", boom), Interval: time.Minute},
			&last)

		spans := sr.Ended()
		if len(spans) != 1 {
			t.Fatalf("got %d spans %v, want exactly 1", len(spans), spanNames(spans))
		}
		if got := spans[0].Name(); got != "scrape keys" {
			t.Errorf("span name = %q, want %q", got, "scrape keys")
		}
		// A failing collector must set Error status on the span.
		if code := spans[0].Status().Code; code != codes.Error {
			t.Errorf("span status code = %v, want Error", code)
		}
		if desc := spans[0].Status().Description; !strings.Contains(desc, "api unavailable") {
			t.Errorf("span status description = %q, want it to contain %q", desc, "api unavailable")
		}
	})
}

// --- shutdown-cancellation classification (#93) ---
//
// A collector tick that fails purely because the scheduler's own context was
// canceled (process shutdown) mid-run must NOT be recorded as a scrape
// failure: no scrape.* metrics, no StatusTracker entry, no "collector
// failed"/"window collector failed" WARN log. A genuine context.Canceled (or
// context.DeadlineExceeded) that happens while the scheduler's context is
// still live is unrelated to shutdown and must still count as a real failure.

// allScrapeMetricNames lists every metric emitScrapeMetrics can produce, used
// to assert none of them fired for a shutdown-canceled tick.
var allScrapeMetricNames = []string{
	collector.MetricScrapeDuration,
	collector.MetricScrapeSuccess,
	collector.MetricCollectorErrors,
	collector.MetricScrapeLastTimestamp,
	collector.MetricScrapeStaleness,
	collector.MetricScrapeBudget,
}

func TestRunTick_ShutdownCancellationOfSnapshotCollectorNotRecordedAsFailure(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	rec := telemetrytest.New()
	tracker := collector.NewStatusTracker()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	entry := collector.Entry{
		Collector: snapFunc{name: "shutdown", def: time.Minute, fn: func(ctx context.Context, _ telemetry.Emitter) error {
			close(started)
			<-ctx.Done() // block until the scheduler's own context is canceled mid-tick
			return fmt.Errorf("collect: %w", ctx.Err())
		}},
		Interval: time.Minute,
	}

	s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
		collector.WithStaggerWindow(0),
		collector.WithClock(func() time.Time { return now }),
		collector.WithStatusTracker(tracker),
		collector.WithLogger(logger))

	last := now
	done := make(chan struct{})
	go func() {
		s.RunTick(ctx, entry, &last)
		close(done)
	}()
	<-started
	cancel() // simulate shutdown while the collector is mid-run
	<-done

	for _, name := range allScrapeMetricNames {
		if pts := rec.MetricPoints(name); len(pts) != 0 {
			t.Errorf("shutdown-canceled tick emitted %s: %+v, want none", name, pts)
		}
	}
	if run, ok := tracker.Snapshot()["shutdown"]; ok || run.Runs != 0 {
		t.Errorf("StatusTracker recorded a run for a shutdown-canceled tick: ok=%v run=%+v", ok, run)
	}
	if strings.Contains(logBuf.String(), "collector failed") {
		t.Errorf("WARN log emitted for a shutdown-canceled tick: %s", logBuf.String())
	}
}

func TestRunTick_ShutdownCancellationOfWindowCollectorNotRecordedAsFailure(t *testing.T) {
	now := time.Unix(2_000_000, 0).UTC()
	rec := telemetrytest.New()
	tracker := collector.NewStatusTracker()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan struct{})
	entry := collector.Entry{
		Collector: winFunc{name: "winshutdown", def: time.Minute, lag: time.Minute,
			fn: func(ctx context.Context, _, _ time.Time, _ telemetry.Emitter) (time.Time, error) {
				close(started)
				<-ctx.Done()
				return time.Time{}, fmt.Errorf("collect window: %w", ctx.Err())
			}},
		Interval:        time.Minute,
		InitialLookback: 5 * time.Minute,
		MaxWindow:       time.Hour,
	}

	s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
		collector.WithStaggerWindow(0),
		collector.WithClock(func() time.Time { return now }),
		collector.WithStatusTracker(tracker),
		collector.WithLogger(logger))

	last := now
	done := make(chan struct{})
	go func() {
		s.RunTick(ctx, entry, &last)
		close(done)
	}()
	<-started
	cancel()
	<-done

	for _, name := range allScrapeMetricNames {
		if pts := rec.MetricPoints(name); len(pts) != 0 {
			t.Errorf("shutdown-canceled window tick emitted %s: %+v, want none", name, pts)
		}
	}
	if run, ok := tracker.Snapshot()["winshutdown"]; ok || run.Runs != 0 {
		t.Errorf("StatusTracker recorded a run for a shutdown-canceled window tick: ok=%v run=%+v", ok, run)
	}
	if strings.Contains(logBuf.String(), "window collector failed") {
		t.Errorf("WARN log emitted for a shutdown-canceled window tick: %s", logBuf.String())
	}
}

// TestRunTick_NonShutdownCancellationStillCountsAsFailure guards against an
// overly broad fix: a context.Canceled/DeadlineExceeded error that occurs
// while the scheduler's own context (ctx passed to RunTick) is still live —
// i.e. NOT caused by shutdown — must still be recorded as a genuine scrape
// failure (e.g. a collector's own internal timeout/cancellation).
func TestRunTick_NonShutdownCancellationStillCountsAsFailure(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()
	rec := telemetrytest.New()
	tracker := collector.NewStatusTracker()
	var logBuf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&logBuf, nil))

	entry := collector.Entry{
		Collector: snapFunc{name: "notshutdown", def: time.Minute, fn: func(context.Context, telemetry.Emitter) error {
			return fmt.Errorf("internal timeout: %w", context.DeadlineExceeded)
		}},
		Interval: time.Minute,
	}

	s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
		collector.WithStaggerWindow(0),
		collector.WithClock(func() time.Time { return now }),
		collector.WithStatusTracker(tracker),
		collector.WithLogger(logger))

	last := now
	// The scheduler's own context is NOT canceled: this is a live, ongoing run.
	s.RunTick(context.Background(), entry, &last)

	success, ok := findPoint(rec, collector.MetricScrapeSuccess, "notshutdown")
	if !ok || success.Value != 0 {
		t.Fatalf("success = %+v (ok=%v), want gauge value 0 for a genuine (non-shutdown) failure", success, ok)
	}
	errPt, ok := findPoint(rec, collector.MetricCollectorErrors, "notshutdown")
	if !ok {
		t.Fatalf("%s not emitted for a genuine (non-shutdown) failure", collector.MetricCollectorErrors)
	}
	if errPt.Attrs["error.type"] != "timeout" {
		t.Fatalf("error.type = %q, want \"timeout\"", errPt.Attrs["error.type"])
	}
	if run, ok := tracker.Snapshot()["notshutdown"]; !ok || run.Runs != 1 || run.LastSuccess {
		t.Fatalf("StatusTracker run = %+v (ok=%v), want a recorded failure", run, ok)
	}
	if !strings.Contains(logBuf.String(), "collector failed") {
		t.Errorf("expected a \"collector failed\" WARN log for a genuine (non-shutdown) failure, got: %s", logBuf.String())
	}
}

func TestRunTick_ShutdownErrorClassification(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()

	t.Run("AC1_mixed_joined_error_records_failure", func(t *testing.T) {
		realErr := errors.New("upstream 500")
		cases := []struct {
			name     string
			err      error
			deadline bool
			window   bool
			wantLog  string
		}{
			{
				name:    "joined_with_canceled",
				err:     errors.Join(realErr, context.Canceled),
				wantLog: "collector failed",
			},
			{
				name:    "wrapped_joined_with_canceled",
				err:     fmt.Errorf("wrap: %w", errors.Join(realErr, context.Canceled)),
				wantLog: "collector failed",
			},
			{
				// #1736: cancellation leaves must match ctx.Err() (context.Canceled),
				// because context.DeadlineExceeded on a canceled ctx is a real timeout.
				name: "nested_multi_leaf_joined",
				err: errors.Join(
					fmt.Errorf("inner: %w", realErr),
					fmt.Errorf("wrap: %w", errors.Join(context.Canceled, fmt.Errorf("nested: %w", context.Canceled))),
				),
				wantLog: "collector failed",
			},
			{
				name:    "multi_w_format",
				err:     fmt.Errorf("a: %w; b: %w", realErr, context.Canceled),
				wantLog: "collector failed",
			},
			{
				// #1736: test context.DeadlineExceeded shutdown filtering with a deadline ctx.
				name:     "joined_with_deadline_exceeded",
				err:      errors.Join(realErr, context.DeadlineExceeded),
				deadline: true,
				wantLog:  "collector failed",
			},
			{
				name:    "window_joined_with_canceled",
				err:     errors.Join(realErr, context.Canceled),
				window:  true,
				wantLog: "window collector failed",
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := telemetrytest.New()
				tracker := collector.NewStatusTracker()
				store := collector.NewMemoryStore()
				var logBuf bytes.Buffer
				logger := slog.New(slog.NewTextHandler(&logBuf, nil))

				var ctx context.Context
				var cancel context.CancelFunc
				var entry collector.Entry
				if tc.window {
					// runWindow returns ctx.Err() before calling CollectWindow if ctx is
					// already canceled, so cancel mid-CollectWindow instead.
					ctx, cancel = context.WithCancel(context.Background())
					defer cancel()
					entry = collector.Entry{
						Collector: winFunc{
							name: "mixedwin",
							def:  time.Minute,
							lag:  time.Minute,
							fn: func(context.Context, time.Time, time.Time, telemetry.Emitter) (time.Time, error) {
								cancel()
								return time.Time{}, tc.err
							},
						},
						Interval:        time.Minute,
						InitialLookback: 5 * time.Minute,
						MaxWindow:       time.Hour,
					}
				} else {
					if tc.deadline {
						ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
						defer cancel()
					} else {
						ctx, cancel = context.WithCancel(context.Background())
						cancel()
					}
					entry = collector.Entry{
						Collector: snapFunc{
							name: "mixedsnap",
							def:  time.Minute,
							fn: func(context.Context, telemetry.Emitter) error {
								return tc.err
							},
						},
						Interval: time.Minute,
					}
				}

				s := collector.NewScheduler(rec.Emitter(), store,
					collector.WithStaggerWindow(0),
					collector.WithClock(func() time.Time { return now }),
					collector.WithStatusTracker(tracker),
					collector.WithLogger(logger),
				)

				last := now
				s.RunTick(ctx, entry, &last)

				collName := entry.Collector.Name()
				success, ok := findPoint(rec, collector.MetricScrapeSuccess, collName)
				if !ok || success.Value != 0 {
					t.Fatalf("success = %+v (ok=%v), want gauge value 0", success, ok)
				}

				byType := map[string]float64{}
				var totalErrs float64
				for _, p := range rec.MetricPoints(collector.MetricCollectorErrors) {
					if p.Attrs["io.m7kni.exporter.collector.name"] == collName {
						byType[p.Attrs["error.type"]] += p.Value
						totalErrs += p.Value
					}
				}
				if totalErrs != 1 || byType["error"] != 1 {
					t.Fatalf("%s byType=%v total=%v, want error=1 and total=1 (cancellation leaves must add nothing)",
						collector.MetricCollectorErrors, byType, totalErrs)
				}

				run, ok := tracker.Snapshot()[collName]
				if !ok || run.Runs != 1 || run.LastSuccess || !strings.Contains(run.LastError, realErr.Error()) {
					t.Fatalf("StatusTracker = %+v (ok=%v), want 1 failed run containing %q", run, ok, realErr.Error())
				}

				if !strings.Contains(logBuf.String(), tc.wantLog) {
					t.Errorf("expected log containing %q, got: %s", tc.wantLog, logBuf.String())
				}

				if tc.window {
					if _, ok := store.Get(collName); ok {
						t.Errorf("checkpoint advanced despite failed window collect")
					}
				}
			})
		}
	})

	t.Run("AC2_pure_cancellation_skipped", func(t *testing.T) {
		cases := []struct {
			name     string
			err      error
			deadline bool
			window   bool
		}{
			{
				name: "bare_canceled",
				err:  context.Canceled,
			},
			{
				name:     "bare_deadline_exceeded",
				err:      context.DeadlineExceeded,
				deadline: true,
			},
			{
				name: "wrapped_canceled",
				err:  fmt.Errorf("collect: %w", context.Canceled),
			},
			{
				name:     "wrapped_deadline_exceeded",
				err:      fmt.Errorf("collect: %w", context.DeadlineExceeded),
				deadline: true,
			},
			{
				// #1736: pure cancellation leaves must match ctx.Err() (context.Canceled
				// for cancel ctx, context.DeadlineExceeded for deadline ctx).
				name: "joined_cancellations",
				err:  errors.Join(context.Canceled, fmt.Errorf("inner: %w", context.Canceled)),
			},
			{
				name:     "joined_deadlines",
				err:      errors.Join(context.DeadlineExceeded, fmt.Errorf("inner: %w", context.DeadlineExceeded)),
				deadline: true,
			},
			{
				name: "wrapped_nested_joined_cancellations",
				err:  fmt.Errorf("wrap: %w", errors.Join(context.Canceled, fmt.Errorf("inner: %w", context.Canceled))),
			},
			{
				name: "multi_w_cancellations",
				err:  fmt.Errorf("a: %w; b: %w", context.Canceled, fmt.Errorf("inner: %w", context.Canceled)),
			},
			{
				name:   "window_wrapped_joined_cancellations",
				err:    fmt.Errorf("wrap: %w", errors.Join(context.Canceled, fmt.Errorf("inner: %w", context.Canceled))),
				window: true,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := telemetrytest.New()
				tracker := collector.NewStatusTracker()
				var logBuf bytes.Buffer
				logger := slog.New(slog.NewTextHandler(&logBuf, nil))

				var ctx context.Context
				var cancel context.CancelFunc
				if tc.deadline {
					ctx, cancel = context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
					defer cancel()
				} else {
					ctx, cancel = context.WithCancel(context.Background())
					defer cancel()
				}

				var entry collector.Entry
				if tc.window {
					entry = collector.Entry{
						Collector: winFunc{
							name: "purewin",
							def:  time.Minute,
							lag:  time.Minute,
							fn: func(context.Context, time.Time, time.Time, telemetry.Emitter) (time.Time, error) {
								cancel()
								return time.Time{}, tc.err
							},
						},
						Interval:        time.Minute,
						InitialLookback: 5 * time.Minute,
						MaxWindow:       time.Hour,
					}
				} else {
					if !tc.deadline {
						cancel()
					}
					entry = collector.Entry{
						Collector: snapFunc{
							name: "puresnap",
							def:  time.Minute,
							fn: func(context.Context, telemetry.Emitter) error {
								return tc.err
							},
						},
						Interval: time.Minute,
					}
				}

				s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
					collector.WithStaggerWindow(0),
					collector.WithClock(func() time.Time { return now }),
					collector.WithStatusTracker(tracker),
					collector.WithLogger(logger),
				)

				last := now
				s.RunTick(ctx, entry, &last)

				for _, name := range append(append([]string(nil), allScrapeMetricNames...),
					collector.MetricCollectorDuration, collector.MetricCollectorLastSuccess) {
					if pts := rec.MetricPoints(name); len(pts) != 0 {
						t.Errorf("pure cancellation emitted %s: %+v, want none", name, pts)
					}
				}
				if run, ok := tracker.Snapshot()[entry.Collector.Name()]; ok || run.Runs != 0 {
					t.Errorf("StatusTracker recorded pure cancellation: ok=%v run=%+v", ok, run)
				}
				if strings.Contains(logBuf.String(), "failed") {
					t.Errorf("unexpected failure log for pure cancellation: %s", logBuf.String())
				}
			})
		}
	})

	t.Run("AC3_report_error_counted_on_pure_cancellation", func(t *testing.T) {
		cases := []struct {
			name               string
			reported           error
			returned           error
			cancelBeforeReport bool
			wantErrs           float64
			wantErrType        string
		}{
			{
				name:        "real_report_error_with_canceled_return",
				reported:    errors.New("subrequest failed"),
				returned:    context.Canceled,
				wantErrs:    1,
				wantErrType: "error",
			},
			{
				// #1736: cancel before ReportError so shutdown cancellation leaves are
				// filtered at report time (pre-shutdown ReportError preserves all errors),
				// and keep returned cancellation leaves matching ctx.Err().
				name:               "joined_report_error_with_wrapped_canceled_return",
				reported:           errors.Join(errors.New("subrequest failed"), context.Canceled),
				returned:           fmt.Errorf("wrap: %w", errors.Join(context.Canceled, fmt.Errorf("inner: %w", context.Canceled))),
				cancelBeforeReport: true,
				wantErrs:           1,
				wantErrType:        "error",
			},
			{
				// #1736: cancel before ReportError so shutdown cancellation is filtered
				// at report time without retroactively dropping pre-shutdown errors.
				name:               "pure_cancellation_report_error_skipped",
				reported:           context.Canceled,
				returned:           context.Canceled,
				cancelBeforeReport: true,
				wantErrs:           0,
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				rec := telemetrytest.New()
				tracker := collector.NewStatusTracker()
				var logBuf bytes.Buffer
				logger := slog.New(slog.NewTextHandler(&logBuf, nil))

				ctx, cancel := context.WithCancel(context.Background())
				defer cancel()
				entry := collector.Entry{
					Collector: snapFunc{
						name: "reportcancel",
						def:  time.Minute,
						fn: func(ctx context.Context, _ telemetry.Emitter) error {
							if tc.cancelBeforeReport {
								cancel()
							}
							collector.ReportError(ctx, tc.reported)
							if !tc.cancelBeforeReport {
								cancel()
							}
							return tc.returned
						},
					},
					Interval: time.Minute,
				}

				s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
					collector.WithStaggerWindow(0),
					collector.WithClock(func() time.Time { return now }),
					collector.WithStatusTracker(tracker),
					collector.WithLogger(logger),
				)

				last := now
				s.RunTick(ctx, entry, &last)

				var totalErrs float64
				byType := map[string]float64{}
				for _, p := range rec.MetricPoints(collector.MetricCollectorErrors) {
					if p.Attrs["io.m7kni.exporter.collector.name"] == "reportcancel" {
						byType[p.Attrs["error.type"]] += p.Value
						totalErrs += p.Value
					}
				}
				if totalErrs != tc.wantErrs {
					t.Fatalf("%s total=%v (byType=%v), want %v", collector.MetricCollectorErrors, totalErrs, byType, tc.wantErrs)
				}
				if tc.wantErrs > 0 && byType[tc.wantErrType] != tc.wantErrs {
					t.Fatalf("%s byType=%v, want %s=%v", collector.MetricCollectorErrors, byType, tc.wantErrType, tc.wantErrs)
				}

				for _, name := range []string{
					collector.MetricScrapeDuration,
					collector.MetricScrapeSuccess,
					collector.MetricScrapeLastTimestamp,
					collector.MetricScrapeStaleness,
					collector.MetricScrapeBudget,
					collector.MetricCollectorDuration,
					collector.MetricCollectorLastSuccess,
				} {
					if pts := rec.MetricPoints(name); len(pts) != 0 {
						t.Errorf("pure cancellation emitted %s: %+v, want none", name, pts)
					}
				}
				if run, ok := tracker.Snapshot()["reportcancel"]; ok || run.Runs != 0 {
					t.Errorf("StatusTracker recorded run on pure cancellation: ok=%v run=%+v", ok, run)
				}
				if strings.Contains(logBuf.String(), "collector failed") {
					t.Errorf("unexpected collector failed log: %s", logBuf.String())
				}
			})
		}
	})
}

// stepContext lets a test deterministically transition ctx.Err() from nil to a
// shutdown error mid-tick without relying on wall-clock timers.
type stepContext struct {
	context.Context
	mu   sync.Mutex
	err  error
	done chan struct{}
}

func newStepContext() *stepContext {
	return &stepContext{
		Context: context.Background(),
		done:    make(chan struct{}),
	}
}

func (c *stepContext) Done() <-chan struct{} { return c.done }

func (c *stepContext) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

func (c *stepContext) trigger(err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err == nil {
		c.err = err
		close(c.done)
	}
}

func TestRunTick_ShutdownTimeoutPreservation(t *testing.T) {
	now := time.Unix(1_700_000_000, 0).UTC()

	t.Run("report_timeout_before_cancel_with_canceled_return", func(t *testing.T) {
		rec := telemetrytest.New()
		tracker := collector.NewStatusTracker()
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, nil))

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		entry := collector.Entry{
			Collector: snapFunc{
				name: "timeoutbeforecancel",
				def:  time.Minute,
				fn: func(ctx context.Context, _ telemetry.Emitter) error {
					collector.ReportError(ctx, context.DeadlineExceeded)
					cancel()
					return context.Canceled
				},
			},
			Interval: time.Minute,
		}

		s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
			collector.WithStaggerWindow(0),
			collector.WithClock(func() time.Time { return now }),
			collector.WithStatusTracker(tracker),
			collector.WithLogger(logger),
		)

		last := now
		s.RunTick(ctx, entry, &last)

		byType := map[string]float64{}
		var totalErrs float64
		for _, p := range rec.MetricPoints(collector.MetricCollectorErrors) {
			if p.Attrs["io.m7kni.exporter.collector.name"] == "timeoutbeforecancel" {
				byType[p.Attrs["error.type"]] += p.Value
				totalErrs += p.Value
			}
		}
		if totalErrs != 1 || byType["timeout"] != 1 {
			t.Fatalf("%s byType=%v total=%v, want timeout=1 and total=1",
				collector.MetricCollectorErrors, byType, totalErrs)
		}
		for _, name := range []string{
			collector.MetricScrapeDuration,
			collector.MetricScrapeSuccess,
			collector.MetricScrapeLastTimestamp,
			collector.MetricScrapeStaleness,
			collector.MetricScrapeBudget,
			collector.MetricCollectorDuration,
			collector.MetricCollectorLastSuccess,
		} {
			if pts := rec.MetricPoints(name); len(pts) != 0 {
				t.Errorf("pure cancellation emitted %s: %+v, want none", name, pts)
			}
		}
		if run, ok := tracker.Snapshot()["timeoutbeforecancel"]; ok || run.Runs != 0 {
			t.Errorf("StatusTracker recorded run on pure cancellation: ok=%v run=%+v", ok, run)
		}
		if strings.Contains(logBuf.String(), "collector failed") {
			t.Errorf("unexpected collector failed log: %s", logBuf.String())
		}
	})

	t.Run("report_timeout_before_deadline_with_deadline_return", func(t *testing.T) {
		rec := telemetrytest.New()
		tracker := collector.NewStatusTracker()
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, nil))

		ctx := newStepContext()
		entry := collector.Entry{
			Collector: snapFunc{
				name: "timeoutbeforedeadline",
				def:  time.Minute,
				fn: func(runCtx context.Context, _ telemetry.Emitter) error {
					collector.ReportError(runCtx, context.DeadlineExceeded)
					ctx.trigger(context.DeadlineExceeded)
					return context.DeadlineExceeded
				},
			},
			Interval: time.Minute,
		}

		s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
			collector.WithStaggerWindow(0),
			collector.WithClock(func() time.Time { return now }),
			collector.WithStatusTracker(tracker),
			collector.WithLogger(logger),
		)

		last := now
		s.RunTick(ctx, entry, &last)

		byType := map[string]float64{}
		var totalErrs float64
		for _, p := range rec.MetricPoints(collector.MetricCollectorErrors) {
			if p.Attrs["io.m7kni.exporter.collector.name"] == "timeoutbeforedeadline" {
				byType[p.Attrs["error.type"]] += p.Value
				totalErrs += p.Value
			}
		}
		if totalErrs != 1 || byType["timeout"] != 1 {
			t.Fatalf("%s byType=%v total=%v, want timeout=1 and total=1",
				collector.MetricCollectorErrors, byType, totalErrs)
		}
	})

	t.Run("joined_timeout_and_canceled_return_on_cancel", func(t *testing.T) {
		rec := telemetrytest.New()
		tracker := collector.NewStatusTracker()
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, nil))

		ctx, cancel := context.WithCancel(context.Background())
		cancel()

		entry := collector.Entry{
			Collector: snapFunc{
				name: "joinedtimeoutcancel",
				def:  time.Minute,
				fn: func(context.Context, telemetry.Emitter) error {
					return errors.Join(context.DeadlineExceeded, context.Canceled)
				},
			},
			Interval: time.Minute,
		}

		s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
			collector.WithStaggerWindow(0),
			collector.WithClock(func() time.Time { return now }),
			collector.WithStatusTracker(tracker),
			collector.WithLogger(logger),
		)

		last := now
		s.RunTick(ctx, entry, &last)

		success, ok := findPoint(rec, collector.MetricScrapeSuccess, "joinedtimeoutcancel")
		if !ok || success.Value != 0 {
			t.Fatalf("success = %+v (ok=%v), want gauge value 0", success, ok)
		}
		durPt, ok := findPoint(rec, collector.MetricCollectorDuration, "joinedtimeoutcancel")
		if !ok || durPt.Attrs["error.type"] != "timeout" {
			t.Fatalf("%s = %+v (ok=%v), want error.type=\"timeout\"",
				collector.MetricCollectorDuration, durPt, ok)
		}
		byType := map[string]float64{}
		var totalErrs float64
		for _, p := range rec.MetricPoints(collector.MetricCollectorErrors) {
			if p.Attrs["io.m7kni.exporter.collector.name"] == "joinedtimeoutcancel" {
				byType[p.Attrs["error.type"]] += p.Value
				totalErrs += p.Value
			}
		}
		if totalErrs != 1 || byType["timeout"] != 1 {
			t.Fatalf("%s byType=%v total=%v, want timeout=1 and total=1",
				collector.MetricCollectorErrors, byType, totalErrs)
		}
		if run, ok := tracker.Snapshot()["joinedtimeoutcancel"]; !ok || run.Runs != 1 || run.LastSuccess {
			t.Fatalf("StatusTracker = %+v (ok=%v), want 1 failed run", run, ok)
		}
		if !strings.Contains(logBuf.String(), "collector failed") {
			t.Errorf("expected \"collector failed\" log, got: %s", logBuf.String())
		}
	})

	t.Run("report_joined_timeout_and_canceled_after_cancel", func(t *testing.T) {
		rec := telemetrytest.New()
		tracker := collector.NewStatusTracker()
		var logBuf bytes.Buffer
		logger := slog.New(slog.NewTextHandler(&logBuf, nil))

		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		entry := collector.Entry{
			Collector: snapFunc{
				name: "reportjoinedtimeout",
				def:  time.Minute,
				fn: func(ctx context.Context, _ telemetry.Emitter) error {
					cancel()
					collector.ReportError(ctx, errors.Join(context.DeadlineExceeded, context.Canceled))
					return context.Canceled
				},
			},
			Interval: time.Minute,
		}

		s := collector.NewScheduler(rec.Emitter(), collector.NewMemoryStore(),
			collector.WithStaggerWindow(0),
			collector.WithClock(func() time.Time { return now }),
			collector.WithStatusTracker(tracker),
			collector.WithLogger(logger),
		)

		last := now
		s.RunTick(ctx, entry, &last)

		byType := map[string]float64{}
		var totalErrs float64
		for _, p := range rec.MetricPoints(collector.MetricCollectorErrors) {
			if p.Attrs["io.m7kni.exporter.collector.name"] == "reportjoinedtimeout" {
				byType[p.Attrs["error.type"]] += p.Value
				totalErrs += p.Value
			}
		}
		if totalErrs != 1 || byType["timeout"] != 1 {
			t.Fatalf("%s byType=%v total=%v, want timeout=1 and total=1",
				collector.MetricCollectorErrors, byType, totalErrs)
		}
	})
}

// --- #376: bounded collector labels on continuous profiles ---

// profileLabelProbe is a collector that, from inside its own Collect, reports
// what the goroutine's pprof labelset actually contains. Reading the label off
// the goroutine profile (rather than only off the ctx) is what proves it reaches
// a PROFILE: pprof.Do sets both, and a ctx-only assertion would pass even if the
// goroutine label never got set.
type profileLabelProbe struct {
	name     string
	ctxLabel atomic.Pointer[string]
	inProf   atomic.Bool
	runs     atomic.Int64
}

func (p *profileLabelProbe) Name() string                   { return p.name }
func (p *profileLabelProbe) DefaultInterval() time.Duration { return time.Millisecond }

func (p *profileLabelProbe) Collect(ctx context.Context, _ telemetry.Emitter) error {
	if v, ok := pprof.Label(ctx, collector.PprofLabelCollector); ok {
		p.ctxLabel.Store(&v)
	}
	p.inProf.Store(goroutineProfileContains(labelMarker(collector.PprofLabelCollector, p.wantLabel())))
	p.runs.Add(1)
	return nil
}

// wantLabel is the label value the probe expects to find; it is the bounded form
// of its own name.
func (p *profileLabelProbe) wantLabel() string {
	if v := p.ctxLabel.Load(); v != nil {
		return *v
	}
	return p.name
}

// labelMarker renders a key/value the way the pprof proto's string table stores
// them, so a substring search over the decompressed profile is unambiguous.
func labelMarker(key, value string) []string { return []string{key, value} }

// goroutineProfileContains snapshots the live goroutine profile in proto form and
// reports whether every marker string appears in it. Goroutine labels are carried
// in the proto's string table, so a present marker means the label is attached to
// a sample in a real profile.
func goroutineProfileContains(markers []string) bool {
	var buf bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&buf, 0); err != nil {
		return false
	}
	zr, err := gzip.NewReader(bytes.NewReader(buf.Bytes()))
	if err != nil {
		return false
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return false
	}
	for _, m := range markers {
		if !bytes.Contains(raw, []byte(m)) {
			return false
		}
	}
	return true
}

// TestRunTick_CollectorLabelReachesProfile is #376's core acceptance check: a
// collector's work is attributable in a CPU/allocation profile, which previously
// it was not — the profile showed only shared framework frames.
//
// Tracing is deliberately NOT configured here. The labels must not depend on it:
// profiles are the cheap always-on signal and tracing is opt-in and sampled.
func TestRunTick_CollectorLabelReachesProfile(t *testing.T) {
	probe := &profileLabelProbe{name: "devices"}
	r := collector.NewRegistry()
	r.Register(probe, time.Millisecond)

	// No WithTracer: the scheduler falls back to its no-op tracer.
	runScheduler(t, r, collector.NewMemoryStore())
	waitFor(t, func() bool { return probe.runs.Load() > 0 }, 2*time.Second)

	got := probe.ctxLabel.Load()
	if got == nil {
		t.Fatalf("no %q label on the collector's context with tracing disabled", collector.PprofLabelCollector)
	}
	if *got != "devices" {
		t.Errorf("%s label = %q, want devices", collector.PprofLabelCollector, *got)
	}
	if !probe.inProf.Load() {
		t.Errorf("the %q=devices label did not appear in a live goroutine profile", collector.PprofLabelCollector)
	}
	// Negative control: the containment check must DISCRIMINATE. Without this, a
	// profile that happens to contain the marker as a symbol name — "collector" is
	// in this package's own import path — would make the assertion above pass
	// vacuously.
	if goroutineProfileContains(labelMarker(collector.PprofLabelCollector, "zznosuchcollector")) {
		t.Error("goroutineProfileContains matched a label value that was never set — the assertion above proves nothing")
	}
}

// TestRunTick_CollectorLabelWithTracingEnabled checks the label is present with
// tracing ON as well, so enabling tracing neither removes it nor is required for
// it. #370 (span profiles) may later attach its own labels — see the
// SPAN-PROFILE COORDINATION note in scheduler.go's runTick before adding any, so
// the collector dimension is not applied twice under two different keys.
func TestRunTick_CollectorLabelWithTracingEnabled(t *testing.T) {
	probe := &profileLabelProbe{name: "auditlogs"}
	r := collector.NewRegistry()
	r.Register(probe, time.Millisecond)

	exp := tracetest.NewInMemoryExporter()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exp))
	runScheduler(t, r, collector.NewMemoryStore(), collector.WithTracer(tp.Tracer("test")))
	waitFor(t, func() bool { return probe.runs.Load() > 0 }, 2*time.Second)

	got := probe.ctxLabel.Load()
	if got == nil || *got != "auditlogs" {
		t.Fatalf("label with tracing enabled = %v, want auditlogs", got)
	}
}

// TestRunTick_CollectorLabelIsBounded proves no device, node, flow, or address
// identifier can become a profile label. A pprof label is a permanent dimension
// on stored profiles, so an unbounded value here is the profiling equivalent of a
// cardinality explosion — and profiles are retained per label combination.
//
// The bound is enforced on the VALUE rather than trusted from the registration
// path, so it holds even for a collector name assembled at runtime.
func TestRunTick_CollectorLabelIsBounded(t *testing.T) {
	cases := []struct {
		name string
		want string
	}{
		{"devices", "devices"},
		{"node_metrics", "node_metrics"},
		{"flowlogs-feature", "other"},      // a hyphen is outside the bounded shape
		{"100.64.1.7", "other"},            // a tailnet address
		{"laptop.tailnet.ts.net", "other"}, // a MagicDNS name
		{"user@example.com", "other"},      // an identity
		{"nodeid-abc123XYZ", "other"},      // a node id
		{"", "other"},                      // nothing at all
		{strings.Repeat("a", 64), "other"}, // unbounded length
		{"Devices", "other"},               // not the lowercase identifier shape
	}
	for _, c := range cases {
		probe := &profileLabelProbe{name: c.name}
		r := collector.NewRegistry()
		r.Register(probe, time.Millisecond)
		runScheduler(t, r, collector.NewMemoryStore())
		waitFor(t, func() bool { return probe.runs.Load() > 0 }, 2*time.Second)

		got := probe.ctxLabel.Load()
		if got == nil {
			t.Errorf("collector %q: no label set at all", c.name)
			continue
		}
		if *got != c.want {
			t.Errorf("collector %q: label = %q, want %q", c.name, *got, c.want)
		}
	}
}

// TestRunTick_CollectorLabelSeriesGrowthIsBounded is the bounded-growth
// assertion: the distinct label set is a function of the number of COLLECTORS,
// never of the number of ticks. Repeated ticks must reuse label values, or stored
// profiles would fan out over time on a dimension that looks static.
func TestRunTick_CollectorLabelSeriesGrowthIsBounded(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]int{}
	names := []string{"devices", "users", "keys"}

	r := collector.NewRegistry()
	total := &atomic.Int64{}
	for _, n := range names {
		r.Register(snapFunc{name: n, def: time.Millisecond, fn: func(ctx context.Context, _ telemetry.Emitter) error {
			v, _ := pprof.Label(ctx, collector.PprofLabelCollector)
			mu.Lock()
			seen[v]++
			mu.Unlock()
			total.Add(1)
			return nil
		}}, time.Millisecond)
	}

	runScheduler(t, r, collector.NewMemoryStore())
	// Many ticks across all three collectors.
	waitFor(t, func() bool { return total.Load() >= 60 }, 5*time.Second)

	mu.Lock()
	defer mu.Unlock()
	if total.Load() < 60 {
		t.Fatalf("only %d ticks ran, need >=60 to make growth measurable", total.Load())
	}
	if len(seen) != len(names) {
		t.Fatalf("distinct label values = %d (%v) after %d ticks, want exactly %d — labels must not grow with ticks",
			len(seen), seen, total.Load(), len(names))
	}
	for _, n := range names {
		if seen[n] == 0 {
			t.Errorf("collector %q never appeared as a label value: %v", n, seen)
		}
	}
}

// Stale checkpoints must skip backend-rejected history before max-window chunking.
func TestScheduler_StaleCheckpointLogHorizon(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	floor := now.Add(-6 * 24 * time.Hour)
	store := collector.NewMemoryStore()
	if err := store.Set("auditlogs", now.Add(-10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rec := telemetrytest.New()
	var logs bytes.Buffer
	s := collector.NewScheduler(rec.Emitter(), store, collector.WithClock(func() time.Time { return now }), collector.WithLogger(slog.New(slog.NewTextHandler(&logs, nil))))
	c := winFunc{name: "auditlogs", fn: func(_ context.Context, from, to time.Time, e telemetry.Emitter) (time.Time, error) {
		if !from.Equal(floor) {
			t.Errorf("from=%v, want horizon %v", from, floor)
		}
		if !to.Equal(floor.Add(time.Hour)) {
			t.Errorf("to=%v, want first bounded catch-up chunk", to)
		}
		e.LogEvent(telemetry.Event{Name: "old", Timestamp: floor.Add(-time.Second)})
		e.LogEventCtx(context.Background(), telemetry.Event{Name: "boundary", Timestamp: floor})
		return to, nil
	}}
	entry := collector.Entry{Collector: c, InitialLookback: 5 * time.Minute, MaxWindow: time.Hour}
	var success time.Time
	s.RunTick(context.Background(), entry, &success)
	points := rec.MetricPoints(collector.MetricLogHorizonSkipped)
	if len(points) != 1 || points[0].Value != 4*24*60*60 || points[0].Attrs["io.m7kni.exporter.collector.name"] != "auditlogs" {
		t.Errorf("skipped span=%+v", points)
	}
	telemetrytest.AssertCatalogAttrs(t, rec, collector.Catalog(), nil)
	if got := len(rec.LogRecords()); got != 1 {
		t.Errorf("logs=%d, want only boundary record", got)
	}
	if got := strings.Count(logs.String(), "log catch-up horizon clamped"); got != 1 {
		t.Errorf("clamp WARN count=%d; %s", got, logs.String())
	}
}

type mutateThenFailStore struct{ collector.CheckpointStore }

func (s mutateThenFailStore) Set(key string, at time.Time) error {
	if err := s.CheckpointStore.Set(key, at); err != nil {
		return err
	}
	return errors.New("fixture persist failure")
}

func TestScheduler_HorizonSkipCountedWhenCheckpointMutatesBeforeFailure(t *testing.T) {
	now := time.Date(2026, 11, 1, 12, 0, 0, 0, time.UTC)
	memory := collector.NewMemoryStore()
	if err := memory.Set("auditlogs", now.Add(-10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	rec := telemetrytest.New()
	s := collector.NewScheduler(rec.Emitter(), mutateThenFailStore{memory}, collector.WithClock(func() time.Time { return now }), collector.WithLogger(slog.New(slog.NewTextHandler(io.Discard, nil))))
	c := winFunc{name: "auditlogs", fn: func(context.Context, time.Time, time.Time, telemetry.Emitter) (time.Time, error) {
		t.Fatal("fetch after failed checkpoint persistence")
		return time.Time{}, nil
	}}
	var success time.Time
	s.RunTick(context.Background(), collector.Entry{Collector: c, InitialLookback: time.Hour, MaxWindow: time.Hour}, &success)
	points := rec.MetricPoints(collector.MetricLogHorizonSkipped)
	if len(points) != 1 || points[0].Value != 4*24*60*60 {
		t.Fatalf("consumed history must be counted despite persistence failure: %+v", points)
	}
}
