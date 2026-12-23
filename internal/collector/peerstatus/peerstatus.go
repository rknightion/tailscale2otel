// Package peerstatus reports aggregate protocol history from one local daemon.
package peerstatus

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/jsonbudget"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

const opLocalStatus = "local_status"

// Keep only the code so availability reporting can classify a denial without
// retaining any part of the local daemon response.
type statusError int

func (e statusError) HTTPStatus() int { return int(e) }
func (e statusError) Error() string   { return fmt.Sprintf("local status returned HTTP %d", int(e)) }

// Collector takes one local snapshot per tick.
type Collector struct{ client *http.Client }

// New confines status reads to the configured socket, reopening it after daemon restarts.
func New(socket string) *Collector {
	return &Collector{client: &http.Client{
		Timeout:       10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport: &http.Transport{
			DisableKeepAlives:      true,
			MaxResponseHeaderBytes: 64 << 10,
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{Timeout: 10 * time.Second}).DialContext(ctx, "unix", socket)
			},
		},
	}}
}

// Name identifies this source in scrape health.
func (*Collector) Name() string { return "peerstatus" }

// DefaultInterval is the polling cadence for local status.
func (*Collector) DefaultInterval() time.Duration { return time.Minute }

// Collect replaces the complete aggregate, including on failure.
func (c *Collector) Collect(ctx context.Context, emitter telemetry.Emitter) error {
	points, err := c.read(ctx)
	// Process probes have no per-tailnet capability tracker.
	apistate.Observe(emitter, nil, c.Name(), opLocalStatus, apistate.Disposition{}, err, time.Now())
	// A failed read clears the prior points. An empty but successful peer map
	// instead produces three zero counts. The scheduler records scrape health.
	emitter.GaugeSnapshot(docCount.Name, docCount.Unit, docCount.Description, points)
	return err
}

func (c *Collector) read(ctx context.Context) ([]telemetry.GaugePoint, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://local-tailscaled.sock/localapi/v0/status", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("local status request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode)
	}

	// Decode only the fields needed for aggregation. The map keys identify rows
	// in this response and are discarded with the snapshot.
	var status struct {
		BackendState string
		Peer         map[string]struct{ LastProtocol string }
	}
	if err := jsonbudget.Decode(resp.Body, jsonbudget.Of("peerstatus", 8<<20, ""), &status); err != nil {
		return nil, errors.New("local status response could not be decoded")
	}
	if status.BackendState != "Running" {
		return nil, errors.New("local status backend is not running")
	}

	counts := map[string]float64{"hybrid": 0, "wireguard_v1": 0, "unknown": 0}
	for _, peer := range status.Peer {
		switch peer.LastProtocol {
		case "wg-v1-ts-pqh-v1":
			counts["hybrid"]++
		case "wg-v1":
			counts["wireguard_v1"]++
		default:
			counts["unknown"]++
		}
	}
	points := make([]telemetry.GaugePoint, 0, len(counts))
	for class, count := range counts {
		points = append(points, telemetry.GaugePoint{
			Value: count,
			Attrs: telemetry.Attrs{semconv.AttrPeerProtocolClass: class},
		})
	}
	return points, nil
}
