package telemetry

import (
	"math"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/sdk/instrumentation"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/rknightion/tailscale2otel/v5/internal/metricdoc"
)

// HistogramDelta describes the observations since one source's previous
// scrape. Counts are disjoint, with a final bucket above the last bound.
type HistogramDelta struct {
	Name, Unit, Description string
	Attrs                   Attrs
	Start                   time.Time
	Bounds                  []float64
	Counts                  []uint64
	Sum                     float64
}

// HistogramSink accepts pre-aggregated distributions. The OTel API's Record
// accepts individual measurements only. Replaying bucket midpoints there
// would fabricate observations, extrema and sums.
type HistogramSink interface{ AddHistogram(HistogramDelta) bool }

type histogramStore struct {
	mu          sync.Mutex
	families    map[string]*histogramFamily
	limit, used int
	temporality metricdata.Temporality
}

type histogramFamily struct {
	unit, help string
	series     map[attribute.Distinct]*histogramSeries
}

type histogramSeries struct {
	total, interval metricdata.HistogramDataPoint[float64]
}

func (e *otelEmitter) AddHistogram(d HistogramDelta) bool {
	if e.classic == nil || len(d.Counts) != len(d.Bounds)+1 || len(d.Counts) > 256 ||
		math.IsNaN(d.Sum) || math.IsInf(d.Sum, 0) || len(d.Name) > 255 || len(d.Description) > 4096 || !utf8.ValidString(d.Description) {
		return false
	}
	attrs := Attrs(e.redactor.Merge(d.Attrs))
	// Clone the admitted strings to avoid retaining entire input lines.
	size := len(d.Name) + len(d.Description) + 32*len(d.Counts) + 512
	for k, v := range attrs {
		value, ok := v.(string)
		if !ok || !utf8.ValidString(value) || !utf8.ValidString(k) {
			return false
		}
		size += len(k) + len(value) + 128
	}
	kvs := e.buildAttrs(d.Name, attrs)
	for i, kv := range kvs {
		kvs[i] = attribute.String(strings.Clone(string(kv.Key)), strings.Clone(kv.Value.AsString()))
	}
	if !e.classic.record(d, attribute.NewSet(kvs...), size) {
		return false
	}
	if e.card != nil {
		resolved := make(Attrs, len(kvs))
		for _, kv := range kvs {
			resolved[string(kv.Key)] = kv.Value.AsInterface()
		}
		e.card.Observe(strings.Clone(d.Name), resolved)
	}
	e.emittedPoints.Add(1)
	return true
}

func (s *histogramStore) record(d HistogramDelta, attrs attribute.Set, size int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.families[d.Name]
	if f == nil {
		if s.used+size > 16<<20 {
			return false
		}
		if s.families == nil {
			s.families = make(map[string]*histogramFamily)
		}
		f = &histogramFamily{unit: d.Unit, help: strings.Clone(d.Description), series: make(map[attribute.Distinct]*histogramSeries)}
		s.families[strings.Clone(d.Name)] = f
	}
	key := attrs.Equivalent()
	p := f.series[key]
	if p == nil {
		if s.used+size > 16<<20 || s.limit > 0 && len(f.series) >= s.limit {
			return false
		}
		s.used += size
		p = &histogramSeries{}
		p.total = metricdata.HistogramDataPoint[float64]{Attributes: attrs, StartTime: d.Start, Bounds: slices.Clone(d.Bounds), BucketCounts: make([]uint64, len(d.Counts))}
		p.interval = p.total
		p.interval.BucketCounts = make([]uint64, len(d.Counts))
		f.series[key] = p
	}
	if !slices.Equal(p.total.Bounds, d.Bounds) || !canAdd(&p.total, d) || !canAdd(&p.interval, d) {
		return false
	}
	addBuckets(&p.total, d)
	if s.temporality == metricdata.DeltaTemporality {
		addBuckets(&p.interval, d)
	}
	return true
}

func canAdd(p *metricdata.HistogramDataPoint[float64], d HistogramDelta) bool {
	n := p.Count
	for _, c := range d.Counts {
		if math.MaxUint64-n < c {
			return false
		}
		n += c
	}
	return !math.IsInf(p.Sum+d.Sum, 0)
}

func addBuckets(p *metricdata.HistogramDataPoint[float64], d HistogramDelta) {
	p.Sum += d.Sum
	for i, n := range d.Counts {
		p.Count += n
		p.BucketCounts[i] += n
	}
}

// snapshot always returns independent bucket storage. Only the scheduled
// push path drains interval counts. A simultaneous Prometheus pull observes
// the cumulative view without changing it.
func (s *histogramStore) snapshot(temporality metricdata.Temporality) []metricdata.Metrics {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var out []metricdata.Metrics
	for name, f := range s.families {
		h := metricdata.Histogram[float64]{Temporality: temporality}
		for _, p := range f.series {
			point := p.total
			if temporality == metricdata.DeltaTemporality {
				point = p.interval
				p.interval.StartTime = now
				p.interval.Count, p.interval.Sum = 0, 0
				if point.Count == 0 {
					continue
				}
				p.interval.BucketCounts = make([]uint64, len(point.BucketCounts))
			} else {
				point.BucketCounts = slices.Clone(point.BucketCounts)
			}
			point.Time = now
			h.DataPoints = append(h.DataPoints, point)
		}
		if len(h.DataPoints) > 0 {
			out = append(out, metricdata.Metrics{Name: name, Unit: f.unit, Description: f.help, Data: h})
		}
	}
	return out
}

func (s *histogramStore) appendTo(data *metricdata.ResourceMetrics) {
	if metrics := s.snapshot(s.temporality); len(metrics) > 0 {
		data.ScopeMetrics = append(data.ScopeMetrics, metricdata.ScopeMetrics{Scope: instrumentation.Scope{Name: scopeName}, Metrics: metrics})
	}
}

// Describe is empty because target metric names are discovered dynamically.
func (*histogramStore) Describe(chan<- *prometheus.Desc) {}

func (s *histogramStore) Collect(ch chan<- prometheus.Metric) {
	for _, m := range s.snapshot(metricdata.CumulativeTemporality) {
		name := (metricdoc.Metric{Name: m.Name, Unit: m.Unit, Instrument: metricdoc.Histogram}).PromName()
		hist := m.Data.(metricdata.Histogram[float64])
		for _, p := range hist.DataPoints {
			labels := prometheus.Labels{}
			for _, kv := range p.Attributes.ToSlice() {
				labels[metricdoc.PromLabelName(string(kv.Key))] = kv.Value.AsString()
			}
			desc := prometheus.NewDesc(name, m.Description, nil, labels)
			buckets := make(map[float64]uint64, len(p.Bounds))
			var n uint64
			for i, b := range p.Bounds {
				n += p.BucketCounts[i]
				buckets[b] = n
			}
			metric, err := prometheus.NewConstHistogram(desc, p.Count, p.Sum, buckets)
			if err != nil {
				metric = prometheus.NewInvalidMetric(desc, err)
			}
			ch <- metric
		}
	}
}
