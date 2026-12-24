package sqlitestore

import (
	"context"
	"database/sql"
	"fmt"
	"slices"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/flowstore"
	"github.com/rknightion/tailscale2otel/v6/internal/flowstore/internal/endpoint"
)

// This file answers flowstore.Query with a single streaming time-window scan
// over the raw `flows` table instead of mirroring Memory.Query's per-minute
// bucket walk (see store.go's package doc for why: one row per connection,
// aggregated at query time, no cap-folding) or running per-dimension GROUP BYs.
// The backends share query defaults, coverage reporting, ordering and endpoint
// interpretation.

// window holds the resolved query and its SQL bounds. It is resolved once
// so every dimension answers against the same inclusive time window.
type window struct {
	flowstore.Query
	startNS, endNS int64
}

// whereClause returns the WHERE fragment and its positional args, in the
// order they appear in the fragment text.
func (w window) whereClause() (string, []any) {
	if !w.Start.IsZero() {
		return "time >= ? AND time <= ?", []any{w.startNS, w.endNS}
	}
	return "time <= ?", []any{w.endNS}
}

// addCounts accumulates src into *dst. flowstore.Counts.add exists but is
// unexported, so every merge in this file goes through this instead.
func addCounts(dst *flowstore.Counts, src flowstore.Counts) {
	dst.TxBytes += src.TxBytes
	dst.RxBytes += src.RxBytes
	dst.TxPkts += src.TxPkts
	dst.RxPkts += src.RxPkts
	dst.Flows += src.Flows
}

// Query answers a flowstore.Query by streaming the retained rows in the
// window once and accumulating all dimensions in Go. A failing read calls
// s.failRead and leaves Result zero/empty rather than propagating an error.
func (s *Store) Query(q flowstore.Query) flowstore.Result {
	q = q.WithDefaults(s.opts.Now)
	w := window{Query: q, endNS: timeToDB(q.End)}
	if !q.Start.IsZero() {
		w.startNS = timeToDB(q.Start)
	}
	ctx, cancel := s.queryCtx()
	defer cancel()

	res := flowstore.Result{
		Window: flowstore.Range{Start: q.Start, End: q.End},
		Step:   q.Step.String(),
	}

	s.queryWindow(ctx, w, &res)

	// Truncated stays zero: this backend stores raw rows and aggregates
	// exactly, so nothing is ever folded into flowstore.Other — see the
	// package doc in store.go.
	return res
}

type queryReader interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
}

func (s *Store) queryWindow(ctx context.Context, w window, res *flowstore.Result) {
	var reader queryReader = s.db
	startNS, endNS := w.startNS, w.endNS

	if w.Start.IsZero() {
		// Plan and read an unbounded series from the same snapshot. A
		// backfilled row could otherwise extend the range after MIN(time).
		tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			s.failRead(ctx, fmt.Errorf("sqlitestore: begin query read: %w", err))
			return
		}
		defer func() { _ = tx.Rollback() }()
		reader = tx

		minNS, maxNS, ok := s.queryBounds(ctx, reader, w.endNS)
		if !ok {
			return
		}
		if !minNS.Valid {
			// Empty window: populate empty slices to match Memory.Query.
			newQueryAccum(max(w.Step, flowstore.Resolution).Nanoseconds()).finish(w, res)
			return
		}
		startNS, endNS = minNS.Int64, maxNS.Int64
	}

	w.Step = flowstore.TimelineStep(w.Step, func(step time.Duration) int64 {
		// Same integer division as the bucket key in addRow.
		return endNS/step.Nanoseconds() - startNS/step.Nanoseconds()
	})
	res.Step = w.Step.String()

	whereSQL, args := w.whereClause()
	query := "SELECT time, traffic_type, transport, src_addr, dst_addr, src_node, dst_node," + //nolint:gosec // G202: SQL built from fixed internal column literals and window's own WHERE fragment; every value is a bound '?' param
		" dst_port, dst_service, src_user, dst_user, src_tags, dst_tags, src_os, dst_os," +
		" verdict, reversed, rule, policy_version, path, derp_region," +
		" tx_bytes, rx_bytes, tx_packets, rx_packets, flows" +
		" FROM flows WHERE " + whereSQL

	rows, err := reader.QueryContext(ctx, query, args...)
	if err != nil {
		s.failRead(ctx, fmt.Errorf("sqlitestore: query window: %w", err))
		return
	}
	defer func() { _ = rows.Close() }()

	acc := newQueryAccum(w.Step.Nanoseconds())
	var (
		timeNS                                                     int64
		trafficType, transport, srcAddr, dstAddr, srcNode, dstNode string
		dstPort, dstService, srcUser, dstUser, srcTags, dstTags    string
		srcOS, dstOS, verdict, policyVersion, path, derpRegion     string
		reversed                                                   int64
		rule                                                       int
		c                                                          flowstore.Counts
	)
	for rows.Next() {
		if err := rows.Scan(
			&timeNS, &trafficType, &transport, &srcAddr, &dstAddr, &srcNode, &dstNode,
			&dstPort, &dstService, &srcUser, &dstUser, &srcTags, &dstTags, &srcOS, &dstOS,
			&verdict, &reversed, &rule, &policyVersion, &path, &derpRegion,
			&c.TxBytes, &c.RxBytes, &c.TxPkts, &c.RxPkts, &c.Flows,
		); err != nil {
			s.failRead(ctx, fmt.Errorf("sqlitestore: scan window: %w", err))
			return
		}
		acc.addRow(
			timeNS,
			trafficType, transport, srcAddr, dstAddr, srcNode, dstNode,
			dstPort, dstService, srcUser, dstUser, srcTags, dstTags, srcOS, dstOS,
			verdict, reversed, rule, policyVersion, path, derpRegion,
			c,
		)
	}
	if err := rows.Err(); err != nil {
		s.failRead(ctx, fmt.Errorf("sqlitestore: window rows: %w", err))
		return
	}

	acc.finish(w, res)
}

