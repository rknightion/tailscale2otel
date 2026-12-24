package collector

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"runtime/pprof"
	"sync"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
	tracenoop "go.opentelemetry.io/otel/trace/noop"

	"github.com/rknightion/tailscale2otel/v6/internal/jsonbudget"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	tsemconv "github.com/rknightion/tailscale2otel/v6/internal/telemetry/semconv"
)

// noopSchedulerTracer is the shared fallback for a nil Scheduler.tracer, so span
// creation in runTick never allocates a fresh no-op provider on every tick.
var noopSchedulerTracer = tracenoop.NewTracerProvider().Tracer("")

// PprofLabelCollector is the pprof label key naming which collector a profile
// sample belongs to (#376).
//
// Before this, a CPU or allocation profile of a running exporter showed only the
// shared framework frames — every collector polls through the same scheduler,
// emitter and HTTP client — so "which collector is burning the CPU" was
// unanswerable, most acutely in multi-tailnet mode where the same collector runs
// N times over.
//
// The key is the bare "collector" rather than semconv.AttrCollector
// ("io.m7kni.exporter.collector.name") on purpose: pprof labels are a separate namespace from
// OTEL attributes, Pyroscope surfaces them as its own label selectors, and the
// dotted form reads as a foreign key there. Exported so tests — and any future
// profile-labeling code — use one spelling.
const PprofLabelCollector = "collector"

// maxCollectorLabelLen bounds the label VALUE's length as part of the bounded
// shape below.
const maxCollectorLabelLen = 32

// boundedCollectorLabel maps a collector name onto the bounded label value set,
// collapsing anything outside it to "other".
//
// A pprof label is a permanent dimension on every stored profile, so an unbounded
// value here is the profiling equivalent of a metric-cardinality explosion — worse,
// because a profiles backend retains data per label combination and there is no
// series-count metric to notice it.
//
// The bound is enforced on the VALUE rather than trusted from the registration
// path. Registered collector names are a closed set today, but the guarantee that
// matters is that no device name, node id, tailnet address, user identity or flow
// endpoint can ever reach a profile label — and that must hold for a name
// assembled at runtime, not only for the names currently compiled in. The
// accepted shape (a short lowercase identifier) excludes all of those by
// construction: they carry dots, hyphens, `@`, uppercase, or length.
func boundedCollectorLabel(name string) string {
	if len(name) == 0 || len(name) > maxCollectorLabelLen {
		return collectorLabelOther
	}
	for i := range len(name) {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9', c == '_':
			if i == 0 { // must start with a letter
				return collectorLabelOther
			}
		default:
			return collectorLabelOther
		}
	}
	return name
}

// collectorLabelOther is the catch-all label value for a name outside the bounded
// shape. It is a real value rather than an omitted label so a profile is never
// silently unattributed.
const collectorLabelOther = "other"

// NOT EMITTED, deliberately: a tailnet/provider profile label.
//
// #376 raised it as optional, and in multi-tailnet mode "which TAILNET's devices
// collector is the expensive one" is a genuinely useful question — the scheduler
// already holds the value as s.namespace (the per-tailnet checkpoint namespace).
//
// It is withheld because a tailnet name is a customer/organization identifier, and
// the README's profiling section states plainly that profiles carry no Tailscale
// data. Adding it would make that claim false, so it has to be opt-in and
// pseudonymous rather than a default — which is a configuration decision, not one
// to make inside the scheduler.
//
// The key it would need is `profiling.pyroscope.tailnet_label`, an enum mirroring
// the existing pii_filter vocabulary: "off" (default, today's behavior), "hashed"
// (the same truncated SHA-256 treatment instanceID applies to a hostname when
// pii_filter.hostnames is false), and "name" (the raw tailnet, for an operator who
// owns every tailnet observed). Cardinality is bounded by the configured tailnet
// count either way, so only the disclosure question is at stake. When it lands, add
// it as a second pprof.Labels pair in runTick and update the README claim in the
// same commit.

// Scheduler runs each registered collector on its own goroutine and ticker,
// isolating failures so one collector cannot stop the others.
type windowLimit struct {
	span      time.Duration
	successes int
}

