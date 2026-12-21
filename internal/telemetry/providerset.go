package telemetry

import (
	"context"
	"fmt"

	"github.com/prometheus/client_golang/prometheus"
)

// PerTailnetOptions overrides the per-tailnet pieces of an Options template.
// InstanceID MUST be distinct per tailnet: on Grafana Cloud's OTLP->Prometheus
// mapping, resource attributes other than job/instance/service_* live only in
// target_info, so two tailnet providers sharing one service.instance.id would
// emit colliding series (same job+instance+labels) and ambiguous target_info
// rows. Making instance unique per tailnet models each tailnet as its own OTLP
// target. tailscale.tailnet itself is NOT one of those Resource attributes —
// per Roadmap item L it is stamped as a per-signal const attribute on every
// metric data point/log record/span (see constLabelAttrs in provider.go), not
// carried in the Resource/target_info; the InstanceID uniqueness requirement
// above is about whatever other Resource attributes each per-tailnet target
// carries, not about disambiguating tailnet in target_info.
type PerTailnetOptions struct {
	Name             string
	InstanceID       string // distinct service.instance.id for this tailnet (required)
	CardinalityLimit int    // 0 inherits base; negative explicitly disables this tailnet's limit
}

// ProviderSet owns one process-level Provider (no tailscale.tailnet attribute;
// carries process/global self-obs) plus one Provider per tailnet (each Provider
// stamps tailscale.tailnet=<name> as a const attribute on every signal it emits,
// via constLabelAttrs — NOT a Resource attribute; carries that tailnet's signals
// + per-tailnet self-obs). All providers export to the same configured backend.
type ProviderSet struct {
	process *Provider
	tailnet map[string]*Provider
	order   []string
}

// NewProviderSet builds the process provider from base (with TailnetName cleared)
// and one tailnet provider per entry (base with TailnetName + InstanceID set). On
// any failure it shuts down whatever was already built and returns the error.
func NewProviderSet(ctx context.Context, base Options, tailnets []PerTailnetOptions) (*ProviderSet, error) {
	procOpts := base
	procOpts.TailnetName = ""
	proc, err := NewProvider(ctx, procOpts)
	if err != nil {
		return nil, fmt.Errorf("process provider: %w", err)
	}
	ps := &ProviderSet{process: proc, tailnet: make(map[string]*Provider, len(tailnets))}
	for _, tn := range tailnets {
		o := base
		o.TailnetName = tn.Name
		o.InstanceID = tn.InstanceID // distinct per tailnet — see PerTailnetOptions
		if tn.CardinalityLimit != 0 {
			o.CardinalityLimit = tn.CardinalityLimit
		}
		p, err := NewProvider(ctx, o)
		if err != nil {
			_ = ps.Shutdown(ctx)
			return nil, fmt.Errorf("tailnet %q provider: %w", tn.Name, err)
		}
		ps.tailnet[tn.Name] = p
		ps.order = append(ps.order, tn.Name)
	}
	return ps, nil
}

// Process returns the process-level provider.
func (s *ProviderSet) Process() *Provider { return s.process }

// Tailnet returns the provider for name, or nil if unknown.
func (s *ProviderSet) Tailnet(name string) *Provider { return s.tailnet[name] }

// TailnetNames returns the tailnet names in construction order.
func (s *ProviderSet) TailnetNames() []string { return s.order }

// PromGatherer merges the per-provider Prometheus registries (process first,
// then each tailnet in construction order) into the single Gatherer behind the
// /metrics pull endpoint. Nil when the Prometheus reader is disabled, which is
// how app.New decides whether to stand that endpoint up at all.
//
// The merge is mergedGatherer, not a bare prometheus.Gatherers: providers built
// from an identical Resource emit an identical target_info, which the plain
// merge reports as a duplicate on every scrape (#519). See promgatherer.go.
func (s *ProviderSet) PromGatherer() prometheus.Gatherer {
	var gs prometheus.Gatherers
	if g := s.process.PromGatherer(); g != nil {
		gs = append(gs, g)
	}
	for _, name := range s.order {
		if p := s.tailnet[name]; p != nil {
			if g := p.PromGatherer(); g != nil {
				gs = append(gs, g)
			}
		}
	}
	if len(gs) == 0 {
		return nil
	}
	return mergedGatherer{gs: gs}
}

// FlushTraces exports buffered spans without stopping their providers. A
// caller closing the application can start this while draining durable metric
// and log work, and still record spans during that drain.
func (s *ProviderSet) FlushTraces(ctx context.Context) error {
	var flushes []func(context.Context) error
	if s.process != nil && s.process.tp != nil {
		flushes = append(flushes, s.process.tp.ForceFlush)
	}
	for _, name := range s.order {
		if p := s.tailnet[name]; p != nil && p.tp != nil {
			flushes = append(flushes, p.tp.ForceFlush)
		}
	}
	return shutdownAll(ctx, flushes...)
}

// Shutdown flushes and stops every provider (process + all tailnets). The
// providers are independent, so they are shut down concurrently under the shared
// deadline (see shutdownAll / #204): one tailnet's blocked exporter must not
// consume the whole budget and prevent other tailnets — or the process provider —
// from flushing. Each provider in turn shuts its own metric/log/trace pipelines
// concurrently, so the concurrency is two levels deep under one overall ceiling.
func (s *ProviderSet) Shutdown(ctx context.Context) error {
	fns := make([]func(context.Context) error, 0, 1+len(s.order))
	if s.process != nil {
		fns = append(fns, s.process.Shutdown)
	}
	for _, name := range s.order {
		if p := s.tailnet[name]; p != nil {
			fns = append(fns, p.Shutdown)
		}
	}
	return shutdownAll(ctx, fns...)
}
