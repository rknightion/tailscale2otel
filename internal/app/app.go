// Package app wires configuration, telemetry, the Tailscale client, the device
// cache, and the collector scheduler into a runnable service.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/grafana/pyroscope-go"
	"github.com/prometheus/client_golang/prometheus"
	"go.opentelemetry.io/otel/trace"

	"github.com/rknightion/tailscale2otel/v6/internal/annotations"
	"github.com/rknightion/tailscale2otel/v6/internal/appcatalog"
	"github.com/rknightion/tailscale2otel/v6/internal/b0api"
	"github.com/rknightion/tailscale2otel/v6/internal/collector"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/aperturemetrics"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/aperturequota"
	"github.com/rknightion/tailscale2otel/v6/internal/collector/peerstatus"
	"github.com/rknightion/tailscale2otel/v6/internal/config"
	"github.com/rknightion/tailscale2otel/v6/internal/coordination"
	"github.com/rknightion/tailscale2otel/v6/internal/dedup"
	"github.com/rknightion/tailscale2otel/v6/internal/eventstore"
	"github.com/rknightion/tailscale2otel/v6/internal/flowstore/sqlitestore"
	"github.com/rknightion/tailscale2otel/v6/internal/geoip"
	"github.com/rknightion/tailscale2otel/v6/internal/hsapi"
	"github.com/rknightion/tailscale2otel/v6/internal/provider"
	"github.com/rknightion/tailscale2otel/v6/internal/rdns"
	"github.com/rknightion/tailscale2otel/v6/internal/release"
	"github.com/rknightion/tailscale2otel/v6/internal/safefile"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
	"github.com/rknightion/tailscale2otel/v6/internal/tsapi"
)

const heartbeatInterval = 15 * time.Second

// autoConfigureTimeout bounds the optional startup log-stream registration so a
// slow/hung Tailscale endpoint cannot delay shutdown indefinitely.
const autoConfigureTimeout = 30 * time.Second

// App is the assembled, runnable service.
type App struct {
	derpInventory publicInventory
	cfg           *config.Config
	version       string       // injected build version, for the status page
	startTime     time.Time    // process start, for uptime on the status page
	tracer        trace.Tracer // process-global tracer; each runtime uses its own provider tracer

	// runtimes is the per-tailnet collection machinery (one element per tailnet,
	// always >=1). Each owns its emitter (stamps tailscale.tailnet on every signal),
	// provider/client, cache, registry+scheduler, status tracker, API stats, and
	// poll-path processors.
	runtimes []*tailnetRuntime
	// organizationTailnets is the discovery-only alpha Organizations API roster.
	// It deliberately does not create runtimes: each runtime still requires an
	// explicitly configured credential.
	organizationTailnets []tsapi.OrganizationTailnet
	// pamClient is process-global because one Border0 organization is not tied to
	// any one configured tailnet credential. It is registered on the primary
	// runtime only so multi-tailnet mode cannot duplicate or misattribute it.
	pamClient *b0api.Client

	// Process-level self-observability: the process provider carries process/
	// global signals (no tailnet dimension). Per-tailnet self-obs lives on each
	// runtime's emitter/card/exportStats.
	procRegistry *collector.Registry
	procStatus   *collector.StatusTracker
	procEmitter  telemetry.Emitter
	procCard     *telemetry.CardinalityTracker // process provider's tracker; nil when self-obs off
	// annotator publishes curated events to Grafana as annotations (#518). Nil
	// unless grafana_annotations.url is set, and a nil *Annotator is a working
	// no-op at every call site, so nothing branches on the feature being off.
	annotator *annotations.Annotator
	// batchQueues are the log/span processor queue trackers, one per provider,
	// paired with the emitter that must report them so each tailnet's queue
	// saturation is attributed to that tailnet. Empty when self-obs is off.
	batchQueues []batchQueueReport
	// credReload owns the outbound credential/TLS file watchers (#362). Nil-safe:
	// every method tolerates a nil receiver, and it stays nil when no watched file
	// is configured.
	credReload      *credReloaders
	procExportStats func() telemetry.ExportStats // process provider's export volume; nil when self-obs off
	// delivery reports what the OTLP exporters actually shipped, per signal,
	// across every provider. Populated regardless of self-obs (#317).
	delivery     func() []telemetry.DeliveryState
	metricGroups map[string]string // metric source-name -> catalog group, for series.by_group rollup

	shutdown    func(context.Context) error // flushes telemetry on stop
	lifecycle   func(context.Context, telemetry.FlushReason) error
	flushTraces func(context.Context) error
	// runtimeSetupErr records a runtime whose provider could not take its
	// scheduled rollup producer. New (via buildIngressWAL) refuses to start.
	runtimeSetupErr   error
	restore           func()          // restores the prior otel error handler
	runtimeHist       *runtimeHistory // short-term runtime/cardinality trends, for the status page
	checkpointInit    sync.Once
	checkpointInitErr error
	store             collector.CheckpointStore // poll-cursor store; read for window-collector state on the status page
	evidenceStore     collector.CheckpointStore // restart-stable semantic evidence (ACL revision/audit provenance)
	// checkpointEffective is the store kind actually in use ("file"|"memory"),
	// which can differ from cfg.Checkpoint.Store after a fallback (unwritable path
	// or a corrupt file). The status page and the checkpoint reporter use this, not
	// the raw config value (#69).
	checkpointEffective string
	// checkpointPath is the file actually in use (empty for the memory store) and
	// checkpointReason explains any divergence from the config — an unwritable
	// path, a relocation to the platform state directory (#336), or a corrupt
	// file renamed aside. Both are surfaced on the status page and in
	// /api/status.json so an operator can see WHERE state went and WHY without
	// reading startup logs.
	checkpointPath    string
	checkpointReason  string
	evidenceEffective string
	evidencePath      string
	evidenceReason    string
	logger            *slog.Logger

	flowDedup     *dedup.Set // runtimes[0] flow set, retained for the dedup self-obs reporter
	auditDedup    *dedup.Set // runtimes[0] audit set, retained for the dedup self-obs reporter
	streamSrv     receiver
	webhookSrv    receiver
	ingressWAL    *ingressWALCoordinator
	webhookDedup  *dedup.Set            // shared cross-source set (webhook<->audit); nil unless enabled
	webhookDedups map[string]*dedup.Set // per-tailnet route sets in multi-tailnet mode
	adminSrv      *http.Server
	metricsSrv    *http.Server          // prometheus pull endpoint; nil unless prometheus.enabled
	metricsRun    func(context.Context) // test-only override for starting metricsSrv without a wall-clock race
	promGatherer  prometheus.Gatherer   // process-wide gatherer behind metricsSrv; nil when pull is unavailable
	// processPromGatherer contains only process-level metrics. Kubernetes standbys
	// serve it while the full gatherer stays leader-only, so a former leader's
	// collector series can never remain scrapeable after it steps down.
	processPromGatherer prometheus.Gatherer
	// Cert reloaders for the two listeners above, nil unless that listener
	// serves TLS. Held here rather than in a package-level registry keyed by
	// server pointer: a global would never drop an entry, and the lifetime of
	// a reloader is exactly the lifetime of its App (#316).
	adminCerts   *CertReloader
	metricsCerts *CertReloader
	profiler     *pyroscope.Profiler // pyroscope push profiler; nil unless enabled
	rdnsCache    *rdns.Cache         // async reverse-DNS cache; nil unless enrichment.reverse_dns.enabled
	// geoDB holds the local MaxMind databases; nil unless enrichment.geoip.enabled.
	// Like rdnsCache it is process-wide rather than per-tailnet: geography is a
	// property of an address, not of the tailnet that observed it.
	geoDB      *geoip.DB
	geoUpdater *geoip.Updater // downloads/reloads geoDB; nil when geoDB is
	// eventStore backs the /events explorer (#300). Unlike flowStore this is ONE
	// store for the whole process, not one per tailnet: an audit or webhook event
	// is already globally identified by its actor and target, so a shared store
	// gives the unified timeline the explorer is for, where per-tailnet stores
	// would force the operator to check each tailnet separately for a change that
	// may only have happened once. Nil when the explorer is disabled.
	eventStore *eventstore.Memory

	selfRelease *release.Fetcher // nil unless version_checks.self.enabled
	tsRelease   *release.Fetcher // nil unless version_checks.devices.enabled

	// readyState is the ONE source of component-failure state behind /readyz and
	// the status page: stream/webhook receivers (#57) plus the admin and
	// Prometheus listeners (#306). Written by recordComponentStop, read by the
	// readyz handler.
	readyState *componentHealth

	// walStartupPending is true while the ingress WAL's startup drain is still
	// holding receiver startup. Written by startIngressWAL, read by
	// ingressWALStartupReason. It is a readiness signal, not a failure one:
	// the WAL is working, the listeners just are not open yet.
	walStartupPending atomic.Bool
	// walStartupFatal holds the error that ended the startup drain permanently,
	// or nil. Written once by startIngressWAL's drain goroutine before it sends
	// on walDone and read once by runActive after receiving from it, so the
	// channel provides the ordering and no lock is needed.
	walStartupFatal error
	// walPromotionBudget overrides ingressWALPromotionBudget. Zero means the
	// constant; tests set it small so the budget path is exercised without a
	// wall-clock wait.
	walPromotionBudget time.Duration

	coordinationMu     sync.RWMutex
	coordinationStatus coordination.Status
	coordinationParent context.Context
	apertureDone       <-chan struct{} // guarded by coordinationMu, nil outside the active runtime
	checkpointFatal    <-chan error
}

