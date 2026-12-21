package stream_test

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/rknightion/tailscale2otel/v5/internal/audit"
	"github.com/rknightion/tailscale2otel/v5/internal/enrich"
	"github.com/rknightion/tailscale2otel/v5/internal/flowlog"
	"github.com/rknightion/tailscale2otel/v5/internal/ingest"
	"github.com/rknightion/tailscale2otel/v5/internal/semconv"
	"github.com/rknightion/tailscale2otel/v5/internal/stream"
	"github.com/rknightion/tailscale2otel/v5/internal/telemetrytest"
)

// Metric/attribute constants exercised by the receiver tests.
const (
	metricRecords      = "tailscale.stream.records"
	metricRejected     = "tailscale.stream.rejected"
	metricDecodeErrors = "tailscale.stream.decode_errors"
	metricSkipped      = "tailscale.stream.skipped"

	attrType   = "type"
	attrReason = "reason"

	typeFlow  = "flow"
	typeAudit = "audit"

	reasonAuth         = "auth"
	reasonUnparsable   = "unparsable"
	reasonUnclassified = "unclassified"
	reasonUnwrapDrop   = "unwrap_drop"
	reasonMalformed    = "malformed"
	reasonDecodeError  = "decode_error"
	reasonSemantic     = "semantic_invalid"
)

const testToken = "s3cr3t-token"

// loopbackListen is the bind address the untokened tests declare. The receiver
// fails closed: with no token configured it serves only when bound to loopback,
// so a test that exercises the no-token path has to say where it is bound. These
// tests really ARE loopback (httptest drives the handler in-process), so this
// states the truth rather than working around the gate — an untokened,
// network-reachable receiver is refused, and TestInsecureOpen_* covers that.
const loopbackListen = "127.0.0.1:0"

// newServer builds a Server wired to a Recorder, returning both. The processors
// are the real shared ones (a populated cache so node resolution succeeds).
func newServer(t *testing.T, opts stream.Options) (*stream.Server, *telemetrytest.Recorder) {
	t.Helper()
	rec := telemetrytest.New()
	cache := enrich.NewDeviceCache()
	flowProc := flowlog.NewProcessor(cache, flowlog.Options{NodeDims: true})
	auditProc := audit.NewProcessor()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := stream.New(opts, flowProc, auditProc, rec.Emitter(), logger)
	return s, rec
}

// post sends a request through the Handler under test and returns the recorded
// response.
func post(t *testing.T, h http.Handler, method, path string, header http.Header, body io.Reader) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, body)
	// The tokenless mode refuses requests whose Host is not a loopback name
	// (GHSA-cvp7-f3mx-m68x — DNS rebinding lets a browser reach 127.0.0.1 while
	// sending the attacker's hostname). httptest.NewRequest defaults Host to
	// "example.com", which is exactly that shape, so state the truthful loopback
	// value these in-process tests actually represent. csrf_test.go drives the
	// gate itself with fully-controlled requests.
	req.Host = "127.0.0.1:9099"
	for k, vs := range header {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

// authHeader returns a header carrying a valid Splunk authorization token.
func authHeader() http.Header {
	h := http.Header{}
	h.Set("Authorization", "Splunk "+testToken)
	return h
}

// findPoint returns the first metric point whose attrs match every want
// key/value, or fails.
func findPoint(t *testing.T, pts []telemetrytest.MetricPoint, want map[string]string) telemetrytest.MetricPoint {
	t.Helper()
outer:
	for _, p := range pts {
		for k, v := range want {
			if p.Attrs[k] != v {
				continue outer
			}
		}
		return p
	}
	t.Fatalf("no metric point matching %v in %+v", want, pts)
	return telemetrytest.MetricPoint{}
}

// gzipBytes gzip-compresses b.
func gzipBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(b); err != nil {
		t.Fatalf("gzip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}
	return buf.Bytes()
}

// zstdBytes zstd-compresses b.
func zstdBytes(t *testing.T, b []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatalf("zstd writer: %v", err)
	}
	if _, err := zw.Write(b); err != nil {
		t.Fatalf("zstd write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zstd close: %v", err)
	}
	return buf.Bytes()
}

// A HEC-wrapped flow record: {"event": {<flow with nodeId + virtualTraffic>}}.
const hecFlowBody = `{
  "event": {
    "logged": "2024-06-06T15:27:26Z",
    "nodeId": "nLaptop",
    "start": "2024-06-06T15:25:26Z",
    "end": "2024-06-06T15:26:26Z",
    "virtualTraffic": [
      {"proto": 6, "src": "100.64.0.1:443", "dst": "100.64.0.2:51820", "txPkts": 10, "txBytes": 1000, "rxPkts": 8, "rxBytes": 800}
    ]
  }
}`

// A bare flow record (no wrapper).
const bareFlowRecord = `{"logged":"2024-06-06T15:27:26Z","nodeId":"nLaptop","virtualTraffic":[{"proto":6,"src":"100.64.0.1:443","dst":"100.64.0.2:51820","txBytes":1000,"rxBytes":800}]}`

// A bare audit event record.
const bareAuditRecord = `{"eventTime":"2026-06-02T12:00:30Z","type":"CONFIG","eventGroupID":"g1","origin":"admin-console","actor":{"id":"u1","loginName":"alice@example.com","displayName":"Alice"},"target":{"id":"n1","name":"node.ts.net","type":"NODE"},"action":"CREATE"}`

// captureFlowRecord mirrors the exact shape of a network-flow record from a
// real capture (.capture/logging_network.json): a NUMERIC "proto" (here 6 =
// TCP), srcNode/dstNodes node descriptors, and both virtualTraffic and
// physicalTraffic arrays. The receiver must ignore the descriptive node fields
// and route this to the flow processor on the strength of nodeId + traffic.
const captureFlowRecord = `{"logged":"2026-06-02T19:00:01.346001489Z","nodeId":"nFlowSrc1CNTRL","start":"2026-06-02T18:59:54.278418352Z","end":"2026-06-02T18:59:59.279306235Z","srcNode":{"nodeId":"nFlowSrc1CNTRL","name":"node-a.example.ts.net","addresses":["100.64.0.11"],"tags":["tag:servers"]},"dstNodes":[{"nodeId":"nFlowDst1CNTRL","name":"node-b.example.ts.net","addresses":["100.64.0.12"],"os":"macOS","user":"alice@example.com"}],"virtualTraffic":[{"proto":6,"src":"100.64.0.11:22","dst":"100.64.0.12:58544","txPkts":51,"txBytes":6420}],"physicalTraffic":[{"src":"100.64.0.12:0","dst":"10.0.0.183:57532","txPkts":53,"txBytes":8708,"rxPkts":53,"rxBytes":7004}]}`

// captureAuditRecord mirrors the exact shape of a configuration-audit record
// from a real capture (.capture/logging_config.json): an UPDATE whose "new" is
// a JSON ARRAY ("new":["tag:grafana-pdc"]) and whose "old" is an empty STRING.
// These polymorphic old/new values (string|object|array|null) must not derail
// classification or decoding.
const captureAuditRecord = `{"eventTime":"2026-06-02T19:00:05.558444283Z","type":"CONFIG","eventGroupID":"egExample0000000000000000000000000001","origin":"NODE","actor":{"id":"uExample1CNTRL","type":"USER","loginName":"alice@example.com","displayName":"Alice Example"},"target":{"id":"nAuditTgt1CNTRL","name":"service-node.example.ts.net","type":"NODE","isEphemeral":true,"property":"ACL_TAGS"},"action":"UPDATE","old":"","new":["tag:grafana-pdc"]}`

// assertFlowAndAuditOnce asserts that exactly one flow and one audit record
// were processed and that no records were rejected.
func assertFlowAndAuditOnce(t *testing.T, rec *telemetrytest.Recorder) {
	t.Helper()
	// captureFlowRecord carries both virtualTraffic and physicalTraffic, so the
	// flow processor emits four MetricIO points (two traffic classes, each with
	// a transmit and a receive direction).
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 4 {
		t.Fatalf("MetricIO points = %d, want 4 (one capture flow processed) (%+v)", len(io), io)
	}
	if ev := rec.MetricPoints(audit.MetricAuditEvents); len(ev) != 1 {
		t.Fatalf("%s points = %d, want 1 (%+v)", audit.MetricAuditEvents, len(ev), ev)
	}
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
	if ap := findPoint(t, recs, map[string]string{attrType: typeAudit}); ap.Value != 1 {
		t.Fatalf("%s{type=audit} = %v, want 1", metricRecords, ap.Value)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Fatalf("rejected points = %d, want 0 (%+v)", len(rej), rej)
	}
}

// realHECStreamBody is the ACTUAL Tailscale log-stream wire format, pinned by a
// live capture (S4-10; sanitized: tailnet/node-ids/names/addresses anonymized).
// Each POST body is one-or-more concatenated Splunk-HEC objects with NO
// separators, shaped {"time":<float>,"event":{<record>},"fields":{"recorded":...}}.
// The flow event carries srcNode/dstNodes and a NUMERIC proto; the audit event
// uses "actionDetails" and has NO inner eventTime (its timestamp is the HEC
// "time"/"fields.recorded", which the receiver threads onto the audit record's
// EventTime — see TestStream_AuditEventTimeFromHECEnvelope). This body holds one
// flow object followed by one audit object.
const realHECStreamBody = `{"time":1780500776.773,"event":{"nodeId":"n0001CNTRL","start":"2026-06-03T15:32:54.272130712Z","end":"2026-06-03T15:32:59.27411903Z","srcNode":{"nodeId":"n0001CNTRL","name":"gateway.example.ts.net","addresses":["100.64.0.1","fd7a:115c:a1e0::1"],"tags":["tag:networking"]},"dstNodes":[{"nodeId":"n0002CNTRL","name":"peer-a.example.ts.net","addresses":["100.64.0.2","fd7a:115c:a1e0::2"],"os":"linux","tags":["tag:server"]}],"subnetTraffic":[{"proto":99,"src":"10.0.0.254:0","dst":"100.64.0.3:0","txPkts":8,"txBytes":216}],"physicalTraffic":[{"src":"100.64.0.4:0","dst":"192.0.2.40:8","txPkts":1,"txBytes":32}]},"fields":{"recorded":"2026-06-03T15:33:01.552946176Z"}}` +
	`{"time":1780500887.356,"event":{"eventGroupID":"abc123def456","origin":"CONFIG_API","actor":{"id":"u0001CNTRL","type":"OAUTH_CLIENT","loginName":"","displayName":"OAuth client"},"target":{"id":"k0001CNTRL","name":"API access token","type":"OAUTH_ACCESS_TOKEN"},"action":"CREATE","actionDetails":"scopes - all:read"},"fields":{"recorded":"2026-06-03T15:34:47.809040387Z"}}`

// TestEnvelope_RealTailscaleHEC locks in the live-captured Tailscale envelope:
// concatenated {"time","event","fields"} HEC objects, the "event" carrying a flow
// or audit record, classified and routed. (Characterization: the parser already
// unwraps "event" and reads successive JSON values, which the capture confirms.)
func TestEnvelope_RealTailscaleHEC(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen}) // no token here; auth is covered separately
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(realHECStreamBody))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Errorf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
	if ap := findPoint(t, recs, map[string]string{attrType: typeAudit}); ap.Value != 1 {
		t.Errorf("%s{type=audit} = %v, want 1", metricRecords, ap.Value)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Errorf("rejected points = %d, want 0 (%+v)", len(rej), rej)
	}
}

