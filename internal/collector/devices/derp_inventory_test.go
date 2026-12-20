package devices_test

import (
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v5/internal/enrich"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

// Synthetic public-map snapshots with the wire casing and nested nodes of
// /derpmap/default. Host names and addresses are reserved for examples.
const (
	inventoryEast = `"201":{"RegionID":201,"RegionCode":"ex-e","RegionName":"Example East","Latitude":15.5,"Longitude":20.5,"Nodes":[
	  {"Name":"201a","RegionID":201,"HostName":"relay-a.example.test","IPv4":"192.0.2.10","IPv6":"2001:db8::10","CanPort80":true},
	  {"Name":"201b","RegionID":201,"HostName":"relay-b.example.test","IPv4":"192.0.2.11"}
	]}`
	inventoryIsland = `"202":{"RegionID":202,"RegionCode":"ex-i","RegionName":"Example Island","Latitude":25.5,"Longitude":30.5,"Nodes":[{"Name":"202a","RegionID":202,"HostName":"relay-c.example.test"}]}`
	inventoryNorth  = `"203":{"RegionID":203,"RegionCode":"ex-n","RegionName":"Example North","Nodes":[{"Name":"203a","RegionID":203,"HostName":"relay-d.example.test"}]}`
	inventoryWest   = `"201":{"RegionID":201,"RegionCode":"ex-w","RegionName":"Example West","Latitude":35.5,"Longitude":40.5,"Nodes":[{"Name":"201a","RegionID":201,"HostName":"relay-e.example.test"}]}`

	inventoryInitial = `{"Regions":{` + inventoryEast + `,` + inventoryIsland + `}}`
	inventoryMoved   = `{"Regions":{` + inventoryWest + `,` + inventoryNorth + `}}`

	deviceReportsBefore = `{"devices":[
	  {"id":"device-a","hostname":"node-a","clientConnectivity":{"latency":{"Example East":{"latencyMs":12,"preferred":true},"Example Island":{"latencyMs":20}}}},
	  {"id":"device-b","hostname":"node-b","clientConnectivity":{"latency":{"Example East":{"latencyMs":18}}}}
	]}`
	deviceReportsAfter = `{"devices":[
	  {"id":"device-a","hostname":"node-a","clientConnectivity":{"latency":{"Example West":{"latencyMs":38},"Example Island":{"latencyMs":45,"preferred":true}}}},
	  {"id":"device-b","hostname":"node-b","clientConnectivity":{"latency":{"Example West":{"latencyMs":30},"Example Private":{"latencyMs":8}}}}
	]}`
)

type derpReplayInput struct {
	mapStatus int
	mapBody   string
	devices   string
}

func newDERPInventoryReplay(t *testing.T) (*httptest.Server, func(derpReplayInput)) {
	t.Helper()
	var reply atomic.Pointer[derpReplayInput]
	mux := http.NewServeMux()
	mux.HandleFunc("GET /derpmap/default", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "public map must be anonymous", http.StatusBadRequest)
			return
		}
		input := reply.Load()
		if input.mapStatus != 0 {
			w.WriteHeader(input.mapStatus)
		}
		_, _ = io.WriteString(w, input.mapBody)
	})
	mux.HandleFunc("GET /api/v2/tailnet/example.test/devices", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("fields") != "all" {
			http.Error(w, "expected fields=all", http.StatusBadRequest)
			return
		}
		_, _ = io.WriteString(w, reply.Load().devices)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	srv.Client().Timeout = 5 * time.Second
	return srv, func(input derpReplayInput) { reply.Store(&input) }
}

func TestDERPInventoryRefresh(t *testing.T) {
	srv, setReply := newDERPInventoryReplay(t)
	var inventory derpInventory
	const reorderedEast = `"201":{"Nodes":[
	  {"HostName":"relay-b.example.test","RegionID":201,"Name":"201b","IPv4":"192.0.2.11"},
	  {"HostName":"relay-a.example.test","RegionID":201,"Name":"201a","IPv4":"192.0.2.10","IPv6":"2001:db8::10","CanPort80":true}
	],"Longitude":20.5,"Latitude":15.5,"RegionName":"Example East","RegionCode":"ex-e","RegionID":201}`
	relocatedEast := strings.Replace(inventoryEast, `"Latitude":15.5`, `"Latitude":16.5`, 1)
	full := `{"Regions":{` + relocatedEast + `,` + inventoryIsland + `}}`
	partial := `{"Regions":{` + relocatedEast + `}}`

	for _, step := range []struct {
		name    string
		wire    string
		status  int
		wantErr bool
		want    map[int]derpInventoryChange
	}{
		{name: "failed first fetch", status: http.StatusServiceUnavailable, wantErr: true},
		{name: "first good map sets baseline", wire: inventoryInitial},
		{name: "regions, fields and nodes reorder", wire: `{"Regions":{` + inventoryIsland + `,` + reorderedEast + `}}`},
		{name: "coordinate change alone under same ID", wire: full, want: map[int]derpInventoryChange{201: {kind: "changed", cityLocation: true}}},
		{name: "one valid omission is provisional", wire: partial},
		{name: "source unavailable", status: http.StatusServiceUnavailable, wantErr: true},
		{name: "truncated map", wire: `{"Regions":{`, wantErr: true},
		{name: "empty map", wire: `{"Regions":{}}`, wantErr: true},
		{name: "invalid region alongside a valid one", wire: `{"Regions":{` + relocatedEast + `,"203":null}}`, wantErr: true},
		{name: "duplicate map field", wire: `{"Regions":{}, "Regions":{` + relocatedEast + `}}`, wantErr: true},
		{name: "mismatched ID", wire: strings.Replace(partial, `"201":`, `"999":`, 1), wantErr: true},
		{name: "recovery cancels pending retirement", wire: full},
		{name: "first absence after recovery", wire: partial},
		{name: "error cannot confirm retirement", status: http.StatusServiceUnavailable, wantErr: true},
		{name: "second valid absence confirms", wire: partial, want: map[int]derpInventoryChange{202: {kind: "retired"}}},
		{name: "repeated absence produces no duplicate event", wire: partial},
	} {
		t.Run(step.name, func(t *testing.T) {
			setReply(derpReplayInput{mapStatus: step.status, mapBody: step.wire})
			got, err := inventory.refresh(t.Context(), srv.Client(), srv.URL+"/derpmap/default")
			if (err != nil) != step.wantErr || !maps.Equal(got, step.want) {
				t.Fatalf("refresh = %v, %v; want changes %v and error = %t", got, err, step.want, step.wantErr)
			}
		})
	}
}

