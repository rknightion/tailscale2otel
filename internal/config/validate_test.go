package config_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/config"
)

func TestIngressPermanentRejectionLimit(t *testing.T) {
	if got := config.Default().IngressWAL.MaxPermanentRejections; got != 5 {
		t.Fatalf("default limit=%d want 5", got)
	}
	for _, limit := range []int{-1, 0, 1, 2, 5} {
		cfg := config.Default()
		cfg.IngressWAL.Enabled = true
		cfg.IngressWAL.MaxPermanentRejections = limit
		err := cfg.Validate()
		if limit < 1 {
			if err == nil || !strings.Contains(err.Error(), "ingress_wal.max_permanent_rejections") {
				t.Fatalf("limit=%d error=%v", limit, err)
			}
		} else if err != nil {
			t.Fatalf("valid limit=%d error=%v", limit, err)
		}
	}
	cfg, err := config.Load(writeTemp(t, "ingress_wal:\n  max_permanent_rejections: 2\n"))
	if err != nil || cfg.IngressWAL.MaxPermanentRejections != 2 {
		t.Fatalf("YAML limit not loaded: cfg=%v err=%v", cfg, err)
	}
	t.Setenv("TS2OTEL_INGRESS_WAL__MAX_PERMANENT_REJECTIONS", "3")
	cfg, err = config.Load("")
	if err != nil || cfg.IngressWAL.MaxPermanentRejections != 3 {
		t.Fatalf("env limit not loaded: cfg=%v err=%v", cfg, err)
	}
}

// loadErr loads the YAML and returns the error (or nil) for assertion.
func loadErr(t *testing.T, y string) error {
	t.Helper()
	p := writeTemp(t, y)
	_, err := config.Load(p)
	return err
}

// TestWarnings_APIKeyMethodAdvises pins the non-fatal advisory steering operators
// toward OAuth: a personal API key (auth.method: apikey) is valid but expires in
// <=90 days and is tied to a user, so Warnings() should flag it; the default
// (oauth) produces no warning.
func TestWarnings_APIKeyMethodAdvises(t *testing.T) {
	c := config.Default()
	c.Admin.Enabled = false  // isolate: admin is on by default and its wildcard-bind advisory is unrelated here
	c.Flows.Enabled = false  // ...and turning admin off makes the flow view unreachable, which is its own advisory
	c.Events.Enabled = false // ...same for the event explorer (#300)
	if w := c.Warnings(); len(w) != 0 {
		t.Fatalf("default (oauth) Warnings = %v, want none", w)
	}
	c.Tailscale.Auth.Method = "apikey"
	w := c.Warnings()
	if len(w) == 0 {
		t.Fatalf("apikey Warnings = none, want an advisory about expiry / OAuth")
	}
	joined := strings.Join(w, " ")
	if !strings.Contains(joined, "apikey") || !strings.Contains(joined, "OAuth") {
		t.Errorf("apikey advisory %q should reference both apikey and OAuth", joined)
	}
}

// TestWarnings_DualIngestionRisk pins the advisory that steers operators to a
// single log-ingestion method. When the stream receiver is enabled AND a log
// collector still polls, the same data can arrive twice; cross-source de-dup is
// only a best-effort failsafe, so Warnings() must flag the risk (and not flag a
// stream-only collector, nor anything when streaming is off).
func TestWarnings_DualIngestionRisk(t *testing.T) {
	// streaming OFF => no dual-ingestion warning even with source=both.
	c := config.Default()
	c.Streaming.Enabled = false
	c.Collectors.Flowlogs.Source = "both"
	for _, w := range c.Warnings() {
		if strings.Contains(strings.ToLower(w), "ingest") {
			t.Fatalf("unexpected dual-ingestion warning while streaming is off: %q", w)
		}
	}

	// streaming ON + auditlogs=both, flowlogs=stream => warn for audit only.
	c = config.Default()
	c.Streaming.Enabled = true
	c.Collectors.Auditlogs.Source = "both"
	c.Collectors.Flowlogs.Source = "stream"
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "auditlogs") {
		t.Fatalf("want a dual-ingestion warning naming auditlogs; got %q", w)
	}
	if !strings.Contains(strings.ToLower(w), "failsafe") {
		t.Errorf("dual-ingestion advisory should describe de-dup as a failsafe; got %q", w)
	}
	if strings.Contains(w, "flowlogs") {
		t.Errorf("flowlogs source=stream is single-method and must NOT warn; got %q", w)
	}

	// streaming ON + default (poll) sources => warn for BOTH flow and audit.
	c = config.Default()
	c.Streaming.Enabled = true
	w = strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "flowlogs") || !strings.Contains(w, "auditlogs") {
		t.Fatalf("streaming on + polling collectors should warn for both flow and audit; got %q", w)
	}
}

// TestWarnings_GrafanaCloudProfilesNeedsAuth pins the advisory that Grafana
// Cloud Profiles (a grafana.net pyroscope endpoint) needs basic-auth
// credentials: when pyroscope is enabled against a grafana.net server_address
// with no basic_auth_password set, Warnings() should flag it; a complete config
// (or a non-grafana.net endpoint) produces no such warning.
func TestWarnings_GrafanaCloudProfilesNeedsAuth(t *testing.T) {
	// grafana.net server with no password => advisory.
	c := config.Default()
	c.Profiling.Pyroscope.Enabled = true
	c.Profiling.Pyroscope.ServerAddress = "https://profiles-prod-001.grafana.net"
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(strings.ToLower(w), "basic-auth") && !strings.Contains(strings.ToLower(w), "basic auth") {
		t.Fatalf("want a Grafana Cloud Profiles basic-auth advisory; got %q", w)
	}

	// Same endpoint WITH a password => no such advisory.
	c.Profiling.Pyroscope.BasicAuthPassword = "glc_token"
	for _, msg := range c.Warnings() {
		if strings.Contains(strings.ToLower(msg), "basic-auth") || strings.Contains(strings.ToLower(msg), "basic auth") {
			t.Errorf("did not expect a basic-auth advisory once a password is set; got %q", msg)
		}
	}

	// A self-hosted (non-grafana.net) endpoint without a password => no advisory.
	c = config.Default()
	c.Profiling.Pyroscope.Enabled = true
	c.Profiling.Pyroscope.ServerAddress = "http://pyroscope.internal:4040"
	for _, msg := range c.Warnings() {
		if strings.Contains(strings.ToLower(msg), "basic-auth") || strings.Contains(strings.ToLower(msg), "basic auth") {
			t.Errorf("self-hosted endpoint should not trigger the Grafana Cloud advisory; got %q", msg)
		}
	}
}

// TestWarnings_AdminExposedWithoutToken pins the advisory that steers operators
// to protect the status page: when the admin server is enabled with the landing
// page on a wildcard (all-interfaces) bind and no admin.auth.token, the status
// page exposes internal state to anyone who can reach the port. Binding to a
// loopback/tailnet address OR setting a token clears the advisory.
func TestWarnings_AdminExposedWithoutToken(t *testing.T) {
	// Disabled admin => no advisory.
	c := config.Default()
	c.Admin.Enabled = false
	for _, w := range c.Warnings() {
		if strings.Contains(w, "admin.auth.token") {
			t.Fatalf("disabled admin should not warn about admin.auth.token; got %q", w)
		}
	}

	// Enabled, landing page on a wildcard bind, no token => advisory. The bind is
	// set explicitly because the DEFAULT is loopback since #314, and a loopback
	// bind is deliberately advisory-free — it is the safe first-run configuration.
	c = config.Default()
	c.Admin.Enabled = true // landing_page defaults true
	c.Admin.Listen = "0.0.0.0:9091"
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "admin.auth.token") {
		t.Fatalf("admin exposed on a wildcard bind without a token should advise admin.auth.token; got %q", w)
	}

	// Same, but with a token set => no advisory.
	c.Admin.Auth.Token = "s3cret"
	for _, msg := range c.Warnings() {
		if strings.Contains(msg, "admin.auth.token") {
			t.Errorf("a configured token should clear the exposure advisory; got %q", msg)
		}
	}

	// Enabled on a loopback bind without a token => no advisory (restricted bind).
	c = config.Default()
	c.Admin.Enabled = true
	c.Admin.Listen = "127.0.0.1:9090"
	for _, msg := range c.Warnings() {
		if strings.Contains(msg, "admin.auth.token") {
			t.Errorf("a loopback bind should not trigger the exposure advisory; got %q", msg)
		}
	}
}

// TestWarnings_ReceiverCredentialFreeLoopback pins the explicit local-only
// credential-free posture. Network-reachable listeners now fail validation;
// loopback remains supported but warns because local processes can inject data.
func TestWarnings_ReceiverCredentialFreeLoopback(t *testing.T) {
	// Disabled receivers => no auth advisory.
	c := config.Default()
	for _, w := range c.Warnings() {
		if strings.Contains(w, "webhook.secret") || strings.Contains(w, "streaming.token") {
			t.Fatalf("disabled receivers should not warn about credentials; got %q", w)
		}
	}

	// Network-reachable credential-free receivers fail validation rather than
	// merely warning that their requests will be refused.
	c = config.Default()
	c.Webhook.Enabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "webhook.secret") {
		t.Fatalf("network webhook Validate() = %v, want webhook.secret error", err)
	}
	c = config.Default()
	c.Streaming.Enabled = true
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "streaming.token") {
		t.Fatalf("network stream Validate() = %v, want streaming.token error", err)
	}

	// Loopback credential-free receivers remain valid, but the warning names the
	// injection risk rather than pretending this is authentication.
	c = config.Default()
	c.Webhook.Enabled = true
	c.Webhook.Listen = "127.0.0.1:8089"
	c.Streaming.Enabled = true
	c.Streaming.Listen = "127.0.0.1:8088"
	if err := c.Validate(); err != nil {
		t.Fatalf("loopback credential-free receivers Validate() = %v, want nil", err)
	}
	w := strings.Join(c.Warnings(), "\n")
	for _, want := range []string{"webhook.secret", "streaming.token", "local process can inject"} {
		if !strings.Contains(w, want) {
			t.Errorf("loopback warning = %q, want %q", w, want)
		}
	}
}

func TestValidateProfilingPprofRequiresAdmin(t *testing.T) {
	const y = "profiling:\n  pprof:\n    enabled: true\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: pprof enabled without admin")
	}
	if !strings.Contains(err.Error(), "pprof") || !strings.Contains(err.Error(), "admin") {
		t.Errorf("error %q should mention pprof + admin", err.Error())
	}
}

