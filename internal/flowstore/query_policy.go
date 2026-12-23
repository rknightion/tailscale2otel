package flowstore

import (
	"cmp"
	"slices"
	"time"
)

// WithDefaults resolves the backend-independent query defaults. Each backend
// fits the timeline step separately using its own bucket alignment.
func (q Query) WithDefaults(now func() time.Time) Query {
	if q.End.IsZero() {
		q.End = now()
	}
	if q.TopN <= 0 {
		q.TopN = 20
	}
	q.Step = max(q.Step, Resolution)
	return q
}

// CoveredRange reports the retained coverage of a query with defaults applied.
// An unbounded start takes the first match, and the end does not report time
// beyond the last match plus one resolution. Zero times mean no match.
func (q Query) CoveredRange(earliest, latest time.Time) Range {
	r := Range{Start: q.Start, End: q.End}
	if r.Start.IsZero() {
		r.Start = earliest
	}
	if end := latest.Add(Resolution); !latest.IsZero() && end.Before(r.End) {
		r.End = end
	}
	return r
}

// SortPoints orders timeline samples from oldest to newest.
func SortPoints(out []Point) {
	slices.SortFunc(out, func(a, b Point) int { return a.Time.Compare(b.Time) })
}

// SortPairs ranks by descending volume, then by directed pair and traffic type.
func SortPairs(out []PairStat) {
	slices.SortFunc(out, func(a, b PairStat) int {
		if byVolume := cmp.Compare(b.Counts.Bytes(), a.Counts.Bytes()); byVolume != 0 {
			return byVolume
		}
		if a.Src != b.Src {
			return cmp.Compare(a.Src, b.Src)
		}
		if a.Dst != b.Dst {
			return cmp.Compare(a.Dst, b.Dst)
		}
		return cmp.Compare(a.TrafficType, b.TrafficType)
	})
}

// SortNodes ranks by descending combined sent and received volume, then name.
func SortNodes(out []NodeStat) {
	slices.SortFunc(out, func(a, b NodeStat) int {
		if byVolume := cmp.Compare(b.Bytes(), a.Bytes()); byVolume != 0 {
			return byVolume
		}
		return cmp.Compare(a.Node, b.Node)
	})
}

// SortPorts ranks by descending volume, then by port, transport and service.
func SortPorts(out []PortStat) {
	slices.SortFunc(out, func(a, b PortStat) int {
		if byVolume := cmp.Compare(b.Counts.Bytes(), a.Counts.Bytes()); byVolume != 0 {
			return byVolume
		}
		if a.Port != b.Port {
			return cmp.Compare(a.Port, b.Port)
		}
		if a.Transport != b.Transport {
			return cmp.Compare(a.Transport, b.Transport)
		}
		return cmp.Compare(a.Service, b.Service)
	})
}

// SortMatrixCells ranks by descending volume, then by directed pair.
func SortMatrixCells(out []MatrixCell) {
	slices.SortFunc(out, func(a, b MatrixCell) int {
		if byVolume := cmp.Compare(b.Counts.Bytes(), a.Counts.Bytes()); byVolume != 0 {
			return byVolume
		}
		if a.Src != b.Src {
			return cmp.Compare(a.Src, b.Src)
		}
		return cmp.Compare(a.Dst, b.Dst)
	})
}

// SortLabels ranks by descending volume, then by label.
func SortLabels(out []LabelStat) {
	slices.SortFunc(out, func(a, b LabelStat) int {
		if byVolume := cmp.Compare(b.Counts.Bytes(), a.Counts.Bytes()); byVolume != 0 {
			return byVolume
		}
		return cmp.Compare(a.Label, b.Label)
	})
}

// SortUnexplained ranks by descending volume, then by relationship key.
func SortUnexplained(out []UnexplainedStat) {
	slices.SortFunc(out, func(a, b UnexplainedStat) int {
		if byVolume := cmp.Compare(b.Counts.Bytes(), a.Counts.Bytes()); byVolume != 0 {
			return byVolume
		}
		if a.Src != b.Src {
			return cmp.Compare(a.Src, b.Src)
		}
		if a.Dst != b.Dst {
			return cmp.Compare(a.Dst, b.Dst)
		}
		if a.Transport != b.Transport {
			return cmp.Compare(a.Transport, b.Transport)
		}
		return cmp.Compare(a.Port, b.Port)
	})
}

// SortRules orders by policy version and rule index, regardless of volume.
func SortRules(out []RuleStat) {
	slices.SortFunc(out, func(a, b RuleStat) int {
		if a.PolicyVersion != b.PolicyVersion {
			return cmp.Compare(a.PolicyVersion, b.PolicyVersion)
		}
		return cmp.Compare(a.Rule, b.Rule)
	})
}

// SortPeerPaths ranks by descending relayed volume first, so a peer needing
// attention is not buried under working direct traffic. Direct volume and peer
// name break ties.
func SortPeerPaths(out []PeerPathStat) {
	slices.SortFunc(out, func(a, b PeerPathStat) int {
		if byRelayed := cmp.Compare(b.Relayed.Bytes(), a.Relayed.Bytes()); byRelayed != 0 {
			return byRelayed
		}
		if byDirect := cmp.Compare(b.Direct.Bytes(), a.Direct.Bytes()); byDirect != 0 {
			return byDirect
		}
		return cmp.Compare(a.Peer, b.Peer)
	})
}
