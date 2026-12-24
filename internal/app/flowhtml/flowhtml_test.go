package flowhtml_test

import (
	"bytes"
	"context"
	"math"
	"os"
	"os/exec"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/app/flowhtml"
	"github.com/rknightion/tailscale2otel/v6/internal/app/flowsdata"
)

func render(t *testing.T, p flowsdata.Page) string {
	t.Helper()
	var buf bytes.Buffer
	if err := flowhtml.Render(&buf, p); err != nil {
		t.Fatalf("Render: %v", err)
	}
	// Handy when iterating on the page by eye: FLOWHTML_DUMP=/path/page.html.
	if dst := os.Getenv("FLOWHTML_DUMP"); dst != "" {
		if err := os.WriteFile(dst, buf.Bytes(), 0o600); err != nil {
			t.Fatalf("dump: %v", err)
		}
	}
	return buf.String()
}

func samplePage() flowsdata.Page {
	return flowsdata.Page{
		ServiceName: "tailscale2otel",
		Version:     "v2.3.4",
		Tailnets:    []string{"one.example.com", "two.example.com"},
		Tailnet:     "one.example.com",
		Retention:   "6h0m0s",
		RefreshMs:   5000,
	}
}

func TestRender_InjectsPageValues(t *testing.T) {
	out := render(t, samplePage())

	for _, want := range []string{
		"tailscale2otel", "v2.3.4", "6h0m0s",
		`"one.example.com"`, `"two.example.com"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page does not contain %q", want)
		}
	}
	// html/template pads a value interpolated into a JS context with spaces, so
	// match the assignment rather than an exact byte sequence.
	if !regexp.MustCompile(`REFRESH_MS\s*=\s*5000\s*;`).MatchString(out) {
		t.Error("the configured refresh interval did not reach the page")
	}
}

// html/template rewrites a value it cannot prove safe in a JS context to the
// literal "ZgotmplZ". On a page whose entire behavior is JavaScript, that is a
// silent break: the page loads and does nothing. Assert it never happens.
func TestRender_NoEscapingArtifacts(t *testing.T) {
	out := render(t, samplePage())
	for _, bad := range []string{"ZgotmplZ", "/* ZgotmplZ */", "%!"} {
		if strings.Contains(out, bad) {
			t.Errorf("template escaping artifact %q in the rendered page", bad)
		}
	}
}

// The page must render on an isolated tailnet with no route to the internet.
func TestRender_IsSelfContained(t *testing.T) {
	out := render(t, samplePage())
	for _, bad := range []string{
		`src="http`, `src='http`, `src="//`,
		`href="http`, `href='http`, `href="//`,
		"@import", "url(http", "url(//",
		"<link rel=\"stylesheet\"",
	} {
		if strings.Contains(out, bad) {
			t.Errorf("page fetches an external resource (%q)", bad)
		}
	}
}

// A single-tailnet deployment is the common case and must not render a selector
// with one option in it.
func TestRender_SingleTailnet(t *testing.T) {
	p := samplePage()
	p.Tailnets = []string{"solo.example.com"}
	out := render(t, p)
	if !strings.Contains(out, `"solo.example.com"`) {
		t.Error("the tailnet name is missing from the page")
	}
	if !strings.Contains(out, `id="tailnetWrap" style="display:none"`) {
		t.Error("the tailnet selector should start hidden; JS reveals it only for >1 tailnet")
	}
}

// A name from the control plane is not trusted input. It reaches both an HTML
// text node and a JS string literal, and must be escaped in both.
func TestRender_EscapesHostileNames(t *testing.T) {
	p := samplePage()
	p.Tailnets = []string{`</script><img src=x onerror=alert(1)>`}
	p.Tailnet = p.Tailnets[0]
	p.Version = `<script>alert(2)</script>`
	out := render(t, p)

	if strings.Contains(out, "<img src=x") {
		t.Error("a tailnet name escaped into live markup")
	}
	if strings.Contains(out, "<script>alert(2)</script>") {
		t.Error("the version string escaped into live markup")
	}
	// The closing tag must not be able to terminate the inline script block.
	if strings.Contains(out, `"</script>`) {
		t.Error("an injected value can close the script element")
	}
}

func TestRender_ZeroPage(t *testing.T) {
	// Everything empty: the shell must still be a complete document rather than
	// failing or half-rendering.
	out := render(t, flowsdata.Page{})
	if !strings.HasPrefix(out, "<!DOCTYPE html>") || !strings.Contains(out, "</html>") {
		t.Error("the zero page did not render a complete document")
	}
	// With no configured interval the page falls back to a sane poll cadence
	// rather than polling in a tight loop.
	if !regexp.MustCompile(`REFRESH_MS\s*=\s*5000\s*;`).MatchString(out) {
		t.Error("missing the refresh-interval fallback")
	}
}

// The policy section is a DIAGNOSTIC. The live data cannot distinguish a real
// gap in a policy from a subtlety this reading of it misses — subnet routers are
// the usual culprit — and Tailscale itself carried every connection the section
// reports. Language implying otherwise is the one thing that would make the
// feature actively harmful, so it is asserted rather than left to review.
func TestRender_PolicySectionIsNeverAccusatory(t *testing.T) {
	out := strings.ToLower(render(t, samplePage()))
	for _, bad := range []string{"violation", "violate", "breach", "unauthorized", "leak"} {
		if strings.Contains(out, bad) {
			t.Errorf("the page uses %q; the policy section reports leads, not findings", bad)
		}
	}
	for _, want := range []string{
		"diagnostic, not an audit",
		"idle is not dead",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the page is missing the caveat %q", want)
		}
	}
}

