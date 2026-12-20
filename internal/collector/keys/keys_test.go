package keys_test

import (
	"context"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/apistate"
	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/collector/keys"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

// fakeLister returns a canned slice of keys (or an error).
type fakeLister struct {
	keys  []tsapi.Key
	err   error
	calls int
}

func (f *fakeLister) KeysRich(context.Context) ([]tsapi.Key, error) {
	f.calls++
	return f.keys, f.err
}

// findPoint returns the first MetricPoint whose attrs match every key/value in
// want, or fails the test.
func findPoint(t *testing.T, pts []telemetrytest.MetricPoint, want map[string]string) telemetrytest.MetricPoint {
	t.Helper()
outer:
	for _, p := range pts {
		for k, v := range want {
			if p.Attrs[k] != v {
				continue outer
			}
		}
		return p
	}
	t.Fatalf("no metric point matching %v in %+v", want, pts)
	return telemetrytest.MetricPoint{}
}

func findLog(t *testing.T, recs []telemetrytest.LogRecord, eventName string) telemetrytest.LogRecord {
	t.Helper()
	for _, r := range recs {
		if r.EventName == eventName {
			return r
		}
	}
	t.Fatalf("no log record with event.name=%q in %+v", eventName, recs)
	return telemetrytest.LogRecord{}
}

// reusableKey builds a reusable machine auth key.
func reusableKey(id string, expires time.Time) tsapi.Key {
	return tsapi.Key{ID: id, Description: "ci runner", Type: "auth", Reusable: true, Expires: expires}
}

func TestStateLogsEmitOnChangeOnly(t *testing.T) {
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	k := tsapi.Key{ID: "synthetic-key", Type: "client", Scopes: []string{"devices:read"}}
	api := &fakeLister{keys: []tsapi.Key{k}}
	c := keys.New(api, 0, 0, func() time.Time { return at })
	collect := func(want int, gauge float64) {
		t.Helper()
		rec := telemetrytest.New()
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatal(err)
		}
		count := 0
		for _, l := range rec.LogRecords() {
			if l.EventName == "tailscale.key.scopes" {
				count++
				if l.Attrs["tailscale.key.scope_values"] != strings.Join(k.Scopes, ",") {
					t.Errorf("scopes log = %+v", l)
				}
			}
		}
		if count != want {
			t.Errorf("logs = %d, want %d", count, want)
		}
		if len(api.keys) > 0 {
			p := findPoint(t, rec.MetricPoints(keys.MetricKeyScopes), map[string]string{"tailscale.key.id": k.ID})
			if p.Value != gauge {
				t.Errorf("scope gauge = %v, want %v", p.Value, gauge)
			}
		}
	}
	collect(1, 1)
	collect(0, 1)
	k.Scopes = []string{"devices:read", "users:read"}
	api.keys[0] = k
	collect(1, 2)
	at = at.Add(24 * time.Hour)
	collect(1, 2)
	api.keys = nil
	collect(0, 0)
	api.keys = []tsapi.Key{k}
	collect(1, 2)
}

func TestName(t *testing.T) {
	c := keys.New(&fakeLister{}, 0, time.Hour, nil)
	if c.Name() != "keys" {
		t.Fatalf("Name() = %q, want %q", c.Name(), "keys")
	}
}

func TestDefaultInterval(t *testing.T) {
	if got := keys.New(&fakeLister{}, 0, time.Hour, nil).DefaultInterval(); got != 300*time.Second {
		t.Fatalf("DefaultInterval(0) = %v, want 300s", got)
	}
	if got := keys.New(&fakeLister{}, 30*time.Second, time.Hour, nil).DefaultInterval(); got != 30*time.Second {
		t.Fatalf("DefaultInterval(30s) = %v, want 30s", got)
	}
}

func TestCollect_PerEntityFalse(t *testing.T) {
	// WithPerEntity(false) suppresses the per-key expiry gauge but keeps the
	// aggregate keys.count rollup AND the expiry-warning log event.
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	soon := now.Add(30 * time.Minute) // within the 1h expiryWarn window
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		reusableKey("k1", soon),
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if pts := rec.MetricPoints("tailscale.key.expiry"); len(pts) != 0 {
		t.Errorf("per-key tailscale.key.expiry emitted with WithPerEntity(false): %+v", pts)
	}
	if pts := rec.MetricPoints("tailscale.keys.count"); len(pts) == 0 {
		t.Error("aggregate tailscale.keys.count not emitted with WithPerEntity(false)")
	}
	// The expiry-warning log must still fire regardless of perEntity.
	findLog(t, rec.LogRecords(), "tailscale.key.expiring")
}

func TestCollect_ExpiryGauge(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	exp := now.Add(48 * time.Hour)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		reusableKey("k1", exp),
		{ID: "k2", Description: "no expiry", Type: "auth"}, // zero Expires -> skipped
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.key.expiry")
	if len(pts) != 1 {
		t.Fatalf("expiry points = %d, want 1 (k2 has zero expiry) (%+v)", len(pts), pts)
	}
	p := findPoint(t, pts, map[string]string{"tailscale.key.id": "k1"})
	if p.Value != float64(exp.Unix()) {
		t.Fatalf("expiry value = %v, want %v", p.Value, float64(exp.Unix()))
	}
	if p.Unit != "s" {
		t.Fatalf("expiry unit = %q, want s", p.Unit)
	}
	if p.Kind != "gauge" {
		t.Fatalf("expiry kind = %q, want gauge", p.Kind)
	}
	if p.Attrs["tailscale.key.description"] != "ci runner" {
		t.Fatalf("expiry description attr = %q, want 'ci runner'", p.Attrs["tailscale.key.description"])
	}
	if p.Attrs["tailscale.key.type"] == "" {
		t.Fatalf("expiry should carry a non-empty tailscale.key.type attr, got %+v", p.Attrs)
	}
}

func TestCollect_CountGauge(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		reusableKey("k1", now.Add(48*time.Hour)),
		reusableKey("k2", now.Add(72*time.Hour)),
		{ID: "k3", Type: "auth"}, // distinct type (not reusable) -> auth/onetime
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.keys.count")
	if len(pts) == 0 {
		t.Fatalf("expected at least one count point")
	}
	for _, p := range pts {
		if p.Kind != "gauge" {
			t.Fatalf("count kind = %q, want gauge", p.Kind)
		}
		if p.Unit != "1" {
			t.Fatalf("count unit = %q, want 1", p.Unit)
		}
		if _, ok := p.Attrs["tailscale.key.type"]; !ok {
			t.Fatalf("count point missing tailscale.key.type attr: %+v", p)
		}
	}
	// The two reusable keys must aggregate into one point with value 2.
	var total float64
	for _, p := range pts {
		total += p.Value
	}
	if total != 3 {
		t.Fatalf("sum of count points = %v, want 3 (total keys)", total)
	}
}

