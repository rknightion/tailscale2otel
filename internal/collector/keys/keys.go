// Package keys is a snapshot collector that reports Tailscale auth/API key
// inventory: per-key expiry time, aggregate counts grouped by type and auth
// sub-kind (plus revoked/invalid state), and a warning log event for keys
// nearing expiry.
package keys

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/entityage"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
	"github.com/rknightion/tailscale2otel/v6/internal/tsscope"
)

// Compile-time assertion that *Collector is a SnapshotCollector.
var _ collector.SnapshotCollector = (*Collector)(nil)

// Metric and event names emitted by this collector.
const (
	MetricKeyExpiry        = "tailscale.key.expiry"
	MetricKeysCount        = "tailscale.keys.count"
	MetricKeyScopes        = "tailscale.key.scopes"
	MetricKeyPreauthorized = "tailscale.key.preauthorized"
	MetricKeysByOwner      = "tailscale.keys.by_owner"
	EventKeyCreated        = "tailscale.key.created"
	EventKeyRevoked        = "tailscale.key.revoked"
	EventExpiring          = "tailscale.key.expiring"

	// MetricKeyScopeClass is the #415 bounded REPLACEMENT for reasoning about a
	// raw scope count: tsscope.Classify(k.Scopes), zero-seeded per credential.
	MetricKeyScopeClass = "tailscale.key.scope_class"
	// MetricKeyTagScope and MetricKeyAllowedTags are #416's top-level
	// trust-credential tag-authority signals: a bounded class
	// (none|restricted) and the exact count of allowed tags. Distinct from the
	// existing attrTags (the nested, auto-applied capabilities.devices.create.tags).
	MetricKeyTagScope    = "tailscale.key.tag_scope"
	MetricKeyAllowedTags = "tailscale.key.allowed_tags"
	// MetricKeysAge is the #426 fleet age distribution — a single bounded
	// histogram across every key with a known Created timestamp, not a
	// per-entity series.
	MetricKeysAge = "tailscale.keys.age"

	// Federated identities are reported only as bounded aggregates.
	MetricFederatedObserved = "tailscale.keys.federated.observed"
	MetricFederatedByClass  = "tailscale.keys.federated.by_class"
	MetricFederatedAge      = "tailscale.keys.federated.age"
)

// Attribute keys emitted by this collector.
const (
	attrID          = "tailscale.key.id"
	attrType        = "tailscale.key.type"
	attrAuthKind    = "tailscale.key.auth_kind"
	attrDescription = "tailscale.key.description"
	attrRevoked     = "tailscale.key.revoked"
	attrInvalid     = "tailscale.key.invalid"
	attrExpiresIn   = "tailscale.key.expires_in_seconds"
	// attrLifecycleTransition is a bounded transition label shared by the
	// lifecycle events emitted by the inventory collectors. It is deliberately
	// not a key identity dimension: the event name and key id identify the
	// record, while this value makes the normalized transition explicit.
	attrLifecycleTransition = "tailscale.lifecycle.transition"
	attrScopeValues         = "tailscale.key.scope_values"
	attrOwner               = "tailscale.key.owner"
	attrTags                = "tailscale.key.tags"
	// attrScopeClass and attrTagScope are pre-registered, frozen non-identifier
	// attribute keys (internal/telemetry/pii/registry.go, EPIC-03/#479) — they
	// double as both the metric name and the attribute carrying the
	// classification value, the same "info gauge" idiom as tailscale2otel.build_info.
	attrScopeClass = "tailscale.key.scope_class"
	attrTagScope   = "tailscale.key.tag_scope"
)

// Bounded tag_scope class values (#416).
const (
	tagScopeNone       = "none"       // no top-level tag restriction: broadest possible tag authority
	tagScopeRestricted = "restricted" // one or more allowed tags constrain the credential
)