// An unexercised list is meaningless without the window it covers: several rules
// on a real tailnet legitimately go hours without firing.
func TestRender_UnexercisedRulesStateTheirWindow(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{`id="unexercisedWindow"`, "Widen the window"} {
		if !strings.Contains(out, want) {
			t.Errorf("the unexercised-rules list does not state its window (%q missing)", want)
		}
	}
}

// The path section's numbers only mean something if the page says what they
// count. Relayed CONNECTIONS and relayed BYTES differ by two orders of magnitude
// on real data — 11.6% of connections but 0.4% of bytes — because DERP carries
// the handshakes while bulk traffic goes direct. A reader who takes one figure
// for the other draws the opposite conclusion.
func TestRender_PathSectionSaysWhatItCounts(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`id="pathStrip"`,
		`id="tblPeerPaths"`,
		`id="derpRegions"`,
		"connections, not bytes",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the path section is missing %q", want)
		}
	}
}

// Region IDs are all Tailscale's API exposes — the DERP map endpoint is not
// served. Inventing names for them would be a guess an operator could act on, so
// the page shows the ID and says why.
func TestRender_DoesNotInventDERPRegionNames(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, "does not expose") {
		t.Error("the page does not explain why DERP regions are shown as IDs")
	}
	// A handful of the real region names, none of which we can justify printing.
	for _, name := range []string{"London", "Frankfurt", "Amsterdam", "Nuremberg"} {
		if strings.Contains(out, name) {
			t.Errorf("the page names DERP region %q; no API supplies that mapping", name)
		}
	}
}

// A peer reached over DERP is slower, not compromised. The section reports a
// property of the network, and must not read as a problem with the device.
func TestRender_PathSectionIsNotAlarming(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, "Relaying is not a failure") {
		t.Error("the path section does not say that a relayed peer is working, only slower")
	}
	for _, bad := range []string{"degraded peer", "bad peer", "broken peer"} {
		if strings.Contains(strings.ToLower(out), bad) {
			t.Errorf("the path section calls a relayed peer %q", bad)
		}
	}
}

func TestRender_ExplainsReporterTrustAndPrivacyOmissions(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		"Verified reporter",
		"reporter_node_id",
		"reporter_trust",
		"reporter_consistency",
		"Destination Logging",
		"observed completeness",
		"privacy-driven omissions",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the flow view is missing reporter/completeness contract %q", want)
		}
	}
}

// "Undecidable" is not "unexplained", and the page must say so where an operator
// reads it, not only in the Go doc comments.
// #296: server-side filtering and cursor pagination for the recent-connection
// list. The seven filter inputs and the load-more control are static markup
// (the page carries no per-request data — everything arrives from
// /api/flows.json), so asserting their exact rendered elements is not at risk
// of the template/JS duplication trap: there is exactly one place these tags
// are written.
func TestRender_RecentConnectionsHasSevenServerSideFilterInputs(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`id="filterDevice"`, `id="filterAddr"`, `id="filterService"`,
		`id="filterIdentity"`, `id="filterType"`, `id="filterVerdict"`, `id="filterPath"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("recent-connections filter input %q is missing from the rendered page", want)
		}
	}
}

// The load-more control and the matched/returned/retained status line must
// both exist as real elements the JS can populate — not just be described in
// prose.
func TestRender_RecentConnectionsHasLoadMoreAndStatusLine(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`id="flowLoadMore"`, `id="flowPageNote"`, `id="flowCount"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("recent-connections page is missing %q", want)
		}
	}
}

// The page must say, in terms an operator reads, that filtering runs against
// the full retained ring rather than just the visible page — the entire
// point of #296 over the old client-side filter.
func TestRender_ExplainsServerSideFilteringReachesTheWholeRing(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, "load more") {
		t.Error("the recent-connections section does not mention load more")
	}
	if !strings.Contains(out, "FULL retained ring") {
		t.Error("the recent-connections section does not say filtering covers the whole ring, not just the visible page")
	}
}

func TestRender_ExplainsTheUndecidableVerdict(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, "Never a finding.") {
		t.Error("the undecidable verdict is not explained as a non-finding")
	}
	if !strings.Contains(out, "No policy has been collected yet") {
		t.Error("the page cannot distinguish an uncollected policy from a clean one")
	}
}

// #298: window, end, tailnet, selection, matrix mode/cell and all seven
// filters must round-trip through query parameters using the SAME names
// /api/flows.json already accepts, so the page URL and the API URL never
// grow two vocabularies. This asserts the vocabulary directly against the
// URL-builder function's own source, rather than a phrase the JS merely
// mirrors — deleting any one of these `p.set(...)` lines from urlFromState
// makes this fail.
func TestRender_ShareableURLCarriesTheFullViewState(t *testing.T) {
	out := render(t, samplePage())
	fn := extractJSFunction(t, out, "urlFromState")
	for _, want := range []string{
		`p.set("window", state.window)`,
		`p.set("end", state.end)`,
		`p.set("tailnet", state.tailnet)`,
		`p.set("selected", state.selected)`,
		`p.set("matrix", state.matrixKind)`,
		`p.set("cell_src", state.cell.src)`,
		`p.set("cell_dst", state.cell.dst)`,
	} {
		if !strings.Contains(fn, want) {
			t.Errorf("urlFromState is missing %q — a piece of view state that would silently stop round-tripping through the URL", want)
		}
	}
	if !strings.Contains(fn, "FILTER_KEYS.forEach") {
		t.Error("urlFromState does not fold the seven server-side filters into the URL")
	}
	// The seven server-side filter names, reused verbatim rather than a
	// second page-only vocabulary next to /api/flows.json's own — declared
	// once, in FILTER_KEYS, which urlFromState and applyStateFromLocation
	// both walk.
	for _, k := range []string{"device", "addr", "service", "identity", "type", "verdict", "path"} {
		if !strings.Contains(out, `"`+k+`"`) {
			t.Errorf("FILTER_KEYS does not mention the filter %q", k)
		}
	}
}

