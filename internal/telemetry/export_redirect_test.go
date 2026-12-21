package telemetry

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	sdklog "go.opentelemetry.io/otel/sdk/log"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// An OTLP/HTTP exporter sends only to the configured endpoint: a redirect is a
// failed export on every signal, with static or rotating headers.
func TestOTLPHTTPExportersDoNotFollowRedirects(t *testing.T) {
	exports := map[string]func(context.Context, Options) error{
		"metrics": func(ctx context.Context, opts Options) error {
			e, err := newMetricExporter(ctx, opts)
			if err != nil {
				return err
			}
			defer func() { _ = e.Shutdown(ctx) }()
			return e.Export(ctx, &metricdata.ResourceMetrics{})
		},
		"logs": func(ctx context.Context, opts Options) error {
			e, err := newLogExporter(ctx, opts)
			if err != nil {
				return err
			}
			defer func() { _ = e.Shutdown(ctx) }()
			return e.Export(ctx, []sdklog.Record{{}})
		},
		"traces": func(ctx context.Context, opts Options) error {
			e, err := newTraceExporter(ctx, opts)
			if err != nil {
				return err
			}
			defer func() { _ = e.Shutdown(ctx) }()
			return e.ExportSpans(ctx, tracetest.SpanStubs{{Name: "span"}}.Snapshots())
		},
	}
	credentials := map[string]func(*Options){
		"static": func(o *Options) { o.Headers = map[string]string{"Authorization": "Bearer test"} },
		"dynamic": func(o *Options) {
			o.DynamicHeaders = func() map[string]string { return map[string]string{"Authorization": "Bearer test"} }
		},
	}
	for signal, export := range exports {
		for mode, configure := range credentials {
			t.Run(signal+"/"+mode, func(t *testing.T) {
				var configured, elsewhere atomic.Int32
				target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
					elsewhere.Add(1)
				}))
				defer target.Close()
				origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					configured.Add(1)
					http.Redirect(w, r, target.URL+r.URL.Path, http.StatusTemporaryRedirect)
				}))
				defer origin.Close()

				opts := Options{Protocol: "http", Endpoint: strings.Replace(origin.URL, "127.0.0.1", "localhost", 1)}
				configure(&opts)
				if err := export(context.Background(), opts); err == nil {
					t.Error("export reported success for a redirected request")
				}
				if got := configured.Load(); got == 0 {
					t.Error("configured endpoint received no request")
				}
				if got := elsewhere.Load(); got != 0 {
					t.Errorf("redirect target received %d requests, want 0", got)
				}
			})
		}
	}
}
