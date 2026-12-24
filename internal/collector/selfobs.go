package collector

import (
	"context"
	"errors"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	tsemconv "github.com/rknightion/tailscale2otel/v6/internal/telemetry/semconv"
)

// Per-collector self-observability metric names. Each carries the
// semconv.AttrCollector attribute identifying the collector that produced it,
// letting operators see scrape health per data source.
const (
	// MetricScrapeDuration is a gauge of the wall-clock seconds a collector run
	// took (the snapshot Collect or window CollectWindow call).
	MetricScrapeDuration = "tailscale2otel.scrape.duration"
	// MetricScrapeSuccess is a gauge that is 1 when the run completed without
	// error and 0 otherwise (including recovered panics).
	MetricScrapeSuccess = "tailscale2otel.scrape.success"
	// MetricCollectorErrors is the shared monotonic counter incremented for each
	// error a collector meets (each leaf of a returned error, a recovered panic,
	// or a non-fatal error reported via ReportError), carrying an "error.type"
	// attribute classifying the failure.
	MetricCollectorErrors = tsemconv.IoM7kniExporterCollectorErrorsName
	// MetricCollectorLastSuccess is the shared gauge of the unix time, in
	// seconds, of the last successful run. It has no series until the first
	// success.
	MetricCollectorLastSuccess = tsemconv.IoM7kniExporterCollectorLastSuccessTimestampName
	// MetricScrapeLastTimestamp is a gauge of the unix time, in seconds, at which
	// the most recent run finished.
	MetricScrapeLastTimestamp = "tailscale2otel.scrape.last_timestamp"
	// MetricScrapeStaleness is a gauge of the seconds elapsed since this
	// collector's last *successful* run. It counts up from process start until
	// the first success (so a collector that has never succeeded shows a growing,
	// alertable value rather than an absent series) and resets to ~0 on every
	// successful run. Explicit is friendlier than deriving freshness from
	// scrape.last_timestamp + scrape.success.
	MetricScrapeStaleness = "tailscale2otel.scrape.staleness"
	// MetricScrapeBudget is a gauge of the last run's duration as a fraction of
	// the collector's poll interval (duration ÷ interval). Values near or above
	// `1` mean a scrape is taking about as long as (or longer than) its interval
	// — little headroom, risk of overrun. The unit-`1` gauge normalizes to
	// tailscale2otel_scrape_budget_ratio under OTLP→Prometheus.
	MetricScrapeBudget = "tailscale2otel.scrape.budget"
	// MetricCollectorDuration is the shared explicit-bucket histogram of each
	// run's wall-clock duration, with error.type on failed runs. It is recorded
	// via HistogramCtx with the scrape's own span context still live, so the
	// SDK's trace-based exemplar filter attaches an exemplar pointing at the
	// scrape span (#369). MetricScrapeDuration remains the last-value gauge.
	MetricCollectorDuration = tsemconv.IoM7kniExporterCollectorDurationName
	// MetricCheckpointPersistErrors is a monotonic counter incremented when a
	// window collector's high-water mark fails to persist to the checkpoint
	// store (e.g. a disk error). The window itself succeeded, and both store
	// implementations advance their in-memory cursor before attempting the disk
	// write, so the next tick still polls the *next* window regardless of this
	// failure — the failed window is only re-polled after a process restart
	// (when the in-memory advance is lost and the store falls back to its last
	// successfully persisted value).
	MetricCheckpointPersistErrors = "tailscale2otel.checkpoint.persist.errors"
	// MetricCheckpointDiskSize is a gauge of the on-disk size of the checkpoint
	// file in bytes. It is emitted by RunCheckpointReporter.
	MetricCheckpointDiskSize = "tailscale2otel.checkpoint.disk.size"
	// MetricCheckpointPersistAge is a gauge of the seconds since the checkpoint
	// file was last successfully written (file mtime). It is emitted by
	// RunCheckpointReporter.
	MetricCheckpointPersistAge = "tailscale2otel.checkpoint.persist.age"
)

