package telemetry

import (
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
	tsemconv "github.com/rknightion/tailscale2otel/v5/internal/telemetry/semconv"
)

// Self-cardinality metric names. The tracker never measures any metric in the
// tailscale2otel.series.* family — both to avoid measuring itself and to break
// the Report -> Gauge -> Observe recursion (Report emits these from inside the
// emit hot path that calls Observe).
const (
	seriesSelfPrefix     = "tailscale2otel.series."
	seriesActiveMetric   = tsemconv.SeriesActiveName
	seriesLimitMetric    = tsemconv.SeriesLimitName
	seriesOverflowMetric = tsemconv.SeriesOverflowingName
)

// defaultSeriesCap bounds the distinct fingerprints tracked per source metric.
// Once a metric reaches the cap the reported value pins at the cap (a visible
// signal that the true cardinality is at least this high) and further distinct
// series for that metric are not counted, bounding memory.
const defaultSeriesCap = 10000

// defaultLabelValueCap bounds the distinct VALUES retained per (metric,label)
// for the status page's label-cardinality views. It is deliberately small: the
// values are only needed as examples plus a distinct count, and an unbounded set
// on a high-cardinality label (e.g. a per-flow IP) would defeat the point.
const defaultLabelValueCap = 100

// labelValueSet is the bounded distinct-value set for one (metric,label) within
// the current export interval. capped records whether the per-label value cap
// was hit so the reported distinct count can be pinned and examples truncated.
type labelValueSet struct {
	values map[string]struct{}
	capped bool
}

// Retain cumulative synchronous series and the current observable snapshot
// across reports. Delta sets are discarded at each reporting boundary.
type seriesSet struct {
	fps    map[uint64]struct{}
	labels map[string]*labelValueSet
	retain bool
}

// SeriesCount is the latest distinct-series count for one source metric.
// Cumulative synchronous counts include the process lifetime. Capped is true
// when the per-metric cap was hit, in which case Count is pinned at that cap.
type SeriesCount struct {
	Metric string
	Count  int
	Capped bool
}

// LabelStat is the distinct-value cardinality for one (metric, label) during the
// last completed export interval. Distinct is pinned at the per-label value cap
// when Capped is true, in which case Examples is a truncated sample.
type LabelStat struct {
	Metric   string
	Label    string   // attribute key
	Distinct int      // distinct values seen; pinned at the cap when Capped
	Capped   bool     // the per-(metric,label) value cap was hit
	Examples []string // sorted sample values (len == Distinct; truncated when Capped)
}

// CardinalityTracker estimates the number of distinct attribute combinations
// (time series) emitted per source metric. Providers select lifetime tracking
// for cumulative synchronous instruments; constructors otherwise use interval
// tracking. Observe runs on the emit hot path; Report emits the
// tailscale2otel.series.active gauge once per source metric. The same per-metric
// counts are retained for the most recent interval and exposed via Snapshot for
// in-process introspection (e.g. the admin status page).
//
// All methods are safe for concurrent use and are no-ops on a nil receiver.
type CardinalityTracker struct {
	lifetime        bool // counters and histograms retain series if cumulative
	mu              sync.Mutex
	sets            map[string]*seriesSet
	seriesCap       int           // per-source-metric distinct-series cap (pins the reported count)
	labelValueCap   int           // per-(metric,label) distinct-VALUE cap (0 disables label capture)
	configuredLimit int           // raw cardinality.metric_limit (<=0 means "unlimited"; suppresses series.limit/overflowing)
	last            []SeriesCount // counts from the most recent Report; nil before the first
	lastLabels      []LabelStat   // per-(metric,label) distinct values from the most recent Report; nil before the first
}

// NewCardinalityTracker returns an empty tracker using the package default
// per-metric cap (defaultSeriesCap) and per-label value cap (defaultLabelValueCap).
func NewCardinalityTracker() *CardinalityTracker {
	return NewCardinalityTrackerWithLimits(defaultSeriesCap, defaultLabelValueCap)
}

// NewCardinalityTrackerWithCap returns an empty tracker that pins each source
// metric's distinct-series count at seriesCap, using the default per-label value
// cap. Retained for callers that only tune the series cap.
func NewCardinalityTrackerWithCap(seriesCap int) *CardinalityTracker {
	return NewCardinalityTrackerWithLimits(seriesCap, defaultLabelValueCap)
}

// NewCardinalityTrackerWithLimits returns an empty tracker that pins each source
// metric's distinct-series count at seriesCap and retains up to labelValueCap
// distinct VALUES per (metric,label) for the status page's label-cardinality
// views. Pass the configured OTLP cardinality limit as seriesCap so
// tailscale2otel.series.active pins exactly when a metric reaches the limit (and
// overflows into otel_metric_overflow). A non-positive seriesCap (the "unlimited
// OTLP limit" case) falls back to defaultSeriesCap as a memory guard so the
// tracker never grows unboundedly. A labelValueCap of 0 disables label-value
// capture entirely (the label-cardinality views then show nothing).
func NewCardinalityTrackerWithLimits(seriesCap, labelValueCap int) *CardinalityTracker {
	configured := seriesCap
	if seriesCap <= 0 {
		seriesCap = defaultSeriesCap
	}
	if labelValueCap < 0 {
		labelValueCap = 0
	}
	return &CardinalityTracker{
		sets:            map[string]*seriesSet{},
		seriesCap:       seriesCap,
		labelValueCap:   labelValueCap,
		configuredLimit: configured,
	}
}