// Only explicit wire types identify federated credentials.
const (
	typeAuth      = "auth"
	typeClient    = "client"
	typeAPI       = "api"
	typeFederated = "federated"
	typeUnknown   = "unknown"
)

// auth_kind sub-classifies auth keys (preserved from the pre-A1 tailscale.key.type
// values). Non-auth credentials report "none".
const (
	authKindEphemeral = "ephemeral"
	authKindReusable  = "reusable"
	authKindOneOff    = "onetime"
	authKindNone      = "none"
)

const (
	defaultInterval        = 300 * time.Second
	expiryReminderInterval = 24 * time.Hour
	expiryLogModeDaily     = "daily"
	expiryLogModeAlways    = "always"
	expiryLogModeOff       = "off"
	lifecycleCreated       = "created"
	lifecycleRevoked       = "revoked"
	lifecycleExpiringSoon  = "expiring_soon"
)

type expiryState struct {
	expiresAt   time.Time
	lastEmitted time.Time
}

type lifecycleState struct {
	createdEmitted bool
	revokedEmitted bool
}

// Evidence keys for the lifecycle watermarks: the newest source created and
// revoked timestamps already announced. A transition at or before its
// watermark was announced by this or an earlier process and is not news.
const (
	lifecycleCreatedWatermarkKey = "keys/lifecycle/created"
	lifecycleRevokedWatermarkKey = "keys/lifecycle/revoked"
)

// opListTailnetKeys is the upstream operationId of the list call.
const opListTailnetKeys = "listTailnetKeys"

// lister is the narrow client surface this collector needs. It is satisfied by
// *tsapi.Client.
type lister interface {
	KeysRich(ctx context.Context) ([]tsapi.Key, error)
}

// Collector reports Tailscale key inventory on each tick.
type Collector struct {
	assignmentCoverage bool
	assignments        map[string]tsapi.KeyAssignments
	api                lister
	interval           time.Duration
	expiryWarn         time.Duration
	logMaxRecordAge    time.Duration
	now                func() time.Time
	perEntity          bool
	expiryLogMode      string // "daily" (default) | "always" | "off"
	expiryState        map[string]expiryState
	lifecycleState     map[string]lifecycleState
	scopeLogs          *collector.StateLogGate[string]
	// evidence holds the lifecycle watermarks across restarts.
	evidence collector.CheckpointStore
	// tracker records this collector's per-operation availability for the admin
	// status page and the capability matrix (#430/#524). A nil tracker is a no-op.
	tracker *apistate.Tracker
	gauges  *telemetry.GaugeSnapshotBuilder
}

// Option configures optional Collector behavior.
type Option func(*Collector)

// WithPerEntity controls whether the per-key gauges (tailscale.key.expiry,
// tailscale.key.scopes, tailscale.key.preauthorized) are emitted. The default
// is true; false (cardinality.per_entity.key) retains aggregate metrics
// and expiry warnings. Federated identities always use aggregate metrics only.
func WithPerEntity(enabled bool) Option {
	return func(c *Collector) { c.perEntity = enabled }
}

// WithExpiryLogMode controls the cadence of the key-expiry WARN event. The
// expiry gauge remains emitted whenever it was emitted before:
//
//   - "daily" (default): emit on first entry or expiry-time change, then at
//     most one reminder per 24 hours.
//   - "always": emit on every scrape (the legacy behavior).
//   - "off": suppress the expiry WARN event.
//
// An empty or unrecognized mode falls back to "daily".
func WithExpiryLogMode(mode string) Option {
	return func(c *Collector) { c.expiryLogMode = normalizeExpiryLogMode(mode) }
}

// normalizeExpiryLogMode maps an arbitrary mode string to a known mode,
// defaulting unknown/empty values to "daily".
func normalizeExpiryLogMode(mode string) string {
	switch mode {
	case expiryLogModeDaily, expiryLogModeAlways, expiryLogModeOff:
		return mode
	default:
		return expiryLogModeDaily
	}
}

