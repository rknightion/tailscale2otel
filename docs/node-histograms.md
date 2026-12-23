---
kind: guide
reader: operator
---

# Node histogram forwarding

Enable `collectors.node_metrics.native_histograms` to calculate quantiles
from classic Prometheus histograms scraped from nodes. Restart the exporter
after changing the setting. The input is a text histogram with a declared
`# TYPE`, ordered cumulative buckets ending at `+Inf`, a count and a sum.
The output is an OpenTelemetry histogram with explicit bounds. Prometheus
native histogram input is outside the scope of this option.

The default is `false`. That keeps the existing component counters, including
their `_total` suffixes on Prometheus. Enabling the setting changes the metric
type and query names. Update component selectors before switching. For a
source named `example_seconds`, a per-node 95th percentile query becomes

```promql
histogram_quantile(0.95,
  sum by (le, tailscale_node) (rate(example_seconds_bucket[5m]))
)
```

## Reading the result

The first scrape establishes a baseline. Later scrapes contribute exact
bucket increments and the corresponding sum. A decrease in any disjoint
bucket counts as a reset of the entire source distribution. A decreasing
sum alone can reflect negative observations. The exporter keeps independent
baselines before applying `drop_labels`, then merges compatible distributions
that share the same output labels. OTLP follows the selected metric
temporality. Pulling the Prometheus endpoint always gives cumulative counts
and leaves the OTLP interval intact.

Names ending in `_seconds`, `_milliseconds` and `_bytes` supply units `s`,
`ms` and `By`. Other units stay unspecified. Source histograms do not
supply exact minima, maxima or individual observations.

## Filtering and limits

Allow the base family name in `metric_allow`. Denying the family or any
component excludes the whole distribution. Summary forwarding is unchanged.
Use stable boundaries for every source contributing to a series. A malformed
distribution, incompatible boundaries or exhausted histogram storage marks
the target scrape as failed. Check the node exposition and narrow the allow
list. Restart after a deliberate change of bucket layout to clear old state.

The collector accepts up to 256 buckets including `+Inf`, with integer counts
below 2⁵³. Source baselines have a 10,000 series ceiling and a 16 MiB
accounting budget. The provider uses a separate 16 MiB accounting budget
and honours the configured per-metric series limit. These budgets track
estimated storage. Actual memory also includes Go runtime overhead.
