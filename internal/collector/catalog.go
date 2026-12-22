package collector

import (
	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
	tsemconv "github.com/rknightion/tailscale2otel/v5/internal/telemetry/semconv"
)

// Catalog declarations are the SINGLE SOURCE OF TRUTH for the scheduler's
// per-collector scrape.* self-observability metric documentation. The emit
// sites (selfobs.go) reference these descriptors so the unit/description cannot
// drift from what is documented; the doc generator (tools/metricscatalog, via
// internal/catalog) renders them into docs/metrics.md, and catalog_test.go
// asserts what emitScrapeMetrics emits matches these declarations.
//
// These share the cross-cutting "Self-observability" doc section with the
// telemetry build/export metrics, the app api.*/up metrics, and the devices
// enrich.cache_* metrics.
const groupSelfObs = "Self-observability"

// MetricLogHorizonSkipped is the intentionally skipped catch-up span, in seconds.
const MetricLogHorizonSkipped = "tailscale2otel.log.catchup.skipped"

var (
	docLogHorizonSkipped = metricdoc.Metric{
		Name: MetricLogHorizonSkipped, Unit: semconv.UnitSeconds, Instrument: metricdoc.Counter,
		Description: "Catch-up time span intentionally skipped because it predates delivery.log_max_record_age, by collector.",
		Attributes:  []string{semconv.AttrCollector}, Group: groupSelfObs,
	}
	docScrapeDuration = metricdoc.Metric{
		Name:        MetricScrapeDuration,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Gauge,
		Description: "Wall-clock duration of the last scrape, per collector.",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
	}
	docScrapeSuccess = metricdoc.Metric{
		Name:        MetricScrapeSuccess,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "`1` if the last scrape for that collector succeeded, else `0`.",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
	}
	docCollectorErrors = metricdoc.Metric{
		Name:        MetricCollectorErrors,
		Unit:        tsemconv.IoM7kniExporterCollectorErrorsUnit,
		Instrument:  metricdoc.Counter,
		Description: "Errors a collector met, by collector and error class.",
		Attributes:  []string{semconv.AttrCollector, semconv.AttrErrorType},
		Group:       groupSelfObs,
	}
	docCollectorLastSuccess = metricdoc.Metric{
		Name:        MetricCollectorLastSuccess,
		Unit:        tsemconv.IoM7kniExporterCollectorLastSuccessTimestampUnit,
		Instrument:  metricdoc.Gauge,
		Description: "Unix timestamp of the collector's last successful run; absent until the first success.",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
		TimeSource:  metricdoc.TimestampProcessLocal,
	}
	docScrapeLastTimestamp = metricdoc.Metric{
		Name:        MetricScrapeLastTimestamp,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Gauge,
		Description: "Unix timestamp the last scrape *finished* (success **or** failure); pair with `scrape.success` to detect last-success staleness.",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
		TimeSource:  metricdoc.TimestampProcessLocal,
	}
	docScrapeStaleness = metricdoc.Metric{
		Name:        MetricScrapeStaleness,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Gauge,
		Description: "Seconds since this collector's last successful scrape (counts up from process start until the first success); pair with `scrape.success` for freshness alerting.",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
	}
	docScrapeBudget = metricdoc.Metric{
		Name:        MetricScrapeBudget,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Gauge,
		Description: "Last scrape duration as a fraction of the collector's poll interval (duration ÷ interval); values near or above `1` mean the scrape risks overrunning its interval.",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
	}
	docCollectorDuration = metricdoc.Metric{
		Name:        MetricCollectorDuration,
		Unit:        tsemconv.IoM7kniExporterCollectorDurationUnit,
		Instrument:  metricdoc.Histogram,
		Description: "Distribution of collection wall-clock durations, per collector, with error.type on failed runs; recorded with the scrape span so exemplars link a bucket back to the trace.",
		Attributes:  []string{semconv.AttrCollector, semconv.AttrErrorType},
		Group:       groupSelfObs,
	}
	docCheckpointPersistErrors = metricdoc.Metric{
		Name:        MetricCheckpointPersistErrors,
		Unit:        semconv.UnitDimensionless,
		Instrument:  metricdoc.Counter,
		Description: "Count of checkpoint-persistence failures, by collector (the window succeeded but its high-water mark could not be saved).",
		Attributes:  []string{semconv.AttrCollector},
		Group:       groupSelfObs,
	}
	docCheckpointDiskSize = metricdoc.Metric{
		Name:        MetricCheckpointDiskSize,
		Unit:        semconv.UnitBytes,
		Instrument:  metricdoc.Gauge,
		Description: "On-disk size of the checkpoint file in bytes.",
		Group:       groupSelfObs,
	}
	docCheckpointPersistAge = metricdoc.Metric{
		Name:        MetricCheckpointPersistAge,
		Unit:        semconv.UnitSeconds,
		Instrument:  metricdoc.Gauge,
		Description: "Seconds since the checkpoint file was last successfully written (file mtime).",
		Group:       groupSelfObs,
	}
)

// Catalog returns the self-observability metrics this package emits, for the doc
// generator.
func Catalog() []metricdoc.Metric {
	return []metricdoc.Metric{docLogHorizonSkipped, docScrapeDuration, docScrapeSuccess, docCollectorErrors, docCollectorLastSuccess, docScrapeLastTimestamp, docScrapeStaleness, docScrapeBudget, docCollectorDuration, docCheckpointPersistErrors, docCheckpointDiskSize, docCheckpointPersistAge}
}

// LogCatalog returns the log events this package emits (none).
func LogCatalog() []metricdoc.LogEvent {
	return nil
}
