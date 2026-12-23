package devices_test

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/rknightion/tailscale2otel/v6/internal/telemetrytest"
)

// derpInventory is a test-only model of the public map and its reportable
// changes. It retains historical names so old device observations can be
// resolved without requiring endpoint information.
type derpInventory struct {
	current map[int]derpInventoryRegion
	missing map[int]bool
	names   map[string]map[int]struct{}
}

type derpInventoryRegion struct {
	name, code          string
	latitude, longitude float64
	located             bool
}

type derpInventoryChange struct {
	kind                     string
	name, code, cityLocation bool
}

func (d *derpInventory) refresh(ctx context.Context, client *http.Client, url string) (map[int]derpInventoryChange, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("public DERP map HTTP status %d", resp.StatusCode)
	}
	const limit = 256 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if len(body) > limit {
		return nil, errors.New("public DERP map exceeds response limit")
	}
	next, err := decodeDERPInventory(body)
	if err != nil {
		return nil, err
	}
	return d.apply(next), nil
}

func decodeDERPInventory(body []byte) (map[int]derpInventoryRegion, error) {
	var wire struct {
		Regions map[string]*struct {
			RegionID               int
			RegionName, RegionCode string
			Latitude, Longitude    *float64
			Nodes                  []struct{ RegionID int }
		}
	}
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("decode public DERP map: %w", err)
	}
	if len(wire.Regions) == 0 {
		return nil, errors.New("public DERP map has no regions")
	}
	next := make(map[int]derpInventoryRegion, len(wire.Regions))
	for key, region := range wire.Regions {
		if region == nil || region.RegionID <= 0 || key != strconv.Itoa(region.RegionID) ||
			strings.TrimSpace(region.RegionName) == "" || strings.TrimSpace(region.RegionCode) == "" ||
			len(region.Nodes) == 0 {
			return nil, errors.New("invalid public DERP region")
		}
		for _, node := range region.Nodes {
			if node.RegionID != region.RegionID {
				return nil, errors.New("DERP node has a mismatched region ID")
			}
		}
		metadata := derpInventoryRegion{name: region.RegionName, code: region.RegionCode}
		if region.Latitude != nil && region.Longitude != nil {
			if *region.Latitude < -90 || *region.Latitude > 90 || *region.Longitude < -180 || *region.Longitude > 180 {
				return nil, errors.New("invalid public DERP region location")
			}
			metadata.latitude, metadata.longitude, metadata.located = *region.Latitude, *region.Longitude, true
		}
		next[region.RegionID] = metadata
	}
	return next, nil
}

func (d *derpInventory) apply(next map[int]derpInventoryRegion) map[int]derpInventoryChange {
	baseline := d.current == nil
	if baseline {
		d.current = make(map[int]derpInventoryRegion)
		d.missing = make(map[int]bool)
		d.names = make(map[string]map[int]struct{})
	}
	changes := make(map[int]derpInventoryChange)
	for id, region := range next {
		delete(d.missing, id)
		previous, present := d.current[id]
		d.current[id] = region
		if d.names[region.name] == nil {
			d.names[region.name] = make(map[int]struct{})
		}
		d.names[region.name][id] = struct{}{}

		switch {
		case baseline:
		case !present:
			changes[id] = derpInventoryChange{kind: "added"}
		default:
			change := derpInventoryChange{
				name: previous.name != region.name,
				code: previous.code != region.code,
				cityLocation: previous.located && region.located &&
					(previous.latitude != region.latitude || previous.longitude != region.longitude),
			}
			if change.name || change.code || change.cityLocation {
				change.kind = "changed"
				changes[id] = change
			}
		}
	}

	for id := range d.current {
		if _, present := next[id]; present {
			continue
		}
		if d.missing[id] {
			delete(d.current, id)
			delete(d.missing, id)
			changes[id] = derpInventoryChange{kind: "retired"}
		} else {
			d.missing[id] = true
		}
	}
	return changes
}

type derpInventoryObservation struct {
	regionID                     int
	retired                      bool
	devices, preferred, minDelay float64
}

// observations retains name-keyed rollups. A missing or ambiguous name gets
// no ID, and names resolving to the same ID stay separate within a poll.
func (d *derpInventory) observations(rec *telemetrytest.Recorder) map[string]derpInventoryObservation {
	counts := byRegion(rec.MetricPoints("tailscale.derp.region.devices"))
	preferred := byRegion(rec.MetricPoints("tailscale.derp.region.preferred"))
	delays := byRegion(rec.MetricPoints("tailscale.derp.region.latency_min"))
	out := make(map[string]derpInventoryObservation, len(delays))
	for name, delay := range delays {
		observation := derpInventoryObservation{devices: counts[name], preferred: preferred[name], minDelay: delay}
		if candidates := d.names[name]; len(candidates) == 1 {
			for id := range candidates {
				observation.regionID = id
				_, active := d.current[id]
				observation.retired = !active
			}
		}
		out[name] = observation
	}
	return out
}

// comparableDERPPoll finds a single active series for the region in this
// poll. Rollup counts alone cannot deduplicate devices across multiple aliases.
func comparableDERPPoll(poll map[string]derpInventoryObservation, id int) (derpInventoryObservation, bool) {
	var result derpInventoryObservation
	for _, o := range poll {
		if o.regionID != id || o.retired || o.devices <= 0 {
			continue
		}
		if result.regionID != 0 {
			return derpInventoryObservation{}, false
		}
		result = o
	}
	return result, result.regionID != 0
}
