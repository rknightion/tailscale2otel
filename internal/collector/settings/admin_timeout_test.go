package settings

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
)

func TestAdminConsoleTimeout(t *testing.T) {
	responses := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/tailnet/example.com/settings" {
			http.NotFound(w, r)
			return
		}
		select {
		case body := <-responses:
			if body == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			_, _ = io.WriteString(w, body)
		default:
			http.Error(w, "unexpected retry", http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	client, err := tsapi.NewClient(tsapi.Options{Tailnet: "example.com", BaseURL: srv.URL, APIKey: "testkey", MaxAttempts: 1, Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	rec := telemetrytest.New()
	c := New(client, 0, WithSnapshot(true))
	for i, tc := range []struct {
		wire      string
		seconds   *float64
		minutes   any
		snapshots int
	}{
		{"", nil, nil, 0},
		{`{}`, nil, nil, 1},
		{`{"adminConsoleSessionTimeoutMinutes":0}`, new(0.0), 0.0, 2},
		{"", nil, 0.0, 2},
		{`{"adminConsoleSessionTimeoutMinutes":180}`, new(10800.0), 180.0, 3},
		{`{"adminConsoleSessionTimeoutMinutes":180}`, new(10800.0), 180.0, 3},
		{`{"adminConsoleSessionTimeoutMinutes":181}`, new(10860.0), 181.0, 4},
		{`{}`, nil, nil, 5},
		{`{"adminConsoleSessionTimeoutMinutes":null}`, nil, nil, 5},
	} {
		select {
		case responses <- tc.wire:
		default:
			t.Fatal("previous response was not consumed")
		}
		err := c.Collect(t.Context(), rec.Emitter())
		if (err != nil) != (tc.wire == "") {
			t.Fatalf("tick %d: Collect error %v", i, err)
		}
		pts := rec.MetricPoints("tailscale.setting.admin_console_session_timeout")
		if tc.seconds == nil {
			if len(pts) != 0 {
				t.Fatalf("tick %d: unexpected timeout %+v", i, pts)
			}
		} else if len(pts) != 1 || pts[0].Unit != "s" || pts[0].Value != *tc.seconds {
			t.Fatalf("tick %d: want %v seconds, got %+v", i, *tc.seconds, pts)
		}
		logs := rec.LogRecords()
		if len(logs) != tc.snapshots {
			t.Fatalf("tick %d: got %d snapshots, want %d", i, len(logs), tc.snapshots)
		}
		if len(logs) == 0 {
			continue
		}
		last := logs[len(logs)-1]
		if last.EventName != EventSettingsSnapshot || last.Attrs["tailscale.snapshot.reason"] != "change" {
			t.Fatalf("tick %d: unexpected event %+v", i, last)
		}
		var body map[string]any
		if err := json.Unmarshal([]byte(last.Body), &body); err != nil {
			t.Fatal(err)
		}
		if v, ok := body["adminConsoleSessionTimeoutMinutes"]; v != tc.minutes || ok != (tc.minutes != nil) {
			t.Fatalf("tick %d: timeout %v present %v, want %v", i, v, ok, tc.minutes)
		}
	}
}