// Back/forward must actually work: a pushState/replaceState pair driven by
// state, and a popstate listener that re-applies the URL and re-fetches.
// Without the listener, the browser would change the address bar on back but
// the page would keep showing whatever it already had — indistinguishable
// from the listener being deleted entirely, which is why this checks for the
// wiring rather than just the word "popstate" appearing anywhere on the page.
func TestRender_BackForwardIsWired(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, `history.pushState(`) {
		t.Error("no history.pushState call — selecting a device or changing the window would not create a history entry")
	}
	if !strings.Contains(out, `history.replaceState(`) {
		t.Error("no history.replaceState call — the address bar would never reflect state without spamming history")
	}
	fn := extractJSFunction(t, out, "init")
	if !strings.Contains(fn, `window.addEventListener("popstate"`) {
		t.Error(`init() does not wire a "popstate" listener — back/forward would not change the view`)
	}
	if !strings.Contains(fn, "applyStateFromLocation();\n  syncURL(false);") {
		t.Error("init() does not restore state from the URL before the first poll")
	}
}

// A single keystroke in a filter box must NOT grow the history stack — only
// syncURL(false) (replaceState) may run per keystroke; a real navigation
// (a select's change, the clear-filters button, picking a window, selecting
// a device, picking a matrix cell) pushes a new entry instead. Asserting
// both call shapes catches the two ways this can regress: a debounced
// keystroke that starts pushing, or a real navigation that stops doing so.
func TestRender_FilterTypingReplacesButDiscretePicksPush(t *testing.T) {
	out := render(t, samplePage())
	fn := extractJSFunction(t, out, "init")
	// Exact snippets, not a bare "onFilterChanged(false) appears somewhere" —
	// two calls with the right two arguments in the WRONG two places would
	// satisfy a looser check just as happily.
	if !strings.Contains(fn, "if (debounced){ onFilterChanged(true); return; }") {
		t.Error(`the immediate (select) filter path does not call onFilterChanged(true) (pushState) on its own branch`)
	}
	if !strings.Contains(fn, "filterDebounce = setTimeout(function(){ onFilterChanged(false); }, 300);") {
		t.Error(`the debounced text-filter path does not call onFilterChanged(false) (replaceState) — typing would flood the back button with one entry per keystroke`)
	}
	if !strings.Contains(fn, "onFilterChanged(true);\n  });\n  el(\"flowLoadMore\")") {
		t.Error(`the clear-filters button does not call onFilterChanged(true) (pushState) right before wiring flowLoadMore`)
	}
	for _, want := range []string{
		`state.window = b.getAttribute("data-win");
      state.end = null;
      setLive(true);
      syncURL(true);`,
		`state.matrixKind = b.getAttribute("data-kind");`,
	} {
		if !strings.Contains(fn, want) {
			t.Errorf("a discrete navigation in init() is missing its expected wiring: %q", want)
		}
	}
}

// The whole point of failing safe: an unparseable window, a future/garbage
// end, an unknown tailnet or matrix kind, and a stale selection/cell must all
// degrade to the default view rather than an error or a blank screen.
func TestRender_URLStateFailsSafeOnInvalidValues(t *testing.T) {
	out := render(t, samplePage())
	applyFn := extractJSFunction(t, out, "applyStateFromLocation")
	for _, want := range []string{
		`state.window = validWindow(win) ? win : "1h"`,
		`(tn && TAILNETS && TAILNETS.indexOf(tn) !== -1) ? tn : TAILNET`,
		`state.matrixKind = (mk && MATRIX_KINDS[mk]) ? mk : "tag"`,
	} {
		if !strings.Contains(applyFn, want) {
			t.Errorf("applyStateFromLocation is missing the fail-safe fallback %q", want)
		}
	}
	if !strings.Contains(out, `function dropStaleSelection(d){`) {
		t.Error("no dropStaleSelection function — a shared URL naming a device that has since left the tailnet would filter the view down to nothing forever")
	}
	dropFn := extractJSFunction(t, out, "dropStaleSelection")
	if !strings.Contains(dropFn, "state.selected = null") {
		t.Error("dropStaleSelection does not clear a selected device once the data no longer contains it")
	}
	if !strings.Contains(dropFn, "state.cell = null") {
		t.Error("dropStaleSelection does not clear a stale matrix cell")
	}
	renderFn := extractJSFunction(t, out, "render")
	if !strings.HasPrefix(strings.TrimSpace(renderFn[strings.Index(renderFn, "{")+1:]), "dropStaleSelection(d);") {
		t.Error("render(d) does not call dropStaleSelection before drawing the page from possibly-stale selection state")
	}
}