func TestCollect_WarnsOnExpiringKey(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	// Key expires in 1h; warn window 24h => should warn.
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		reusableKey("k1", now.Add(time.Hour)),
	}}, 0, 24*time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	rs := rec.LogRecords()
	r := findLog(t, rs, "tailscale.key.expiring")
	if r.SeverityText != "WARN" {
		t.Fatalf("severity = %q, want WARN", r.SeverityText)
	}
	if r.Attrs["tailscale.key.id"] != "k1" {
		t.Fatalf("log key.id = %q, want k1", r.Attrs["tailscale.key.id"])
	}
	if r.Attrs["tailscale.key.type"] == "" {
		t.Fatalf("log should carry tailscale.key.type, got %+v", r.Attrs)
	}
	if r.Attrs["tailscale.key.description"] != "ci runner" {
		t.Fatalf("log key.description = %q, want 'ci runner'", r.Attrs["tailscale.key.description"])
	}
	if r.Attrs["tailscale.lifecycle.transition"] != "expiring_soon" {
		t.Fatalf("log lifecycle.transition = %q, want expiring_soon", r.Attrs["tailscale.lifecycle.transition"])
	}
	gotSecs, err := strconv.Atoi(r.Attrs["tailscale.key.expires_in_seconds"])
	if err != nil {
		t.Fatalf("expires_in_seconds not an int: %q (%v)", r.Attrs["tailscale.key.expires_in_seconds"], err)
	}
	if want := int(time.Hour.Seconds()); gotSecs != want {
		t.Fatalf("expires_in_seconds = %d, want %d", gotSecs, want)
	}
	if r.Body == "" {
		t.Fatalf("warn log body should name the key, got empty")
	}
}

func TestCollect_NoWarnOutsideWindow(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	// Key expires in 1h; warn window 10m => no warn.
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		reusableKey("k1", now.Add(time.Hour)),
	}}, 0, 10*time.Minute, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	for _, r := range rec.LogRecords() {
		if r.EventName == "tailscale.key.expiring" {
			t.Fatalf("did not expect an expiring warning, got %+v", r)
		}
	}
}

func TestCollect_NoWarnForZeroExpiry(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "k1", Description: "never expires", Type: "auth"}, // zero Expires
	}}, 0, 24*time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	for _, r := range rec.LogRecords() {
		if r.EventName == "tailscale.key.expiring" {
			t.Fatalf("zero-expiry key must not warn, got %+v", r)
		}
	}
}

// TestCollect_InvalidKeySuppressesExpiryAndWarn guards issue #64 sub-item 1: a
// key mapped Invalid (e.g. a spent Headscale one-time key, via
// hsapi.adaptPreAuthKey) must not report a live tailscale.key.expiry gauge or
// trigger the tailscale.key.expiring warning, even though Expires is set and
// within the warn window. The aggregate tailscale.keys.count rollup is
// unaffected (it already tracks the invalid dimension).
func TestCollect_InvalidKeySuppressesExpiryAndWarn(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	soon := now.Add(30 * time.Minute) // within the 1h expiryWarn window
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "spent", Description: "one-time", Type: "auth", Invalid: true, Expires: soon},
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	if pts := rec.MetricPoints("tailscale.key.expiry"); len(pts) != 0 {
		t.Errorf("an invalid/spent key must not report a live expiry gauge, got %+v", pts)
	}
	for _, r := range rec.LogRecords() {
		if r.EventName == "tailscale.key.expiring" {
			t.Fatalf("an invalid/spent key must not trigger the expiring warning, got %+v", r)
		}
	}

	found := false
	for _, p := range rec.MetricPoints("tailscale.keys.count") {
		if p.Attrs["tailscale.key.invalid"] == "true" {
			found = true
		}
	}
	if !found {
		t.Error("aggregate tailscale.keys.count should still include the invalid key")
	}
}

// TestCollect_ValidKeyStillWarns is the control for the above: a key that is
// NOT Invalid must be unaffected by the new gating.
func TestCollect_ValidKeyStillWarns(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	soon := now.Add(30 * time.Minute)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "live", Description: "still good", Type: "auth", Invalid: false, Expires: soon},
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if pts := rec.MetricPoints("tailscale.key.expiry"); len(pts) != 1 {
		t.Errorf("a valid key must still report its expiry gauge, got %+v", pts)
	}
	findLog(t, rec.LogRecords(), "tailscale.key.expiring")
}

func keyExpiryLogCount(rec *telemetrytest.Recorder) int {
	n := 0
	for _, lr := range rec.LogRecords() {
		if lr.EventName == "tailscale.key.expiring" {
			n++
		}
	}
	return n
}

func logsNamed(rec *telemetrytest.Recorder, name string) []telemetrytest.LogRecord {
	var out []telemetrytest.LogRecord
	for _, lr := range rec.LogRecords() {
		if lr.EventName == name {
			out = append(out, lr)
		}
	}
	return out
}

// TestCollect_KeyLifecycleTransitions verifies that the key inventory's source
// timestamps drive one created and one revoked lifecycle record each, while the
// existing expiring warning remains the only expiry record. In particular, a
// lifecycle implementation must not add a second expiring-soon event alongside
// the TSO-0051 cadence state.
func TestCollect_KeyLifecycleTransitions(t *testing.T) {
	now := time.Date(2026, 8, 30, 12, 0, 0, 0, time.UTC)
	api := &fakeLister{keys: []tsapi.Key{{
		ID:          "k-lifecycle",
		Type:        "auth",
		Description: "automation",
		Created:     now.Add(-24 * time.Hour),
		Expires:     now.Add(2 * time.Hour),
	}}}
	c := keys.New(api, 0, 24*time.Hour, func() time.Time { return now })

	collect := func() *telemetrytest.Recorder {
		t.Helper()
		rec := telemetrytest.New()
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		return rec
	}

	first := collect()
	created := logsNamed(first, keys.EventKeyCreated)
	if len(created) != 1 {
		t.Fatalf("created lifecycle logs = %d, want 1 (%+v)", len(created), first.LogRecords())
	}
	if !created[0].Timestamp.Equal(api.keys[0].Created) {
		t.Errorf("created timestamp = %v, want source timestamp %v", created[0].Timestamp, api.keys[0].Created)
	}
	if created[0].Attrs["tailscale.lifecycle.transition"] != "created" {
		t.Errorf("created transition = %q, want created", created[0].Attrs["tailscale.lifecycle.transition"])
	}
	if got := keyExpiryLogCount(first); got != 1 {
		t.Fatalf("first expiry logs = %d, want 1", got)
	}
	if got := len(logsNamed(first, "tailscale.key.expiring_soon")); got != 0 {
		t.Fatalf("separate expiring-soon lifecycle logs = %d, want 0", got)
	}

	now = now.Add(time.Minute)
	second := collect()
	if got := len(logsNamed(second, keys.EventKeyCreated)); got != 0 {
		t.Errorf("repeated created lifecycle logs = %d, want 0", got)
	}
	if got := keyExpiryLogCount(second); got != 0 {
		t.Errorf("repeated expiry logs = %d, want 0", got)
	}

	revokedAt := now.Add(time.Minute)
	api.keys[0].Revoked = revokedAt
	now = revokedAt
	third := collect()
	revoked := logsNamed(third, keys.EventKeyRevoked)
	if len(revoked) != 1 {
		t.Fatalf("revoked lifecycle logs = %d, want 1 (%+v)", len(revoked), third.LogRecords())
	}
	if !revoked[0].Timestamp.Equal(revokedAt) {
		t.Errorf("revoked timestamp = %v, want source timestamp %v", revoked[0].Timestamp, revokedAt)
	}
	if revoked[0].Attrs["tailscale.lifecycle.transition"] != "revoked" {
		t.Errorf("revoked transition = %q, want revoked", revoked[0].Attrs["tailscale.lifecycle.transition"])
	}

	fourth := collect()
	if got := len(logsNamed(fourth, keys.EventKeyRevoked)); got != 0 {
		t.Errorf("repeated revoked lifecycle logs = %d, want 0", got)
	}
}