type Scheduler struct {
	windowLimitsMu sync.Mutex
	windowLimits   map[string]*windowLimit
	// succeededAt maps a collector name to the wall-clock time.Time of its last
	// successful run. A collector with no entry has never succeeded.
	succeededAt sync.Map
	emitter     telemetry.Emitter
	store       CheckpointStore
	now         func() time.Time
	// staggerWindow bounds the random startup delay applied to each collector's
	// first tick, to de-synchronize polls (see WithStaggerWindow). Zero disables it.
	staggerWindow   time.Duration
	logger          *slog.Logger
	selfObs         bool
	logMaxRecordAge time.Duration
	status          *StatusTracker // optional; records per-collector run outcomes for the status page
	tracer          trace.Tracer   // optional; emits one root span per scrape cycle
	// namespace, when non-empty, prefixes every checkpoint store key with
	// namespace+"/" so multiple schedulers (one per tailnet) sharing a
	// CheckpointStore don't collide. Empty keeps the bare collector name.
	namespace string
}

// SchedulerOption configures a Scheduler.
type SchedulerOption func(*Scheduler)

// WithStaggerWindow sets the upper bound on the random startup delay applied to
// each collector's first tick, used to de-synchronize collectors so they don't
// hit the Tailscale API in lock-step. The delay is an absolute duration,
// independent of the collector's Interval: the first tick always fires within
// this window (then every Interval thereafter). Zero makes every first tick
// fire immediately. Defaults to defaultStaggerWindow.
func WithStaggerWindow(d time.Duration) SchedulerOption {
	return func(s *Scheduler) { s.staggerWindow = d }
}

// WithLogMaxRecordAge bounds window catch-up; zero disables the horizon.
func WithLogMaxRecordAge(d time.Duration) SchedulerOption {
	return func(s *Scheduler) { s.logMaxRecordAge = d }
}

// WithClock overrides the time source (used in tests).
func WithClock(now func() time.Time) SchedulerOption { return func(s *Scheduler) { s.now = now } }

// WithLogger sets the logger used for collector errors.
func WithLogger(l *slog.Logger) SchedulerOption { return func(s *Scheduler) { s.logger = l } }

// WithSelfObs toggles per-collector self-observability scrape metrics
// (tailscale2otel.scrape.*). It defaults to enabled; passing false suppresses
// all scrape metric emission, leaving behavior identical to having no self-obs.
func WithSelfObs(enabled bool) SchedulerOption { return func(s *Scheduler) { s.selfObs = enabled } }

// WithStatusTracker records each collector's latest run outcome into t for
// in-process introspection (e.g. the admin status page). Recording happens on
// every tick regardless of WithSelfObs, so the status page works even when
// scrape metrics are suppressed.
func WithStatusTracker(t *StatusTracker) SchedulerOption { return func(s *Scheduler) { s.status = t } }

// WithTracer sets the tracer used to emit one root span per scrape cycle. A nil
// tracer (the default) disables span emission via a package-level no-op tracer,
// so callers and the tick path never need a nil check.
func WithTracer(tr trace.Tracer) SchedulerOption { return func(s *Scheduler) { s.tracer = tr } }

// WithCheckpointNamespace prefixes every checkpoint key with ns+"/" so multiple
// schedulers (one per tailnet) sharing a CheckpointStore don't collide. Empty
// (the default) keeps the bare collector name for single-tailnet continuity.
func WithCheckpointNamespace(ns string) SchedulerOption {
	return func(s *Scheduler) { s.namespace = ns }
}

// checkpointKey returns the store key for a collector, applying the optional
// tailnet namespace.
func (s *Scheduler) checkpointKey(name string) string {
	if s.namespace == "" {
		return name
	}
	return s.namespace + "/" + name
}