// URLs land in browser history, proxy/server logs and pasted chat messages —
// none of which the admin token (a Basic/Bearer credential the browser holds,
// never JS-visible) or the tailnet's compiled policy text belong in. This is
// a durable guard against ever adding either to the page's own JavaScript:
// deleting it is not possible without deleting the words themselves.
func TestRender_ShareableURLNeverCarriesCredentialsOrPolicyText(t *testing.T) {
	out := strings.ToLower(render(t, samplePage()))
	// Not "credential": the existing fetch() calls legitimately pass
	// {credentials:"same-origin"} (a same-origin cookie/Basic-auth opt-in
	// with nothing to do with the URL), predating this feature.
	for _, bad := range []string{"token", "authorization", "password", "bearer"} {
		if strings.Contains(out, bad) {
			t.Errorf("the flow view's rendered output contains %q; no admin credential belongs anywhere on this page", bad)
		}
	}
}

// #299: the export links must exist as real anchor elements whose href is
// visibly wired to the same query the table above is built from — not just
// described in prose, and not a dead link nobody ever points anywhere.
func TestRender_HasExportLinks(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`id="exportCsv" href="/api/flows/export.csv"`,
		`id="exportJson" href="/api/flows/export.json"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("export link markup missing: %q", want)
		}
	}
	fn := extractJSFunction(t, out, "updateExportLinks")
	if !strings.Contains(fn, `el("exportCsv").href = "/api/flows/export.csv"`) ||
		!strings.Contains(fn, `el("exportJson").href = "/api/flows/export.json"`) {
		t.Error("updateExportLinks does not keep both export hrefs in sync with the current query")
	}
	if !strings.Contains(fn, "baseParams()") {
		t.Error("updateExportLinks does not reuse baseParams() — the export and the table could silently drift onto different queries")
	}
}

// The export section must say what it is honest about: a bounded ring, not
// persistent full history, and that the exported file carries its own
// window/filter/coverage provenance rather than relying on an operator to
// remember it after the file has left the page.
func TestRender_ExportSectionStatesItsOwnProvenance(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		"never persistent full history",
		"states its own window, filters, and matched/returned/retained counts",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the export section is missing the provenance statement %q", want)
		}
	}
}

// extractJSFunction returns the source of a top-level `function name(...){`
// declaration in the rendered page, from its opening brace to the matching
// closing one. Tests use it to assert wiring inside the right function
// rather than merely somewhere in a 60KB script block, which would pass
// just as happily with the call in a dead function or a comment.
func extractJSFunction(t *testing.T, out, name string) string {
	t.Helper()
	marker := "function " + name + "("
	start := strings.Index(out, marker)
	if start < 0 {
		t.Fatalf("no %q function found in the rendered page", marker)
	}
	open := strings.Index(out[start:], "{")
	if open < 0 {
		t.Fatalf("function %s has no opening brace", name)
	}
	open += start
	depth := 0
	for i := open; i < len(out); i++ {
		switch out[i] {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return out[open : i+1]
			}
		}
	}
	t.Fatalf("function %s never closes", name)
	return ""
}

// The string check above proves today's template mentions no credential, but
// it would NOT catch someone adding one to the DTO: rendering {{.AdminToken}}
// emits the token's VALUE, not the word "token", so the page could start
// carrying a credential into shareable URLs with every existing test green.
//
// The real guarantee is structural — flowsdata.Page has no field a credential
// could travel in, so the JS that builds the URL has nothing to put there
// (#298). This pins that, and fails the moment the DTO grows a way to break it.
// TestRender_TimelineAndTopologyChartsAreAccessible asserts the two
// hand-drawn SVG charts carry role="img" plus a static accessible name
// rendered by the server; the live textual summary each gets is computed in
// JS from data that only exists client-side and cannot be asserted from a
// server-rendered fixture.
func TestRender_TimelineAndTopologyChartsAreAccessible(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`<svg class="chart" id="timeline" preserveAspectRatio="none" role="img" aria-label="Traffic over time">`,
		`<svg id="topo" role="img" aria-label="Device topology graph">`,
		// Interactive nodes must stay available to assistive technology.
		`svg.setAttribute("role", nodeStats.length ? "group" : "img");`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
}

// TestRender_ErrorAndTruncationBannersAreLiveRegions asserts the two banners
// that report a fetch failure and a truncated-window warning are announced
// by assistive tech when their text is set, not just shown visually.
func TestRender_ErrorAndTruncationBannersAreLiveRegions(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`<div class="banner" id="errBanner" role="alert"></div>`,
		`<div class="banner" id="truncBanner" role="status"></div>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
}

// TestRender_TableRowSelectionIsKeyboardOperable asserts the shared
// buildTable() row-picking path (used today only by the top-devices table)
// keeps native row semantics on <tr> while putting a native <button> in the
// first cell that carries the accessible name and pressed state, and still
// lets clicks anywhere else on the row filter without double-firing.
func TestRender_TableRowSelectionIsKeyboardOperable(t *testing.T) {
	out := render(t, samplePage())
	fn := extractJSFunction(t, out, "buildTable")
	for _, forbidden := range []string{
		`tr.tabIndex`,
		`tr.setAttribute("role"`,
		`tr.setAttribute("aria-pressed"`,
	} {
		if strings.Contains(fn, forbidden) {
			t.Errorf("buildTable() still overrides native row semantics with %q", forbidden)
		}
	}
	for _, want := range []string{
		`if (r.pick && i === 0){`,
		`var btn = document.createElement("button");`,
		`btn.type = "button";`,
		`btn.setAttribute("aria-pressed", r.selected ? "true" : "false");`,
		`if (r.label) btn.setAttribute("aria-label", r.label);`,
		`btn.addEventListener("click", r.pick);`,
		`td.appendChild(btn);`,
		`if (ev.target && ev.target.closest && ev.target.closest("button")) return;`,
	} {
		if !strings.Contains(fn, want) {
			t.Errorf("buildTable() missing %q", want)
		}
	}
	if !strings.Contains(out, `row.label += " " + row.cells.slice(1).map(function(c){ return c.text; }).join(" ");`) {
		t.Error("renderNodes() does not include row values in the row button label")
	}
}

// TestRender_TopNodesRowsCarryAnAccessibleLabel asserts renderNodes() (the
// one buildTable() caller that sets r.pick) also sets r.label, so the
// keyboard/screen-reader affordance added in buildTable() actually has
// something to announce for this table rather than falling back to reading
// out every cell.
func TestRender_TopNodesRowsCarryAnAccessibleLabel(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, `label: "Filter the page to device " + n.node,`) {
		t.Error("renderNodes() rows do not carry an accessible label for the pickable row")
	}
}