// Observe records one emitted data point for the source metric name with the
// given attributes. It is a no-op on a nil tracker and for the self-metric
// itself (self-exclusion, which also prevents Report->Gauge->Observe
// recursion). Once a metric reaches the tracker's per-metric cap, further
// distinct combinations are dropped (the metric is marked capped).
func (t *CardinalityTracker) Observe(name string, attrs Attrs) {
	if t != nil {
		t.observe(name, attrs, t.lifetime)
	}
}

// ObserveSnapshot records an individual observation for this reporting interval.
// The emitter installs complete observable snapshots with replaceSnapshot.
func (t *CardinalityTracker) ObserveSnapshot(name string, attrs Attrs) {
	if t != nil {
		t.observe(name, attrs, false)
	}
}

func (t *CardinalityTracker) observe(name string, attrs Attrs, retain bool) {
	if t == nil || strings.HasPrefix(name, seriesSelfPrefix) {
		return
	}
	fp := fingerprint(attrs)
	t.mu.Lock()
	defer t.mu.Unlock()
	s := t.sets[name]
	if s == nil {
		s = &seriesSet{fps: make(map[uint64]struct{}), retain: retain}
		t.sets[name] = s
	}
	t.add(s, attrs, fp)
}

// replaceSnapshot publishes the same winning set as the observable callback.
// It must run under the gauge's lock so concurrent replacements cannot overtake.
func (t *CardinalityTracker) replaceSnapshot(name string, s *seriesSet) {
	if t == nil || s == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(s.fps) == 0 {
		delete(t.sets, name)
	} else {
		t.sets[name] = s
	}
}

// add tracks distinct resolved attributes. s is private to the
// caller while building a replacement snapshot, otherwise guarded by t.mu.
func (t *CardinalityTracker) add(s *seriesSet, attrs Attrs, fp uint64) {
	if len(s.fps) < t.seriesCap {
		s.fps[fp] = struct{}{}
	}
	if t.labelValueCap <= 0 || len(attrs) == 0 {
		return
	}
	if s.labels == nil {
		s.labels = make(map[string]*labelValueSet, len(attrs))
	}
	for k, v := range attrs {
		lv := s.labels[k]
		if lv == nil {
			lv = &labelValueSet{values: make(map[string]struct{})}
			s.labels[k] = lv
		}
		if lv.capped {
			continue // saturated: skip the value render entirely
		}
		val := valueString(v)
		if _, ok := lv.values[val]; ok {
			continue
		}
		if len(lv.values) >= t.labelValueCap {
			lv.capped = true
			continue
		}
		lv.values[val] = struct{}{}
	}
}

// Report emits the distinct-series count and overflow state for each metric.
// Cumulative synchronous instruments retain lifetime membership; observable
// snapshots reflect their latest replacement and delta instruments reset. Label samples
// always reset each interval. A nil tracker is a no-op.
func (t *CardinalityTracker) Report(e Emitter) {
	if t == nil {
		return
	}

	t.mu.Lock()
	limit := t.configuredLimit
	last := make([]SeriesCount, 0, len(t.sets))
	next := make(map[string]*seriesSet)
	var labels []LabelStat
	for name, s := range t.sets {
		// The SDK reserves the final slot for overflow. Hitting the cap
		// already consumes it, even if no further measurements arrive.
		count := len(s.fps)
		last = append(last, SeriesCount{Metric: name, Count: count, Capped: count >= t.seriesCap})
		for key, lv := range s.labels {
			labels = append(labels, labelStat(name, key, lv))
		}
		if s.retain {
			s.labels = nil
			next[name] = s
		}
	}
	// Interval observations and label samples reset; cumulative synchronous
	// membership survives quiet intervals because the SDK still exports it.
	t.sets = next
	// Stable presentation order: highest distinct first, then metric, then label.
	sort.Slice(labels, func(i, j int) bool {
		if labels[i].Distinct != labels[j].Distinct {
			return labels[i].Distinct > labels[j].Distinct
		}
		if labels[i].Metric != labels[j].Metric {
			return labels[i].Metric < labels[j].Metric
		}
		return labels[i].Label < labels[j].Label
	})
	t.lastLabels = labels
	// Stable, presentation-friendly order: highest cardinality first, then name.
	// Retained for Snapshot; emission order is irrelevant.
	sort.Slice(last, func(i, j int) bool {
		if last[i].Count != last[j].Count {
			return last[i].Count > last[j].Count
		}
		return last[i].Metric < last[j].Metric
	})
	t.last = last
	t.mu.Unlock()

	// A configured limit <=0 means the SDK is unlimited (no real otel_metric_overflow):
	// suppress series.limit and force overflowing to 0 even if the memory-guard cap was hit.
	limited := limit > 0

	// Replace the complete report so a quiet delta series or cleared
	// snapshot cannot leave a stale overflow flag on a cumulative reader.
	active := make([]GaugePoint, 0, len(last))
	overflow := make([]GaugePoint, 0, len(last))
	for _, en := range last {
		attrs := Attrs{semconv.AttrMetricName: en.Metric}
		active = append(active, GaugePoint{Value: float64(en.Count), Attrs: attrs})
		overflowing := 0.0
		if limited && en.Capped {
			overflowing = 1
		}
		overflow = append(overflow, GaugePoint{Value: overflowing, Attrs: attrs})
	}
	e.GaugeSnapshot(docSeriesActive.Name, docSeriesActive.Unit, docSeriesActive.Description, active)
	e.GaugeSnapshot(docSeriesOverflowing.Name, docSeriesOverflowing.Unit, docSeriesOverflowing.Description, overflow)
	if limited {
		e.Gauge(docSeriesLimit.Name, docSeriesLimit.Unit, docSeriesLimit.Description, float64(limit), nil)
	}
}