// TestHandler_TailscaleBasicAuth pins the real Tailscale auth scheme (live
// capture, S4-10): HTTP Basic auth, base64(user:<token>) — NOT
// "Authorization: Splunk <token>". A token-protected receiver MUST accept it,
// otherwise every real Tailscale delivery is rejected as unauthorized.
func TestHandler_TailscaleBasicAuth(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("user:"+testToken)))
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", h, strings.NewReader(captureFlowRecord))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (Tailscale Basic auth must be accepted)", resp.Code)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Errorf("unexpected rejection of valid Basic auth: %+v", rej)
	}
}

// TestHandler_WrongBasicTokenRejected confirms a Basic header whose password is
// not the configured token is still rejected.
func TestHandler_WrongBasicTokenRejected(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})
	h := http.Header{}
	h.Set("Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte("user:wrong-token")))
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", h, strings.NewReader(captureFlowRecord))
	if resp.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401 (wrong Basic token)", resp.Code)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) == 0 {
		t.Errorf("expected a rejection counter for wrong Basic token")
	}
}

// TestEnvelope_BareRecord pins the "bare single record" envelope using the
// real capture flow shape (numeric proto): a lone JSON object routes to the
// flow processor.
func TestEnvelope_BareRecord(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(captureFlowRecord))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	// captureFlowRecord has virtualTraffic + physicalTraffic: four MetricIO
	// points (two traffic classes x transmit/receive).
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 4 {
		t.Fatalf("MetricIO points = %d, want 4 (capture flow processed) (%+v)", len(io), io)
	}
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Fatalf("rejected points = %d, want 0 (%+v)", len(rej), rej)
	}
}

// TestEnvelope_NDJSONBatch pins the NDJSON-batch envelope using real capture
// shapes: one flow record then one audit record, newline-delimited.
func TestEnvelope_NDJSONBatch(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	body := captureFlowRecord + "\n" + captureAuditRecord + "\n"
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	assertFlowAndAuditOnce(t, rec)
}