// TestRender_TopologyNodesAreKeyboardOperable asserts each topology node
// circle is made focusable, announces itself, and responds to Enter/Space the
// same way a click does (select/deselect). Checked in JS source for the same
// reason as the table-row test above.
func TestRender_TopologyNodesAreKeyboardOperable(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`n.el.setAttribute("tabindex", "0");`,
		`n.el.setAttribute("role", "button");`,
		`n.el.setAttribute("aria-label", n.id + ", sent " + fmtBytes(bytes(n.stat.sent)) + ", received " + fmtBytes(bytes(n.stat.received)));`,
		`select(state.selected === n.id ? null : n.id);`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
}

// TestRender_MatrixCellsAreKeyboardOperable asserts each non-empty
// "who talks to whom" matrix cell is focusable, announces the connection it
// represents, and responds to Enter/Space the same way a click does.
func TestRender_MatrixCellsAreKeyboardOperable(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`div.tabIndex = 0;`,
		`div.setAttribute("aria-label", div.textContent + ", " + label(r) + " to " + label(c)`,
		`var f = Math.sqrt(v / maxV);`,
		`var intensity = hot ? 84 + 16 * (f - split) / (1 - split) : 6 + 25 * f / split;`,
		`.cell.hot{color:var(--t2o-on-accent)}`,
		`div.setAttribute("role", "button");`,
		`div.setAttribute("aria-pressed", picked ? "true" : "false");`,
		`if (ev.key === "Enter" || ev.key === " "){ ev.preventDefault(); pickCell(r, c); }`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
}

// TestRender_FocusVisibleAndReducedMotionPresent asserts explicit
// focus-visible styling for the focusable topology nodes, matrix cells
// and row-pick buttons, and a prefers-reduced-motion rule exists.
func TestRender_FocusVisibleAndReducedMotionPresent(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		"#topo .node:focus-visible{",
		".cell:focus-visible{",
		"button.row-pick:focus-visible{",
		"@media (prefers-reduced-motion: reduce){",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
}

// TestRender_TimelineHasKeyboardNavigationControls asserts native buttons near
// the timeline let a keyboard or click user zoom in and pan earlier or later,
// pinning the window through the same pinSpan path as brush drag while
// keeping drag and double-click reset wired.
func TestRender_TimelineHasKeyboardNavigationControls(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`<div class="tl-controls" role="group" aria-label="Timeline navigation">`,
		`<button type="button" class="ctl" id="tlEarlier"`,
		`<button type="button" class="ctl" id="tlZoomIn"`,
		`<button type="button" class="ctl" id="tlLater"`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("timeline controls missing %q", want)
		}
	}
	initFn := extractJSFunction(t, out, "init")
	for _, want := range []string{
		`el("tlEarlier").addEventListener("click"`,
		`el("tlZoomIn").addEventListener("click"`,
		`el("tlLater").addEventListener("click"`,
	} {
		if !strings.Contains(initFn, want) {
			t.Errorf("init() missing timeline button handler %q", want)
		}
	}
	pinFn := extractJSFunction(t, out, "pinSpan")
	for _, want := range []string{
		`state.end = new Date(endMs).toISOString();`,
		`state.window = windowStr;`,
		`setLive(false);`,
		`syncURL(true);`,
		`poll();`,
	} {
		if !strings.Contains(pinFn, want) {
			t.Errorf("pinSpan() missing %q", want)
		}
	}
	brushFn := extractJSFunction(t, out, "wireBrush")
	if !strings.Contains(brushFn, `pinSpan(hi, span + "s");`) {
		t.Error("wireBrush() does not route brush drag through pinSpan()")
	}
	if !strings.Contains(brushFn, `svg.addEventListener("dblclick", function(){ resetWindow(); });`) {
		t.Error("wireBrush() lost double-click reset")
	}
	liveFn := extractJSFunction(t, out, "setLive")
	if !strings.Contains(liveFn, `if (el("tlLater")) el("tlLater").disabled = live;`) {
		t.Error("setLive() does not toggle tlLater.disabled")
	}
}

