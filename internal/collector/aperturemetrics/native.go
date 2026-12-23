package aperturemetrics

import (
	"math"
	"strconv"

	dto "github.com/prometheus/client_model/go"

	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

type scrape map[string]*dto.MetricFamily

func emitSnapshot(emitter telemetry.Emitter, doc metricdoc.Metric, points []telemetry.GaugePoint) {
	emitter.GaugeSnapshot(doc.Name, doc.Unit, doc.Description, points)
}

func (s scrape) emit(emitter telemetry.Emitter) {
	samples := 0
	for _, f := range s {
		samples += len(f.Metric)
	}

	var samplePoints, familyPoints []telemetry.GaugePoint
	if s != nil {
		samplePoints = []telemetry.GaugePoint{{Value: float64(samples)}}
		familyPoints = []telemetry.GaugePoint{{Value: float64(len(s))}}
	}
	emitSnapshot(emitter, docSamples, samplePoints)
	emitSnapshot(emitter, docFamilies, familyPoints)
	emitSnapshot(emitter, docInflight, s.total("aperture_llm_requests_inflight", gaugeValue, nil))
	emitSnapshot(emitter, docUsers, s.total("aperture_active_users", gaugeValue, nil))
	emitSnapshot(emitter, docUnknownModels, s.total("aperture_pricing_unknown_models", gaugeValue, nil))

	storage := s.total("aperture_db_size_bytes", gaugeValue, telemetry.Attrs{storageAttr: "db"})
	storage = append(storage, s.total("aperture_wal_size_bytes", gaugeValue, telemetry.Attrs{storageAttr: "wal"})...)
	emitSnapshot(emitter, docStorage, storage)

	emitSnapshot(emitter, docResponses, s.statusCounts("aperture_llm_responses_total"))
	emitSnapshot(emitter, docHookCalls, s.statusCounts("aperture_hook_calls_total"))

	var failures []telemetry.GaugePoint
	for _, input := range [...]struct{ name, kind string }{
		{"aperture_auth_rejections_total", "auth"},
		{"aperture_model_routing_failures_total", "routing"},
		{"aperture_quota_violations_total", "quota"},
		{"aperture_sqlite_locked_errors_total", "sqlite_locked"},
		{"aperture_usage_reporting_failures_total", "usage_reporting"},
	} {
		failures = append(failures, s.total(input.name, counterValue, telemetry.Attrs{failureKindAttr: input.kind})...)
	}
	emitSnapshot(emitter, docFailures, failures)

	var sums, counts []telemetry.GaugePoint
	for _, input := range [...]struct{ name, source string }{
		{"aperture_llm_response_duration_seconds", "llm"},
		{"aperture_hook_response_duration_seconds", "hook"},
	} {
		sum, count, ok := s.duration(input.name)
		if ok {
			attrs := telemetry.Attrs{sourceAttr: input.source}
			sums = append(sums, telemetry.GaugePoint{Value: sum, Attrs: attrs})
			counts = append(counts, telemetry.GaugePoint{Value: count, Attrs: attrs})
		}
	}
	emitSnapshot(emitter, docDurationSum, sums)
	emitSnapshot(emitter, docDurationCount, counts)
}

func (s scrape) total(name string, value func(*dto.Metric) (float64, bool), attrs telemetry.Attrs) []telemetry.GaugePoint {
	total, present := 0.0, false
	for _, metric := range s[name].GetMetric() {
		if v, ok := value(metric); ok {
			total += v
			present = true
		}
	}
	if !present || !validNumber(total) {
		return nil
	}
	return []telemetry.GaugePoint{{Value: total, Attrs: attrs}}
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

func (s scrape) statusCounts(name string) []telemetry.GaugePoint {
	totals := map[string]float64{}
	var present bool
	for _, metric := range s[name].GetMetric() {
		if value, ok := counterValue(metric); ok {
			totals[statusClass(metric)] += value
			present = true
		}
	}
	if !present {
		return nil
	}

	classes := [...]string{"2xx", "3xx", "4xx", "429", "5xx", "other"}
	points := make([]telemetry.GaugePoint, 0, len(classes))
	for _, class := range classes {
		if total := totals[class]; validNumber(total) {
			points = append(points, telemetry.GaugePoint{Value: total, Attrs: telemetry.Attrs{statusClassAttr: class}})
		}
	}
	return points
}

func statusClass(metric *dto.Metric) string {
	for _, label := range metric.Label {
		if label.GetName() != "status" {
			continue
		}
		status := label.GetValue()
		switch status {
		case "2xx", "3xx", "4xx", "429", "5xx":
			return status
		}
		if len(status) == 3 {
			code, err := strconv.Atoi(status)
			if err == nil && code >= 200 && code < 600 {
				return string(status[0]) + "xx"
			}
		}
	}
	return "other"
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
