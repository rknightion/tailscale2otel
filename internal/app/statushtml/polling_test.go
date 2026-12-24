package statushtml_test

import (
	"bytes"
	"io"
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/app/eventsdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/eventshtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowhtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowsdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statusdata"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statushtml"
)

// pollerGuardSubstring names one exact construct createPoller (#328) relies
// on for an acceptance criterion, plus how many times it must appear. Most
// guards are checked by presence alone, but the stale-response gate
// (mySeq <= maxSeenSeq) is written once in the success path and once in the
// error path — a mutation that deletes only the success-path copy would
// slip past a bare Contains check (the error-path copy still matches),
// which is exactly the "passes with the guard half-gone" shape this repo's
// vacuous-assertion history warns about. Counting occurrences closes that
// gap; see TestRender_PollerGuardsPresent's negative-testing pass, which
// deleted exactly one of the two copies to confirm this catches it.
type pollerGuardSubstring struct {
	text  string
	count int
}

var pollerGuardSubstrings = []pollerGuardSubstring{
	// single-flight: a tick that lands mid-flight is folded into the next
	// scheduled tick rather than firing a second concurrent request.
	{"if (inFlight) { scheduleNext(baseMs); return; }", 1},
	// per-call timeout via AbortController.
	{`var timeoutId = controller ? setTimeout(function(){ timedOut = true; controller.abort(); }, timeoutMs) : null;`, 1},
	// capped exponential backoff on failure.
	{"backoffMs = baseMs > 0 ? Math.min(maxMs, Math.max(baseMs, backoffMs * 2)) : baseMs;", 1},
	// hidden tabs stop periodic work.
	{`document.addEventListener("visibilitychange", function(){`, 1},
	// recovery refreshes immediately and resets backoff (only while
	// periodic polling is actually enabled).
	{"} else if (!paused){", 1},
	// stale responses cannot overwrite newer state (sequence-number gate),
	// once per settle path (success, error).
	{"if (mySeq <= maxSeenSeq) return;", 2},
}

// TestRender_PollerGuardsPresent asserts every construct #328 requires is
// present verbatim, and exactly as many times as expected, in the rendered
// page — not merely a same-shaped paraphrase, and not merely "at least
// once" for the two-copy stale-response gate. Each entry here was deleted
// individually as part of this change's negative-testing pass to confirm
// this test fails for the right reason before being restored.
func TestRender_PollerGuardsPresent(t *testing.T) {
	var buf bytes.Buffer
	if err := statushtml.Render(&buf, statusdata.Status{RefreshMs: 3000}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	out := buf.String()
	for _, want := range pollerGuardSubstrings {
		if got := strings.Count(out, want.text); got != want.count {
			t.Errorf("rendered page has %d occurrence(s) of poller guard %q, want %d", got, want.text, want.count)
		}
	}
}

// TestRender_StatusPollerWiring asserts the status page actually routes its
// polling through statusPoller rather than a bare setInterval/refresh() —
// the fetch is split into fetchStatus/applyStatus, the poller is
// constructed against /api/status.json with the configured refresh
// interval, and every former direct refresh() call site (refresh-now
// button, RDNS purge, the tailnet selector, pause/resume, initial load) now
// goes through the poller's start()/stop()/kick() instead. The old
// pollTimer/startPolling/setInterval(refresh path must be gone entirely —
// their survival alongside the new code would mean two competing pollers.
func TestRender_StatusPollerWiring(t *testing.T) {
	var buf bytes.Buffer
	if err := statushtml.Render(&buf, statusdata.Status{RefreshMs: 3000}); err != nil {
		t.Fatalf("Render: %v", err)
	}
	out := buf.String()
	for _, want := range []string{
		"function fetchStatus(signal){",
		"fetch('/api/status.json',{cache:'no-store', signal:signal})",
		"function applyStatus(d){",
		"var statusPoller = createPoller({",
		"fetchFn: fetchStatus,",
		"onResult: applyStatus,",
		// refresh-now button: an explicit user request always fetches now.
		"rn.addEventListener('click', function(){ statusPoller.kick(); });",
		// RDNS purge success: the cache changed, so the next render must
		// reflect it immediately rather than waiting for the next tick
		// (without rewriting unchanged text for screen readers).
		"if(m){ var next='purged '+d.purged+' entr'+(d.purged===1?'y':'ies'); if(m.textContent!==next) m.textContent=next; } statusPoller.kick(); })",
		// tailnet selector: switching the view re-fetches for the new scope.
		"syncTailnetURL();\n    statusPoller.kick();",
		// pause/resume: Pause stops the periodic poller outright; Resume
		// fetches immediately (kick) and re-arms the periodic timer (start).
		"if(paused){ statusPoller.stop(); if(btn) btn.textContent='Resume'; }",
		"else { if(btn) btn.textContent='Pause'; statusPoller.kick(); statusPoller.start(); }",
		// initial load: one immediate fetch, then the periodic timer starts.
		"statusPoller.kick();\n  statusPoller.start();\n  setInterval(tickFreshness, 1000);",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
	for _, unwanted := range []string{
		"function startPolling(",
		"pollTimer",
		"setInterval(refresh,",
	} {
		if strings.Contains(out, unwanted) {
			t.Errorf("rendered page still contains the pre-#328 construct %q", unwanted)
		}
	}
}

func extractRenderedPoller[T any](t *testing.T, render func(io.Writer, T) error, data T) string {
	t.Helper()
	var buf bytes.Buffer
	if err := render(&buf, data); err != nil {
		t.Fatalf("Render %T: %v", data, err)
	}
	const start = "function createPoller(opts){"
	_, rest, found := strings.Cut(buf.String(), start)
	if !found || strings.Contains(rest, start) {
		t.Fatalf("rendered %T must contain exactly one createPoller definition", data)
	}
	const end = "\n}\n"
	body, _, found := strings.Cut(rest, end)
	if !found {
		t.Fatalf("rendered %T missing end of createPoller definition", data)
	}
	return start + body + end
}

// TestPollerHelperIdenticalAcrossPages checks the poller emitted inline by
// each renderer, not the source used to construct the templates.
func TestPollerHelperIdenticalAcrossPages(t *testing.T) {
	statusBlock := extractRenderedPoller(t, statushtml.Render, statusdata.Status{RefreshMs: 5000})
	flowBlock := extractRenderedPoller(t, flowhtml.Render, flowsdata.Page{RefreshMs: 5000})
	eventsBlock := extractRenderedPoller(t, eventshtml.Render, eventsdata.Page{RefreshMs: 5000})

	if statusBlock != flowBlock {
		t.Errorf("createPoller in statushtml and flowhtml have diverged")
	}
	if statusBlock != eventsBlock {
		t.Errorf("createPoller in statushtml and eventshtml have diverged")
	}
}