// error.type values for MetricCollectorErrors and MetricCollectorDuration.
const (
	scrapeErrorTimeout = "timeout"
	scrapeErrorPanic   = "panic"
	scrapeErrorGeneric = "error"
)

// scrapeDurationHistogramBoundsSeconds are the explicit bucket boundaries for
// MetricCollectorDuration. Bounds bind on first instrument creation, so
// this slice must be passed verbatim on every record (it is — only
// emitScrapeMetrics records it). Chosen to cover both a normal scrape (well
// under a second for most collectors) and an overrun one: the largest default
// collector poll interval in config/defaults.go is 600s (10 minutes, e.g.
// logstream/postureintegrations), so the top bucket reaches that far to make a
// scrape that is eating its whole interval visible rather than falling into a
// "+Inf" catch-all with no resolution.
var scrapeDurationHistogramBoundsSeconds = []float64{
	0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60, 120, 300, 600,
}

// scrapeResult captures the outcome of a single collector run for self-obs
// emission. A non-nil err marks a failure; panicked overrides err's
// classification with the "panic" error.type. nonFatalErrors holds errors the
// collector encountered and reported via ReportError without failing the run.
type scrapeResult struct {
	collector  string
	duration   time.Duration
	interval   time.Duration
	finishedAt time.Time
	// lastSuccess is the zero time until the collector first succeeds.
	lastSuccess    time.Time
	staleness      time.Duration
	err            error
	panicked       bool
	nonFatalErrors []error
}

// emitScrapeMetrics records the per-collector scrape metrics for one run using
// the given emitter. It always emits the gauges; the duration histogram carries
// error.type only when the whole run failed, while the errors counter records
// every fatal leaf error, panic, and non-fatal error reported during the run.
// ctx should still carry the scrape's span context (the caller records this
// AFTER ending the span, which is fine: exemplar attachment keys off the trace
// context captured in ctx, not span liveness) so the duration histogram's
// exemplar points at the right span.
func emitScrapeMetrics(ctx context.Context, e telemetry.Emitter, res scrapeResult) {
	attrs := telemetry.Attrs{semconv.AttrCollector: res.collector}

	e.Gauge(docScrapeDuration.Name, docScrapeDuration.Unit, docScrapeDuration.Description,
		res.duration.Seconds(), attrs)

	failed := res.err != nil || res.panicked
	success := 1.0
	durationAttrs := attrs
	if failed {
		success = 0
		durationAttrs = telemetry.Attrs{
			semconv.AttrCollector: res.collector,
			semconv.AttrErrorType: scrapeErrorTypeForRun(ctx, res.err, res.panicked),
		}
	}

	// Recorded WITH the scrape's span context, so the SDK's trace-based exemplar
	// filter attaches an exemplar pointing at the scrape span.
	e.HistogramCtx(ctx, docCollectorDuration.Name, docCollectorDuration.Unit,
		docCollectorDuration.Description, res.duration.Seconds(),
		scrapeDurationHistogramBoundsSeconds, durationAttrs)

	if !res.lastSuccess.IsZero() {
		e.Gauge(docCollectorLastSuccess.Name, docCollectorLastSuccess.Unit,
			docCollectorLastSuccess.Description, float64(res.lastSuccess.Unix()), attrs)
	}
	e.Gauge(docScrapeSuccess.Name, docScrapeSuccess.Unit, docScrapeSuccess.Description, success, attrs)

	e.Gauge(docScrapeLastTimestamp.Name, docScrapeLastTimestamp.Unit, docScrapeLastTimestamp.Description,
		float64(res.finishedAt.Unix()), attrs)

	e.Gauge(docScrapeStaleness.Name, docScrapeStaleness.Unit, docScrapeStaleness.Description,
		res.staleness.Seconds(), attrs)

	if res.interval > 0 { // guard: a zero/negative interval would make the ratio NaN (0/0) or Inf
		e.Gauge(docScrapeBudget.Name, docScrapeBudget.Unit, docScrapeBudget.Description,
			res.duration.Seconds()/res.interval.Seconds(), attrs)
	}

	errCounts := map[string]int{}
	switch {
	case res.panicked:
		errCounts[scrapeErrorPanic]++
	case res.err != nil:
		countLeafErrors(ctx, errCounts, res.err)
	}
	for _, nfErr := range res.nonFatalErrors {
		countUnfilteredLeafErrors(errCounts, nfErr)
	}
	emitCollectorErrorCounts(e, res.collector, errCounts)
}