func TestValidateProfilingPprofValidWithAdmin(t *testing.T) {
	// pprof now also requires admin.auth.token (it can expose in-memory secrets
	// via heap dumps), so a token is part of the minimal valid config.
	const y = "admin:\n  enabled: true\n  auth:\n    token: \"s3cret\"\nprofiling:\n  pprof:\n    enabled: true\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("pprof with admin.enabled + auth.token should be valid: %v", err)
	}
}

// TestValidateProfilingPprofRequiresToken pins the stricter pprof gate: because
// the pprof handlers can leak in-memory secrets (heap/goroutine dumps), enabling
// them without admin.auth.token is a hard configuration error even though the
// status page itself only warns.
func TestValidateProfilingPprofRequiresToken(t *testing.T) {
	const y = "admin:\n  enabled: true\nprofiling:\n  pprof:\n    enabled: true\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: pprof enabled without admin.auth.token")
	}
	if !strings.Contains(err.Error(), "pprof") || !strings.Contains(err.Error(), "token") {
		t.Errorf("error %q should mention pprof + token", err.Error())
	}
}

func TestValidateProfilingPyroscopeRequiresServerAddress(t *testing.T) {
	const y = "profiling:\n  pyroscope:\n    enabled: true\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: pyroscope enabled without server_address")
	}
	if !strings.Contains(err.Error(), "pyroscope") || !strings.Contains(err.Error(), "server_address") {
		t.Errorf("error %q should mention pyroscope + server_address", err.Error())
	}
}

func TestValidateProfilingPyroscopeValidWithServerAddress(t *testing.T) {
	const y = "profiling:\n  pyroscope:\n    enabled: true\n    server_address: http://pyroscope.internal:4040\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("pyroscope with a server_address should be valid: %v", err)
	}
}

func TestValidateRejectsBadProtocol(t *testing.T) {
	err := loadErr(t, "otlp:\n  protocol: carrier-pigeon\n")
	if err == nil {
		t.Fatalf("expected error for bad otlp.protocol, got nil")
	}
	if !strings.Contains(err.Error(), "protocol") {
		t.Errorf("error %q should mention protocol", err.Error())
	}
}

func TestValidateAcceptsAllProtocols(t *testing.T) {
	// grpc requires a host:port endpoint (no scheme/path); http and its
	// http/protobuf alias keep the default URL endpoint; stdout ignores the
	// endpoint.
	cases := map[string]string{
		"http":          "otlp:\n  protocol: http\n",
		"http/protobuf": "otlp:\n  protocol: http/protobuf\n",
		"grpc":          "otlp:\n  protocol: grpc\n  endpoint: \"otlp-gateway-prod-us-central-0.grafana.net:443\"\n",
		"stdout":        "otlp:\n  protocol: stdout\n",
	}
	for proto, y := range cases {
		if err := loadErr(t, y); err != nil {
			t.Errorf("protocol %q should be valid: %v", proto, err)
		}
	}
}

// TestValidateRejectsGRPCURLEndpoint pins that protocol=grpc rejects a URL-shaped
// endpoint (scheme/path) — the gRPC exporter dials host:port — while accepting a
// bare host:port. protocol=http (the default) keeps accepting the full URL.
func TestValidateRejectsGRPCURLEndpoint(t *testing.T) {
	bad := []string{
		"otlp:\n  protocol: grpc\n  endpoint: \"https://example.test/otlp\"\n",
		"otlp:\n  protocol: grpc\n  endpoint: \"example.test:4317/otlp\"\n",
		"otlp:\n  protocol: grpc\n  endpoint: \"grpc://example.test:4317\"\n",
	}
	for _, y := range bad {
		err := loadErr(t, y)
		if err == nil {
			t.Errorf("grpc with URL-shaped endpoint should be rejected: %q", y)
			continue
		}
		if !strings.Contains(err.Error(), "otlp.endpoint") || !strings.Contains(err.Error(), "grpc") {
			t.Errorf("error %q should mention otlp.endpoint and grpc", err.Error())
		}
	}
	// A host:port grpc endpoint is accepted.
	if err := loadErr(t, "otlp:\n  protocol: grpc\n  endpoint: \"example.test:4317\"\n"); err != nil {
		t.Errorf("grpc with host:port endpoint should be valid: %v", err)
	}
	// The same URL endpoint is valid for http and http/protobuf.
	for _, proto := range []string{"http", "http/protobuf"} {
		if err := loadErr(t, "otlp:\n  protocol: "+proto+"\n  endpoint: \"https://example.test/otlp\"\n"); err != nil {
			t.Errorf("%s with URL endpoint should be valid: %v", proto, err)
		}
	}
}

// TestValidateReceiverPaths pins that a configured streaming/webhook path must be
// a rooted absolute path: the valid defaults pass, an empty path passes (the
// receiver fills in its own default), and a path without a leading slash (e.g.
// "tailscale/webhook") is rejected before it can be misregistered with ServeMux.
func TestValidateReceiverPaths(t *testing.T) {
	// Defaults (rooted) are valid.
	if err := loadErr(t, "streaming:\n  path: \"/services/collector/event\"\nwebhook:\n  path: \"/tailscale/webhook\"\n"); err != nil {
		t.Errorf("default receiver paths should be valid: %v", err)
	}
	// Empty paths are valid (receiver substitutes its default).
	if err := loadErr(t, "streaming:\n  path: \"\"\nwebhook:\n  path: \"\"\n"); err != nil {
		t.Errorf("empty receiver paths should be valid: %v", err)
	}
	// Missing-leading-slash is rejected for each receiver.
	for _, tc := range []struct{ y, field string }{
		{"webhook:\n  path: \"tailscale/webhook\"\n", "webhook.path"},
		{"streaming:\n  path: \"services/collector/event\"\n", "streaming.path"},
		{"webhook:\n  path: \"/has space\"\n", "webhook.path"},
	} {
		err := loadErr(t, tc.y)
		if err == nil {
			t.Errorf("path %q should be rejected", tc.y)
			continue
		}
		if !strings.Contains(err.Error(), tc.field) {
			t.Errorf("error %q should name %s", err.Error(), tc.field)
		}
	}
}

// TestValidateRequiresTailnet pins that single-tailnet mode needs a tailnet name:
// the default ("-") and an explicit name are accepted, but an explicit empty
// tailscale.tailnet is rejected at load time (rather than failing later in
// tsapi.NewClient).
func TestValidateRequiresTailnet(t *testing.T) {
	if err := loadErr(t, "tailscale:\n  tailnet: \"\"\n"); err == nil {
		t.Fatalf("empty tailscale.tailnet should be rejected")
	} else if !strings.Contains(err.Error(), "tailscale.tailnet") {
		t.Errorf("error %q should mention tailscale.tailnet", err.Error())
	}
	// Default ("-" from defaults) and an explicit name are fine.
	if err := loadErr(t, "log_level: info\n"); err != nil {
		t.Errorf("default tailnet (\"-\") should be valid: %v", err)
	}
	if err := loadErr(t, "tailscale:\n  tailnet: \"example.com\"\n"); err != nil {
		t.Errorf("explicit tailnet should be valid: %v", err)
	}
}

func TestValidateRejectsBadAuthMethod(t *testing.T) {
	err := loadErr(t, "tailscale:\n  auth:\n    method: magic\n")
	if err == nil {
		t.Fatalf("expected error for bad auth.method, got nil")
	}
	if !strings.Contains(err.Error(), "method") {
		t.Errorf("error %q should mention method", err.Error())
	}
}

func TestValidateRejectsBadCollectorSource(t *testing.T) {
	err := loadErr(t, "collectors:\n  flowlogs:\n    source: telepathy\n")
	if err == nil {
		t.Fatalf("expected error for bad collector source, got nil")
	}
	if !strings.Contains(err.Error(), "source") {
		t.Errorf("error %q should mention source", err.Error())
	}
	if !strings.Contains(err.Error(), "flowlogs") {
		t.Errorf("error %q should name the offending collector (flowlogs)", err.Error())
	}
}

func TestValidateAcceptsAllCollectorSources(t *testing.T) {
	for _, src := range []string{"poll", "stream", "both"} {
		// source=stream needs a live ingestion path (#52a), so enable the receiver
		// for all three (poll/both just warn about dual ingestion, not error).
		y := "streaming:\n  enabled: true\n  token: test-token\ncollectors:\n  flowlogs:\n    source: " + src + "\n"
		if err := loadErr(t, y); err != nil {
			t.Errorf("source %q should be valid: %v", src, err)
		}
	}
}

func TestValidateRejectsBadCheckpointStore(t *testing.T) {
	err := loadErr(t, "checkpoint:\n  store: redis\n")
	if err == nil {
		t.Fatalf("expected error for bad checkpoint.store, got nil")
	}
	if !strings.Contains(err.Error(), "store") {
		t.Errorf("error %q should mention store", err.Error())
	}
}

func TestValidateRejectsBadEvidenceStore(t *testing.T) {
	err := loadErr(t, "checkpoint:\n  evidence_store: redis\n")
	if err == nil {
		t.Fatalf("expected error for bad checkpoint.evidence_store, got nil")
	}
	if !strings.Contains(err.Error(), "evidence_store") {
		t.Errorf("error %q should mention evidence_store", err.Error())
	}
}

func TestWarnings_MemoryEvidenceStoreExplainsRestartRisk(t *testing.T) {
	c := config.Default()
	c.Checkpoint.Store = "memory"
	c.Checkpoint.EvidenceStore = "memory"
	warnings := strings.Join(c.Warnings(), "\n")
	for _, want := range []string{"checkpoint.evidence_store=memory", "ACL", "restart", "file"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("memory evidence warning %q does not mention %q", warnings, want)
		}
	}

	c.Checkpoint.EvidenceStore = "file"
	if warnings := strings.Join(c.Warnings(), "\n"); strings.Contains(warnings, "checkpoint.evidence_store=memory") {
		t.Errorf("file-backed evidence must not carry the memory warning: %q", warnings)
	}
}

func TestValidateRejectsBadLogMode(t *testing.T) {
	err := loadErr(t, "collectors:\n  flowlogs:\n    log_mode: per_galaxy\n")
	if err == nil {
		t.Fatalf("expected error for bad flowlogs.log_mode, got nil")
	}
	if !strings.Contains(err.Error(), "log_mode") {
		t.Errorf("error %q should mention log_mode", err.Error())
	}
}

func TestValidateAcceptsAllLogModes(t *testing.T) {
	for _, m := range []string{"per_connection", "per_record", "off"} {
		if err := loadErr(t, "collectors:\n  flowlogs:\n    log_mode: "+m+"\n"); err != nil {
			t.Errorf("log_mode %q should be valid: %v", m, err)
		}
	}
}