func TestCollect_ExpiryLogModeDaily(t *testing.T) {
	clock := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	api := &fakeLister{keys: []tsapi.Key{{ID: "daily", Type: "auth", Expires: clock.Add(5 * 24 * time.Hour)}}}
	c := keys.New(api, 0, 7*24*time.Hour, func() time.Time { return clock })

	collect := func() *telemetrytest.Recorder {
		t.Helper()
		rec := telemetrytest.New()
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		return rec
	}

	if got := keyExpiryLogCount(collect()); got != 1 {
		t.Fatalf("first scrape key-expiry logs = %d, want 1", got)
	}
	clock = clock.Add(time.Minute)
	if got := keyExpiryLogCount(collect()); got != 0 {
		t.Fatalf("60s-later key-expiry logs = %d, want 0", got)
	}
	clock = clock.Add(24 * time.Hour)
	if got := keyExpiryLogCount(collect()); got != 1 {
		t.Fatalf("24h-later key-expiry logs = %d, want 1", got)
	}

	// A rotated credential warns immediately even though the daily reminder was
	// just emitted.
	api.keys[0].Expires = clock.Add(2 * 24 * time.Hour)
	if got := keyExpiryLogCount(collect()); got != 1 {
		t.Fatalf("changed-expiry key-expiry logs = %d, want 1", got)
	}

	// A key leaving the warning window is pruned; re-entering warns as new.
	api.keys[0].Expires = clock.Add(30 * 24 * time.Hour)
	if got := keyExpiryLogCount(collect()); got != 0 {
		t.Fatalf("outside-window key-expiry logs = %d, want 0", got)
	}
	api.keys[0].Expires = clock.Add(24 * time.Hour)
	if got := keyExpiryLogCount(collect()); got != 1 {
		t.Fatalf("re-entered key-expiry logs = %d, want 1", got)
	}
	api.keys = nil
	if got := keyExpiryLogCount(collect()); got != 0 {
		t.Fatalf("key-absent key-expiry logs = %d, want 0", got)
	}
	api.keys = []tsapi.Key{{ID: "daily", Type: "auth", Expires: clock.Add(24 * time.Hour)}}
	if got := keyExpiryLogCount(collect()); got != 1 {
		t.Fatalf("rejoined-key key-expiry logs = %d, want 1", got)
	}
	if got := len(collect().MetricPoints("tailscale.key.expiry")); got != 1 {
		t.Fatalf("key-expiry gauge points = %d, want 1", got)
	}
}

func TestCollect_ExpiryLogModeAlwaysAndOff(t *testing.T) {
	for _, tc := range []struct {
		name string
		mode string
		want int
	}{
		{name: "always", mode: "always", want: 3},
		{name: "off", mode: "off", want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			clock := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
			api := &fakeLister{keys: []tsapi.Key{{ID: "mode", Type: "auth", Expires: clock.Add(24 * time.Hour)}}}
			c := keys.New(api, 0, 7*24*time.Hour, func() time.Time { return clock },
				keys.WithExpiryLogMode(tc.mode))
			logs := 0
			for i := 0; i < 3; i++ {
				rec := telemetrytest.New()
				if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
					t.Fatalf("Collect %d: %v", i+1, err)
				}
				logs += keyExpiryLogCount(rec)
				if got := len(rec.MetricPoints("tailscale.key.expiry")); got != 1 {
					t.Fatalf("scrape %d key-expiry gauge points = %d, want 1", i+1, got)
				}
				clock = clock.Add(time.Minute)
			}
			if logs != tc.want {
				t.Fatalf("key-expiry logs = %d, want %d", logs, tc.want)
			}
		})
	}
}

func TestCollect_NilNowDefaultsToTimeNow(t *testing.T) {
	// With nil now and a key already long expired, no panic and no false warn
	// behavior is asserted here beyond a successful Collect.
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		reusableKey("k1", time.Now().Add(365*24*time.Hour)),
	}}, 0, time.Hour, nil)
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect with nil now: %v", err)
	}
}

func TestCollect_PropagatesError(t *testing.T) {
	rec := telemetrytest.New()
	wantErr := errors.New("boom")
	c := keys.New(&fakeLister{err: wantErr}, 0, time.Hour, nil)
	if err := c.Collect(context.Background(), rec.Emitter()); !errors.Is(err, wantErr) {
		t.Fatalf("Collect err = %v, want %v", err, wantErr)
	}
}

// availabilityStates returns, per operation, the single state whose gauge is 1.
func availabilityStates(t *testing.T, rec *telemetrytest.Recorder) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, p := range rec.MetricPoints(apistate.MetricAvailability) {
		op := p.Attrs["tailscale.api.operation"]
		st := p.Attrs["tailscale.api.state"]
		switch p.Value {
		case 1:
			if prev, dup := out[op]; dup {
				t.Fatalf("operation %q has two states at 1: %q and %q", op, prev, st)
			}
			out[op] = st
		case 0:
		default:
			t.Fatalf("availability gauge for %q/%q = %v, want 0 or 1", op, st, p.Value)
		}
	}
	return out
}

// TestAvailabilityStates guards #524: this collector must call apistate.Observe
// so a revoked credential or missing scope is visible on the admin status page
// and to the availability alert rules, which it did not do before. Every case
// keeps this collector's EXISTING error-propagation behavior unchanged: keys
// always wraps and returns any error from KeysRich, regardless of how the
// availability state classifies it (unlike webhooks/postureintegrations, which
// swallow a 404).
func TestAvailabilityStates(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantState apistate.State
	}{
		{"success", nil, apistate.StateSupported},
		{"401 revoked credential", &tsapi.StatusError{Code: 401}, apistate.StateCredentialRejected},
		{"403 missing scope", &tsapi.StatusError{Code: 403}, apistate.StateScopeDenied},
		{"404 endpoint absent", &tsapi.StatusError{Code: 404}, apistate.StateDisabled},
		{"400 malformed request", &tsapi.StatusError{Code: 400}, apistate.StateRequestRejected},
		{"transport timeout", context.DeadlineExceeded, apistate.StateTransientFailure},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rec := telemetrytest.New()
			c := keys.New(&fakeLister{err: tc.err}, 0, time.Hour, nil)
			err := c.Collect(context.Background(), rec.Emitter())

			// Control flow is unchanged: keys returns every non-nil error,
			// wrapped, regardless of its availability classification.
			if tc.err == nil {
				if err != nil {
					t.Fatalf("Collect() err = %v, want nil on success", err)
				}
			} else if !errors.Is(err, tc.err) {
				t.Fatalf("Collect() err = %v, want wrapping %v", err, tc.err)
			}

			if got := availabilityStates(t, rec)["listTailnetKeys"]; got != string(tc.wantState) {
				t.Errorf("availability = %q, want %q", got, tc.wantState)
			}
		})
	}
}