// TestEnvelope_SplunkEventWrapper pins the Splunk-HEC {"event":<record>}
// envelope using the real capture audit shape (array-valued "new").
func TestEnvelope_SplunkEventWrapper(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	body := `{"event":` + captureAuditRecord + `,"sourcetype":"tailscale","time":1717354805}`
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	if ev := rec.MetricPoints(audit.MetricAuditEvents); len(ev) != 1 {
		t.Fatalf("%s points = %d, want 1 (%+v)", audit.MetricAuditEvents, len(ev), ev)
	}
	recs := rec.MetricPoints(metricRecords)
	if ap := findPoint(t, recs, map[string]string{attrType: typeAudit}); ap.Value != 1 {
		t.Fatalf("%s{type=audit} = %v, want 1", metricRecords, ap.Value)
	}
	// The array-valued "new" must have been rendered onto the audit log record.
	var sawNew bool
	for _, lr := range rec.LogRecords() {
		if strings.Contains(lr.Attrs["tailscale.audit.new"], "tag:grafana-pdc") {
			sawNew = true
		}
	}
	if !sawNew {
		t.Fatalf("audit log record with new containing tag:grafana-pdc not found in %+v", rec.LogRecords())
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Fatalf("rejected points = %d, want 0 (%+v)", len(rej), rej)
	}
}

// TestEnvelope_NDJSONMalformedLineRejectsBatch pins the #201 atomic contract for
// the NDJSON path: a structurally-invalid line anywhere in the body corrupts the
// whole batch, so the receiver REJECTS the request (non-2xx) and emits NOTHING —
// it does NOT salvage the valid lines and ACK a partial success. Before #201 the
// newline-split fallback recovered the valid records around the malformed line and
// returned 200, silently dropping the malformed one.
func TestEnvelope_NDJSONMalformedLineRejectsBatch(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	// A torn/garbage line first (so the stream decoder salvages zero values and
	// falls through to the newline-split scan), then a valid flow and audit.
	body := `{"oops": broken json` + "\n" + captureFlowRecord + "\n" + captureAuditRecord + "\n"
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (structurally corrupt batch rejected); body=%q", w.Code, w.Body.String())
	}
	// Atomic rejection emits NO records: not the malformed line, and not the
	// otherwise-valid lines around it.
	if recs := rec.MetricPoints(metricRecords); len(recs) != 0 {
		t.Fatalf("records emitted = %+v, want none (atomic reject must not emit a partial batch)", recs)
	}
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 0 {
		t.Fatalf("flow IO points = %d, want 0 (no record routed to a processor)", len(io))
	}
	if p := findPoint(t, rec.MetricPoints(metricRejected), map[string]string{attrReason: reasonMalformed}); p.Value != 1 {
		t.Fatalf("%s{reason=malformed} = %v, want 1", metricRejected, p.Value)
	}
}

// TestEnvelope_TailscaleLogsWrapper pins the Tailscale {"logs":[...]} batch
// envelope (the shape the .capture files themselves use at top level) carrying
// one flow + one audit record from the real capture shapes.
func TestEnvelope_TailscaleLogsWrapper(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	body := `{"logs":[` + captureFlowRecord + `,` + captureAuditRecord + `]}`
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	assertFlowAndAuditOnce(t, rec)
}

// auditLogRecord returns the single emitted audit log record (EventName
// "tailscale.config.audit"), or fails.
func auditLogRecord(t *testing.T, rec *telemetrytest.Recorder) telemetrytest.LogRecord {
	t.Helper()
	for _, lr := range rec.LogRecords() {
		if lr.EventName == "tailscale.config.audit" {
			return lr
		}
	}
	t.Fatalf("no audit log record found in %+v", rec.LogRecords())
	return telemetrytest.LogRecord{}
}

// assertTimeNear fails unless got is within tol of want (and not zero).
func assertTimeNear(t *testing.T, got, want time.Time, tol time.Duration) {
	t.Helper()
	if got.IsZero() {
		t.Fatalf("timestamp is zero; want ~%s", want.Format(time.RFC3339Nano))
	}
	d := got.Sub(want)
	if d < 0 {
		d = -d
	}
	if d > tol {
		t.Fatalf("timestamp = %s, want ~%s (diff %s > tol %s)",
			got.Format(time.RFC3339Nano), want.Format(time.RFC3339Nano), d, tol)
	}
}

// TestStream_AuditEventTimeFromHECEnvelope is the S4-10 fidelity fix: a streamed
// configuration-audit record carries NO inner "eventTime"; its timestamp lives in
// the HEC envelope "time" (unix seconds), a sibling of "event". The receiver must
// thread that envelope time onto the audit record so the emitted OTEL log record
// bears the event's real occurrence time instead of falling back to the ingest
// (observed) time. realHECStreamBody's audit object has "time":1780500887.356.
func TestStream_AuditEventTimeFromHECEnvelope(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(realHECStreamBody))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	lr := auditLogRecord(t, rec)
	want := time.Unix(1780500887, 356_000_000).UTC()
	assertTimeNear(t, lr.Timestamp, want, time.Millisecond)
}

// TestStream_AuditInnerEventTimeWinsOverEnvelope guards the "only when zero"
// rule: when a streamed audit record DOES carry its own eventTime, the envelope
// time must NOT override it. captureAuditRecord has eventTime 2026-06-02T19:00:05Z;
// the surrounding HEC envelope advertises a different time (1780500887.356).
func TestStream_AuditInnerEventTimeWinsOverEnvelope(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})
	body := `{"time":1780500887.356,"event":` + captureAuditRecord + `,"fields":{"recorded":"2026-06-03T15:34:47.809040387Z"}}`
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(body))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	lr := auditLogRecord(t, rec)
	want, err := time.Parse(time.RFC3339Nano, "2026-06-02T19:00:05.558444283Z")
	if err != nil {
		t.Fatalf("parse want: %v", err)
	}
	assertTimeNear(t, lr.Timestamp, want, time.Microsecond)
}

// TestStream_AuditEventTimeFallsBackToFieldsRecorded checks the fallback: when the
// HEC envelope has NO "time" but does carry "fields.recorded" (RFC3339, the
// publisher's record time), an inner-eventTime-less audit record uses that.
func TestStream_AuditEventTimeFallsBackToFieldsRecorded(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})
	body := `{"event":{"eventGroupID":"g9","origin":"CONFIG_API","actor":{"id":"u1","loginName":"a@example.com"},"target":{"id":"k1","type":"OAUTH_ACCESS_TOKEN"},"action":"CREATE"},"fields":{"recorded":"2026-06-03T15:34:47.809040387Z"}}`
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(body))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	lr := auditLogRecord(t, rec)
	want, err := time.Parse(time.RFC3339Nano, "2026-06-03T15:34:47.809040387Z")
	if err != nil {
		t.Fatalf("parse want: %v", err)
	}
	assertTimeNear(t, lr.Timestamp, want, time.Microsecond)
}

// TestStream_AuditEventTimeFromLogsWrapperEnvelope guards that the HEC envelope
// time is propagated through the {"time":..,"logs":[..]} batch wrapper too, not
// only the {"event":..} wrapper. The parser is documented as defensive across
// both shapes, so an inner-eventTime-less audit record inside a timestamped logs
// batch must still receive the envelope time (not fall back to ingest time).
func TestStream_AuditEventTimeFromLogsWrapperEnvelope(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})
	inner := `{"eventGroupID":"g7","origin":"CONFIG_API","actor":{"id":"u1","loginName":"a@example.com"},"target":{"id":"k1","type":"OAUTH_ACCESS_TOKEN"},"action":"CREATE"}`
	body := `{"time":1780500887.356,"logs":[` + inner + `]}`
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(body))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}
	lr := auditLogRecord(t, rec)
	want := time.Unix(1780500887, 356_000_000).UTC()
	assertTimeNear(t, lr.Timestamp, want, time.Millisecond)
}