func TestValidateRejectsBadPostureLogMode(t *testing.T) {
	err := loadErr(t, "collectors:\n  devices:\n    posture_log_mode: hourly\n")
	if err == nil {
		t.Fatalf("expected error for bad devices.posture_log_mode, got nil")
	}
	if !strings.Contains(err.Error(), "posture_log_mode") {
		t.Errorf("error %q should mention posture_log_mode", err.Error())
	}
}

func TestValidateAcceptsAllPostureLogModes(t *testing.T) {
	for _, m := range []string{"changes", "always", "off"} {
		if err := loadErr(t, "collectors:\n  devices:\n    posture_log_mode: "+m+"\n"); err != nil {
			t.Errorf("posture_log_mode %q should be valid: %v", m, err)
		}
	}
}

func TestValidateRejectsBadDecompress(t *testing.T) {
	err := loadErr(t, "streaming:\n  decompress: bzip2\n")
	if err == nil {
		t.Fatalf("expected error for bad streaming.decompress, got nil")
	}
	if !strings.Contains(err.Error(), "decompress") {
		t.Errorf("error %q should mention decompress", err.Error())
	}
}

func TestValidateAcceptsAllDecompress(t *testing.T) {
	for _, d := range []string{"auto", "gzip", "zstd", "none"} {
		if err := loadErr(t, "streaming:\n  decompress: "+d+"\n"); err != nil {
			t.Errorf("decompress %q should be valid: %v", d, err)
		}
	}
}

// Sources are optional on collectors that don't use them; an empty source must
// be accepted (e.g. the users/keys/settings collectors).
func TestValidateAllowsEmptyCollectorSource(t *testing.T) {
	if err := loadErr(t, "collectors:\n  users:\n    interval: 120s\n"); err != nil {
		t.Errorf("empty source on users collector should be valid: %v", err)
	}
}

func TestValidateAutoConfigureRequiresEnabled(t *testing.T) {
	const y = "streaming:\n  enabled: false\n  auto_configure: true\n  public_url: https://recv.example\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: auto_configure without enabled")
	}
	if !strings.Contains(err.Error(), "auto_configure") || !strings.Contains(err.Error(), "enabled") {
		t.Errorf("error %q should mention auto_configure + enabled", err.Error())
	}
}

func TestValidateAutoConfigureRequiresPublicURL(t *testing.T) {
	const y = "streaming:\n  enabled: true\n  auto_configure: true\n  token: test-token\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: auto_configure without public_url")
	}
	if !strings.Contains(err.Error(), "public_url") {
		t.Errorf("error %q should mention public_url", err.Error())
	}
}

func TestValidateAutoConfigureValidWhenComplete(t *testing.T) {
	const y = "streaming:\n  enabled: true\n  auto_configure: true\n  public_url: https://recv.example/services/collector/event\n  token: tok\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("complete auto_configure should be valid: %v", err)
	}
}

// TestValidateAutoConfigurePublicURL pins the endpoint contract for Tailscale
// log-streaming auto-configuration. HTTPS may be public, while plaintext HTTP
// is only safe for a private tailnet endpoint and must never use a reusable
// CGNAT IPv4 identity.
func TestValidateAutoConfigurePublicURL(t *testing.T) {
	for _, tc := range []struct {
		name        string
		publicURL   string
		wantErr     string
		wantWarning bool
	}{
		{name: "https hostname", publicURL: "https://receive.example/collect?preserve=this", wantWarning: false},
		{name: "https ipv4", publicURL: "https://203.0.113.8:8443/collect", wantWarning: false},
		{name: "private http hostname", publicURL: "http://receive.tailnet.ts.net:8088/collect?preserve=this", wantWarning: true},
		{name: "private http ipv6", publicURL: "http://[fd7a:115c:a1e0::1]:8088/collect", wantWarning: true},
		{name: "http ipv4", publicURL: "http://100.64.0.1:8088/collect", wantErr: "IPv4"},
		{name: "unsupported scheme", publicURL: "ftp://receive.example/collect", wantErr: "http or https"},
		{name: "missing host", publicURL: "https:///collect", wantErr: "host"},
		{name: "malformed port", publicURL: "https://receive.example:bad/collect", wantErr: "invalid"},
		{name: "empty port", publicURL: "https://receive.example:/collect", wantErr: "invalid"},
		{name: "out of range port", publicURL: "https://receive.example:70000/collect", wantErr: "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			c.Streaming.Enabled = true
			c.Streaming.Token = "test-token"
			c.Streaming.AutoConfigure = true
			c.Streaming.PublicURL = tc.publicURL

			err := c.Validate()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Validate() = %v, want error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if c.Streaming.PublicURL != tc.publicURL {
				t.Fatalf("Validate() changed public_url to %q, want %q", c.Streaming.PublicURL, tc.publicURL)
			}

			warnings := strings.Join(c.Warnings(), "\n")
			gotWarning := strings.Contains(warnings, "Private log streaming requires")
			if gotWarning != tc.wantWarning {
				t.Fatalf("Warnings() = %q, private HTTP warning = %t, want %t", warnings, gotWarning, tc.wantWarning)
			}
			if tc.wantWarning {
				for _, want := range []string{"node sharing", "logstream@tailscale", "device_invites", "policy_file"} {
					if !strings.Contains(warnings, want) {
						t.Errorf("private HTTP warning %q does not mention %q", warnings, want)
					}
				}
			}
		})
	}
}

func TestValidateAutoConfigureRoutePublicURL(t *testing.T) {
	for _, tc := range []struct {
		name        string
		publicURL   string
		wantErr     string
		wantWarning bool
	}{
		{name: "https", publicURL: "https://receive.example/hec/beta"},
		{name: "private http hostname", publicURL: "http://receive.tailnet.ts.net:8088/hec/beta", wantWarning: true},
		{name: "private http ipv6", publicURL: "http://[fd7a:115c:a1e0::1]:8088/hec/beta", wantWarning: true},
		{name: "http ipv4", publicURL: "http://100.64.0.1:8088/hec/beta", wantErr: "streaming.routes[1].public_url"},
		{name: "unsupported scheme", publicURL: "ftp://receive.example/hec/beta", wantErr: "streaming.routes[1].public_url"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			c.Tailnets = []config.TailnetConfig{
				{Name: "alpha.example.com", Auth: config.TailscaleAuth{Method: "oauth"}},
				{Name: "beta.example.com", Auth: config.TailscaleAuth{Method: "oauth"}},
			}
			c.Streaming.Enabled = true
			c.Streaming.Routes = []config.StreamingRoute{
				{Tailnet: "alpha.example.com", Path: "/hec/alpha", Token: "alpha"},
				{Tailnet: "beta.example.com", Path: "/hec/beta", Token: "beta", AutoConfigure: true, PublicURL: tc.publicURL},
			}

			err := c.Validate()
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("Validate() = %v, want error containing %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() = %v", err)
			}
			if got := c.Streaming.Routes[1].PublicURL; got != tc.publicURL {
				t.Fatalf("Validate() changed route public_url to %q, want %q", got, tc.publicURL)
			}

			warnings := strings.Join(c.Warnings(), "\n")
			gotWarning := strings.Contains(warnings, "Private log streaming requires")
			if gotWarning != tc.wantWarning {
				t.Fatalf("Warnings() = %q, private HTTP warning = %t, want %t", warnings, gotWarning, tc.wantWarning)
			}
		})
	}
}

func TestValidateNodeMetricsRequiresTargetURL(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n      - instance: nodeA\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: enabled node_metrics target without url")
	}
	if !strings.Contains(err.Error(), "node_metrics") || !strings.Contains(err.Error(), "url") {
		t.Errorf("error %q should mention node_metrics + url", err.Error())
	}
}

func TestValidateNodeMetricsDisabledIgnoresTargets(t *testing.T) {
	// A disabled scraper with an empty-URL target must not fail validation.
	const y = "collectors:\n  node_metrics:\n    enabled: false\n    targets:\n      - instance: nodeA\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("disabled node_metrics should not validate targets: %v", err)
	}
}

func TestValidateNodeMetricsValidWithURL(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n      - url: http://100.64.0.1:5252/metrics\n        instance: nodeA\n        labels: { role: relay }\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("node_metrics with a url should be valid: %v", err)
	}
}

// TestValidateNodeMetricsRejectsDuplicateTargetIdentity guards the #199 uniqueness
// rule: two static targets that resolve to the same effective identity (normalized
// URL + node-identity label) are rejected, since they scrape one endpoint twice
// under one identity and would corrupt each other's counter delta baseline.
func TestValidateNodeMetricsRejectsDuplicateTargetIdentity(t *testing.T) {
	// Same URL, same explicit instance -> identical identity -> rejected.
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n" +
		"      - url: http://100.64.0.1:5252/metrics\n        instance: nodeA\n" +
		"      - url: http://100.64.0.1:5252/metrics\n        instance: nodeA\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: two static targets with the same identity")
	}
	if !strings.Contains(err.Error(), "node_metrics") || !strings.Contains(err.Error(), "identity") {
		t.Errorf("error %q should mention node_metrics + identity", err.Error())
	}
}

// TestValidateNodeMetricsRejectsDuplicateURLDefaultInstance: two targets sharing a
// URL and BOTH leaving instance empty collide, because the effective instance is
// derived from the (shared) URL host:port.
func TestValidateNodeMetricsRejectsDuplicateURLDefaultInstance(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n" +
		"      - url: http://100.64.0.1:5252/metrics\n" +
		"      - url: HTTP://100.64.0.1:5252/metrics\n" // scheme-case-only difference still collides
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "identity") {
		t.Fatalf("err = %v, want a duplicate-identity error (normalized URLs collide)", err)
	}
}

// TestValidateNodeMetricsAllowsSameURLDistinctInstances: two targets on the SAME URL
// but with DIFFERENT instances are legitimately distinct (e.g. one verify-on and one
// skip-verify HTTPS scrape) and must validate.
func TestValidateNodeMetricsAllowsSameURLDistinctInstances(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n" +
		"      - url: https://100.64.0.1:5252/metrics\n        instance: verify\n" +
		"      - url: https://100.64.0.1:5252/metrics\n        instance: skip\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("same URL with distinct instances should validate: %v", err)
	}
}

func TestValidateNodeMetricsDiscoveryRejectsBadScheme(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      scheme: ftp\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "scheme") {
		t.Fatalf("err = %v, want a scheme error", err)
	}
}

func TestValidateNodeMetricsDiscoveryRejectsBadPort(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      port: 70000\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "port") {
		t.Fatalf("err = %v, want a port error", err)
	}
}

