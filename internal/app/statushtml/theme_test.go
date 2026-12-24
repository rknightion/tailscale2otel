package statushtml_test

import (
	"bytes"
	"context"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/app/eventsdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/eventshtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowhtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowsdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statusdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statushtml"
)

// TestRender_ThemeToggleAccessibleNameAndState verifies AC1-AC4 across all
// three rendered console pages (Status, Events, Flow): #themeToggle exposes
// the accessible name "Dark theme", sets aria-pressed from the effective
// theme (stored localStorage choice or prefers-color-scheme) on first load,
// and updates aria-pressed on every click.
func TestRender_ThemeToggleAccessibleNameAndState(t *testing.T) {
	pages := []struct {
		name   string
		render func() (string, error)
	}{
		{
			name: "status",
			render: func() (string, error) {
				var buf bytes.Buffer
				err := statushtml.Render(&buf, statusdata.Status{RefreshMs: 5000})
				return buf.String(), err
			},
		},
		{
			name: "events",
			render: func() (string, error) {
				var buf bytes.Buffer
				err := eventshtml.Render(&buf, eventsdata.Page{RefreshMs: 5000})
				return buf.String(), err
			},
		},
		{
			name: "flows",
			render: func() (string, error) {
				var buf bytes.Buffer
				err := flowhtml.Render(&buf, flowsdata.Page{RefreshMs: 5000})
				return buf.String(), err
			},
		},
	}

	for _, tc := range pages {
		t.Run(tc.name, func(t *testing.T) {
			out, err := tc.render()
			if err != nil {
				t.Fatalf("render %s: %v", tc.name, err)
			}
			if !strings.Contains(out, `id="themeToggle"`) {
				t.Fatalf("%s missing #themeToggle element", tc.name)
			}
			if !strings.Contains(out, `aria-label="Dark theme"`) {
				t.Errorf("%s #themeToggle missing aria-label=\"Dark theme\"", tc.name)
			}

			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "testdata/theme_toggle.cjs", tc.name)
			cmd.Stdin = strings.NewReader(out)
			if cmdOut, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%s theme toggle script check failed: %v\n%s", tc.name, err, cmdOut)
			}
		})
	}
}
