package statushtml_test

import (
	"bytes"
	"context"
	"os/exec"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/app/statusdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statushtml"
)

// TestTableFiltersSurviveRefresh executes the rendered status page scripts in
// Node VM and verifies that active search text in #devTable and #cardTable
// filter inputs stays applied across rebuildDevices(), rebuildCardinality(),
// applyStatus(), periodic poll ticks, manual Refresh now clicks, and tailnet
// selector switches.
func TestTableFiltersSurviveRefresh(t *testing.T) {
	var buf bytes.Buffer
	err := statushtml.Render(&buf, statusdata.Status{
		RefreshMs: 1234,
		Tailnets: []statusdata.TailnetStatus{
			{Name: "alpha.example.test"},
			{Name: "beta.example.test"},
		},
		Devices: []statusdata.DeviceRow{
			{Name: "amber-node", Hostname: "amber-node", OS: "linux", User: "alice@example.test"},
			{Name: "indigo-node", Hostname: "indigo-node", OS: "darwin", User: "bob@example.test"},
		},
		Cardinality: statusdata.CardinalityInfo{
			Available: true,
			Total:     15,
			Series: []statusdata.SeriesRow{
				{Metric: "tailscale.amber.count", PromName: "tailscale_amber_count", Count: 10},
				{Metric: "tailscale.indigo.count", PromName: "tailscale_indigo_count", Count: 5},
			},
		},
	})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/filter_refresh.cjs")
	cmd.Stdin = &buf
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("table filter regression: %v\n%s", err, out)
	}
}