// TestAvailabilityTrackerWired guards WithAPIState: the tracker records the
// same state the availability metric reports, and a nil tracker (the default)
// is a no-op rather than a panic.
func TestAvailabilityTrackerWired(t *testing.T) {
	probe := time.Date(2026, 7, 31, 9, 0, 0, 0, time.UTC)
	tr := apistate.NewTracker()
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{}, 0, time.Hour, func() time.Time { return probe }, keys.WithAPIState(tr))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if got := availabilityStates(t, rec)["listTailnetKeys"]; got != string(apistate.StateSupported) {
		t.Errorf("availability = %q, want supported", got)
	}
	snap := tr.Snapshot()
	if len(snap) != 1 || snap[0].Collector != "keys" || snap[0].Operation != "listTailnetKeys" {
		t.Fatalf("tracker snapshot = %+v, want one keys/listTailnetKeys entry", snap)
	}
	lp := rec.MetricPoints(apistate.MetricLastProbe)
	if len(lp) != 1 || lp[0].Value != float64(probe.Unix()) {
		t.Fatalf("last_probe = %+v, want one point at %v", lp, probe.Unix())
	}
}

// TestAvailabilityNilTrackerIsNoop guards that omitting WithAPIState (the
// default, nil tracker) never panics.
func TestAvailabilityNilTrackerIsNoop(t *testing.T) {
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{}, 0, time.Hour, nil)
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
}

func TestCollect_ScopesGauge(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "oauth", Type: "client", Description: "tf", Scopes: []string{"all:read", "devices:core"}},
		{ID: "token", Type: "api", Scopes: []string{"all"}},
		{ID: "auth", Type: "auth", Reusable: true}, // no scopes -> no scopes point
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.key.scopes")
	if len(pts) != 2 {
		t.Fatalf("scopes points = %d, want 2 (auth key has no scopes) (%+v)", len(pts), pts)
	}
	oauth := findPoint(t, pts, map[string]string{"tailscale.key.id": "oauth"})
	if oauth.Value != 2 {
		t.Errorf("oauth scope count = %v, want 2", oauth.Value)
	}
	if oauth.Unit != "1" {
		t.Errorf("scopes unit = %q, want 1", oauth.Unit)
	}
	if oauth.Kind != "gauge" {
		t.Errorf("scopes kind = %q, want gauge", oauth.Kind)
	}
	if oauth.Attrs["tailscale.key.type"] != "client" {
		t.Errorf("scopes type attr = %q, want client", oauth.Attrs["tailscale.key.type"])
	}
	token := findPoint(t, pts, map[string]string{"tailscale.key.id": "token"})
	if token.Value != 1 {
		t.Errorf("token scope count = %v, want 1", token.Value)
	}
	if token.Attrs["tailscale.key.type"] != "api" {
		t.Errorf("token type attr = %q, want api", token.Attrs["tailscale.key.type"])
	}
}

func TestCollect_ScopesGauge_PerEntityFalse(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "oauth", Type: "client", Scopes: []string{"all:read"}},
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if pts := rec.MetricPoints("tailscale.key.scopes"); len(pts) != 0 {
		t.Errorf("scopes gauge emitted with WithPerEntity(false): %+v", pts)
	}
}

func TestCollect_PreauthorizedGauge(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "pa", Type: "auth", Reusable: true, Preauthorized: true},
		{ID: "npa", Type: "auth", Reusable: true, Preauthorized: false},
		{ID: "oauth", Type: "client", Scopes: []string{"all"}}, // not an auth key -> no point
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.key.preauthorized")
	if len(pts) != 2 {
		t.Fatalf("preauthorized points = %d, want 2 (auth keys only) (%+v)", len(pts), pts)
	}
	if p := findPoint(t, pts, map[string]string{"tailscale.key.id": "pa"}); p.Value != 1 {
		t.Errorf("pa preauthorized = %v, want 1", p.Value)
	}
	if p := findPoint(t, pts, map[string]string{"tailscale.key.id": "npa"}); p.Value != 0 {
		t.Errorf("npa preauthorized = %v, want 0", p.Value)
	}
	if p := findPoint(t, pts, map[string]string{"tailscale.key.id": "pa"}); p.Unit != "1" || p.Kind != "gauge" {
		t.Errorf("preauthorized unit/kind = %q/%q, want 1/gauge", p.Unit, p.Kind)
	}
	if p := findPoint(t, pts, map[string]string{"tailscale.key.id": "pa"}); p.Attrs["tailscale.key.type"] != "auth" {
		t.Errorf("preauthorized type attr = %q, want auth", p.Attrs["tailscale.key.type"])
	}
}

func TestCollect_PreauthorizedGauge_PerEntityFalse(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "pa", Type: "auth", Reusable: true, Preauthorized: true},
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if pts := rec.MetricPoints("tailscale.key.preauthorized"); len(pts) != 0 {
		t.Errorf("preauthorized gauge emitted with WithPerEntity(false): %+v", pts)
	}
}