// concatenatedCorruptedBody is realHECStreamBody (two concatenated, no-separator
// HEC objects: a flow then an audit) with a THIRD, corrupted HEC object appended
// directly after it — no separator, matching the real wire format — whose
// "fields.recorded" value is an unquoted bareword (BROKEN) that is not valid
// JSON. There is no newline anywhere in this body, so a newline-split fallback
// could not have recovered anything from it at all.
const concatenatedCorruptedBody = realHECStreamBody +
	`{"time":1780500999.0,"event":{"nodeId":"n0003CNTRL","virtualTraffic":[{"proto":6}]},"fields":{"recorded":BROKEN}}`

// TestEnvelope_ConcatenatedCorruptionRejectsBatch pins the #201 atomic contract:
// a concatenated (no-separator) HEC batch whose SUFFIX is corrupt must be REJECTED
// whole (non-2xx) with NOTHING emitted — the valid leading records are not routed
// to a processor and the request is not ACKed as success, so the sender retries
// rather than treating the truncation as delivered. This deliberately replaces the
// earlier valid-prefix salvage (#96), which ACKed the partial batch with a 200.
func TestEnvelope_ConcatenatedCorruptionRejectsBatch(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(concatenatedCorruptedBody))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (corrupt suffix rejects the whole batch); body=%q", w.Code, w.Body.String())
	}

	// Atomic rejection: neither the corrupt trailing object NOR the two valid
	// leading records may have been emitted.
	if recs := rec.MetricPoints(metricRecords); len(recs) != 0 {
		t.Fatalf("records emitted = %+v, want none (atomic reject must not emit the valid prefix)", recs)
	}
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 0 {
		t.Fatalf("flow IO points = %d, want 0 (no record routed to a processor)", len(io))
	}
	if p := findPoint(t, rec.MetricPoints(metricRejected), map[string]string{attrReason: reasonMalformed}); p.Value != 1 {
		t.Fatalf("%s{reason=malformed} = %v, want 1", metricRejected, p.Value)
	}
}

// TestEnvelope_ConcatenatedCorruptionIsLogged asserts the corrupt-batch rejection
// is observable: a WARN log line naming the dropped byte count, so an operator can
// see a truncated batch was refused rather than silently dropped.
func TestEnvelope_ConcatenatedCorruptionIsLogged(t *testing.T) {
	var buf bytes.Buffer
	rec := telemetrytest.New()
	cache := enrich.NewDeviceCache()
	flowProc := flowlog.NewProcessor(cache, flowlog.Options{})
	auditProc := audit.NewProcessor()
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	s := stream.New(stream.Options{Listen: loopbackListen}, flowProc, auditProc, rec.Emitter(), logger)

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(concatenatedCorruptedBody))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%q", w.Code, w.Body.String())
	}

	out := buf.String()
	if !strings.Contains(out, "level=WARN") {
		t.Fatalf("log output = %q, want a WARN entry for the rejected corrupt batch", out)
	}
	if !strings.Contains(out, "dropped_bytes=") {
		t.Fatalf("log output = %q, want a dropped_bytes field", out)
	}
}

// TestSkipped_ClassifyUnknownIsCounted is the regression test for #67's first
// acceptance criterion: a record that unwraps fine (it IS a plain JSON object)
// but matches neither the flow nor the audit shape must increment
// tailscale.stream.skipped{reason=unclassified}, not just a Debug log. Mixed
// with a valid flow record so the request isn't rejected outright.
func TestSkipped_ClassifyUnknownIsCounted(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	body := `{"foo":"bar"}` + "\n" + captureFlowRecord
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}

	skipped := rec.MetricPoints(metricSkipped)
	p := findPoint(t, skipped, map[string]string{attrReason: reasonUnclassified})
	if p.Value != 1 {
		t.Fatalf("%s{reason=unclassified} = %v, want 1", metricSkipped, p.Value)
	}
	for _, sp := range skipped {
		if sp.Attrs[attrReason] == reasonUnwrapDrop {
			t.Fatalf("unexpected %s{reason=unwrap_drop} point for a body with no unwrap-stage drop: %+v", metricSkipped, sp)
		}
	}

	// The valid flow record alongside it must still have been processed.
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
}

// TestSkipped_UnwrapDropIsCounted is the regression test for #67's second
// acceptance criterion: a record dropped INSIDE unwrap (a non-object HEC
// "event" value — here a bare string, not an object) must also increment
// tailscale.stream.skipped, tagged reason=unwrap_drop, distinct from a
// classify()-stage kindUnknown. Before the fix this drop was invisible: not
// counted in the Debug-only "skipped" log, and not a metric at all. Mixed with
// a valid flow record so the request isn't rejected outright.
func TestSkipped_UnwrapDropIsCounted(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	// A HEC envelope whose "event" is a bare string (not an object) — dropped
	// inside unwrap before classify() ever sees it.
	body := `{"time":1,"event":"not-an-object"}` + "\n" + captureFlowRecord
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}

	skipped := rec.MetricPoints(metricSkipped)
	p := findPoint(t, skipped, map[string]string{attrReason: reasonUnwrapDrop})
	if p.Value != 1 {
		t.Fatalf("%s{reason=unwrap_drop} = %v, want 1", metricSkipped, p.Value)
	}
	for _, sp := range skipped {
		if sp.Attrs[attrReason] == reasonUnclassified {
			t.Fatalf("unexpected %s{reason=unclassified} point for a body with no classify-stage skip: %+v", metricSkipped, sp)
		}
	}

	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
}

// TestSkipped_BothReasonsInOneRequest drives a single request through both
// skip paths at once (an unclassified plain object, an unwrap-dropped
// non-object "event", and a valid flow record) and asserts both
// tailscale.stream.skipped reasons are counted independently, then runs the
// catalog attribute-drift guard over the result.
func TestSkipped_BothReasonsInOneRequest(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	body := `{"time":1,"event":"not-an-object"}` + "\n" + `{"foo":"bar"}` + "\n" + captureFlowRecord
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}

	skipped := rec.MetricPoints(metricSkipped)
	if got := findPoint(t, skipped, map[string]string{attrReason: reasonUnclassified}).Value; got != 1 {
		t.Errorf("%s{reason=unclassified} = %v, want 1", metricSkipped, got)
	}
	if got := findPoint(t, skipped, map[string]string{attrReason: reasonUnwrapDrop}).Value; got != 1 {
		t.Errorf("%s{reason=unwrap_drop} = %v, want 1", metricSkipped, got)
	}
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}

	telemetrytest.AssertCatalogAttrs(t, rec, stream.Catalog(), stream.LogCatalog())
}

