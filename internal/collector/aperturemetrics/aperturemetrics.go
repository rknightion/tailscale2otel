// Package aperturemetrics reports aggregate health from one Aperture metrics endpoint.
package aperturemetrics

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/prometheus/common/model"

	"github.com/rknightion/tailscale2otel/v6/internal/aperturehttp"
	"github.com/rknightion/tailscale2otel/v6/internal/apistate"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

const maxBody = 1 << 20 // 1 MiB of decompressed Prometheus text.

var errTooLarge = errors.New("metrics response from Aperture exceeds 1 MiB")

// Collector scrapes the configured gateway once per tick.
type Collector struct {
	endpoint string
	client   *http.Client

	// models, when non-empty, restricts the exported model names.
	models []string

	// Owned by the scheduler's single Collect goroutine.
	seen     map[string]map[string]bool
	previous map[string]baseline
	scraped  time.Time // the last scrape that updated previous
}

// New uses the exporter's network identity to read the configured HTTPS /metrics endpoint.
// When models is non-empty, any other model name is exported as "other".
func New(endpoint string, models []string) *Collector {
	if !aperturehttp.ValidEndpoint(endpoint, "/metrics") {
		endpoint = ""
	}
	return &Collector{endpoint: endpoint, client: aperturehttp.NewClient(endpoint), models: models, seen: map[string]map[string]bool{}}
}

// Name identifies this source in scrape health.
func (*Collector) Name() string { return "aperturemetrics" }

// DefaultInterval is the polling cadence for gateway metrics.
func (*Collector) DefaultInterval() time.Duration { return time.Minute }

// Collect replaces the aggregate snapshot and records gateway scrape health.
func (c *Collector) Collect(ctx context.Context, emitter telemetry.Emitter) error {
	families, err := c.read(ctx)
	apistate.Observe(emitter, nil, c.Name(), "aperture_metrics", apistate.Disposition{}, err, time.Now())
	c.emit(families, emitter)
	return err
}

func (c *Collector) read(ctx context.Context) (scrape, error) {
	resp, err := aperturehttp.Get(ctx, c.client, c.endpoint, string(expfmt.FmtText))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxBody {
		return nil, errTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, errors.New("could not read Aperture metrics")
	}
	if len(body) > maxBody {
		return nil, errTooLarge
	}
	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(bytes.NewReader(body))
	if err != nil {
		return nil, errors.New("could not parse Aperture metrics")
	}
	return scrape(families), nil
}