// expiryLogDue records the current expiry timestamp and reports whether a WARN
// should be emitted for id. State is written only for the daily mode; always
// and off retain the legacy/suppressed behavior without building a second
// cadence.
func expiryLogDue(mode string, states map[string]expiryState, id string, expiresAt, now time.Time) bool {
	switch mode {
	case expiryLogModeAlways:
		return true
	case expiryLogModeOff:
		return false
	}

	state, seen := states[id]
	due := !seen || !state.expiresAt.Equal(expiresAt) ||
		now.Sub(state.lastEmitted) >= expiryReminderInterval
	state.expiresAt = expiresAt
	if due {
		state.lastEmitted = now
	}
	states[id] = state
	return due
}

// WithAPIState wires the shared per-operation availability tracker (#420).
// Availability METRICS are emitted regardless; the tracker is the in-process
// introspection copy the admin status page reads. A nil tracker is a no-op.
func WithAPIState(t *apistate.Tracker) Option { return func(c *Collector) { c.tracker = t } }

// New returns a keys Collector. A non-positive interval falls back to the
// default (300s) via DefaultInterval. now defaults to time.Now when nil
// (inject a fixed clock for deterministic tests). expiryWarn is the lead time
// within which an upcoming key expiry triggers a warning log event. Per-key
// gauges are emitted by default; pass WithPerEntity(false) to suppress them.
func New(api lister, interval, expiryWarn time.Duration, now func() time.Time, opts ...Option) *Collector {
	if now == nil {
		now = time.Now
	}
	c := &Collector{
		assignmentCoverage: true,
		api:                api,
		gauges:             telemetry.NewGaugeSnapshotBuilder(),
		interval:           interval,
		expiryWarn:         expiryWarn,
		logMaxRecordAge:    collector.DefaultLogMaxRecordAge,
		now:                now,
		perEntity:          true,
		expiryLogMode:      expiryLogModeDaily,
		expiryState:        make(map[string]expiryState),
		lifecycleState:     make(map[string]lifecycleState),
		scopeLogs:          collector.NewStateLogGate[string](),
		evidence:           collector.NewMemoryStore(),
	}
	for _, o := range opts {
		o(c)
	}
	return c
}

// WithLogMaxRecordAge sets the shared lifecycle log horizon; zero disables it.
func WithLogMaxRecordAge(d time.Duration) Option { return func(c *Collector) { c.logMaxRecordAge = d } }

// Name returns the stable collector identifier.
func (c *Collector) Name() string { return "keys" }

// DefaultInterval returns the configured interval, or 300s if non-positive.
func (c *Collector) DefaultInterval() time.Duration {
	if c.interval > 0 {
		return c.interval
	}
	return defaultInterval
}

// countKey groups keys for aggregate counting.
type countKey struct {
	typ      string
	authKind string
	revoked  bool
	invalid  bool
}

// ownerKey groups keys for the tailscale.keys.by_owner aggregate.
type ownerKey struct {
	owner string
	typ   string
}

// addOwner sets attrOwner on attrs to k.UserID; omitted when empty (keys owned
// by a trust credential, not a user).
func addOwner(attrs telemetry.Attrs, k tsapi.Key) {
	if k.UserID != "" {
		attrs[attrOwner] = k.UserID
	}
}

// addTags sets attrTags on attrs to the sorted, comma-joined auto-applied tag
// set from capabilities.devices.create.tags; omitted when empty.
func addTags(attrs telemetry.Attrs, k tsapi.Key) {
	if len(k.Tags) == 0 {
		return
	}
	sorted := append([]string(nil), k.Tags...)
	sort.Strings(sorted)
	attrs[attrTags] = strings.Join(sorted, ",")
}