func TestHandler_HECFlowRecord(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(hecFlowBody))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	// Splunk-HEC success ack shape.
	if got := strings.TrimSpace(w.Body.String()); !strings.Contains(got, `"text":"Success"`) || !strings.Contains(got, `"code":0`) {
		t.Fatalf("ack body = %q, want Splunk success ack", got)
	}

	// Flow was processed via the shared flow processor.
	io := rec.MetricPoints(flowlog.MetricIO)
	if len(io) != 2 {
		t.Fatalf("MetricIO points = %d, want 2 (flow processed) (%+v)", len(io), io)
	}

	// records{type=flow} == 1.
	recs := rec.MetricPoints(metricRecords)
	p := findPoint(t, recs, map[string]string{attrType: typeFlow})
	if p.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, p.Value)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Fatalf("rejected points = %d, want 0 (%+v)", len(rej), rej)
	}
}

// TestHandler_MalformedKnownRecordRejectsBatch pins the #201 atomic contract for
// a KNOWN record that fails typed decoding: the record classifies as a flow (it
// has nodeId + traffic) but its typed FlowLog decode fails (start is a number, not
// an RFC3339 string). Under the atomic contract the WHOLE batch is rejected
// (non-2xx) with NOTHING emitted — the otherwise-valid flow batched alongside it
// must NOT be routed to a processor, and the request must NOT be ACKed as success.
// The failure is still surfaced via decode_errors{type=flow} (which type of the
// wire format broke) and a rejected{reason=decode_error} request-level counter.
func TestHandler_MalformedKnownRecordRejectsBatch(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	malformed := `{"nodeId":"x","virtualTraffic":[{"proto":6}],"start":123}`
	body := captureFlowRecord + "\n" + malformed + "\n"
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 (a known record failing typed decode rejects the batch); body=%q", w.Code, w.Body.String())
	}

	// Atomic rejection: NOTHING emitted — not the malformed record, and not the
	// valid flow batched with it.
	if recs := rec.MetricPoints(metricRecords); len(recs) != 0 {
		t.Fatalf("records emitted = %+v, want none (atomic reject must not emit the valid record)", recs)
	}
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 0 {
		t.Fatalf("flow IO points = %d, want 0 (no record routed to a processor)", len(io))
	}

	// The malformed flow is still counted as a decode error (surfacing which wire
	// type broke), and the request is counted as a decode_error rejection.
	dp := findPoint(t, rec.MetricPoints(metricDecodeErrors), map[string]string{attrType: typeFlow})
	if dp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricDecodeErrors, dp.Value)
	}
	if dp.Kind != "sum" || !dp.Monotonic {
		t.Fatalf("decode_errors = %+v, want a monotonic sum (counter)", dp)
	}
	if rp := findPoint(t, rec.MetricPoints(metricRejected), map[string]string{attrReason: reasonDecodeError}); rp.Value != 1 {
		t.Fatalf("%s{reason=decode_error} = %v, want 1", metricRejected, rp.Value)
	}
}

func TestHandler_SemanticallyInvalidFlowRejectsWholeBatch(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	invalid := strings.Replace(captureFlowRecord, `"txBytes":6420`, `"txBytes":-1`, 1)
	body := captureFlowRecord + "\n" + invalid + "\n"
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400; body=%q", w.Code, w.Body.String())
	}
	if got := rec.MetricPoints(flowlog.MetricIO); len(got) != 0 {
		t.Fatalf("flow IO points = %d, want 0 (semantic rejection must be atomic)", len(got))
	}
	if got := rec.MetricPoints(metricRecords); len(got) != 0 {
		t.Fatalf("stream record points = %d, want 0 (semantic rejection must be atomic)", len(got))
	}
	if got := findPoint(t, rec.MetricPoints(metricRejected), map[string]string{
		attrReason: reasonSemantic,
	}).Value; got != 1 {
		t.Fatalf("%s{reason=%q} = %v, want 1", metricRejected, reasonSemantic, got)
	}
	if got := findPoint(t, rec.MetricPoints(flowlog.MetricDataQuality), map[string]string{
		"source": "stream",
		"reason": "negative_counters",
	}).Value; got != 1 {
		t.Fatalf("%s{source=stream,reason=negative_counters} = %v, want 1", flowlog.MetricDataQuality, got)
	}
}

// TestHandler_UnknownRecordTypeSkippedBatchSucceeds pins the forward-compatible
// side of the #201 contract: a genuinely-UNKNOWN record type (an object that
// classifies to neither the flow nor the audit shape) is SKIPPED and counted, and
// the batch still SUCCEEDS (200) with the other, understood records emitted. This
// is the deliberate asymmetry versus a known-record decode failure (which rejects
// the whole batch): an unrecognized future type must not break ingestion of the
// records we DO understand.
func TestHandler_UnknownRecordTypeSkippedBatchSucceeds(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	// A record of a type this receiver does not recognize at all, batched with a
	// valid flow and a valid audit.
	unknown := `{"someFutureRecord":{"kind":"quantum-tunnel"},"version":9}`
	body := captureFlowRecord + "\n" + unknown + "\n" + captureAuditRecord + "\n"
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (an unknown future type is skipped, not rejected); body=%q", w.Code, w.Body.String())
	}

	// The unknown record is counted as a skip, and the request is NOT rejected.
	if p := findPoint(t, rec.MetricPoints(metricSkipped), map[string]string{attrReason: reasonUnclassified}); p.Value != 1 {
		t.Fatalf("%s{reason=unclassified} = %v, want 1", metricSkipped, p.Value)
	}
	if rej := rec.MetricPoints(metricRejected); len(rej) != 0 {
		t.Fatalf("rejected points = %d, want 0 (unknown type is not a rejection) (%+v)", len(rej), rej)
	}

	// The understood records around it are still emitted.
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
	if ap := findPoint(t, recs, map[string]string{attrType: typeAudit}); ap.Value != 1 {
		t.Fatalf("%s{type=audit} = %v, want 1", metricRecords, ap.Value)
	}
}

func TestHandler_NDJSONFlowAndAudit(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	body := bareFlowRecord + "\n" + bareAuditRecord + "\n"
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}

	// Flow processed.
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 2 {
		t.Fatalf("MetricIO points = %d, want 2 (%+v)", len(io), io)
	}
	// Audit processed.
	if ev := rec.MetricPoints(audit.MetricAuditEvents); len(ev) != 1 {
		t.Fatalf("%s points = %d, want 1 (%+v)", audit.MetricAuditEvents, len(ev), ev)
	}

	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
	if ap := findPoint(t, recs, map[string]string{attrType: typeAudit}); ap.Value != 1 {
		t.Fatalf("%s{type=audit} = %v, want 1", metricRecords, ap.Value)
	}

	// Audit log carries the action attribute (shared audit processor ran).
	var sawAction bool
	for _, lr := range rec.LogRecords() {
		if lr.Attrs["tailscale.audit.action"] == "CREATE" {
			sawAction = true
		}
	}
	if !sawAction {
		t.Fatalf("audit log record with action=CREATE not found in %+v", rec.LogRecords())
	}
}