// receiver is the small common surface shared by legacy single-tailnet servers
// and the multi-tailnet routers. Keeping it local prevents routing details from
// leaking into the app lifecycle.
type receiver interface {
	Handler() http.Handler
	Run(context.Context) error
}

// New assembles the service from cfg. The caller owns ctx for the lifetime of
// construction; Run takes its own ctx.
// Subsystem names used to tag each component's logger (semconv.AttrComponent),
// so operational logs are filterable per-subsystem (e.g. component=tsapi). The
// stream/webhook receivers reuse the appcatalog.Component* names that also label
// the component-error metric.
const (
	compTelemetry   = "telemetry"
	compTSAPI       = "tsapi"
	compCollector   = "collector"
	compCheckpoint  = "checkpoint"
	compProfiling   = "profiling"
	compNodeMetrics = "nodemetrics"
	compRelease     = "release"
	compGeoIP       = "geoip"
	compAnnotations = "annotations"
)

// withComponent returns a logger that tags every record with its subsystem name.
func withComponent(l *slog.Logger, component string) *slog.Logger {
	return l.With(semconv.AttrComponent, component)
}

// Option customizes New's construction beyond what cfg drives. The zero value
// (no options) is New's historical behavior exactly; today the only option is
// WithTelemetryOverride, used solely by bounded CLI checks (see
// internal/app/preflight.go, issue #311) to keep its normal-mode callers
// (runServer, and every existing caller of New before this option existed)
// completely unaffected.
type Option func(*newSettings)

type newSettings struct {
	telemetryOverride func(telemetry.Options) telemetry.Options
}

// WithTelemetryOverride rewrites the telemetry.Options New() would otherwise
// build from cfg via telemetryOptions, immediately before constructing the
// ProviderSet. -preflight (without -preflight-export) and -prometheus-check use
// it to install explicitly disabled per-signal exporters plus a discarded
// stdout fallback. Disabling each signal is required because a configured
// per-signal protocol and endpoint override the common protocol.
func WithTelemetryOverride(f func(telemetry.Options) telemetry.Options) Option {
	return func(s *newSettings) { s.telemetryOverride = f }
}

