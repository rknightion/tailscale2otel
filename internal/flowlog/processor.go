package flowlog

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/aclpolicy"
	"github.com/rknightion/tailscale2otel/v6/internal/dedup"
	"github.com/rknightion/tailscale2otel/v6/internal/enrich"
	"github.com/rknightion/tailscale2otel/v6/internal/flowstore"
	"github.com/rknightion/tailscale2otel/v6/internal/geoip"
	"github.com/rknightion/tailscale2otel/v6/internal/portservice"
	"github.com/rknightion/tailscale2otel/v6/internal/rdns"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

// Exported metric names emitted by the processor.
const (
	MetricIO      = "tailscale.network.io"
	MetricPackets = "tailscale.network.packets"
	MetricFlows   = "tailscale.network.flows"
	// MetricStoreDropped counts observations rejected only from the local
	// in-memory flow view. OTLP metrics and logs remain unaffected.
	MetricStoreDropped = "tailscale.network.store.dropped"
	// MetricDedupConflicts counts replays whose identity matches an already
	// emitted connection but whose counter values differ. The first values win.
	MetricDedupConflicts = "tailscale.network.dedup.conflicts"
	// MetricLogsDropped counts flow LOG records suppressed by the
	// MaxLogRecordsPerWindow volume guard. Metrics are never dropped; only logs.
	MetricLogsDropped = "tailscale.network.flow.logs_dropped"
)

// unitRecord is the OTEL unit for MetricLogsDropped (a count of log records).
const unitRecord = "{record}"

// eventNameFlow is the OTEL LogRecord event name for a per-connection flow log.
const eventNameFlow = "tailscale.network.flow"

// attrNodeHostname is the log attribute carrying the originating node's short
// hostname, looked up from the device cache by the FlowLog's NodeID.
const attrNodeHostname = "tailscale.node.hostname"

// Log modes for Options.LogMode. Any other value (including "off") suppresses
// log emission while still producing metrics.
const (
	logPerConnection = "per_connection"
	logPerRecord     = "per_record"
)

// Options configures a Processor.
type Options struct {
	// HideExternalDetail suppresses address-derived PTR and fine GeoIP details.
	HideExternalDetail bool
	// LogMode selects how flow logs are emitted: "per_connection" (default),
	// "per_record", or "off". An empty value means "per_connection".
	LogMode string
	// IncludeSourcePort / IncludeDestinationPort independently add
	// source.port / destination.port to METRIC attributes. Flow LOGS always carry
	// both ports regardless of these toggles.
	IncludeSourcePort      bool
	IncludeDestinationPort bool
	// NodeDims adds tailscale.src.node/tailscale.dst.node to metric attributes.
	NodeDims bool
	// IdentityDims adds the per-flow endpoint identity (user, tags, OS) to METRIC
	// attributes, on the raw AND rollup families. Flow LOGS always carry it when
	// the record supplies it, regardless of this toggle. Off by default: the
	// values are low-cardinality but PII-adjacent, so they stay off the default
	// metric surface exactly as the ports do.
	//
	// Identity is node-derived, so it is only honored when NodeDims is on — see
	// newRollupAccumulator.
	IdentityDims bool
	// KeepExternalAddrs, when true, resolves an unrecognized address to its raw
	// host (IP) instead of collapsing it to "external"/"unknown". The zero value
	// (false) preserves the collapsing behavior.
	KeepExternalAddrs bool
	// Geo, when non-nil, supplies country/continent/AS (and, with a City
	// database, city/region/coordinates) for EXTERNAL addresses from local
	// MaxMind databases. Flow LOGS carry everything it returns unless
	// HideExternalDetail is set; flow METRICS carry only the country and
	// continent, and only when GeoDims is set.
	Geo geoip.Lookup
	// GeoDims adds the bounded source/destination country and continent to flow
	// METRIC attributes (raw and rollup families). Default false. The AS number,
	// AS organization, city, region and coordinates NEVER reach a metric under
	// any setting -- none of them is bounded by anything useful, and the flow
	// logs answer those breakdowns exactly.
	GeoDims bool
	// RDNS, when non-nil, supplies reverse-DNS (PTR) names for EXTERNAL addresses:
	// a cached hit replaces "external"/raw-IP in src/dst node with the hostname.
	// It is consulted only for non-Tailscale addresses and never blocks.
	RDNS rdns.Resolver
	// Dedup, when non-nil, suppresses duplicate FlowLog window records that arrive
	// from both the poll flowlogs collector and the streaming receiver (which
	// share one Processor). A nil value (the default) disables cross-component
	// de-duplication.
	Dedup *dedup.Set
	// MaxLogRecordsPerWindow caps the number of flow LOG records emitted per poll
	// window (one ProcessAll call; standalone Process applies its own per-call
	// budget). Once the cap is reached, further flow logs are suppressed and
	// counted into MetricLogsDropped, but ALL metrics keep flowing. A zero value
	// (the default) means unlimited and preserves the current behavior exactly.
	MaxLogRecordsPerWindow int
	// FlowMetricsMode selects which flow metric families to emit: "all"
	// (per-connection raw io/packets), "rollup" (bounded top-N *.rollup families
	// only), or "both". An empty value means "all" — the safe library default; the
	// config layer supplies the product default "rollup". In rollup/both mode the
	// accumulated families are emitted by FlushRollup (driven on the export
	// interval); poll and stream feed the same accumulator.
	FlowMetricsMode string
	// RollupTopN bounds the number of busiest src/dst node pairs kept per flush in
	// rollup/both mode; the remainder folds into an __other__ series. A value <= 0
	// selects a default.
	RollupTopN int
	// Store, when non-nil, receives one Observation per processed connection for
	// the admin flow view. It is fed from inside the same path that emits the
	// metrics — after de-duplication, so it sees each connection exactly once —
	// and its Record must never block or fail (see the flowstore package doc).
	Store Recorder
	// Policy, when non-nil, supplies the tailnet's compiled network policy, and
	// every policy-governed connection is reconciled against it as it is
	// processed. The verdict rides on the Observation, so it has no effect
	// without Store. Reconciliation happens here rather than at query time
	// because the store retains only aggregates plus a bounded recent ring:
	// evaluating on the way in is what makes a verdict cover the whole retention
	// window.
	Policy PolicySource
	// ExitNodeAttribution emits the bounded tailscale.exit_node.io/packets
	// counters that attribute exit traffic to the reporting (exit) node. Default
	// on at the config layer. Independent of FlowMetricsMode — the cardinality is
	// intrinsically bounded by exit-node count, so it is emitted directly (not via
	// the rollup accumulator) in every mode.
	ExitNodeAttribution bool
	// TrustedReporterNodeIDs and TrustedReporterTags define which authoritative
	// device-cache reporters may be treated as trusted. Flow-embedded endpoint
	// identity is never consulted for this decision: the reporting node wrote it.
	TrustedReporterNodeIDs []string
	TrustedReporterTags    []string
}

// Recorder receives one observation per processed connection. It is the narrow
// view of the flow store the processor needs, so tests can fake it without
// standing up the real one.
type Recorder interface {
	Record(flowstore.Observation)
}

type resultRecorder interface {
	RecordResult(flowstore.Observation) flowstore.Admission
}

// PolicySource supplies the current compiled network policy. *aclpolicy.Store
// satisfies it, and is what the app wires in.
//
// A nil return means no policy has been collected yet, which the processor
// treats as "do not evaluate" — never as "nothing is permitted". Reads happen
// once per connection on the emit path, so an implementation must not block.
type PolicySource interface {
	Policy() *aclpolicy.Policy
}

// Processor converts Tailscale flow logs into OTEL metrics and log records. It
// is stateless per call and safe to share between the polling collector and the
// streaming receiver; all mutable accumulation lives in the Emitter.
type Processor struct {
	cache              *enrich.DeviceCache
	logMode            string
	mode               string
	srcPort            bool
	dstPort            bool
	nodes              bool
	keepExternal       bool
	hideExternalDetail bool
	identity           bool
	rdns               rdns.Resolver
	geo                geoip.Lookup
	geoDims            bool
	dedup              *dedup.Set
	maxLogs            int
	// rollup is non-nil in "rollup"/"both" mode; it accumulates per-connection
	// contributions and is drained by FlushRollup on the export interval.
	rollup *rollupAccumulator
	// exitNode enables per-exit-node IO/packets attribution (Options.ExitNodeAttribution).
	exitNode bool
	// store receives one observation per connection for the admin flow view; nil
	// when the view is disabled.
	store Recorder
	// policy supplies the compiled network policy each connection is reconciled
	// against; nil when reconciliation is off.
	policy                 PolicySource
	trustedReporterNodeIDs map[string]struct{}
	trustedReporterTags    map[string]struct{}
}