func TestCollect_ScopesLog(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)

	t.Run("emits log with scope values when perEntity enabled and scopes present", func(t *testing.T) {
		rec := telemetrytest.New()
		c := keys.New(&fakeLister{keys: []tsapi.Key{
			{ID: "oauth", Type: "client", Description: "tf-runner", Scopes: []string{"devices:read", "dns:read"}},
		}}, 0, time.Hour, func() time.Time { return now })
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}

		r := findLog(t, rec.LogRecords(), "tailscale.key.scopes")
		if r.SeverityText != "INFO" {
			t.Errorf("severity = %q, want INFO", r.SeverityText)
		}
		if r.Attrs["tailscale.key.id"] != "oauth" {
			t.Errorf("key.id = %q, want oauth", r.Attrs["tailscale.key.id"])
		}
		if got := r.Attrs["tailscale.key.scope_values"]; got != "devices:read,dns:read" {
			t.Errorf("scope_values = %q, want %q", got, "devices:read,dns:read")
		}
		// Description must be present as a pii-gatable attr (free_text_details).
		if got := r.Attrs["tailscale.key.description"]; got != "tf-runner" {
			t.Errorf("description attr = %q, want tf-runner", got)
		}
		// Body must be generic: type + count only, no free-text key label or scope list.
		wantBody := "Tailscale key (client) has 2 scope(s)"
		if r.Body != wantBody {
			t.Errorf("body = %q, want %q", r.Body, wantBody)
		}
		// Must NOT embed the key label or raw scope strings in the body.
		for _, banned := range []string{"tf-runner", "devices:read", "dns:read"} {
			if strings.Contains(r.Body, banned) {
				t.Errorf("body %q must not contain %q (must be in attrs only)", r.Body, banned)
			}
		}

		// Count gauge must still be emitted.
		pts := rec.MetricPoints("tailscale.key.scopes")
		p := findPoint(t, pts, map[string]string{"tailscale.key.id": "oauth"})
		if p.Value != 2 {
			t.Errorf("scopes gauge value = %v, want 2", p.Value)
		}
	})

	t.Run("description change emits once", func(t *testing.T) {
		api := &fakeLister{keys: []tsapi.Key{
			{ID: "oauth", Type: "client", Scopes: []string{"dns:read"}},
		}}
		c := keys.New(api, 0, time.Hour, func() time.Time { return now })
		for i, description := range []string{"original", "renamed", "renamed"} {
			api.keys[0].Description = description
			rec := telemetrytest.New()
			if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
				t.Fatal(err)
			}
			count := 0
			for _, r := range rec.LogRecords() {
				if r.EventName == "tailscale.key.scopes" {
					count++
					if r.Attrs["tailscale.key.description"] != description || strings.Contains(r.Body, description) {
						t.Fatalf("poll %d: description must appear only in attributes", i)
					}
				}
			}
			if count != []int{1, 1, 0}[i] {
				t.Fatalf("poll %d: got %d scope events", i, count)
			}
		}
	})

	t.Run("no scopes log when len(Scopes)==0", func(t *testing.T) {
		rec := telemetrytest.New()
		c := keys.New(&fakeLister{keys: []tsapi.Key{
			{ID: "auth", Type: "auth", Reusable: true},
		}}, 0, time.Hour, func() time.Time { return now })
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		for _, r := range rec.LogRecords() {
			if r.EventName == "tailscale.key.scopes" {
				t.Fatalf("unexpected tailscale.key.scopes log for key with no scopes: %+v", r)
			}
		}
	})

	t.Run("no scopes log when perEntity disabled", func(t *testing.T) {
		rec := telemetrytest.New()
		c := keys.New(&fakeLister{keys: []tsapi.Key{
			{ID: "oauth", Type: "client", Scopes: []string{"all:read"}},
		}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		for _, r := range rec.LogRecords() {
			if r.EventName == "tailscale.key.scopes" {
				t.Fatalf("unexpected tailscale.key.scopes log with WithPerEntity(false): %+v", r)
			}
		}
	})
}

// TestCollect_OwnerAttr guards the #165 seam: tailscale.key.owner is set from
// UserID on the expiry/scopes/preauthorized per-key gauges and the expiring
// WARN event, and omitted when UserID is empty.
func TestCollect_OwnerAttr(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	soon := now.Add(30 * time.Minute) // within the 1h expiryWarn window
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "owned", Description: "ci runner", Type: "auth", Reusable: true, Preauthorized: true, Expires: soon, UserID: "uOwner1"},
		{ID: "unowned", Description: "trust cred", Type: "auth", Reusable: true, Expires: now.Add(72 * time.Hour)}, // no UserID
		{ID: "oauth", Type: "client", Scopes: []string{"all:read"}, UserID: "uOwner2"},
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	exp := findPoint(t, rec.MetricPoints("tailscale.key.expiry"), map[string]string{"tailscale.key.id": "owned"})
	if exp.Attrs["tailscale.key.owner"] != "uOwner1" {
		t.Errorf("expiry owner attr = %q, want uOwner1", exp.Attrs["tailscale.key.owner"])
	}
	pa := findPoint(t, rec.MetricPoints("tailscale.key.preauthorized"), map[string]string{"tailscale.key.id": "owned"})
	if pa.Attrs["tailscale.key.owner"] != "uOwner1" {
		t.Errorf("preauthorized owner attr = %q, want uOwner1", pa.Attrs["tailscale.key.owner"])
	}
	sc := findPoint(t, rec.MetricPoints("tailscale.key.scopes"), map[string]string{"tailscale.key.id": "oauth"})
	if sc.Attrs["tailscale.key.owner"] != "uOwner2" {
		t.Errorf("scopes owner attr = %q, want uOwner2", sc.Attrs["tailscale.key.owner"])
	}
	log := findLog(t, rec.LogRecords(), "tailscale.key.expiring")
	if log.Attrs["tailscale.key.owner"] != "uOwner1" {
		t.Errorf("expiring log owner attr = %q, want uOwner1", log.Attrs["tailscale.key.owner"])
	}

	unowned := findPoint(t, rec.MetricPoints("tailscale.key.expiry"), map[string]string{"tailscale.key.id": "unowned"})
	if _, ok := unowned.Attrs["tailscale.key.owner"]; ok {
		t.Errorf("unowned key must not carry tailscale.key.owner, got %+v", unowned.Attrs)
	}
}

// TestCollect_TagsAttr guards the #165 seam: tailscale.key.tags is the sorted,
// comma-joined capabilities.devices.create.tags set on the expiry/preauthorized
// per-key gauges and the expiring WARN event (auth keys only), omitted when empty.
func TestCollect_TagsAttr(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	soon := now.Add(30 * time.Minute)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "tagged", Description: "ci runner", Type: "auth", Reusable: true, Preauthorized: true, Expires: soon, Tags: []string{"tag:z", "tag:a"}},
		{ID: "untagged", Description: "no tags", Type: "auth", Reusable: true, Expires: now.Add(72 * time.Hour)},
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	exp := findPoint(t, rec.MetricPoints("tailscale.key.expiry"), map[string]string{"tailscale.key.id": "tagged"})
	if got := exp.Attrs["tailscale.key.tags"]; got != "tag:a,tag:z" {
		t.Errorf("expiry tags attr = %q, want sorted %q", got, "tag:a,tag:z")
	}
	pa := findPoint(t, rec.MetricPoints("tailscale.key.preauthorized"), map[string]string{"tailscale.key.id": "tagged"})
	if got := pa.Attrs["tailscale.key.tags"]; got != "tag:a,tag:z" {
		t.Errorf("preauthorized tags attr = %q, want sorted %q", got, "tag:a,tag:z")
	}
	log := findLog(t, rec.LogRecords(), "tailscale.key.expiring")
	if got := log.Attrs["tailscale.key.tags"]; got != "tag:a,tag:z" {
		t.Errorf("expiring log tags attr = %q, want sorted %q", got, "tag:a,tag:z")
	}

	untagged := findPoint(t, rec.MetricPoints("tailscale.key.expiry"), map[string]string{"tailscale.key.id": "untagged"})
	if _, ok := untagged.Attrs["tailscale.key.tags"]; ok {
		t.Errorf("untagged key must not carry tailscale.key.tags, got %+v", untagged.Attrs)
	}
}

