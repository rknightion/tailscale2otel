package app

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/config"
	"github.com/rknightion/tailscale2otel/v6/internal/enrich"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

// TestInstanceID_PIIFilter covers the three cases for the hostname-redaction
// logic in instanceID:
//  1. Explicit InstanceID always wins regardless of PII filter settings.
//  2. Hostnames PII category enabled (true) → bare hostname returned unchanged.
//  3. Hostnames PII category disabled (false) → a stable 12-char lowercase hex
//     digest is returned instead of the hostname (non-reversible, deterministic).
func TestInstanceID_PIIFilter(t *testing.T) {
	host, _ := os.Hostname()

	t.Run("explicit_id_wins", func(t *testing.T) {
		cfg := config.Default()
		cfg.SelfObservability.InstanceID = "explicit-id"
		cfg.PIIFilter.Hostnames = false // even with redaction on, explicit wins
		if got := instanceID(cfg); got != "explicit-id" {
			t.Fatalf("explicit InstanceID = %q, want explicit-id", got)
		}
	})

	t.Run("hostnames_enabled_returns_hostname", func(t *testing.T) {
		cfg := config.Default()
		cfg.SelfObservability.InstanceID = ""
		cfg.PIIFilter.Hostnames = true
		if got := instanceID(cfg); got != host {
			t.Fatalf("hostnames enabled: instanceID = %q, want hostname %q", got, host)
		}
	})

	t.Run("hostnames_disabled_returns_hash", func(t *testing.T) {
		cfg := config.Default()
		cfg.SelfObservability.InstanceID = ""
		cfg.PIIFilter.Hostnames = false
		got := instanceID(cfg)
		// Must be 12 lowercase hex chars (not the raw hostname).
		if len(got) != 12 {
			t.Fatalf("hashed ID length = %d, want 12; got %q", len(got), got)
		}
		for _, c := range got {
			if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
				t.Fatalf("hashed ID %q contains non-hex char %q", got, c)
			}
		}
		if got == host {
			t.Fatalf("hashed ID %q must not equal the raw hostname %q", got, host)
		}
		// Must be deterministic.
		if got2 := instanceID(cfg); got2 != got {
			t.Fatalf("instanceID not deterministic: first=%q second=%q", got, got2)
		}
	})
}

func TestInstanceID_ExplicitOverridesHostname(t *testing.T) {
	cfg := config.Default()
	cfg.SelfObservability.InstanceID = "inst-explicit"
	if got := instanceID(cfg); got != "inst-explicit" {
		t.Fatalf("instanceID = %q, want inst-explicit", got)
	}
}

func TestInstanceID_FallsBackToHostname(t *testing.T) {
	cfg := config.Default()
	cfg.SelfObservability.InstanceID = ""
	host, _ := os.Hostname()
	if got := instanceID(cfg); got != host {
		t.Fatalf("instanceID = %q, want hostname %q", got, host)
	}
}

func TestTelemetryOptions_InstanceIDWired(t *testing.T) {
	cfg := config.Default()
	cfg.SelfObservability.InstanceID = "inst-99"
	if got := telemetryOptions(cfg, "v1").InstanceID; got != "inst-99" {
		t.Fatalf("telemetryOptions InstanceID = %q, want inst-99", got)
	}
}

func TestTelemetryOptions_CardinalityCapsWired(t *testing.T) {
	cfg := config.Default()
	cfg.Cardinality.MetricLimit = 4242
	cfg.Cardinality.LabelValueSampleCap = 37
	opts := telemetryOptions(cfg, "v1")
	if opts.CardinalityLimit != 4242 {
		t.Errorf("CardinalityLimit = %d, want 4242", opts.CardinalityLimit)
	}
	if opts.CardinalityLabelValueCap != 37 {
		t.Errorf("CardinalityLabelValueCap = %d, want 37", opts.CardinalityLabelValueCap)
	}
}

func TestTelemetryOptions_MetricExportBatchSizeWired(t *testing.T) {
	cfg := config.Default()
	cfg.OTLP.MetricExportBatchSize = 4321
	if got := telemetryOptions(cfg, "v1").MetricExportBatchSize; got != 4321 {
		t.Fatalf("MetricExportBatchSize = %d, want 4321", got)
	}
}