type reporterDiagnosis struct {
	nodeID      string
	trust       string
	consistency string
}

// NewProcessor returns a Processor using cache for device-name resolution. A nil
// cache is tolerated; node resolution then yields "unknown".
func NewProcessor(cache *enrich.DeviceCache, opts Options) *Processor {
	logMode := opts.LogMode
	if logMode == "" {
		logMode = logPerConnection
	}
	flowMode := opts.FlowMetricsMode
	if flowMode == "" {
		flowMode = flowModeAll
	}
	p := &Processor{
		cache:                  cache,
		logMode:                logMode,
		mode:                   flowMode,
		srcPort:                opts.IncludeSourcePort,
		dstPort:                opts.IncludeDestinationPort,
		nodes:                  opts.NodeDims,
		keepExternal:           opts.KeepExternalAddrs,
		hideExternalDetail:     opts.HideExternalDetail,
		identity:               opts.IdentityDims,
		rdns:                   opts.RDNS,
		geo:                    opts.Geo,
		geoDims:                opts.GeoDims,
		dedup:                  opts.Dedup,
		maxLogs:                opts.MaxLogRecordsPerWindow,
		exitNode:               opts.ExitNodeAttribution,
		store:                  opts.Store,
		policy:                 opts.Policy,
		trustedReporterNodeIDs: stringSet(opts.TrustedReporterNodeIDs),
		trustedReporterTags:    stringSet(opts.TrustedReporterTags),
	}
	if flowMode == flowModeRollup || flowMode == flowModeBoth {
		p.rollup = newRollupAccumulator(opts.RollupTopN, opts.NodeDims, opts.IdentityDims, opts.GeoDims && opts.Geo != nil)
	}
	return p
}

func stringSet(values []string) map[string]struct{} {
	if len(values) == 0 {
		return nil
	}
	set := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			set[value] = struct{}{}
		}
	}
	return set
}

// logBudget gates flow LOG record emission for the volume guard. remaining < 0
// means unlimited (the cap is disabled). allow reports whether one more log
// record may be emitted, decrementing the remaining budget when it can or
// counting a drop when it cannot.
type logBudget struct {
	remaining int
	dropped   int
	emitted   int
	pace      func(context.Context) error
}

// newLogBudget returns a budget for max log records. max <= 0 yields an
// unlimited budget that never drops.
func newLogBudget(max int) *logBudget {
	if max <= 0 {
		return &logBudget{remaining: -1}
	}
	return &logBudget{remaining: max}
}

// allow reports whether one more flow log record may be emitted. An unlimited
// budget (remaining < 0) always allows; otherwise it consumes one unit when
// available and records a drop when exhausted.
func (b *logBudget) allow() bool {
	if b.remaining < 0 {
		return true
	}
	if b.remaining == 0 {
		b.dropped++
		return false
	}
	b.remaining--
	return true
}

func (b *logBudget) afterEmit(ctx context.Context) {
	if b.pace == nil {
		return
	}
	b.emitted++
	if b.emitted >= 256 {
		b.emitted = 0
		_ = b.pace(ctx)
	}
}

// ProcessAll converts every flow log in resp. The MaxLogRecordsPerWindow cap (if
// set) applies across the whole call (the poll window): one shared budget gates
// every flow log record, and any suppressed records are flushed into
// MetricLogsDropped once the loop completes. Equivalent to ProcessAllCtx with
// context.Background() — the logs carry no trace context.
func (p *Processor) ProcessAll(resp NetworkResponse, e telemetry.Emitter) {
	p.ProcessAllCtx(context.Background(), resp, e)
}

// ProcessAllCtx is ProcessAll, but ctx is threaded to every flow log's log
// record(s) so a sampled span context (the poll window's or the streaming
// request's) produces a native TraceID/SpanID on each one (#367).
func (p *Processor) ProcessAllCtx(ctx context.Context, resp NetworkResponse, e telemetry.Emitter) {
	p.ProcessAllPacedCtx(ctx, resp, e, nil)
}

// ProcessAllPacedCtx processes a window, optionally waiting after every 256 emitted logs.
// Pacing errors do not interrupt processing or metric emission.
func (p *Processor) ProcessAllPacedCtx(ctx context.Context, resp NetworkResponse, e telemetry.Emitter, pace func(context.Context) error) {
	budget := newLogBudget(p.maxLogs)
	budget.pace = pace
	var tally connTally
	defer flushTally(&tally, e)
	for i := range resp.Logs {
		p.process(ctx, resp.Logs[i], e, budget, &tally)
	}
	p.flushDropped(budget, e)
}

// trafficSet pairs a ConnectionCounts slice with its traffic_type label.
type trafficSet struct {
	typ    string
	counts []ConnectionCounts
}

// Process converts a single FlowLog into metrics and (per LogMode) log records.
// When MaxLogRecordsPerWindow is set, this standalone entry point (used by the
// stream receiver) applies the cap per single call with its own budget and
// flushes any dropped count before returning. Equivalent to ProcessCtx with
// context.Background().
func (p *Processor) Process(flow FlowLog, e telemetry.Emitter) {
	p.ProcessCtx(context.Background(), flow, e)
}

// ProcessCtx is Process, but ctx is used to emit any resulting log record(s)
// so a sampled span context produces a native TraceID/SpanID on them (#367).
func (p *Processor) ProcessCtx(ctx context.Context, flow FlowLog, e telemetry.Emitter) {
	budget := newLogBudget(p.maxLogs)
	var tally connTally
	defer flushTally(&tally, e)
	p.process(ctx, flow, e, budget, &tally)
	p.flushDropped(budget, e)
}

// FlushRollup emits the accumulated bounded *.rollup counters and the
// per-source-node unique gauges for the current interval, then resets the
// accumulator. It is a no-op in "all" mode (nil accumulator). The app's rollup
// flusher calls it once per export interval; the poll collector and the stream
// receiver share one Processor and feed the same accumulator, so a single flush
// drains both ingestion paths. Safe for concurrent use with Process/ProcessAll.
func (p *Processor) FlushRollup(e telemetry.Emitter) {
	p.rollup.Flush(e)
}

// process converts a single FlowLog, gating every flow LOG record through
// budget. Metrics are always emitted; only log records consume the budget. The
// caller owns the budget (one per ProcessAll window, or one per standalone
// Process call) and is responsible for flushing the dropped count.
func (p *Processor) process(ctx context.Context, flow FlowLog, e telemetry.Emitter, budget *logBudget, tally *connTally) {
	// Seed the UNVERIFIED tier from the identity the record embeds BEFORE
	// resolving any of its connections, so a record enriches itself even when the
	// devices collector is disabled or has not yet run. The embedded identity is
	// written by the reporting node, so it lands in a bounded, expiring tier that
	// never becomes authoritative and that marks everything derived from it —
	// see enrich.UpsertUnverified and GHSA-pjfv-prc8-4fc9.
	if p.cache != nil {
		p.cache.UpsertUnverified(flow.nodeRefs())
	}
	if views, ok := ctx.Value(preparedMetricViewContextKey{}).(map[metricFlowKey]*preparedMetricView); ok {
		ctx = context.WithValue(ctx, metricFrameContextKey{}, views[metricKey(flow)])
	}
	reporter := p.reporterDiagnosis(flow)
	if view := metricFrame(ctx); view != nil {
		reporter = view.reporter
	}
	e.Counter(docReporterObservations.Name, docReporterObservations.Unit, docReporterObservations.Description, 1, telemetry.Attrs{
		"trust":       reporter.trust,
		"consistency": reporter.consistency,
	})

	var refs nodeRefIndex
	if p.logMode == logPerConnection || p.store != nil || p.identity || (p.rollup != nil && p.rollup.wantsIdentity()) {
		refs = flow.refIndex()
	}

	sets := [...]trafficSet{
		{semconv.TrafficVirtual, flow.VirtualTraffic},
		{semconv.TrafficSubnet, flow.SubnetTraffic},
		{semconv.TrafficExit, flow.ExitTraffic},
		{semconv.TrafficPhysical, flow.PhysicalTraffic},
	}

	var totalConns int
	var totalTxBytes, totalRxBytes, totalTxPkts, totalRxPkts int64

	for setIndex, set := range sets {
		for i := range set.counts {
			cc := set.counts[i]
			// Cross-source de-duplication at CONNECTION granularity (matching the
			// poll collector's boundary key). Per-connection — not per-window — so a
			// window re-delivered with a new connection still emits that connection
			// while the already-seen connections are skipped. The first sighting
			// (from poll or stream, which share this processor) wins.
			if p.dedup != nil {
				result := CompareConnection(p.dedup, flow, set.typ, cc)
				if result != DuplicateNew {
					if result == DuplicateConflict {
						ObserveDedupConflict(e, DedupScopeCrossSource, set.typ)
					}
					continue
				}
			}
			p.processConn(ctx, flow, set.typ, cc, reporter, e, budget, tally, setIndex, refs)

			totalConns++
			totalTxBytes += cc.TxBytes
			totalRxBytes += cc.RxBytes
			totalTxPkts += cc.TxPkts
			totalRxPkts += cc.RxPkts
		}
	}

	// Emit the per-record summary when in per_record mode. With dedup on, suppress
	// it when every connection was a duplicate (nothing left to summarize); with
	// dedup off, preserve the original always-emit behavior. The summary log also
	// consumes the volume budget.
	if p.logMode == logPerRecord && (totalConns > 0 || p.dedup == nil) && budget.allow() {
		p.emitRecordLog(ctx, flow, reporter, totalConns, totalTxBytes, totalRxBytes, totalTxPkts, totalRxPkts, e)
		budget.afterEmit(ctx)
	}
}