// Collect fetches the current keys and emits the inventory metrics and any
// expiry warnings.
func (c *Collector) Collect(ctx context.Context, e telemetry.Emitter) error {
	ks, err := c.api.KeysRich(ctx)
	// Observed regardless of outcome (#420/#524): success reads as `supported`,
	// so a healthy collector never leaves this operation reading `unknown` on
	// the admin status page or in the availability alert rules. Disposition{}
	// is the correct default here — nothing about listTailnetKeys is
	// documented upstream as 403-gated, so an ambiguous 403 must read as
	// scope_denied, not disabled.
	apistate.Observe(e, c.tracker, c.Name(), opListTailnetKeys, apistate.Disposition{}, err, c.now())
	if err != nil {
		// Retire stale coverage without losing the last comparison baseline.
		if c.assignmentCoverage {
			e.GaugeSnapshot(docReturned.Name, docReturned.Unit, docReturned.Description, nil)
			e.GaugeSnapshot(docReported.Name, docReported.Unit, docReported.Description, nil)
			e.GaugeSnapshot(docAssigned.Name, docAssigned.Unit, docAssigned.Description, nil)
		}
		return fmt.Errorf("keys: list: %w", err)
	}

	now := c.now()
	counts := make(map[countKey]int)
	federated := 0
	byClass := make(map[tsscope.Class]int)
	byOwner := make(map[ownerKey]int)
	currentExpiring := make(map[string]struct{})
	currentKeys := make(map[string]struct{}, len(ks))
	currentScopes := make(map[string]struct{}, len(ks))

	createdMark, _ := c.evidence.Get(lifecycleCreatedWatermarkKey)
	revokedMark, _ := c.evidence.Get(lifecycleRevokedWatermarkKey)
	var horizon time.Time
	if c.logMaxRecordAge > 0 {
		horizon = now.Add(-c.logMaxRecordAge)
	}
	newCreatedMark, newRevokedMark := createdMark, revokedMark

	for i := range ks {
		k := ks[i]
		typ, authKind := classify(k)
		revoked := !k.Revoked.IsZero()
		counts[countKey{typ: typ, authKind: authKind, revoked: revoked, invalid: k.Invalid}]++

		// Keep federated records out of owner breakdowns, per-key gauges,
		// lifecycle state and all logs, even with per-entity output enabled.
		if typ == typeFederated {
			federated++
			class := tsscope.Classify(k.Scopes)
			if class == tsscope.ClassNone {
				class = "unknown"
			}
			byClass[class]++
			continue
		}

		// Keys expose source lifecycle timestamps, so these transitions can be
		// reported without treating a snapshot boundary as an inferred event.
		// A missing Created timestamp is unknown rather than evidence that the
		// key was just created; if it appears on a later successful scrape, the
		// event is emitted then. Revocation is likewise driven only by the
		// explicit Revoked timestamp, never by Invalid or disappearance.
		if k.ID != "" {
			currentKeys[k.ID] = struct{}{}
			state := c.lifecycleState[k.ID]
			// A transition at or before its persisted watermark was announced by
			// an earlier process; one older than the horizon is baseline. Either
			// way it is marked handled without a record.
			if !state.createdEmitted && !k.Created.IsZero() {
				if lifecycleIsNews(k.Created, createdMark, horizon) {
					emitKeyLifecycle(e, EventKeyCreated, lifecycleCreated, k, typ, authKind, k.Created, now)
				}
				state.createdEmitted = true
				if k.Created.After(newCreatedMark) {
					newCreatedMark = k.Created
				}
			}
			if !state.revokedEmitted && !k.Revoked.IsZero() {
				if lifecycleIsNews(k.Revoked, revokedMark, horizon) {
					emitKeyLifecycle(e, EventKeyRevoked, lifecycleRevoked, k, typ, authKind, k.Revoked, now)
				}
				state.revokedEmitted = true
				if k.Revoked.After(newRevokedMark) {
					newRevokedMark = k.Revoked
				}
			}
			c.lifecycleState[k.ID] = state
		}

		if k.UserID != "" {
			byOwner[ownerKey{owner: k.UserID, typ: typ}]++
		}

		// An invalid key (revoked, or — for Headscale — a spent non-reusable
		// one-time key mapped via hsapi.adaptPreAuthKey) can never be redeemed
		// again regardless of its Expires timestamp, so its expiry is moot: skip
		// both the per-key gauge and the expiring warning entirely rather than
		// reporting a "live" expiry for a dead key (issue #64).
		if !k.Expires.IsZero() && !k.Invalid {
			// Per-key gauges (one series per key) are gated by
			// cardinality.per_entity.key; the expiry-warning log below always
			// fires regardless, so operators never lose the warning.
			if c.perEntity {
				attrs := telemetry.Attrs{
					attrID:          k.ID,
					attrType:        typ,
					attrAuthKind:    authKind,
					attrDescription: k.Description,
				}
				addOwner(attrs, k)
				addTags(attrs, k)
				c.gauges.Add(docKeyExpiry.Name, docKeyExpiry.Unit, docKeyExpiry.Description,
					float64(k.Expires.Unix()), attrs)
			}

			if c.expiryWarn > 0 {
				until := k.Expires.Sub(now)
				if until > 0 && until <= c.expiryWarn {
					currentExpiring[k.ID] = struct{}{}
					if expiryLogDue(c.expiryLogMode, c.expiryState, k.ID, k.Expires, now) {
						attrs := telemetry.Attrs{
							attrID:                  k.ID,
							attrType:                typ,
							attrAuthKind:            authKind,
							attrDescription:         k.Description,
							attrExpiresIn:           strconv.Itoa(int(until.Seconds())),
							attrLifecycleTransition: lifecycleExpiringSoon,
						}
						addOwner(attrs, k)
						addTags(attrs, k)
						// TSO-0050: the normalized expiring-soon lifecycle event must
						// consume this same expiry state map rather than adding a
						// second cadence.
						e.LogEvent(telemetry.Event{
							Name:     docKeyExpiring.Name,
							Severity: telemetry.SeverityWarn,
							Body: fmt.Sprintf("Tailscale key %q (%s/%s) expires in %s",
								keyLabel(k), typ, authKind, until.Round(time.Second)),
							Attrs: attrs,
						})
					}
				}
			}
		}

		// Per-credential scope-sprawl signal (OAuth clients / API tokens only;
		// auth keys carry no scopes). Per-key -> gated by cardinality.per_entity.key.
		if c.perEntity && len(k.Scopes) > 0 {
			scopeAttrs := telemetry.Attrs{
				attrID:          k.ID,
				attrType:        typ,
				attrDescription: k.Description,
			}
			addOwner(scopeAttrs, k)
			c.gauges.Add(docKeyScopes.Name, docKeyScopes.Unit, docKeyScopes.Description,
				float64(len(k.Scopes)), scopeAttrs)
			// Body is generic (type + count only) so it is safe without pii_filter.
			// The key label (description, a free_text_details attr) and the scope
			// list (attrScopeValues, non-identifier) are preserved in Attrs so
			// nothing is lost and operators can gate them independently.
			currentScopes[k.ID] = struct{}{}
			scopes := strings.Join(k.Scopes, ",")
			signature := fmt.Sprintf("%q:%q", scopes, k.Description)
			if c.scopeLogs.Due(k.ID, signature, now) {
				e.LogEvent(telemetry.Event{
					Name:     docKeyScopesLog.Name,
					Severity: telemetry.SeverityInfo,
					Body:     fmt.Sprintf("Tailscale key (%s) has %d scope(s)", typ, len(k.Scopes)),
					Attrs: telemetry.Attrs{
						attrID:          k.ID,
						attrDescription: k.Description,
						attrScopeValues: scopes,
					},
				})
			}
		}

		// Per-credential privilege classification (#415): the bounded REPLACEMENT
		// for the raw scope count above — it is the count that let a single `all`
		// scope (unrestricted) under-score eleven narrow `*:read` scopes. Emitted
		// for the same population as the scopes gauge (only credentials that
		// carry scopes at all). Per-key -> gated by cardinality.per_entity.key.
		if c.perEntity && len(k.Scopes) > 0 {
			emitScopeClass(c.gauges, k, typ)
		}

		// Top-level trust-credential tag authority (#416). Only OAuth clients
		// carry a meaningful top-level `tags` restriction on the wire (auth keys
		// and API tokens never do — see tsapi.Key.AllowedTags' doc comment).
		// Per-key -> gated by cardinality.per_entity.key.
		if c.perEntity && typ == typeClient {
			emitTagScope(c.gauges, k)
		}

		// Per-key preauthorized flag (auth keys only). Per-key -> gated by
		// cardinality.per_entity.key.
		if c.perEntity && typ == typeAuth {
			pa := 0.0
			if k.Preauthorized {
				pa = 1.0
			}
			paAttrs := telemetry.Attrs{
				attrID:          k.ID,
				attrType:        typ,
				attrDescription: k.Description,
			}
			addOwner(paAttrs, k)
			addTags(paAttrs, k)
			c.gauges.Add(docKeyPreauthorized.Name, docKeyPreauthorized.Unit, docKeyPreauthorized.Description,
				pa, paAttrs)
		}
	}

	c.scopeLogs.Retain(currentScopes)
	for id := range c.expiryState {
		if _, ok := currentExpiring[id]; !ok {
			delete(c.expiryState, id)
		}
	}
	for id := range c.lifecycleState {
		if _, ok := currentKeys[id]; !ok {
			// A key omitted from a later inventory is not classified as revoked
			// or deleted. Drop the bounded baseline so a genuinely reintroduced
			// key can be observed again without retaining unbounded churn state.
			delete(c.lifecycleState, id)
		}
	}

	c.gauges.Add(docFederatedObserved.Name, docFederatedObserved.Unit, docFederatedObserved.Description, float64(federated), nil)
	for class, n := range byClass {
		c.gauges.Add(docFederatedByClass.Name, docFederatedByClass.Unit, docFederatedByClass.Description,
			float64(n), telemetry.Attrs{attrScopeClass: string(class)})
	}

	for key, n := range counts {
		c.gauges.Add(docKeysCount.Name, docKeysCount.Unit, docKeysCount.Description,
			float64(n), telemetry.Attrs{
				attrType:     key.typ,
				attrAuthKind: key.authKind,
				attrRevoked:  key.revoked,
				attrInvalid:  key.invalid,
			})
	}

	// tailscale.keys.by_owner: the "who holds the keys" breakdown, one series
	// per owner x type. Stays available when cardinality.per_entity.key is off
	// (unlike the per-key gauges above, it is not gated by c.perEntity).
	for key, n := range byOwner {
		c.gauges.Add(docKeysByOwner.Name, docKeysByOwner.Unit, docKeysByOwner.Description,
			float64(n), telemetry.Attrs{
				attrOwner: key.owner,
				attrType:  key.typ,
			})
	}

	// tailscale.keys.age (#426): a single bounded fleet age-distribution
	// histogram, not a per-entity series, so it is unconditional on
	// cardinality.per_entity.key. Keys with no Created timestamp are skipped
	// (entityage.Seconds ok=false) rather than reported as age 0.
	for i := range ks {
		if secs, ok := entityage.Seconds(ks[i].Created, now); ok {
			e.Histogram(docKeysAge.Name, docKeysAge.Unit, docKeysAge.Description,
				secs, entityage.BucketsSeconds(), nil)
			if ks[i].Type == typeFederated {
				e.Histogram(docFederatedAge.Name, docFederatedAge.Unit, docFederatedAge.Description,
					secs, entityage.BucketsSeconds(), nil)
			}
		}
	}

	if c.assignmentCoverage {
		c.emitAssignments(ks, now, e)
	}
	c.gauges.Flush(e)
	return c.persistLifecycleMarks(createdMark, revokedMark, newCreatedMark, newRevokedMark)
}

