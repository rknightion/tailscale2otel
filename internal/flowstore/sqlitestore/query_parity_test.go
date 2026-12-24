package sqlitestore

import (
	"reflect"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/flowstore"
)

func TestQuery_MemoryParityAllDimensions(t *testing.T) {
	t0 := time.Date(2025, 1, 15, 10, 0, 0, 0, time.UTC)
	now := func() time.Time { return t0.Add(10 * time.Minute) }

	memory := flowstore.NewMemory(60, flowstore.WithClock(now))
	sqlite := openIntegrationStore(t, func(o *Options) { o.Now = now })

	c := func(tx, rx, tp, rp, f int64) flowstore.Counts {
		return flowstore.Counts{TxBytes: tx, RxBytes: rx, TxPkts: tp, RxPkts: rp, Flows: f}
	}

	obs := []flowstore.Observation{
		// Out-of-window (before Start for bounded query, included in unbounded query).
		{
			Time:          t0,
			TrafficType:   "virtual",
			Transport:     "tcp",
			SrcNode:       "legacy",
			DstNode:       "archive",
			DstPort:       "80",
			DstService:    "http",
			SrcUser:       "legacy@example.com",
			DstUser:       "ops@example.com",
			SrcTags:       "tag:legacy",
			DstTags:       "tag:archive",
			SrcOS:         "linux",
			DstOS:         "linux",
			Verdict:       flowstore.VerdictPermitted,
			Rule:          0,
			PolicyVersion: "v1",
			Counts:        c(50, 10, 1, 1, 1),
		},
		// In-window: overlay permitted forward + tags overlap + users + OSes.
		{
			Time:          t0.Add(2 * time.Minute),
			TrafficType:   "virtual",
			Transport:     "tcp",
			SrcAddr:       "100.64.0.1:41000",
			DstAddr:       "100.64.0.2:443",
			SrcNode:       "laptop",
			DstNode:       "api",
			DstPort:       "443",
			DstService:    "https",
			SrcUser:       "alice@example.com",
			DstUser:       "bob@example.com",
			SrcTags:       "tag:alpha, , tag:shared",
			DstTags:       "tag:beta,tag:shared",
			SrcOS:         "macos",
			DstOS:         "linux",
			Verdict:       flowstore.VerdictPermitted,
			Reversed:      false,
			Rule:          1,
			PolicyVersion: "v1",
			Counts:        c(1000, 300, 10, 5, 2),
		},
		// In-window: overlay permitted reverse (must count in VerdictPermittedReverse AND Rules).
		{
			Time:          t0.Add(2 * time.Minute),
			TrafficType:   "virtual",
			Transport:     "udp",
			SrcAddr:       "100.64.0.2:53",
			DstAddr:       "100.64.0.1:51234",
			SrcNode:       "api",
			DstNode:       "laptop",
			DstPort:       "53",
			DstService:    "dns",
			SrcUser:       "bob@example.com",
			DstUser:       "bob@example.com", // same user on both ends -> counts once in Users
			SrcOS:         "linux",
			DstOS:         "linux", // same OS on both ends -> counts once in OSes
			Verdict:       flowstore.VerdictPermitted,
			Reversed:      true,
			Rule:          2,
			PolicyVersion: "v2",
			Counts:        c(400, 200, 4, 2, 1),
		},
		// In-window: overlay no_rule -> populates Unexplained (tags, user, node, addr, unidentified).
		{
			Time:          t0.Add(3 * time.Minute),
			TrafficType:   "virtual",
			Transport:     "tcp",
			SrcAddr:       "100.64.0.9:55555",
			DstAddr:       "100.64.0.10:8080",
			SrcNode:       "unknown",
			DstNode:       "db",
			DstPort:       "8080",
			DstService:    "http-alt",
			DstUser:       "dba@example.com",
			SrcTags:       "",
			DstTags:       "tag:db",
			Verdict:       flowstore.VerdictNoRule,
			Rule:          -1,
			PolicyVersion: "v2",
			Counts:        c(600, 100, 6, 1, 1),
		},
		// In-window: no_rule with no identity at all -> Unidentified.
		{
			Time:        t0.Add(3 * time.Minute),
			TrafficType: "virtual",
			Transport:   "icmp",
			SrcNode:     "external",
			Verdict:     flowstore.VerdictNoRule,
			Rule:        -1,
			Counts:      c(120, 40, 2, 2, 1),
		},
		// In-window: undetermined verdict + solo SrcNode (missing DstNode -> excluded from Pairs).
		{
			Time:        t0.Add(4 * time.Minute),
			TrafficType: "virtual",
			Transport:   "tcp",
			SrcNode:     "scanner",
			DstPort:     "22",
			DstService:  "ssh",
			Verdict:     flowstore.VerdictUndetermined,
			Rule:        -1,
			Counts:      c(80, 0, 1, 0, 1),
		},
		// In-window: physical direct IPv4 (excluded from Ports, included in Paths & PeerPaths).
		{
			Time:        t0.Add(5 * time.Minute),
			TrafficType: flowstore.TrafficPhysical,
			Transport:   "udp",
			SrcAddr:     "192.0.2.10:41641",
			DstAddr:     "192.0.2.11:41641",
			SrcNode:     "laptop",
			DstNode:     "api",
			DstPort:     "41641",
			SrcOS:       "macos",
			DstOS:       "linux",
			Path:        flowstore.PathDirectIPv4,
			Counts:      c(2000, 1500, 20, 15, 3),
		},
		// In-window: physical DERP relayed (included in Paths, DERPRegions, PeerPaths.Relayed).
		{
			Time:        t0.Add(5 * time.Minute),
			TrafficType: flowstore.TrafficPhysical,
			Transport:   "udp",
			SrcAddr:     "[2001:db8::20]:41641",
			DstAddr:     "[2001:db8::21]:41641",
			SrcNode:     "external",
			DstNode:     "api",
			DstPort:     "41641",
			Path:        flowstore.PathDERP,
			DERPRegion:  "lhr",
			Counts:      c(700, 500, 7, 5, 1),
		},
		// In-window: physical direct IPv6 with DERP fallback lacking region.
		{
			Time:        t0.Add(6 * time.Minute),
			TrafficType: flowstore.TrafficPhysical,
			Transport:   "udp",
			SrcAddr:     "[2001:db8::30]:41641",
			DstAddr:     "[2001:db8::31]:41641",
			SrcNode:     "edge",
			DstNode:     "api",
			DstPort:     "41641",
			Path:        flowstore.PathDirectIPv6,
			Counts:      c(300, 200, 3, 2, 1),
		},
	}

	for _, o := range obs {
		memory.Record(o)
		sqlite.Record(o)
	}
	waitForPersistedRows(t, sqlite, int64(len(obs)))

	queries := []struct {
		name      string
		q         flowstore.Query
		wantEmpty bool
	}{
		{
			name: "bounded_full_topN",
			q:    flowstore.Query{Start: t0.Add(time.Minute), End: t0.Add(8 * time.Minute), TopN: 20},
		},
		{
			name: "bounded_truncated_topN",
			q:    flowstore.Query{Start: t0.Add(time.Minute), End: t0.Add(8 * time.Minute), TopN: 2},
		},
		{
			name: "unbounded_start",
			q:    flowstore.Query{End: t0.Add(8 * time.Minute), TopN: 20},
		},
		{
			name:      "empty_window",
			q:         flowstore.Query{Start: t0.Add(8 * time.Minute), End: t0.Add(9 * time.Minute), TopN: 20},
			wantEmpty: true,
		},
	}

	for _, tc := range queries {
		t.Run(tc.name, func(t *testing.T) {
			want := memory.Query(tc.q)
			got := sqlite.Query(tc.q)

			if !tc.wantEmpty {
				// Guard against an accidental empty fixture where DeepEqual passes vacuously.
				assertPopulatedResult(t, got)
			}

			if !reflect.DeepEqual(got, want) {
				t.Fatalf("SQLite Result != Memory Result:\n got: %+v\nwant: %+v", got, want)
			}
		})
	}
}

