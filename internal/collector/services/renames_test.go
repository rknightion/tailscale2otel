package services

import (
	"context"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/telemetry/pii"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
)

func TestServiceRenames(t *testing.T) {
	hosts := []tsapi.ServiceHost{{NodeID: "node-1", ApprovalLevel: "approved:auto", Configured: "ready"}}
	api := &fakeAPI{hosts: map[string][]tsapi.ServiceHost{"svc:old": hosts, "svc:new": hosts}}
	c := New(api, 0, WithCollectHosts(true))
	rec := telemetrytest.New()
	poll := func(svcs ...tsapi.VIPService) {
		t.Helper()
		api.svcs = svcs
		if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
			t.Fatal(err)
		}
	}
	checkSeries := func(name string) {
		t.Helper()
		for _, metric := range []string{metricPorts, metricHostInfo, metricHosts, docHostCount.Name, docEligible.Name, docValidUntil.Name} {
			pts := rec.MetricPoints(metric)
			if len(pts) != 1 || pts[0].Attrs[attrName] != name || pts[0].Attrs[attrServiceID] != "" || pts[0].Attrs[attrPreviousName] != "" {
				t.Errorf("%s snapshot = %+v", metric, pts)
			}
		}
	}
	poll(tsapi.VIPService{ID: "one", Name: "svc:old"})
	checkSeries("svc:old")
	// A second tailnet may use the same ID for a different service.
	other := &fakeAPI{svcs: []tsapi.VIPService{{ID: "one", Name: "svc:other"}}}
	if err := New(other, 0).Collect(t.Context(), rec.Emitter()); err != nil {
		t.Fatal(err)
	}
	poll(tsapi.VIPService{Name: "svc:old"})
	api.svcErr = context.DeadlineExceeded
	if err := c.Collect(t.Context(), rec.Emitter()); err == nil {
		t.Fatal("expected list error")
	}
	api.svcErr = nil
	poll(tsapi.VIPService{ID: "one", Name: "svc:new"})
	checkSeries("svc:new")
	// Repeats, replacements and legacy responses must not create transitions.
	poll(tsapi.VIPService{ID: "one", Name: "svc:new"})
	poll(tsapi.VIPService{ID: "two", Name: "svc:new"})
	poll(tsapi.VIPService{ID: "one", Name: "svc:other"})
	poll(tsapi.VIPService{Name: "svc:before"})
	poll(tsapi.VIPService{Name: "svc:after"})
	if pts := rec.MetricPoints(metricPorts); len(pts) != 1 || pts[0].Attrs[attrName] != "svc:after" {
		t.Errorf("legacy service points = %+v", pts)
	}
	poll()
	poll(tsapi.VIPService{ID: "one", Name: "svc:again"})
	logs := rec.LogRecords()
	if len(logs) != 1 || logs[0].EventName != "tailscale.service.renamed" || logs[0].Attrs[attrServiceID] != "one" || logs[0].Attrs[attrPreviousName] != "svc:old" || logs[0].Attrs[attrName] != "svc:new" {
		t.Fatalf("rename events = %+v", logs)
	}
}

func TestServiceRenamePrivacy(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		api := &fakeAPI{}
		c := New(api, 0, WithPerEntity(enabled))
		rec := telemetrytest.NewWithPII(pii.Categories{pii.CatServiceAddrs: false})
		for _, name := range []string{"svc:first", "svc:second"} {
			api.svcs = []tsapi.VIPService{{ID: "opaque", Name: name}}
			if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
				t.Fatal(err)
			}
		}
		logs := rec.LogRecords()
		if !enabled {
			if len(logs) != 0 {
				t.Errorf("per-service disabled: %+v", logs)
			}
			continue
		}
		if len(logs) != 1 {
			t.Fatalf("expected one redacted rename, got %+v", logs)
		}
		for _, key := range []string{attrServiceID, attrName, attrPreviousName} {
			if _, ok := logs[0].Attrs[key]; ok {
				t.Errorf("unfiltered attribute %q", key)
			}
		}
		if strings.Contains(logs[0].Body, "svc:") || strings.Contains(logs[0].Body, "opaque") {
			t.Errorf("unfiltered body %q", logs[0].Body)
		}
	}
}