func New(ctx context.Context, cfg *config.Config, version string, logger *slog.Logger, opts ...Option) (*App, error) {
	if logger == nil {
		logger = slog.Default()
	}
	logger = withSupportBundleLogTail(
		logger, cfg.Admin.SupportBundleLogTailRecords, cfg.OTLP.Limits.LogBodyBytes)
	settings := &newSettings{}
	for _, o := range opts {
		o(settings)
	}
	resolved := cfg.ResolvedTailnets()
	multi := len(resolved) > 1
	if cfg.Flows.Store.Directory != "" {
		names := make([]string, 0, len(resolved))
		if cfg.Provider == "headscale" {
			names = append(names, "headscale")
		} else {
			for _, rt := range resolved {
				names = append(names, rt.Name)
			}
		}
		if err := sqlitestore.ValidateTailnetNames(names); err != nil {
			return nil, fmt.Errorf("validate persistent flow-store identities: %w", err)
		}
	}
	var pamClient *b0api.Client
	if cfg.Collectors.PAM.Enabled {
		var err error
		pamClient, err = b0api.NewClient(pamAPIOptions(cfg, version))
		if err != nil {
			return nil, fmt.Errorf("build PAM API client: %w", err)
		}
	}

	// Telemetry labels default to the configured tailnet name. For the single "-"
	// placeholder (the "use my default tailnet" sentinel), best-effort resolve the
	// real tailnet name for the LABEL only — buildTailscaleProvider still gets the
	// unmodified rt, so the API path stays "-" and a failed/stale resolution can
	// never break polling.
	labels := make([]string, len(resolved))
	for i, rt := range resolved {
		labels[i] = rt.Name
	}
	if !multi && cfg.Provider != "headscale" && len(resolved) == 1 && resolved[0].Name == "-" {
		if rc, rcErr := newResolverClient(resolved[0], version, logger); rcErr == nil {
			if name := resolveTailnetName(ctx, rc, time.Now(), withComponent(logger, compTSAPI)); name != "" {
				labels[0] = name
			}
		}
	}

	base := telemetryOptions(cfg, version)
	// Outbound credential/TLS rotation (#362). Built before the providers exist so
	// the very first export already reads through the reloader rather than a
	// snapshot taken at construction, and before the override hook so a test can
	// still replace the dynamic funcs.
	reloaders, err := newCredReloaders(cfg, logger)
	if err != nil {
		return nil, err
	}
	applyDynamicOTLPCredentials(&base, reloaders.otlp, base.Headers, cfg.OTLP.GrafanaCloud.InstanceID)
	if settings.telemetryOverride != nil {
		base = settings.telemetryOverride(base)
	}
	base.Logger = withComponent(logger, compTelemetry) // surfaces Emitter label-collision diagnostics
	perTN := make([]telemetry.PerTailnetOptions, len(resolved))
	for i := range resolved {
		perTN[i] = telemetry.PerTailnetOptions{
			Name:             labels[i],
			InstanceID:       instanceFor(base.InstanceID, labels[i], multi, cfg.PIIFilter.TailnetName),
			CardinalityLimit: resolved[i].CardinalityMetricLimit,
		}
	}
	ps, err := telemetry.NewProviderSet(ctx, base, perTN)
	if err != nil {
		return nil, err
	}
	checkpointFatal := make(chan error, 1)
	stores, err := stateStoresWithFatal(cfg, withComponent(logger, compCheckpoint), func(err error) {
		select {
		case checkpointFatal <- err:
		default:
		}
	})
	if err != nil {
		_ = ps.Shutdown(ctx)
		return nil, err
	}

	a := newAppShell(cfg, version, logger, ps.Process().Emitter(), ps.Process().Tracer(), ps.Shutdown, stores.Cursors.Store)
	a.lifecycle = ps.FlushLifecycle
	if base.TracingEnabled {
		a.flushTraces = ps.FlushTraces
	}
	a.pamClient = pamClient
	a.evidenceStore = stores.Evidence.Store
	a.credReload = reloaders
	a.checkpointEffective = stores.Cursors.Outcome.Kind
	a.checkpointPath = stores.Cursors.Outcome.Path
	a.checkpointReason = stores.Cursors.Outcome.Reason
	a.evidenceEffective = stores.Evidence.Outcome.Kind
	a.evidencePath = stores.Evidence.Outcome.Path
	a.evidenceReason = stores.Evidence.Outcome.Reason
	a.checkpointFatal = checkpointFatal
	a.procCard = ps.Process().Cardinality()
	if q := ps.Process().BatchQueues(); q != nil {
		a.batchQueues = append(a.batchQueues, batchQueueReport{emitter: a.procEmitter, tracker: q})
	}
	a.procExportStats = ps.Process().ExportStats
	a.delivery = ps.Delivery
	a.metricGroups = metricGroupMap()
	a.buildProcessDeps()

	// The annotation writer is built HERE, and the ordering is not arbitrary:
	//
	//   - AFTER the checkpoint store, because the persisted dedupe set lives
	//     beside it and shares its volume. Without one, every restart could
	//     republish what is still inside the collectors' overlap windows.
	//   - BEFORE any runtime, because a token that cannot write must be reported
	//     at startup rather than at the first real event, and because a collector
	//     that starts before the recorder exists emits records no rule ever sees.
	//
	// A configured-but-unwritable token is FATAL. See annotations.Start.
	if err := a.startAnnotator(ctx, cfg, version); err != nil {
		_ = ps.Shutdown(ctx)
		return nil, err
	}

	constructionComplete := false
	defer func() {
		if constructionComplete {
			return
		}
		cleanupFailedConstruction(
			ctx,
			func() {
				if a.ingressWAL != nil {
					_ = a.ingressWAL.Close()
				}
			},
			func() {
				if a.rdnsCache != nil {
					a.rdnsCache.Close()
				}
			},
			func(cleanupCtx context.Context) {
				// Every early return after the runtime loop — the per-tailnet
				// build error, both organization-roster errors and the ingress
				// WAL error — hands the caller (nil, err), so nothing can ever
				// call Close. Bound the wait: a backend stuck in its internal
				// wg.Wait must not hang a failed startup.
				closeCtx, cancel := context.WithTimeout(cleanupCtx, flowStoreCloseTimeout)
				defer cancel()
				_ = a.closeFlowStores(closeCtx)
			},
			func() {
				if a.restore != nil {
					a.restore()
				}
			},
			func() {
				// Already published the startup marker by this point, so the
				// worker goroutine and its state file need closing even though
				// construction is being abandoned.
				_ = a.annotator.Close(ctx)
			},
			ps.Shutdown,
		)
	}()

	// Build one runtime per tailnet (Tailscale), or a single Headscale runtime.
	if cfg.Provider == "headscale" {
		// Headscale API requests were dark: untraced, and absent from both the
		// api.* self-obs metrics and the status page's API panel, while the
		// equivalent Tailscale calls had all three (#371). Give it the same
		// treatment, including retries and client-side rate-limit wait time.
		hsAPIStats := NewAPIStats()
		var hsObs func(context.Context, string, int, int, time.Duration, time.Duration)
		if cfg.SelfObservability.Enabled {
			hsObs = apiObserver(a.procEmitter)
		}
		hsOpts := hsapiOptions(cfg, a.tracer)
		hsOpts.OnRequest = func(ctx context.Context, i hsapi.RequestInfo) {
			if hsObs != nil {
				hsObs(ctx, i.Endpoint, i.Status, i.Attempts, i.Duration, i.WaitDuration)
			}
			hsAPIStats.Record(tsapi.RequestInfo{
				Endpoint:     i.Endpoint,
				Status:       i.Status,
				Attempts:     i.Attempts,
				Duration:     i.Duration,
				WaitDuration: i.WaitDuration,
				Err:          i.Err,
			})
		}
		hsClient := hsapi.NewClient(hsOpts)
		cp := provider.Headscale(hsapi.NewProvider(hsClient))
		// Headscale has no tailnet fan-out: collect under the process provider's
		// emitter (no tailscale.tailnet attribute), matching v1 single-Resource output.
		// Pass nil card/exportStats (not the process provider's) so the per-runtime
		// self-obs reporters and the status-page snapshot/total do NOT double-count:
		// the headscale runtime shares the process emitter, so its self-obs
		// (export.*, series.*) is already covered exactly once by the process-level
		// reporters — aliasing them here ran a second reporter pair over identical
		// state, inflating export.* ~2x and corrupting series.active (#54). This
		// mirrors the newApp test seam and the multi-tailnet design (distinct
		// providers get their own trackers; a shared provider gets none).
		hsRuntime := a.addRuntimeConfigured(
			"headscale",
			"",
			a.annotator.Decorate("headscale", a.procEmitter),
			nil,
			nil,
			ps.Process(),
			cp,
			multi,
		)
		// addRuntimeConfigured mints its own APIStats, but the request hook above
		// had to be closed over one that existed before the client was built.
		// Swap in the one actually being written to, or the status page's API
		// panel reads an object nothing ever records into.
		hsRuntime.apiStats = hsAPIStats
	} else {
		for i, rt := range resolved {
			label := labels[i]
			tp := ps.Tailnet(label)
			// Teed so every record this tailnet's collectors emit is offered to
			// the annotation rule set. The tee forwards everything unchanged and
			// is a pass-through when the writer is off.
			emitter := a.annotator.Decorate(rt.Name, tp.Emitter())
			// Each tailnet provider reports its own queue tracker through its own
			// emitter, so tailscale.tailnet rides the saturation series.
			if q := tp.BatchQueues(); q != nil {
				a.batchQueues = append(a.batchQueues, batchQueueReport{emitter: emitter, tracker: q})
			}
			apiStats := NewAPIStats()
			cp, err := buildTailscaleProvider(rt, version, logger, tp.Tracer(), emitter, apiStats, cfg.SelfObservability.Enabled)
			if err != nil {
				// Attribute the failure to the offending tailnet so an MSP with many
				// entries knows which one to fix (e.g. a mis-mounted secret) instead of
				// a bare "no authentication configured" — #125.
				return nil, fmt.Errorf("tailnets[%d] %q: %w", i, label, err)
			}
			r := a.addRuntimeConfigured(
				rt.Name,
				label,
				emitter,
				tp.Cardinality(),
				tp.ExportStats,
				tp,
				cp,
				multi,
			)
			r.apiStats = apiStats
			// Resolved per-tailnet identity for the status page (#116) — from the
			// tailnets[] entry (rt is the ResolvedTailnet), not the top-level block.
			r.authMethod = rt.Auth.Method
			r.apiKeySet = rt.Auth.APIKey != ""
			r.oauthSecretSet = rt.Auth.OAuth.ClientSecret != ""
		}
	}

	if cfg.Tailscale.Organization != "" {
		if len(a.runtimes) == 0 || a.runtimes[0].client == nil {
			return nil, fmt.Errorf("organization roster discovery requires a Tailscale runtime")
		}
		a.organizationTailnets, err = loadOrganizationRoster(
			ctx, a.runtimes[0].client, cfg.Tailscale.Organization, a.procEmitter)
		if err != nil {
			return nil, fmt.Errorf("discover organization tailnets: %w", err)
		}
	}

	if cfg.SelfObservability.Enabled {
		a.restore = telemetry.InstallExportErrorHandler(a.procEmitter, withComponent(logger, compTelemetry))
		telemetry.EmitBuildInfo(a.procEmitter, version, runtime.Version())
	}
	if len(a.runtimes) > 0 {
		a.flowDedup = a.runtimes[0].flowDedup
		a.auditDedup = a.runtimes[0].auditDedup
	}

	if a.runtimeSetupErr != nil {
		return nil, a.runtimeSetupErr
	}
	ingressRoutes := a.buildReceivers()
	if err := a.buildIngressWAL(ingressRoutes); err != nil {
		return nil, fmt.Errorf("ingress WAL: %w", err)
	}
	if cfg.Admin.Enabled {
		a.adminSrv = a.buildAdminServer()
	}
	if cfg.PrometheusPullEnabled() {
		if g := ps.PromGatherer(); g != nil {
			a.promGatherer = g
			a.processPromGatherer = ps.Process().PromGatherer()
			a.metricsSrv = a.buildMetricsServer(a.coordinationPromGatherer())
		}
	}

	// Continuous profiling is opt-in. startProfiling also applies the runtime
	// mutex/block sampling rates needed by the /debug/pprof pull path. A failure
	// to reach Pyroscope is non-fatal: the exporter's core job is unaffected.
	// The emitter turns on the profiling.upload.* self-obs metrics (#374). The
	// health tracker records regardless — the admin status page must work on a
	// deployment that exports no self-telemetry at all — so this only controls
	// whether that state also leaves the process as metrics.
	profLogger := withComponent(logger, compProfiling)
	prof, err := startProfiling(cfg, version, profLogger, withProfilingEmitter(a.procEmitter), withProfilingCredReload(a.credReload.pyroscopeReloader()))
	if err != nil {
		profLogger.Error("pyroscope profiler failed to start", "error", err)
	}
	a.profiler = prof
	constructionComplete = true
	return a, nil
}

func cleanupFailedConstruction(
	ctx context.Context,
	closeWAL func(),
	closeRDNS func(),
	closeFlowStores func(context.Context),
	restoreTelemetry func(),
	closeAnnotator func(),
	shutdownTelemetry func(context.Context) error,
) {
	if closeWAL != nil {
		closeWAL()
	}
	if closeRDNS != nil {
		closeRDNS()
	}
	// The stores come before telemetry shutdown and after the WAL, matching the
	// Run path: a store still draining needs the emitter alive to report a close
	// error, and the WAL must stop admitting before the stores stop consuming.
	if closeFlowStores != nil {
		closeFlowStores(ctx)
	}
	if restoreTelemetry != nil {
		restoreTelemetry()
	}
	if closeAnnotator != nil {
		closeAnnotator()
	}
	if shutdownTelemetry != nil {
		_ = shutdownTelemetry(ctx)
	}
}

// buildTailscaleProvider constructs an instrumented Tailscale provider for one
// resolved tailnet: its own auth + the combined request hook (APIStats always
// records for the status page; apiObserver emits OTLP only with self-obs on).
func buildTailscaleProvider(
	rt config.ResolvedTailnet,
	version string,
	logger *slog.Logger,
	tracer trace.Tracer,
	emitter telemetry.Emitter,
	apiStats *APIStats,
	selfObs bool,
) (*provider.Provider, error) {
	tsOpts := tsapiOptionsFor(rt, version)
	tsOpts.Logger = withComponent(logger, compTSAPI)
	tsOpts.Tracer = tracer
	var obs func(context.Context, string, int, int, time.Duration, time.Duration)
	if selfObs {
		obs = apiObserver(emitter)
	}
	tsOpts.OnRequest = func(ctx context.Context, i tsapi.RequestInfo) {
		if obs != nil {
			obs(ctx, i.Endpoint, i.Status, i.Attempts, i.Duration, i.WaitDuration)
			emitAPIRateLimitUtilization(emitter, i.RateLimitUtilization)
		}
		apiStats.Record(i)
	}
	client, err := tsapi.NewClient(tsOpts)
	if err != nil {
		return nil, err
	}
	return provider.Tailscale(client), nil
}

