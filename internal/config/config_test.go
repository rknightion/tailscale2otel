package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v5/internal/config"
)

// TestConfigExampleLoadsAndValidates guards the shipped config.example.yaml
// against drift: it must always parse, env-expand, and validate cleanly.
func TestConfigExampleLoadsAndValidates(t *testing.T) {
	path := filepath.Join("..", "..", "config.example.yaml")
	if _, err := os.Stat(path); err != nil {
		t.Skipf("config.example.yaml not found: %v", err)
	}
	if _, err := config.Load(path); err != nil {
		t.Fatalf("config.example.yaml must load and validate: %v", err)
	}
}

// writeTemp writes content to a file in a fresh temp dir and returns its path.
func writeTemp(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return p
}

const representativeYAML = `
log_level: debug
tailscale:
  tailnet: "acme.org"
  auth:
    method: apikey
    apikey: "tskey-abc"
    oauth:
      client_id: "cid"
      client_secret: "csecret"
      scopes: ["all:read", "devices:read"]
  http:
    timeout: 45s
    retry:
      max_attempts: 7
      base_delay: 250ms
      max_delay: 20s
otlp:
  protocol: grpc
  endpoint: "example.test:4317"
  grafana_cloud:
    instance_id: "12345"
    token: "glc_token"
  headers:
    X-Scope-OrgID: "tenant-1"
  tls:
    insecure: true
    ca_file: "/etc/ca.pem"
  metric_interval: 15s
  metric_export_batch_size: 4321
enrichment:
  cache_ttl: 10m
  reverse_dns:
    enabled: true
    server: 9.9.9.9
    timeout: 3s
    cache_ttl: 30m
    negative_ttl: 2m
    max_entries: 2048
cardinality:
  flow:
    node_dims: false
    collapse_external: false
    source_port: true
    destination_port: true
collectors:
  devices:
    enabled: false
    interval: 90s
    collect_routes: true
    collect_posture: true
    collect_device_invites: true
  flowlogs:
    source: stream
    lag: 200s
    log_mode: per_record
  keys:
    expiry_warn: 72h
  services:
    collect_hosts: true
    collect_tag_rollup: false
    tag_rollup_limit: 7
checkpoint:
  store: file
  evidence_store: memory
  file_path: "/tmp/cp.json"
streaming:
  enabled: true
  listen: ":9000"
  token: "stoken"
  decompress: gzip
webhook:
  enabled: true
  secret: "wsecret"
  max_body_bytes: 2097152
self_observability:
  enabled: false
  instance_id: "inst-42"
`

