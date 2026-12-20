package oauthapps_test

import (
	"fmt"
	"regexp"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/collector/oauthapps"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry/pii"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

func TestAppChangeEvents(t *testing.T) {
	const (
		uriA  = "https://example.com/private-a"
		uriB  = "https://example.com/private-b"
		uriC  = "https://example.com/private-c"
		attrA = "custom:private-a"
		attrB = "custom:private-b"
		attrC = "custom:private-c"
	)
	now := time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)
	api := &fakeLister{apps: []tsapi.OAuthApp{
		{ID: "one", Name: "private-name", RedirectURIs: []string{uriA, uriB}, AllowedNodeAttributes: []string{attrA, attrB}},
	}}
	c := oauthapps.New(api, 0, oauthapps.WithClock(func() time.Time { return now }))
	forbidden := regexp.MustCompile("private-|[[:xdigit:]]{64}")
	poll := func(id, change, updated string) {
		t.Helper()
		rec := telemetrytest.NewWithPII(oauthCatsOff(pii.CatFreeTextDetails))
		if err := c.Collect(t.Context(), rec.Emitter()); err != nil {
			t.Fatal(err)
		}
		for _, name := range rec.MetricNames() {
			if forbidden.MatchString(fmt.Sprint(rec.MetricPoints(name))) {
				t.Errorf("private data in %s", name)
			}
		}
		var events []telemetrytest.LogRecord
		for _, lr := range rec.LogRecords() {
			if forbidden.MatchString(fmt.Sprint(lr)) {
				t.Errorf("private data in %s", lr.EventName)
			}
			if lr.EventName == oauthapps.EventAppInfo {
				events = append(events, lr)
			}
		}
		if change == "" {
			if len(events) != 0 {
				t.Fatalf("unexpected app events: %v", events)
			}
			return
		}
		if len(events) != 1 {
			t.Fatalf("want one %s event, got %v", change, events)
		}
		attrs := events[0].Attrs
		got, present := attrs["tailscale.oauth_app.updated"]
		if attrs["tailscale.oauth_app.id"] != id || attrs["tailscale.oauth_app.change"] != change || got != updated || present != (updated != "") {
			t.Fatalf("want %s %s updated %q, got %v", id, change, updated, attrs)
		}
	}
	poll("one", "first_seen", "")
	api.apps = append(api.apps, tsapi.OAuthApp{ID: "two"})
	poll("two", "first_seen", "")
	a := &api.apps[0]
	a.RedirectURIs = []string{uriB, uriA, uriB}
	a.AllowedNodeAttributes = []string{attrB, attrA, attrA}
	poll("", "", "")
	a.RedirectURIs = []string{uriB, uriA}
	a.AllowedNodeAttributes = []string{attrB, attrA}
	poll("", "", "")
	a.RedirectURIs[0] = uriC
	poll("one", "redirect_uris", "")
	a.AllowedNodeAttributes[1] = attrC
	poll("one", "allowed_node_attributes", "")
	a.RedirectURIs = append(a.RedirectURIs, uriB)
	a.AllowedNodeAttributes = append(a.AllowedNodeAttributes, attrA)
	a.Updated = now
	poll("one", "redirect_uris,allowed_node_attributes", "2026-01-02T00:00:00Z")
	a.RedirectURIs = nil
	a.AllowedNodeAttributes = nil
	poll("one", "redirect_uris,allowed_node_attributes", "2026-01-02T00:00:00Z")
	a.Updated = time.Time{}
	poll("", "", "")
	a.Updated = now
	poll("", "", "")
	a.Updated = now.Add(time.Second)
	poll("one", "timestamp_only", "2026-01-02T00:00:01Z")
	poll("", "", "")
	api.apps = api.apps[:1]
	now = now.Add(24 * time.Hour)
	poll("one", "reminder", "2026-01-02T00:00:01Z")
	a.Name = "private-renamed"
	a.Scopes = []string{"devices:read", "users:read"}
	poll("one", "name,scopes", "2026-01-02T00:00:01Z")
	a.Scopes[0], a.Scopes[1] = a.Scopes[1], a.Scopes[0]
	poll("", "", "")
}
