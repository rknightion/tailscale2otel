package nodemetrics

import (
	"errors"
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

var (
	errHistogram  = errors.New("nodemetrics: invalid or incomplete classic histogram")
	histogramName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_:]{0,254}$`)
)

type classicHistogram struct {
	name, help       string
	labels           map[string]string
	bounds           []float64
	counts           []uint64
	count            uint64
	sum              float64
	hasCount, hasSum bool
	gen              uint64
	at               time.Time
}

func (h *classicHistogram) size(key string) int {
	return len(key) + 16*cap(h.bounds) + 256
}

// Parse integer counts only within the exact range of the exposition parser.
func (h *classicHistogram) component(s *sample, le string) error {
	if math.IsInf(s.value, 0) || math.IsNaN(s.value) {
		return errHistogram
	}
	if s.name == h.name+"_sum" {
		if h.hasSum {
			return errHistogram
		}
		h.sum, h.hasSum = s.value, true
		return nil
	}
	if s.value < 0 || s.value >= 1<<53 || math.Trunc(s.value) != s.value {
		return errHistogram
	}
	n := uint64(s.value)
	if s.name == h.name+"_count" {
		if h.hasCount {
			return errHistogram
		}
		h.count, h.hasCount = n, true
		return nil
	}
	b, err := strconv.ParseFloat(le, 64)
	if err != nil || math.IsNaN(b) || math.IsInf(b, -1) || len(h.bounds) >= 256 {
		return errHistogram
	}
	if i := len(h.bounds); i > 0 && (b <= h.bounds[i-1] || n < h.counts[i-1]) {
		return errHistogram
	}
	h.bounds = append(h.bounds, b)
	h.counts = append(h.counts, n)
	return nil
}

func (h *classicHistogram) finish() error {
	i := len(h.bounds) - 1
	if !h.hasCount || !h.hasSum || i < 0 || !math.IsInf(h.bounds[i], 1) || h.count != h.counts[i] || (h.count == 0 && h.sum != 0) {
		return errHistogram
	}
	// The +Inf bucket is implicit in OTLP. Its count remains in the last slot.
	h.bounds = h.bounds[:i]
	for ; i > 0; i-- {
		h.counts[i] -= h.counts[i-1]
	}
	return nil
}

func (c *Collector) emitHistograms(samples []sample, t *Target, targetID, instance string, e telemetry.Emitter) error {
	groups := map[string]*classicHistogram{}
	for i := range samples {
		s := &samples[i]
		name := s.histogram
		if name == "" || !c.allowHistogram(name) {
			continue
		}
		labels := maps.Clone(s.labels)
		le, ok := labels["le"]
		if ok != (s.name == name+"_bucket") {
			return errHistogram
		}
		delete(labels, "le")
		key := baselineKey(targetID, name, labels)
		h := groups[key]
		if h == nil {
			h = &classicHistogram{name: name, help: s.help, labels: labels}
			groups[key] = h
		}
		if err := h.component(s, le); err != nil {
			return err
		}
	}
	for _, h := range groups {
		if !histogramName.MatchString(h.name) {
			return errHistogram
		}
		if err := h.finish(); err != nil {
			return err
		}
	}
	for key, h := range groups {
		if !c.admitMetricName(strings.Clone(h.name)) {
			c.recordMetricNameDrop(e)
			continue
		}
		attrs := mergeAttrs(t.Labels, h.labels, instance)
		delete(attrs, "le")
		c.applyDropLabels(attrs)
		if err := c.forwardHistogram(e, key, h, attrs); err != nil {
			return err
		}
	}
	return nil
}

// Match the whole family. An explicit denial of any component takes precedence.
func (c *Collector) allowHistogram(name string) bool {
	for _, deny := range c.metricDeny {
		if deny.MatchString(name+"_bucket") || deny.MatchString(name+"_sum") || deny.MatchString(name+"_count") {
			return false
		}
	}
	return c.allowMetric(name)
}

func histogramUnit(name string) string {
	switch {
	case strings.HasSuffix(name, "_seconds"):
		return "s"
	case strings.HasSuffix(name, "_bytes"):
		return "By"
	case strings.HasSuffix(name, "_milliseconds"):
		return "ms"
	default:
		return ""
	}
}

// Each source owns a baseline before label folding. If any disjoint bucket
// decreases the source reset, so the entire current distribution is the delta.
func (c *Collector) forwardHistogram(e telemetry.Emitter, key string, h *classicHistogram, attrs telemetry.Attrs) error {
	h.labels = nil
	h.at = c.now()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.histPrev == nil {
		c.histPrev = make(map[string]*classicHistogram)
	}
	h.gen = c.gen
	old := c.histPrev[key]
	size := c.histBytes + h.size(key)
	if old != nil {
		size -= old.size(key)
	}
	if size > 16<<20 || old == nil && len(c.histPrev) >= 10000 {
		return errors.New("nodemetrics: histogram baseline limit exceeded")
	}
	if old != nil {
		// Bucket differences are meaningful only on the original partition.
		if !slices.Equal(old.bounds, h.bounds) {
			return errors.New("nodemetrics: histogram bounds changed")
		}

		d := telemetry.HistogramDelta{
			Name: h.name, Unit: histogramUnit(h.name), Description: h.help, Attrs: attrs,
			Start: old.at, Bounds: h.bounds, Counts: slices.Clone(h.counts), Sum: h.sum - old.sum,
		}
		for i, v := range old.counts {
			if h.counts[i] < v {
				d.Counts, d.Sum = h.counts, h.sum
				break
			}
			d.Counts[i] -= v
		}
		if d.Sum != 0 && !slices.ContainsFunc(d.Counts, func(n uint64) bool { return n > 0 }) {
			return errHistogram
		}
		sink, ok := e.(telemetry.HistogramSink)
		if !ok || !sink.AddHistogram(d) {
			return errors.New("nodemetrics: histogram aggregation unavailable or limit exceeded")
		}
	}
	// Keep a compact baseline without pinning scrape lines or labels.
	c.histBytes = size
	h.name, h.help = "", ""
	c.histPrev[key] = h
	return nil
}