func TestLoadNestedValues(t *testing.T) {
	p := writeTemp(t, representativeYAML)
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.LogLevel != "debug" {
		t.Errorf("LogLevel = %q, want debug", cfg.LogLevel)
	}
	if cfg.Tailscale.Tailnet != "acme.org" {
		t.Errorf("Tailnet = %q, want acme.org", cfg.Tailscale.Tailnet)
	}
	if cfg.Tailscale.Auth.Method != "apikey" {
		t.Errorf("Auth.Method = %q, want apikey", cfg.Tailscale.Auth.Method)
	}
	if cfg.Tailscale.Auth.APIKey != "tskey-abc" {
		t.Errorf("Auth.APIKey = %q, want tskey-abc", cfg.Tailscale.Auth.APIKey)
	}
	if cfg.Tailscale.Auth.OAuth.ClientID != "cid" {
		t.Errorf("OAuth.ClientID = %q, want cid", cfg.Tailscale.Auth.OAuth.ClientID)
	}
	if got := cfg.Tailscale.Auth.OAuth.Scopes; len(got) != 2 || got[0] != "all:read" || got[1] != "devices:read" {
		t.Errorf("OAuth.Scopes = %v, want [all:read devices:read]", got)
	}
	if cfg.Tailscale.HTTP.Timeout.D() != 45*time.Second {
		t.Errorf("HTTP.Timeout = %v, want 45s", cfg.Tailscale.HTTP.Timeout.D())
	}
	if cfg.Tailscale.HTTP.Retry.MaxAttempts != 7 {
		t.Errorf("Retry.MaxAttempts = %d, want 7", cfg.Tailscale.HTTP.Retry.MaxAttempts)
	}
	if cfg.Tailscale.HTTP.Retry.BaseDelay.D() != 250*time.Millisecond {
		t.Errorf("Retry.BaseDelay = %v, want 250ms", cfg.Tailscale.HTTP.Retry.BaseDelay.D())
	}
	if cfg.OTLP.Protocol != "grpc" {
		t.Errorf("OTLP.Protocol = %q, want grpc", cfg.OTLP.Protocol)
	}
	if cfg.OTLP.GrafanaCloud.InstanceID != "12345" {
		t.Errorf("GrafanaCloud.InstanceID = %q, want 12345", cfg.OTLP.GrafanaCloud.InstanceID)
	}
	if cfg.OTLP.Headers["X-Scope-OrgID"] != "tenant-1" {
		t.Errorf("Headers[X-Scope-OrgID] = %q, want tenant-1", cfg.OTLP.Headers["X-Scope-OrgID"])
	}
	if !cfg.OTLP.TLS.Insecure {
		t.Errorf("TLS.Insecure = false, want true")
	}
	if cfg.OTLP.TLS.CAFile != "/etc/ca.pem" {
		t.Errorf("TLS.CAFile = %q, want /etc/ca.pem", cfg.OTLP.TLS.CAFile)
	}
	if cfg.OTLP.MetricInterval.D() != 15*time.Second {
		t.Errorf("MetricInterval = %v, want 15s", cfg.OTLP.MetricInterval.D())
	}
	if cfg.OTLP.MetricExportBatchSize != 4321 {
		t.Errorf("MetricExportBatchSize = %d, want 4321", cfg.OTLP.MetricExportBatchSize)
	}
	if cfg.Enrichment.CacheTTL.D() != 10*time.Minute {
		t.Errorf("Enrichment.CacheTTL = %v, want 10m", cfg.Enrichment.CacheTTL.D())
	}
	if rd := cfg.Enrichment.ReverseDNS; !rd.Enabled || rd.Server != "9.9.9.9" || rd.Timeout.D() != 3*time.Second ||
		rd.CacheTTL.D() != 30*time.Minute || rd.NegativeTTL.D() != 2*time.Minute || rd.MaxEntries != 2048 {
		t.Errorf("Enrichment.ReverseDNS = %+v, want enabled 9.9.9.9 3s/30m/2m/2048", cfg.Enrichment.ReverseDNS)
	}
	if cfg.Cardinality.Flow.NodeDims {
		t.Errorf("Cardinality.Flow.NodeDims = true, want false")
	}
	if !cfg.Cardinality.Flow.SourcePort || !cfg.Cardinality.Flow.DestinationPort {
		t.Errorf("Cardinality flow toggles = src %v / dst %v, want both true",
			cfg.Cardinality.Flow.SourcePort, cfg.Cardinality.Flow.DestinationPort)
	}

	// Collectors struct with per-collector fields.
	if cfg.Collectors.Devices.Enabled {
		t.Errorf("Collectors.Devices.Enabled = true, want false")
	}
	if cfg.Collectors.Devices.Interval.D() != 90*time.Second {
		t.Errorf("Devices.Interval = %v, want 90s", cfg.Collectors.Devices.Interval.D())
	}
	if !cfg.Collectors.Devices.CollectRoutes || !cfg.Collectors.Devices.CollectPosture || !cfg.Collectors.Devices.CollectDeviceInvites {
		t.Errorf("Devices.CollectRoutes/Posture/DeviceInvites = %v/%v/%v, want true/true/true",
			cfg.Collectors.Devices.CollectRoutes, cfg.Collectors.Devices.CollectPosture, cfg.Collectors.Devices.CollectDeviceInvites)
	}
	if cfg.Collectors.Flowlogs.Source != "stream" {
		t.Errorf("Flowlogs.Source = %q, want stream", cfg.Collectors.Flowlogs.Source)
	}
	if cfg.Collectors.Flowlogs.Lag.D() != 200*time.Second {
		t.Errorf("Flowlogs.Lag = %v, want 200s", cfg.Collectors.Flowlogs.Lag.D())
	}
	if cfg.Collectors.Flowlogs.LogMode != "per_record" {
		t.Errorf("Flowlogs.LogMode = %q, want per_record", cfg.Collectors.Flowlogs.LogMode)
	}
	if cfg.Collectors.Keys.ExpiryWarn.D() != 72*time.Hour {
		t.Errorf("Keys.ExpiryWarn = %v, want 72h", cfg.Collectors.Keys.ExpiryWarn.D())
	}
	if !cfg.Collectors.Services.CollectHosts || cfg.Collectors.Services.CollectTagRollup ||
		cfg.Collectors.Services.TagRollupLimit != 7 {
		t.Errorf("Services = %+v, want collect_hosts=true collect_tag_rollup=false tag_rollup_limit=7",
			cfg.Collectors.Services)
	}
	if cfg.Checkpoint.Store != "file" {
		t.Errorf("Checkpoint.Store = %q, want file", cfg.Checkpoint.Store)
	}
	if cfg.Checkpoint.EvidenceStore != "memory" {
		t.Errorf("Checkpoint.EvidenceStore = %q, want memory", cfg.Checkpoint.EvidenceStore)
	}
	if cfg.Checkpoint.FilePath != "/tmp/cp.json" {
		t.Errorf("Checkpoint.FilePath = %q, want /tmp/cp.json", cfg.Checkpoint.FilePath)
	}
	if !cfg.Streaming.Enabled {
		t.Errorf("Streaming.Enabled = false, want true")
	}
	if cfg.Streaming.Listen != ":9000" {
		t.Errorf("Streaming.Listen = %q, want :9000", cfg.Streaming.Listen)
	}
	if cfg.Streaming.Decompress != "gzip" {
		t.Errorf("Streaming.Decompress = %q, want gzip", cfg.Streaming.Decompress)
	}
	if !cfg.Webhook.Enabled || cfg.Webhook.Secret != "wsecret" {
		t.Errorf("Webhook = %+v, want enabled with secret wsecret", cfg.Webhook)
	}
	if cfg.Webhook.MaxBodyBytes != 2<<20 {
		t.Errorf("Webhook.MaxBodyBytes = %d, want %d", cfg.Webhook.MaxBodyBytes, 2<<20)
	}
	if cfg.SelfObservability.Enabled {
		t.Errorf("SelfObservability.Enabled = true, want false")
	}
	if cfg.SelfObservability.InstanceID != "inst-42" {
		t.Errorf("SelfObservability.InstanceID = %q, want inst-42", cfg.SelfObservability.InstanceID)
	}
}