// newAppShell builds an App with only its process-level fields set; runtimes are
// added separately via addRuntime.
func newAppShell(
	cfg *config.Config,
	version string,
	logger *slog.Logger,
	procEmitter telemetry.Emitter,
	tracer trace.Tracer,
	shutdown func(context.Context) error,
	store collector.CheckpointStore,
) *App {
	if logger == nil {
		logger = slog.Default()
	}
	a := &App{
		procStatus:    collector.NewStatusTracker(),
		cfg:           cfg,
		version:       version,
		startTime:     time.Now(),
		tracer:        tracer,
		procEmitter:   procEmitter,
		shutdown:      shutdown,
		runtimeHist:   newRuntimeHistory(runtimeHistoryLen),
		store:         store,
		evidenceStore: store,
		logger:        logger,
		readyState:    newComponentHealth(),
	}
	a.procRegistry = a.processCollectors(0)
	return a
}

// buildProcessDeps constructs the process-level shared dependencies that some
// runtimes consume at build time: the version-check fetchers, the shared
// reverse-DNS cache, and the webhook<->audit cross-dedup set. Must be called
// before addRuntime (the devices collector wants a.tsRelease; runtimes[0] wants
// the rdns cache + webhook dedup).
func (a *App) buildProcessDeps() {
	cfg := a.cfg
	if cfg.Enrichment.ReverseDNS.Enabled {
		ropts := rdnsOptions(cfg, a.checkpointPath)
		// rdns is shared infra across tailnets; its self-obs rides the process
		// provider. The status page reads Stats() directly regardless.
		if cfg.SelfObservability.Enabled {
			ropts.Emitter = a.procEmitter
		}
		a.rdnsCache = rdns.New(ropts)
	}
	a.buildGeoIP()
	// One store shared by every tailnet's audit processor and every webhook
	// route; see the field comment for why this is not per-runtime.
	a.eventStore = newEventStore(cfg)
	if cfg.Webhook.Enabled && cfg.Webhook.DedupAuditEvents && len(cfg.Webhook.Routes) == 0 {
		// Best-effort cross-SOURCE de-dup so a change reported by BOTH a webhook and
		// the audit logs is counted once (single-tailnet only; webhook requires it).
		a.webhookDedup = dedup.New(cfg.Collectors.Auditlogs.DedupCapacity)
	}
	if cfg.Webhook.Enabled && cfg.Webhook.DedupAuditEvents && len(cfg.Webhook.Routes) > 0 {
		a.webhookDedups = make(map[string]*dedup.Set, len(cfg.Webhook.Routes))
	}
	vc := cfg.VersionChecks
	ua := "tailscale2otel/" + a.version
	releaseLogger := withComponent(a.logger, compRelease)
	if vc.Self.Enabled {
		a.selfRelease = release.NewFetcher("self", release.GitHubLatestURL, ua,
			release.ParseGitHubLatest, newReleaseHTTPClient(vc.Timeout.D()),
			vc.CacheTTL.D(), releaseLogger, release.WithTracer(a.tracer))
	}
	if vc.Devices.Enabled {
		a.tsRelease = release.NewFetcher("tailscale", release.TailscalePkgsURL, ua,
			release.ParseTailscalePkgs, newReleaseHTTPClient(vc.Timeout.D()),
			vc.CacheTTL.D(), releaseLogger, release.WithTracer(a.tracer))
	}
}

// addRuntime builds and appends a per-tailnet runtime (cache, scheduler,
// processors, collectors) and returns it. emitter/card/exportStats come from
// that tailnet's provider; cp carries the capability set + client.
func (a *App) addRuntime(
	name string,
	emitter telemetry.Emitter,
	card *telemetry.CardinalityTracker,
	exportStats func() telemetry.ExportStats,
	cp *provider.Provider,
	multi bool,
) *tailnetRuntime {
	return a.addRuntimeConfigured(
		name,
		name,
		emitter,
		card,
		exportStats,
		nil,
		cp,
		multi,
	)
}

func (a *App) addRuntimeConfigured(
	configuredName string,
	name string,
	emitter telemetry.Emitter,
	card *telemetry.CardinalityTracker,
	exportStats func() telemetry.ExportStats,
	delivery *telemetry.Provider,
	cp *provider.Provider,
	multi bool,
) *tailnetRuntime {
	annotationName := configuredName
	rt := &tailnetRuntime{
		durableDecorate: func(e telemetry.Emitter) telemetry.Emitter {
			// Same tailnet label New passes to Decorate for this runtime's
			// ordinary emitter; read lazily so a later-started annotator applies.
			return a.annotator.Decorate(annotationName, e)
		},
		configuredName: configuredName,
		name:           name,
		emitter:        emitter,
		tracer:         a.tracer, // injected local seam or the shared Headscale process provider
		card:           card,
		exportStats:    exportStats,
		delivery:       delivery,
		cp:             cp,
		apiStats:       NewAPIStats(),
	}
	if delivery != nil {
		rt.tracer = delivery.Tracer()
	}
	// Retain the concrete Tailscale client for the Tailscale-only paths
	// (flowFeatureCheck, autoConfigureStreaming). It is nil under provider:
	// headscale, where those paths are gated off by the capability set.
	if tc, ok := cp.Client.(*tsapi.Client); ok {
		rt.client = tc
	}
	webhookDedup := a.webhookDedup
	if a.webhookDedups != nil {
		webhookDedup = dedup.New(a.cfg.Collectors.Auditlogs.DedupCapacity)
		a.webhookDedups[configuredName] = webhookDedup
	}
	newRuntime(rt, runtimeDeps{
		derpInventory: &a.derpInventory,
		cfg:           a.cfg,
		logger:        a.logger,
		store:         a.store,
		evidenceStore: a.evidenceStore,
		evidencePath:  a.evidencePath,
		procEmitter:   a.procEmitter,
		rdnsCache:     a.rdnsCache,
		geoDB:         a.geoDB,
		eventStore:    a.eventStore,
		webhookDedup:  webhookDedup,
		addrSet:       headscaleAddrSet(a.cfg),
		tsRelease:     a.tsRelease,
		pamClient:     a.pamClient,
		multi:         multi,
		primary:       len(a.runtimes) == 0, // the first runtime owns process-global static targets
	})
	if delivery != nil && rt.flowProc != nil {
		// Installed before producer startup; the provider alone owns drains at
		// original collection boundaries, including the explicit terminal one.
		if err := delivery.SetBeforeCollect(rt.flowProc.StageRollup); err != nil {
			// Nothing else drains this runtime's rollup on the schedule, so this
			// is a construction error, never a silent degradation.
			a.runtimeSetupErr = errors.Join(a.runtimeSetupErr,
				fmt.Errorf("tailnet %q: scheduled metric producer registration: %w", configuredName, err))
			rt.delivery = nil // Durable route validation fails closed as well.
		}
	}
	a.runtimes = append(a.runtimes, rt)
	return rt
}

// newApp is the single-runtime assembly seam the unit/integration tests drive
// with an in-memory emitter and a stub provider. The one emitter doubles as both
// the process and tailnet emitter (so a single Recorder observes everything), and
// no telemetry.Provider exists, so the cardinality/export-volume hooks are nil.
func newApp(
	cfg *config.Config,
	version string,
	logger *slog.Logger,
	emitter telemetry.Emitter,
	tracer trace.Tracer,
	shutdown func(context.Context) error,
	cp *provider.Provider,
	store collector.CheckpointStore,
	apiStats *APIStats,
) *App {
	a := newAppShell(cfg, version, logger, emitter, tracer, shutdown, store)
	a.metricGroups = metricGroupMap()
	a.buildProcessDeps()
	rt := a.addRuntimeConfigured(
		cfg.Tailscale.Tailnet,
		"",
		emitter,
		nil,
		nil,
		nil,
		cp,
		false,
	)
	rt.apiStats = apiStats
	if cfg.SelfObservability.Enabled {
		a.restore = telemetry.InstallExportErrorHandler(emitter, withComponent(a.logger, compTelemetry))
		telemetry.EmitBuildInfo(emitter, version, runtime.Version())
	}
	a.flowDedup = rt.flowDedup
	a.auditDedup = rt.auditDedup
	a.buildReceivers()
	if !cfg.IngressWAL.Enabled {
		a.ingressWAL, _ = newIngressWALCoordinator(nil, nil)
	}
	// Note: a.metricsSrv is intentionally NOT built here — this test seam has no
	// telemetry.ProviderSet, so there is no prometheus gatherer to serve. The real
	// Prometheus endpoint is wired only in New(). See New()'s cfg.Prometheus block.
	if cfg.Admin.Enabled {
		a.adminSrv = a.buildAdminServer()
	}
	return a
}