// flushDropped emits MetricLogsDropped with the budget's suppressed count when
// any flow log records were dropped. Nothing is emitted when none were dropped.
func (p *Processor) flushDropped(budget *logBudget, e telemetry.Emitter) {
	if budget.dropped > 0 {
		e.Counter(docLogsDropped.Name, docLogsDropped.Unit, docLogsDropped.Description,
			float64(budget.dropped), telemetry.Attrs{})
	}
}

// processConn emits metrics (and, in per_connection mode, a log) for one
// ConnectionCounts entry. Metrics are always emitted; the per-connection log is
// gated through budget so the volume guard never suppresses metrics.
func (p *Processor) processConn(ctx context.Context, flow FlowLog, trafficType string, cc ConnectionCounts, reporter reporterDiagnosis, e telemetry.Emitter, budget *logBudget, tally *connTally, setIndex int, refs nodeRefIndex) {
	transport := transportName(cc.Proto)
	srcAddr, srcPort := splitEndpoint(cc.Src)
	dstAddr, dstPort := splitEndpoint(cc.Dst)
	netType := networkType(srcAddr, dstAddr)
	// An endpoint the record does not carry is structurally ABSENT, not a failed
	// lookup, so it resolves to "" and every attribute derived from it is omitted
	// rather than filled with the "unknown" sentinel. Exit traffic is the case
	// that forces this: in a live capture all 504 exitTraffic entries carried no
	// dst and 234 carried no src, so resolving them produced dst_node="unknown"
	// on 100% of exit series — a label claiming a lookup that was never possible.
	// Use tailscale.exit_node.io/packets to measure exit traffic; they attribute
	// by reporting node, the only dimension exit records actually supply.
	srcNode := p.resolveEndpointCtx(ctx, cc.Src, srcAddr)
	// How the two nodes actually reached each other, read off the underlay
	// endpoint. Computed once here and shared by the raw metrics, the rollup and
	// the flow store, so the classification runs once per connection.
	storePath, derpRegion := classifyPath(trafficType, dstAddr, dstPort)
	metricPath := metricPathValue(storePath)
	// A relayed physical entry's destination is the DERP marker, not a peer, so
	// it yields neither a node nor a service — see relayedDestination.
	dstNode, dstService := "", ""
	if !relayedDestination(storePath) {
		dstNode = p.resolveEndpointCtx(ctx, cc.Dst, dstAddr)
		dstService = serviceName(transport, dstPort)
	}

	// Geo/AS enrichment of the two endpoints. Both lookups are local and
	// allocation-free, and geoip.Lookup itself refuses every non-global address
	// -- including the tailnet CGNAT range and ULA -- so a tailnet endpoint
	// simply comes back empty and contributes no attributes at all.
	srcGeo := p.lookupGeoCtx(ctx, srcAddr)
	dstGeo := p.lookupGeoCtx(ctx, dstAddr)

	// Raw per-connection io/packets families (all/both mode). In rollup mode the
	// bounded *.rollup families are emitted by FlushRollup from the accumulator
	// instead; these high-cardinality raw families are suppressed.
	if p.mode == flowModeAll || p.mode == flowModeBoth {
		// Metric attributes shared by io + packets points.
		metricAttrs := telemetry.Attrs{
			semconv.NetworkTransport: transport,
			semconv.AttrTrafficType:  trafficType,
		}
		if p.nodes {
			if srcNode != "" {
				metricAttrs[semconv.AttrSrcNode] = srcNode
			}
			if dstNode != "" {
				metricAttrs[semconv.AttrDstNode] = dstNode
			}
		}
		// Gated on the PORT, not on the endpoint: a portless protocol carries an
		// endpoint and no port, so keying off the endpoint would put an empty label
		// on the series instead of leaving the dimension off it.
		if p.srcPort && srcPort != "" {
			metricAttrs[semconv.SourcePort] = srcPort
		}
		if p.dstPort && dstPort != "" {
			metricAttrs[semconv.DestinationPort] = dstPort
		}
		// dst.service is the bounded stand-in for the destination port and is
		// emitted unconditionally, matching the rollup families (which have always
		// carried it ungated). It is the one L4-derived dimension whose value space
		// is a fixed registry rather than the ephemeral port range.
		if dstService != "" {
			metricAttrs[semconv.AttrDstService] = dstService
		}
		addPathAttrs(metricAttrs, metricPath, derpRegion)
		if p.identity {
			addIdentityAttrs(metricAttrs, refs.lookup(srcAddr), refs.lookup(dstAddr))
		}
		if p.geoDims {
			// Country and continent only. The AS pair, and anything a City
			// database adds, stay on the logs -- see Options.GeoDims.
			addGeoMetricAttrs(metricAttrs, srcGeo, dstGeo)
		}

		// MetricIO (bytes): transmit + receive. Name/unit/description come from the
		// catalog (catalog.go) so they cannot drift from the generated docs.
		e.Counter(docIO.Name, docIO.Unit, docIO.Description,
			float64(cc.TxBytes), dirAttrs(metricAttrs, semconv.DirectionTransmit))
		e.Counter(docIO.Name, docIO.Unit, docIO.Description,
			float64(cc.RxBytes), dirAttrs(metricAttrs, semconv.DirectionReceive))

		// MetricPackets: transmit + receive.
		e.Counter(docPackets.Name, docPackets.Unit, docPackets.Description,
			float64(cc.TxPkts), dirAttrs(metricAttrs, semconv.DirectionTransmit))
		e.Counter(docPackets.Name, docPackets.Unit, docPackets.Description,
			float64(cc.RxPkts), dirAttrs(metricAttrs, semconv.DirectionReceive))
	}

	// Bounded rollup accumulation (rollup/both mode); drained by FlushRollup. The
	// rollup deliberately carries no L4 ports — they stay in the flow logs and in
	// the per-source-node unique gauges.
	rollup := p.rollup
	if selected, ok := ctx.Value(durableRollupContextKey{}).(*rollupAccumulator); ok {
		rollup = selected
	}
	if rollup != nil {
		d := rollupDims{
			transport:   transport,
			trafficType: trafficType,
			srcNode:     srcNode,
			dstNode:     dstNode,
			dstService:  dstService,
			path:        metricPath,
			derpRegion:  derpRegion,
		}
		// Resolving the node blocks is only worth it when the accumulator will
		// actually key on identity, using the record's parsed address index.
		if rollup.wantsIdentity() {
			d.identity = identityOf(refs.lookup(srcAddr), refs.lookup(dstAddr))
		}
		d.geo = geoKey{
			srcCountry:   srcGeo.CountryISO,
			srcContinent: srcGeo.ContinentCode,
			dstCountry:   dstGeo.CountryISO,
			dstContinent: dstGeo.ContinentCode,
		}
		rollup.record(d,
			float64(cc.TxBytes), float64(cc.RxBytes), float64(cc.TxPkts), float64(cc.RxPkts))
		// A destination that does not exist is not a distinct peer: counting it
		// would add exactly one phantom peer per source node to the unique gauge.
		if dstNode != "" {
			rollup.observeUnique(srcNode, dstNode, dstPort)
		}
	}

	// These fixed-cardinality families are emitted once at the call boundary.
	if tally.flows == nil {
		tally.flows = make(map[flowsKey]int)
	}
	tally.flows[flowsKey{transport, trafficType}]++
	tally.observeFieldCompleteness(setIndex, srcAddr, srcPort, dstAddr, dstPort, cc.protocolPresent())

	// Per-exit-node IO attribution (bounded by exit-node count; all metric modes).
	if p.exitNode && trafficType == semconv.TrafficExit {
		node := p.exitNodeLabel(flow.NodeID)
		ioAttrs := telemetry.Attrs{semconv.AttrExitNode: node}
		e.Counter(docExitNodeIO.Name, docExitNodeIO.Unit, docExitNodeIO.Description,
			float64(cc.TxBytes), dirAttrs(ioAttrs, semconv.DirectionTransmit))
		e.Counter(docExitNodeIO.Name, docExitNodeIO.Unit, docExitNodeIO.Description,
			float64(cc.RxBytes), dirAttrs(ioAttrs, semconv.DirectionReceive))
		e.Counter(docExitNodePackets.Name, docExitNodePackets.Unit, docExitNodePackets.Description,
			float64(cc.TxPkts), dirAttrs(ioAttrs, semconv.DirectionTransmit))
		e.Counter(docExitNodePackets.Name, docExitNodePackets.Unit, docExitNodePackets.Description,
			float64(cc.RxPkts), dirAttrs(ioAttrs, semconv.DirectionReceive))
	}

	// Feed the admin flow view. This is the same connection the metrics above
	// describe, so it is fed from inside the dedup-guarded path and never from a
	// second traversal.
	if p.store != nil {
		observation := p.observation(flow, trafficType, cc, transport, srcAddr, srcPort, dstAddr, dstPort, srcNode, dstNode, dstService, reporter, refs)
		if store, ok := p.store.(resultRecorder); ok {
			switch store.RecordResult(observation) {
			case flowstore.AdmissionExpired:
				p.observeStoreDrop(e, "expired")
			case flowstore.AdmissionFuture:
				p.observeStoreDrop(e, "future")
			}
		} else {
			p.store.Record(observation)
		}
	}

	if p.logMode == logPerConnection && budget.allow() {
		p.emitConnLog(ctx, flow, trafficType, cc, transport, netType, srcAddr, srcPort, dstAddr, dstPort, srcNode, dstNode, dstService, derpRegion, srcGeo, dstGeo, reporter, e, refs)
		budget.afterEmit(ctx)
	}
}