// TestCollect_KeysByOwner guards the #165 new aggregate: one series per
// owner x type, bounded to keys with a non-empty owner, unaffected by
// WithPerEntity(false).
func TestCollect_KeysByOwner(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "a1", Type: "auth", Reusable: true, Expires: now.Add(48 * time.Hour), UserID: "u1"},
		{ID: "a2", Type: "auth", Reusable: true, Expires: now.Add(48 * time.Hour), UserID: "u1"},
		{ID: "c1", Type: "client", Scopes: []string{"all"}, UserID: "u2"},
		{ID: "noOwner", Type: "auth", Reusable: true, Expires: now.Add(48 * time.Hour)}, // no UserID -> excluded
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.keys.by_owner")
	if len(pts) != 2 {
		t.Fatalf("by_owner points = %d, want 2 (u1/auth + u2/client) (%+v)", len(pts), pts)
	}
	u1 := findPoint(t, pts, map[string]string{"tailscale.key.owner": "u1", "tailscale.key.type": "auth"})
	if u1.Value != 2 {
		t.Errorf("u1/auth by_owner value = %v, want 2", u1.Value)
	}
	if u1.Unit != "1" || u1.Kind != "gauge" {
		t.Errorf("by_owner unit/kind = %q/%q, want 1/gauge", u1.Unit, u1.Kind)
	}
	u2 := findPoint(t, pts, map[string]string{"tailscale.key.owner": "u2", "tailscale.key.type": "client"})
	if u2.Value != 1 {
		t.Errorf("u2/client by_owner value = %v, want 1", u2.Value)
	}
	for _, p := range pts {
		if p.Attrs["tailscale.key.owner"] == "" {
			t.Errorf("by_owner point must never have an empty owner, got %+v", p)
		}
	}
}

// TestCollect_KeysByOwner_NotGatedByPerEntity guards that the aggregate stays
// available when cardinality.per_entity.key (WithPerEntity(false)) is off.
func TestCollect_KeysByOwner_NotGatedByPerEntity(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "a1", Type: "auth", Reusable: true, Expires: now.Add(48 * time.Hour), UserID: "u1"},
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	pts := rec.MetricPoints("tailscale.keys.by_owner")
	if len(pts) != 1 {
		t.Fatalf("by_owner points = %d with WithPerEntity(false), want 1 (aggregate stays on)", len(pts))
	}
}

// TestCollect_ScopeClassGauge guards #415: tailscale.key.scope_class replaces
// the raw scope count as the privilege signal, zero-seeded across every
// tsscope.Class for each scoped credential (mirrors apistate.EmitAvailability's
// zero-seed shape) so a plain synchronous Gauge can never ghost a stale class
// after a credential's scopes change.
func TestCollect_ScopeClassGauge(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "unrestricted", Type: "client", Description: "danger", Scopes: []string{"all"}},
		{ID: "broad-read", Type: "client", Scopes: []string{"all:read"}},
		{ID: "narrow-read", Type: "api", Scopes: []string{"devices:core:read", "dns:read"}},
		{ID: "auth", Type: "auth", Reusable: true}, // no scopes -> no scope_class points
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.key.scope_class")
	wantClasses := []string{"none", "read", "all_read", "write", "all"}

	byKey := func(id string) map[string]float64 {
		out := map[string]float64{}
		for _, p := range pts {
			if p.Attrs["tailscale.key.id"] != id {
				continue
			}
			out[p.Attrs["tailscale.key.scope_class"]] = p.Value
		}
		return out
	}

	checkZeroSeeded := func(id, wantHot string) {
		got := byKey(id)
		if len(got) != len(wantClasses) {
			t.Fatalf("%s: got %d classes, want %d (%v)", id, len(got), len(wantClasses), got)
		}
		for _, c := range wantClasses {
			v, ok := got[c]
			if !ok {
				t.Fatalf("%s: missing zero-seeded class %q, got %v", id, c, got)
			}
			want := 0.0
			if c == wantHot {
				want = 1
			}
			if v != want {
				t.Errorf("%s: class %q = %v, want %v", id, c, v, want)
			}
		}
	}

	checkZeroSeeded("unrestricted", "all")
	checkZeroSeeded("broad-read", "all_read")
	checkZeroSeeded("narrow-read", "read")

	for _, p := range pts {
		if p.Attrs["tailscale.key.id"] == "auth" {
			t.Fatalf("unscoped auth key must not emit scope_class points, got %+v", p)
		}
	}

	// Sanity: the previously-inverted alert scenario. A single "all" scope key
	// must read as the "all" class, and NOT the same or lower rank than eleven
	// narrow read scopes.
	allPts := byKey("unrestricted")
	readPts := byKey("narrow-read")
	if allPts["all"] != 1 || readPts["all"] != 0 {
		t.Fatalf("unrestricted 'all' key and narrow-read key must not collapse to the same class: all=%v read-as-all=%v", allPts["all"], readPts["all"])
	}
}

func TestCollect_ScopeClassGauge_PerEntityFalse(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "oauth", Type: "client", Scopes: []string{"all"}},
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if pts := rec.MetricPoints("tailscale.key.scope_class"); len(pts) != 0 {
		t.Errorf("scope_class emitted with WithPerEntity(false): %+v", pts)
	}
}

// TestCollect_TagScopeAndAllowedTagsCount guards #416: the top-level
// trust-credential AllowedTags (distinct from the nested auto-applied Tags)
// drives a bounded tag_scope class (none|restricted, zero-seeded) plus an
// unconditional count — unconditional because a count of 0 IS the dangerous
// case (no tag restriction = broadest authority) and must never be hidden by
// an "only emit when non-empty" convention.
func TestCollect_TagScopeAndAllowedTagsCount(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "unrestricted", Type: "client", Scopes: []string{"all"}}, // no AllowedTags -> broadest authority
		{ID: "restricted", Type: "client", Scopes: []string{"all"}, AllowedTags: []string{"tag:ci", "tag:prod"}},
		{ID: "token", Type: "api", Scopes: []string{"all"}}, // api tokens carry no top-level tags -> not emitted
		{ID: "auth", Type: "auth", Reusable: true},          // auth keys carry no top-level tags -> not emitted
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	tagScopePts := rec.MetricPoints("tailscale.key.tag_scope")
	byKeyClass := func(id string) map[string]float64 {
		out := map[string]float64{}
		for _, p := range tagScopePts {
			if p.Attrs["tailscale.key.id"] != id {
				continue
			}
			out[p.Attrs["tailscale.key.tag_scope"]] = p.Value
		}
		return out
	}

	unrestricted := byKeyClass("unrestricted")
	if len(unrestricted) != 2 {
		t.Fatalf("unrestricted: got %d tag_scope classes, want 2 (zero-seeded none/restricted): %v", len(unrestricted), unrestricted)
	}
	if unrestricted["none"] != 1 || unrestricted["restricted"] != 0 {
		t.Errorf("unrestricted tag_scope = %v, want none=1 restricted=0", unrestricted)
	}

	restricted := byKeyClass("restricted")
	if restricted["none"] != 0 || restricted["restricted"] != 1 {
		t.Errorf("restricted tag_scope = %v, want none=0 restricted=1", restricted)
	}

	for _, id := range []string{"token", "auth"} {
		if got := byKeyClass(id); len(got) != 0 {
			t.Errorf("%s: tag_scope must not be emitted for non-OAuth-client keys, got %v", id, got)
		}
	}

	countPts := rec.MetricPoints("tailscale.key.allowed_tags")
	cByID := map[string]float64{}
	for _, p := range countPts {
		cByID[p.Attrs["tailscale.key.id"]] = p.Value
	}
	if v, ok := cByID["unrestricted"]; !ok || v != 0 {
		t.Errorf("unrestricted allowed_tags count = %v (ok=%v), want 0 (and it must still be EMITTED)", v, ok)
	}
	if v, ok := cByID["restricted"]; !ok || v != 2 {
		t.Errorf("restricted allowed_tags count = %v (ok=%v), want 2", v, ok)
	}
	if _, ok := cByID["token"]; ok {
		t.Errorf("api tokens must not emit allowed_tags count")
	}
	if _, ok := cByID["auth"]; ok {
		t.Errorf("auth keys must not emit allowed_tags count")
	}
}