// lifecycleIsNews reports whether a source transition time is newer than both
// the announced watermark and the acceptance horizon.
func lifecycleIsNews(at, mark, horizon time.Time) bool {
	return at.After(mark) && !at.Before(horizon)
}

// persistLifecycleMarks writes only the watermarks that advanced, in one batch.
// The in-memory state already suppresses repeats in this process, so a failed
// write costs at most one repeated announcement after a restart.
func (c *Collector) persistLifecycleMarks(oldCreated, oldRevoked, newCreated, newRevoked time.Time) error {
	updates := make(map[string]time.Time, 2)
	if newCreated.After(oldCreated) {
		updates[lifecycleCreatedWatermarkKey] = newCreated
	}
	if newRevoked.After(oldRevoked) {
		updates[lifecycleRevokedWatermarkKey] = newRevoked
	}
	if len(updates) == 0 {
		return nil
	}
	if err := collector.UpdateCheckpointBatch(c.evidence, updates, nil); err != nil {
		return fmt.Errorf("keys: persist lifecycle evidence: %w", err)
	}
	return nil
}

func emitKeyLifecycle(e telemetry.Emitter, name, transition string, k tsapi.Key,
	typ, authKind string, eventTime, observedAt time.Time) {
	attrs := telemetry.Attrs{
		attrID:                  k.ID,
		attrType:                typ,
		attrAuthKind:            authKind,
		attrDescription:         k.Description,
		attrLifecycleTransition: transition,
	}
	addOwner(attrs, k)
	addTags(attrs, k)

	bodyVerb := transition
	if transition == lifecycleExpiringSoon {
		bodyVerb = "is expiring soon"
	}
	e.LogEvent(telemetry.Event{
		Name:              name,
		Severity:          telemetry.SeverityInfo,
		Body:              fmt.Sprintf("Tailscale key %q %s", keyLabel(k), bodyVerb),
		Timestamp:         eventTime,
		ObservedTimestamp: observedAt,
		Attrs:             attrs,
	})
}

