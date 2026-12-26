package statushtml_test

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/app/eventsdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/eventshtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowhtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowsdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statusdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statushtml"
)

// Run each rendered page with deferred fetches and a deterministic clock.
func TestManualRefreshDuringFetch(t *testing.T) {
	for _, page := range []string{"events", "events-live", "flows", "status"} {
		t.Run(page, func(t *testing.T) {
			var buf bytes.Buffer
			var err error
			switch page {
			case "events":
				err = eventshtml.Render(&buf, eventsdata.Page{})
			case "events-live":
				err = eventshtml.Render(&buf, eventsdata.Page{RefreshMs: 5000})
			case "flows":
				err = flowhtml.Render(&buf, flowsdata.Page{RefreshMs: 5000})
			case "status":
				err = statushtml.Render(&buf, statusdata.Status{RefreshMs: 5000})
			}
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "testdata/refresh.cjs", page)
			cmd.Stdin = &buf
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("running page: %v\n%s", err, out)
			}
		})
	}
}

// TestRollupLastExportFailingRefresh runs the rendered status page scripts in
// Node VM to verify the live /api/status.json refresh transitions for AC1/AC2:
// failing with prior success, failing with no prior success, and recovery.
func TestRollupLastExportFailingRefresh(t *testing.T) {
	for _, tc := range []struct {
		mode   string
		status statusdata.Status
	}{
		{
			mode:   "initial-healthy",
			status: statusdata.Status{RefreshMs: 5000},
		},
		{
			mode: "initial-failing",
			status: statusdata.Status{
				RefreshMs: 5000,
				Delivery: []statusdata.DeliverySignal{
					{Signal: "metrics", Failures: 3, ConsecutiveFailures: 3, Failing: true, LastErrorClass: "timeout"},
				},
			},
		},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			var buf bytes.Buffer
			if err := statushtml.Render(&buf, tc.status); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "testdata/rollup_export.cjs", tc.mode)
			cmd.Stdin = &buf
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("running page: %v\n%s", err, out)
			}
		})
	}
}

func TestGraphTooltipEscape(t *testing.T) {
	for _, tc := range []struct {
		name, script string
		render       func(*bytes.Buffer) error
	}{
		{"status", "testdata/status_dom.cjs", func(buf *bytes.Buffer) error {
			return statushtml.Render(buf, statusdata.Status{RefreshMs: 5000, RDNS: statusdata.RDNSInfo{Enabled: true}})
		}},
		{"topology", "../flowhtml/testdata/flow_controls.cjs", func(buf *bytes.Buffer) error {
			return flowhtml.Render(buf, flowsdata.Page{RefreshMs: 5000})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			if err := tc.render(&buf); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", tc.script, "tooltip-escape")
			cmd.Stdin = &buf
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("running tooltip check: %v\n%s", err, out)
			}
		})
	}
}

func TestStatusHTML_CollectorsA11y(t *testing.T) {
	var buf bytes.Buffer
	err := statushtml.Render(&buf, statusdata.Status{
		RefreshMs: 5000,
		Collectors: []statusdata.CollectorStatus{{
			Name:          "devices",
			HasRun:        true,
			LastSuccess:   true,
			OutcomeSeries: []bool{true, false, true},
			Description:   "Lists every tailnet device and refreshes the enrichment cache.",
			Metrics: []statusdata.MetricBrief{
				{Name: "tailscale.device.online", Description: "1 if the device is online."},
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/collectors_a11y.cjs")
	cmd.Stdin = &buf
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("running collectors a11y script: %v\n%s", err, out)
	}
}

func TestStatusLiveRebuildHealthLinksAndDeliveryLosses(t *testing.T) {
	var buf bytes.Buffer
	if err := statushtml.Render(&buf, statusdata.Status{
		RefreshMs: 5000,
		RDNS:      statusdata.RDNSInfo{Enabled: true},
	}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/status_dom.cjs")
	cmd.Stdin = &buf
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("running status DOM checks: %v\n%s", err, out)
	}
}