func assertPopulatedResult(t *testing.T, r flowstore.Result) {
	t.Helper()
	if r.Totals == (flowstore.Counts{}) {
		t.Fatal("Totals is zero")
	}
	checks := []struct {
		name string
		n    int
	}{
		{"Series", len(r.Series)},
		{"Pairs", len(r.Pairs)},
		{"Nodes", len(r.Nodes)},
		{"Ports", len(r.Ports)},
		{"Transports", len(r.Transports)},
		{"TrafficTypes", len(r.TrafficTypes)},
		{"Users", len(r.Users)},
		{"Tags", len(r.Tags)},
		{"OSes", len(r.OSes)},
		{"TagMatrix", len(r.TagMatrix)},
		{"UserMatrix", len(r.UserMatrix)},
		{"OSMatrix", len(r.OSMatrix)},
		{"Verdicts", len(r.Verdicts)},
		{"Unexplained", len(r.Unexplained)},
		{"Rules", len(r.Rules)},
		{"Paths", len(r.Paths)},
		{"DERPRegions", len(r.DERPRegions)},
		{"PeerPaths", len(r.PeerPaths)},
	}
	for _, chk := range checks {
		if chk.n == 0 {
			t.Errorf("dimension %s is empty; parity fixture must exercise every Result dimension", chk.name)
		}
	}
}