// queryBounds uses two scalar subqueries so SQLite satisfies both MIN and MAX
// via O(log N) seeks on idx_flows_time instead of scanning the table.
func (s *Store) queryBounds(ctx context.Context, reader queryReader, endNS int64) (minNS, maxNS sql.NullInt64, ok bool) {
	const query = `SELECT (SELECT time FROM flows WHERE time <= ? ORDER BY time ASC LIMIT 1), (SELECT time FROM flows WHERE time <= ? ORDER BY time DESC LIMIT 1)`
	if err := reader.QueryRowContext(ctx, query, endNS, endNS).Scan(&minNS, &maxNS); err != nil {
		s.failRead(ctx, fmt.Errorf("sqlitestore: query bounds: %w", err))
		return sql.NullInt64{}, sql.NullInt64{}, false
	}
	return minNS, maxNS, true
}

type tagPairKey struct {
	src, dst string
}

type nodeCounts struct {
	sent     flowstore.Counts
	received flowstore.Counts
}

type queryAccum struct {
	stepNS int64

	hasRows bool
	minNS   int64
	maxNS   int64
	totals  flowstore.Counts

	series       map[int64]*flowstore.Counts
	pairs        map[flowstore.PairKey]*flowstore.Counts
	nodes        map[string]*nodeCounts
	ports        map[flowstore.PortKey]*flowstore.Counts
	transports   map[string]*flowstore.Counts
	trafficTypes map[string]*flowstore.Counts
	users        map[string]*flowstore.Counts
	oses         map[string]*flowstore.Counts
	tagPairs     map[tagPairKey]*flowstore.Counts
	userMatrix   map[flowstore.MatrixKey]*flowstore.Counts
	osMatrix     map[flowstore.MatrixKey]*flowstore.Counts
	verdicts     map[string]*flowstore.Counts
	unexplained  map[flowstore.UnexplainedKey]*flowstore.Counts
	rules        map[flowstore.RuleKey]*flowstore.Counts
	paths        map[string]*flowstore.Counts
	derpRegions  map[string]*flowstore.Counts
	peerPaths    map[string]*flowstore.PeerPathStat
}

func newQueryAccum(stepNS int64) *queryAccum {
	return &queryAccum{
		stepNS:       stepNS,
		series:       map[int64]*flowstore.Counts{},
		pairs:        map[flowstore.PairKey]*flowstore.Counts{},
		nodes:        map[string]*nodeCounts{},
		ports:        map[flowstore.PortKey]*flowstore.Counts{},
		transports:   map[string]*flowstore.Counts{},
		trafficTypes: map[string]*flowstore.Counts{},
		users:        map[string]*flowstore.Counts{},
		oses:         map[string]*flowstore.Counts{},
		tagPairs:     map[tagPairKey]*flowstore.Counts{},
		userMatrix:   map[flowstore.MatrixKey]*flowstore.Counts{},
		osMatrix:     map[flowstore.MatrixKey]*flowstore.Counts{},
		verdicts:     map[string]*flowstore.Counts{},
		unexplained:  map[flowstore.UnexplainedKey]*flowstore.Counts{},
		rules:        map[flowstore.RuleKey]*flowstore.Counts{},
		paths:        map[string]*flowstore.Counts{},
		derpRegions:  map[string]*flowstore.Counts{},
		peerPaths:    map[string]*flowstore.PeerPathStat{},
	}
}

func addCountsMap[K comparable](m map[K]*flowstore.Counts, k K, c flowstore.Counts) {
	e := m[k]
	if e == nil {
		e = &flowstore.Counts{}
		m[k] = e
	}
	addCounts(e, c)
}