func TestCollect_TagScope_PerEntityFalse(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "oauth", Type: "client", Scopes: []string{"all"}},
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	if pts := rec.MetricPoints("tailscale.key.tag_scope"); len(pts) != 0 {
		t.Errorf("tag_scope emitted with WithPerEntity(false): %+v", pts)
	}
	if pts := rec.MetricPoints("tailscale.key.allowed_tags"); len(pts) != 0 {
		t.Errorf("allowed_tags emitted with WithPerEntity(false): %+v", pts)
	}
}

// TestCollect_KeysAgeHistogram guards the keys slice of #426: a bounded fleet
// age distribution, unconditional on per_entity (it is a histogram, not a
// per-entity series), skipping keys with no Created timestamp rather than
// recording a false age of 0.
func TestCollect_KeysAgeHistogram(t *testing.T) {
	now := time.Date(2026, 7, 25, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "week-old", Type: "auth", Reusable: true, Created: now.Add(-7 * 24 * time.Hour)},
		{ID: "no-created", Type: "auth", Reusable: true}, // zero Created -> must be skipped
	}}, 0, time.Hour, func() time.Time { return now }, keys.WithPerEntity(false))
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	pts := rec.MetricPoints("tailscale.keys.age")
	if len(pts) != 1 {
		t.Fatalf("keys.age points = %d, want 1 (one histogram observation; no-created must be skipped) (%+v)", len(pts), pts)
	}
	if pts[0].Kind != "histogram" {
		t.Fatalf("keys.age kind = %q, want histogram", pts[0].Kind)
	}
	if pts[0].Unit != "s" {
		t.Fatalf("keys.age unit = %q, want s", pts[0].Unit)
	}
	wantSecs := float64(7 * 24 * time.Hour / time.Second)
	if pts[0].Value != wantSecs {
		t.Fatalf("keys.age sum = %v, want %v", pts[0].Value, wantSecs)
	}
}

func TestCollect_TypeAndAuthKind(t *testing.T) {
	now := time.Date(2024, 6, 6, 12, 0, 0, 0, time.UTC)
	rec := telemetrytest.New()
	c := keys.New(&fakeLister{keys: []tsapi.Key{
		{ID: "a-eph", Type: "auth", Ephemeral: true, Expires: now.Add(48 * time.Hour)},
		{ID: "a-reuse", Type: "auth", Reusable: true, Expires: now.Add(48 * time.Hour)},
		{ID: "a-once", Type: "auth", Expires: now.Add(48 * time.Hour)},
		{ID: "oauth", Type: "client", Scopes: []string{"all:read"}},
		{ID: "token", Type: "api", Scopes: []string{"all"}, Expires: now.Add(48 * time.Hour)},
		{ID: "legacy", Type: "", Reusable: true, Expires: now.Add(48 * time.Hour)},
	}}, 0, time.Hour, func() time.Time { return now })
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}

	// Per-key expiry gauge must report the real keyType + auth_kind.
	exp := rec.MetricPoints("tailscale.key.expiry")
	check := func(id, wantType, wantKind string) {
		p := findPoint(t, exp, map[string]string{"tailscale.key.id": id})
		if p.Attrs["tailscale.key.type"] != wantType {
			t.Errorf("%s type = %q, want %q", id, p.Attrs["tailscale.key.type"], wantType)
		}
		if p.Attrs["tailscale.key.auth_kind"] != wantKind {
			t.Errorf("%s auth_kind = %q, want %q", id, p.Attrs["tailscale.key.auth_kind"], wantKind)
		}
	}
	check("a-eph", "auth", "ephemeral")
	check("a-reuse", "auth", "reusable")
	check("a-once", "auth", "onetime")
	check("token", "api", "none")
	check("legacy", "auth", "reusable") // empty Type falls back to auth
	// "oauth" has no expiry, so no expiry point — assert via the count instead.

	// Count buckets must use the real keyType, not the old onetime catch-all.
	counts := rec.MetricPoints("tailscale.keys.count")
	findPoint(t, counts, map[string]string{"tailscale.key.type": "client", "tailscale.key.auth_kind": "none"})
	findPoint(t, counts, map[string]string{"tailscale.key.type": "api", "tailscale.key.auth_kind": "none"})
	findPoint(t, counts, map[string]string{"tailscale.key.type": "auth", "tailscale.key.auth_kind": "ephemeral"})
}