// TestLoadProfilingValues pins the round-trip parse of the profiling block into
// the typed struct (pprof/pyroscope toggles, basic-auth, tenant, upload_rate,
// tags, and the mutex/block sampling knobs).
func TestLoadProfilingValues(t *testing.T) {
	const y = `
admin:
  enabled: true
  landing_page: false
  auth:
    token: "admin-s3cret"
profiling:
  pprof:
    enabled: true
  pyroscope:
    enabled: true
    server_address: "https://profiles.example/pyroscope"
    basic_auth_user: "12345"
    basic_auth_password: "glc_token"
    tenant_id: "tenant-1"
    upload_rate: 30s
    tags:
      env: prod
      region: eu
  mutex_profile_fraction: 5
  block_profile_rate: 10000
`
	p := writeTemp(t, y)
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Admin.LandingPage {
		t.Errorf("Admin.LandingPage = true, want false")
	}
	if cfg.Admin.Auth.Token != "admin-s3cret" {
		t.Errorf("Admin.Auth.Token = %q, want admin-s3cret", cfg.Admin.Auth.Token)
	}
	pr := cfg.Profiling
	if !pr.Pprof.Enabled {
		t.Errorf("Profiling.Pprof.Enabled = false, want true")
	}
	if !pr.Pyroscope.Enabled {
		t.Errorf("Profiling.Pyroscope.Enabled = false, want true")
	}
	if pr.Pyroscope.ServerAddress != "https://profiles.example/pyroscope" {
		t.Errorf("Pyroscope.ServerAddress = %q, want https://profiles.example/pyroscope", pr.Pyroscope.ServerAddress)
	}
	if pr.Pyroscope.BasicAuthUser != "12345" {
		t.Errorf("Pyroscope.BasicAuthUser = %q, want 12345", pr.Pyroscope.BasicAuthUser)
	}
	if pr.Pyroscope.BasicAuthPassword != "glc_token" {
		t.Errorf("Pyroscope.BasicAuthPassword = %q, want glc_token", pr.Pyroscope.BasicAuthPassword)
	}
	if pr.Pyroscope.TenantID != "tenant-1" {
		t.Errorf("Pyroscope.TenantID = %q, want tenant-1", pr.Pyroscope.TenantID)
	}
	if pr.Pyroscope.UploadRate.D() != 30*time.Second {
		t.Errorf("Pyroscope.UploadRate = %v, want 30s", pr.Pyroscope.UploadRate.D())
	}
	if pr.Pyroscope.Tags["env"] != "prod" || pr.Pyroscope.Tags["region"] != "eu" {
		t.Errorf("Pyroscope.Tags = %v, want env=prod region=eu", pr.Pyroscope.Tags)
	}
	if pr.MutexProfileFraction != 5 {
		t.Errorf("MutexProfileFraction = %d, want 5", pr.MutexProfileFraction)
	}
	if pr.BlockProfileRate != 10000 {
		t.Errorf("BlockProfileRate = %d, want 10000", pr.BlockProfileRate)
	}
}