func (a *queryAccum) addRow(
	timeNS int64,
	trafficType, transport, srcAddr, dstAddr, srcNode, dstNode string,
	dstPort, dstService, srcUser, dstUser, srcTags, dstTags, srcOS, dstOS string,
	verdict string, reversed int64, rule int, policyVersion, path, derpRegion string,
	c flowstore.Counts,
) {
	if !a.hasRows {
		a.hasRows = true
		a.minNS = timeNS
		a.maxNS = timeNS
	} else {
		if timeNS < a.minNS {
			a.minNS = timeNS
		}
		if timeNS > a.maxNS {
			a.maxNS = timeNS
		}
	}

	addCounts(&a.totals, c)
	addCountsMap(a.series, timeNS/a.stepNS, c)

	if srcNode != "" && dstNode != "" {
		addCountsMap(a.pairs, flowstore.PairKey{Src: srcNode, Dst: dstNode, TrafficType: trafficType}, c)
	}
	if srcNode != "" {
		n := a.nodes[srcNode]
		if n == nil {
			n = &nodeCounts{}
			a.nodes[srcNode] = n
		}
		addCounts(&n.sent, c)
	}
	if dstNode != "" {
		n := a.nodes[dstNode]
		if n == nil {
			n = &nodeCounts{}
			a.nodes[dstNode] = n
		}
		// Received mirrors the row's counters: what dst received is what src transmitted.
		n.received.TxBytes += c.RxBytes
		n.received.RxBytes += c.TxBytes
		n.received.TxPkts += c.RxPkts
		n.received.RxPkts += c.TxPkts
		n.received.Flows += c.Flows
	}

	if dstPort != "" && trafficType != flowstore.TrafficPhysical {
		addCountsMap(a.ports, flowstore.PortKey{Port: dstPort, Transport: transport, Service: dstService}, c)
	}
	if transport != "" {
		addCountsMap(a.transports, transport, c)
	}
	if trafficType != "" {
		addCountsMap(a.trafficTypes, trafficType, c)
	}
	if srcUser != "" {
		addCountsMap(a.users, srcUser, c)
	}
	if dstUser != "" && dstUser != srcUser {
		addCountsMap(a.users, dstUser, c)
	}
	if srcOS != "" {
		addCountsMap(a.oses, srcOS, c)
	}
	if dstOS != "" && dstOS != srcOS {
		addCountsMap(a.oses, dstOS, c)
	}
	if srcTags != "" || dstTags != "" {
		addCountsMap(a.tagPairs, tagPairKey{src: srcTags, dst: dstTags}, c)
	}
	if srcUser != "" && dstUser != "" {
		addCountsMap(a.userMatrix, flowstore.MatrixKey{Src: srcUser, Dst: dstUser}, c)
	}
	if srcOS != "" && dstOS != "" {
		addCountsMap(a.osMatrix, flowstore.MatrixKey{Src: srcOS, Dst: dstOS}, c)
	}

	if verdict != "" {
		v := verdict
		if v == flowstore.VerdictPermitted && reversed != 0 {
			v = flowstore.VerdictPermittedReverse
		}
		addCountsMap(a.verdicts, v, c)
		switch {
		case verdict == flowstore.VerdictPermitted && rule >= 0:
			addCountsMap(a.rules, flowstore.RuleKey{PolicyVersion: policyVersion, Rule: rule}, c)
		case verdict == flowstore.VerdictNoRule:
			k := flowstore.UnexplainedKey{
				Src:       endpoint.PolicyIdentity(srcTags, srcUser, srcNode, srcAddr),
				Dst:       endpoint.PolicyIdentity(dstTags, dstUser, dstNode, dstAddr),
				Transport: transport,
				Port:      dstPort,
			}
			addCountsMap(a.unexplained, k, c)
		}
	}

	if path != "" {
		addCountsMap(a.paths, path, c)
		if path == flowstore.PathDERP && derpRegion != "" {
			addCountsMap(a.derpRegions, derpRegion, c)
		}
		peer := endpoint.PeerIdentity(srcNode, srcAddr)
		pp := a.peerPaths[peer]
		if pp == nil {
			pp = &flowstore.PeerPathStat{Peer: peer}
			a.peerPaths[peer] = pp
		}
		if path == flowstore.PathDERP {
			addCounts(&pp.Relayed, c)
		} else {
			addCounts(&pp.Direct, c)
		}
	}
}

