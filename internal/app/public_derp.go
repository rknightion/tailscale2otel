package app

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/appcatalog"
	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/devices"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

const (
	publicDERPURL  = "https://controlplane.tailscale.com/derpmap/default"
	maxDERPBody    = 256 << 10
	maxDERPRegions = 256
	retiredPolls   = 7
)

type publicRegion struct {
	Name, Code          string
	Latitude, Longitude *float64
	Missing             bool
	Aliases             []string
	Retired             int `json:",omitzero"`
}

type publicMap map[int]publicRegion

type publicInventory struct {
	// Only the poller owns the mutable checkpoint. Each device poll reads
	// one immutable index, even if the daily refresh overlaps collection.
	index   atomic.Pointer[map[string]devices.DERPMatch]
	regions publicMap
	key     string
	last    time.Time
	success float64
}

func (inventory *publicInventory) run(ctx context.Context, store collector.CheckpointStore, e telemetry.Emitter, logger *slog.Logger, interval time.Duration, transport http.RoundTripper) {
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer inventory.index.Store(nil)
	// A new leadership term must start from the shared checkpoint.
	inventory.regions, inventory.key, inventory.last = nil, "", time.Time{}
	inventory.restore(store)
	daily := time.NewTicker(24 * time.Hour)
	defer daily.Stop()
	report := time.NewTicker(interval)
	defer report.Stop()
	for ctx.Err() == nil {
		if category := inventory.refresh(ctx, client, store, e); category != "" && ctx.Err() == nil {
			logger.Warn("public DERP inventory refresh failed", "category", category)
		}
		if ctx.Err() != nil {
			return
		}
		inventory.report(e)
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case <-daily.C:
				break wait
			case <-report.C:
				inventory.report(e)
			}
		}
	}
}

func (p *publicInventory) report(e telemetry.Emitter) {
	timestamp := float64(0)
	if !p.last.IsZero() {
		timestamp = float64(p.last.Unix())
	}
	d := appcatalog.DocDERPLastSuccess
	e.Gauge(d.Name, d.Unit, d.Description, timestamp, nil)
	d = appcatalog.DocDERPRefreshSuccess
	e.Gauge(d.Name, d.Unit, d.Description, p.success, nil)
}

// Checkpoint stores carry timestamps. As with ACL revision evidence, keep
// identity in the key and replace it in the same batch as the timestamp.
func (p *publicInventory) restore(store collector.CheckpointStore) {
	for _, key := range store.Keys() {
		encoded, ok := strings.CutPrefix(key, collector.PublicDERPCheckpointPrefix)
		if !ok {
			continue
		}
		p.key = key
		if len(encoded) > base64.RawURLEncoding.EncodedLen(maxDERPBody) {
			return
		}
		data, err := base64.RawURLEncoding.DecodeString(encoded)
		var regions publicMap
		if err != nil || json.Unmarshal(data, &regions) != nil || len(regions) == 0 || len(regions) > 3*maxDERPRegions {
			return
		}
		for id, r := range regions {
			if id <= 0 || !r.valid() || len(r.Aliases) > 4 || r.Retired < 0 || r.Retired > retiredPolls {
				return
			}
			for _, alias := range r.Aliases {
				if strings.TrimSpace(alias) == "" || len(alias) > 128 {
					return
				}
			}
		}
		p.regions = regions
		p.last, _ = store.Get(key)
		return
	}
}

func (r publicRegion) valid() bool {
	return strings.TrimSpace(r.Name) != "" && len(r.Name) <= 128 && strings.TrimSpace(r.Code) != "" && len(r.Code) <= 32 &&
		(r.Latitude == nil || (*r.Latitude >= -90 && *r.Latitude <= 90)) &&
		(r.Longitude == nil || (*r.Longitude >= -180 && *r.Longitude <= 180))
}

func fetchPublicDERP(ctx context.Context, client *http.Client) (publicMap, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, publicDERPURL, nil)
	if err != nil {
		return nil, "request"
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, "transport"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "http_status"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxDERPBody+1))
	if err != nil {
		return nil, "read"
	}
	if len(body) > maxDERPBody {
		return nil, "size"
	}
	var wire struct {
		Regions map[string]struct {
			RegionID               int
			RegionName, RegionCode string
			Latitude, Longitude    *float64
			Nodes                  []struct{ RegionID int }
		}
	}
	if json.Unmarshal(body, &wire) != nil || len(wire.Regions) == 0 || len(wire.Regions) > maxDERPRegions {
		return nil, "invalid_map"
	}
	next := make(publicMap, len(wire.Regions))
	for key, v := range wire.Regions {
		r := publicRegion{Name: v.RegionName, Code: v.RegionCode, Latitude: v.Latitude, Longitude: v.Longitude}
		if v.RegionID <= 0 || strconv.Itoa(v.RegionID) != key || !r.valid() || len(v.Nodes) == 0 {
			return nil, "invalid_map"
		}
		for _, node := range v.Nodes {
			if node.RegionID != v.RegionID {
				return nil, "invalid_map"
			}
		}
		next[v.RegionID] = r
	}
	return next, ""
}