// TestRender_MatrixByGroupSingleScrollAndSegBorders asserts the matrix "By"
// selector is a named group like #winSeg, the matrix has one focusable scroll
// container (not two nested ones), and .seg borders use --t2o-line-strong.
func TestRender_MatrixByGroupSingleScrollAndSegBorders(t *testing.T) {
	out := render(t, samplePage())
	for _, want := range []string{
		`<span id="matrixLabel">By</span>`,
		`<div class="seg" id="matrixSeg" role="group" aria-labelledby="matrixLabel">`,
		`<div class="panel">` + "\n" + `    <div tabindex="0" class="matrix" id="matrix"></div>`,
		`.seg{display:inline-flex;border:1px solid var(--t2o-line-strong);`,
		`border-right:1px solid var(--t2o-line-strong);`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}
	if strings.Contains(out, `<div tabindex="0" class="panel">`+"\n"+`    <div tabindex="0" class="matrix" id="matrix"></div>`) {
		t.Error("matrix still has two nested focusable scroll containers")
	}
}

// TestRender_TopologySimulationSkipsAnimationWhenMotionIsReduced asserts
// runSim() checks prefers-reduced-motion and, when set, settles the
// force-directed layout in one synchronous pass instead of animating it
// frame-by-frame across ~30 requestAnimationFrame calls. This is the one
// genuinely animated element on either embedded page.
func TestRender_TopologySimulationSkipsAnimationWhenMotionIsReduced(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, `matchMedia('(prefers-reduced-motion: reduce)').matches`) {
		t.Error("runSim() does not check prefers-reduced-motion")
	}
}

// TestRender_HasBacklinkToStatusPage guards #524 item 4: following /flows or
// /events must never strand the operator with only the browser Back button.
// The link text and trailing arrow are pinned to match eventshtml's own
// backlink byte-for-byte, so the two pages read as one consistent surface
// rather than each inventing its own phrasing.
func TestRender_HasBacklinkToStatusPage(t *testing.T) {
	out := render(t, samplePage())
	if !strings.Contains(out, `<a href="/">status &rarr;</a>`) {
		t.Error(`rendered page is missing the backlink <a href="/">status &rarr;</a> to the status page`)
	}
}

// TestRender_ParseDurationSecHandlesFractionalGoDurations asserts
// parseDurationSec accepts Go's canonical fractional time.Duration.String()
// output (such as 1m30.5s or 500.5ms) while falling back to 3600 on invalid
// strings and keeping validWindow's narrower URL-input grammar unchanged.
func TestRender_ParseDurationSecHandlesFractionalGoDurations(t *testing.T) {
	out := render(t, samplePage())
	goDurLine := regexp.MustCompile(`var GO_DURATION_RE = .*?;`).FindString(out)
	if goDurLine == "" {
		t.Fatal("missing GO_DURATION_RE declaration")
	}
	validFn := "function validWindow(s)" + extractJSFunction(t, out, "validWindow")
	parseFn := "function parseDurationSec(s)" + extractJSFunction(t, out, "parseDurationSec")

	script := strings.Join([]string{
		goDurLine,
		validFn,
		parseFn,
		`const assert = require("assert");`,
		`assert.strictEqual(validWindow("1h"), true);`,
		`assert.strictEqual(validWindow("90500ms"), true);`,
		`assert.strictEqual(validWindow("1m30.5s"), false);`,
		`assert.strictEqual(parseDurationSec("1m30.5s"), 91);`,
		`assert.strictEqual(parseDurationSec("90.5s"), 91);`,
		`assert.strictEqual(parseDurationSec("500.5ms"), 60);`,
		`assert.strictEqual(parseDurationSec("1h30.5m"), 5430);`,
		`assert.strictEqual(parseDurationSec(".5s"), 60);`,
		`assert.strictEqual(parseDurationSec("1h0m0s"), 3600);`,
		`assert.strictEqual(parseDurationSec("15m"), 900);`,
		`for (const bad of ["", "abc", "-5m", "1d", "1.2.3s", ".", ".s", null, undefined]) {`,
		`  assert.strictEqual(parseDurationSec(bad), 3600, "bad=" + String(bad));`,
		`}`,
	}, "\n")

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "-e", script)
	if cmdOut, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("node verification failed: %v\n%s", err, cmdOut)
	}
}

func TestPageDTOCannotCarryACredential(t *testing.T) {
	t.Parallel()
	rt := reflect.TypeOf(flowsdata.Page{})
	for i := range rt.NumField() {
		f := rt.Field(i)
		name := strings.ToLower(f.Name)
		for _, bad := range []string{"token", "secret", "password", "auth", "credential", "key"} {
			if strings.Contains(name, bad) {
				t.Errorf("flowsdata.Page.%s looks like a credential (%q). The flow page's state "+
					"round-trips through the URL, and URLs land in history, logs, referrers and "+
					"pasted messages — nothing credential-shaped may reach this struct.", f.Name, bad)
			}
		}
		if f.Type.String() == "config.Secret" {
			t.Errorf("flowsdata.Page.%s is a config.Secret; no credential may reach the flow page", f.Name)
		}
	}
}