// emitScopeClass zero-seeds k's privilege class across every tsscope.Class
// (mirrors apistate.EmitAvailability's zero-seed shape): one series holds
// value 1 (the current class), the rest hold 0, so every class remains explicit in the current snapshot.
func emitScopeClass(gauges *telemetry.GaugeSnapshotBuilder, k tsapi.Key, typ string) {
	class := tsscope.Classify(k.Scopes)
	for _, want := range tsscope.Classes() {
		v := 0.0
		if want == class {
			v = 1
		}
		attrs := telemetry.Attrs{
			attrID:          k.ID,
			attrType:        typ,
			attrDescription: k.Description,
			attrScopeClass:  string(want),
		}
		addOwner(attrs, k)
		gauges.Add(docKeyScopeClass.Name, docKeyScopeClass.Unit, docKeyScopeClass.Description, v, attrs)
	}
}

// tagScopeClass classifies a credential's top-level AllowedTags (#416): empty
// means no restriction at all — the broadest possible tag authority, not "no
// tags allowed" — anything else means the credential is scoped down.
func tagScopeClass(k tsapi.Key) string {
	if len(k.AllowedTags) == 0 {
		return tagScopeNone
	}
	return tagScopeRestricted
}

// emitTagScope zero-seeds k's tag_scope class across {none, restricted} (same
// shape as emitScopeClass) and unconditionally emits the exact allowed-tag
// count. The count is unconditional — never gated on count > 0 — because a
// count of 0 IS the dangerous case here (no tag restriction) and must not be
// silently omitted the way an empty node-attributes/scopes list is elsewhere.
func emitTagScope(gauges *telemetry.GaugeSnapshotBuilder, k tsapi.Key) {
	class := tagScopeClass(k)
	for _, want := range []string{tagScopeNone, tagScopeRestricted} {
		v := 0.0
		if want == class {
			v = 1
		}
		attrs := telemetry.Attrs{
			attrID:          k.ID,
			attrType:        typeClient,
			attrDescription: k.Description,
			attrTagScope:    want,
		}
		addOwner(attrs, k)
		gauges.Add(docKeyTagScope.Name, docKeyTagScope.Unit, docKeyTagScope.Description, v, attrs)
	}

	countAttrs := telemetry.Attrs{
		attrID:          k.ID,
		attrType:        typeClient,
		attrDescription: k.Description,
	}
	addOwner(countAttrs, k)
	gauges.Add(docKeyAllowedTags.Name, docKeyAllowedTags.Unit, docKeyAllowedTags.Description,
		float64(len(k.AllowedTags)), countAttrs)
}