// Run preserves the historical singleton lifecycle for coordination.mode=none.
// Kubernetes mode starts only the admin server while standing by, then hands
// the normal active lifecycle to the Lease holder.
func (a *App) Run(ctx context.Context) error {
	if a.cfg.Coordination.Mode == "kubernetes" {
		return a.runCoordinated(ctx)
	}
	return a.runActive(ctx, true)
}

// runActive starts the leader-only runtime set: heartbeat, schedulers,
// receivers, WAL replay, rollup flusher and the Prometheus listener. The admin
// listener is optionally already serving the standby status page.
func (a *App) runActive(ctx context.Context, startAdmin bool) error {
	if err := a.initializeCheckpointState(); err != nil {
		return err
	}
	activeCtx, cancelActive := context.WithCancelCause(ctx)
	defer cancelActive(nil)
	ctx = activeCtx
	if a.checkpointFatal != nil {
		go func() {
			select {
			case err := <-a.checkpointFatal:
				if err != nil {
					cancelActive(err)
				}
			case <-ctx.Done():
			}
		}()
	}
	if a.restore != nil {
		defer a.restore()
	}
	// Advisory OAuth-scope preflight (#425). It compares the scopes REQUESTED in
	// config against each enabled collector's documented requirement, so it can
	// only ever warn: the server stays authoritative, and a real gap still shows
	// up at runtime as apistate.StateScopeDenied. It must never block startup —
	// a modeling bug in our scope map would otherwise take down collection.
	LogScopeWarnings(a.logger, a.capabilityMatrix(a.primaryAPIState()))
	// Rotation pollers run for the life of the process. Stopping them here rather
	// than on ctx cancellation lets Stop wait for the goroutine to exit.
	a.credReload.Start()
	defer a.credReload.Stop()
	if a.profiler != nil {
		defer func() { _ = a.profiler.Stop() }()
	}
	if a.geoUpdater != nil {
		// The GeoIP update loop owns no shared state beyond the DB it swaps, so
		// it just needs to stop before the DB is closed. ctx cancellation does
		// that; the goroutine returns on its next select.
		go a.geoUpdater.Run(ctx)
	}
	if a.geoDB != nil {
		defer a.geoDB.Close()
	}
	if a.rdnsCache != nil {
		// Drain background reverse-DNS workers on stop. This deferred Close runs
		// after Run's body returns — i.e. after the schedulers stop AND the receiver
		// goroutines are joined (receiverWG.Wait below) — so no further lookups are
		// issued once it begins (the rdns cache is also shutdown-safe on its own — #121).
		defer a.rdnsCache.Close()
	}
	// Close every tailnet's flow store on the way out. The in-memory ring has
	// nothing to release and returns nil; the persistent backend (#294) uses this
	// to stop its writer and flush what is still queued, so a clean shutdown does
	// not discard connections the emit path already accepted. Deferred here, with
	// the other resource closers, so it runs after the schedulers stop and the
	// receiver goroutines are joined — nothing is still recording by then. The
	// per-runtime closes run concurrently under one bounded stage budget.
	// Stop the annotation writer on the way out: it flushes the open rollup
	// buckets (so a shutdown does not silently discard events already recorded
	// into a bucket that has not closed yet), drains what is queued under ONE
	// write's budget, and persists the dedupe set. Deferred alongside the other
	// resource closers so nothing is still emitting by the time it runs.
	defer func() {
		if err := a.annotator.Close(context.Background()); err != nil {
			a.logger.Error("close grafana annotation writer", "error", err)
		}
	}()
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), flowStoreCloseTimeout)
		defer cancel()
		if err := a.closeFlowStores(closeCtx); err != nil {
			a.logger.Error("close flow stores", "error", err)
		}
	}()
	// Publish the active lifetime before starting the singleton listener.
	// In Kubernetes the mux is already serving, but promotion is now complete.
	if a.cfg.Aperture.Enabled {
		a.coordinationMu.Lock()
		a.apertureDone = ctx.Done()
		a.coordinationMu.Unlock()
	}
	if startAdmin && a.adminSrv != nil {
		go a.runAdmin(ctx) //nolint:gosec // G118 false positive: runAdmin's only context.Background is the bounded graceful-shutdown context
	}
	if a.metricsSrv != nil && a.cfg.Coordination.Mode != "kubernetes" {
		a.startMetrics(ctx)
	}

	// The ingress WAL's startup drain runs CONCURRENTLY with the rest of the
	// active lifecycle. It used to block right here, ahead of every collector,
	// self-obs reporter and the heartbeat, so a leader promoted onto a large
	// inherited backlog emitted nothing at all — not even tailscale2otel.up, so
	// the only signal was an Exporter-down alert firing on NoData — until the
	// drain finished. Worse, the one metric that explains a slow drain
	// (ingress_wal.pending.entries, from runIngressWALReporter below) was itself
	// gated behind the drain it describes. Only RECEIVER startup waits now, and
	// only for a bounded budget: see startIngressWAL.
	walEnabled := a.ingressWAL != nil && a.ingressWAL.wal != nil
	var (
		walCancel context.CancelFunc
		walDone   chan error
		walOpen   <-chan struct{}
	)
	if walEnabled {
		var walCtx context.Context
		walCtx, walCancel = context.WithCancel(context.Background())
		defer walCancel()
		walDone, walOpen = a.startIngressWAL(ctx, walCtx)
	}

	interval := a.cfg.OTLP.MetricInterval.D()
	if a.cfg.SelfObservability.Enabled {
		// Process-global self-obs: emitted on the process provider (no tailnet
		// Resource).
		go runHeartbeat(ctx, a.procEmitter, heartbeatInterval, func(e telemetry.Emitter) {
			rows := a.capabilityMatrix(a.primaryAPIState())
			EmitCapabilityStatus(e, rows)
			EmitScopePreflight(e, rows)
		})
		go runRuntimeReporter(ctx, a.procEmitter, interval, readRuntimeStats)
		go runProcessReporter(ctx, a.procEmitter, a.startTime, interval, readProcessCPU)
		go runConfigHealthReporter(ctx, a.cfg, a.procEmitter, interval)
		go runPIIFilterReporter(ctx, a.cfg.PIIFilter, a.procEmitter, interval)
		go runIngressWALReporter(ctx, a.procEmitter, a.ingressWAL, interval)
		// webhook cross-dedup is process-global only in single-tailnet mode — report
		// that set on the process emitter. Routed mode owns one set per runtime and
		// reports it below on that runtime's emitter. Each tailnet's own flow/audit sets are
		// reported on THAT runtime's emitter (stamping tailscale.tailnet), so in
		// multi-tailnet mode every tailnet's dedup.size/evictions are visible, not
		// just runtimes[0]'s (#60).
		allHorizons := dedupHorizons(a.cfg)
		go runDedupReporter(ctx, a.procEmitter, interval, map[string]*dedup.Set{
			"webhook_cross": a.webhookDedup,
		}, allHorizons)
		for _, rt := range a.runtimes {
			sets := map[string]*dedup.Set{
				"flow":  rt.flowDedup,
				"audit": rt.auditDedup,
			}
			if a.webhookDedups != nil {
				if webhookDedup := a.webhookDedups[a.runtimeConfiguredName(rt)]; webhookDedup != nil {
					sets["webhook_cross"] = webhookDedup
				}
			}
			go runDedupReporter(ctx, rt.emitter, interval, sets, allHorizons)
		}
		go runCardinalityReporter(ctx, a.procEmitter, a.procCard, a.metricGroups, interval)
		for _, q := range a.batchQueues {
			go runBatchQueueReporter(ctx, q.emitter, q.tracker, interval)
		}
		go runExportReporter(ctx, a.procEmitter, a.procExportStats, interval)
		// Emit enrich.cache_age at export time (grows while stale) so the staleness
		// alert can fire (#108). Only when the devices collector — the sole cache
		// refresher — is enabled; otherwise the cache never refreshes and the age is
		// not a meaningful signal (matches the old emit-only-when-devices-ran behavior).
		if a.cfg.Collectors.Devices.Enabled {
			go runEnrichCacheAgeReporter(ctx, a.runtimes, interval)
		}
		if a.checkpointEffective == "file" {
			// The effective path, not the configured one: a relocated default
			// (#336) leaves nothing at cfg.Checkpoint.FilePath to stat.
			go collector.RunCheckpointReporter(ctx, a.procEmitter, a.checkpointPath, interval)
		}
		// Per-tailnet self-obs: cardinality + export volume ride each tailnet's
		// emitter (stamps tailscale.tailnet on every signal). api.*/scrape.* are already
		// per-tailnet via each client's request hook and the runtime's scheduler.
		for _, rt := range a.runtimes {
			go runCardinalityReporter(ctx, rt.emitter, rt.card, a.metricGroups, interval)
			go runExportReporter(ctx, rt.emitter, rt.exportStats, interval)
			go runFlowStoreReporter(ctx, rt, interval)
		}
	}

	// Short-term runtime/cardinality/throughput/fleet history for the admin status
	// page's sparklines. Introspection-only (no OTLP), so it runs regardless of
	// self-observability — the status page is useful even with self-obs off.
	go runSampler(ctx, a.runtimeHist, samplerInterval, samplerSources{
		read:      readRuntimeStats,
		cardTotal: a.cardinalityTotal,
		perMetric: a.cardinalityPerMetric,
		emit:      a.emitStats,
		fleet:     a.collectorFleet,
	})

	// Version-check loops: gated on their own feature flags (independent of
	// self_observability.enabled — an operator can want update alerts with
	// broad self-obs off).
	if a.selfRelease != nil {
		go a.selfRelease.Run(ctx)
		go runUpdateCheck(ctx, a.procEmitter, a.selfRelease.Latest, a.version, interval)
	}
	if a.tsRelease != nil {
		go a.tsRelease.Run(ctx)
	}

	// Provider SetBeforeCollect hooks own active rollup drains. No independent
	// ticker can race first-cover staging or manufacture ingress samples.

	// receiverWG tracks the stream/webhook receiver goroutines so they are joined
	// AFTER the schedulers stop but BEFORE the telemetry pipeline is shut down and
	// the rdns cache is closed. Their Run(ctx) does a graceful HTTP shutdown that
	// lets in-flight (already-ACKed) requests finish emitting; without joining, a
	// record ACKed to Tailscale but still being processed at shutdown would be
	// dropped when a.shutdown() tears down the exporters first (#53, and #121's
	// "join receivers before closing rdns" criterion).
	var receiverWG sync.WaitGroup
	if a.cfg.PublicDERP.Enabled {
		store := a.evidenceStore
		if a.checkpointEffective == "kubernetes" {
			store = a.store
		}
		receiverWG.Go(func() { a.derpInventory.run(ctx, store, a.procEmitter, a.logger, interval, nil) })
	}
	// Non-nil only when the ingress WAL's startup drain failed permanently; it
	// joins the return so the process still exits non-zero, as it did when the
	// drain ran inline and returned from here directly.
	var walFatalErr error
	// Both receivers wait for waitIngressWALOpen before binding, so accepted
	// ingress is replayed ahead of new ingress in the normal case. They wait in
	// their own goroutines rather than inline, so the wait cannot delay the
	// schedulers below — the collectors have nothing to do with the WAL and must
	// keep the exporter's telemetry flowing while a backlog drains. A false
	// return means the lifecycle was canceled or the WAL failed permanently:
	// never bind, and never record a component stop for a listener that was
	// never started.
	if a.streamSrv != nil {
		receiverWG.Add(1)
		go func() {
			defer receiverWG.Done()
			if !waitIngressWALOpen(ctx, walOpen) {
				return
			}
			a.recordComponentStop(appcatalog.ComponentStream, a.streamSrv.Run(ctx))
		}()
		if a.hasAutoConfigureStreaming() {
			// Off the hot path: registering the sink makes a network call to
			// Tailscale, which must not block the scheduler/other receivers from
			// starting. Bounded so a hung endpoint can't linger past shutdown.
			// Tailscale-only: Headscale has no log-stream API. Gated on the same
			// signal as the listener it advertises — registering a sink we are
			// not yet listening on just tells Tailscale to push into a closed
			// port.
			go func() {
				if !waitIngressWALOpen(ctx, walOpen) {
					return
				}
				cctx, cancel := context.WithTimeout(ctx, autoConfigureTimeout)
				defer cancel()
				a.autoConfigureStreaming(cctx)
			}()
		}
	}
	if a.webhookSrv != nil {
		receiverWG.Add(1)
		go func() {
			defer receiverWG.Done()
			if !waitIngressWALOpen(ctx, walOpen) {
				return
			}
			a.recordComponentStop(appcatalog.ComponentWebhook, a.webhookSrv.Run(ctx))
		}()
	}
	// The process scheduler and each tailnet drive separate registries. Aggregate their
	// exit errors (each returns ctx.Err() on clean stop).
	done := make(chan error, len(a.runtimes)+1)
	scheduled := len(a.runtimes)
	if a.procRegistry != nil && len(a.procRegistry.Entries()) > 0 {
		scheduled++
		go func() { done <- a.runProcessCollectors(ctx, a.procRegistry) }()
	}
	for _, rt := range a.runtimes {
		go func(rt *tailnetRuntime) { done <- rt.sched.Run(ctx, rt.registry) }(rt)
	}

	<-ctx.Done()
	// Join admitted Aperture accounting before flushing the process emitter.
	a.coordinationMu.Lock()
	a.apertureDone = nil
	a.coordinationMu.Unlock()
	// client-go cancels the leader callback context before invoking
	// OnStoppedLeading. Emit the stepped-down transition here, while the OTLP
	// pipeline is still alive, rather than after its final flush.
	a.markCoordinationSteppedDown()
	var schedErr error
	for range scheduled {
		schedErr = errors.Join(schedErr, <-done)
	}
	// The scheduler returns the operator-controlled context's error on stop
	// (SIGINT/SIGTERM cancel it, a deadline expires it); collector failures are
	// isolated and logged, never returned. So any context error here is the
	// normal, clean shutdown signal — not something to report.
	if errors.Is(schedErr, context.Canceled) || errors.Is(schedErr, context.DeadlineExceeded) {
		schedErr = nil
	}

	// Join the receiver goroutines: their graceful HTTP shutdown (triggered by the
	// same ctx cancellation) lets already-ACKed, in-flight requests finish emitting
	// to the processors before we tear anything down. Without this, those records
	// would be lost when a.shutdown() stops the exporters (#53).
	receiverWG.Wait()

	if walEnabled {
		// No receiver can append after the join above. Stop the live worker first
		// so a canceled export attempt releases replay serialization, then perform
		// one bounded final drain over the complete accepted backlog.
		walCancel()
		if err := <-walDone; err != nil {
			a.logger.Warn("ingress WAL worker stopped with a bounded failure")
		}
		// Set only when the STARTUP drain failed permanently, in which case the
		// receivers never opened and there is nothing to drain here.
		walFatalErr = a.walStartupFatal
		if walFatalErr == nil {
			drainCtx, cancel := context.WithTimeout(context.Background(), ingressWALDrainTimeout)
			reason := telemetry.FlushShutdown
			if a.currentCoordination().State == coordination.StateSteppedDown {
				reason = telemetry.FlushLeadershipLost
			}
			if err := a.flushMetricLifecycle(drainCtx, reason); err != nil {
				a.logger.Warn("terminal metric delivery incomplete; pending originals remain for restart")
			}
			if err := a.ingressWAL.Drain(drainCtx); err != nil {
				a.logger.Warn("ingress WAL final drain incomplete; pending entries remain for restart")
			}
			cancel()
		}
	}

	// Drain each runtime's buffered flow rollup so the final interval's accumulated
	// counts are exported before the telemetry pipeline shuts down. The schedulers
	// AND receivers have stopped (so no connections are still being processed) and
	// this is a no-op in "all" mode (nil accumulator).
	// FlushRollup stays sequential: it is synchronous in-memory work with no context or I/O.
	for _, rt := range a.runtimes {
		if rt.delivery == nil {
			rt.flowProc.FlushRollup(rt.emitter)
		}
	}
	checkpointErr := a.flushCheckpointStores()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), telemetryFlushTimeout)
	shutdownErr := a.shutdown(shutdownCtx)
	cancel()
	var closeErr error
	if a.ingressWAL != nil {
		closeErr = a.ingressWAL.Close()
	}
	var checkpointFatalErr error
	if cause := context.Cause(ctx); errors.Is(cause, collector.ErrKubernetesCheckpointWriteUncertain) {
		checkpointFatalErr = cause
	}
	return errors.Join(schedErr, walFatalErr, shutdownErr, closeErr, checkpointErr, checkpointFatalErr)
}

