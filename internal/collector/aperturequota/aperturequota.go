// Package aperturequota reports aggregate quota health from one Aperture gateway.
package aperturequota

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/rknightion/tailscale2otel/v5/internal/apistate"
	"github.com/rknightion/tailscale2otel/v5/internal/jsonbudget"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

const (
	opQuotas = "aperture_quotas"
	maxBody  = 1 << 20 // 1 MiB, including unrecognised fields.
)

type statusError int

func (e statusError) HTTPStatus() int { return int(e) }
func (e statusError) Error() string {
	return fmt.Sprintf("Aperture quota endpoint returned HTTP %d", int(e))
}

// Collector takes one read-only quota snapshot per tick.
type Collector struct {
	endpoint string
	client   *http.Client
}

// New uses the exporter host's network identity to read an HTTPS quota endpoint.
func New(endpoint string) *Collector {
	if !validEndpoint(endpoint) {
		endpoint = ""
	}
	return &Collector{
		endpoint: endpoint,
		client: &http.Client{
			Timeout:       10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
			Transport: &http.Transport{
				DisableKeepAlives:      true,
				MaxResponseHeaderBytes: 64 << 10,
			},
		},
	}
}

func validEndpoint(endpoint string) bool {
	if strings.ContainsAny(endpoint, "?#%\\") || strings.ContainsFunc(endpoint, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}) {
		return false
	}
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" ||
		u.EscapedPath() != "/api/quotas" || u.User != nil || strings.HasSuffix(u.Host, ":") {
		return false
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		return err == nil && n > 0
	}
	return true
}

// Name identifies this source in scrape health.
func (*Collector) Name() string { return "aperturequota" }

// DefaultInterval is the polling cadence for quota snapshots.
func (*Collector) DefaultInterval() time.Duration { return time.Minute }

// Collect replaces the aggregate snapshot and records the availability of the quota endpoint.
func (c *Collector) Collect(ctx context.Context, emitter telemetry.Emitter) error {
	body, err := c.read(ctx)
	apistate.Observe(emitter, nil, c.Name(), opQuotas, apistate.Disposition{}, err, time.Now())
	if err != nil {
		emitter.GaugeSnapshot(docBuckets.Name, docBuckets.Unit, docBuckets.Description, nil)
		emitter.GaugeSnapshot(docPaused.Name, docPaused.Unit, docPaused.Description, nil)
		return err
	}

	counts := map[string]float64{}
	var paused float64
	for _, bucket := range body.Buckets {
		counts[bucket.balanceBand()]++
		if bucket.Paused {
			paused++
		}
	}
	bands := [...]string{"depleted", "low", "healthy", "unknown"}
	points := make([]telemetry.GaugePoint, 0, len(bands))
	for _, band := range bands {
		points = append(points, telemetry.GaugePoint{Value: counts[band], Attrs: telemetry.Attrs{balanceBandAttr: band}})
	}
	emitter.GaugeSnapshot(docBuckets.Name, docBuckets.Unit, docBuckets.Description, points)
	emitter.GaugeSnapshot(docPaused.Name, docPaused.Unit, docPaused.Description, []telemetry.GaugePoint{{Value: paused}})
	return nil
}

// Decode only the fields needed for bucket counts. Upstream names can contain
// a login or node ID and are neither materialised nor put on signals.
type snapshot struct {
	Buckets []bucket
}

type bucket struct {
	Current  *float64
	Capacity *float64
	Paused   bool
}

func (b bucket) balanceBand() string {
	switch {
	case b.Current == nil || b.Capacity == nil || *b.Capacity <= 0:
		return "unknown"
	case *b.Current <= 0:
		return "depleted"
	case *b.Current / *b.Capacity < 0.2:
		return "low"
	default:
		return "healthy"
	}
}

func (c *Collector) read(ctx context.Context) (snapshot, error) {
	if c.endpoint == "" {
		return snapshot{}, errors.New("invalid Aperture quota endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.endpoint, nil)
	if err != nil {
		return snapshot{}, errors.New("invalid Aperture quota request")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return snapshot{}, ctx.Err()
		}
		return snapshot{}, errors.New("Aperture quota request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return snapshot{}, statusError(resp.StatusCode)
	}

	budget := jsonbudget.Of("aperturequota", maxBody, "")
	if resp.ContentLength > maxBody {
		return snapshot{}, budget.ByteCeilingError()
	}
	var body snapshot
	if err := jsonbudget.Decode(resp.Body, budget, &body); err != nil {
		if ctx.Err() != nil {
			return snapshot{}, ctx.Err()
		}
		if errors.Is(err, jsonbudget.ErrTooLarge) || errors.Is(err, jsonbudget.ErrTooComplex) {
			return snapshot{}, err
		}
		return snapshot{}, errors.New("Aperture quota response could not be decoded")
	}
	if body.Buckets == nil {
		return snapshot{}, errors.New("Aperture quota response is missing the bucket list")
	}
	return body, nil
}