func TestHandler_GzipBody(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	h := authHeader()
	h.Set("Content-Encoding", "gzip")
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", h, bytes.NewReader(gzipBytes(t, []byte(hecFlowBody))))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 2 {
		t.Fatalf("MetricIO points = %d, want 2 after gzip decode (%+v)", len(io), io)
	}
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
}

func TestHandler_ZstdBody(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	h := authHeader()
	h.Set("Content-Encoding", "zstd")
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", h, bytes.NewReader(zstdBytes(t, []byte(hecFlowBody))))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 2 {
		t.Fatalf("MetricIO points = %d, want 2 after zstd decode (%+v)", len(io), io)
	}
}

func TestHandler_MissingToken(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	// No Authorization header at all.
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", http.Header{}, strings.NewReader(hecFlowBody))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	rej := rec.MetricPoints(metricRejected)
	if p := findPoint(t, rej, map[string]string{attrReason: reasonAuth}); p.Value != 1 {
		t.Fatalf("%s{reason=auth} = %v, want 1", metricRejected, p.Value)
	}
	// Body must not have been processed.
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 0 {
		t.Fatalf("MetricIO points = %d, want 0 when unauthorized", len(io))
	}
}

func TestHandler_WrongToken(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	h := http.Header{}
	h.Set("Authorization", "Splunk not-the-token")
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", h, strings.NewReader(hecFlowBody))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}
	rej := rec.MetricPoints(metricRejected)
	if p := findPoint(t, rej, map[string]string{attrReason: reasonAuth}); p.Value != 1 {
		t.Fatalf("%s{reason=auth} = %v, want 1", metricRejected, p.Value)
	}
}

func TestHandler_GarbageBodyUnparsable(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader("this is not json at all <<<>>>"))

	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400 for garbage body", w.Code)
	}
	rej := rec.MetricPoints(metricRejected)
	if p := findPoint(t, rej, map[string]string{attrReason: reasonUnparsable}); p.Value != 1 {
		t.Fatalf("%s{reason=unparsable} = %v, want 1", metricRejected, p.Value)
	}
	// Nothing should have been processed.
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 0 {
		t.Fatalf("MetricIO points = %d, want 0 for garbage body", len(io))
	}
}

func TestHandler_TailscaleLogsBatchWrapper(t *testing.T) {
	s, rec := newServer(t, stream.Options{Token: testToken})

	// Tailscale {"logs":[...]} batch wrapper with one flow + one audit record.
	body := `{"logs":[` + bareFlowRecord + `,` + bareAuditRecord + `]}`
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}
	recs := rec.MetricPoints(metricRecords)
	if fp := findPoint(t, recs, map[string]string{attrType: typeFlow}); fp.Value != 1 {
		t.Fatalf("%s{type=flow} = %v, want 1", metricRecords, fp.Value)
	}
	if ap := findPoint(t, recs, map[string]string{attrType: typeAudit}); ap.Value != 1 {
		t.Fatalf("%s{type=audit} = %v, want 1", metricRecords, ap.Value)
	}
}

func TestHandler_WrongMethodAndPath(t *testing.T) {
	s, _ := newServer(t, stream.Options{Token: testToken})

	// GET is rejected.
	w := post(t, s.Handler(), http.MethodGet, "/services/collector/event", authHeader(), nil)
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET status = %d, want 405", w.Code)
	}

	// Wrong path is rejected.
	w = post(t, s.Handler(), http.MethodPost, "/wrong/path", authHeader(), strings.NewReader(hecFlowBody))
	if w.Code != http.StatusNotFound {
		t.Fatalf("wrong-path status = %d, want 404", w.Code)
	}
}

func TestHandler_NoTokenConfiguredSkipsAuth(t *testing.T) {
	// With an empty Token, no auth header is required.
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", http.Header{}, strings.NewReader(hecFlowBody))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 when no token configured; body=%q", w.Code, w.Body.String())
	}
	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 2 {
		t.Fatalf("MetricIO points = %d, want 2 (flow processed) (%+v)", len(io), io)
	}
}

// TestRun_GracefulShutdown lightly exercises Run(): it binds an ephemeral port,
// serves one request, then cancels the context and expects a clean return.
func TestRun_GracefulShutdown(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	addr := ln.Addr().String()
	_ = ln.Close()

	s, rec := newServer(t, stream.Options{Listen: addr, Path: "/services/collector/event", Token: testToken})

	ctx, cancel := context.WithCancel(context.Background())
	errCh := make(chan error, 1)
	go func() { errCh <- s.Run(ctx) }()

	// Wait for the listener to come up, then POST a flow record.
	client := &http.Client{Timeout: 2 * time.Second}
	var resp *http.Response
	deadline := time.Now().Add(3 * time.Second)
	for {
		req, _ := http.NewRequest(http.MethodPost, "http://"+addr+"/services/collector/event", strings.NewReader(hecFlowBody))
		req.Header.Set("Authorization", "Splunk "+testToken)
		resp, err = client.Do(req)
		if err == nil {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server never accepted connections: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("Run status = %d, want 200", resp.StatusCode)
	}
	_ = resp.Body.Close()

	if io := rec.MetricPoints(flowlog.MetricIO); len(io) != 2 {
		t.Fatalf("MetricIO points = %d, want 2 via Run() (%+v)", len(io), io)
	}

	cancel()
	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, context.Canceled) {
			t.Fatalf("Run returned %v, want nil/ErrServerClosed/Canceled", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after context cancel")
	}
}

// ingestCall records one call to an OnIngest hook.
type ingestCall struct {
	source  string
	signal  string
	records int
	bytes   int
}

// TestHandleCallsIngestHook verifies that Options.OnIngest receives:
//   - one call per non-empty signal (records>0, bytes=0): IngestSourceStream/IngestSignalFlow and IngestSourceStream/IngestSignalAudit
//   - one call for the decompressed body bytes (records=0, bytes=len(raw))
func TestHandleCallsIngestHook(t *testing.T) {
	// The body is one flow record + one audit record (NDJSON, uncompressed).
	// The server sends it uncompressed, so raw == postedBody.
	body := captureFlowRecord + "\n" + captureAuditRecord + "\n"
	expectedBytes := len(body)

	var mu sync.Mutex
	var calls []ingestCall

	opts := stream.Options{
		Token: testToken,
		OnIngest: func(source, signal string, records, bytes int) {
			mu.Lock()
			defer mu.Unlock()
			calls = append(calls, ingestCall{source, signal, records, bytes})
		},
	}
	s, _ := newServer(t, opts)

	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event", authHeader(), strings.NewReader(body))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", w.Code, w.Body.String())
	}

	mu.Lock()
	got := append([]ingestCall(nil), calls...)
	mu.Unlock()

	// Expect exactly 3 calls: bytes, flow, audit (order may vary).
	if len(got) != 3 {
		t.Fatalf("OnIngest called %d times, want 3; calls=%+v", len(got), got)
	}

	findCall := func(source, signal string, records, bytes int) {
		t.Helper()
		for _, c := range got {
			if c.source == source && c.signal == signal && c.records == records && c.bytes == bytes {
				return
			}
		}
		t.Errorf("OnIngest: missing call {source=%q signal=%q records=%d bytes=%d}; got=%+v",
			source, signal, records, bytes, got)
	}

	// Bytes call: records=0, bytes=decompressed body length.
	findCall(semconv.IngestSourceStream, "", 0, expectedBytes)
	// Signal calls: one per non-empty signal.
	findCall(semconv.IngestSourceStream, semconv.IngestSignalFlow, 1, 0)
	findCall(semconv.IngestSourceStream, semconv.IngestSignalAudit, 1, 0)
}