func TestValidateNodeMetricsDiscoveryPortOverrides(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "out of range",
			yaml: "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      port_overrides:\n        \"tag:k8s-operator\": [9002, 0]\n",
			want: `port_overrides["tag:k8s-operator"]`,
		},
		{
			name: "empty list",
			yaml: "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      port_overrides:\n        \"tag:k8s-operator\": []\n",
			want: `port_overrides["tag:k8s-operator"]`,
		},
		{
			name: "malformed tag",
			yaml: "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      port_overrides:\n        operator: [9002]\n",
			want: `port_overrides["operator"]`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := loadErr(t, tc.yaml)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want an error naming %s", err, tc.want)
			}
		})
	}
}

func TestValidateNodeMetricsDiscoveryAcceptsPortOverrides(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      port_overrides:\n        \"tag:k8s-operator\": [1, 9002, 65535]\n"
	if err := loadErr(t, y); err != nil {
		t.Fatalf("valid port overrides should be accepted: %v", err)
	}
}

func TestValidateNodeMetricsDiscoveryRejectsBadAddressOrder(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      address_order: ipv9\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "address_order") {
		t.Fatalf("err = %v, want an address_order error", err)
	}
}

func TestValidateNodeMetricsDiscoveryRejectsBadInstanceSource(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      instance_source: fqdn\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "instance_source") {
		t.Fatalf("err = %v, want an instance_source error", err)
	}
}

func TestValidateNodeMetricsDiscoveryEnabledZeroTargetsValid(t *testing.T) {
	// Discovery enabled with NO static targets is valid: discovery is another way
	// to obtain targets.
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets: []\n    discovery:\n      enabled: true\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("discovery-enabled with zero static targets should be valid: %v", err)
	}
}

func TestValidateNodeMetricsRejectsBadLimits(t *testing.T) {
	cases := []struct {
		name string
		yaml string
		want string
	}{
		{
			name: "max_response_bytes",
			yaml: "collectors:\n  node_metrics:\n    enabled: true\n    max_response_bytes: 0\n    targets:\n      - url: http://x:5252/metrics\n",
			want: "max_response_bytes",
		},
		{
			name: "max_samples",
			yaml: "collectors:\n  node_metrics:\n    enabled: true\n    max_samples: 0\n    targets:\n      - url: http://x:5252/metrics\n",
			want: "max_samples",
		},
		{
			name: "discovery_max_targets",
			yaml: "collectors:\n  node_metrics:\n    enabled: true\n    discovery:\n      enabled: true\n      max_targets: 0\n",
			want: "max_targets",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := loadErr(t, tc.yaml)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want mention %s", err, tc.want)
			}
		})
	}
}

func TestValidateNodeMetricsRejectsBadMetricAllowRegex(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n      - url: http://x:5252/metrics\n    metric_allow:\n      - \"node_(\"\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: invalid regex in metric_allow")
	}
	if !strings.Contains(err.Error(), "metric_allow") {
		t.Errorf("error %q should mention metric_allow", err.Error())
	}
}

func TestValidateNodeMetricsRejectsBadMetricDenyRegex(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n      - url: http://x:5252/metrics\n    metric_deny:\n      - \"*\"\n"
	err := loadErr(t, y)
	if err == nil {
		t.Fatal("expected error: invalid regex in metric_deny")
	}
	if !strings.Contains(err.Error(), "metric_deny") {
		t.Errorf("error %q should mention metric_deny", err.Error())
	}
}

func TestValidateNodeMetricsValidFilters(t *testing.T) {
	const y = "collectors:\n  node_metrics:\n    enabled: true\n    targets:\n      - url: http://x:5252/metrics\n    metric_allow:\n      - \"node_.*\"\n    metric_deny:\n      - \"node_secret_.*\"\n    drop_labels:\n      - region\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("valid metric filters should be accepted: %v", err)
	}
}

func TestValidateNodeMetricsDisabledIgnoresBadRegex(t *testing.T) {
	// Filter validation is gated on Enabled: a disabled scraper with an invalid
	// regex must not fail validation.
	const y = "collectors:\n  node_metrics:\n    enabled: false\n    metric_allow:\n      - \"node_(\"\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("disabled node_metrics should not validate metric_allow regex: %v", err)
	}
}

func TestValidateReverseDNSRejectsBadServer(t *testing.T) {
	const y = "enrichment:\n  reverse_dns:\n    enabled: true\n    server: not-an-ip\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "reverse_dns.server") {
		t.Fatalf("err = %v, want a reverse_dns.server error", err)
	}
}

func TestValidateReverseDNSAcceptsIPServers(t *testing.T) {
	for _, s := range []string{"", "10.0.0.53", "1.1.1.1:53", "2001:db8::1"} {
		y := "enrichment:\n  reverse_dns:\n    enabled: true\n    server: \"" + s + "\"\n"
		if err := loadErr(t, y); err != nil {
			t.Errorf("reverse_dns.server %q should be valid: %v", s, err)
		}
	}
}

func TestValidateReverseDNSRejectsZeroMaxEntries(t *testing.T) {
	const y = "enrichment:\n  reverse_dns:\n    enabled: true\n    max_entries: 0\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "max_entries") {
		t.Fatalf("err = %v, want a max_entries error", err)
	}
}

// A negative stale window is not "disabled" — it would make every positive
// entry unservable the moment it was written, silently turning PTR enrichment
// off while the config still says it is on (#297). Zero is the way to disable
// stale serving.
func TestValidateReverseDNSRejectsNegativeStaleTTL(t *testing.T) {
	const y = "enrichment:\n  reverse_dns:\n    enabled: true\n    stale_ttl: -1s\n"
	err := loadErr(t, y)
	if err == nil || !strings.Contains(err.Error(), "stale_ttl") {
		t.Fatalf("err = %v, want a stale_ttl error", err)
	}
}

func TestValidateReverseDNSAcceptsZeroStaleTTL(t *testing.T) {
	const y = "enrichment:\n  reverse_dns:\n    enabled: true\n    stale_ttl: 0s\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("stale_ttl: 0 disables stale serving and must be valid: %v", err)
	}
}

func TestValidateReverseDNSDisabledIgnoresBadServer(t *testing.T) {
	// Validation is gated on enabled: a disabled block with a bad server is fine.
	const y = "enrichment:\n  reverse_dns:\n    enabled: false\n    server: not-an-ip\n"
	if err := loadErr(t, y); err != nil {
		t.Errorf("disabled reverse_dns should not validate server: %v", err)
	}
}

// The advisory fires only when reverse_dns.enabled=true AND
// cardinality.flow.node_dims=true (the sole combination where PTR names inflate
// flow-METRIC cardinality). With node_dims=false the names land on flow LOGS
// only, so there must be no warning; and an operator who has sized metric_limit
// can set acknowledge_cardinality=true to silence it.
func TestWarnings_ReverseDNSCardinality(t *testing.T) {
	c := config.Default()
	c.Admin.Enabled = false  // isolate: admin is on by default and its wildcard-bind advisory is unrelated here
	c.Flows.Enabled = false  // ...and turning admin off makes the flow view unreachable, which is its own advisory
	c.Events.Enabled = false // ...same for the event explorer (#300)
	if w := c.Warnings(); len(w) != 0 {
		t.Fatalf("default Warnings = %v, want none", w)
	}

	// enabled + node_dims=true (default) + not acknowledged => advisory.
	c.Enrichment.ReverseDNS.Enabled = true
	if !c.Cardinality.Flow.NodeDims {
		t.Fatal("precondition: node_dims should default to true")
	}
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "reverse_dns") || !strings.Contains(strings.ToLower(w), "cardinalit") {
		t.Errorf("reverse_dns warning %q should mention reverse_dns and cardinality", w)
	}

	// enabled + node_dims=false => names on logs only, no metric cardinality cost => no advisory.
	c = config.Default()
	c.Enrichment.ReverseDNS.Enabled = true
	c.Cardinality.Flow.NodeDims = false
	if w := strings.Join(c.Warnings(), "\n"); strings.Contains(w, "reverse_dns.enabled=true") {
		t.Errorf("reverse_dns with node_dims=false must NOT warn; got %q", w)
	}

	// enabled + node_dims=true + acknowledge_cardinality=true => silenced.
	c = config.Default()
	c.Enrichment.ReverseDNS.Enabled = true
	c.Enrichment.ReverseDNS.AcknowledgeCardinality = true
	if w := strings.Join(c.Warnings(), "\n"); strings.Contains(w, "reverse_dns.enabled=true") {
		t.Errorf("acknowledge_cardinality=true must silence the advisory; got %q", w)
	}
}

func TestValidateRejectsBadFlowMetricsMode(t *testing.T) {
	err := loadErr(t, "cardinality:\n  flow:\n    metrics_mode: telepathy\n")
	if err == nil || !strings.Contains(err.Error(), "metrics_mode") {
		t.Fatalf("err = %v, want a metrics_mode error", err)
	}
}

func TestValidateAcceptsAllFlowMetricsModes(t *testing.T) {
	for _, m := range []string{"all", "rollup", "both"} {
		if err := loadErr(t, "cardinality:\n  flow:\n    metrics_mode: "+m+"\n"); err != nil {
			t.Errorf("flow.metrics_mode %q should be valid: %v", m, err)
		}
	}
}

func TestValidateRejectsNegativeRollupTopN(t *testing.T) {
	err := loadErr(t, "cardinality:\n  flow:\n    rollup_top_n: -1\n")
	if err == nil || !strings.Contains(err.Error(), "rollup_top_n") {
		t.Fatalf("err = %v, want a rollup_top_n error", err)
	}
}

func TestValidateAcceptsZeroRollupTopN(t *testing.T) {
	// 0 is valid and selects the in-code default at construction time.
	if err := loadErr(t, "cardinality:\n  flow:\n    rollup_top_n: 0\n"); err != nil {
		t.Errorf("cardinality.flow.rollup_top_n: 0 should be valid (selects default): %v", err)
	}
}

func TestVersionChecksDefaults(t *testing.T) {
	c := config.Default()
	if !c.VersionChecks.Self.Enabled {
		t.Error("version_checks.self.enabled should default true")
	}
	if !c.VersionChecks.Devices.Enabled {
		t.Error("version_checks.devices.enabled should default true")
	}
	if c.VersionChecks.Devices.OutdatedMinorThreshold != 3 {
		t.Errorf("outdated_minor_threshold default = %d want 3", c.VersionChecks.Devices.OutdatedMinorThreshold)
	}
	if c.VersionChecks.CacheTTL.D() != time.Hour {
		t.Errorf("cache_ttl default = %s want 1h", c.VersionChecks.CacheTTL.D())
	}
	if c.VersionChecks.Timeout.D() != 10*time.Second {
		t.Errorf("timeout default = %s want 10s", c.VersionChecks.Timeout.D())
	}
}

