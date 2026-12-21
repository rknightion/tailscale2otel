package app

import (
	"context"
	"encoding/base64"
	"encoding/json/v2"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/appcatalog"
	"github.com/rknightion/tailscale2otel/v5/internal/collector"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

const (
	publicDERPURL  = "https://controlplane.tailscale.com/derpmap/default"
	maxDERPBody    = 256 << 10
	maxDERPRegions = 256
)

type publicRegion struct {
	Name, Code          string
	Latitude, Longitude *float64
	Missing             bool
	Aliases             []string
}

type publicMap map[int]publicRegion

type publicInventory struct {
	regions publicMap
	key     string
	last    time.Time
	success float64
}

func runPublicDERP(ctx context.Context, store collector.CheckpointStore, e telemetry.Emitter, logger *slog.Logger, interval time.Duration, transport http.RoundTripper) {
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	var inventory publicInventory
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
		if err != nil || json.Unmarshal(data, &regions) != nil || len(regions) == 0 || len(regions) > 2*maxDERPRegions {
			return
		}
		for id, r := range regions {
			if id <= 0 || !r.valid() || len(r.Aliases) > 4 {
				return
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
	next, category := fetchPublicDERP(ctx, client)
	if category != "" {
		return category
	}
	events := p.regions.compare(next)
	data, err := json.Marshal(next)
	if err != nil || len(data) > maxDERPBody {
		return "state_size"
	}
	key := collector.PublicDERPCheckpointPrefix + base64.RawURLEncoding.EncodeToString(data)
	now := time.Now().UTC()
	var deletes []string
	if p.key != "" && p.key != key {
		deletes = []string{p.key}
	}
	if ctx.Err() != nil {
		return "cancelled"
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
	for _, event := range events {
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
		r.Aliases = old.Aliases
		var fields []string
		if old.Name != r.Name {
			fields = append(fields, "name")
			r.Aliases = append([]string{old.Name}, r.Aliases...)
			r.Aliases = r.Aliases[:min(4, len(r.Aliases))]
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
	for id, old := range previous {
		if _, ok := next[id]; ok {
			continue
		}
		if old.Missing {
			add(id, "confirmed_absent")
			continue
		}
		old.Missing = true
		next[id] = old
	}
	return events
}