// NewScheduler returns a Scheduler that drives collectors with the given
// emitter and checkpoint store.
func NewScheduler(e telemetry.Emitter, store CheckpointStore, opts ...SchedulerOption) *Scheduler {
	s := &Scheduler{
		emitter:         e,
		store:           store,
		now:             time.Now,
		staggerWindow:   defaultStaggerWindow,
		logger:          slog.Default(),
		selfObs:         true,
		logMaxRecordAge: DefaultLogMaxRecordAge,
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// Run launches one goroutine per registered collector and blocks until ctx is
// canceled, then drains. Returns ctx.Err().
func (s *Scheduler) Run(ctx context.Context, r *Registry) error {
	var wg sync.WaitGroup
	for _, entry := range r.Entries() {
		wg.Add(1)
		go func(e Entry) {
			defer wg.Done()
			s.runLoop(ctx, e)
		}(entry)
	}
	wg.Wait()
	return ctx.Err()
}

// defaultStaggerWindow bounds the random startup delay applied to each
// collector's first tick. It de-synchronizes collectors (so they don't poll the
// Tailscale API in lock-step) without delaying the first poll by a fraction of a
// potentially long interval: a 600s collector still produces data within seconds
// of startup, not 10 minutes later.
const defaultStaggerWindow = 3 * time.Second

func (s *Scheduler) runLoop(ctx context.Context, e Entry) {
	// Baseline for scrape.staleness: until the first successful run, staleness
	// counts up from here (loop start), so a collector that never succeeds shows
	// a growing — and therefore alertable — value.
	lastSuccess := s.now()
	if d := s.initialDelay(); d > 0 {
		t := time.NewTimer(d)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
	// Run the first tick immediately after the stagger so fresh data lands
	// within seconds of startup rather than one full Interval later.
	select {
	case <-ctx.Done():
		return
	default:
	}
	s.runTick(ctx, e, &lastSuccess)
	ticker := time.NewTicker(e.Interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.runTick(ctx, e, &lastSuccess)
		}
	}
}

func (s *Scheduler) initialDelay() time.Duration {
	if s.staggerWindow <= 0 {
		return 0
	}
	return time.Duration(rand.Float64() * float64(s.staggerWindow)) //nolint:gosec // G404: scheduling jitter is not security-sensitive
}

type errorRecorderKey struct{}

type tickErrorRecorder struct {
	mu   sync.Mutex
	errs []error
}

func withErrorRecorder(ctx context.Context) (context.Context, *tickErrorRecorder) {
	rec := &tickErrorRecorder{}
	return context.WithValue(ctx, errorRecorderKey{}, rec), rec
}

func (r *tickErrorRecorder) snapshot() []error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.errs) == 0 {
		return nil
	}
	out := make([]error, len(r.errs))
	copy(out, r.errs)
	return out
}

// ReportError records a non-fatal error encountered by a collector during a
// scheduled tick so the scheduler increments io.m7kni.exporter.collector.errors
// with its error.type. Safe for concurrent calls; a no-op when err is nil or
// when called outside a scheduled tick.
//
// Errors reported before ctx is done (ctx.Err() == nil) are preserved so a
// subsequent shutdown cannot retroactively drop them. Once ctx is done, leaves
// matching ctx.Err() are filtered out (#1736).
func ReportError(ctx context.Context, err error) {
	if err == nil || ctx == nil {
		return
	}
	rec, _ := ctx.Value(errorRecorderKey{}).(*tickErrorRecorder)
	if rec == nil {
		return
	}
	ctxErr := ctx.Err()
	if ctxErr == nil {
		rec.mu.Lock()
		rec.errs = append(rec.errs, err)
		rec.mu.Unlock()
		return
	}
	var kept []error
	for _, leaf := range leafErrors(err) {
		if !errors.Is(leaf, ctxErr) {
			kept = append(kept, leaf)
		}
	}
	if len(kept) == 0 {
		return
	}
	rec.mu.Lock()
	rec.errs = append(rec.errs, kept...)
	rec.mu.Unlock()
}

// isShutdownCancellation reports whether err represents a collector run being
// interrupted purely by ctx's own cancellation (e.g. process shutdown) rather
// than a genuine collection failure. It requires BOTH that ctx itself is done
// — so an unrelated, request-scoped cancellation/timeout elsewhere is never
// misclassified — and that every leaf error in err matches ctx.Err() (so a
// per-request context.DeadlineExceeded during a context.Canceled shutdown is
// not treated as shutdown cancellation). Mixed trees (such as a real error
// joined with context.Canceled) count as real failures (#93, #1728, #1736).
func isShutdownCancellation(ctx context.Context, err error) bool {
	if err == nil || ctx == nil {
		return false
	}
	ctxErr := ctx.Err()
	if ctxErr == nil {
		return false
	}
	leaves := leafErrors(err)
	if len(leaves) == 0 {
		return false
	}
	for _, leaf := range leaves {
		if !errors.Is(leaf, ctxErr) {
			return false
		}
	}
	return true
}