// TestHandleAcceptedObserver_ReportsDistinctHECTimes guards #282's freshness
// contract: HEC occurrence time and publisher-recorded time are not aliases.
// It would catch a regression that reports acceptance before the processor,
// omits a signal, or collapses fields.recorded into EventTime.
func TestHandleAcceptedObserver_ReportsDistinctHECTimes(t *testing.T) {
	const recorded = "2026-06-03T15:34:47.809040387Z"
	body := `{"time":1780500887.356,"event":` + captureFlowRecord + `,"fields":{"recorded":"` + recorded + `"}}` +
		`{"time":1780500887.356,"event":` + captureAuditRecord + `,"fields":{"recorded":"` + recorded + `"}}` +
		`{"time":1780500887.356,"event":` + strings.Replace(captureAuditRecord, `"eventTime":"2026-06-02T19:00:05.558444283Z",`, "", 1) + `,"fields":{"recorded":"` + recorded + `"}}`

	var got []ingest.AcceptedEvent
	s, _ := newServer(t, stream.Options{
		Listen: loopbackListen,
		OnAccepted: func(event ingest.AcceptedEvent) {
			got = append(got, event)
		},
	})
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(body))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", resp.Code, resp.Body.String())
	}
	if len(got) != 3 {
		t.Fatalf("accepted events = %d, want 3: %+v", len(got), got)
	}

	flowEvent, err := time.Parse(time.RFC3339Nano, "2026-06-02T18:59:59.279306235Z")
	if err != nil {
		t.Fatal(err)
	}
	flowCapture, err := time.Parse(time.RFC3339Nano, "2026-06-02T19:00:01.346001489Z")
	if err != nil {
		t.Fatal(err)
	}
	auditEvent, err := time.Parse(time.RFC3339Nano, "2026-06-02T19:00:05.558444283Z")
	if err != nil {
		t.Fatal(err)
	}
	auditCapture, err := time.Parse(time.RFC3339Nano, recorded)
	if err != nil {
		t.Fatal(err)
	}
	want := []ingest.AcceptedEvent{
		{Source: semconv.IngestSourceStream, Signal: semconv.IngestSignalFlow, EventTime: flowEvent, CaptureTime: flowCapture},
		{Source: semconv.IngestSourceStream, Signal: semconv.IngestSignalAudit, EventTime: auditEvent, CaptureTime: auditCapture},
		{Source: semconv.IngestSourceStream, Signal: semconv.IngestSignalAudit, EventTime: time.Unix(1780500887, 356_000_000).UTC(), CaptureTime: auditCapture},
	}
	for i := range want {
		eventMatches := got[i].EventTime.Equal(want[i].EventTime)
		if i == 2 { // HEC epoch seconds are parsed through a float.
			eventMatches = got[i].EventTime.Sub(want[i].EventTime).Abs() <= time.Microsecond
		}
		if got[i].Source != want[i].Source || got[i].Signal != want[i].Signal || !eventMatches || !got[i].CaptureTime.Equal(want[i].CaptureTime) {
			t.Errorf("accepted event %d = %+v, want source=%q signal=%q event=%s capture=%s", i, got[i], want[i].Source, want[i].Signal, want[i].EventTime, want[i].CaptureTime)
		}
		if got[i].AcceptedAt.IsZero() {
			t.Errorf("accepted event %d has zero AcceptedAt", i)
		}
	}
}

// TestHandleAcceptedObserver_PropagatesLiveFlowCaptureTime pins the live flow
// envelope shape: the flow has start/end but no inner logged timestamp, while
// the enclosing HEC object carries the publisher capture time in
// fields.recorded. That timestamp must reach the accepted-event observer so the
// app can emit ingest.capture.delay for stream/flow.
func TestHandleAcceptedObserver_PropagatesLiveFlowCaptureTime(t *testing.T) {
	var got []ingest.AcceptedEvent
	s, rec := newServer(t, stream.Options{
		Listen: loopbackListen,
		OnAccepted: func(event ingest.AcceptedEvent) {
			got = append(got, event)
		},
	})
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(realHECStreamBody))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", resp.Code, resp.Body.String())
	}
	if len(rec.MetricPoints(flowlog.MetricIO)) == 0 {
		t.Fatal("live flow was not processed")
	}

	var flowEvent *ingest.AcceptedEvent
	for i := range got {
		if got[i].Signal == semconv.IngestSignalFlow {
			flowEvent = &got[i]
			break
		}
	}
	if flowEvent == nil {
		t.Fatalf("accepted events = %+v, want a flow event", got)
	}
	wantCapture, err := time.Parse(time.RFC3339Nano, "2026-06-03T15:33:01.552946176Z")
	if err != nil {
		t.Fatal(err)
	}
	if !flowEvent.CaptureTime.Equal(wantCapture) {
		t.Fatalf("live flow capture time = %v, want %v; accepted events=%+v", flowEvent.CaptureTime, wantCapture, got)
	}
}

// TestHandleAcceptedObserver_MissingFlowCaptureTimeRemainsAbsent guards the
// negative side of the capture-delay contract: a flow with neither inner
// logged nor envelope fields.recorded must not invent a timestamp.
func TestHandleAcceptedObserver_MissingFlowCaptureTimeRemainsAbsent(t *testing.T) {
	var got []ingest.AcceptedEvent
	body := `{"event":{"nodeId":"n0001CNTRL","start":"2026-06-03T15:32:54Z","end":"2026-06-03T15:32:59Z","subnetTraffic":[{"proto":99,"src":"10.0.0.254:0","dst":"100.64.0.3:0","txPkts":8,"txBytes":216}]}}`
	s, rec := newServer(t, stream.Options{
		Listen:     loopbackListen,
		OnAccepted: func(event ingest.AcceptedEvent) { got = append(got, event) },
	})
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(body))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body=%q", resp.Code, resp.Body.String())
	}
	if len(rec.MetricPoints(flowlog.MetricIO)) == 0 {
		t.Fatal("flow was not processed")
	}
	if len(got) != 1 {
		t.Fatalf("accepted events = %d, want 1: %+v", len(got), got)
	}
	if !got[0].CaptureTime.IsZero() {
		t.Fatalf("capture time = %v, want zero when both capture sources are absent", got[0].CaptureTime)
	}
}