// TestRender_WideTablesHaveNamedFocusableScrollContainers asserts every wide
// table container is keyboard-focusable, named via role="region" + an existing
// heading ID, and uses .table-scroll alongside min-width:0 grid children so
// wide tables scroll internally rather than overflowing a 320px viewport.
func TestRender_WideTablesHaveNamedFocusableScrollContainers(t *testing.T) {
	out := render(t, samplePage())

	for _, wantCSS := range []string{
		`.grid2>*,.grid3>*{min-width:0;max-width:100%}`,
		`.table-scroll{overflow:auto;max-width:100%;min-width:0;`,
	} {
		if !strings.Contains(out, wantCSS) {
			t.Errorf("rendered CSS missing %q", wantCSS)
		}
	}

	cases := []struct {
		id      string
		labelID string
	}{
		{"tblNodes", "hdrNodes"},
		{"tblPairs", "hdrPairs"},
		{"tblPorts", "hdrPorts"},
		{"tblUnexplained", "hdrUnexplained"},
		{"tblUnexercised", "hdrUnexercised"},
		{"tblPeerPaths", "hdrPeerPaths"},
		{"flowList", "hdrFlows"},
	}
	for _, tc := range cases {
		re := regexp.MustCompile(`<div\b[^>]*\bid="` + tc.id + `"[^>]*>`)
		tag := re.FindString(out)
		if tag == "" {
			t.Fatalf("missing container #%s", tc.id)
		}
		if !regexp.MustCompile(`class="[^"]*\btable-scroll\b[^"]*"`).MatchString(tag) {
			t.Errorf("#%s does not carry table-scroll class: %s", tc.id, tag)
		}
		if !strings.Contains(tag, `tabindex="0"`) {
			t.Errorf("#%s is not keyboard-focusable (missing tabindex=\"0\"): %s", tc.id, tag)
		}
		if !strings.Contains(tag, `role="region"`) {
			t.Errorf("#%s is missing role=\"region\": %s", tc.id, tag)
		}
		wantLabelAttr := `aria-labelledby="` + tc.labelID + `"`
		if !strings.Contains(tag, wantLabelAttr) {
			t.Errorf("#%s is missing %s: %s", tc.id, wantLabelAttr, tag)
		}
		if !strings.Contains(out, `id="`+tc.labelID+`"`) {
			t.Errorf("#%s references missing heading id=%q", tc.id, tc.labelID)
		}
	}
}

// TestRender_TopologyEdgesMeetNonTextContrast computes the actual WCAG 2.1
// contrast ratio of default, highlighted, and dimmed topology edges against
// --t2o-surface in both light and dark themes from the rendered CSS tokens.
func TestRender_TopologyEdgesMeetNonTextContrast(t *testing.T) {
	out := render(t, samplePage())

	extractRule := func(selector string) string {
		re := regexp.MustCompile(regexp.QuoteMeta(selector) + `\{([^}]*)\}`)
		m := re.FindStringSubmatch(out)
		if len(m) != 2 {
			t.Fatalf("missing CSS rule %q", selector)
		}
		return m[1]
	}
	extractVars := func(block string) map[string]string {
		vars := map[string]string{}
		for _, m := range regexp.MustCompile(`(--[a-z0-9-]+)\s*:\s*([^;}\n]+)`).FindAllStringSubmatch(block, -1) {
			vars[m[1]] = strings.TrimSpace(m[2])
		}
		return vars
	}
	resolveColor := func(val string, vars map[string]string) string {
		for range 4 {
			if !strings.HasPrefix(val, "var(") || !strings.HasSuffix(val, ")") {
				break
			}
			key := strings.TrimSpace(val[4 : len(val)-1])
			next, ok := vars[key]
			if !ok {
				t.Fatalf("unresolved CSS variable %q", val)
			}
			val = next
		}
		return val
	}
	parseHex := func(hex string) [3]float64 {
		hex = strings.TrimPrefix(hex, "#")
		if len(hex) != 6 {
			t.Fatalf("expected 6-digit hex color, got %q", hex)
		}
		var outRGB [3]float64
		for i := range 3 {
			v, err := strconv.ParseUint(hex[i*2:i*2+2], 16, 8)
			if err != nil {
				t.Fatalf("parse hex %q: %v", hex, err)
			}
			outRGB[i] = float64(v)
		}
		return outRGB
	}
	relLum := func(rgb [3]float64) float64 {
		lin := func(c float64) float64 {
			s := c / 255.0
			if s <= 0.04045 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		return 0.2126*lin(rgb[0]) + 0.7152*lin(rgb[1]) + 0.0722*lin(rgb[2])
	}
	contrast := func(fgHex, bgHex string, alpha float64) float64 {
		fg := parseHex(fgHex)
		bg := parseHex(bgHex)
		var eff [3]float64
		for i := range 3 {
			eff[i] = alpha*fg[i] + (1-alpha)*bg[i]
		}
		l1, l2 := relLum(eff), relLum(bg)
		if l1 < l2 {
			l1, l2 = l2, l1
		}
		return (l1 + 0.05) / (l2 + 0.05)
	}
	parseProp := func(rule, prop string) (string, bool) {
		m := regexp.MustCompile(`(?:^|;)\s*` + regexp.QuoteMeta(prop) + `\s*:\s*([^;]+)`).FindStringSubmatch(rule)
		if len(m) != 2 {
			return "", false
		}
		return strings.TrimSpace(m[1]), true
	}
	parseOpacity := func(rule string, fallback float64) float64 {
		raw, ok := parseProp(rule, "stroke-opacity")
		if !ok {
			return fallback
		}
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			t.Fatalf("parse stroke-opacity %q: %v", raw, err)
		}
		return v
	}

	aliasMatch := regexp.MustCompile(`:root\{(\s*--bg:var\(--t2o-bg\)[^}]*)\}`).FindStringSubmatch(out)
	if len(aliasMatch) != 2 {
		t.Fatal("missing compatibility aliases :root block")
	}
	aliasVars := extractVars(aliasMatch[1])
	defRule := extractRule("#topo .edge")
	hiRule := extractRule("#topo .edge.hi")
	dimRule := extractRule("#topo .edge.dim")

	defStroke, ok := parseProp(defRule, "stroke")
	if !ok {
		t.Fatal("#topo .edge missing stroke")
	}
	defOpacity := parseOpacity(defRule, 1.0)
	hiStroke, ok := parseProp(hiRule, "stroke")
	if !ok {
		t.Fatal("#topo .edge.hi missing stroke")
	}
	hiOpacity := parseOpacity(hiRule, 1.0)
	dimStroke, ok := parseProp(dimRule, "stroke")
	if !ok {
		dimStroke = defStroke
	}
	dimOpacity := parseOpacity(dimRule, defOpacity)

	for _, theme := range []string{"light", "dark"} {
		vars := extractVars(extractRule(`:root[data-theme="` + theme + `"]`))
		for k, v := range aliasVars {
			if _, exists := vars[k]; !exists {
				vars[k] = v
			}
		}
		surface := resolveColor("var(--panel)", vars)
		defCR := contrast(resolveColor(defStroke, vars), surface, defOpacity)
		hiCR := contrast(resolveColor(hiStroke, vars), surface, hiOpacity)
		dimCR := contrast(resolveColor(dimStroke, vars), surface, dimOpacity)

		if defCR < 3.0 {
			t.Errorf("%s theme default .edge contrast = %.2f:1, want >= 3.0:1", theme, defCR)
		}
		if hiCR <= defCR {
			t.Errorf("%s theme .edge.hi contrast (%.2f:1) must exceed default .edge (%.2f:1)", theme, hiCR, defCR)
		}
		if dimCR >= defCR || dimCR >= 1.5 {
			t.Errorf("%s theme .edge.dim contrast (%.2f:1) must stay visibly dimmed below default .edge (%.2f:1)", theme, dimCR, defCR)
		}
	}
}

