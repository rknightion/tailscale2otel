package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

type derpResponse func(*http.Request) *http.Response

func (r derpResponse) RoundTrip(req *http.Request) (*http.Response, error) { return r(req), nil }

const firstMap = `{"Regions":{"1":{"RegionID":1,"RegionName":"East","RegionCode":"a","Latitude":10,"Longitude":20,"Nodes":[{"RegionID":1,"HostName":"private.invalid"}]},"2":{"RegionID":2,"RegionName":"West","RegionCode":"b","Nodes":[{"RegionID":2}]}}}`
const movedMap = `{"Regions":{"1":{"RegionID":1,"RegionName":"North","RegionCode":"c","Latitude":30,"Longitude":20,"Nodes":[{"RegionID":1}]}}}`

func TestPublicDERPReplay(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.json")
	rec := telemetrytest.New()
	// Reopen the real file checkpoint on every tick to exercise restart continuity.
	poll := func(body, want string) {
		t.Helper()
		store, err := collector.NewFileStore(file)
		if err != nil {
			t.Fatal(err)
		}
		var inventory publicInventory
		inventory.restore(store)
		last := inventory.last
		client := &http.Client{Transport: derpResponse(func(req *http.Request) *http.Response {
			if req.URL.String() != "https://controlplane.tailscale.com/derpmap/default" || req.Method != "GET" || req.Header.Get("Authorization") != "" || req.Header.Get("Cookie") != "" {
				t.Fatal("expected anonymous public GET")
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
		})}
		if got := inventory.refresh(t.Context(), client, store, rec.Emitter()); got != want {
			t.Fatalf("refresh result %q want %q", got, want)
		}
		inventory.report(rec.Emitter())
		if want != "" && (last.IsZero() || !inventory.last.Equal(last)) {
			t.Fatal("failed refresh changed freshness")
		}
		if keys := store.Keys(); len(keys) != 1 || collector.ShardKey(keys[0]) != "public_derp" {
			t.Fatalf("checkpoint count = %d, want one process shard", len(keys))
		}
	}
	poll(firstMap, "")
	if len(rec.LogRecords()) != 0 {
		t.Fatal("baseline produced events")
	}
	poll(movedMap, "")
	poll(`{"Regions":{}}`, "invalid_map")
	poll(strings.Repeat(" ", 256*1024+1), "size")
	poll(`{"Regions":{"2":{"RegionID":1,"RegionName":"A","RegionCode":"a","Nodes":[{"RegionID":1}]}}}`, "invalid_map")
	if pts := rec.MetricPoints("tailscale2otel.derp.inventory.refresh_success"); len(pts) != 1 || pts[0].Value != 0 {
		t.Fatalf("failed refresh gauge = %v", pts)
	}
	if pts := rec.MetricPoints("tailscale2otel.derp.inventory.last_success_timestamp"); len(pts) != 1 || pts[0].Value <= 0 {
		t.Fatalf("missing freshness = %v", pts)
	}
	if got := rec.LogRecords(); len(got) != 1 || got[0].EventName != "tailscale2otel.derp.inventory.change" || got[0].Attrs["tailscale.derp.region_id"] != "1" || got[0].Attrs["derp.change.kind"] != "changed" || got[0].Attrs["derp.change.fields"] != "name,code,coordinates" {
		t.Fatalf("move with provisional omission: %+v", got)
	}
	poll(movedMap, "")
	poll(movedMap, "")
	if got := rec.LogRecords(); len(got) != 2 || got[1].Attrs["derp.change.kind"] != "confirmed_absent" || got[1].Attrs["tailscale.derp.region_id"] != "2" {
		t.Fatalf("confirmed absence: %+v", got)
	}
	poll(firstMap, "")
	poll(movedMap, "")
	poll(firstMap, "")
	poll(movedMap, "")
	var added, absent int
	for _, event := range rec.LogRecords() {
		if strings.Contains(fmt.Sprint(event), "private.invalid") {
			t.Fatal("endpoint leaked")
		}
		switch event.Attrs["derp.change.kind"] {
		case "added":
			added++
		case "confirmed_absent":
			absent++
		}
	}
	if added != 1 || absent != 1 {
		t.Fatalf("reappearance did not clear pending absence: added=%d absent=%d", added, absent)
	}
}

func TestPublicDERPRunRejectsRedirect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		var calls atomic.Int32
		transport := derpResponse(func(req *http.Request) *http.Response {
			calls.Add(1)
			if deadline, ok := req.Context().Deadline(); !ok || time.Until(deadline) != 5*time.Second {
				t.Error("expected five-second request deadline")
			}
			return &http.Response{StatusCode: 302, Header: http.Header{"Location": []string{"https://other.invalid"}}, Body: http.NoBody}
		})
		rec := telemetrytest.New()
		go runPublicDERP(ctx, collector.NewMemoryStore(), rec.Emitter(), slog.New(slog.DiscardHandler), time.Hour, transport)
		synctest.Wait()
		if pts := rec.MetricPoints("tailscale2otel.derp.inventory.refresh_success"); len(pts) != 1 || pts[0].Value != 0 {
			t.Fatalf("redirect was not reported as failure: %v", pts)
		}
		time.Sleep(24*time.Hour - time.Second)
		synctest.Wait()
		if got := calls.Load(); got != 1 {
			t.Fatalf("followed redirect or retried early: %d requests", got)
		}
		time.Sleep(time.Second)
		synctest.Wait()
		if got := calls.Load(); got != 2 {
			t.Fatalf("daily refresh: got %d requests, want 2", got)
		}
	})
}