// LabelSnapshot returns the per-(metric,label) distinct-value stats from the
// last completed export interval, sorted by distinct desc then metric then
// label. It returns nil before the first Report and is a no-op (nil) on a nil
// receiver. The returned slice (and its Examples) is a copy the caller may
// retain or mutate.
func (t *CardinalityTracker) LabelSnapshot() []LabelStat {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.lastLabels == nil {
		return nil
	}
	out := make([]LabelStat, len(t.lastLabels))
	for i, ls := range t.lastLabels {
		out[i] = ls
		out[i].Examples = append([]string(nil), ls.Examples...)
	}
	return out
}

// labelStat snapshots one (metric,label) value set into a LabelStat with sorted
// example values.
func labelStat(metric, label string, lv *labelValueSet) LabelStat {
	examples := make([]string, 0, len(lv.values))
	for v := range lv.values {
		examples = append(examples, v)
	}
	sort.Strings(examples)
	return LabelStat{
		Metric:   metric,
		Label:    label,
		Distinct: len(lv.values),
		Capped:   lv.capped,
		Examples: examples,
	}
}

// Snapshot returns the per-source-metric active-series counts from the last
// completed export interval (the most recent Report), sorted by count desc then
// metric name. It returns nil before the first Report and is a no-op (nil) on a
// nil receiver. The returned slice is a copy the caller may retain or mutate.
func (t *CardinalityTracker) Snapshot() []SeriesCount {
	if t == nil {
		return nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.last == nil {
		return nil
	}
	out := make([]SeriesCount, len(t.last))
	copy(out, t.last)
	return out
}

// valueString renders an attribute value to the string form used as a distinct
// label-value key. It mirrors the type handling of fingerprint so the two agree
// on what counts as a distinct value. Unknown types render as "".
func valueString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case bool:
		if t {
			return "true"
		}
		return "false"
	case int:
		return strconv.FormatInt(int64(t), 10)
	case int64:
		return strconv.FormatInt(t, 10)
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64)
	case []string:
		return strings.Join(t, ",")
	default:
		return ""
	}
}

// fingerprint computes a deterministic, low-allocation 64-bit hash of an
// attribute set. Map iteration order is randomized, so the keys are sorted
// first; the value is then folded in with an inline FNV-1a 64-bit hash using
// per-field (0x1f) and per-pair (0x1e) separators to keep distinct attribute
// sets from colliding via concatenation.
func fingerprint(attrs Attrs) uint64 {
	const (
		offset uint64 = 1469598103934665603
		prime  uint64 = 1099511628211
	)
	h := offset
	if len(attrs) == 0 {
		return h
	}

	keys := make([]string, 0, len(attrs))
	for k := range attrs {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	writeString := func(s string) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= prime
		}
	}
	writeByte := func(b byte) {
		h ^= uint64(b)
		h *= prime
	}

	for _, k := range keys {
		writeString(k)
		writeByte(0x1f)
		switch v := attrs[k].(type) {
		case string:
			writeByte(1)
			writeString(v)
		case bool:
			writeByte(2)
			if v {
				writeByte('1')
			} else {
				writeByte('0')
			}
		case int:
			writeByte(3)
			writeString(strconv.FormatInt(int64(v), 10))
		case int64:
			writeByte(3)
			writeString(strconv.FormatInt(v, 10))
		case float64:
			writeByte(4)
			writeString(strconv.FormatFloat(v, 'g', -1, 64))
		case []string:
			writeByte(5)
			for i, s := range v {
				if i > 0 {
					writeByte(0x1f)
				}
				writeString(s)
			}
		}
		writeByte(0x1e)
	}
	return h
}
