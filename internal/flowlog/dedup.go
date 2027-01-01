package flowlog

import (
	"crypto/sha256"
	"strconv"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/dedup"
	"github.com/rknightion/tailscale2otel/v6/internal/semconv"
	"github.com/rknightion/tailscale2otel/v6/internal/telemetry"
)

// DuplicateResult describes whether a connection was new, an exact retry, or
// a retry whose counters conflict with the first observation.
type DuplicateResult uint8

const (
	DuplicateNew DuplicateResult = iota
	DuplicateExact
	DuplicateConflict
)

// Deduplication scopes identify the boundary at which a duplicate was found.
const (
	DedupScopePollBoundary = "poll_boundary"
	DedupScopeCrossSource  = "cross_source"
)

// ConnectionKey returns the bounded identity of one connection. A connection
// is scoped by the reporting node, UTC window, traffic class, protocol and
// endpoints, so identical tuples in separate traffic classes remain distinct.
func ConnectionKey(fl FlowLog, trafficType string, cc ConnectionCounts) string {
	return string(AppendConnectionKey(nil, ConnectionKeyPrefix(fl), trafficType, cc))
}

// ConnectionKeyPrefix returns the leading part of ConnectionKey that every
// connection in one record shares, so a caller can format it once per record.
func ConnectionKeyPrefix(fl FlowLog) string {
	return fl.NodeID + "|" + fl.Start.UTC().Format(time.RFC3339Nano) + "|" +
		fl.End.UTC().Format(time.RFC3339Nano) + "|"
}

// AppendConnectionKey appends the ConnectionKey bytes to dst, given the
// record's ConnectionKeyPrefix.
func AppendConnectionKey(dst []byte, prefix, trafficType string, cc ConnectionCounts) []byte {
	dst = append(dst, prefix...)
	dst = append(dst, boundedTrafficType(trafficType)...)
	dst = append(dst, '|')
	dst = strconv.AppendInt(dst, int64(cc.Proto), 10)
	dst = append(dst, '|')
	dst = append(dst, cc.Src...)
	dst = append(dst, '|')
	return append(dst, cc.Dst...)
}

// CompareConnection records a connection's first counter values and reports
// whether a later observation is exact or conflicts with them.
func CompareConnection(seen *dedup.Set, fl FlowLog, trafficType string, cc ConnectionCounts) DuplicateResult {
	key := AppendConnectionKey(nil, ConnectionKeyPrefix(fl), trafficType, cc)
	return CompareConnectionDigest(seen, sha256.Sum256(key), cc)
}

// CompareConnectionDigest is CompareConnection for a caller that has already
// computed the SHA-256 digest of the connection's ConnectionKey.
func CompareConnectionDigest(seen *dedup.Set, key [sha256.Size]byte, cc ConnectionCounts) DuplicateResult {
	var buf [96]byte // four int64 values and three separators
	switch seen.CompareAndAddDigest(key, sha256.Sum256(appendFingerprint(buf[:0], cc))) {
	case dedup.ResultNew:
		return DuplicateNew
	case dedup.ResultExact:
		return DuplicateExact
	default:
		return DuplicateConflict
	}
}

// ObserveDedupConflict records one bounded conflict point for a duplicate whose
// counter values differ from the first observation.
func ObserveDedupConflict(e telemetry.Emitter, scope, trafficType string) {
	e.Counter(docDedupConflicts.Name, docDedupConflicts.Unit, docDedupConflicts.Description,
		1, telemetry.Attrs{
			"scope":                 scope,
			semconv.AttrTrafficType: boundedTrafficType(trafficType),
		})
}

func boundedTrafficType(trafficType string) string {
	switch trafficType {
	case "virtual", "subnet", "exit", "physical":
		return trafficType
	default:
		return "unknown"
	}
}

func appendFingerprint(dst []byte, cc ConnectionCounts) []byte {
	dst = strconv.AppendInt(dst, cc.TxBytes, 10)
	dst = append(dst, '|')
	dst = strconv.AppendInt(dst, cc.RxBytes, 10)
	dst = append(dst, '|')
	dst = strconv.AppendInt(dst, cc.TxPkts, 10)
	dst = append(dst, '|')
	return strconv.AppendInt(dst, cc.RxPkts, 10)
}
