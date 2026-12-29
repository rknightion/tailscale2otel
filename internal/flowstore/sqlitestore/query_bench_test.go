package sqlitestore

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/flowstore"
)

func seedBenchmarkFlows(b *testing.B, s *Store, n int, end time.Time) {
	b.Helper()

	nodes := make([]string, 50)
	for i := range nodes {
		nodes[i] = fmt.Sprintf("node-%02d", i)
	}
	users := make([]string, 15)
	for i := range users {
		users[i] = fmt.Sprintf("user-%02d@example.com", i)
	}
	tagSets := []string{
		"tag:servers,tag:prod",
		"tag:workstations",
		"tag:db,tag:prod",
		"tag:edge,tag:shared",
		"tag:ci,tag:shared",
		"",
	}
	oses := []string{"linux", "macos", "windows", "ios"}
	ports := []struct {
		port, transport, service string
	}{
		{"443", "tcp", "https"},
		{"80", "tcp", "http"},
		{"22", "tcp", "ssh"},
		{"53", "udp", "dns"},
		{"8080", "tcp", "http-alt"},
		{"", "icmp", ""},
	}
	derpRegions := []string{"nyc", "lhr", "tok", "sfo"}
	paths := []string{flowstore.PathDirectIPv4, flowstore.PathDirectIPv6, flowstore.PathDERP}

	tx, err := s.db.Begin()
	if err != nil {
		b.Fatalf("begin seed tx: %v", err)
	}
	defer func() { _ = tx.Rollback() }()

	placeholders := make([]string, len(columns))
	for i := range columns {
		placeholders[i] = "?"
	}
	stmt, err := tx.Prepare("INSERT INTO flows (" + strings.Join(columns, ", ") + ") VALUES (" + strings.Join(placeholders, ", ") + ")")
	if err != nil {
		b.Fatalf("prepare seed insert: %v", err)
	}
	defer func() { _ = stmt.Close() }()

	start := end.Add(-59 * time.Minute)
	step := (59 * time.Minute) / time.Duration(n)

	for i := range n {
		ts := start.Add(time.Duration(i) * step)
		srcIdx := i % len(nodes)
		dstIdx := (i*7 + 3) % len(nodes)
		srcNode := nodes[srcIdx]
		dstNode := nodes[dstIdx]
		if i%23 == 0 {
			srcNode = "unknown"
		}
		if i%29 == 0 {
			dstNode = "external"
		}

		srcAddr := fmt.Sprintf("100.64.%d.%d:%d", (srcIdx/250)+1, (srcIdx%250)+1, 30000+(i%1000))
		dstAddr := fmt.Sprintf("100.64.%d.%d:%d", (dstIdx/250)+1, (dstIdx%250)+1, 443)

		trafficType := "virtual"
		transport := ports[i%len(ports)].transport
		dstPort := ports[i%len(ports)].port
		dstService := ports[i%len(ports)].service
		path := ""
		derp := ""
		if i%5 == 0 {
			trafficType = flowstore.TrafficPhysical
			transport = "udp"
			dstPort = fmt.Sprintf("%d", 41641+(i%64))
			dstService = ""
			path = paths[i%len(paths)]
			if path == flowstore.PathDERP {
				derp = derpRegions[i%len(derpRegions)]
			}
		}

		var verdict string
		var reversed int
		rule := -1
		policyVer := ""
		switch {
		case i%20 == 0:
			verdict = ""
		case i%10 == 0:
			verdict = flowstore.VerdictUndetermined
			policyVer = "v1"
		case i%4 == 0:
			verdict = flowstore.VerdictNoRule
			policyVer = "v1"
		default:
			verdict = flowstore.VerdictPermitted
			if i%3 == 0 {
				reversed = 1
			}
			rule = i % 20
			policyVer = "v1"
		}

		srcUser := users[i%len(users)]
		dstUser := users[(i+5)%len(users)]
		if i%7 == 0 {
			srcUser = ""
		}
		if i%11 == 0 {
			dstUser = ""
		}

		srcTags := tagSets[i%len(tagSets)]
		dstTags := tagSets[(i+2)%len(tagSets)]
		srcOS := oses[i%len(oses)]
		dstOS := oses[(i+1)%len(oses)]

		txBytes := int64(1024 + (i%500)*64)
		rxBytes := int64(512 + (i%300)*32)
		txPkts := int64(10 + (i % 50))
		rxPkts := int64(5 + (i % 30))
		flows := int64(1 + (i % 4))

		if _, err := stmt.Exec(
			timeToDB(ts),
			trafficType,
			transport,
			srcAddr,
			dstAddr,
			srcNode,
			dstNode,
			dstPort,
			dstService,
			srcUser,
			dstUser,
			srcTags,
			dstTags,
			srcOS,
			dstOS,
			"reporter-01",
			"trusted",
			"consistent",
			verdict,
			reversed,
			rule,
			policyVer,
			path,
			derp,
			txBytes,
			rxBytes,
			txPkts,
			rxPkts,
			flows,
		); err != nil {
			b.Fatalf("exec seed insert %d: %v", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		b.Fatalf("commit seed tx: %v", err)
	}
}

var benchResultSink struct {
	res  flowstore.Result
	page flowstore.RecentPage
	st   flowstore.Stats
}

// BenchmarkFlowsRequest200k times the three SQLite store calls that serve one
// /api/flows.json request (Query + RecentPage + Stats) over 200k representative rows.
func BenchmarkFlowsRequest200k(b *testing.B) {
	end := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	now := func() time.Time { return end }
	s, err := Open(Options{
		Dir:           b.TempDir(),
		Tailnet:       "bench.example.com",
		Now:           now,
		FlushInterval: time.Hour,
		SweepInterval: time.Hour,
		QueryTimeout:  30 * time.Second,
	})
	if err != nil {
		b.Fatalf("Open: %v", err)
	}
	b.Cleanup(func() { _ = s.Close() })

	seedBenchmarkFlows(b, s, 200_000, end)

	q := flowstore.Query{
		Start: end.Add(-time.Hour),
		End:   end,
		TopN:  20,
	}
	rq := flowstore.RecentQuery{
		Start: end.Add(-time.Hour),
		End:   end,
		Limit: 200,
	}

	for _, tc := range []struct {
		name   string
		filter flowstore.RecentFilter
	}{
		{name: "unfiltered"},
		{name: "filtered", filter: flowstore.RecentFilter{Device: "node-07"}},
	} {
		b.Run(tc.name, func(b *testing.B) {
			rq.Filter = tc.filter
			b.ReportAllocs()
			for b.Loop() {
				benchResultSink.res = s.Query(q)
				benchResultSink.page = s.RecentPage(rq)
				benchResultSink.st = s.Stats()
			}

			// Check the aggregate, rows, cursor and stats match across revisions
			// without including the per-run temporary path in the comparison.
			st := benchResultSink.st
			st.Backend.Path = ""
			payload, err := json.Marshal([]any{benchResultSink.res, benchResultSink.page, st})
			if err != nil {
				b.Fatal(err)
			}
			b.Logf("response=%x matched=%d retained=%d", sha256.Sum256(payload), benchResultSink.page.Matched, benchResultSink.page.Retained)
		})
	}
}
