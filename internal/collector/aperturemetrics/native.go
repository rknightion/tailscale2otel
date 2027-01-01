package aperturemetrics

import (
	"maps"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"

	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

type scrape map[string]*dto.MetricFamily

// overflow replaces a label value that is malformed or beyond its cap.
const overflow = "other"

var (
	// Model names are free text from the gateway; the rest are short enums.
	modelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$`)
	labelPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	// A route template has literal words and {name} or {name...} placeholders.
	routePattern = regexp.MustCompile(`^(/([A-Za-z][A-Za-z0-9._-]{0,63}|v[0-9]+|\{[A-Za-z]+(\.\.\.)?\}))*/?$`)
	// A long hexadecimal run marks an identifier, so the path is not a template.
	idPattern = regexp.MustCompile(`[0-9a-fA-F]{8}`)
)

// snapshot accumulates one metric's points, adding those that share attributes.
type snapshot map[string]*telemetry.GaugePoint

func (s snapshot) add(attrs telemetry.Attrs, value float64) {
	var key strings.Builder
	for _, k := range slices.Sorted(maps.Keys(attrs)) {
		v, _ := attrs[k].(string)
		key.WriteString(k + "\x00" + v + "\x00")
	}
	if p := s[key.String()]; p != nil {
		p.Value += value
		return
	}
	s[key.String()] = &telemetry.GaugePoint{Value: value, Attrs: attrs}
}

func (s snapshot) points() []telemetry.GaugePoint {
	points := make([]telemetry.GaugePoint, 0, len(s))
	for _, k := range slices.Sorted(maps.Keys(s)) {
		if p := s[k]; validNumber(p.Value) {
			points = append(points, *p)
		}
	}
	return points
}

// bound validates a label value and admits a limited number of distinct values
// per attribute for the life of the collector.
func (c *Collector) bound(attr, value string) string {
	pattern, limit := labelPattern, 32
	switch attr {
	case modelAttr:
		pattern, limit = modelPattern, 64
		if len(c.models) > 0 && !slices.Contains(c.models, value) {
			return overflow
		}
	case routeAttr:
		pattern, limit = routePattern, 100
		if len(value) > 128 || idPattern.MatchString(value) {
			return overflow
		}
	}
	if value == "" || !pattern.MatchString(value) {
		return overflow
	}
	seen := c.seen[attr]
	if seen == nil {
		seen = map[string]bool{}
		c.seen[attr] = seen
	}
	if !seen[value] {
		if len(seen) >= limit {
			return overflow
		}
		seen[value] = true
	}
	return value
}

func (c *Collector) attrs(row mapping, metric *dto.Metric) telemetry.Attrs {
	attrs := telemetry.Attrs{}
	maps.Copy(attrs, row.fixed)
	for _, keep := range row.labels {
		value, ok := label(metric, keep.from)
		switch {
		case !ok:
		case keep.to == statusClassAttr:
			attrs[keep.to] = statusClass(row.family, value)
		default:
			attrs[keep.to] = c.bound(keep.to, value)
		}
	}
	return attrs
}

func label(metric *dto.Metric, name string) (string, bool) {
	for _, l := range metric.Label {
		if l.GetName() == name {
			return l.GetValue(), true
		}
	}
	return "", false
}

func (c *Collector) emit(s scrape, emitter telemetry.Emitter) {
	snapshots := map[string]snapshot{}
	add := func(doc metricdoc.Metric, attrs telemetry.Attrs, value float64) {
		if snapshots[doc.Name] == nil {
			snapshots[doc.Name] = snapshot{}
		}
		snapshots[doc.Name].add(attrs, value)
	}

	if s != nil {
		samples := 0
		for _, f := range s {
			samples += len(f.Metric)
		}
		add(docSamples, nil, float64(samples))
		add(docFamilies, nil, float64(len(s)))
	}

	for _, row := range scalars {
		value := gaugeValue
		if row.counter {
			value = counterValue
		}
		for _, metric := range s[row.family].GetMetric() {
			v, ok := value(metric)
			if !ok {
				continue
			}
			attrs := c.attrs(row, metric)
			add(row.metric, attrs, v)
			// A present status family supplies zero for the standard bands.
			if _, ok := attrs[statusClassAttr]; ok {
				for _, class := range [...]string{"2xx", "3xx", "4xx", "429", "5xx", overflow} {
					zero := maps.Clone(attrs)
					zero[statusClassAttr] = class
					add(row.metric, zero, 0)
				}
			}
		}
	}

	for _, metric := range s[httpFamily].GetMetric() {
		h := metric.GetHistogram()
		if h == nil || h.SampleCount == nil || h.SampleSum == nil || !validNumber(h.GetSampleSum()) {
			continue
		}
		route, _ := label(metric, "path")
		method, _ := label(metric, "method")
		code, _ := label(metric, "code")
		switch method {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		default:
			method = "_OTHER"
		}
		if n, err := strconv.Atoi(code); err != nil || n < 100 || n > 599 {
			code = overflow
		}
		attrs := telemetry.Attrs{routeAttr: c.bound(routeAttr, route), methodAttr: method, codeAttr: code}
		add(docHTTPRequests, attrs, float64(h.GetSampleCount()))
		add(docHTTPDuration, attrs, h.GetSampleSum())
	}

	for _, input := range [...]struct{ name, source string }{
		{"aperture_llm_response_duration_seconds", "llm"},
		{"aperture_hook_response_duration_seconds", "hook"},
	} {
		if sum, count, ok := s.duration(input.name); ok {
			attrs := telemetry.Attrs{sourceAttr: input.source}
			add(docDurationSum, attrs, sum)
			add(docDurationCount, attrs, count)
		}
	}

	// Every gauge is snapshotted each time, so an absent family clears.
	for _, doc := range Catalog() {
		if doc.Instrument == metricdoc.Gauge {
			emitter.GaugeSnapshot(doc.Name, doc.Unit, doc.Description, snapshots[doc.Name].points())
		}
	}
	c.emitHistograms(s, emitter)
}

// emitHistograms forwards the observations made since the previous successful
// scrape. The first successful scrape only records baselines. A series that
// appears later started from zero, so all its observations count. A baseline
// stays for baselineTTL after its series was last seen.
func (c *Collector) emitHistograms(s scrape, emitter telemetry.Emitter) {
	sink, ok := emitter.(telemetry.HistogramSink)
	if s == nil || !ok {
		return
	}
	now, first := time.Now(), c.previous == nil
	if first {
		c.previous = map[string]baseline{}
	}
	for _, row := range histograms {
		for _, metric := range s[row.family].GetMetric() {
			current, ok := distribution(metric.GetHistogram())
			if !ok {
				continue
			}
			current.at = now
			var key strings.Builder
			key.WriteString(row.family)
			for _, l := range metric.Label {
				key.WriteString("\x00" + l.GetName() + "\x00" + l.GetValue())
			}
			old, seen := c.previous[key.String()]
			c.previous[key.String()] = current
			if first || seen && !slices.Equal(old.bounds, current.bounds) {
				continue
			}
			if !seen {
				old.at = c.scraped
			}
			counts, sum := slices.Clone(current.counts), current.sum-old.sum
			for i, n := range old.counts {
				if current.counts[i] < n { // The gateway restarted.
					counts, sum = current.counts, current.sum
					break
				}
				counts[i] -= n
			}
			sink.AddHistogram(telemetry.HistogramDelta{
				Name: row.metric.Name, Unit: row.metric.Unit, Description: row.metric.Description,
				Attrs: c.attrs(row, metric), Start: old.at, Bounds: current.bounds, Counts: counts, Sum: sum,
			})
		}
	}
	maps.DeleteFunc(c.previous, func(_ string, b baseline) bool { return now.Sub(b.at) > baselineTTL })
	c.scraped = now
}

// baselineTTL bounds the baselines held for series the gateway no longer exposes.
const baselineTTL = time.Hour

// baseline is one source histogram with disjoint bucket counts.
type baseline struct {
	bounds []float64
	counts []uint64
	sum    float64
	at     time.Time
}

// distribution converts cumulative source buckets, rejecting incomplete ones.
func distribution(h *dto.Histogram) (baseline, bool) {
	if h == nil || h.SampleCount == nil || h.SampleSum == nil || !validNumber(h.GetSampleSum()) || len(h.Bucket) > 64 {
		return baseline{}, false
	}
	d := baseline{sum: h.GetSampleSum()}
	var last uint64
	bound := math.Inf(-1)
	for _, b := range h.Bucket {
		if !(b.GetUpperBound() > bound) || b.GetCumulativeCount() < last {
			return baseline{}, false
		}
		bound = b.GetUpperBound()
		d.counts = append(d.counts, b.GetCumulativeCount()-last)
		last = b.GetCumulativeCount()
		if !math.IsInf(bound, 1) {
			d.bounds = append(d.bounds, bound)
		}
	}
	return d, math.IsInf(bound, 1) && last == h.GetSampleCount()
}

func gaugeValue(metric *dto.Metric) (float64, bool) {
	value := metric.GetGauge().GetValue()
	return value, metric.GetGauge() != nil && validNumber(value)
}

func counterValue(metric *dto.Metric) (float64, bool) {
	value := metric.GetCounter().GetValue()
	return value, metric.GetCounter() != nil && validNumber(value)
}

func validNumber(v float64) bool { return v >= 0 && !math.IsInf(v, 0) }

func statusClass(family, status string) string {
	switch status {
	case "2xx", "3xx", "4xx", "429", "5xx":
		return status
	case "client_canceled", "other_error", "upstream_transport_error":
		if family == "aperture_llm_responses_total" {
			return status
		}
	case "timed_out":
		if family == "aperture_hook_calls_total" {
			return status
		}
	}
	if len(status) == 3 {
		code, err := strconv.Atoi(status)
		if err == nil && code >= 200 && code < 600 {
			return string(status[0]) + "xx"
		}
	}
	return overflow
}

func (s scrape) duration(name string) (sum, count float64, ok bool) {
	for _, metric := range s[name].GetMetric() {
		h := metric.GetHistogram()
		if h == nil || h.SampleCount == nil || h.SampleSum == nil || !validNumber(h.GetSampleSum()) {
			continue
		}
		sum += h.GetSampleSum()
		count += float64(h.GetSampleCount())
		ok = true
	}
	return sum, count, ok && validNumber(sum) && validNumber(count)
}
