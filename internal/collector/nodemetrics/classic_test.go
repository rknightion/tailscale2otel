package nodemetrics_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	col "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	pb "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/proto"

	"github.com/rknightion/tailscale2otel/v5/internal/annotations"
	"github.com/rknightion/tailscale2otel/v5/internal/collector/nodemetrics"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

func TestNativeHistogramDelivery(t *testing.T) {
	for _, mode := range []string{"delta", "cumulative"} {
		t.Run(mode, func(t *testing.T) {
			const prefix = "# TYPE example_seconds histogram\n"
			body := prefix + `example_seconds_bucket{le="1"} 3
example_seconds_bucket{le="+Inf"} 4
example_seconds_count 4
example_seconds_sum 5
`
			srv := serveText(&body)
			defer srv.Close()
			output := make(chan *col.ExportMetricsServiceRequest, 4)
			sink := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, err := io.ReadAll(r.Body)
				if err != nil {
					t.Error(err)
				}
				req := new(col.ExportMetricsServiceRequest)
				if err := proto.Unmarshal(data, req); err != nil {
					t.Error(err)
				}
				output <- req
				w.Header().Set("Content-Type", "application/x-protobuf")
			}))
			defer sink.Close()
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			p, err := telemetry.NewProvider(ctx, telemetry.Options{ServiceName: "synthetic", Protocol: "http", Endpoint: sink.URL, Insecure: true, MetricInterval: time.Hour, MetricTemporality: mode, PrometheusEnabled: true})
			if err != nil {
				t.Fatal(err)
			}
			stopped := false
			defer func() {
				if !stopped {
					_ = p.Shutdown(ctx)
				}
			}()
			c := nodemetrics.New(nodemetrics.Options{NativeHistograms: true, Targets: []nodemetrics.Target{{URL: srv.URL, Instance: "observer"}}})
			e := annotations.Tee(p.Emitter(), annotations.NewRecorder(annotations.RecorderOptions{}), "test")
			scrape := func() {
				t.Helper()
				if err := c.Collect(ctx, e); err != nil {
					t.Fatal(err)
				}
			}
			scrape()
			body = prefix + `example_seconds_bucket{le="1"} 5
example_seconds_bucket{le="+Inf"} 9
example_seconds_count 9
example_seconds_sum 12
`
			scrape()
			// After the reset all components must use the same baseline.
			body = prefix + `example_seconds_bucket{le="1"} 1
example_seconds_bucket{le="+Inf"} 2
example_seconds_count 2
example_seconds_sum 3
`
			scrape()
			for range 2 {
				families, err := p.PromGatherer().Gather()
				if err != nil {
					t.Fatal(err)
				}
				found := false
				for _, f := range families {
					if f.GetName() == "example_seconds" {
						found = true
						h := f.Metric[0].GetHistogram()
						if h.GetSampleCount() != 7 || h.GetSampleSum() != 10 || len(h.Bucket) != 1 || h.Bucket[0].GetCumulativeCount() != 3 || h.Bucket[0].GetUpperBound() != 1 {
							t.Fatalf("pull histogram = %v", h)
						}
					}
				}
				if !found {
					t.Fatal("missing pull histogram")
				}
			}
			stopped = true
			if err := p.Shutdown(ctx); err != nil {
				t.Fatal(err)
			}
			var hist *pb.Histogram
			select {
			case req := <-output:
				for _, rm := range req.ResourceMetrics {
					for _, sm := range rm.ScopeMetrics {
						for _, m := range sm.Metrics {
							if !strings.HasPrefix(m.Name, "example_seconds") {
								continue
							}
							if m.Name != "example_seconds" || m.Unit != "s" || hist != nil {
								t.Fatalf("unexpected metric %v", m)
							}
							hist = m.GetHistogram()
						}
					}
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			want := pb.AggregationTemporality_AGGREGATION_TEMPORALITY_CUMULATIVE
			if mode == "delta" {
				want = pb.AggregationTemporality_AGGREGATION_TEMPORALITY_DELTA
			}
			if hist.GetAggregationTemporality() != want || len(hist.GetDataPoints()) != 1 {
				t.Fatalf("OTLP histogram = %v", hist)
			}
			pt := hist.DataPoints[0]
			if pt.Count != 7 || pt.GetSum() != 10 || !slices.Equal(pt.ExplicitBounds, []float64{1}) || !slices.Equal(pt.BucketCounts, []uint64{3, 4}) || pt.Max != nil || pt.Min != nil || pt.StartTimeUnixNano == 0 || pt.TimeUnixNano < pt.StartTimeUnixNano {
				t.Fatalf("OTLP data = %v", pt)
			}
		})
	}
}

func TestNativeHistogramIntegrity(t *testing.T) {
	const start = "# TYPE latency_seconds histogram\n"
	const complete = `latency_seconds_bucket{le="1"} 2
latency_seconds_bucket{le="+Inf"} 4
latency_seconds_sum 9
latency_seconds_count 4
`
	body := start + complete
	srv := serveText(&body)
	defer srv.Close()
	p, err := telemetry.NewProvider(t.Context(), telemetry.Options{ServiceName: "synthetic", Protocol: "stdout", StdoutWriter: io.Discard, PrometheusEnabled: true, MetricInterval: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Shutdown(t.Context()) }()
	opts := nodemetrics.Options{NativeHistograms: true, Targets: []nodemetrics.Target{{URL: srv.URL}}}
	c := nodemetrics.New(opts)
	if err := c.Collect(t.Context(), p.Emitter()); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		strings.Replace(complete, "count 4", "count 5", 1),
		strings.Replace(complete, "} 2", "} 5", 1),
		strings.Replace(complete, "} 2", "} 1.5", 1),
		strings.Replace(complete, "+Inf", "2", 1),
		strings.Replace(complete, `le="1"`, `le="0.2"`, 1),
	} {
		body = start + bad
		if err := c.Collect(t.Context(), p.Emitter()); err == nil {
			t.Fatalf("accepted malformed histogram %q", body)
		}
	}
	opts.MetricDeny = []string{"latency_seconds_sum"}
	if err := nodemetrics.New(opts).Collect(t.Context(), p.Emitter()); err != nil {
		t.Fatalf("denied component leaked into histogram conversion: %v", err)
	}
}
