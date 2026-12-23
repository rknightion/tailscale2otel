package peerstatus

import (
	"github.com/rknightion/tailscale2otel/v6/internal/metricdoc"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
)

var docCount = metricdoc.Metric{
	Name:        "tailscale.peer.last_protocol.count",
	Unit:        semconv.UnitDimensionless,
	Instrument:  metricdoc.Gauge,
	Description: "Peers by last observed protocol on this observer, including offline peers.",
	Attributes:  []string{semconv.AttrPeerProtocolClass},
	Group:       "Node metrics",
}

// Catalog describes the aggregate peer gauge.
func Catalog() []metricdoc.Metric { return []metricdoc.Metric{docCount} }