func TestTelemetryOptions_Wave3DeliveryControlsWired(t *testing.T) {
	cfg := config.Default()
	cfg.OTLP.MetricTemporality = "delta"
	cfg.OTLP.OutageSummaryInterval = config.Duration(2 * time.Minute)

	opts := telemetryOptions(cfg, "v1")
	if got := opts.MetricTemporality; got != "delta" {
		t.Fatalf("MetricTemporality = %q, want delta", got)
	}
	if got := opts.OutageSummaryInterval; got != 2*time.Minute {
		t.Fatalf("OutageSummaryInterval = %v, want 2m", got)
	}
}

func TestTelemetryOptions_DeliveryModeDispositions(t *testing.T) {
	t.Run("prometheus disables inherited OTLP and enables pull", func(t *testing.T) {
		cfg := config.Default()
		cfg.Delivery.Mode = "prometheus"
		opts := telemetryOptions(cfg, "v1")
		if !opts.PrometheusEnabled {
			t.Fatal("PrometheusEnabled = false, want true for delivery.mode=prometheus")
		}
		for _, signal := range []struct {
			name     string
			override *telemetry.SignalOverride
		}{
			{"metrics", opts.Signals.Metrics},
			{"logs", opts.Signals.Logs},
			{"traces", opts.Signals.Traces},
		} {
			if signal.override == nil || signal.override.Enabled == nil || *signal.override.Enabled {
				t.Errorf("%s OTLP disposition = %+v, want disabled override", signal.name, signal.override)
			}
		}
	})

	t.Run("dual preserves inherited OTLP and enables pull", func(t *testing.T) {
		cfg := config.Default()
		cfg.Delivery.Mode = "dual"
		opts := telemetryOptions(cfg, "v1")
		if !opts.PrometheusEnabled {
			t.Fatal("PrometheusEnabled = false, want true for delivery.mode=dual")
		}
		if opts.Signals.Metrics != nil || opts.Signals.Logs != nil || opts.Signals.Traces != nil {
			t.Errorf("dual signal overrides = %+v, want inherited OTLP", opts.Signals)
		}
	})
}