// Close flushes and tears down everything New() built, for a caller that
// drives collection directly via RunOnce and never calls Run() — RunOnce's
// only other caller, -preflight/-once (issue #311), needs New()'s telemetry
// pipeline actually flushed (a real -once/-preflight-export export sitting in
// an unflushed OTEL SDK batch would otherwise be lost when the process exits
// right after), and the rdns cache/profiler/ingress WAL New() may have opened
// released, without any of Run()'s schedulers, receivers, or background
// self-obs reporters ever having started. Mirrors the relevant tail of Run's
// own teardown. Safe to call at most once; ctx bounds the flush.
func (a *App) Close(ctx context.Context) error {
	// Give spans already queued by RunOnce a chance to reach the backend
	// while the durability work uses the same caller deadline. Keep the
	// tracer open for spans produced during cleanup.
	var traceFlushed chan error
	if a.flushTraces != nil {
		traceFlushed = make(chan error, 1)
		go func() { traceFlushed <- a.flushTraces(ctx) }()
	}
	for _, rt := range a.runtimes {
		if rt != nil && rt.flowProc != nil && rt.delivery == nil {
			rt.flowProc.FlushRollup(rt.emitter)
		}
	}
	lifecycleErr := a.flushMetricLifecycle(ctx, telemetry.FlushShutdown)
	if a.ingressWAL != nil {
		lifecycleErr = errors.Join(lifecycleErr, a.ingressWAL.Drain(ctx))
	}
	// Close is also the supported lifecycle path for callers that use New plus
	// RunOnce instead of Run. Those callers never reach Run's deferred resource
	// cleanup, so close every per-tailnet flow store here after the final
	// processor flush and before the telemetry pipeline is torn down.
	flowStoreErr := a.closeFlowStores(ctx)
	checkpointErr := a.flushCheckpointStores()
	var closeErr error
	if a.ingressWAL != nil {
		closeErr = a.ingressWAL.Close()
	}
	if a.rdnsCache != nil {
		a.rdnsCache.Close()
	}
	if a.geoDB != nil {
		a.geoDB.Close()
	}
	if a.profiler != nil {
		_ = a.profiler.Stop()
	}
	if a.restore != nil {
		a.restore()
	}
	shutdownErr := a.shutdown(ctx)
	if traceFlushed != nil {
		shutdownErr = errors.Join(shutdownErr, <-traceFlushed)
	}
	return errors.Join(lifecycleErr, shutdownErr, closeErr, flowStoreErr, checkpointErr)
}

