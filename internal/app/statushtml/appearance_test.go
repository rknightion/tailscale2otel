package statushtml_test

import (
	"bytes"
	"context"
	"io"
	"os/exec"
	"regexp"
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

func TestRender_SparklineStrokeFollowsTheme(t *testing.T) {
	var buf bytes.Buffer
	if err := statushtml.Render(&buf, statusdata.Status{}); err != nil {
		t.Fatalf("render status: %v", err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/spark_theme.cjs")
	cmd.Stdin = &buf
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("spark theme check failed: %v\n%s", err, out)
	}
}

// Guards delivery of the inline fallback on every page; what it paints is checked
// by browser emulation.
func TestRender_ForcedColorsFallback(t *testing.T) {
	query := regexp.MustCompile(`@media\s*\(\s*forced-colors\s*:\s*active\s*\)\s*\{`)
	for name, render := range map[string]func(io.Writer) error{
		"status": func(w io.Writer) error { return statushtml.Render(w, statusdata.Status{}) },
		"events": func(w io.Writer) error { return eventshtml.Render(w, eventsdata.Page{}) },
		"flows":  func(w io.Writer) error { return flowhtml.Render(w, flowsdata.Page{}) },
	} {
		t.Run(name, func(t *testing.T) {
			var out strings.Builder
			if err := render(&out); err != nil {
				t.Fatalf("render: %v", err)
			}
			if !query.MatchString(out.String()) {
				t.Error("page has no forced-colors fallback")
			}
		})
	}
}
