package devices

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"maps"
	"net/netip"

	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v5/internal/tsapi"
)

const publicAddressKey = "ip:publicAddress"

type addressDigests map[string][sha256.Size]byte

type publicAddresses struct {
	key      [32]byte
	previous addressDigests
}

// WithPublicAddressChanges compares consecutive posture reads without additional API requests.
func WithPublicAddressChanges(enabled bool) Option {
	return func(c *Collector) {
		c.addresses = nil
		if enabled && c.collectPosture {
			c.addresses = &publicAddresses{}
			rand.Read(c.addresses.key[:])
		}
	}
}

// Only the tick owner calls this, after joining workers. The API may share
// response maps, so strip private fields from a copy before any posture output.
func (c *Collector) stripPublicAddress(id string, data tsapi.DeviceAttributes, current addressDigests) tsapi.DeviceAttributes {
	raw, present := data.Attributes[publicAddressKey]
	if present {
		data.Attributes = maps.Clone(data.Attributes)
		delete(data.Attributes, publicAddressKey)
	}
	if _, ok := data.Expiries[publicAddressKey]; ok {
		data.Expiries = maps.Clone(data.Expiries)
		delete(data.Expiries, publicAddressKey)
	}
	if c.addresses != nil && id != "" {
		// The posture API can wrap the address in a typed attribute.
		if attr, ok := raw.(map[string]any); ok && attr["type"] == "IpAddr" {
			raw = attr["value"]
		}
		value, _ := raw.(string)
		if addr, err := netip.ParseAddr(value); err == nil && addr.Zone() == "" {
			mac := hmac.New(sha256.New, c.addresses.key[:])
			mac.Write(addr.Unmap().AsSlice())
			current[id] = [sha256.Size]byte(mac.Sum(nil))
		}
	}
	return data
}

// Replace the whole baseline, including on partial polls. A missed device
// must establish a fresh baseline before its next change can count.
func (a *publicAddresses) emit(e telemetry.Emitter, current addressDigests) {
	var comparable, changed float64
	for id, digest := range current {
		if old, ok := a.previous[id]; ok {
			comparable++
			if !hmac.Equal(old[:], digest[:]) {
				changed++
			}
		}
	}
	a.previous = current
	e.Counter(docAddressChanges.Name, docAddressChanges.Unit, docAddressChanges.Description, changed, nil)
	e.Gauge(docAddressComparable.Name, docAddressComparable.Unit, docAddressComparable.Description, comparable, nil)
}