// classify returns the credential's keyType and (for auth keys) its sub-kind.
// The API populates keyType for every credential; an empty keyType is treated
// defensively as an auth key (the only type the pre-A1 collector ever saw).
func classify(k tsapi.Key) (typ, authKind string) {
	switch k.Type {
	case typeClient:
		return typeClient, authKindNone
	case typeAPI, typeFederated:
		return k.Type, authKindNone
	case typeAuth, "":
		return typeAuth, authKindOf(k)
	default:
		return typeUnknown, authKindNone
	}
}

// authKindOf sub-classifies an auth key by its device-create capabilities.
func authKindOf(k tsapi.Key) string {
	switch {
	case k.Ephemeral:
		return authKindEphemeral
	case k.Reusable:
		return authKindReusable
	default:
		return authKindOneOff
	}
}

// keyLabel returns a human-friendly identifier for log bodies, preferring the
// description and falling back to the ID.
func keyLabel(k tsapi.Key) string {
	if k.Description != "" {
		return k.Description
	}
	return k.ID
}

// WithEvidenceStore persists the key lifecycle watermarks in a durable semantic
// evidence store, so a restarted process does not re-announce keys an earlier
// process already announced. A nil store keeps the process-local default.
func WithEvidenceStore(store collector.CheckpointStore) Option {
	return func(c *Collector) {
		if store != nil {
			c.evidence = store
		}
	}
}