func emitNonFatalCollectorErrors(e telemetry.Emitter, collectorName string, nonFatalErrors []error) {
	errCounts := map[string]int{}
	for _, nfErr := range nonFatalErrors {
		countUnfilteredLeafErrors(errCounts, nfErr)
	}
	emitCollectorErrorCounts(e, collectorName, errCounts)
}

func countLeafErrors(ctx context.Context, errCounts map[string]int, err error) {
	for _, leaf := range leafErrors(err) {
		if isShutdownCancellation(ctx, leaf) {
			continue
		}
		errCounts[scrapeErrorType(leaf, false)]++
	}
}

func countUnfilteredLeafErrors(errCounts map[string]int, err error) {
	for _, leaf := range leafErrors(err) {
		errCounts[scrapeErrorType(leaf, false)]++
	}
}

func emitCollectorErrorCounts(e telemetry.Emitter, collectorName string, errCounts map[string]int) {
	for _, errType := range [...]string{scrapeErrorPanic, scrapeErrorTimeout, scrapeErrorGeneric} {
		if n := errCounts[errType]; n > 0 {
			e.Counter(docCollectorErrors.Name, docCollectorErrors.Unit, docCollectorErrors.Description,
				float64(n), telemetry.Attrs{
					semconv.AttrCollector: collectorName,
					semconv.AttrErrorType: errType,
				})
		}
	}
}

// scrapeErrorTypeForRun classifies a run-level failure while ignoring shutdown
// cancellation leaves when the run also produced a real failure.
func scrapeErrorTypeForRun(ctx context.Context, err error, panicked bool) string {
	if panicked {
		return scrapeErrorPanic
	}
	if ctx != nil {
		if ctxErr := ctx.Err(); ctxErr != nil && !isShutdownCancellation(ctx, err) {
			for _, leaf := range leafErrors(err) {
				if !errors.Is(leaf, ctxErr) && scrapeErrorType(leaf, false) == scrapeErrorTimeout {
					return scrapeErrorTimeout
				}
			}
			return scrapeErrorGeneric
		}
	}
	return scrapeErrorType(err, false)
}

// leafErrors expands joined errors (via Unwrap() []error) into their leaf
// errors so each underlying failure is counted once.
func leafErrors(err error) []error {
	if err == nil {
		return nil
	}
	if multi, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, child := range multi.Unwrap() {
			if child != nil {
				out = append(out, leafErrors(child)...)
			}
		}
		if len(out) > 0 {
			return out
		}
		return []error{err}
	}
	if inner := errors.Unwrap(err); inner != nil {
		if leaves := leafErrors(inner); len(leaves) > 1 {
			return leaves
		}
	}
	return []error{err}
}

// EmitCheckpointPersistError records one MetricCheckpointPersistErrors increment
// for a collector whose checkpoint failed to persist, so a silently-failing
// checkpoint store (which stalls window progress on restart) is alertable.
func EmitCheckpointPersistError(e telemetry.Emitter, collectorName string) {
	e.Counter(docCheckpointPersistErrors.Name, docCheckpointPersistErrors.Unit,
		docCheckpointPersistErrors.Description, 1,
		telemetry.Attrs{semconv.AttrCollector: collectorName})
}

// scrapeErrorType classifies a failure for the "error.type" attribute:
// "panic" for a recovered panic, "timeout" for a deadline-exceeded or timeout
// error, and "error" otherwise.
func scrapeErrorType(err error, panicked bool) string {
	if panicked {
		return scrapeErrorPanic
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return scrapeErrorTimeout
	}
	var timeoutErr interface{ Timeout() bool }
	if errors.As(err, &timeoutErr) && timeoutErr.Timeout() {
		return scrapeErrorTimeout
	}
	return scrapeErrorGeneric
}