// runTick executes one collection, recovering from panics so a single bad
// collector run never crashes the scheduler. The whole run is timed and, when
// self-obs is enabled, the per-collector scrape.* metrics are emitted — even on
// the panic-recovery path, which records success=0 plus an errors{panic} count.
// A run interrupted purely by shutdown cancellation (see isShutdownCancellation)
// is treated as neither success nor failure: it is skipped entirely from
// scrape.* metrics, the StatusTracker, and WARN logging, so a routine shutdown
// never leaves behind a false "collector failed" final sample (#93).
func (s *Scheduler) runTick(ctx context.Context, e Entry, lastSuccess *time.Time) {
	started := time.Now()  // monotonic: used for duration only
	startedWall := s.now() // wall-clock: for the status page's LastStarted

	// Start a root span for this scrape cycle. API child spans (added in Phase 3)
	// nest under this automatically because the span-bearing ctx is threaded down
	// through Collect / runWindow → tsapi. When tracing is disabled, tr resolves
	// to the package-level no-op tracer — zero allocation cost per tick.
	tr := s.tracer
	if tr == nil {
		tr = noopSchedulerTracer
	}
	// The span class is declared at Start so the head sampler can see it: the SDK
	// passes Start-time attributes into ShouldSample, which is what lets scrape
	// spans carry a different ratio from high-rate receiver traffic (#372).
	ctx, span := tr.Start(ctx, tsemconv.SpanScrapeSpan+" "+e.Collector.Name(),
		trace.WithSpanKind(trace.SpanKindInternal),
		trace.WithAttributes(
			attribute.String(semconv.AttrCollector, e.Collector.Name()),
			telemetry.SpanClassKey.String(telemetry.SpanClassScrape),
		))
	ctx, errRec := withErrorRecorder(ctx)

	var runErr error
	panicked := false
	var panicVal any
	defer func() {
		if r := recover(); r != nil {
			panicked = true
			panicVal = r
			s.logger.Error("collector panicked", "collector", e.Collector.Name(), "panic", r)
		}
		// Finalize the scrape span before emitting metrics so the span is ended
		// (and therefore visible to any span processor) prior to the scrape metrics.
		//
		// Both branches also stamp the BOUNDED failure class (#473). The status
		// description below is free text — a collector error string or a recovered
		// panic value — so internal/telemetry's PII span exporter replaces it
		// wholesale once free_text_details is disabled. error.type is the same
		// three-value enum the collector errors counter carries (panic|timeout|error),
		// so a redacted span still says WHAT KIND of failure this was. It is set
		// only on failure, keeping "attribute present" equivalent to "this scrape
		// failed", and its value set is closed — no cardinality risk on the span or
		// on any series a metrics-generator derives from it.
		switch {
		case panicked:
			span.SetAttributes(attribute.String(semconv.AttrErrorType, scrapeErrorType(nil, true)))
			// Record the panic as an exception event too, so the panic text lands on
			// the governed free-text surface (exception.message) rather than living
			// only in the ungoverned status description.
			span.RecordError(fmt.Errorf("panic: %v", panicVal))
			span.SetStatus(codes.Error, fmt.Sprintf("panic: %v", panicVal))
		case runErr != nil:
			span.SetAttributes(attribute.String(semconv.AttrErrorType, scrapeErrorTypeForRun(ctx, runErr, false)))
			span.RecordError(runErr)
			span.SetStatus(codes.Error, runErr.Error())
		}
		span.End()

		var nonFatal []error
		if s.selfObs {
			nonFatal = errRec.snapshot()
		}

		if !panicked && isShutdownCancellation(ctx, runErr) {
			// Shutdown, not a real failure: skip scrape metrics, status
			// tracking, and WARN logging entirely (the tracing span above is
			// still recorded, since that's a per-run trace rather than a
			// persisted last-sample metric). Any non-fatal real errors reported
			// via ReportError before cancellation are still counted.
			if len(nonFatal) > 0 {
				emitNonFatalCollectorErrors(s.emitter, e.Collector.Name(), nonFatal)
			}
			return
		}

		duration := time.Since(started)
		finishedWall := s.now()
		failed := panicked || runErr != nil
		if !failed {
			*lastSuccess = finishedWall
			s.succeededAt.Store(e.Collector.Name(), finishedWall)
		}
		staleness := finishedWall.Sub(*lastSuccess)
		if staleness < 0 { // guard a backward wall-clock jump (NTP)
			staleness = 0
		}
		if s.selfObs {
			var succeeded time.Time
			if v, ok := s.succeededAt.Load(e.Collector.Name()); ok {
				succeeded, _ = v.(time.Time)
			}
			emitScrapeMetrics(ctx, s.emitter, scrapeResult{
				collector:      e.Collector.Name(),
				duration:       duration,
				interval:       e.Interval,
				finishedAt:     finishedWall,
				lastSuccess:    succeeded,
				staleness:      staleness,
				err:            runErr,
				panicked:       panicked,
				nonFatalErrors: nonFatal,
			})
		}
		if s.status != nil {
			errStr := ""
			switch {
			case panicked:
				errStr = fmt.Sprintf("panic: %v", panicVal)
			case runErr != nil:
				errStr = runErr.Error()
			}
			s.status.record(e.Collector.Name(), startedWall, finishedWall, duration, errStr)
		}
	}()

	// Attach the bounded collector label to the goroutine for the duration of the
	// collection, so continuous CPU/allocation profiles can attribute work to a
	// collector instead of showing only shared framework frames (#376).
	//
	// Deliberately independent of tracing: the span above is opt-in and sampled,
	// while profiles are the always-on signal, so the label must not be reachable
	// only when a tracer is configured. It wraps just the collection — the deferred
	// metric/status bookkeeping outside it is not where the CPU goes, and keeping it
	// out means the label describes collector work and nothing else.
	//
	// SPAN-PROFILE COORDINATION (#370): if span profiles are added, pyroscope-go's
	// otelpyroscope tracer wrapper attaches its OWN goroutine labels
	// (span_id/span_name, and a profile_id on the span). Those are span identity;
	// this is the collector dimension. DO NOT add a second collector-valued label
	// there — it would double-label every sample under two keys and split the
	// profile aggregation. If #370 needs the collector name in span-profile terms,
	// read this key rather than adding another.
	label := pprof.Labels(PprofLabelCollector, boundedCollectorLabel(e.Collector.Name()))
	pprof.Do(ctx, label, func(ctx context.Context) {
		switch c := e.Collector.(type) {
		case WindowCollector:
			runErr = s.runWindow(ctx, c, e)
		case SnapshotCollector:
			runErr = c.Collect(ctx, s.emitter)
			if runErr != nil && !isShutdownCancellation(ctx, runErr) {
				s.logger.Warn("collector failed", "collector", c.Name(), "error", runErr)
			}
		default:
			// Defensive-only: Register requires SnapshotCollector and RegisterWindow
			// requires WindowCollector, both compile-time (#58), so a registered
			// collector always matches a case above. This branch can only be reached by
			// a future code path that appends to Registry.entries directly.
			s.logger.Warn("collector implements neither SnapshotCollector nor WindowCollector",
				"collector", c.Name())
		}
	})
}

