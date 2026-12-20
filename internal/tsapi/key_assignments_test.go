package tsapi

import (
	"bytes"
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type keyAssignmentCandidate struct {
	ID           string `json:"id"`
	KeyType      string `json:"keyType"`
	Capabilities struct {
		Devices struct {
			Create struct {
				NodeAttributes json.RawMessage `json:"nodeAttributes"`
			} `json:"create"`
		} `json:"devices"`
	} `json:"capabilities"`
}

type keyAssignmentCounts struct {
	Observed int
	Reported int
	Assigned int
}

type keyAssignmentSnapshot struct {
	counts keyAssignmentCounts
	// This baseline is for comparison in memory only. The summary is counts.
	byID map[string]map[string]any
}

func readKeyAssignments(ctx context.Context, c *Client) (keyAssignmentSnapshot, error) {
	var response struct {
		Keys []keyAssignmentCandidate `json:"keys"`
	}
	// Replace only the response projection on the existing KeysRich HTTP path.
	if err := c.getJSON(ctx, c.keysURL(), &response); err != nil {
		return keyAssignmentSnapshot{}, err
	}

	snapshot := keyAssignmentSnapshot{byID: make(map[string]map[string]any)}
	for _, key := range response.Keys {
		if key.KeyType != "auth" {
			continue
		}
		snapshot.counts.Observed++
		attrs := decodeKeyAssignmentMap(key.Capabilities.Devices.Create.NodeAttributes)
		if attrs == nil {
			continue
		}
		snapshot.counts.Reported++
		if len(attrs) > 0 {
			snapshot.counts.Assigned++
		}
		if key.ID != "" {
			snapshot.byID[key.ID] = attrs
		}
	}
	return snapshot, nil
}

func decodeKeyAssignmentMap(raw json.RawMessage) map[string]any {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var attrs map[string]any
	if err := decoder.Decode(&attrs); err != nil {
		return nil
	}
	for _, value := range attrs {
		switch value := value.(type) {
		case string, bool:
		case json.Number:
			// Keep plain integer tokens exact, including integers beyond
			// float64 precision. Alternate number spellings are unreported
			// in this prototype.
			if strings.ContainsAny(value.String(), ".eE") {
				return nil
			}
		default:
			return nil
		}
	}
	return attrs
}

func (current keyAssignmentSnapshot) changedSince(previous keyAssignmentSnapshot) int {
	changed := 0
	for id, attrs := range current.byID {
		if old, ok := previous.byID[id]; ok && !maps.Equal(old, attrs) {
			changed++
		}
	}
	return changed
}

func TestKeyAssignments_ListPresence(t *testing.T) {
	const body = `{"keys":[
	  {"id":"omitted","keyType":"auth","capabilities":{"devices":{"create":{"tags":["tag:example"]}}}},
	  {"id":"absent-parent","keyType":"auth"},
	  {"id":"null-map","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":null}}}},
	  {"id":"empty-map","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":{}}}}},
	  {"id":"assigned","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":{
	    "custom:text":"sample","custom:number":12,"custom:flag":false
	  }}}}},
	  {"id":"other-shape","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":[]}}}},
	  {"id":"oauth","keyType":"client","capabilities":{"devices":{"create":{"nodeAttributes":{
	    "custom:text":"sample"
	  }}}}},
	  {"id":"untyped","capabilities":{"devices":{"create":{"nodeAttributes":{"custom:text":"sample"}}}}}
	]}`
	client := newKeyAssignmentsFixtureClient(t, http.StatusOK, body)
	keys, err := client.KeysRich(t.Context())
	if err != nil {
		t.Fatalf("KeysRich: %v", err)
	}
	if len(keys) != 8 {
		t.Fatalf("KeysRich inventory has %d keys, want 8", len(keys))
	}
	if keys[0].Type != "auth" || len(keys[0].Tags) != 1 || keys[0].Tags[0] != "tag:example" {
		t.Fatal("KeysRich lost the existing auth key type or registration tags")
	}

	snapshot, err := readKeyAssignments(t.Context(), client)
	if err != nil {
		t.Fatalf("read assignment coverage: %v", err)
	}
	if want := (keyAssignmentCounts{Observed: 6, Reported: 2, Assigned: 1}); snapshot.counts != want {
		t.Errorf("assignment coverage = %+v, want %+v", snapshot.counts, want)
	}
	if attrs, ok := snapshot.byID["empty-map"]; !ok || len(attrs) != 0 {
		t.Error("explicit empty map must report a known count of zero")
	}
	if got := len(snapshot.byID["assigned"]); got != 3 {
		t.Errorf("reported per-key count = %d, want 3", got)
	}
	for _, id := range []string{"omitted", "absent-parent", "null-map", "other-shape", "oauth", "untyped"} {
		if _, found := snapshot.byID[id]; found {
			t.Errorf("%s must not produce a per-key assignment count", id)
		}
	}
}

func TestKeyAssignments_ObservedChanges(t *testing.T) {
	const (
		populated = `{"custom:text":"sample","custom:number":9007199254740992,"custom:flag":false}`
		reordered = `{"custom:flag":false,"custom:number":9007199254740992,"custom:text":"sample"}`
		value     = `{"custom:text":"sample","custom:number":9007199254740993,"custom:flag":false}`
		valueType = `{"custom:text":"sample","custom:number":"9007199254740992","custom:flag":false}`
		renamed   = `{"custom:other":"sample","custom:number":9007199254740992,"custom:flag":false}`
	)
	for _, tc := range []struct {
		name    string
		before  string
		after   string
		changed int
	}{
		{name: "reordered map", before: populated, after: reordered},
		{name: "same count different value", before: populated, after: value, changed: 1},
		{name: "same count different value type", before: populated, after: valueType, changed: 1},
		{name: "same count different name", before: populated, after: renamed, changed: 1},
		{name: "explicitly cleared", before: populated, after: `{}`, changed: 1},
		{name: "first sight", after: populated},
		{name: "disappeared", before: populated},
		{name: "visibility lost", before: populated, after: `null`},
		{name: "visibility restored", before: `null`, after: populated},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := readKeyAssignmentsFixture(t, tc.before)
			after := readKeyAssignmentsFixture(t, tc.after)
			if got := after.changedSince(before); got != tc.changed {
				t.Errorf("changed key count = %d, want %d", got, tc.changed)
			}
		})
	}
}