func (p *Processor) observeStoreDrop(e telemetry.Emitter, reason string) {
	e.Counter(docStoreDropped.Name, docStoreDropped.Unit, docStoreDropped.Description, 1, telemetry.Attrs{
		"reason": reason,
	})
}

// observation builds the flow-store view of one connection.
//
// It carries the identity the record carried, unfiltered. pii_filter governs the
// telemetry this process EXPORTS — what reaches a third-party backend. The store
// is in memory, never leaves the process, and is readable only through the
// admin-authenticated /flows surface, so an operator who has narrowed what they
// send onward still sees their own tailnet in full here (#241). An empty field
// therefore means one thing only: the record did not carry it.
func (p *Processor) observation(flow FlowLog, trafficType string, cc ConnectionCounts,
	transport, srcAddr, srcPort, dstAddr, dstPort, srcNode, dstNode, dstService string,
	reporter reporterDiagnosis, refs nodeRefIndex,
) flowstore.Observation {
	// Resolved once and used for both the identity fields and the policy
	// evaluation below, using the index shared by this record's connections.
	srcRef, dstRef := refs.lookup(srcAddr), refs.lookup(dstAddr)

	verdict, rule, reversed, policyVersion := p.reconcile(trafficType, transport, srcRef, dstRef, srcAddr, srcPort, dstAddr, dstPort)

	o := flowstore.Observation{
		Time:        logTimestamp(flow),
		TrafficType: trafficType,
		Transport:   transport,
		// The endpoints keep their ports; the nodes are the already-resolved
		// names, empty for an endpoint the record did not carry at all.
		SrcAddr:             cc.Src,
		DstAddr:             cc.Dst,
		DstPort:             dstPort,
		DstService:          dstService,
		SrcNode:             srcNode,
		DstNode:             dstNode,
		Verdict:             verdict,
		Rule:                rule,
		PolicyVersion:       policyVersion,
		Reversed:            reversed,
		ReporterNodeID:      reporter.nodeID,
		ReporterTrust:       reporter.trust,
		ReporterConsistency: reporter.consistency,
		Counts: flowstore.Counts{
			TxBytes: cc.TxBytes,
			RxBytes: cc.RxBytes,
			TxPkts:  cc.TxPkts,
			RxPkts:  cc.RxPkts,
			Flows:   1,
		},
	}
	if srcRef != nil {
		o.SrcUser, o.SrcTags, o.SrcOS = srcRef.User, joinTags(srcRef.Tags), srcRef.OS
	}
	if dstRef != nil {
		o.DstUser, o.DstTags, o.DstOS = dstRef.User, joinTags(dstRef.Tags), dstRef.OS
	}
	o.Path, o.DERPRegion = classifyPath(trafficType, dstAddr, dstPort)
	return o
}

// reporterDiagnosis derives trust exclusively from the reporter's control-plane
// device metadata. The embedded source reference is intentionally used only for
// a diagnostic consistency comparison because it is reporter-controlled.
func (p *Processor) reporterDiagnosis(flow FlowLog) reporterDiagnosis {
	d := reporterDiagnosis{nodeID: flow.NodeID, trust: "unconfigured", consistency: "missing_reference"}
	if flow.SrcNode != nil && flow.SrcNode.NodeID != "" {
		if flow.SrcNode.NodeID == flow.NodeID {
			d.consistency = "match"
		} else {
			d.consistency = "mismatch"
		}
	}
	if len(p.trustedReporterNodeIDs) == 0 && len(p.trustedReporterTags) == 0 {
		return d
	}
	if _, ok := p.trustedReporterNodeIDs[flow.NodeID]; ok {
		d.trust = "configured"
		return d
	}
	if p.cache != nil {
		if meta, ok := p.cache.LookupNode(flow.NodeID); ok {
			for _, tag := range canonicalTags(meta.Tags) {
				if _, ok := p.trustedReporterTags[tag]; ok {
					d.trust = "tagged"
					return d
				}
			}
		}
	}
	d.trust = "untrusted"
	return d
}

type flowsKey struct{ transport, trafficType string }
type connTally struct {
	fields [4][5][2]int
	flows  map[flowsKey]int
}

func (t *connTally) observeFieldCompleteness(setIndex int, srcAddr, srcPort, dstAddr, dstPort string, protoPresent bool) {
	present := [...]bool{srcAddr != "", dstAddr != "", protoPresent, srcPort != "", dstPort != ""}
	for field, ok := range present {
		state := 0
		if !ok {
			state = 1
		}
		t.fields[setIndex][field][state]++
	}
}

func flushTally(t *connTally, e telemetry.Emitter) {
	for key, count := range t.flows {
		e.Counter(docFlows.Name, docFlows.Unit, docFlows.Description, float64(count), telemetry.Attrs{
			semconv.NetworkTransport: key.transport, semconv.AttrTrafficType: key.trafficType,
		})
	}
	trafficTypes := [...]string{semconv.TrafficVirtual, semconv.TrafficSubnet, semconv.TrafficExit, semconv.TrafficPhysical}
	classes := [...]string{"source", "destination", "protocol", "source_port", "destination_port"}
	states := [...]string{"present", "missing"}
	for setIndex, fields := range t.fields {
		for field, counts := range fields {
			for state, count := range counts {
				if count == 0 {
					continue
				}
				e.Counter(docFieldObservations.Name, docFieldObservations.Unit, docFieldObservations.Description, float64(count), telemetry.Attrs{
					semconv.AttrTrafficType: trafficTypes[setIndex], "field_class": classes[field], "state": states[state],
				})
			}
		}
	}
}

// derpMarker is the loopback address Tailscale writes as a physical destination
// when a peer was reached through a DERP relay rather than directly. It is a
// marker, not a routable endpoint, and the value in the PORT field beside it is
// the relay's region ID.
const derpMarker = "127.3.3.40"