func TestVersionChecksValidate(t *testing.T) {
	c := config.Default()
	c.VersionChecks.CacheTTL = config.Duration(time.Minute) // below 5m floor
	if err := c.Validate(); err == nil {
		t.Error("cache_ttl below floor: want error")
	}

	c = config.Default()
	c.VersionChecks.Devices.OutdatedMinorThreshold = 0
	if err := c.Validate(); err == nil {
		t.Error("outdated_minor_threshold < 1: want error")
	}

	c = config.Default()
	c.VersionChecks.Timeout = config.Duration(0)
	if err := c.Validate(); err == nil {
		t.Error("timeout <= 0: want error")
	}
}

func TestVersionChecksWarning(t *testing.T) {
	c := config.Default()
	c.Collectors.Devices.Enabled = false // devices check on but collector off
	got := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(got, "version_checks.devices") {
		t.Errorf("expected devices-check-without-collector warning, got: %s", got)
	}
}

// TestValidate_TracingSampler pins the validation of the tracing.sampler enum and
// tracing.sampler_arg range checks.
func TestValidate_TracingSampler(t *testing.T) {
	cfg := config.Default()
	cfg.Tracing.Enabled = true
	cfg.Tracing.Sampler = "bogus"
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for invalid tracing.sampler")
	}
	cfg.Tracing.Sampler = "traceidratio"
	cfg.Tracing.SamplerArg = 1.5
	if err := cfg.Validate(); err == nil {
		t.Fatal("expected error for tracing.sampler_arg out of [0,1]")
	}
	cfg.Tracing.SamplerArg = 0.5
	if err := cfg.Validate(); err != nil {
		t.Fatalf("valid tracing config rejected: %v", err)
	}
}

// TestWarnings_TracingZeroRatio pins the advisory that fires when tracing is
// enabled with a ratio sampler set to 0 (no spans will be recorded).
func TestWarnings_TracingZeroRatio(t *testing.T) {
	c := config.Default()
	// Default (disabled tracing) should produce no tracing advisory.
	for _, w := range c.Warnings() {
		if strings.Contains(w, "tracing") {
			t.Fatalf("default config should not warn about tracing; got %q", w)
		}
	}
	// Enabled with parentbased_traceidratio + arg=0 should warn.
	c.Tracing.Enabled = true
	c.Tracing.Sampler = "parentbased_traceidratio"
	c.Tracing.SamplerArg = 0
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "no spans will be recorded") {
		t.Errorf("zero ratio should warn about no spans; got %q", w)
	}
	// Non-zero ratio: no warning.
	c.Tracing.SamplerArg = 0.5
	for _, warn := range c.Warnings() {
		if strings.Contains(warn, "no spans will be recorded") {
			t.Errorf("non-zero ratio should not warn about no spans; got %q", warn)
		}
	}
}

func TestValidateHeadscaleRequiresURLAndKey(t *testing.T) {
	c := config.Default()
	c.Provider = "headscale"
	c.Headscale = config.HeadscaleConfig{} // missing url + api_key
	if err := c.Validate(); err == nil {
		t.Fatal("expected error: headscale requires url + api_key")
	}
	c.Headscale.URL = "https://hs.example.org"
	c.Headscale.APIKey = "k"
	// The wipe above also zeroed max_response_bytes, which Validate rejects on
	// its own (#488) — restore the default so this test still exercises only the
	// url/api_key requirement it is named for.
	c.Headscale.MaxResponseBytes = config.Default().Headscale.MaxResponseBytes
	if err := c.Validate(); err != nil {
		t.Fatalf("valid headscale config should pass: %v", err)
	}
}

func TestValidateRejectsUnknownProvider(t *testing.T) {
	c := config.Default()
	c.Provider = "wireguard"
	if err := c.Validate(); err == nil {
		t.Fatal("expected error for unknown provider")
	}
}

func TestProviderInactiveCollectors(t *testing.T) {
	c := config.Default()
	if got := c.ProviderInactiveCollectors(); len(got) != 0 {
		t.Fatalf("tailscale inactive collectors = %v", got)
	}
	c.Provider = "headscale"
	want := []string{"flowlogs", "auditlogs", "settings", "dns", "contacts", "webhooks", "posture_integrations", "log_stream", "oauth_apps", "services"}
	if got := c.ProviderInactiveCollectors(); !slices.Equal(got, want) {
		t.Errorf("headscale inactive collectors = %v, want %v", got, want)
	}
	c.Collectors.Flowlogs.Source = "objectstore"
	c.Collectors.Auditlogs.Source = "objectstore"
	c.Collectors.Services.Enabled = false
	want = []string{"settings", "dns", "contacts", "webhooks", "posture_integrations", "log_stream", "oauth_apps"}
	if got := c.ProviderInactiveCollectors(); !slices.Equal(got, want) {
		t.Errorf("objectstore and disabled collectors = %v, want %v", got, want)
	}
}

func TestPrometheusOpenWildcardWarning(t *testing.T) {
	c := config.Default()
	c.Prometheus.Enabled = true
	c.Prometheus.Listen = ":2112" // wildcard (empty host)
	c.Prometheus.Auth.Token = ""
	found := false
	for _, w := range c.Warnings() {
		if strings.Contains(w, "prometheus.listen") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected open-wildcard prometheus warning, got %v", c.Warnings())
	}
	// A token silences it.
	c.Prometheus.Auth.Token = config.Secret("x")
	for _, w := range c.Warnings() {
		if strings.Contains(w, "prometheus.listen") {
			t.Errorf("token set but warning still present: %q", w)
		}
	}
}

func TestValidatePrometheusDeliveryMode(t *testing.T) {
	t.Run("unknown mode", func(t *testing.T) {
		c := config.Default()
		c.Delivery.Mode = "push"
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "delivery.mode") {
			t.Fatalf("Validate() = %v, want delivery.mode error", err)
		}
	})

	t.Run("explicit OTLP opt-in needs an endpoint", func(t *testing.T) {
		c := config.Default()
		c.Delivery.Mode = "prometheus"
		enabled := true
		c.OTLP.Metrics.Enabled = &enabled
		if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "otlp.metrics.endpoint") {
			t.Fatalf("Validate() = %v, want explicit metrics endpoint error", err)
		}
		c.OTLP.Metrics.Endpoint = "https://metrics.example/otlp"
		if err := c.Validate(); err != nil {
			t.Fatalf("explicit metrics endpoint should opt back in: %v", err)
		}
	})
}

func TestPrometheusListenConflict(t *testing.T) {
	c := config.Default()
	c.Admin.Enabled = true
	c.Admin.Listen = ":9090"
	c.Prometheus.Enabled = true
	c.Prometheus.Listen = ":9090"
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "prometheus.listen") {
		t.Fatalf("expected admin/prometheus listen-conflict error, got %v", err)
	}
	// Distinct listeners: the conflict error must be gone (other unrelated Validate
	// rules are out of scope here, so assert only that THIS error disappears).
	c.Prometheus.Listen = ":2112"
	if err := c.Validate(); err != nil && strings.Contains(err.Error(), "prometheus.listen") {
		t.Fatalf("distinct listeners still report a prometheus.listen conflict: %v", err)
	}
}

func TestWarnsOnNodeMetricsWithUnlimitedCardinality(t *testing.T) {
	cfg := config.Default()
	cfg.Collectors.NodeMetrics.Enabled = true
	cfg.Cardinality.MetricLimit = 0 // unlimited
	if !slices.ContainsFunc(cfg.Warnings(), func(w string) bool {
		return strings.Contains(w, "node_metrics") && strings.Contains(w, "metric_limit")
	}) {
		t.Errorf("want node_metrics/metric_limit advisory, got %q", cfg.Warnings())
	}
	cfg.Cardinality.MetricLimit = 10000
	if slices.ContainsFunc(cfg.Warnings(), func(w string) bool {
		return strings.Contains(w, "node_metrics") && strings.Contains(w, "metric_limit")
	}) {
		t.Errorf("limit set: advisory must not fire")
	}
}

// TestValidateOTLPMetricIntervalMustBePositive pins the hard error that fires
// when otlp.metric_interval is zero or negative. A zero-duration interval
// passed to time.NewTicker panics at runtime, so Validate() must catch it.
func TestValidateOTLPMetricIntervalMustBePositive(t *testing.T) {
	cases := []struct {
		name  string
		value time.Duration
	}{
		{"zero", 0},
		{"negative", -1 * time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			c.OTLP.MetricInterval = config.Duration(tc.value)
			err := c.Validate()
			if err == nil {
				t.Fatalf("metric_interval=%v: expected Validate() error, got nil", tc.value)
			}
			if !strings.Contains(err.Error(), "metric_interval") {
				t.Errorf("error %q should mention metric_interval", err.Error())
			}
		})
	}

	// A positive value must not error.
	c := config.Default()
	c.OTLP.MetricInterval = config.Duration(30 * time.Second)
	if err := c.Validate(); err != nil {
		t.Errorf("positive metric_interval should be valid: %v", err)
	}
}

func TestValidateOTLPMetricExportBatchSizeMustBePositive(t *testing.T) {
	for _, value := range []int{0, -1} {
		c := config.Default()
		c.OTLP.MetricExportBatchSize = value
		err := c.Validate()
		if err == nil {
			t.Fatalf("metric_export_batch_size=%d: expected Validate() error, got nil", value)
		}
		if !strings.Contains(err.Error(), "metric_export_batch_size") {
			t.Errorf("error %q should mention metric_export_batch_size", err.Error())
		}
	}

	c := config.Default()
	c.OTLP.MetricExportBatchSize = 1
	if err := c.Validate(); err != nil {
		t.Errorf("positive metric_export_batch_size should be valid: %v", err)
	}
}

// --- Issue #52: config validation gaps ---

// TestValidate_StreamSourceNeedsStreaming pins #52(a): source: stream with the
// stream receiver disabled has no ingestion path, and source: stream is dead in
// multi-tailnet mode. Both must be rejected; source: both stays valid.
func TestValidate_StreamSourceNeedsStreaming(t *testing.T) {
	c := config.Default()
	c.Collectors.Auditlogs.Source = "stream"
	c.Streaming.Enabled = false
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "auditlogs") {
		t.Fatalf("source=stream + streaming disabled: want error naming auditlogs, got %v", err)
	}
	// With streaming enabled it is valid.
	c.Streaming.Enabled = true
	c.Streaming.Token = "test-token"
	if err := c.Validate(); err != nil {
		t.Errorf("source=stream + streaming enabled: unexpected error %v", err)
	}
	// Multi-tailnet: source=stream rejected even though streaming.enabled can't be on.
	// (Leave the default top-level tailscale block — Tailnet "-" coexists with the
	// list — so the top-level auth-method check passes and we reach the source rule.)
	c = config.Default()
	c.Tailnets = []config.TailnetConfig{
		{Name: "a.example.com", Auth: config.TailscaleAuth{Method: "oauth"}},
		{Name: "b.example.com", Auth: config.TailscaleAuth{Method: "oauth"}},
	}
	c.Collectors.Flowlogs.Source = "stream"
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "multi-tailnet") {
		t.Fatalf("source=stream in multi mode: want multi-tailnet error, got %v", err)
	}
	// source: both is not affected.
	c = config.Default()
	c.Collectors.Flowlogs.Source = "both"
	if err := c.Validate(); err != nil {
		t.Errorf("source=both: unexpected error %v", err)
	}
}

