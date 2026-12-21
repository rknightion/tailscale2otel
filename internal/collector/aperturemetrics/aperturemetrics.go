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

	"github.com/rknightion/tailscale2otel/v5/internal/aperturehttp"
	"github.com/rknightion/tailscale2otel/v5/internal/apistate"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetry"
)

const maxBody = 1 << 20 // 1 MiB of decompressed Prometheus text.

var errTooLarge = errors.New("metrics response from Aperture exceeds 1 MiB")

// Collector scrapes the configured gateway once per tick.
type Collector struct {
	endpoint string
	client   *http.Client
}

// New uses the exporter's network identity to read the configured HTTPS /metrics endpoint.
func New(endpoint string) *Collector {
	if !aperturehttp.ValidEndpoint(endpoint, "/metrics") {
		endpoint = ""
	}
	return &Collector{endpoint: endpoint, client: aperturehttp.NewClient(endpoint)}
}

// Name identifies this source in scrape health.
func (*Collector) Name() string { return "aperturemetrics" }

// DefaultInterval is the polling cadence for gateway metrics.
func (*Collector) DefaultInterval() time.Duration { return time.Minute }

// Collect replaces the aggregate snapshot and records gateway scrape health.
func (c *Collector) Collect(ctx context.Context, emitter telemetry.Emitter) error {
	counts, err := c.read(ctx)
	apistate.Observe(emitter, nil, c.Name(), "aperture_metrics", apistate.Disposition{}, err, time.Now())
	var samples, families []telemetry.GaugePoint
	if err == nil {
		samples = []telemetry.GaugePoint{{Value: float64(counts.samples)}}
		families = []telemetry.GaugePoint{{Value: float64(counts.families)}}
	}
	emitter.GaugeSnapshot(docSamples.Name, docSamples.Unit, docSamples.Description, samples)
	emitter.GaugeSnapshot(docFamilies.Name, docFamilies.Unit, docFamilies.Description, families)
	return err
}

type scrapeCounts struct{ samples, families int }

func (c *Collector) read(ctx context.Context) (scrapeCounts, error) {
	resp, err := aperturehttp.Get(ctx, c.client, c.endpoint, string(expfmt.FmtText))
	if err != nil {
		return scrapeCounts{}, err
	}
	defer resp.Body.Close()
	if resp.ContentLength > maxBody {
		return scrapeCounts{}, errTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if ctx.Err() != nil {
		return scrapeCounts{}, ctx.Err()
	}
	if err != nil {
		return scrapeCounts{}, errors.New("could not read Aperture metrics")
	}
	if len(body) > maxBody {
		return scrapeCounts{}, errTooLarge
	}
	parser := expfmt.NewTextParser(model.LegacyValidation)
	families, err := parser.TextToMetricFamilies(bytes.NewReader(body))
	if err != nil {
		return scrapeCounts{}, errors.New("could not parse Aperture metrics")
	}
	var samples int
	for _, f := range families {
		samples += len(f.Metric)
	}
	return scrapeCounts{samples: samples, families: len(families)}, nil
}