func (a *App) flushMetricLifecycle(ctx context.Context, reason telemetry.FlushReason) error {
	if a.lifecycle != nil {
		return a.lifecycle(ctx, reason)
	}
	// Construction seams may own providers directly rather than a ProviderSet.
	seen := make(map[*telemetry.Provider]bool)
	var providers []*telemetry.Provider
	for _, rt := range a.runtimes {
		if rt.delivery != nil && !seen[rt.delivery] {
			seen[rt.delivery] = true
			providers = append(providers, rt.delivery)
		}
	}
	errs := make([]error, len(providers))
	var wg sync.WaitGroup
	for i, p := range providers {
		wg.Add(1)
		go func() { defer wg.Done(); errs[i] = p.FlushLifecycle(ctx, reason) }()
	}
	wg.Wait()
	return errors.Join(errs...)
}

// flushCheckpointStores makes shutdown a synchronous durability boundary even
// when ordinary checkpoint mutations are debounced. Cursor and evidence stores
// may share one fileStore; a second Flush is then a cheap clean no-op.
func (a *App) flushCheckpointStores() error {
	var err error
	for _, store := range []collector.CheckpointStore{a.store, a.evidenceStore} {
		if flusher, ok := store.(collector.CheckpointFlusher); ok {
			err = errors.Join(err, flusher.Flush())
		}
	}
	return err
}

// autoConfigureStreaming registers this receiver as a Splunk-HEC log-streaming
// sink for both log types via the Tailscale API. It is gated by
// streaming.auto_configure (off by default) and best-effort: a failure is logged
// and does not stop startup. It is only ever called when streaming is enabled and
// public_url is set (enforced by config validation).
func (a *App) autoConfigureStreaming(ctx context.Context) {
	type route struct {
		rt         *tailnetRuntime
		url, token string
	}
	routes := []route{{rt: a.runtimes[0], url: a.cfg.Streaming.PublicURL, token: a.cfg.Streaming.Token.Reveal()}}
	if len(a.cfg.Streaming.Routes) > 0 {
		routes = routes[:0]
		for _, configured := range a.cfg.Streaming.Routes {
			if !configured.AutoConfigure {
				continue
			}
			if rt := a.runtimeFor(configured.Tailnet); rt != nil {
				routes = append(routes, route{rt: rt, url: configured.PublicURL, token: configured.Token.Reveal()})
			}
		}
	}
	for _, route := range routes {
		if route.rt == nil || route.rt.cp.Kind != provider.KindTailscale || route.rt.client == nil {
			continue
		}
		sink := tsapi.LogStreamConfig{DestinationType: "splunk", URL: route.url, Token: route.token}
		for _, logType := range []string{"network", "configuration"} {
			if err := route.rt.client.ConfigureLogStream(ctx, logType, sink); err != nil {
				a.logger.Error("streaming auto_configure failed", "tailnet", a.runtimeName(route.rt), "log_type", logType, "error", err)
				a.componentError(appcatalog.ComponentAutoConfigure)
				continue
			}
			a.logger.Info("streaming auto_configure registered sink", "tailnet", a.runtimeName(route.rt), "log_type", logType)
		}
	}
}

func (a *App) hasAutoConfigureStreaming() bool {
	if len(a.cfg.Streaming.Routes) == 0 {
		return a.cfg.Streaming.AutoConfigure && a.runtimes[0].cp.Kind == provider.KindTailscale && a.runtimes[0].client != nil
	}
	for _, route := range a.cfg.Streaming.Routes {
		if route.AutoConfigure {
			return true
		}
	}
	return false
}

// newReleaseHTTPClient builds the http.Client used by the external release
// fetchers (plain, no Tailscale auth — these are public endpoints).
func newReleaseHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

// checkpointStore builds the configured checkpoint store. For store: file it
// ensures the parent directory exists and is writable; if it is not (e.g. a
// read-only root filesystem with no mounted volume, or a local run without
// access to /var/lib), it logs a WARN and falls back to the in-memory store so
// the exporter still runs (window collectors just cold-start from
// initial_lookback after a restart) instead of erroring on every checkpoint write.
// It returns the effective store kind ("file"|"memory") alongside the store, so
// the status page and the checkpoint reporter reflect what is actually in use
// rather than the raw config value (#69). A corrupt/unreadable checkpoint file is
// non-fatal: it is renamed aside and the store starts empty (a cold start),
// instead of crash-looping startup.
func checkpointStore(cfg *config.Config, logger *slog.Logger) (collector.CheckpointStore, checkpointOutcome, error) {
	return checkpointStoreWithFatal(cfg, logger, nil)
}

func checkpointStoreWithFatal(cfg *config.Config, logger *slog.Logger, fatalWrite func(error)) (collector.CheckpointStore, checkpointOutcome, error) {
	return checkpointStoreWithDefaultAndFatal(cfg, logger, config.LegacyCheckpointPath, fatalWrite)
}

// checkpointOutcome is what the store ACTUALLY resolved to, which can differ
// from the configured values in three ways: a degrade to memory, a relocation
// to the platform state path, or a corrupt file renamed aside. The status page
// and /api/status.json report these rather than the raw config (#69, #336).
type checkpointOutcome struct {
	Kind   string // "file" | "memory"
	Path   string // empty for the memory store
	Reason string // why the effective values differ from the config; empty when they do not
}

type resolvedStateStore struct {
	Store   collector.CheckpointStore
	Outcome checkpointOutcome
}

type resolvedStateStores struct {
	Cursors  resolvedStateStore
	Evidence resolvedStateStore
}

// stateStores resolves the two durability classes without creating two
// independent fileStore snapshots over one path. When both classes are file
// backed they share the same store, preserving existing mixed checkpoint files
// and ensuring a write from one class cannot clobber keys written by the other.
func stateStores(cfg *config.Config, logger *slog.Logger) (resolvedStateStores, error) {
	return stateStoresWithFatal(cfg, logger, nil)
}

func stateStoresWithFatal(cfg *config.Config, logger *slog.Logger, fatalWrite func(error)) (resolvedStateStores, error) {
	cursorStore, cursorOutcome, err := checkpointStoreWithFatal(cfg, logger, fatalWrite)
	if err != nil {
		return resolvedStateStores{}, err
	}
	cursors := resolvedStateStore{Store: cursorStore, Outcome: cursorOutcome}

	evidenceKind := cfg.Checkpoint.EvidenceStore
	if evidenceKind == "" {
		evidenceKind = "file"
	}
	if evidenceKind == cfg.Checkpoint.Store || (cfg.Checkpoint.Store == "" && evidenceKind == "memory") {
		evidence := cursors
		evidence.Outcome = semanticEvidenceOutcome(evidence.Outcome, evidenceKind, cfg.Checkpoint.FilePath, logger)
		return resolvedStateStores{Cursors: cursors, Evidence: evidence}, nil
	}
	if evidenceKind == "memory" {
		return resolvedStateStores{
			Cursors: cursors,
			Evidence: resolvedStateStore{
				Store:   collector.NewMemoryStore(),
				Outcome: checkpointOutcome{Kind: "memory"},
			},
		}, nil
	}

	evidenceCfg := *cfg
	evidenceCfg.Checkpoint = cfg.Checkpoint
	evidenceCfg.Checkpoint.Store = "file"
	evidenceStore, evidenceOutcome, err := checkpointStoreWithFatal(&evidenceCfg, logger, fatalWrite)
	if err != nil {
		return resolvedStateStores{}, err
	}
	return resolvedStateStores{
		Cursors: cursors,
		Evidence: resolvedStateStore{
			Store:   evidenceStore,
			Outcome: semanticEvidenceOutcome(evidenceOutcome, evidenceKind, cfg.Checkpoint.FilePath, logger),
		},
	}, nil
}

