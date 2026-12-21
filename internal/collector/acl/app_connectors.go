package acl

import (
	"encoding/json"
	"regexp"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/enrich"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

const (
	appConnectorCapability = "tailscale.com/app-connectors"
	attrOnlineCandidates   = "online_candidates"
)

const (
	candidatesNone = iota
	candidatesOne
	candidatesMultiple
	candidatesUnknown
)

var connectorTagPattern = regexp.MustCompile(`^tag:[a-zA-Z][a-zA-Z0-9-]*$`)

// WithAppConnectorInventory enables candidate coverage using only device polls
// from the same tailnet. The snapshot must be within twice the device poll
// interval and any configured cache staleness bound.
func WithAppConnectorInventory(cache *enrich.DeviceCache, deviceInterval time.Duration) Option {
	return func(c *Collector) {
		if deviceInterval <= 0 {
			deviceInterval = time.Minute
		}
		c.connectorInventory = cache
		// Bound the multiplication for callers using extreme durations.
		deviceInterval = min(deviceInterval, time.Duration(1<<62-1))
		c.connectorMaxAge = 2 * deviceInterval
	}
}

func (c *Collector) emitAppConnectors(e telemetry.Emitter, policy map[string]json.RawMessage) {
	if c.connectorInventory == nil {
		return
	}
	apps, ok := appConnectorEntries(policy)
	if !ok {
		c.clearAppConnectors(e)
		return
	}

	var counts [4]int
	if len(apps) > 0 {
		devices := c.connectorInventory.FreshSnapshot(c.connectorMaxAge)
		if devices == nil {
			counts[candidatesUnknown] = len(apps)
		} else {
			tags := connectorCandidates(devices)
			for _, app := range apps {
				counts[classifyAppConnector(app, tags)]++
			}
		}
	}

	points := make([]telemetry.GaugePoint, 0, len(counts))
	for index, state := range [...]string{"none", "one", "multiple", "unknown"} {
		points = append(points, telemetry.GaugePoint{
			Value: float64(counts[index]),
			Attrs: telemetry.Attrs{attrOnlineCandidates: state},
		})
	}
	e.GaugeSnapshot(docAppConnectorApps.Name, docAppConnectorApps.Unit, docAppConnectorApps.Description, points)
}

func (c *Collector) clearAppConnectors(e telemetry.Emitter) {
	if c.connectorInventory != nil {
		e.GaugeSnapshot(docAppConnectorApps.Name, docAppConnectorApps.Unit, docAppConnectorApps.Description, nil)
	}
}

func appConnectorEntries(policy map[string]json.RawMessage) ([]json.RawMessage, bool) {
	if policy == nil {
		return nil, false
	}
	raw, exists := policy["nodeAttrs"]
	if !exists {
		return nil, true
	}
	var nodeAttrs []struct {
		App map[string]json.RawMessage `json:"app"`
	}
	if json.Unmarshal(raw, &nodeAttrs) != nil {
		return nil, false
	}
	var all []json.RawMessage
	for _, rule := range nodeAttrs {
		raw, ok := rule.App[appConnectorCapability]
		if !ok {
			continue
		}
		var apps []json.RawMessage
		if json.Unmarshal(raw, &apps) != nil {
			return nil, false
		}
		all = append(all, apps...)
	}
	return all, true
}

type tagCandidates struct {
	firstOnline string
	multiple    bool
	unknown     bool
}

// Retain only the information needed to establish zero, one or multiple
// distinct online devices. Tags can overlap across devices and applications.
func connectorCandidates(devices []enrich.DeviceMeta) map[string]tagCandidates {
	tags := make(map[string]tagCandidates)
	for _, device := range devices {
		if device.External || (!device.Online && !device.OnlineUnknown) {
			continue
		}
		for _, tag := range device.Tags {
			match := tags[tag]
			switch {
			case device.OnlineUnknown:
				match.unknown = true
			case match.firstOnline == "":
				match.firstOnline = device.NodeID
			case match.firstOnline != device.NodeID:
				match.multiple = true
			}
			tags[tag] = match
		}
	}
	return tags
}

func classifyAppConnector(raw json.RawMessage, tags map[string]tagCandidates) int {
	var app struct {
		Connectors []string `json:"connectors"`
	}
	if json.Unmarshal(raw, &app) != nil || len(app.Connectors) == 0 {
		return candidatesUnknown
	}
	firstOnline := ""
	var multiple, unknown bool
	for _, tag := range app.Connectors {
		if !connectorTagPattern.MatchString(tag) {
			return candidatesUnknown
		}
		match := tags[tag]
		unknown = unknown || match.unknown
		multiple = multiple || match.multiple
		if match.firstOnline != "" {
			multiple = multiple || (firstOnline != "" && firstOnline != match.firstOnline)
			firstOnline = match.firstOnline
		}
	}
	switch {
	case multiple:
		return candidatesMultiple
	case unknown:
		return candidatesUnknown
	case firstOnline != "":
		return candidatesOne
	default:
		return candidatesNone
	}
}