func TestKeyAssignments_ListUnavailable(t *testing.T) {
	client := newKeyAssignmentsFixtureClient(t, http.StatusForbidden, `{}`)
	snapshot, err := readKeyAssignments(t.Context(), client)
	if code, ok := StatusCode(err); !ok || code != http.StatusForbidden {
		t.Fatalf("list error = %v, want HTTP 403", err)
	}
	if snapshot.byID != nil {
		t.Error("an unavailable list must not return a successful zero-key snapshot")
	}
}

func readKeyAssignmentsFixture(t *testing.T, attrs string) keyAssignmentSnapshot {
	t.Helper()
	body := `{"keys":[]}`
	if attrs != "" {
		body = `{"keys":[{"id":"assigned","keyType":"auth","capabilities":{"devices":{"create":{"nodeAttributes":` + attrs + `}}}}]}`
	}
	client := newKeyAssignmentsFixtureClient(t, http.StatusOK, body)
	snapshot, err := readKeyAssignments(t.Context(), client)
	if err != nil {
		t.Fatalf("read assignment coverage: %v", err)
	}
	return snapshot
}

func newKeyAssignmentsFixtureClient(t *testing.T, status int, body string) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.RequestURI() != "/api/v2/tailnet/example.com/keys?all=true" {
			http.Error(w, "expected unified key list request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	client, err := NewClient(Options{Tailnet: "example.com", BaseURL: srv.URL, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("new fixture client: %v", err)
	}
	return client
}
