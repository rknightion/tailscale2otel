package app

import (
	"bytes"
	"encoding/json"
	"testing"
	"testing/synctest"

	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

type replayIDs struct{ TraceID, SpanID string }

type replaySignal struct {
	Name, EventName string
	replayIDs
	SpanContext replayIDs
	Links       []struct{ SpanContext replayIDs }
}

func replaySignals(t *testing.T, sink *testIngressSink) []replaySignal {
	t.Helper()
	d := json.NewDecoder(bytes.NewReader(sink.Bytes()))
	var out []replaySignal
	for d.More() {
		var s replaySignal
		if err := d.Decode(&s); err != nil {
			t.Fatal(err)
		}
		if s.Name != "" || s.EventName != "" {
			out = append(out, s)
		}
	}
	return out
}

func TestIngressWALTraceAcrossRestart(t *testing.T) {
	for _, webhook := range []bool{true, false} {
		t.Run(map[bool]string{true: "webhook", false: "stream"}[webhook], func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				opts := cadenceOptions{interval: testIngressInterval, dir: t.TempDir(), noWorker: true, telemetry: func(o *telemetry.Options) { o.TracingEnabled = true }}
				seed := newCadenceFixture(t, opts)
				seed.admit(t, 1, webhook)
				if err := seed.app.ingressWAL.wal.Close(); err != nil {
					t.Fatal(err)
				}
				seed.abandon()
				var received replayIDs
				for _, s := range replaySignals(t, seed.sink) {
					if s.SpanContext.TraceID != "" {
						received = s.SpanContext
					}
				}
				if received.SpanID == "" {
					t.Fatal("missing receiver span")
				}

				opts.noWorker = false
				restart := newCadenceFixture(t, opts)
				restart.waitCompletion(t, testIngressInterval, 6)
				if err := restart.close(); err != nil {
					t.Fatal(err)
				}
				var replay replayIDs
				var events []replayIDs
				for _, s := range replaySignals(t, restart.sink) {
					if s.Name == "ingress.replay" {
						if len(s.Links) != 1 || s.Links[0].SpanContext != received || s.SpanContext.TraceID == received.TraceID {
							t.Fatalf("replay should link to receipt in a distinct trace: %+v", s)
						}
						replay = s.SpanContext
					}
					if s.EventName != "" {
						events = append(events, s.replayIDs)
					}
				}
				if replay.SpanID == "" {
					t.Fatal("missing replay span after durable receiver restart")
				}
				if len(events) == 0 {
					t.Fatal("missing replay log")
				}
				for _, ids := range events {
					if ids != replay {
						t.Fatalf("log IDs %+v do not match replay %+v", ids, replay)
					}
				}
			})
		})
	}
}