func TestDERPInventoryDeviceRollups(t *testing.T) {
	srv, setReply := newDERPInventoryReplay(t)
	client, err := tsapi.NewClient(tsapi.Options{
		Tailnet:    "example.test",
		BaseURL:    srv.URL,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewClient: %v", err)
	}
	collector := devices.New(client, enrich.NewDeviceCache(), time.Minute, false, false,
		devices.WithPerEntity(false), devices.WithDerpRegionRollup(true))
	rec := telemetrytest.New()
	var inventory derpInventory
	refresh := func(want map[int]derpInventoryChange) {
		t.Helper()
		got, err := inventory.refresh(t.Context(), srv.Client(), srv.URL+"/derpmap/default")
		if err != nil || !maps.Equal(got, want) {
			t.Fatalf("refresh = %v, %v; want %v", got, err, want)
		}
	}
	collect := func() map[string]derpInventoryObservation {
		t.Helper()
		if err := collector.Collect(t.Context(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		for _, name := range []string{
			"tailscale.derp.region.latency_min", "tailscale.derp.region.devices", "tailscale.derp.region.preferred",
		} {
			for _, p := range rec.MetricPoints(name) {
				if len(p.Attrs) != 1 || p.Attrs["tailscale.derp.region"] == "" {
					t.Fatalf("unexpected DERP rollup attributes: %v", p.Attrs)
				}
			}
		}
		return inventory.observations(rec)
	}

	setReply(derpReplayInput{mapBody: inventoryInitial, devices: deviceReportsBefore})
	refresh(nil)
	before := collect()

	setReply(derpReplayInput{mapBody: inventoryMoved, devices: deviceReportsAfter})
	refresh(map[int]derpInventoryChange{
		201: {kind: "changed", name: true, code: true, cityLocation: true},
		203: {kind: "added"},
	})
	refresh(map[int]derpInventoryChange{202: {kind: "retired"}})
	after := collect()

	beforeMove, beforeOK := comparableDERPPoll(before, 201)
	afterMove, afterOK := comparableDERPPoll(after, 201)
	if !beforeOK || beforeMove != (derpInventoryObservation{regionID: 201, devices: 2, preferred: 1, minDelay: 0.012}) ||
		!afterOK || afterMove != (derpInventoryObservation{regionID: 201, devices: 2, preferred: 0, minDelay: 0.030}) {
		t.Fatalf("before/after ID 201 = %+v, %+v", before, after)
	}
	if got := after["Example Island"]; got != (derpInventoryObservation{regionID: 202, retired: true, devices: 1, preferred: 1, minDelay: 0.045}) {
		t.Errorf("retired report = %+v", got)
	}
	if _, ok := comparableDERPPoll(after, 202); ok {
		t.Errorf("retired region is eligible for active comparison: %+v", after)
	}
	if got := after["Example Private"]; got != (derpInventoryObservation{devices: 1, minDelay: 0.008}) {
		t.Errorf("unmatched report = %+v", got)
	}

	mixedReports := strings.Replace(deviceReportsAfter, `"Example West":{"latencyMs":38}`, `"Example East":{"latencyMs":38}`, 1)
	setReply(derpReplayInput{mapBody: inventoryMoved, devices: mixedReports})
	mixed := collect()
	if got := mixed["Example East"]; got != (derpInventoryObservation{regionID: 201, devices: 1, minDelay: 0.038}) {
		t.Errorf("historical name did not resolve to moved region: %+v", mixed)
	}
	if _, ok := comparableDERPPoll(mixed, 201); ok {
		t.Errorf("multiple aliases must stay separate: %+v", mixed)
	}

	reusedName := strings.Replace(inventoryMoved, "Example North", "Example Island", 1)
	setReply(derpReplayInput{mapBody: reusedName, devices: deviceReportsAfter})
	refresh(map[int]derpInventoryChange{203: {kind: "changed", name: true}})
	if got := collect()["Example Island"]; got != (derpInventoryObservation{devices: 1, preferred: 1, minDelay: 0.045}) {
		t.Errorf("name reused by another region should be unresolved: %+v", got)
	}
}