func (a *queryAccum) finish(w window, res *flowstore.Result) {
	var earliest, latest time.Time
	if a.hasRows {
		earliest = dbToTime(a.minNS)
		latest = dbToTime(a.maxNS)
	}
	res.Totals = a.totals
	res.Window = w.CoveredRange(earliest, latest)

	series := make([]flowstore.Point, 0, len(a.series))
	for bucket, c := range a.series {
		series = append(series, flowstore.Point{Time: time.Unix(0, bucket*a.stepNS).UTC(), Counts: *c})
	}
	flowstore.SortPoints(series)
	res.Series = series

	pairs := make([]flowstore.PairStat, 0, len(a.pairs))
	for k, c := range a.pairs {
		pairs = append(pairs, flowstore.PairStat{PairKey: k, Counts: *c})
	}
	flowstore.SortPairs(pairs)
	res.Pairs = truncate(pairs, w.TopN)

	nodes := make([]flowstore.NodeStat, 0, len(a.nodes))
	for name, nc := range a.nodes {
		nodes = append(nodes, flowstore.NodeStat{Node: name, Sent: nc.sent, Received: nc.received})
	}
	flowstore.SortNodes(nodes)
	res.Nodes = truncate(nodes, w.TopN)

	ports := make([]flowstore.PortStat, 0, len(a.ports))
	for k, c := range a.ports {
		ports = append(ports, flowstore.PortStat{PortKey: k, Counts: *c})
	}
	flowstore.SortPorts(ports)
	res.Ports = truncate(ports, w.TopN)

	res.Transports = rankLabels(a.transports, w.TopN)
	res.TrafficTypes = rankLabels(a.trafficTypes, w.TopN)
	res.Users = rankLabels(a.users, w.TopN)
	res.OSes = rankLabels(a.oses, w.TopN)

	// Group tag pairs once and feed both Tags and TagMatrix from the same split.
	tags := map[string]*flowstore.Counts{}
	tagMatrix := map[flowstore.MatrixKey]*flowstore.Counts{}
	for pair, c := range a.tagPairs {
		src := endpoint.SplitTags(pair.src)
		dst := endpoint.SplitTags(pair.dst)
		for _, tag := range src {
			addCountsMap(tags, tag, *c)
		}
		for _, tag := range dst {
			if slices.Contains(src, tag) {
				continue
			}
			addCountsMap(tags, tag, *c)
		}
		for _, sv := range src {
			for _, dv := range dst {
				addCountsMap(tagMatrix, flowstore.MatrixKey{Src: sv, Dst: dv}, *c)
			}
		}
	}
	res.Tags = rankLabels(tags, w.TopN)
	res.TagMatrix = rankMatrix(tagMatrix)
	res.UserMatrix = rankMatrix(a.userMatrix)
	res.OSMatrix = rankMatrix(a.osMatrix)

	res.Verdicts = rankLabels(a.verdicts, w.TopN)

	unexplained := make([]flowstore.UnexplainedStat, 0, len(a.unexplained))
	for k, c := range a.unexplained {
		unexplained = append(unexplained, flowstore.UnexplainedStat{UnexplainedKey: k, Counts: *c})
	}
	flowstore.SortUnexplained(unexplained)
	res.Unexplained = truncate(unexplained, w.TopN)

	rules := make([]flowstore.RuleStat, 0, len(a.rules))
	for k, c := range a.rules {
		rules = append(rules, flowstore.RuleStat{PolicyVersion: k.PolicyVersion, Rule: k.Rule, Counts: *c})
	}
	flowstore.SortRules(rules)
	res.Rules = rules

	res.Paths = rankLabels(a.paths, w.TopN)
	res.DERPRegions = rankLabels(a.derpRegions, w.TopN)

	peerPaths := make([]flowstore.PeerPathStat, 0, len(a.peerPaths))
	for _, pp := range a.peerPaths {
		peerPaths = append(peerPaths, *pp)
	}
	flowstore.SortPeerPaths(peerPaths)
	res.PeerPaths = truncate(peerPaths, w.TopN)
}

func rankLabels(m map[string]*flowstore.Counts, topN int) []flowstore.LabelStat {
	out := make([]flowstore.LabelStat, 0, len(m))
	for k, c := range m {
		out = append(out, flowstore.LabelStat{Label: k, Counts: *c})
	}
	flowstore.SortLabels(out)
	return truncate(out, topN)
}

func rankMatrix(cells map[flowstore.MatrixKey]*flowstore.Counts) []flowstore.MatrixCell {
	out := make([]flowstore.MatrixCell, 0, len(cells))
	for k, c := range cells {
		out = append(out, flowstore.MatrixCell{MatrixKey: k, Counts: *c})
	}
	flowstore.SortMatrixCells(out)
	return truncate(out, flowstore.MaxMatrixCellsReturned)
}

// truncate is flowstore.truncate, duplicated because it is unexported (and
// generic, so this package cannot just call it via a value receiver trick).
func truncate[T any](s []T, n int) []T {
	if n > 0 && len(s) > n {
		return s[:n]
	}
	return s
}