// TestLoadMissingFile: a config path that was explicitly given but cannot be
// read is a hard error.
func TestLoadMissingFile(t *testing.T) {
	if _, err := config.Load("/nonexistent/path/config.yaml"); err == nil {
		t.Fatalf("expected error for missing file, got nil")
	}
}

// TestLoadNoFileIsValid: with no path (""), the config loads from defaults +
// environment alone — the env-only container deployment path.
func TestLoadNoFileIsValid(t *testing.T) {
	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load(\"\") should succeed from defaults: %v", err)
	}
	if cfg.OTLP.Protocol != "http" {
		t.Errorf("OTLP.Protocol = %q, want default http", cfg.OTLP.Protocol)
	}
	if !cfg.Collectors.Devices.Enabled {
		t.Errorf("Devices.Enabled = false, want default true")
	}
}

func TestLoadWarnsOnLooseConfigFilePermissions(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte("tailscale:\n  tailnet: example.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !slices.ContainsFunc(cfg.Warnings(), func(w string) bool {
		return strings.Contains(w, "readable by group/other")
	}) {
		t.Errorf("want a permissions warning for 0644 config, got %q", cfg.Warnings())
	}

	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err = config.Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if slices.ContainsFunc(cfg.Warnings(), func(w string) bool {
		return strings.Contains(w, "readable by group/other")
	}) {
		t.Errorf("0600 config must not warn, got %q", cfg.Warnings())
	}
}

func TestLoadAttributeNamespaces(t *testing.T) {
	// An explicit list overrides the populated default.
	p := writeTemp(t, "collectors:\n  devices:\n    attribute_namespaces: [intune, ip]\n")
	cfg, err := config.Load(p)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	got := cfg.Collectors.Devices.AttributeNamespaces
	if len(got) != 2 || got[0] != "intune" || got[1] != "ip" {
		t.Fatalf("AttributeNamespaces = %v, want [intune ip]", got)
	}

	// An explicit empty list disables the attribute metrics (overrides the default).
	p2 := writeTemp(t, "collectors:\n  devices:\n    attribute_namespaces: []\n")
	cfg2, err := config.Load(p2)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg2.Collectors.Devices.AttributeNamespaces) != 0 {
		t.Fatalf("explicit empty attribute_namespaces = %v, want empty (disabled)", cfg2.Collectors.Devices.AttributeNamespaces)
	}
}

func TestPublicAddressChanges(t *testing.T) {
	if config.Default().Collectors.Devices.PublicAddressChanges {
		t.Fatal("comparison must be opt-in")
	}
	t.Setenv("TS2OTEL_COLLECTORS__DEVICES__PUBLIC_ADDRESS_CHANGES", "true")
	if _, err := config.Load(""); err == nil || !strings.Contains(err.Error(), "requires collect_posture") {
		t.Fatalf("missing posture prerequisite: %v", err)
	}
	t.Setenv("TS2OTEL_COLLECTORS__DEVICES__COLLECT_POSTURE", "true")
	cfg, err := config.Load("")
	if err != nil || !cfg.Collectors.Devices.PublicAddressChanges {
		t.Fatalf("env opt-in failed: %v", err)
	}
	cfg.Collectors.Devices.PostureComplianceChecks = []config.PostureComplianceCheck{{Name: "example", Attribute: "ip:publicAddress", Equals: "example"}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "ip:publicAddress") {
		t.Fatalf("private compliance key accepted: %v", err)
	}
}
