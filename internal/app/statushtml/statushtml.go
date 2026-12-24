// Package statushtml renders the admin status page from a statusdata.Status.
// The template is embedded so the binary stays self-contained (it must render on
// an isolated tailnet with no internet — no CDN/external assets), and all
// dynamic values pass through html/template's contextual auto-escaping.
package statushtml

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/app/pagepoller"
	"github.com/rknightion/tailscale2otel/v6/internal/app/statusdata"
)

//go:embed page.html.tmpl
var files embed.FS

// tmpl is parsed once at init; a malformed template panics here (and is caught
// by any test that imports this package), never at request time.
var tmpl = template.Must(pagepoller.Add(template.New("page.html.tmpl").Funcs(funcs)).ParseFS(files, "page.html.tmpl"))

var funcs = template.FuncMap{
	// minus subtracts b from a (used to show "discovered = active - static").
	"minus": func(a, b int) int { return a - b },
	// add64 sums two int64 counters (e.g. rdns query success+fail totals).
	"add64": func(a, b int64) int64 { return a + b },
	// healthClass maps a health verdict to its badge CSS class.
	"healthClass": func(state string) string {
		switch state {
		case "healthy":
			return "ok"
		case "degraded":
			return "err"
		default: // "starting" and any unknown state
			return "pending"
		}
	},
	// healthReasonTarget maps a health reason string (from app.deriveHealth) to
	// the status-page tab holding its diagnostic detail.
	"healthReasonTarget": healthReasonTarget,
	// healthReasonsSig produces the change-detection signature matching the
	// client poller's setHealth() so initial polls do not unnecessarily rebuild
	// unchanged reason links and drop keyboard focus.
	"healthReasonsSig": healthReasonsSig,
	// capCount tallies one dimension of the capability matrix for the summary
	// tiles. Counting here rather than in the DTO keeps statusdata a plain data
	// model with no derived fields for the JSON consumer to disagree with.
	"capCount": func(rows []statusdata.CapabilityRow, what string) int {
		n := 0
		for _, r := range rows {
			switch what {
			case "active":
				if r.Active {
					n++
				}
			case "actionable":
				if r.Actionable {
					n++
				}
			case "scope_gap":
				// Only a RUNNING row with a real gap counts: a disabled collector's
				// missing scope is not a problem anyone needs to fix.
				if r.Active && r.ScopeStatus == statusdata.ScopeInsufficient {
					n++
				}
			}
		}
		return n
	},
	// capStateClass badges an apistate value. "disabled" is deliberately neutral,
	// not an error — a tailnet simply lacking an optional feature is expected.
	"capStateClass": func(state string, actionable bool) string {
		if actionable {
			return "err"
		}
		if state == string(apistate.StateSupported) {
			return "ok"
		}
		return "pending"
	},
	// capScopeClass badges a scope-preflight outcome. Unknown and not_applicable
	// are neutral: neither is a finding.
	"capScopeClass": func(status string) string {
		switch status {
		case statusdata.ScopeSatisfied:
			return "ok"
		case statusdata.ScopeInsufficient:
			return "err"
		default:
			return "pending"
		}
	},
	// capReason renders a non-active reason code as operator-facing prose. Used
	// as the fallback for every non-active row EXCEPT the deliberately-streamed
	// case, which capStatusLabel/capStatusExplain handle instead (see
	// capInformational).
	"capReason": func(reason string) string {
		switch reason {
		case statusdata.CapabilityReasonUnsupported:
			return "unsupported"
		case statusdata.CapabilityReasonConfigDisabled:
			return "disabled in config"
		case statusdata.CapabilityReasonNotRegistered:
			return "not polling"
		default:
			return "inactive"
		}
	},
	// capInformational reports whether a non-active capability row describes a
	// collector that is deliberately not polling because its data arrives
	// another way — the streaming receiver or an object-store reader — rather
	// than a real gap. That is a healthy, intended state and must never be
	// styled like a fault or read like the ambiguous "still not registered"
	// pending badge (#524).
	"capInformational": func(reason, source string) bool {
		return reason == statusdata.CapabilityReasonNotRegistered &&
			(source == "stream" || source == "objectstore")
	},
	// capStatusLabel is the short Status-column badge text for an informational
	// row; only meaningful when capInformational is true for the same row.
	"capStatusLabel": func(source string) string {
		switch source {
		case "stream":
			return "streamed"
		case "objectstore":
			return "object storage"
		default:
			return "not polling"
		}
	},
	// capStatusExplain is the plain-English note rendered under an
	// informational row's badge, naming the actual ingestion path so an
	// operator never mistakes "not polling" for broken.
	"capStatusExplain": func(source string) string {
		switch source {
		case "stream":
			return "ingested via streaming receiver — not polled"
		case "objectstore":
			return "ingested via object storage — not polled"
		default:
			return ""
		}
	},
	// deliveryFailing reports whether any OTLP delivery signal is in sustained
	// failure so the Overview rollup tile surfaces the fault on initial server
	// render as well as after live JSON refresh.
	"deliveryFailing": func(rows []statusdata.DeliverySignal) bool {
		for _, r := range rows {
			if r.Failing {
				return true
			}
		}
		return false
	},
	// outcomeSummary slices up to the most recent 24 runs (matching JS
	// outcomeStrip) and builds the text alternative counting failures among
	// the shown runs.
	"outcomeSummary": func(series []bool) *outcomeStripView {
		if len(series) == 0 {
			return nil
		}
		start := 0
		if len(series) > 24 {
			start = len(series) - 24
		}
		dots := series[start:]
		failed := 0
		for _, ok := range dots {
			if !ok {
				failed++
			}
		}
		unit := "runs"
		if len(dots) == 1 {
			unit = "run"
		}
		return &outcomeStripView{
			Dots:    dots,
			Summary: fmt.Sprintf("%d of %d recent %s failed", failed, len(dots), unit),
		}
	},
}

type outcomeStripView struct {
	Dots    []bool
	Summary string
}

// healthReasonTarget maps a health reason string (from deriveHealth, which
// prepends "component " to non-collector failures) to the tab holding its
// detail. Flow-store prefixes must precede the generic "component " check.
func healthReasonTarget(reason string) string {
	switch {
	case strings.HasPrefix(reason, "component flow store ") || strings.HasPrefix(reason, "flow store "):
		return "inventory"
	case strings.HasPrefix(reason, "collector ") || strings.HasPrefix(reason, "waiting for first run:"):
		return "collectors"
	case strings.HasPrefix(reason, "component ") || strings.HasPrefix(reason, "OTLP "):
		return "config"
	default:
		return ""
	}
}

func healthReasonsSig(reasons []string) string {
	if len(reasons) == 0 {
		return ""
	}
	parts := make([]string, len(reasons))
	for i, r := range reasons {
		parts[i] = healthReasonTarget(r) + ":" + r
	}
	return strings.Join(parts, "\n")
}

// Render writes the HTML status page for s to w.
func Render(w io.Writer, s statusdata.Status) error {
	return tmpl.Execute(w, s)
}
