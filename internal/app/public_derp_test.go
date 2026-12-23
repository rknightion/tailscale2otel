package app

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/config"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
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
		before := len(rec.LogRecords())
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
		for _, event := range rec.LogRecords()[before:] {
			if event.Timestamp.IsZero() || !event.Timestamp.Equal(inventory.last) {
				t.Errorf("DERP event timestamp = %v, want accepted map time %v", event.Timestamp, inventory.last)
			}
		}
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
		go new(publicInventory).run(ctx, collector.NewMemoryStore(), rec.Emitter(), slog.New(slog.DiscardHandler), time.Hour, transport)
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

func TestPublicDERPDeviceCorrelation(t *testing.T) {
	const reports = `"East":{"latencyMs":12,"preferred":true},"West":{"latencyMs":21},"Private":{"latencyMs":7}`
	for _, tc := range []struct {
		name, tailnet, body string
		enabled, mixed      bool
		east, west          string
	}{
		{"unlisted", "custom.example", firstMap, true, false, "", ""},
		{"disabled", "example.com", firstMap, false, false, "", ""},
		{"failed refresh", "example.com", "{}", true, false, "", ""},
		{"rename and first omission", "example.com", movedMap, true, false, "active", "pending"},
		{"mixed aliases", "example.com", movedMap, true, true, "overlap", "pending"},
		{"confirmed absence", "example.com", movedMap, true, false, "active", "retired"},
		{"name reuse", "example.com", strings.Replace(movedMap, "North", "West", 1), true, false, "active", "ambiguous"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			latency := reports
			if tc.mixed {
				latency += `,"North":{"latencyMs":18}`
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != "/api/v2/tailnet/example.com/devices" || r.URL.Query().Get("fields") != "all" {
					http.NotFound(w, r)
					return
				}
				_, _ = fmt.Fprintf(w, `{"devices":[{"id":"device-a","hostname":"node-a","clientConnectivity":{"latency":{%s}}}]}`, latency)
			}))
			defer srv.Close()
			cfg := config.Default()
			cfg.Tailscale.Tailnet = tc.tailnet
			cfg.SelfObservability.Enabled = false
			cfg.Collectors.Devices.CollectDeviceInvites = false
			cfg.Cardinality.PerEntity.Device = false
			cfg.PublicDERP.Enabled = tc.enabled
			cfg.PublicDERP.DefaultMapTailnets = []string{"example.com"}
			rec := telemetrytest.New()
			a := baseTestApp(t, cfg, srv.URL, rec)
			defer func() {
				if err := a.Close(t.Context()); err != nil {
					t.Error(err)
				}
			}()
			store := collector.NewMemoryStore()
			poll := func(body string) {
				t.Helper()
				client := &http.Client{Transport: derpResponse(func(*http.Request) *http.Response {
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}
				})}
				got := a.derpInventory.refresh(t.Context(), client, store, rec.Emitter())
				if (body == "{}" && got != "invalid_map") || (body != "{}" && got != "") {
					t.Fatalf("refresh: %q", got)
				}
			}
			poll(firstMap)
			poll(tc.body)
			if tc.west == "retired" || tc.west == "ambiguous" {
				poll(tc.body)
				var restored publicInventory
				restored.restore(store)
				if restored.regions[2].Retired == 0 || restored.regions.nameIndex()["East"].ID != "1" {
					t.Fatal("retirement or rename lost on restart")
				}
			}
			for _, entry := range a.runtimes[0].registry.Entries() {
				if entry.Collector.Name() == "devices" {
					if err := entry.Collector.(collector.SnapshotCollector).Collect(t.Context(), rec.Emitter()); err != nil {
						t.Fatal(err)
					}
				}
			}
			states := map[string]string{"East": tc.east, "West": tc.west, "Private": "unknown"}
			if tc.mixed {
				states["North"] = "overlap"
			}
			for _, metric := range []string{"devices", "preferred", "latency_min"} {
				points := rec.MetricPoints("tailscale.derp.region." + metric)
				if len(points) != len(states) {
					t.Fatalf("%s points = %v", metric, points)
				}
				seen := map[string]bool{}
				for _, pt := range points {
					region := pt.Attrs["tailscale.derp.region"]
					state, ok := states[region]
					if !ok || seen[region] {
						t.Fatalf("unexpected or repeated region %q", region)
					}
					seen[region] = true
					if tc.east == "" {
						if len(pt.Attrs) != 1 {
							t.Fatalf("ineligible scope: %v", pt.Attrs)
						}
						continue
					}
					id := map[string]string{"East": "1", "North": "1", "West": "2"}[region]
					if state == "ambiguous" {
						id = ""
					}
					if pt.Attrs["tailscale.derp.match"] != state || pt.Attrs["tailscale.derp.region_id"] != id {
						t.Errorf("%s %s: got %v, want %s/%s", metric, region, pt.Attrs, state, id)
					}
					if metric == "devices" && pt.Value != 1 || metric == "preferred" && region == "East" && pt.Value != 1 || metric == "latency_min" && region == "West" && pt.Value != 0.021 {
						t.Errorf("rollup changed: %+v", pt)
					}
				}
			}
		})
	}
}

func TestPublicDERPHistoryBounds(t *testing.T) {
	var previous publicMap
	for _, name := range []string{"A", "B", "C", "D", "E", "F", "D", "F"} {
		next := publicMap{1: {Name: name}}
		previous.compare(next)
		previous = next
	}
	if got := previous[1].Aliases; !slices.Equal(got, []string{"D", "E", "C", "B"}) {
		t.Fatalf("aliases = %v", got)
	}
	for i := range 9 {
		next := publicMap{2: {Name: "Other"}}
		previous.compare(next)
		previous = next
		got := next.nameIndex()["D"].State
		if (i == 0 && got != "pending") || (i > 0 && i < 8 && got != "retired") || (i == 8 && got != "") {
			t.Fatalf("absence %d: %q", i+1, got)
		}
	}
}