func TestTelemetryOptions_PrometheusOnlyDoesNotAttemptOTLP(t *testing.T) {
	var otlpRequests atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		otlpRequests.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.Delivery.Mode = "prometheus"
	cfg.OTLP.Endpoint = srv.URL
	cfg.Tracing.Enabled = true
	p, err := telemetry.NewProvider(context.Background(), telemetryOptions(cfg, "v1"))
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.Emitter().Counter("tailscale.test.counter", "1", "test", 1, nil)
	p.Emitter().LogEvent(telemetry.Event{Name: "tailscale.test.log", Body: "test"})
	_, span := p.Tracer().Start(context.Background(), "test")
	span.End()
	if err := p.ForceFlush(context.Background()); err != nil {
		t.Fatalf("ForceFlush: %v", err)
	}
	if g := p.PromGatherer(); g == nil {
		t.Fatal("PromGatherer = nil, want a pull reader in prometheus delivery mode")
	} else if _, err := g.Gather(); err != nil {
		t.Fatalf("PromGatherer.Gather: %v", err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if got := otlpRequests.Load(); got != 0 {
		t.Errorf("OTLP requests = %d, want 0 in delivery.mode=prometheus", got)
	}
}

func TestTelemetryOptions_GrafanaCloudBasicAuth(t *testing.T) {
	cfg := config.Default()
	cfg.OTLP.Protocol = "http"
	cfg.OTLP.GrafanaCloud.InstanceID = "12345"
	cfg.OTLP.GrafanaCloud.Token = "secrettoken"

	opts := telemetryOptions(cfg, "v1.2.3")

	if opts.Protocol != "http" {
		t.Fatalf("protocol = %q, want http", opts.Protocol)
	}
	if opts.ServiceVersion != "v1.2.3" {
		t.Fatalf("version = %q, want v1.2.3", opts.ServiceVersion)
	}
	want := "Basic " + base64.StdEncoding.EncodeToString([]byte("12345:secrettoken"))
	if got := opts.Headers["Authorization"]; got != want {
		t.Fatalf("auth header = %q, want %q", got, want)
	}
}

func TestTsapiOptions_APIKey(t *testing.T) {
	cfg := config.Default()
	cfg.Tailscale.Tailnet = "example.com"
	cfg.Tailscale.Auth.Method = "apikey"
	cfg.Tailscale.Auth.APIKey = "tskey-api-xxx"

	o := tsapiOptions(cfg, "1.2.3")
	if o.Tailnet != "example.com" || o.APIKey != "tskey-api-xxx" {
		t.Fatalf("options = %+v", o)
	}
	if o.OAuthClientID != "" {
		t.Fatal("oauth client id should be empty for apikey method")
	}
	if o.UserAgent != "tailscale2otel/1.2.3" {
		t.Fatalf("UserAgent = %q, want tailscale2otel/1.2.3 (#66)", o.UserAgent)
	}
}

func TestTsapiOptions_OAuth(t *testing.T) {
	cfg := config.Default()
	cfg.Tailscale.Auth.Method = "oauth"
	cfg.Tailscale.Auth.OAuth.ClientID = "cid"
	cfg.Tailscale.Auth.OAuth.ClientSecret = "csec"

	o := tsapiOptions(cfg, "1.2.3")
	if o.OAuthClientID != "cid" || o.OAuthClientSecret != "csec" {
		t.Fatalf("options = %+v", o)
	}
	if o.APIKey != "" {
		t.Fatal("apikey should be empty for oauth method")
	}
}

func TestNodeMetricsOptions_AuthAndTLS(t *testing.T) {
	nm := config.NodeMetricsConfig{
		Targets: []config.NodeMetricsTarget{{
			URL:             "https://n:5252/metrics",
			BearerToken:     "tok",
			BearerTokenFile: "/f",
			Headers:         map[string]config.Secret{"X-Scope-OrgID": "1"},
			TLS: &config.NodeMetricsTargetTLS{
				InsecureSkipVerify: true, CAFile: "/ca", CertFile: "/c", KeyFile: "/k", ServerName: "n",
			},
		}},
	}
	tg := nodeMetricsOptions(nm, nil, nil, enrich.DefaultAddrSet(), nil, nil).Targets[0]
	if tg.BearerToken != "tok" || tg.BearerTokenFile != "/f" {
		t.Errorf("bearer = %q/%q", tg.BearerToken, tg.BearerTokenFile)
	}
	if tg.Headers["X-Scope-OrgID"] != "1" {
		t.Errorf("headers = %v", tg.Headers)
	}
	if tg.TLS == nil || !tg.TLS.InsecureSkipVerify || tg.TLS.CAFile != "/ca" ||
		tg.TLS.CertFile != "/c" || tg.TLS.KeyFile != "/k" || tg.TLS.ServerName != "n" {
		t.Errorf("tls = %+v", tg.TLS)
	}
}

func TestNodeMetricsOptions_DiscoveryWired(t *testing.T) {
	nm := config.Default().Collectors.NodeMetrics
	nm.Discovery.Enabled = true
	nm.Discovery.Interval = config.Duration(2 * time.Minute)

	opts := nodeMetricsOptions(nm, &fakeDevicesAPI{}, nil, enrich.DefaultAddrSet(), nil, nil)
	if opts.Discoverer == nil {
		t.Fatal("Discoverer = nil, want a discoverer when discovery is enabled")
	}
	if opts.DiscoveryInterval != 2*time.Minute {
		t.Fatalf("DiscoveryInterval = %v, want 2m", opts.DiscoveryInterval)
	}

	nm.Discovery.Enabled = false
	if got := nodeMetricsOptions(nm, &fakeDevicesAPI{}, nil, enrich.DefaultAddrSet(), nil, nil); got.Discoverer != nil {
		t.Fatal("Discoverer != nil, want nil when discovery is disabled")
	}
}

func TestHeadscaleAddrSetUsesConfiguredPrefixes(t *testing.T) {
	cfg := config.Default()
	cfg.Provider = "headscale"
	cfg.Headscale.IPPrefixes = []string{"10.100.0.0/16", "fd00:dead:beef::/48"}
	set := headscaleAddrSet(cfg)
	for _, raw := range []string{"10.100.0.5", "fd00:dead:beef::1"} {
		if addr := netip.MustParseAddr(raw); !set.Contains(addr) {
			t.Errorf("configured set does not contain %s", addr)
		}
	}
	if addr := netip.MustParseAddr("100.64.0.1"); set.Contains(addr) {
		t.Errorf("configured set unexpectedly retained default address %s", addr)
	}
}

func TestFlowOptions_ExternalDetailPrivacy(t *testing.T) {
	for _, externalIPs := range []bool{false, true} {
		cfg := config.Default()
		cfg.PIIFilter.ExternalIPs = externalIPs
		if got := flowOptions(cfg).HideExternalDetail; got != !externalIPs {
			t.Errorf("external_ips=%v: HideExternalDetail=%v", externalIPs, got)
		}
	}
}

func TestFlowOptions_MaxLogRecordsPerWindow(t *testing.T) {
	cfg := config.Default()
	cfg.Collectors.Flowlogs.MaxLogRecordsPerWindow = 250
	if got := flowOptions(cfg).MaxLogRecordsPerWindow; got != 250 {
		t.Fatalf("flowOptions MaxLogRecordsPerWindow = %d, want 250", got)
	}
}

func TestFlowOptions_RollupMode(t *testing.T) {
	// Default: bounded rollup mode with a top-N of 500.
	def := flowOptions(config.Default())
	if def.FlowMetricsMode != "rollup" {
		t.Fatalf("default FlowMetricsMode = %q, want rollup", def.FlowMetricsMode)
	}
	if def.RollupTopN != 500 {
		t.Fatalf("default RollupTopN = %d, want 500", def.RollupTopN)
	}
	// Overrides propagate from cardinality.flow config.
	cfg := config.Default()
	cfg.Cardinality.Flow.MetricsMode = "both"
	cfg.Cardinality.Flow.RollupTopN = 42
	if got := flowOptions(cfg); got.FlowMetricsMode != "both" || got.RollupTopN != 42 {
		t.Fatalf("flowOptions mode/topN = %q/%d, want both/42", got.FlowMetricsMode, got.RollupTopN)
	}
}

func TestFlowOptions_PortToggles(t *testing.T) {
	// Defaults: every metric port toggle off. dst.service is no longer a toggle —
	// it is always on, on both metric families.
	if def := flowOptions(config.Default()); def.IncludeSourcePort || def.IncludeDestinationPort {
		t.Fatalf("defaults = src %v / dst %v, want both false",
			def.IncludeSourcePort, def.IncludeDestinationPort)
	}

	// Both granular toggles on => both ports (the explicit replacement for the
	// removed legacy flow_include_ports umbrella).
	both := config.Default()
	both.Cardinality.Flow.SourcePort = true
	both.Cardinality.Flow.DestinationPort = true
	if got := flowOptions(both); !got.IncludeSourcePort || !got.IncludeDestinationPort {
		t.Fatalf("cardinality.flow.source_port+cardinality.flow.destination_port => src %v / dst %v, want both true", got.IncludeSourcePort, got.IncludeDestinationPort)
	}

	// Independent source-only and destination-only.
	srcOnly := config.Default()
	srcOnly.Cardinality.Flow.SourcePort = true
	if got := flowOptions(srcOnly); !got.IncludeSourcePort || got.IncludeDestinationPort {
		t.Fatalf("cardinality.flow.source_port=true => src %v / dst %v, want true/false", got.IncludeSourcePort, got.IncludeDestinationPort)
	}
	dstOnly := config.Default()
	dstOnly.Cardinality.Flow.DestinationPort = true
	if got := flowOptions(dstOnly); got.IncludeSourcePort || !got.IncludeDestinationPort {
		t.Fatalf("cardinality.flow.destination_port=true => src %v / dst %v, want false/true", got.IncludeSourcePort, got.IncludeDestinationPort)
	}

}

func TestTSAPIOptionsForResolvedTailnet(t *testing.T) {
	rt := config.ResolvedTailnet{
		Name: "acme.example.com",
		Auth: config.TailscaleAuth{Method: "apikey", APIKey: "secret-key"},
		HTTP: config.TailscaleHTTPConfig{RateLimit: 5},
	}
	o := tsapiOptionsFor(rt, "9.9.9")
	if o.Tailnet != "acme.example.com" {
		t.Errorf("Tailnet = %q", o.Tailnet)
	}
	if o.APIKey != "secret-key" {
		t.Errorf("APIKey not mapped")
	}
	if o.RateLimit != 5 {
		t.Errorf("RateLimit = %v, want 5", o.RateLimit)
	}
	if o.UserAgent != "tailscale2otel/9.9.9" {
		t.Errorf("UserAgent = %q, want tailscale2otel/9.9.9 (#66)", o.UserAgent)
	}
}

func TestInstanceForMultiAndSingle(t *testing.T) {
	if got := instanceFor("host", "acme", false, true); got != "host" {
		t.Errorf("single mode: instanceFor = %q, want host", got)
	}
	if got := instanceFor("host", "acme", true, true); got != "host/acme" {
		t.Errorf("multi mode: instanceFor = %q, want host/acme", got)
	}
	if got := instanceFor("", "acme", true, true); got != "acme" {
		t.Errorf("multi mode empty base: instanceFor = %q, want acme", got)
	}
}

// TestInstanceForPseudonymizesTailnet covers #356: with pii_filter.tailnet_name
// disabled, suppressing the tailscale.tailnet ATTRIBUTE was not enough — the raw
// tailnet name was still embedded in service.instance.id, which Grafana Cloud
// promotes to the `instance` label and which appears in target_info and on every
// log/trace Resource. The dimension has to survive (providers must stay
// distinct) while the name does not.
func TestInstanceForPseudonymizesTailnet(t *testing.T) {
	const tailnet = "acme.example.com"

	got := instanceFor("host", tailnet, true, false)
	if strings.Contains(got, tailnet) {
		t.Fatalf("instanceFor = %q, must not contain the raw tailnet name when the "+
			"tailnet_name PII category is disabled", got)
	}
	if !strings.HasPrefix(got, "host/") {
		t.Errorf("instanceFor = %q, want the base instance retained as a prefix", got)
	}

	// Stable across calls: the instance must not change on restart, or every
	// restart starts a new series.
	if again := instanceFor("host", tailnet, true, false); again != got {
		t.Errorf("instanceFor not stable: %q then %q", got, again)
	}

	// Distinct per tailnet: collapsing two tailnets onto one instance would
	// collide their series, which is the whole reason instanceFor exists.
	other := instanceFor("host", "other.example.com", true, false)
	if other == got {
		t.Errorf("two tailnets pseudonymized to the same instance %q", got)
	}

	// Mirrors instanceID's hostname treatment: 12 hex chars, so the suffix is
	// recognizably an opaque identifier rather than a truncated name.
	suffix := strings.TrimPrefix(got, "host/")
	if len(suffix) != 12 {
		t.Errorf("pseudonymous suffix %q: want 12 chars like instanceID's hostname hash", suffix)
	}
	if _, err := hex.DecodeString(suffix); err != nil {
		t.Errorf("pseudonymous suffix %q is not hex: %v", suffix, err)
	}

	// An empty base must still yield the pseudonym, never the bare raw name.
	if bare := instanceFor("", tailnet, true, false); bare != suffix {
		t.Errorf("empty base: instanceFor = %q, want the bare pseudonym %q", bare, suffix)
	}

	// Single-tailnet mode has no suffix to leak, so it is unchanged either way.
	if single := instanceFor("host", tailnet, false, false); single != "host" {
		t.Errorf("single mode: instanceFor = %q, want host", single)
	}
}

func TestTelemetryOptions_HTTPProtobufAlias(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	cfg := config.Default()
	cfg.OTLP.Protocol = "http/protobuf"
	cfg.OTLP.Endpoint = srv.URL
	cfg.OTLP.Metrics.Protocol = "http/protobuf"

	opts := telemetryOptions(cfg, "v1")
	if opts.Protocol != "http/protobuf" {
		t.Fatalf("opts.Protocol = %q, want http/protobuf", opts.Protocol)
	}
	if opts.Signals.Metrics == nil || opts.Signals.Metrics.Protocol != "http/protobuf" {
		t.Fatalf("opts.Signals.Metrics.Protocol = %+v, want http/protobuf", opts.Signals.Metrics)
	}
	p, err := telemetry.NewProvider(context.Background(), opts)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}
	p.Emitter().Counter("tailscale.test.counter", "1", "test", 1, nil)
	if err := p.ForceFlush(context.Background()); err != nil {
		t.Fatalf("ForceFlush: %v", err)
	}
	if err := p.Shutdown(context.Background()); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if hits.Load() == 0 {
		t.Fatal("expected OTLP HTTP hits via http/protobuf alias")
	}
}