// TestValidate_OTLPHTTPEndpointShape pins #52(b): under protocol: http or
// http/protobuf a scheme-less host:port endpoint silently zeroes the exporter,
// so it must be rejected the way the grpc shape is.
func TestValidate_OTLPHTTPEndpointShape(t *testing.T) {
	for _, proto := range []string{"http", "http/protobuf"} {
		t.Run(proto, func(t *testing.T) {
			c := config.Default()
			c.OTLP.Protocol = proto
			c.OTLP.Endpoint = "otlp-gateway-prod-us-central-0.grafana.net:443" // grpc shape
			if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "otlp.endpoint") {
				t.Fatalf("grpc-shaped endpoint under %s: want otlp.endpoint error, got %v", proto, err)
			}
			c.OTLP.Endpoint = "https://otlp-gateway-prod-us-central-0.grafana.net/otlp"
			if err := c.Validate(); err != nil {
				t.Errorf("valid %s URL endpoint: unexpected error %v", proto, err)
			}
			c.OTLP.Endpoint = ""
			if err := c.Validate(); err == nil {
				t.Errorf("empty endpoint under %s: want error, got nil", proto)
			}
		})
	}
}

func TestValidate_PerSignalOTLPProtocolAndEndpoint(t *testing.T) {
	signals := []struct {
		name string
		get  func(*config.Config) *config.OTLPSignalConfig
	}{
		{"metrics", func(c *config.Config) *config.OTLPSignalConfig { return &c.OTLP.Metrics }},
		{"logs", func(c *config.Config) *config.OTLPSignalConfig { return &c.OTLP.Logs }},
		{"traces", func(c *config.Config) *config.OTLPSignalConfig { return &c.OTLP.Traces }},
	}

	for _, sig := range signals {
		t.Run(sig.name, func(t *testing.T) {
			t.Run("accepts http/protobuf inheriting valid URL endpoint", func(t *testing.T) {
				c := config.Default()
				sig.get(c).Protocol = "http/protobuf"
				if err := c.Validate(); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})

			t.Run("accepts http/protobuf over grpc global when signal sets URL endpoint", func(t *testing.T) {
				c := config.Default()
				c.OTLP.Protocol = "grpc"
				c.OTLP.Endpoint = "collector.example.invalid:4317"
				s := sig.get(c)
				s.Protocol = "http/protobuf"
				s.Endpoint = "https://signal.example.invalid/otlp"
				if err := c.Validate(); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
			})

			t.Run("rejects unknown per-signal protocol", func(t *testing.T) {
				c := config.Default()
				sig.get(c).Protocol = "carrier-pigeon"
				err := c.Validate()
				if err == nil || !strings.Contains(err.Error(), "otlp."+sig.name+".protocol") {
					t.Fatalf("want otlp.%s.protocol error, got %v", sig.name, err)
				}
			})

			t.Run("rejects grpc-shaped endpoint with http/protobuf", func(t *testing.T) {
				c := config.Default()
				s := sig.get(c)
				s.Protocol = "http/protobuf"
				s.Endpoint = "collector.example.invalid:4317"
				err := c.Validate()
				if err == nil || !strings.Contains(err.Error(), "otlp."+sig.name+".endpoint") {
					t.Fatalf("want otlp.%s.endpoint error, got %v", sig.name, err)
				}
			})

			t.Run("rejects inherited grpc endpoint with http/protobuf override", func(t *testing.T) {
				c := config.Default()
				c.OTLP.Protocol = "grpc"
				c.OTLP.Endpoint = "collector.example.invalid:4317"
				sig.get(c).Protocol = "http/protobuf"
				err := c.Validate()
				if err == nil || !strings.Contains(err.Error(), "otlp."+sig.name+".endpoint") {
					t.Fatalf("want otlp.%s.endpoint error, got %v", sig.name, err)
				}
			})

			t.Run("rejects URL endpoint with per-signal grpc override", func(t *testing.T) {
				c := config.Default()
				s := sig.get(c)
				s.Protocol = "grpc"
				s.Endpoint = "https://signal.example.invalid/otlp"
				err := c.Validate()
				if err == nil || !strings.Contains(err.Error(), "otlp."+sig.name+".endpoint") {
					t.Fatalf("want otlp.%s.endpoint error, got %v", sig.name, err)
				}
			})

			t.Run("rejects inherited URL endpoint with per-signal grpc override", func(t *testing.T) {
				c := config.Default()
				sig.get(c).Protocol = "grpc"
				err := c.Validate()
				if err == nil || !strings.Contains(err.Error(), "otlp."+sig.name+".endpoint") {
					t.Fatalf("want otlp.%s.endpoint error, got %v", sig.name, err)
				}
			})
		})
	}
}

// TestValidate_WindowTiming pins #52(c)/(d): a zero/negative initial_lookback
// permanently stalls a window collector, and a negative lag skips records.
func TestValidate_WindowTiming(t *testing.T) {
	c := config.Default()
	c.Collectors.Flowlogs.InitialLookback = config.Duration(0)
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "initial_lookback") {
		t.Fatalf("initial_lookback=0: want error, got %v", err)
	}
	c = config.Default()
	c.Collectors.Auditlogs.Lag = config.Duration(-1)
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "lag") {
		t.Fatalf("negative lag: want error, got %v", err)
	}
}

// TestValidate_MaxWindowLEInterval pins #202: a positive max_window <= interval
// can never catch up (catch-up advances at most max_window per tick, so a
// backlogged poller falls further behind every tick without bound). Since the
// next major release this is a hard Validate() error, not just a Warnings()
// advisory — equality and below both reject, above and the zero/negative
// no-cap sentinel both stay valid. Covers both flowlogs and auditlogs, and
// confirms a stream-only collector is unaffected by the check.
func TestValidate_MaxWindowLEInterval(t *testing.T) {
	cases := []struct {
		name      string
		maxWindow time.Duration
		interval  time.Duration
		wantErr   bool
	}{
		{"equal", time.Hour, time.Hour, true},
		{"below", 30 * time.Second, time.Minute, true},
		{"above", 2 * time.Hour, time.Hour, false},
		{"zero_no_cap", 0, time.Hour, false},
		{"negative_no_cap", -1, time.Hour, false},
	}

	for _, tc := range cases {
		t.Run("flowlogs_"+tc.name, func(t *testing.T) {
			c := config.Default()
			c.Collectors.Flowlogs.Interval = config.Duration(tc.interval)
			c.Collectors.Flowlogs.MaxWindow = config.Duration(tc.maxWindow)
			err := c.Validate()
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "flowlogs") || !strings.Contains(err.Error(), "max_window") {
					t.Fatalf("maxWindow=%v interval=%v: want a flowlogs max_window error, got %v", tc.maxWindow, tc.interval, err)
				}
			} else if err != nil {
				t.Errorf("maxWindow=%v interval=%v: unexpected error %v", tc.maxWindow, tc.interval, err)
			}
		})
		t.Run("auditlogs_"+tc.name, func(t *testing.T) {
			c := config.Default()
			c.Collectors.Auditlogs.Interval = config.Duration(tc.interval)
			c.Collectors.Auditlogs.MaxWindow = config.Duration(tc.maxWindow)
			err := c.Validate()
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "auditlogs") || !strings.Contains(err.Error(), "max_window") {
					t.Fatalf("maxWindow=%v interval=%v: want an auditlogs max_window error, got %v", tc.maxWindow, tc.interval, err)
				}
			} else if err != nil {
				t.Errorf("maxWindow=%v interval=%v: unexpected error %v", tc.maxWindow, tc.interval, err)
			}
		})
	}

	// A stream-only collector never runs the poller, so the check must not
	// apply even with a guaranteed-bad max_window/interval pair.
	c := config.Default()
	c.Streaming.Enabled = true
	c.Streaming.Token = "test-token"
	c.Collectors.Flowlogs.Source = "stream"
	c.Collectors.Flowlogs.Interval = config.Duration(time.Hour)
	c.Collectors.Flowlogs.MaxWindow = config.Duration(time.Hour)
	if err := c.Validate(); err != nil {
		t.Errorf("source=stream: max_window<=interval must not error, got %v", err)
	}

	// The condition must no longer surface as a Warnings() advisory (avoid
	// double-reporting the same thing as both an error and a warning).
	c = config.Default()
	c.Collectors.Flowlogs.Interval = config.Duration(2 * time.Hour)
	c.Collectors.Flowlogs.MaxWindow = config.Duration(time.Hour)
	for _, w := range c.Warnings() {
		if strings.Contains(w, "max_window") {
			t.Errorf("max_window<=interval should no longer be a Warnings() advisory (it's a Validate() error now); got %q", w)
		}
	}
}