func (p *publicInventory) refresh(ctx context.Context, client *http.Client, store collector.CheckpointStore, e telemetry.Emitter) string {
	p.success = 0
	defer func() {
		if p.success == 0 {
			p.index.Store(nil)
		}
	}()
	next, category := fetchPublicDERP(ctx, client)
	if category != "" {
		return category
	}
	// The public map has no publication time. Date changes at the successful
	// read, before comparison and checkpoint I/O, like the freshness gauge.
	now := time.Now().UTC()
	events := p.regions.compare(next)
	data, err := json.Marshal(next)
	if err != nil || len(data) > maxDERPBody {
		return "state_size"
	}
	key := collector.PublicDERPCheckpointPrefix + base64.RawURLEncoding.EncodeToString(data)
	var deletes []string
	if p.key != "" && p.key != key {
		deletes = []string{p.key}
	}
	if ctx.Err() != nil {
		return "canceled"
	}
	// Built-in stores update their in-memory keys even if the subsequent
	// write fails. Track that key so the next batch replaces it.
	p.key = key
	if err := collector.UpdateCheckpointBatch(store, map[string]time.Time{key: now}, deletes); err != nil {
		return "checkpoint"
	}
	if f, ok := store.(collector.CheckpointFlusher); ok && f.Flush() != nil {
		return "checkpoint"
	}
	p.regions, p.last, p.success = next, now, 1
	index := next.nameIndex()
	p.index.Store(&index)
	for _, event := range events {
		event.Timestamp = now
		e.LogEvent(event)
	}
	return ""
}

// compare carries one provisional omission into next. No upstream node
// addresses or names are used as metric dimensions or emitted as log data.
func (previous publicMap) compare(next publicMap) []telemetry.Event {
	if previous == nil {
		return nil
	}
	var events []telemetry.Event
	add := func(id int, kind string, fields ...string) {
		events = append(events, telemetry.Event{Name: appcatalog.DocDERPChange.Name, Severity: telemetry.SeverityInfo, Body: "Public DERP region " + kind, Attrs: telemetry.Attrs{
			semconv.AttrDERPRegionID: strconv.Itoa(id), "derp.change.kind": kind, "derp.change.fields": strings.Join(fields, ","),
		}})
	}
	for id, r := range next {
		old, ok := previous[id]
		if !ok {
			add(id, "added")
			continue
		}
		r.Aliases = previousNames(r.Name, old)
		if old.Retired > 0 {
			add(id, "added")
			next[id] = r
			continue
		}
		var fields []string
		if old.Name != r.Name {
			fields = append(fields, "name")
		}
		if old.Code != r.Code {
			fields = append(fields, "code")
		}
		if old.Latitude != nil && old.Longitude != nil && r.Latitude != nil && r.Longitude != nil && (*r.Latitude != *old.Latitude || *r.Longitude != *old.Longitude) {
			fields = append(fields, "coordinates")
		}
		if len(fields) > 0 {
			add(id, "changed", fields...)
		}
		next[id] = r
	}
	var retired []int
	for id, old := range previous {
		if _, ok := next[id]; ok {
			continue
		}
		switch {
		case old.Retired == 1:
			continue
		case old.Retired > 1:
			old.Retired--
		case old.Missing:
			add(id, "confirmed_absent")
			old.Retired = retiredPolls
		default:
			old.Missing = true
		}
		if old.Retired > 0 {
			retired = append(retired, id)
		}
		next[id] = old
	}
	// Keep the newest retirements under churn, breaking ties by ID.
	if len(retired) > maxDERPRegions {
		slices.SortFunc(retired, func(a, b int) int {
			if delta := next[b].Retired - next[a].Retired; delta != 0 {
				return delta
			}
			return a - b
		})
		for _, id := range retired[maxDERPRegions:] {
			delete(next, id)
		}
	}
	return events
}

func previousNames(current string, old publicRegion) []string {
	var names []string
	for _, name := range append([]string{old.Name}, old.Aliases...) {
		if name != current && !slices.Contains(names, name) {
			names = append(names, name)
			if len(names) == 4 {
				break
			}
		}
	}
	return names
}

func (p *publicInventory) snapshot() map[string]devices.DERPMatch {
	if index := p.index.Load(); index != nil {
		return *index
	}
	return nil
}

func (regions publicMap) nameIndex() map[string]devices.DERPMatch {
	index := make(map[string]devices.DERPMatch)
	for id, r := range regions {
		match := devices.DERPMatch{ID: strconv.Itoa(id), State: "active"}
		if r.Retired > 0 {
			match.State = "retired"
		} else if r.Missing {
			match.State = "pending"
		}
		for _, name := range append([]string{r.Name}, r.Aliases...) {
			if previous, ok := index[name]; ok && previous.ID != match.ID {
				index[name] = devices.DERPMatch{State: "ambiguous"}
			} else {
				index[name] = match
			}
		}
	}
	return index
}