// classifyPath reads how two nodes actually reached each other off one physical
// connection's underlay endpoint.
//
// Only physicalTraffic carries this. The overlay traffic types describe what the
// tailnet carried, not how, so they get no path at all — and neither does a
// physical entry with no endpoint, since "we cannot tell" must not be folded into
// the direct column an operator would read as good news.
//
// This deliberately does not depend on the record's proto field: it is 0 on every
// one of 44,825 physical entries in a live capture.
func classifyPath(trafficType, dstAddr, dstPort string) (path, region string) {
	if trafficType != semconv.TrafficPhysical || dstAddr == "" {
		return "", ""
	}
	if dstAddr == derpMarker {
		// A marker with an unreadable region is still a relayed path. Demoting it
		// to direct would understate relaying, which is the number being asked for.
		return flowstore.PathDERP, dstPort
	}
	if strings.Contains(dstAddr, ":") {
		return flowstore.PathDirectIPv6, ""
	}
	return flowstore.PathDirectIPv4, ""
}

// relayedDestination reports whether a connection's destination is the DERP
// marker rather than a peer, and so carries no destination NAME of any kind.
//
// The marker is an endpoint the record genuinely carried. The flow log keeps
// the address and records the region under tailscale.derp.region_id. The flow
// store and opt-in metric labels keep their established wire representation.
// The marker 127.3.3.40 does not identify a peer or a socket. The attributes
// that name a destination —
// tailscale.dst.node (a device) and tailscale.dst.service (an IANA service) —
// would both be inventions rather than readings, and are omitted the same way
// this processor omits every endpoint the record does not really carry.
//
// dst.service is the dormant half of that: physical entries report proto 0 on
// live data, so transportName yields "unknown", portservice.LookupName matches
// no registered transport and the region never reaches the registry. Should
// Tailscale start populating proto, region 22 would map through tcp/22 and mint
// "ssh" on a connection that contacted no SSH service — which is why this gate
// does not rely on that measurement holding.
//
// The counterparty is not lost by any of this. On a physical entry src is the
// PEER's overlay address and dst is the endpoint it was reached at, so the node
// an operator wants is on the src side, where it stays.
func relayedDestination(storePath string) bool { return storePath == flowstore.PathDERP }

// metricPathValue folds a store path onto the tailscale.path metric vocabulary.
//
// The store keeps the IP-version split (direct_ipv4 / direct_ipv6) because the
// /flows view has the room for it and an operator reading one tailnet wants it.
// The metric surface deliberately does not: semconv.AttrPath already carries the
// FOLDED set on the node-metrics counters, where direct_ipv4/direct_ipv6 collapse
// to semconv.PathDirect. Emitting the unfolded values here would put two
// vocabularies under one attribute key, so `sum by (tailscale_path)` across the
// two families would report `direct` and `direct_ipv4` as unrelated paths.
//
// An empty store path (overlay traffic, or physical traffic with no endpoint)
// stays empty, and the caller omits the attribute entirely.
func metricPathValue(storePath string) string {
	switch storePath {
	case flowstore.PathDERP:
		return semconv.PathDERP
	case flowstore.PathDirectIPv4, flowstore.PathDirectIPv6:
		return semconv.PathDirect
	default:
		return ""
	}
}

// canonicalTags produces the one stable representation of flow-embedded tags:
// it copies the decoded slice, trims values, drops empties, removes duplicates,
// and sorts the remaining values. Every flow consumer uses this helper so tags
// cannot split metric/log/store/policy identities merely because the control
// plane changed their order or included whitespace. The decoded record is never
// mutated because it can feed more than one connection and is shared by the
// polling and streaming paths.
func canonicalTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	out := make([]string, 0, len(tags))
	seen := make(map[string]struct{}, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	if len(out) == 0 {
		return nil
	}
	slices.Sort(out)
	return out
}

// joinTags renders a canonical node block tag list. An empty list yields an
// empty string, which the store reads as "untagged".
func joinTags(tags []string) string {
	tags = canonicalTags(tags)
	if len(tags) == 0 {
		return ""
	}
	return strings.Join(tags, ",")
}

// reconcile decides what the tailnet's network policy says about one
// connection. It returns an empty verdict when there is nothing to decide from:
// reconciliation is off, no policy has been collected yet, or the traffic is
// not policy-governed. That is deliberately not "undetermined", which means a
// policy WAS applied and could not decide.
//
// It runs once per connection on the emit path, so it neither allocates nor
// blocks: the policy is read through an atomic pointer, and the compiled
// Policy is immutable and evaluated in place.
//
// Note it evaluates the identity the record CARRIED, before the PII filter runs
// over it. The filter governs what the process discloses; a verdict discloses
// nothing about an endpoint, and deriving it from redacted input would silently
// turn an operator's privacy setting into wrong security findings. What the
// page can say ABOUT an unexplained connection still comes from the redacted
// fields.
func (p *Processor) reconcile(trafficType, transport string, srcRef, dstRef *NodeRef,
	srcAddr, srcPort, dstAddr, dstPort string,
) (verdict string, rule int, reversed bool, policyVersion string) {
	if p.policy == nil {
		return "", -1, false, ""
	}
	// physicalTraffic is the WireGuard underlay — the encrypted path between two
	// endpoints, not the tailnet connection a policy describes. Reconciling it
	// would report every peer-to-peer path as unexplained.
	if trafficType == semconv.TrafficPhysical {
		return "", -1, false, ""
	}
	// Read the policy ONCE and evaluate against that pointer. Re-reading the store
	// to name the version afterwards would race an ACL update and file the verdict
	// under a rule list that did not produce it (#302).
	pol := p.policy.Policy()
	if pol == nil {
		return "", -1, false, ""
	}

	c := aclpolicy.Conn{
		Src:    policyEndpoint(srcRef, srcAddr),
		Dst:    policyEndpoint(dstRef, dstAddr),
		Proto:  transport,
		IsExit: trafficType == semconv.TrafficExit,
	}
	// BOTH ports matter. A record carrying only the destination port reverses
	// into one carrying none, which makes every port-specific rule undecidable
	// against return traffic — and return traffic was 37% of a live capture.
	c.DstPort, c.HasPort = parsePort(dstPort)
	c.SrcPort, c.HasSrcPort = parsePort(srcPort)

	res := pol.Evaluate(c)
	return res.Verdict.String(), res.Rule, res.Reversed, pol.Version()
}

// policyEndpoint builds the evaluator's view of one endpoint. Tags use the
// shared canonical representation, matching every emitted and stored surface.
func policyEndpoint(ref *NodeRef, addr string) aclpolicy.Endpoint {
	ep := aclpolicy.Endpoint{}
	if ref != nil {
		ep.User = ref.User
		ep.Tags = canonicalTags(ref.Tags)
	}
	if addr != "" {
		if a, err := netip.ParseAddr(addr); err == nil {
			ep.Addr = a
		}
	}
	return ep
}

// parsePort reads the port half of an endpoint. A record that carried no port —
// ICMP, and the exit records that carry no destination at all — yields false,
// which the evaluator reads as "this cannot be decided against a rule naming
// specific ports" rather than as port zero.
func parsePort(s string) (uint16, bool) {
	if s == "" {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, false
	}
	return uint16(v), true
}

// identityOf collects the node-derived identity of both endpoints into the
// rollup's key half. It mirrors addIdentityAttrs, which builds the same values
// as loose attributes for the raw families and the logs; both omit a field the
// node block does not carry, so an absent field never becomes an empty label.
func identityOf(src, dst *NodeRef) identityKey {
	var k identityKey
	if src != nil {
		k.srcUser, k.srcTags, k.srcOS = src.User, joinTags(src.Tags), src.OS
	}
	if dst != nil {
		k.dstUser, k.dstTags, k.dstOS = dst.User, joinTags(dst.Tags), dst.OS
	}
	return k
}

// addPathAttrs adds the underlay-path dimensions to a metric attribute set.
// Both are omitted when absent rather than filled with a sentinel: overlay
// traffic has no path at all, and a direct path has no DERP region. Folding
// either into a placeholder would put "we cannot tell" in the same bucket an
// operator reads as a real answer.
func addPathAttrs(attrs telemetry.Attrs, path, derpRegion string) {
	if path == "" {
		return
	}
	attrs[semconv.AttrPath] = path
	if derpRegion != "" {
		attrs[semconv.AttrDERPRegionID] = derpRegion
	}
}

// lookupGeo resolves one endpoint address through the configured GeoIP
// databases. A nil resolver, an unparseable address, a tailnet or otherwise
// non-global address, or an address the databases do not cover all yield the
// zero Result -- which contributes no attributes anywhere.
func (p *Processor) lookupGeo(host string) geoip.Result {
	if p.geo == nil || host == "" {
		return geoip.Result{}
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return geoip.Result{}
	}
	res, _ := p.geo.Lookup(addr)
	return res
}