func TestValidate_FlowlogsReplayBounds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		source   string
		overlap  time.Duration
		capacity int
		wantErr  string
	}{
		{name: "disabled", source: "poll", overlap: 0, capacity: 0},
		{name: "minimum capacity", source: "poll", overlap: time.Second, capacity: 1},
		{name: "maximum bounds", source: "poll", overlap: time.Hour, capacity: 1048576},
		{name: "negative overlap", source: "poll", overlap: -time.Second, capacity: 1, wantErr: "replay_overlap"},
		{name: "overlap too large", source: "poll", overlap: time.Hour + time.Second, capacity: 1, wantErr: "replay_overlap"},
		{name: "zero capacity while enabled", source: "poll", overlap: time.Minute, capacity: 0, wantErr: "replay_seen_capacity"},
		{name: "capacity too large", source: "poll", overlap: time.Minute, capacity: 1048577, wantErr: "replay_seen_capacity"},
		{name: "stream ignores poll replay fields", source: "stream", overlap: -time.Second, capacity: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			c.Collectors.Flowlogs.Source = tc.source
			if tc.source == "stream" {
				c.Streaming.Enabled = true
				c.Streaming.Token = "test-token"
			}
			c.Collectors.Flowlogs.ReplayOverlap = config.Duration(tc.overlap)
			c.Collectors.Flowlogs.ReplaySeenCapacity = tc.capacity
			err := c.Validate()
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("Validate() error = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("Validate() error = %v, want error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidate_FlowStoreFutureSkew(t *testing.T) {
	for _, tc := range []struct {
		name    string
		skew    time.Duration
		wantErr bool
	}{
		{name: "zero", skew: 0},
		{name: "bounded", skew: time.Hour},
		{name: "negative", skew: -time.Second, wantErr: true},
		{name: "too large", skew: time.Hour + time.Second, wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			c.Flows.MaxFutureSkew = config.Duration(tc.skew)
			err := c.Validate()
			if tc.wantErr && (err == nil || !strings.Contains(err.Error(), "flows.max_future_skew")) {
				t.Fatalf("Validate() error = %v, want flows.max_future_skew error", err)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("Validate() error = %v, want nil", err)
			}
		})
	}
}

// TestValidate_ListenerCollisions pins #52(f): all four HTTP listeners are
// bind-collision checked, not just admin/prometheus.
func TestValidate_ListenerCollisions(t *testing.T) {
	c := config.Default()
	c.Streaming.Enabled = true
	c.Webhook.Enabled = true
	c.Streaming.Listen = ":8088"
	c.Webhook.Listen = ":8088"
	err := c.Validate()
	if err == nil || !strings.Contains(err.Error(), "streaming.listen") || !strings.Contains(err.Error(), "webhook.listen") {
		t.Fatalf("streaming/webhook listen collision: want error naming both, got %v", err)
	}
}

// TestValidate_AdminTLSBothOrNeither pins #170: admin.tls.cert_file and
// admin.tls.key_file are both-or-neither — setting only one is a hard error
// naming both keys.
func TestValidate_AdminTLSBothOrNeither(t *testing.T) {
	c := config.Default()
	c.Admin.TLS.CertFile = "/does/not/matter.crt"
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error: admin.tls.cert_file set without admin.tls.key_file")
	}
	if !strings.Contains(err.Error(), "admin.tls.cert_file") || !strings.Contains(err.Error(), "admin.tls.key_file") {
		t.Errorf("error %q should name both admin.tls.cert_file and admin.tls.key_file", err.Error())
	}

	c = config.Default()
	c.Admin.TLS.KeyFile = "/does/not/matter.key"
	err = c.Validate()
	if err == nil {
		t.Fatal("expected error: admin.tls.key_file set without admin.tls.cert_file")
	}
	if !strings.Contains(err.Error(), "admin.tls.cert_file") || !strings.Contains(err.Error(), "admin.tls.key_file") {
		t.Errorf("error %q should name both admin.tls.cert_file and admin.tls.key_file", err.Error())
	}
}

// TestValidate_PrometheusTLSBothOrNeither mirrors
// TestValidate_AdminTLSBothOrNeither for the prometheus.tls block.
func TestValidate_PrometheusTLSBothOrNeither(t *testing.T) {
	c := config.Default()
	c.Prometheus.TLS.CertFile = "/does/not/matter.crt"
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error: prometheus.tls.cert_file set without prometheus.tls.key_file")
	}
	if !strings.Contains(err.Error(), "prometheus.tls.cert_file") || !strings.Contains(err.Error(), "prometheus.tls.key_file") {
		t.Errorf("error %q should name both prometheus.tls.cert_file and prometheus.tls.key_file", err.Error())
	}
}

// TestValidate_WebhookTLSBothOrNeither applies the listener TLS contract to
// webhook.tls: a half-configured key pair must fail during config validation,
// before the receiver reaches ListenAndServeTLS.
func TestValidate_WebhookTLSBothOrNeither(t *testing.T) {
	c := config.Default()
	c.Webhook.TLS.CertFile = "/does/not/matter.crt"
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error: webhook.tls.cert_file set without webhook.tls.key_file")
	}
	if !strings.Contains(err.Error(), "webhook.tls.cert_file") || !strings.Contains(err.Error(), "webhook.tls.key_file") {
		t.Errorf("error %q should name both webhook.tls.cert_file and webhook.tls.key_file", err.Error())
	}

	c = config.Default()
	c.Webhook.TLS.KeyFile = "/does/not/matter.key"
	err = c.Validate()
	if err == nil {
		t.Fatal("expected error: webhook.tls.key_file set without webhook.tls.cert_file")
	}
	if !strings.Contains(err.Error(), "webhook.tls.cert_file") || !strings.Contains(err.Error(), "webhook.tls.key_file") {
		t.Errorf("error %q should name both webhook.tls.cert_file and webhook.tls.key_file", err.Error())
	}

	c = config.Default()
	c.Webhook.TLS.CertFile = filepath.Join(t.TempDir(), "missing.crt")
	c.Webhook.TLS.KeyFile = filepath.Join(t.TempDir(), "missing.key")
	err = c.Validate()
	if err == nil || !strings.Contains(err.Error(), "webhook.tls.cert_file") {
		t.Errorf("unreadable webhook TLS pair should fail on webhook.tls.cert_file, got %v", err)
	}
}

// TestValidate_AdminTLSFilesMustBeReadable pins #170: when both admin.tls files
// are set, Validate must confirm they exist and are readable rather than
// deferring the failure to the first ListenAndServeTLS call at startup.
func TestValidate_AdminTLSFilesMustBeReadable(t *testing.T) {
	c := config.Default()
	c.Admin.TLS.CertFile = filepath.Join(t.TempDir(), "missing.crt")
	c.Admin.TLS.KeyFile = filepath.Join(t.TempDir(), "missing.key")
	err := c.Validate()
	if err == nil {
		t.Fatal("expected error: admin.tls cert/key files do not exist")
	}
	if !strings.Contains(err.Error(), "admin.tls.cert_file") {
		t.Errorf("error %q should name admin.tls.cert_file", err.Error())
	}
}

// TestValidate_AdminTLSReadableButUnusableIsRejected pins the contract change in
// #305. This test previously asserted the opposite — that two readable files
// containing "cert" and "key" were VALID — which is what let a /dev/null pair,
// or a cert paired with the wrong key, pass -validate and then fail inside
// ListenAndServeTLS on a goroutine after startup. Readability is necessary and
// nowhere near sufficient; the pair has to load.
func TestValidate_AdminTLSReadableButUnusableIsRejected(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "tls.crt")
	keyPath := filepath.Join(dir, "tls.key")
	if err := os.WriteFile(certPath, []byte("cert"), 0o600); err != nil {
		t.Fatalf("write cert: %v", err)
	}
	if err := os.WriteFile(keyPath, []byte("key"), 0o600); err != nil {
		t.Fatalf("write key: %v", err)
	}
	c := config.Default()
	c.Admin.TLS.CertFile = certPath
	c.Admin.TLS.KeyFile = keyPath
	err := c.Validate()
	if err == nil {
		t.Fatal("readable-but-unparseable TLS files passed validation")
	}
	if !strings.Contains(err.Error(), "admin.tls") {
		t.Errorf("error %q should name admin.tls", err.Error())
	}
}

// TestWarnings_PartialTailnetCredential pins #52(g): a tailnet with exactly one
// half of an OAuth pair set gets an advisory; a both-empty block does not (creds
// legitimately come from env at runtime).
func TestWarnings_PartialTailnetCredential(t *testing.T) {
	c := config.Default()
	c.Tailscale.Auth.Method = "oauth"
	c.Tailscale.Auth.OAuth.ClientID = "id-only"
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "client_secret") {
		t.Fatalf("client_id set, secret empty: want advisory about client_secret, got %q", w)
	}
	// Both empty: no advisory (env-supplied at runtime).
	c = config.Default()
	c.Tailscale.Auth.Method = "oauth"
	for _, ww := range c.Warnings() {
		if strings.Contains(ww, "client_secret") || strings.Contains(ww, "client_id") {
			t.Errorf("both-empty oauth should not warn; got %q", ww)
		}
	}
}

// TestWarnings_HeadscaleReceiversUnsupported pins #117: under provider=headscale,
// streaming/webhook/auto_configure are unsupported and must be flagged, and the
// single-tailnet receiver guard is no longer skipped for headscale.
func TestWarnings_HeadscaleReceiversUnsupported(t *testing.T) {
	c := config.Default()
	c.Provider = "headscale"
	c.Headscale.URL = "https://hs.example.com"
	c.Headscale.APIKey = "hs-key"
	c.Streaming.Enabled = true
	c.Streaming.Token = "test-token"
	c.Streaming.AutoConfigure = true
	c.Streaming.PublicURL = "https://public.example.com" // auto_configure needs it to pass Validate
	c.Webhook.Enabled = true
	c.Webhook.Secret = "test-secret"
	if err := c.Validate(); err != nil {
		t.Fatalf("headscale + receivers should validate (warn, not error): %v", err)
	}
	w := strings.Join(c.Warnings(), "\n")
	for _, want := range []string{"streaming.enabled", "webhook.enabled", "streaming.auto_configure"} {
		if !strings.Contains(w, want) {
			t.Errorf("headscale warnings missing %q; got:\n%s", want, w)
		}
	}
}

// TestValidate_LogLevelEnum pins issue #52-adjacent #106: log_level is documented
// and framed as a validated enum, so Validate() must reject a value outside
// debug/info/warn/error (matching the page's stated Convention) rather than
// silently failing open to info in parseLevel.
func TestValidate_LogLevelEnum(t *testing.T) {
	for _, lvl := range []string{"debug", "info", "warn", "error"} {
		c := config.Default()
		c.LogLevel = lvl
		if err := c.Validate(); err != nil {
			t.Errorf("log_level=%q: unexpected error %v", lvl, err)
		}
	}
	c := config.Default()
	c.LogLevel = "warning" // the classic wrong spelling
	err := c.Validate()
	if err == nil {
		t.Fatalf("log_level=warning: want a validation error, got nil")
	}
	if !strings.Contains(err.Error(), "log_level") {
		t.Errorf("error %q should name log_level", err)
	}
}

// TestWarnings_FlowMetricsModeBoth pins the advisory that both-mode emits the raw
// AND rollup families, so summing them in PromQL double-counts. The default
// (rollup) and all-mode do not warn.
func TestWarnings_FlowMetricsModeBoth(t *testing.T) {
	c := config.Default()
	for _, w := range c.Warnings() {
		if strings.Contains(w, "metrics_mode") {
			t.Fatalf("default (rollup) should not warn about flow.metrics_mode; got %q", w)
		}
	}
	c.Cardinality.Flow.MetricsMode = "both"
	w := strings.Join(c.Warnings(), "\n")
	if !strings.Contains(w, "flow.metrics_mode=both") {
		t.Fatalf("both mode should warn naming flow.metrics_mode=both; got %q", w)
	}
	if !strings.Contains(strings.ToLower(w), "double-count") {
		t.Errorf("both-mode warning should explain double-counting; got %q", w)
	}
}