// TestCollect_KeyLifecycleSurvivesRestart pins that a restarted collector
// sharing the same durable evidence store does not re-announce keys it already
// announced. Re-emitting tailscale.key.created on every restart sent records
// stamped with each key's original creation time, which backends with a
// bounded acceptance window (Loki rejects >7d) refuse, tripping the ingress
// permanent-rejection loss advisory on every rollout.
func TestCollect_KeyLifecycleSurvivesRestart(t *testing.T) {
	now := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	api := &fakeLister{keys: []tsapi.Key{{
		ID: "k-old", Type: "auth", Created: now.Add(-48 * time.Hour), Revoked: now.Add(-24 * time.Hour),
	}}}
	store := collector.NewMemoryStore()

	collect := func(c *keys.Collector) *telemetrytest.Recorder {
		t.Helper()
		rec := telemetrytest.New()
		if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
			t.Fatalf("Collect: %v", err)
		}
		return rec
	}

	first := collect(keys.New(api, 0, time.Hour, clock, keys.WithEvidenceStore(store)))
	if got := len(logsNamed(first, keys.EventKeyCreated)); got != 1 {
		t.Fatalf("first process created logs = %d, want 1", got)
	}
	if got := len(logsNamed(first, keys.EventKeyRevoked)); got != 1 {
		t.Fatalf("first process revoked logs = %d, want 1", got)
	}

	now = now.Add(5 * time.Minute)
	restarted := keys.New(api, 0, time.Hour, clock, keys.WithEvidenceStore(store))
	second := collect(restarted)
	if got := len(logsNamed(second, keys.EventKeyCreated)); got != 0 {
		t.Errorf("restarted process re-emitted created logs = %d, want 0", got)
	}
	if got := len(logsNamed(second, keys.EventKeyRevoked)); got != 0 {
		t.Errorf("restarted process re-emitted revoked logs = %d, want 0", got)
	}

	// A key created after the persisted evidence is still news.
	api.keys = append(api.keys, tsapi.Key{ID: "k-new", Type: "auth", Created: now.Add(-time.Minute)})
	third := collect(restarted)
	created := logsNamed(third, keys.EventKeyCreated)
	if len(created) != 1 || created[0].Attrs["tailscale.key.id"] != "k-new" {
		t.Fatalf("new key created logs = %+v, want exactly k-new", created)
	}
}

// TestCollect_KeyLifecycleOlderThanHorizonIsBaseline pins that a cold start
// (no evidence) records long-past transitions as baseline instead of emitting
// log records timestamped beyond what log backends accept.
func TestCollect_KeyLifecycleOlderThanHorizonIsBaseline(t *testing.T) {
	now := time.Date(2026, 10, 22, 0, 0, 0, 0, time.UTC)
	api := &fakeLister{keys: []tsapi.Key{
		{ID: "k-ancient", Type: "auth", Created: now.Add(-400 * 24 * time.Hour), Revoked: now.Add(-30 * 24 * time.Hour)},
		{ID: "k-recent", Type: "auth", Created: now.Add(-2 * 24 * time.Hour)},
	}}
	c := keys.New(api, 0, time.Hour, func() time.Time { return now })
	rec := telemetrytest.New()
	if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
		t.Fatalf("Collect: %v", err)
	}
	created := logsNamed(rec, keys.EventKeyCreated)
	if len(created) != 1 || created[0].Attrs["tailscale.key.id"] != "k-recent" {
		t.Fatalf("created logs = %+v, want only k-recent", created)
	}
	if got := len(logsNamed(rec, keys.EventKeyRevoked)); got != 0 {
		t.Fatalf("revoked logs for a 30-day-old revocation = %d, want 0", got)
	}
	for _, lr := range rec.LogRecords() {
		if now.Sub(lr.Timestamp) > 6*24*time.Hour {
			t.Errorf("log %s timestamp %v is beyond the acceptance horizon", lr.EventName, lr.Timestamp)
		}
	}
}

func TestCollect_KeyLifecycleSharedHorizon(t *testing.T) {
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name string
		age  time.Duration
		want int
	}{{"shorter", time.Hour, 0}, {"disabled", 0, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			c := keys.New(&fakeLister{keys: []tsapi.Key{{ID: "historical", Type: "auth", Created: now.Add(-30 * 24 * time.Hour)}}}, 0, time.Hour, func() time.Time { return now }, keys.WithLogMaxRecordAge(tc.age))
			rec := telemetrytest.New()
			if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
				t.Fatal(err)
			}
			if got := len(logsNamed(rec, keys.EventKeyCreated)); got != tc.want {
				t.Fatalf("created=%d want %d", got, tc.want)
			}
		})
	}
}

func TestKeyGaugesDropWhenKeyRemoved(t *testing.T) {
	for _, perEntity := range []bool{true, false} {
		t.Run(strconv.FormatBool(perEntity), func(t *testing.T) {
			now := time.Unix(1700000000, 0)
			api := &fakeLister{keys: []tsapi.Key{
				{ID: "example-client", Type: "client", UserID: "example-owner", Scopes: []string{"all"}, AllowedTags: []string{"tag:example-web"}, Expires: now.Add(time.Hour)},
				{ID: "example-auth", Type: "auth", Preauthorized: true, Expires: now.Add(time.Hour)},
			}}
			c := keys.New(api, 0, 0, func() time.Time { return now }, keys.WithPerEntity(perEntity))
			rec := telemetrytest.New()
			collect := func() {
				t.Helper()
				if err := c.Collect(context.Background(), rec.Emitter()); err != nil {
					t.Fatal(err)
				}
			}
			collect()
			names := []string{keys.MetricKeyExpiry, keys.MetricKeyScopes, keys.MetricKeyScopeClass, keys.MetricKeyTagScope, keys.MetricKeyAllowedTags, keys.MetricKeyPreauthorized, keys.MetricKeysCount, keys.MetricKeysByOwner}
			before := make(map[string][]telemetrytest.MetricPoint)
			for _, name := range names {
				before[name] = rec.MetricPoints(name)
			}
			api.err = errors.New("synthetic list failure")
			if err := c.Collect(context.Background(), rec.Emitter()); err == nil {
				t.Fatal("expected list error")
			}
			for _, name := range names {
				if got := rec.MetricPoints(name); !sameMetricPoints(got, before[name]) {
					t.Errorf("%s changed on failed list", name)
				}
			}
			api.err = nil
			// Retain the auth key unchanged: its exact metadata and value must survive.
			api.keys = api.keys[1:]
			collect()
			for _, name := range names {
				for _, point := range rec.MetricPoints(name) {
					if point.Attrs["tailscale.key.id"] == "example-client" || point.Attrs["tailscale.key.type"] == "client" {
						t.Errorf("%s retains removed client: %v", name, point)
					}
					if point.Attrs["tailscale.key.id"] == "example-auth" {
						found := false
						for _, old := range before[name] {
							if reflect.DeepEqual(old, point) {
								found = true
							}
						}
						if !found {
							t.Errorf("%s changed surviving auth point: %v", name, point)
						}
					}
				}
			}
			var count float64
			for _, point := range rec.MetricPoints(keys.MetricKeysCount) {
				count += point.Value
			}
			if count != 1 {
				t.Errorf("remaining key count = %v, want 1", count)
			}
			api.keys[0].Invalid = true
			api.keys[0].Revoked = now
			collect()
			if got := rec.MetricPoints(keys.MetricKeyExpiry); len(got) != 0 {
				t.Errorf("revoked expiry remains: %v", got)
			}
			api.keys = nil
			collect()
			for _, name := range names {
				if got := rec.MetricPoints(name); len(got) != 0 {
					t.Errorf("%s retains removed keys/buckets: %v", name, got)
				}
			}
		})
	}
}

// sameMetricPoints compares snapshots without depending on SDK iteration order.
func sameMetricPoints(a, b []telemetrytest.MetricPoint) bool {
	if len(a) != len(b) {
		return false
	}
	for _, point := range a {
		found := false
		for _, other := range b {
			if reflect.DeepEqual(point, other) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}