// addGeoMetricAttrs adds the BOUNDED half of a geo result -- country and
// continent -- to metric attributes. Nothing else from a Result may go on a
// metric: see Options.GeoDims.
func addGeoMetricAttrs(attrs telemetry.Attrs, src, dst geoip.Result) {
	setAttrIfNotEmpty(attrs, semconv.SourceGeoCountryISO, src.CountryISO)
	setAttrIfNotEmpty(attrs, semconv.SourceGeoContinentCode, src.ContinentCode)
	setAttrIfNotEmpty(attrs, semconv.DestinationGeoCountryISO, dst.CountryISO)
	setAttrIfNotEmpty(attrs, semconv.DestGeoContinentCode, dst.ContinentCode)
}

// addGeoLogAttrs adds the FULL geo result to a flow log record. Logs are the
// full-fidelity surface, so everything the databases returned goes here: the
// bounded country/continent, the autonomous system, and -- when the operator
// supplied a City database rather than a Country one -- the city, region and
// coordinates. None of the latter is bounded enough for a metric, and a log
// record is not a series, so there is no cardinality cost to carrying them.
//
// Every field is omitted when empty (or, for the AS number, zero). An address
// the databases do not cover produces no geo attributes at all rather than a
// row of "unknown" values that would read as facts.
func addGeoLogAttrs(attrs telemetry.Attrs, src, dst geoip.Result) {
	add := func(prefixCountry, prefixContinent, prefixCity, prefixRegion, prefixLat, prefixLon, prefixASN, prefixASOrg string, r geoip.Result) {
		setAttrIfNotEmpty(attrs, prefixCountry, r.CountryISO)
		setAttrIfNotEmpty(attrs, prefixContinent, r.ContinentCode)
		setAttrIfNotEmpty(attrs, prefixCity, r.City)
		setAttrIfNotEmpty(attrs, prefixRegion, r.RegionISO)
		if r.HasLocation {
			attrs[prefixLat] = r.Latitude
			attrs[prefixLon] = r.Longitude
		}
		// int64, not a string: the AS number is numeric and a consumer filtering
		// on it should not have to parse. Guarded rather than converted blindly —
		// r.ASN is a uint read out of a database file, and a value past MaxInt64
		// would wrap to a negative AS number, which is not a thing.
		if r.ASN != 0 && r.ASN <= math.MaxInt64 {
			attrs[prefixASN] = int64(r.ASN)
		}
		setAttrIfNotEmpty(attrs, prefixASOrg, r.ASOrg)
	}
	add(semconv.SourceGeoCountryISO, semconv.SourceGeoContinentCode, semconv.SourceGeoCity,
		semconv.SourceGeoRegionISO, semconv.SourceGeoLat, semconv.SourceGeoLon,
		semconv.SourceASNumber, semconv.SourceASOrg, src)
	add(semconv.DestinationGeoCountryISO, semconv.DestGeoContinentCode, semconv.DestinationGeoCity,
		semconv.DestinationGeoRegionISO, semconv.DestinationGeoLat, semconv.DestinationGeoLon,
		semconv.DestinationASNumber, semconv.DestinationASOrg, dst)
}

// setAttrIfNotEmpty assigns v under key only when v is non-empty, so a field the
// databases did not supply stays absent rather than becoming an empty label.
func setAttrIfNotEmpty(attrs telemetry.Attrs, key, v string) {
	if v != "" {
		attrs[key] = v
	}
}

// addIdentityAttrs adds the per-flow endpoint identity (user, tags, OS) carried
// by the record's embedded srcNode/dstNodes blocks. Each attribute is omitted
// when the corresponding ref is absent or does not carry that field — the
// fields genuinely vary per node, so an absent attribute is the honest
// encoding. Tags use the shared canonical representation.
func addIdentityAttrs(attrs telemetry.Attrs, src, dst *NodeRef) {
	add := func(ref *NodeRef, userKey, tagsKey, osKey string) {
		if ref == nil {
			return
		}
		if ref.User != "" {
			attrs[userKey] = ref.User
		}
		if tags := joinTags(ref.Tags); tags != "" {
			attrs[tagsKey] = tags
		}
		if ref.OS != "" {
			attrs[osKey] = ref.OS
		}
	}
	add(src, semconv.AttrSrcUser, semconv.AttrSrcTags, semconv.AttrSrcOS)
	add(dst, semconv.AttrDstUser, semconv.AttrDstTags, semconv.AttrDstOS)
}

// dirAttrs clones base and adds the network.io.direction attribute. Cloning
// keeps each emitted point's attribute set independent and avoids mutating the
// shared base map.
func dirAttrs(base telemetry.Attrs, direction string) telemetry.Attrs {
	out := make(telemetry.Attrs, len(base)+1)
	maps.Copy(out, base)
	out[semconv.NetworkIODirection] = direction
	return out
}

// emitConnLog emits one per-connection flow log event.
func (p *Processor) emitConnLog(ctx context.Context, flow FlowLog, trafficType string, cc ConnectionCounts, transport, netType, srcAddr, srcPort, dstAddr, dstPort, srcNode, dstNode, dstService, derpRegion string, srcGeo, dstGeo geoip.Result, reporter reporterDiagnosis, e telemetry.Emitter, refs nodeRefIndex) {
	body := fmt.Sprintf("%s %s %s -> %s tx=%dB rx=%dB", transport, trafficType, cc.Src, cc.Dst, cc.TxBytes, cc.RxBytes)
	attrs := telemetry.Attrs{
		semconv.NetworkTransport:         transport,
		semconv.AttrTrafficType:          trafficType,
		semconv.AttrNodeID:               flow.NodeID,
		"tailscale.tx.bytes":             cc.TxBytes,
		"tailscale.rx.bytes":             cc.RxBytes,
		"tailscale.tx.packets":           cc.TxPkts,
		"tailscale.rx.packets":           cc.RxPkts,
		"tailscale.reporter.trust":       reporter.trust,
		"tailscale.reporter.consistency": reporter.consistency,
	}
	if netType != "" {
		attrs[semconv.NetworkType] = netType
	}
	// Endpoint attributes only for endpoints the record actually carries — see
	// resolveEndpoint. Exit records carry no destination at all, and half carry
	// no source; emitting empty addresses and "unknown" nodes for them would
	// describe a 5-tuple that was never in the data.
	if cc.Src != "" {
		attrs[semconv.SourceAddress] = srcAddr
		// A protocol with no ports, and every physical entry's source, carry the
		// endpoint without one. The address is what the wire said and stays; the
		// port is omitted rather than logged as a zero that reads like a port.
		if port, err := strconv.ParseUint(srcPort, 10, 16); err == nil && port != 0 {
			attrs[semconv.SourcePort] = int64(port)
		}
		attrs[semconv.AttrSrcNode] = srcNode
	}
	if cc.Dst != "" {
		attrs[semconv.DestinationAddress] = dstAddr
		if derpRegion != "" {
			attrs[semconv.AttrDERPRegionID] = derpRegion
		} else if port, err := strconv.ParseUint(dstPort, 10, 16); err == nil && port != 0 {
			attrs[semconv.DestinationPort] = int64(port)
		}
		// A destination the record carried but that names no device — the DERP
		// marker — keeps its address here and gets no node. The log is the
		// full-fidelity record of what the wire said, and the wire said an
		// endpoint, not a peer.
		if dstNode != "" {
			attrs[semconv.AttrDstNode] = dstNode
		}
	}
	// Logs always carry the mapped destination service when the port is known
	// (independent of the metric toggle); omit it entirely otherwise.
	if dstService != "" {
		attrs[semconv.AttrDstService] = dstService
	}
	p.addNodeHostname(attrs, flow.NodeID)
	addFlowWindow(attrs, flow)
	// Identity is unconditional on logs. Geo detail is withheld when external
	// addresses are filtered; country and continent remain available.
	addIdentityAttrs(attrs, refs.lookup(srcAddr), refs.lookup(dstAddr))
	if p.hideExternalDetail {
		addGeoMetricAttrs(attrs, srcGeo, dstGeo)
	} else {
		addGeoLogAttrs(attrs, srcGeo, dstGeo)
	}
	e.LogEventCtx(ctx, telemetry.Event{
		Name:              docFlowLog.Name,
		Body:              body,
		Severity:          telemetry.SeverityInfo,
		Timestamp:         logTimestamp(flow),
		ObservedTimestamp: observedTimestamp(flow),
		Attrs:             attrs,
	})
}

