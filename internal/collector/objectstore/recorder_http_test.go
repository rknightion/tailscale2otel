package objectstore_test

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/objectstore"
	"github.com/rknightion/tailscale2otel/v6/internal/ingest"
	"github.com/rknightion/tailscale2otel/v6/internal/k8saudit"
	"github.com/rknightion/tailscale2otel/v6/internal/s3"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

func TestCollectRecorderPlaceholderAcrossRestart(t *testing.T) {
	for _, trial := range []struct {
		name           string
		lookback       time.Duration
		startOffset    time.Duration
		timestampField string
	}{
		{"within overlap with older header", time.Hour, 0, `"timestamp":%d,`},
		{"past overlap without header timestamp", 5 * time.Second, 123 * time.Millisecond, ""},
		{"within overlap with conflicting header timestamp", time.Hour, 456 * time.Millisecond, `"TiMeStAmP":1,`},
	} {
		t.Run(trial.name, func(t *testing.T) {
			clock := time.Date(2026, 7, 21, 12, 0, 30, 0, time.UTC)
			start := clock.Add(-20*time.Second + trial.startOffset)
			castKey := "recorder/" + start.Format(time.RFC3339Nano) + ".cast"
			emptyEventKey := "recorder/events/" + clock.Add(-15*time.Second).Format(time.RFC3339Nano) + ".event"
			eventAt := clock.Add(5 * time.Second)
			eventKey := "recorder/events/" + eventAt.Format(time.RFC3339Nano) + ".event"
			const (
				sessionMetric = "tailscale.k8s.session.started"
				sessionLog    = "tailscale.k8s.session"
			)
			timestampField := strings.ReplaceAll(trial.timestampField, "%d", fmt.Sprint(start.Unix()))
			header := `{"version":2,"width":80,"height":24,` + timestampField +
				`"kubernetes":{"Namespace":"example","SessionType":"exec"}}`

			var mu sync.Mutex
			objects := map[string]string{castKey: "", emptyEventKey: ""}
			var gets []string
			swap := func(key, body string) {
				mu.Lock()
				defer mu.Unlock()
				objects[key] = body
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				if r.Method != http.MethodGet {
					w.WriteHeader(http.StatusMethodNotAllowed)
					return
				}
				if strings.TrimSuffix(r.URL.Path, "/") == "/example-bucket" && r.URL.Query().Get("list-type") == "2" {
					_, _ = io.WriteString(w, "<ListBucketResult>")
					var keys []string
					for key := range objects {
						if strings.HasPrefix(key, r.URL.Query().Get("prefix")) && key > r.URL.Query().Get("start-after") {
							keys = append(keys, key)
						}
					}
					slices.Sort(keys)
					for _, key := range keys {
						_, _ = io.WriteString(w, "<Contents><Key>")
						_ = xml.EscapeText(w, []byte(key))
						_, _ = fmt.Fprintf(w, "</Key><Size>%d</Size></Contents>", len(objects[key]))
					}
					_, _ = io.WriteString(w, "</ListBucketResult>")
					return
				}
				key, ok := strings.CutPrefix(r.URL.Path, "/example-bucket/")
				body, present := objects[key]
				if !ok || !present {
					http.NotFound(w, r)
					return
				}
				gets = append(gets, key)
				w.Header().Set("Content-Length", fmt.Sprint(len(body)))
				_, _ = io.WriteString(w, body)
			}))
			t.Cleanup(server.Close)
			backend, err := s3.New(s3.Config{
				Endpoint: server.URL, Region: "test-region", Bucket: "example-bucket",
				PathStyle: true, HTTPClient: server.Client(),
				Credentials: s3.StaticProvider{Credentials: s3.Credentials{
					AccessKeyID: "synthetic-access", SecretAccessKey: "synthetic-secret",
				}},
			})
			if err != nil {
				t.Fatal(err)
			}
			checkpoint := filepath.Join(t.TempDir(), "checkpoint.json")
			var accepted []ingest.AcceptedEvent
			restart := func() *objectstore.Collector {
				t.Helper()
				cp, err := collector.NewFileStore(checkpoint)
				if err != nil {
					t.Fatal(err)
				}
				col, err := objectstore.New(backend, objectstore.NewK8sAuditSignal(k8saudit.NewProcessor()),
					cp, objectstore.Options{
						Layout: objectstore.LayoutRecorder, Lookback: trial.lookback,
						Now: func() time.Time { return clock }, MaxObjects: 2,
						LogMaxRecordAge: 6 * time.Hour,
						OnAccepted:      func(event ingest.AcceptedEvent) { accepted = append(accepted, event) },
						Scope: objectstore.CheckpointScope{
							Provider: "tailscale", Tailnet: "example.com", Signal: "k8s_audit",
							Feed: objectstore.FeedID("example recorder feed"),
						},
					})
				if err != nil {
					t.Fatal(err)
				}
				return col
			}
			collect := func(col *objectstore.Collector) *telemetrytest.Recorder {
				t.Helper()
				rec := telemetrytest.New()
				if err := col.Collect(t.Context(), rec.Emitter()); err != nil {
					t.Fatal(err)
				}
				return rec
			}
			first := restart()
			if got := len(collect(first).MetricPoints(sessionMetric)); got != 0 {
				t.Fatalf("empty placeholder produced %d session metrics, want 0", got)
			}

			// A later audit request moves the cursor forward while the recording is still
			// empty. In one case it moves outside the listing overlap entirely.
			clock = clock.Add(10 * time.Second)
			swap(eventKey, fmt.Sprintf(`{"event":{"type":"kubernetes-api-request","timestamp":%d,"request":{"method":"GET","path":"/api/v1/pods"}}}`, eventAt.Unix()))
			if got := len(collect(first).MetricPoints("tailscale.k8s.api.requests")); got != 1 {
				t.Fatalf("while the recording was pending, got %d API request metrics, want 1", got)
			}
			mu.Lock()
			gotBeforeRetry := slices.Clone(gets)
			mu.Unlock()
			if want := []string{castKey, emptyEventKey, eventKey}; !slices.Equal(gotBeforeRetry, want) {
				t.Fatalf("initial GETs = %v, want %v with no immediate retry", gotBeforeRetry, want)
			}

			clock = clock.Add(2 * time.Minute)
			swap(castKey, header+"\n"+`[1,"o","synthetic frame"]`+"\n")
			accepted = nil
			recovered := collect(restart())
			points := recovered.MetricPoints(sessionMetric)
			if len(points) != 1 || points[0].Value != 1 || points[0].Attrs["tailscale.k8s.session_type"] != "exec" {
				t.Fatalf("populated recording after restart produced session metrics %v, want one exec start", points)
			}
			logs := recovered.LogRecords()
			if len(logs) != 1 || logs[0].EventName != sessionLog || !logs[0].Timestamp.Equal(start) {
				t.Fatalf("populated recording after restart produced logs %v, want one session start at %v", logs, start)
			}
			if len(accepted) == 0 || !accepted[0].EventTime.Equal(start) || !accepted[0].CaptureTime.Equal(start) {
				t.Fatalf("accepted timestamps = %v, want event and capture times from the .cast key at %v", accepted, start)
			}

			// Later uploads replace the object in place. Neither a new frame nor a restart
			// should generate a second session-start signal for that key.
			clock = clock.Add(2 * time.Minute)
			swap(castKey, header+"\n"+`[2,"o","second synthetic frame"]`+"\n")
			rewritten := collect(restart())
			if got := len(rewritten.MetricPoints(sessionMetric)); got != 0 || len(rewritten.LogRecords()) != 0 {
				t.Fatalf("later rewrite produced %d session metrics and %d logs, want neither", got, len(rewritten.LogRecords()))
			}
			mu.Lock()
			gotAfterRewrite := slices.Clone(gets)
			mu.Unlock()
			if want := append(gotBeforeRetry, castKey); !slices.Equal(gotAfterRewrite, want) {
				t.Fatalf("GETs after rewrite = %v, want %v with one recorder retry and no repeated audit GETs", gotAfterRewrite, want)
			}
		})
	}
}