// TestRender_LegendNotesAndDERPBytesReadableWithoutHover asserts verdict and
// path legend notes live in keyboard-operable <details> disclosures outside the
// DOM containers replaced on refresh, DERP byte figures render as visible text,
// and none of them rely on hover-only title tooltips.
func TestRender_LegendNotesAndDERPBytesReadableWithoutHover(t *testing.T) {
	out := render(t, samplePage())

	for _, want := range []string{
		`<details class="legend-details" id="policyMeanings">`,
		`<dl class="legend-notes" id="policyNotesList"></dl>`,
		`<details class="legend-details" id="pathMeanings">`,
		`<dl class="legend-notes" id="pathNotesList"></dl>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("rendered page missing %q", want)
		}
	}

	for _, fnName := range []string{"renderVerdictStrip", "renderPathStrip", "renderDERPRegions"} {
		fn := extractJSFunction(t, out, fnName)
		if strings.Contains(fn, "item.title") {
			t.Errorf("%s() still puts notes/bytes into hover-only item.title", fnName)
		}
	}

	derpFn := extractJSFunction(t, out, "renderDERPRegions")
	if !strings.Contains(derpFn, "fmtBytes(bytes(r.counts))") {
		t.Error("renderDERPRegions() does not render DERP byte counts visibly")
	}

	initFn := extractJSFunction(t, out, "init")
	for _, want := range []string{
		`renderLegendNotes("policyNotesList", VERDICTS);`,
		`renderLegendNotes("pathNotesList", PATHS);`,
	} {
		if !strings.Contains(initFn, want) {
			t.Errorf("init() missing %q", want)
		}
	}
}

// TestRender_SkipLinkAndPoliteLiveRegions asserts AC1 and AC6 on Flow:
// skip link is the first focusable element in <body> targeting
// <main id="main" tabindex="-1">, and #flowCount / #flowPageNote carry polite
// live-region semantics with unchanged-text rewrite guards.
func TestRender_SkipLinkAndPoliteLiveRegions(t *testing.T) {
	out := render(t, samplePage())

	bodyIdx := strings.Index(out, "<body>")
	if bodyIdx < 0 {
		t.Fatal("missing <body>")
	}
	afterBody := out[bodyIdx+len("<body>"):]
	skipTag := `<a class="skip-link" href="#main">Skip to main content</a>`
	skipIdx := strings.Index(afterBody, skipTag)
	if skipIdx < 0 {
		t.Fatalf("missing skip link %q after <body>", skipTag)
	}
	if reFocusable := regexp.MustCompile(`<(a\b[^>]*\bhref=|button\b|input\b|select\b|textarea\b)`); reFocusable.FindStringIndex(afterBody[:skipIdx]) != nil {
		t.Errorf("found focusable element before skip link: %q", afterBody[:skipIdx])
	}
	if !strings.Contains(out, `<main id="main" tabindex="-1">`) {
		t.Error(`missing <main id="main" tabindex="-1">`)
	}
	for _, wantCSS := range []string{`.skip-link,.skip-link:hover{`, `.skip-link:focus,.skip-link:focus-visible{`} {
		if !strings.Contains(out, wantCSS) {
			t.Errorf("missing skip-link CSS rule %q", wantCSS)
		}
	}
	for _, want := range []string{
		`<span class="hint" id="flowCount" role="status" aria-live="polite"></span>`,
		`<p class="coverage" id="flowPageNote" role="status" aria-live="polite"></p>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing polite live region %q", want)
		}
	}
}