// emitRecordLog emits one summary log event for an entire FlowLog.
func (p *Processor) emitRecordLog(ctx context.Context, flow FlowLog, reporter reporterDiagnosis, conns int, txBytes, rxBytes, txPkts, rxPkts int64, e telemetry.Emitter) {
	body := fmt.Sprintf("node %s: %d connections tx=%dB rx=%dB", flow.NodeID, conns, txBytes, rxBytes)
	attrs := telemetry.Attrs{
		semconv.AttrNodeID:               flow.NodeID,
		"tailscale.connections":          int64(conns),
		"tailscale.tx.bytes":             txBytes,
		"tailscale.rx.bytes":             rxBytes,
		"tailscale.tx.packets":           txPkts,
		"tailscale.rx.packets":           rxPkts,
		"tailscale.reporter.trust":       reporter.trust,
		"tailscale.reporter.consistency": reporter.consistency,
	}
	p.addNodeHostname(attrs, flow.NodeID)
	addFlowWindow(attrs, flow)
	e.LogEventCtx(ctx, telemetry.Event{
		Name:              docFlowLog.Name,
		Body:              body,
		Severity:          telemetry.SeverityInfo,
		Timestamp:         logTimestamp(flow),
		ObservedTimestamp: observedTimestamp(flow),
		Attrs:             attrs,
	})
}

// exitNodeLabel resolves the reporting node's hostname for the exit-node
// attribution metric, falling back to the raw nodeId on a nil/miss cache or an
// empty hostname, and to "unknown" only when there is no nodeId.
// A hostname that could only be learned from the reporting node's own flow
// records is marked with enrich.UnverifiedPrefix.
func (p *Processor) exitNodeLabel(nodeID string) string {
	if name, ok := p.nodeHostname(nodeID); ok {
		return name
	}
	if nodeID != "" {
		return nodeID
	}
	return "unknown"
}

// addNodeHostname adds tailscale.node.hostname to attrs when the cache has a
// device for nodeID with a non-empty Hostname. A nil cache, a cache miss, or an
// empty hostname leaves attrs untouched (the attribute is omitted entirely).
// A hostname known only from flow-embedded identity is marked with
// enrich.UnverifiedPrefix rather than presented as control-plane truth.
func (p *Processor) addNodeHostname(attrs telemetry.Attrs, nodeID string) {
	if name, ok := p.nodeHostname(nodeID); ok {
		attrs[attrNodeHostname] = name
	}
}

// nodeHostname resolves a node ID to a hostname, consulting the cache's
// unverified tier only after its authoritative tier misses and marking the
// result when it does (GHSA-pjfv-prc8-4fc9). Reports false on a nil cache, a
// miss, or an empty hostname, which callers treat as "omit the attribute".
func (p *Processor) nodeHostname(nodeID string) (string, bool) {
	if p.cache == nil {
		return "", false
	}
	meta, prov, ok := p.cache.LookupNodeAny(nodeID)
	if !ok || meta.Hostname == "" {
		return "", false
	}
	return enrich.Mark(meta.Hostname, prov), true
}

// resolveEndpoint resolves an endpoint the record may not carry at all. An
// empty addrPort yields "", which callers treat as "omit every attribute
// derived from this endpoint". A present endpoint resolves exactly as before.
func (p *Processor) resolveEndpoint(addrPort, host string) string {
	if addrPort == "" {
		return ""
	}
	return p.resolve(addrPort, host)
}

// resolve maps an "addr:port" to a device hostname via the cache. A nil cache
// yields "unknown". host is the already-split host part of addrPort. When the
// address is EXTERNAL (non-Tailscale) and a reverse-DNS resolver is configured,
// a cached PTR name replaces the "external" sentinel. Otherwise, when
// keepExternal is set and the cache misses (collapsing to "external"/"unknown"),
// the raw host is returned instead of the collapsed sentinel.
//
// It uses ResolveNameAny, opting in to the cache's unverified tier so flow
// enrichment still works without the devices collector — and marks the result
// with enrich.UnverifiedPrefix when that is where the name came from, because
// the reporting node chose it (GHSA-pjfv-prc8-4fc9).
func (p *Processor) resolve(addrPort, host string) string {
	if p.cache == nil {
		if p.keepExternal && host != "" {
			return host
		}
		return "unknown"
	}
	name, prov := p.cache.ResolveNameAny(addrPort)
	if prov == enrich.ProvenanceUnverified {
		return enrich.Mark(name, prov)
	}
	// Reverse DNS enriches only external addresses (never tailnet "unknown"), and
	// only when a name is already cached — the lookup itself never blocks here.
	if name == "external" && !p.hideExternalDetail && p.rdns != nil && host != "" {
		if a, err := netip.ParseAddr(host); err == nil {
			if ptr, ok := p.rdns.LookupName(a); ok && ptr != "" {
				return ptr
			}
		}
	}
	if p.keepExternal && (name == "external" || name == "unknown") && host != "" {
		return host
	}
	return name
}

// logTimestamp is when the traffic HAPPENED: the start of the record's capture
// window, falling back to the window end and finally to the capture time.
//
// It is deliberately not the record's logged time. logged is when the control
// plane captured the record, which trails the traffic by a variable amount — a
// live 3h capture measured a mean lag of 7.5s and a maximum of 852s. Using it as
// the event time misplaces every flow log on the time axis by an amount no
// downstream consumer can correct. logged is carried separately as the log
// record's ObservedTimestamp (see observedTimestamp), which is exactly the
// distinction OTEL models.
func logTimestamp(flow FlowLog) time.Time {
	if !flow.Start.IsZero() {
		return flow.Start
	}
	if !flow.End.IsZero() {
		return flow.End
	}
	return flow.Logged
}

// observedTimestamp is when the record was SEEN — the control plane's capture
// time. Zero when the record carries none, leaving the SDK to stamp it.
func observedTimestamp(flow FlowLog) time.Time { return flow.Logged }

// addFlowWindow adds the capture-window bounds to attrs, omitting either bound
// that the record does not carry. The window is not recoverable from the log
// timestamp alone once start and end differ.
func addFlowWindow(attrs telemetry.Attrs, flow FlowLog) {
	if !flow.Start.IsZero() {
		attrs[semconv.AttrFlowWindowStart] = flow.Start.UTC().Format(time.RFC3339Nano)
	}
	if !flow.End.IsZero() {
		attrs[semconv.AttrFlowWindowEnd] = flow.End.UTC().Format(time.RFC3339Nano)
	}
}

// serviceName maps a transport name and destination port string to its IANA
// service name (e.g. "tcp","443" -> "https"). It returns "" when the port is
// empty, unparseable, or has no registered service — callers omit the attribute
// entirely in that case.
func serviceName(transport, port string) string {
	if port == "" {
		return ""
	}
	p, err := strconv.ParseUint(port, 10, 16)
	if err != nil {
		return ""
	}
	name, _ := portservice.LookupName(transport, uint16(p))
	return name
}

// splitHostPort splits an "addr:port" into host and port, tolerating a missing
// port (returns the whole input as host, empty port).
func splitHostPort(s string) (host, port string) {
	if s == "" {
		return "", ""
	}
	h, p, err := net.SplitHostPort(s)
	if err != nil {
		return s, ""
	}
	return h, p
}

// splitEndpoint splits a flow record's "addr:port" into the two things the rest
// of the processor derives attributes from, reading Tailscale's ":0" as the
// absent port it is.
//
// ":0" is written wherever the addr:port shape demands a port and the thing
// being described has none, and a live capture says it happens in exactly two
// places: a portless protocol (ICMP, TSMP) writes it on BOTH ends every time —
// 1,884/1,884 and 1,340/1,340 entries — and every physical entry writes it on
// its SOURCE (46,193/46,193), where the underlay reports the peer's overlay
// identity rather than a socket. It is never a real port: 0 cannot be a TCP/UDP
// endpoint, and no tcp/udp entry carried it on either end (0/71,253).
//
// Reading it as absent here rather than at each reader is what makes the
// distinction hold everywhere at once, because "" is already the convention for
// a field the record did not carry — exit traffic has been exercising it since
// the beginning. The alternative, passing "0" on, is a claim: destination.port=0
// says a port was contacted, an entry in the ports table says a service was, and
// the unique-port gauge counts one that does not exist.
//
// The ADDRESS is untouched, here and everywhere downstream. The record really
// carried an endpoint, so the log and the flow view still show it verbatim; what
// is dropped is only the port that was never there.
func splitEndpoint(s string) (host, port string) {
	host, port = splitHostPort(s)
	if port == "0" {
		port = ""
	}
	return host, port
}