// runWindow polls a window collector's next [from, to] range and advances the
// checkpoint on success. It returns the collector's error (nil on success or
// when there is no new window to poll) so the caller can record scrape metrics.
func (s *Scheduler) runWindow(ctx context.Context, c WindowCollector, e Entry) error {
	for range 8 {
		if err := ctx.Err(); err != nil {
			return err
		}
		more, err := s.runWindowLimited(ctx, c, e)
		if err != nil || !more {
			return err
		}
	}
	return nil
}

func (s *Scheduler) runWindowLimited(ctx context.Context, c WindowCollector, e Entry) (bool, error) {
	last, hasLast := s.store.Get(s.checkpointKey(c.Name()))
	now := s.now()
	start := last
	if !hasLast {
		start = now.Add(-c.Lag()).Add(-e.InitialLookback)
	}
	floor := ClampLogStart(start, now, s.logMaxRecordAge)
	if floor.After(start) {
		// The skipped interval is intentionally consumed, even if the fetch fails.
		err := s.store.Set(s.checkpointKey(c.Name()), floor)
		// Built-in durable stores mutate memory before attempting persistence.
		// Account for consumed history even when that durable write fails.
		consumed, present := s.store.Get(s.checkpointKey(c.Name()))
		if err == nil || (present && !consumed.Before(floor)) {
			ReportLogHorizonSkip(s.emitter, s.logger, c.Name(), start, floor, s.selfObs)
		}
		if err != nil {
			s.logger.Warn("checkpoint persist failed", "collector", c.Name(), "error", err)
			if s.selfObs {
				EmitCheckpointPersistError(s.emitter, c.Name())
			}
			return false, err
		}
		last, hasLast = floor, true
	}
	from, to, ok := nextWindow(last, hasLast, now, c.Lag(), e.InitialLookback, e.MaxWindow, s.logMaxRecordAge)
	if !ok {
		return false, nil
	}
	replaying := false
	if rc, ok := c.(ReplayWindowCollector); ok && hasLast {
		if overlap := rc.ReplayOverlap(); overlap > 0 {
			from = from.Add(-overlap)
			replaying = true
		}
	}
	from = ClampLogStart(from, now, s.logMaxRecordAge)
	originalTo := to
	key := s.checkpointKey(c.Name())
	s.windowLimitsMu.Lock()
	span := time.Duration(0)
	if limit := s.windowLimits[key]; limit != nil {
		span = limit.span
	}
	s.windowLimitsMu.Unlock()
	if span > 0 {
		// Prioritize forward progress over overlap while responses exceed the budget.
		if replaying {
			from = ClampLogStart(last, now, s.logMaxRecordAge)
			replaying = false
		}
		if to.Sub(from) > span {
			to = from.Add(span)
		}
	}
	hwm, err := c.CollectWindow(ctx, from, to, LogHorizonEmitter(s.emitter, s.now, s.logMaxRecordAge))
	if err != nil {
		if errors.Is(err, jsonbudget.ErrTooLarge) {
			requested := to.Sub(from)
			next := max(requested/2, 10*time.Second)
			s.windowLimitsMu.Lock()
			if s.windowLimits == nil {
				s.windowLimits = make(map[string]*windowLimit)
			}
			s.windowLimits[key] = &windowLimit{span: next}
			s.windowLimitsMu.Unlock()
			message := "response exceeds tailscale.max_log_response_bytes; shrinking poll window"
			if requested <= 10*time.Second {
				message = "cannot fit floor poll window in tailscale.max_log_response_bytes; use stream or object-store source"
			}
			s.logger.Warn(message, "collector", c.Name(), "attempted_window", requested, "next_window", next)
		} else {
			s.windowLimitsMu.Lock()
			if limit := s.windowLimits[key]; limit != nil {
				limit.successes = 0
			}
			s.windowLimitsMu.Unlock()
		}
		// Do not advance the checkpoint: the next tick retries the same window
		// (at-least-once, no gaps).
		if !isShutdownCancellation(ctx, err) {
			s.logger.Warn("window collector failed", "collector", c.Name(), "error", err)
		}
		return false, err
	}
	if replaying {
		// The request intentionally started before the durable cursor, but a
		// successful replay consumed the whole forward window through to. Never
		// persist a rewound collector return or the next tick would move backward.
		hwm = to
	} else if hwm.IsZero() {
		hwm = to
	}
	if span > 0 && hasLast && hwm.Before(last) {
		hwm = last
	}
	if err := s.store.Set(s.checkpointKey(c.Name()), hwm); err != nil {
		s.logger.Warn("checkpoint persist failed", "collector", c.Name(), "error", err)
		if s.selfObs {
			EmitCheckpointPersistError(s.emitter, c.Name())
		}
		// A rejected store may retain its old cursor; repeating immediately would
		// emit the same successful fetch again within this tick.
		s.windowLimitsMu.Lock()
		if limit := s.windowLimits[key]; limit != nil {
			limit.successes = 0
		}
		s.windowLimitsMu.Unlock()
		return false, nil
	}
	if span > 0 {
		maximum := e.MaxWindow
		if rc, ok := c.(ReplayWindowCollector); ok {
			maximum += rc.ReplayOverlap()
		}
		s.windowLimitsMu.Lock()
		if limit := s.windowLimits[key]; limit != nil {
			limit.successes++
			if limit.successes >= 10 {
				limit.span *= 2
				limit.successes = 0
				if maximum > 0 && limit.span >= maximum {
					delete(s.windowLimits, key)
				}
			}
		}
		s.windowLimitsMu.Unlock()
	}
	return span > 0 && to.Before(originalTo) && hwm.After(from), nil
}