func semanticEvidenceOutcome(
	out checkpointOutcome, configuredKind, configuredPath string, logger *slog.Logger,
) checkpointOutcome {
	if configuredKind != "file" || out.Kind != "memory" {
		return out
	}
	reason := out.Reason
	if reason == "" {
		reason = "the configured evidence file store was unavailable"
	}
	out.Reason = "semantic evidence is not durable: " + reason
	if logger != nil {
		logger.Warn("checkpoint.evidence_store=file could not become durable; ACL revision provenance will reset on restart. Mount checkpoint.file_path on a persistent writable volume or fix its permissions.",
			"file_path", configuredPath, "reason", reason)
	}
	return out
}

// checkpointStoreWithDefault is checkpointStore with the "what counts as the
// default path" seam exposed, so the relocation below can be tested without
// depending on whether the test process can write to /var/lib.
//
// The relocation (#336): the default path is right for the container image,
// which pre-seeds /var/lib/tailscale2otel for uid 65532, and for the Helm
// chart, which sets it explicitly and mounts a volume. It is wrong for a native
// run — Linux non-root cannot create it, and macOS and Windows have no /var/lib
// at all, though releases ship binaries for both. Those runs used to degrade
// silently to in-memory checkpoints and cold-start from initial_lookback on
// every restart.
//
// So when the path is UNTOUCHED BY THE OPERATOR and unwritable, fall back to
// the platform state directory before falling back to memory. Two boundaries
// keep this honest:
//
//   - An explicitly configured path is NEVER relocated. Naming a path is a
//     decision, and it is usually a mounted volume that is briefly absent;
//     writing checkpoints somewhere else would hide that misconfiguration and
//     split state across two locations. Those keep the WARN-and-degrade.
//   - Nothing is ever MOVED. If the default path is usable it is used, so an
//     existing checkpoint can never be stranded by this. The relocation only
//     ever happens where there was no readable checkpoint to begin with.
func checkpointStoreWithDefault(
	cfg *config.Config, logger *slog.Logger, defaultPath string,
) (collector.CheckpointStore, checkpointOutcome, error) {
	return checkpointStoreWithDefaultAndFatal(cfg, logger, defaultPath, nil)
}

func checkpointStoreWithDefaultAndFatal(
	cfg *config.Config, logger *slog.Logger, defaultPath string, fatalWrite func(error),
) (collector.CheckpointStore, checkpointOutcome, error) {
	if cfg.Checkpoint.Store == "kubernetes" {
		client, err := coordination.NewKubernetesCheckpointClient(cfg.Coordination.Namespace, cfg.Coordination.LeaseName)
		if err != nil {
			return nil, checkpointOutcome{}, fmt.Errorf("build Kubernetes checkpoint client: %w", err)
		}
		store, err := collector.NewKubernetesCheckpointStore(context.Background(), client,
			collector.WithKubernetesCheckpointWriteDebounce(cfg.Checkpoint.WriteDebounce.D()),
			collector.WithKubernetesCheckpointFatalWrite(fatalWrite))
		if err != nil {
			return nil, checkpointOutcome{}, err
		}
		return store, checkpointOutcome{Kind: "kubernetes"}, nil
	}
	if cfg.Checkpoint.Store != "file" || cfg.Checkpoint.FilePath == "" {
		return collector.NewMemoryStore(), checkpointOutcome{Kind: "memory"}, nil
	}
	path, reason := cfg.Checkpoint.FilePath, ""
	if err := ensureWritableDir(filepath.Dir(path)); err != nil {
		relocated := false
		if path == defaultPath {
			if alt := config.DefaultCheckpointPath(); alt != "" && alt != path {
				if altErr := ensureWritableDir(filepath.Dir(alt)); altErr == nil {
					reason = fmt.Sprintf(
						"default checkpoint path %s is not writable; using the platform state path instead", path)
					logger.Info("checkpoint path relocated to the platform state directory "+
						"(the default is container-oriented and a native run usually cannot write it). "+
						"Set checkpoint.file_path explicitly to choose your own.",
						"configured_path", path, "effective_path", alt, "error", err)
					path = alt
					relocated = true
				}
			}
		}
		if !relocated {
			logger.Warn("checkpoint.store=file but the path is not writable; falling back to in-memory checkpoints "+
				"(window cursors will not survive a restart). Mount a writable volume at the directory, or set checkpoint.store=memory to silence this.",
				"file_path", cfg.Checkpoint.FilePath, "error", err)
			return collector.NewMemoryStore(), checkpointOutcome{
				Kind:   "memory",
				Reason: fmt.Sprintf("checkpoint path %s is not writable", cfg.Checkpoint.FilePath),
			}, nil
		}
	}
	storeOpts := []collector.FileStoreOption{
		collector.WithWriteDebounce(cfg.Checkpoint.WriteDebounce.D()),
	}
	store, err := collector.NewFileStore(path, storeOpts...)
	if errors.Is(err, collector.ErrCorruptCheckpoint) || errors.Is(err, safefile.ErrTooLarge) {
		// Window cursors are disposable; retain the rejected file for diagnosis and
		// cold-start rather than repeatedly failing startup.
		suffix, problem := ".corrupt", "is corrupt"
		if errors.Is(err, safefile.ErrTooLarge) {
			suffix, problem = ".oversize", "exceeded the read limit"
		}
		aside := path + suffix
		if renameErr := os.Rename(path, aside); renameErr != nil {
			logger.Warn("checkpoint file "+problem+" and could not be renamed aside; falling back to in-memory checkpoints",
				"file_path", path, "error", err, "rename_error", renameErr)
			return collector.NewMemoryStore(), checkpointOutcome{Kind: "memory", Reason: fmt.Sprintf("checkpoint file %s %s and could not be renamed aside", path, problem)}, nil
		}
		logger.Warn("checkpoint file "+problem+"; renamed it aside and started from an empty checkpoint (window collectors cold-start from initial_lookback)",
			"file_path", path, "moved_to", aside, "error", err)
		reason = fmt.Sprintf("checkpoint file %s; renamed aside to %s and cold-started", problem, aside)
		store, err = collector.NewFileStore(path, storeOpts...)
	}

	if err != nil {
		return nil, checkpointOutcome{}, err
	}
	return store, checkpointOutcome{Kind: "file", Path: path, Reason: reason}, nil
}

// ensureWritableDir creates dir (and parents) if needed and verifies it is
// writable by creating and removing a probe file, so an unwritable path is
// detected once at startup rather than on every checkpoint write.
func ensureWritableDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	probe, err := os.CreateTemp(dir, ".checkpoint-probe-*")
	if err != nil {
		return err
	}
	name := probe.Name()
	_ = probe.Close()
	return os.Remove(name)
}

// Local peer status and gateway snapshots are shared across configured tailnets.
func (a *App) processCollectors(interval time.Duration) *collector.Registry {
	registry := collector.NewRegistry()
	if a.cfg == nil {
		return registry
	}
	if a.cfg.Aperture.MetricsURL != "" {
		registry.Register(aperturemetrics.New(a.cfg.Aperture.MetricsURL, a.cfg.Aperture.Models), interval)
	}
	if a.cfg.Aperture.QuotasURL != "" {
		registry.Register(aperturequota.New(a.cfg.Aperture.QuotasURL), interval)
	}
	if a.cfg.Collectors.PeerStatus.Enabled {
		registry.Register(peerstatus.New(a.cfg.Collectors.PeerStatus.Socket), interval)
	}
	return registry
}

func (a *App) runProcessCollectors(ctx context.Context, registry *collector.Registry) error {
	return collector.NewScheduler(a.procEmitter, collector.NewMemoryStore(),
		collector.WithLogger(withComponent(a.logger, compCollector)),
		collector.WithStatusTracker(a.procStatus),
		collector.WithSelfObs(a.cfg.SelfObservability.Enabled),
		collector.WithTracer(a.tracer),
		collector.WithStaggerWindow(a.cfg.Scheduler.InitialStaggerWindow.D()),
	).Run(ctx, registry)
}