// protoNames maps IANA protocol numbers the API returns to their lowercase
// transport names.
//
// 99 is the one entry that is not an IANA name. IANA reserves it for "any
// private encryption scheme", and Tailscale uses it for TSMP — its own ICMP-ish
// protocol, carried only between nodes inside the WireGuard tunnel, that
// communicates why something failed. Nothing else can put a 99 on the wire here,
// because tailscaled neither accepts these from the host stack nor sends them to
// it, so naming it tsmp is exact rather than a guess — and it is the more useful
// of the two names by a wide margin. See docs/flow-view.md: a TSMP flow is a
// REJECTION notice, so its source is the node that dropped something and its
// destination is the node whose traffic was dropped. That makes it the fastest
// way to read an ACL denial off the page, and unreadable as a bare "99".
var protoNames = map[int]string{
	1:   "icmp",
	2:   "igmp",
	6:   "tcp",
	17:  "udp",
	47:  "gre",
	50:  "esp",
	51:  "ah",
	58:  "ipv6-icmp",
	89:  "ospf",
	99:  "tsmp",
	132: "sctp",
}

// maxIANAProtocol is the highest valid IANA protocol number (a single octet on
// the wire). Anything outside [0, maxIANAProtocol] cannot be a real protocol
// number and is folded to "unknown" — see transportName.
const maxIANAProtocol = 255

// transportName maps an IANA protocol number to its transport name. Zero (the
// absent/null case) yields "unknown"; in-range (0-255) numbers without a known
// name yield their decimal string, bounding that fallback to at most 256
// distinct values. proto is an attacker-controlled JSON number on the
// streaming ingestion path (shared with poll via this same Processor), so any
// value outside the valid IANA range also folds to "unknown" instead of
// echoing the raw wire integer verbatim, which would otherwise let a
// misbehaving/attacking source mint unbounded transport-attribute cardinality
// (#77).
func transportName(proto int) string {
	if proto <= 0 || proto > maxIANAProtocol {
		return "unknown"
	}
	if name, ok := protoNames[proto]; ok {
		return name
	}
	return strconv.Itoa(proto)
}

// networkType returns the IP family of the first parseable endpoint, preferring
// the source. A malformed or omitted source must not force an IPv4 label when a
// valid destination says IPv6; when neither parses, the record made no
// trustworthy family claim and the caller omits the attribute. IPv4-mapped IPv6
// remains IPv4, matching OpenTelemetry network.type semantics.
func networkType(src, dst string) string {
	for _, addr := range [...]string{src, dst} {
		a, err := netip.ParseAddr(addr)
		if err != nil {
			continue
		}
		if a.Is6() && !a.Is4In6() {
			return semconv.NetworkTypeIPv6
		}
		return semconv.NetworkTypeIPv4
	}
	return ""
}

type durableRollupContextKey struct{}

func (p *Processor) WithDurableRollup(ctx context.Context) (context.Context, func(telemetry.Emitter)) {
	var accumulator *rollupAccumulator
	if p.rollup != nil {
		accumulator = newRollupAccumulator(p.rollup.topN, p.rollup.nodes, p.rollup.identity, p.rollup.geo)
	}
	var once sync.Once
	return context.WithValue(ctx, durableRollupContextKey{}, accumulator), func(e telemetry.Emitter) {
		once.Do(func() {
			if accumulator != nil {
				accumulator.flush(e, p.rollup)
			}
		})
	}
}
func (p *Processor) StageRollup() telemetry.CollectionStage { return p.rollup.Stage() }

// Choices are copied only for decoded endpoints/reporters, never the complete
// cache. The ordered isolated overlay reproduces first-body self enrichment,
// while authoritative device/service choices keep precedence.
type preparedMetricViewContextKey struct{}
type metricFrameContextKey struct{}
type metricFlowKey struct {
	node       string
	start, end time.Time
	ref        *NodeRef
	first      *ConnectionCounts
}
type preparedMetricView struct {
	names    map[string]string
	geo      map[string]geoip.Result
	reporter reporterDiagnosis
}

func metricKey(f FlowLog) metricFlowKey {
	key := metricFlowKey{node: f.NodeID, start: f.Start, end: f.End, ref: f.SrcNode}
	for _, set := range [][]ConnectionCounts{f.VirtualTraffic, f.SubnetTraffic, f.ExitTraffic, f.PhysicalTraffic} {
		if len(set) > 0 {
			key.first = &set[0]
			break
		}
	}
	return key
}
func metricFrame(ctx context.Context) *preparedMetricView {
	v, _ := ctx.Value(metricFrameContextKey{}).(*preparedMetricView)
	return v
}
func PreparedMetricContext(ctx, prepared context.Context) context.Context {
	return context.WithValue(ctx, preparedMetricViewContextKey{}, prepared.Value(preparedMetricViewContextKey{}))
}
func (p *Processor) PrepareMetricView(ctx context.Context, flows []FlowLog) (context.Context, int64, error) {
	views := make(map[metricFlowKey]*preparedMetricView, len(flows))
	overlay := enrich.NewDeviceCache()
	var charge int64
	for _, f := range flows {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		overlay.UpsertUnverified(f.nodeRefs())
		view := &preparedMetricView{names: map[string]string{}, geo: map[string]geoip.Result{}, reporter: p.reporterDiagnosis(f)}
		var identityBytes int64
		refs := append([]NodeRef(nil), f.DstNodes...)
		if f.SrcNode != nil {
			refs = append(refs, *f.SrcNode)
		}
		for _, ref := range refs {
			identityBytes += int64(len(ref.User) + len(ref.OS) + len(ref.Name) + len(ref.NodeID))
			for _, tag := range ref.Tags {
				identityBytes += int64(len(tag)) + 1
			}
		}
		for _, set := range [][]ConnectionCounts{f.VirtualTraffic, f.SubnetTraffic, f.ExitTraffic, f.PhysicalTraffic} {
			for _, cc := range set {
				n := identityBytes + int64(len(cc.Src)+len(cc.Dst)) + 256
				for _, endpoint := range []string{cc.Src, cc.Dst} {
					host, _ := splitEndpoint(endpoint)
					name := p.resolveEndpoint(endpoint, host)
					if p.cache != nil && endpoint != "" {
						original, provenance := p.cache.ResolveNameAny(endpoint)
						if provenance != enrich.ProvenanceAuthoritative {
							if hint, prov := overlay.ResolveNameAny(endpoint); prov == enrich.ProvenanceUnverified {
								name = enrich.Mark(hint, prov)
							} else if provenance == enrich.ProvenanceUnverified {
								name = enrich.Mark(original, provenance)
							}
						}
					}
					view.names[endpoint] = name
					view.geo[host] = p.lookupGeo(host)
					geo := view.geo[host]
					n += int64(len(name) + len(geo.CountryISO) + len(geo.ContinentCode))
				}
				if n > math.MaxInt64-charge {
					return nil, 0, fmt.Errorf("flow metric view charge overflow")
				}
				charge += n
			}
		}
		views[metricKey(f)] = view
	}
	return context.WithValue(ctx, preparedMetricViewContextKey{}, views), charge, nil
}
func (p *Processor) resolveEndpointCtx(ctx context.Context, endpoint, host string) string {
	if v := metricFrame(ctx); v != nil {
		if name, ok := v.names[endpoint]; ok {
			return name
		}
	}
	return p.resolveEndpoint(endpoint, host)
}
func (p *Processor) lookupGeoCtx(ctx context.Context, host string) geoip.Result {
	if v := metricFrame(ctx); v != nil {
		if geo, ok := v.geo[host]; ok {
			return geo
		}
	}
	return p.lookupGeo(host)
}

// Required log counts use the existing per-ProcessCtx policy, not an admission
// body cap or a new whole-envelope budget. Dedup may only reduce this bound.
func (p *Processor) DurableLogCount(flows []FlowLog) (int64, error) {
	var total int64
	for _, f := range flows {
		n := int64(len(f.VirtualTraffic)) + int64(len(f.SubnetTraffic)) + int64(len(f.ExitTraffic)) + int64(len(f.PhysicalTraffic))
		switch p.logMode {
		case logPerRecord:
			n = 1
		case logPerConnection:
		default:
			n = 0
		}
		if p.maxLogs > 0 {
			n = min(n, int64(p.maxLogs))
		}
		if n > math.MaxInt64-total {
			return 0, fmt.Errorf("flow log bound overflow")
		}
		total += n
	}
	return total, nil
}
