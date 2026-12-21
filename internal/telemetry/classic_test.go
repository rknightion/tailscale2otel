package telemetry

import (
	"slices"
	"testing"
	"time"

	"go.opentelemetry.io/otel/sdk/metric/metricdata"
)

func TestClassicHistogramReaderIndependence(t *testing.T) {
	store := &histogramStore{limit: 1, temporality: metricdata.DeltaTemporality}
	e := newOtelEmitter(nil, nil, nil, map[string]struct{}{"instance": {}}, nil, nil, nil)
	e.classic = store
	d := HistogramDelta{Name: "example_bytes", Unit: "By", Attrs: Attrs{"instance": "ignored"}, Bounds: []float64{3}, Counts: []uint64{1, 2}, Sum: 19, Start: time.Now()}
	take := func(temp metricdata.Temporality) metricdata.HistogramDataPoint[float64] {
		t.Helper()
		return store.snapshot(temp)[0].Data.(metricdata.Histogram[float64]).DataPoints[0]
	}
	if !e.AddHistogram(d) {
		t.Fatal("first add rejected")
	}
	first := take(metricdata.DeltaTemporality)
	if len(store.snapshot(metricdata.DeltaTemporality)) != 0 {
		t.Fatal("drained interval repeated")
	}
	d.Attrs["instance"] = "ignored too"
	if !e.AddHistogram(d) {
		t.Fatal("reserved label split the series")
	}
	cumulative := take(metricdata.CumulativeTemporality)
	second := take(metricdata.DeltaTemporality)
	if first.Count != 3 || !slices.Equal(first.BucketCounts, []uint64{1, 2}) || cumulative.Count != 6 || cumulative.Sum != 38 || second.Count != 3 || second.Sum != 19 || second.StartTime.Before(first.Time) {
		t.Fatalf("bad histogram snapshots: %+v %+v %+v", first, cumulative, second)
	}
	d.Attrs["other"] = "different"
	if e.AddHistogram(d) {
		t.Fatal("cardinality cap bypassed")
	}
	if p := take(metricdata.CumulativeTemporality); p.Count != 6 {
		t.Fatalf("cap changed existing series: %v", p)
	}
}