// TestHandleAcceptedObserver_SkipsRejectedAndUnknownBatches ensures only records
// in a fully valid atomic batch create freshness evidence.
func TestHandleAcceptedObserver_SkipsRejectedAndUnknownBatches(t *testing.T) {
	tests := []struct {
		name string
		body string
		code int
	}{
		{
			name: "semantic rejection discards valid prefix",
			body: captureFlowRecord + "\n" + strings.Replace(captureFlowRecord, `"txBytes":6420`, `"txBytes":-1`, 1),
			code: http.StatusBadRequest,
		},
		{
			name: "unknown record is skipped",
			body: `{"future":"record"}`,
			code: http.StatusOK,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got []ingest.AcceptedEvent
			s, _ := newServer(t, stream.Options{
				Listen:     loopbackListen,
				OnAccepted: func(event ingest.AcceptedEvent) { got = append(got, event) },
			})
			resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil, strings.NewReader(tt.body))
			if resp.Code != tt.code {
				t.Fatalf("status = %d, want %d; body=%q", resp.Code, tt.code, resp.Body.String())
			}
			if len(got) != 0 {
				t.Fatalf("accepted events = %+v, want none", got)
			}
		})
	}
}

// TestHandler_InflightAndDuration asserts that a successful POST:
//   - records at least one tailscale.stream.request.duration histogram sample;
//   - leaves tailscale.stream.inflight at 0 (the +1 on entry and -1 on return
//     cancel out after the handler returns).
func TestHandler_InflightAndDuration(t *testing.T) {
	s, rec := newServer(t, stream.Options{Listen: loopbackListen})

	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event", nil,
		strings.NewReader(realHECStreamBody))
	if resp.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.Code)
	}

	// duration histogram must have at least one sample.
	durPts := rec.MetricPoints("tailscale.stream.request.duration")
	if len(durPts) == 0 {
		t.Fatalf("tailscale.stream.request.duration: no points recorded")
	}
	if durPts[0].Kind != "histogram" {
		t.Fatalf("tailscale.stream.request.duration: Kind = %q, want histogram", durPts[0].Kind)
	}
	if durPts[0].Count < 1 {
		t.Fatalf("tailscale.stream.request.duration: Count = %d, want >= 1", durPts[0].Count)
	}

	// inflight must be 0 after the handler returns (+1 entry, -1 exit).
	inflightPts := rec.MetricPoints("tailscale.stream.inflight")
	if len(inflightPts) == 0 {
		t.Fatalf("tailscale.stream.inflight: no points recorded")
	}
	if inflightPts[0].Value != 0 {
		t.Fatalf("tailscale.stream.inflight: Value = %v, want 0 (balanced +1/-1)", inflightPts[0].Value)
	}
}

// spanNames extracts the Name() of each ended ReadOnlySpan for readable assertions.
func spanNames(spans []sdktrace.ReadOnlySpan) []string {
	out := make([]string, 0, len(spans))
	for _, s := range spans {
		out = append(out, s.Name())
	}
	return out
}

// TestStreamHandle_EmitsSpan verifies that a configured tracer yields one
// server span named "POST /services/collector/event" per request, regardless of outcome.
func TestStreamHandle_EmitsSpan(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	rec := telemetrytest.New()
	cache := enrich.NewDeviceCache()
	flowProc := flowlog.NewProcessor(cache, flowlog.Options{})
	auditProc := audit.NewProcessor()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := stream.New(stream.Options{Listen: loopbackListen}, flowProc, auditProc, rec.Emitter(), logger, stream.WithTracer(tp.Tracer("test")))

	// A bare "{}"+empty envelope body: parse will fail (no records), resulting in a
	// 400. The span must still be emitted — the defer fires regardless of exit path.
	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event",
		http.Header{}, strings.NewReader("{}"))
	_ = resp // status is not the subject of this test

	spans := sr.Ended()
	if len(spans) != 1 || spans[0].Name() != "POST /services/collector/event" {
		t.Fatalf("got %v, want one POST /services/collector/event span", spanNames(spans))
	}
	assertServerSpan(t, spans[0], resp.Code)
}

// TestStreamHandle_RequestDurationCarriesExemplar is the #367 acceptance test
// for the receiver's request-duration histogram: under a configured tracer the
// per-request span is sampled (default AlwaysSample), and the ctx the span
// lives on must reach the histogram recording (HistogramCtx, not the
// context-free Histogram) so the metric SDK attaches an exemplar.
func TestStreamHandle_RequestDurationCarriesExemplar(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	rec := telemetrytest.New()
	cache := enrich.NewDeviceCache()
	flowProc := flowlog.NewProcessor(cache, flowlog.Options{})
	auditProc := audit.NewProcessor()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := stream.New(stream.Options{Listen: loopbackListen}, flowProc, auditProc, rec.Emitter(), logger, stream.WithTracer(tp.Tracer("test")))

	resp := post(t, s.Handler(), http.MethodPost, "/services/collector/event",
		http.Header{}, strings.NewReader("{}"))
	_ = resp

	pts := rec.MetricPoints(stream.MetricRequestDuration)
	if len(pts) == 0 {
		t.Fatalf("%s: no points recorded", stream.MetricRequestDuration)
	}
	if pts[0].Exemplars == 0 {
		t.Fatalf("%s: 0 exemplars, want >0 (histogram must be recorded via HistogramCtx under the sampled request span)", stream.MetricRequestDuration)
	}
}

// TestStreamHandle_EmitsSpanOnAuthReject verifies that the span is emitted and
// records a rejected HTTP request without marking the server span as an error.
func TestStreamHandle_EmitsSpanOnAuthReject(t *testing.T) {
	sr := tracetest.NewSpanRecorder()
	tp := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(sr))
	t.Cleanup(func() { _ = tp.Shutdown(context.Background()) })

	rec := telemetrytest.New()
	cache := enrich.NewDeviceCache()
	flowProc := flowlog.NewProcessor(cache, flowlog.Options{})
	auditProc := audit.NewProcessor()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := stream.New(stream.Options{Token: "secret"}, flowProc, auditProc, rec.Emitter(), logger, stream.WithTracer(tp.Tracer("test")))

	// POST with no auth header — should be rejected.
	w := post(t, s.Handler(), http.MethodPost, "/services/collector/event",
		http.Header{}, strings.NewReader(hecFlowBody))

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", w.Code)
	}

	spans := sr.Ended()
	if len(spans) != 1 || spans[0].Name() != "POST /services/collector/event" {
		t.Fatalf("got %v, want one POST /services/collector/event span", spanNames(spans))
	}
	assertServerSpan(t, spans[0], w.Code)
}

func assertServerSpan(t *testing.T, span sdktrace.ReadOnlySpan, status int) {
	t.Helper()
	attrs := make(map[string]any)
	for _, attr := range span.Attributes() {
		attrs[string(attr.Key)] = attr.Value.AsInterface()
	}
	if attrs["http.request.method"] != "POST" || attrs["http.route"] != "/services/collector/event" ||
		attrs["tailscale2otel.receiver"] != "stream" || attrs["http.response.status_code"] != int64(status) {
		t.Fatalf("HTTP attributes do not describe the response %d: %v", status, attrs)
	}
	if span.Status().Code != codes.Unset || attrs["error.type"] != nil {
		t.Errorf("server rejection has error status or type: %v %v", span.Status(), attrs["error.type"])
	}
}
