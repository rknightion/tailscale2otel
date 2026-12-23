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
