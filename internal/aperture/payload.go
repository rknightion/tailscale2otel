package aperture

import (
	"encoding/json"
	"net/url"
	"slices"
	"strings"

	"github.com/rknightion/tailscale2otel/v6/internal/boundedtext"
)

// optional decodes a field that must never reject its delivery. A null or a
// value of the wrong type leaves ok false.
type optional[T any] struct {
	value T
	ok    bool
}

func (o *optional[T]) UnmarshalJSON(data []byte) error {
	var v *T
	if json.Unmarshal(data, &v) == nil && v != nil {
		o.value, o.ok = *v, true
	}
	return nil
}

// completion holds the only payload fields the receiver reads. Prompts, replies
// and tool calls are never decoded.
type completion struct {
	Metadata  optional[metadata] `json:"metadata"`
	Inference json.RawMessage    `json:"inference"`
	Cost      optional[estimate] `json:"estimated_cost"`
	Quotas    optional[quotas]   `json:"quotas"`
}

type metadata struct {
	Stage     optional[string]   `json:"stage"`
	Events    optional[[]string] `json:"events"`
	RequestID optional[string]   `json:"request_id"`
	SessionID optional[string]   `json:"session_id"`
	Provider  optional[string]   `json:"provider"`
	Model     optional[string]   `json:"model"`
	Login     optional[string]   `json:"login_name"`
	UserAgent optional[string]   `json:"user_agent"`
	URL       optional[string]   `json:"url"`
	NodeID    optional[string]   `json:"stable_node_id"`
	Cost      optional[estimate] `json:"estimated_cost"`
	Quotas    optional[quotas]   `json:"quotas"`
}

type estimate struct {
	Dollars optional[float64] `json:"dollars"`
	Basis   optional[string]  `json:"cost_basis"`
	Usage   optional[usage]   `json:"usage"`
}

type usage struct {
	Input     optional[int64] `json:"input_tokens"`
	Output    optional[int64] `json:"output_tokens"`
	Cached    optional[int64] `json:"cached_tokens"`
	Reasoning optional[int64] `json:"reasoning_tokens"`
}

// quotas maps a bucket name to its state. Amounts are nanodollars.
type quotas map[string]optional[quotaBucket]

type quotaBucket struct {
	Current  optional[float64] `json:"current"`
	Capacity optional[float64] `json:"capacity"`
}

// admit merges the two documented positions of the estimate and quotas, then
// returns the name of the first failed admission check, or "" when all pass.
func (c *completion) admit() string {
	m := c.Metadata.value
	switch {
	case m.Stage.value != "post_complete":
		return "unexpected_stage"
	case !slices.Equal(m.Events.value, []string{"entire_request"}):
		return "unexpected_events"
	case strings.TrimSpace(m.RequestID.value) == "":
		return "missing_request_id"
	case m.Cost.ok && c.Cost.ok:
		return "conflicting_cost"
	}
	if m.Cost.ok {
		c.Cost = m.Cost
	}
	if m.Quotas.ok {
		c.Quotas = m.Quotas
	}
	if c.Cost.value.Dollars.value < 0 {
		return "negative_cost"
	}
	for _, n := range c.tokens() {
		if n.value < 0 {
			return "negative_tokens"
		}
	}
	return ""
}

func (c *completion) tokens() map[string]optional[int64] {
	u := c.Cost.value.Usage.value
	return map[string]optional[int64]{"input": u.Input, "output": u.Output, "cached": u.Cached, "reasoning": u.Reasoning}
}

// endpointPath drops the host, credentials, query and fragment, any of which
// can carry a secret.
func endpointPath(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return boundedtext.String(u.EscapedPath(), maxLogText)
}
