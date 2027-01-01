package aperture

import (
	"context"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/rknightion/tailscale2otel/v6/internal/boundedtext"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

const (
	other = "other"

	maxIdentifier   = 128
	maxLogin        = 254 // longest email address
	maxLogText      = 256
	maxQuotaBuckets = 256
	maxQuotaName    = 256

	nanodollars = 1e9
)

// clientName is an RFC 9110 product token that starts with a letter, so neither
// an email address nor an IP address can become a label value.
var clientName = regexp.MustCompile("^[A-Za-z][A-Za-z0-9!#$%&'*+.^_`|~-]{0,63}$")

// dimensions is one combination of usage labels.
type dimensions struct{ provider, model, client, caller string }

func (d dimensions) attrs() telemetry.Attrs {
	attrs := telemetry.Attrs{attrProvider: d.provider, attrModel: d.model, attrClient: d.client}
	if d.caller != "" {
		attrs[semconv.AttrUserName] = d.caller
	}
	return attrs
}

// accounting turns accepted completions into usage telemetry. It is safe for
// concurrent use.
type accounting struct {
	emitter telemetry.Emitter
	opts    Options

	mu           sync.Mutex
	combinations map[dimensions]struct{}
	quotas       map[string]quotaBucket
}

func (a *accounting) record(ctx context.Context, c *completion, received time.Time) {
	m, e := c.Metadata.value, a.emitter
	d := dimensions{
		provider: label(m.Provider.value, maxIdentifier, a.opts.Providers),
		model:    label(m.Model.value, maxIdentifier, a.opts.Models),
		client:   client(m.UserAgent.value),
	}
	if a.opts.CallerDimension {
		d.caller = label(m.Login.value, maxLogin, nil)
	}
	labels := a.bound(d).attrs()
	logAttrs := c.logAttrs(d)
	event, body := completed, "Aperture request completed"
	if !c.Cost.ok {
		event, body = noCostLog, "Aperture request completed with no cost reported"
		e.Counter(noCost.Name, noCost.Unit, noCost.Description, 1, labels)
	} else {
		e.Counter(requests.Name, requests.Unit, requests.Description, 1, labels)
		e.Counter(modelRequests.Name, modelRequests.Unit, modelRequests.Description, 1,
			telemetry.Attrs{attrProvider: labels[attrProvider], attrModel: labels[attrModel]})
		for kind, n := range c.tokens() {
			if n.ok {
				logAttrs[kind+"_tokens"] = n.value
				tokenLabels := maps.Clone(labels)
				tokenLabels["token_type"] = kind
				e.Counter(tokens.Name, tokens.Unit, tokens.Description, float64(n.value), tokenLabels)
			}
		}
		if dollars := c.Cost.value.Dollars; dollars.ok {
			logAttrs["estimated_dollars"] = dollars.value
			e.Counter(cost.Name, cost.Unit, cost.Description, dollars.value, labels)
		}
	}
	a.recordQuotas(c.Quotas.value)
	e.LogEventCtx(ctx, telemetry.Event{
		Name: event.Name, Body: body, Severity: telemetry.SeverityInfo,
		Timestamp: received, ObservedTimestamp: received, Attrs: logAttrs,
	})
	observeInference(ctx, c.Inference, d, a.opts, received)
}

// bound admits a combination until the process-wide limit. Later ones share
// "other" on every dimension, so totals stay correct.
func (a *accounting) bound(d dimensions) dimensions {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := a.combinations[d]; ok {
		return d
	}
	if len(a.combinations) >= a.opts.CombinationLimit {
		d.provider, d.model, d.client = other, other, other
		if d.caller != "" {
			d.caller = other
		}
		return d
	}
	a.combinations[d] = struct{}{}
	return d
}

// recordQuotas keeps the latest state of each bucket. Once full, it ignores new
// buckets, because balances of different buckets cannot be merged. The lock
// covers publication so an older snapshot cannot replace a newer one.
func (a *accounting) recordQuotas(reported quotas) {
	if len(reported) == 0 {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for name, bucket := range reported {
		if _, known := a.quotas[name]; bucket.ok && printable(name, maxQuotaName) && (known || len(a.quotas) < maxQuotaBuckets) {
			a.quotas[name] = bucket.value
		}
	}
	var remaining, capacity []telemetry.GaugePoint
	for name, bucket := range a.quotas {
		attrs := telemetry.Attrs{attrQuotaName: name}
		if bucket.Current.ok {
			remaining = append(remaining, telemetry.GaugePoint{Value: bucket.Current.value / nanodollars, Attrs: attrs})
		}
		if bucket.Capacity.ok {
			capacity = append(capacity, telemetry.GaugePoint{Value: bucket.Capacity.value / nanodollars, Attrs: attrs})
		}
	}
	a.emitter.GaugeSnapshot(quotaRemaining.Name, quotaRemaining.Unit, quotaRemaining.Description, remaining)
	a.emitter.GaugeSnapshot(quotaCapacity.Name, quotaCapacity.Unit, quotaCapacity.Description, capacity)
}

// logAttrs returns the request details that were reported. The allowlists still
// apply to the provider and model, the combination limit does not.
func (c *completion) logAttrs(d dimensions) telemetry.Attrs {
	m := c.Metadata.value
	attrs := telemetry.Attrs{}
	put := func(key, reported, value string) {
		if reported != "" && value != "" {
			attrs[key] = boundedtext.String(value, maxLogText)
		}
	}
	put(attrProvider, m.Provider.value, d.provider)
	put(attrModel, m.Model.value, d.model)
	put(attrClient, m.UserAgent.value, d.client)
	put(attrUserAgent, m.UserAgent.value, m.UserAgent.value)
	put(attrPath, m.URL.value, endpointPath(m.URL.value))
	put(semconv.AttrUserName, m.Login.value, m.Login.value)
	put(semconv.AttrNodeID, m.NodeID.value, m.NodeID.value)
	put(attrSession, m.SessionID.value, m.SessionID.value)
	put(attrRequest, m.RequestID.value, m.RequestID.value)
	put(attrCostBasis, c.Cost.value.Basis.value, c.Cost.value.Basis.value)
	return attrs
}

// label returns a reported value fit for a metric label, or "other". A
// non-empty allowlist admits only its exact values.
func label(value string, limit int, allowlist []string) string {
	if !printable(value, limit) || (len(allowlist) > 0 && !slices.Contains(allowlist, value)) {
		return other
	}
	return value
}

func printable(s string, limit int) bool {
	return s != "" && len(s) <= limit && !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

// client returns the first product token of a User-Agent without its version.
func client(userAgent string) string {
	name := strings.TrimSpace(userAgent)
	if end := strings.IndexAny(name, "/ "); end >= 0 {
		name = name[:end]
	}
	if !clientName.MatchString(name) {
		return other
	}
	return name
}