// TestValidate_WorkloadIdentity pins the #168 auth-method contract: both
// client_id and id_token_file are required, the token file must be readable at
// validate time, and a fully-configured method passes (single and tailnets[]).
func TestValidate_WorkloadIdentity(t *testing.T) {
	tokenPath := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenPath, []byte("jwt"), 0o600); err != nil {
		t.Fatalf("write token: %v", err)
	}

	valid := func() *config.Config {
		c := config.Default()
		c.Tailscale.Auth.Method = "workload_identity"
		c.Tailscale.Auth.WorkloadIdentity.ClientID = "fed-client"
		c.Tailscale.Auth.WorkloadIdentity.IDTokenFile = tokenPath
		return c
	}

	if err := valid().Validate(); err != nil {
		t.Errorf("fully-configured workload_identity should be valid: %v", err)
	}

	c := valid()
	c.Tailscale.Auth.WorkloadIdentity.ClientID = ""
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "workload_identity.client_id") {
		t.Errorf("missing client_id: want error naming workload_identity.client_id, got %v", err)
	}

	c = valid()
	c.Tailscale.Auth.WorkloadIdentity.IDTokenFile = ""
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "workload_identity.id_token_file") {
		t.Errorf("missing id_token_file: want error naming workload_identity.id_token_file, got %v", err)
	}

	c = valid()
	c.Tailscale.Auth.WorkloadIdentity.IDTokenFile = filepath.Join(t.TempDir(), "absent")
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "id_token_file") {
		t.Errorf("unreadable id_token_file: want error naming the path, got %v", err)
	}

	c = config.Default()
	c.Tailscale.Tailnet = "-"
	c.Tailnets = []config.TailnetConfig{{
		Name: "acme.example.com",
		Auth: config.TailscaleAuth{Method: "workload_identity"},
	}}
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "tailnets[0].auth.workload_identity.client_id") {
		t.Errorf("tailnets[] entry missing client_id: want error naming the entry, got %v", err)
	}
}

func TestValidateCardinalityThresholds(t *testing.T) {
	// Critical below warning is rejected.
	c := config.Default()
	c.Cardinality.WarningThreshold = 5000
	c.Cardinality.CriticalThreshold = 1000
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "critical_threshold") {
		t.Errorf("critical < warning: want error naming critical_threshold, got %v", err)
	}

	// Negative label cap is rejected.
	c = config.Default()
	c.Cardinality.LabelValueSampleCap = -1
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "label_value_sample_cap") {
		t.Errorf("negative label cap: want error, got %v", err)
	}

	// Threshold above a positive metric_limit is NOT a hard error (it must not
	// break an existing config that lowered metric_limit) — it is advisory only.
	c = config.Default()
	c.Cardinality.MetricLimit = 1000
	c.Cardinality.WarningThreshold = 500
	c.Cardinality.CriticalThreshold = 2000 // > limit
	if err := c.Validate(); err != nil {
		t.Errorf("threshold above metric_limit should validate (warning only), got %v", err)
	}
	if warns := c.Warnings(); !slices.ContainsFunc(warns, func(s string) bool { return strings.Contains(s, "exceed metric_limit") }) {
		t.Errorf("threshold above metric_limit: want an advisory warning, got %v", warns)
	}

	// All-zero (disabled) is valid.
	c = config.Default()
	c.Cardinality.WarningThreshold = 0
	c.Cardinality.CriticalThreshold = 0
	if err := c.Validate(); err != nil {
		t.Errorf("all-zero thresholds should be valid, got %v", err)
	}
}

// --- URL-embedded credentials (GHSA-qch3-gwff-r6pf, GHSA-jp5c-3282-6882,
// GHSA-h5p7-qj62-m8qx, GHSA-rm3x-hhrj-94v4) ---------------------------------
//
// Every one of these settings has a dedicated secret field for the credential.
// Userinfo in the URL is therefore never necessary, is not honored by the
// exporter/agent in most cases, and survives into logs and the admin status
// surface. Validate() rejects it and names the field to use instead.

const urlCredSecret = "sUpErSeCrEtCrEdEnTiAl"

func TestValidateRejectsURLUserinfo(t *testing.T) {
	cases := []struct {
		name       string
		mutate     func(*config.Config)
		wantSubstr []string // all must appear in the error
	}{
		{
			name: "otlp.endpoint",
			mutate: func(c *config.Config) {
				c.OTLP.Protocol = "http"
				c.OTLP.Endpoint = "https://12345:" + urlCredSecret + "@otlp.example.com/otlp"
			},
			wantSubstr: []string{"otlp.endpoint", "otlp.grafana_cloud", "otlp.headers"},
		},
		{
			name: "profiling.pyroscope.server_address",
			mutate: func(c *config.Config) {
				c.Admin.Enabled = true
				c.Profiling.Pyroscope.Enabled = true
				c.Profiling.Pyroscope.ServerAddress = "https://user:" + urlCredSecret + "@profiles.example.com"
			},
			wantSubstr: []string{"profiling.pyroscope.server_address", "basic_auth_user", "basic_auth_password"},
		},
		{
			name: "collectors.node_metrics.targets[].url",
			mutate: func(c *config.Config) {
				c.Collectors.NodeMetrics.Enabled = true
				c.Collectors.NodeMetrics.Targets = []config.NodeMetricsTarget{
					{URL: "https://ok.example.com/metrics"},
					{URL: "https://u:" + urlCredSecret + "@node.example.com/metrics"},
				}
			},
			wantSubstr: []string{"collectors.node_metrics.targets[1].url", "bearer_token", "headers"},
		},
		{
			name: "streaming.public_url",
			mutate: func(c *config.Config) {
				c.Streaming.Enabled = true
				c.Streaming.AutoConfigure = true
				c.Streaming.PublicURL = "https://u:" + urlCredSecret + "@recv.example.com/services/collector/event"
			},
			wantSubstr: []string{"streaming.public_url", "streaming.token"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := config.Default()
			tc.mutate(c)
			err := c.Validate()
			if err == nil {
				t.Fatalf("expected an error for URL userinfo in %s", tc.name)
			}
			for _, want := range tc.wantSubstr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("error %q should mention %q", err.Error(), want)
				}
			}
			if strings.Contains(err.Error(), urlCredSecret) {
				t.Errorf("error %q echoes the credential back", err.Error())
			}
		})
	}
}

// TestValidateAllowsCredentialFreeURLs is the regression guard on the above: the
// ordinary shapes must keep validating.
func TestValidateAllowsCredentialFreeURLs(t *testing.T) {
	c := config.Default()
	c.OTLP.Protocol = "http"
	c.OTLP.Endpoint = "https://otlp-gateway-prod-us-central-0.grafana.net/otlp"
	c.Admin.Enabled = true
	c.Profiling.Pyroscope.Enabled = true
	c.Profiling.Pyroscope.ServerAddress = "https://profiles-prod-001.grafana.net"
	c.Collectors.NodeMetrics.Enabled = true
	c.Collectors.NodeMetrics.Targets = []config.NodeMetricsTarget{{URL: "http://100.64.0.1:5252/metrics"}}
	c.Streaming.Enabled = true
	c.Streaming.Token = "tok"
	c.Streaming.AutoConfigure = true
	c.Streaming.PublicURL = "https://recv.example.com/services/collector/event"
	if err := c.Validate(); err != nil {
		t.Fatalf("credential-free URLs should validate: %v", err)
	}
}

// TestWarningsFlagsQueryBearingPublicURL: a signed query on the public URL is a
// legitimate reverse-proxy pattern, so it stays allowed — but the operator is
// told it will be handed to Tailscale and must not be a reusable credential
// (GHSA-rm3x-hhrj-94v4).
func TestWarningsFlagsQueryBearingPublicURL(t *testing.T) {
	c := config.Default()
	c.Streaming.Enabled = true
	c.Streaming.Token = "tok"
	c.Streaming.AutoConfigure = true
	c.Streaming.PublicURL = "https://recv.example.com/collect?sig=abc"
	if err := c.Validate(); err != nil {
		t.Fatalf("a query string must not be a hard error: %v", err)
	}
	var found string
	for _, w := range c.Warnings() {
		if strings.Contains(w, "streaming.public_url") {
			found = w
		}
	}
	if found == "" {
		t.Fatalf("expected a warning about the query-bearing public_url, got %v", c.Warnings())
	}
	if strings.Contains(found, "sig=abc") {
		t.Errorf("warning %q echoes the query value", found)
	}
}

func TestValidateRejectsURLUserinfoOnSignalAndGeoIPEndpoints(t *testing.T) {
	const username = "synthetic-user-marker"
	const password = "synthetic-password-marker"
	endpoint := "https://" + username + ":" + password + "@endpoint.example.invalid/otlp"
	for _, tc := range []struct {
		key, remedy string
		set         func(*config.Config)
	}{
		{"otlp.metrics.endpoint", "otlp.metrics.headers", func(c *config.Config) {
			disabled := false
			c.OTLP.Metrics.Enabled = &disabled
			c.OTLP.Metrics.Endpoint = endpoint
		}},
		{"otlp.logs.endpoint", "otlp.logs.headers", func(c *config.Config) {
			disabled := false
			c.OTLP.Logs.Enabled = &disabled
			c.OTLP.Logs.Endpoint = endpoint
		}},
		{"otlp.traces.endpoint", "otlp.traces.headers", func(c *config.Config) {
			disabled := false
			c.OTLP.Traces.Enabled = &disabled
			c.OTLP.Traces.Endpoint = endpoint
		}},
		{"enrichment.geoip.download.endpoint", "license_key", func(c *config.Config) {
			c.Enrichment.GeoIP.Download.Enabled = false
			c.Enrichment.GeoIP.Download.Endpoint = endpoint
		}},
	} {
		t.Run(tc.key, func(t *testing.T) {
			c := config.Default()
			tc.set(c)
			err := c.Validate()
			if err == nil {
				t.Fatal("userinfo accepted")
			}
			if !strings.Contains(err.Error(), tc.key) || !strings.Contains(err.Error(), tc.remedy) {
				t.Fatalf("missing key/remediation: %v", err)
			}
			if strings.Contains(err.Error(), username) || strings.Contains(err.Error(), password) {
				t.Fatal("error disclosed userinfo")
			}
		})
	}
	t.Run("bare grpc and unset", func(t *testing.T) {
		c := config.Default()
		c.OTLP.Metrics.Protocol = "grpc"
		c.OTLP.Metrics.Endpoint = "collector.example.invalid:4317"
		if err := c.Validate(); err != nil {
			t.Fatal(err)
		}
	})
}