// WithAssignmentCoverage disables assignment signals for providers such as
// Headscale that have no registration assignment field.
func WithAssignmentCoverage(enabled bool) Option {
	return func(c *Collector) { c.assignmentCoverage = enabled }
}

func (c *Collector) emitAssignments(ks []tsapi.Key, now time.Time, e telemetry.Emitter) {
	current := make(map[string]tsapi.KeyAssignments)
	var returned, reported, assigned, changed int
	for i := range ks {
		k := &ks[i]
		// The inventory classifier also accepts a missing type for legacy keys.
		// Only explicit auth records establish assignment coverage.
		if k.Type != typeAuth {
			continue
		}
		returned++
		n, ok := k.Assignments.Count()
		if !ok {
			continue
		}
		reported++
		if n > 0 {
			assigned++
		}
		if k.ID != "" {
			current[k.ID] = k.Assignments
		}
	}
	for id, attrs := range current {
		if attrs.Changed(c.assignments[id]) {
			changed++
		}
	}
	c.assignments = current
	c.gauges.Add(docReturned.Name, docReturned.Unit, docReturned.Description, float64(returned), nil)
	c.gauges.Add(docReported.Name, docReported.Unit, docReported.Description, float64(reported), nil)
	c.gauges.Add(docAssigned.Name, docAssigned.Unit, docAssigned.Description, float64(assigned), nil)
	if changed > 0 {
		e.LogEvent(telemetry.Event{
			Name: docAssignmentsChanged.Name, Severity: telemetry.SeverityInfo,
			Timestamp: now, ObservedTimestamp: now,
			Body:  "Auth key registration assignments changed",
			Attrs: telemetry.Attrs{attrChangedKeys: changed},
		})
	}
}
