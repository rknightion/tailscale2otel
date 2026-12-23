package sqlitestore

import (
	"slices"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/flowstore"
)

// Both backends feed the admin flow view. Exercise its Record-to-Query seam
// rather than the individual identity helpers or the SQLite schema.
func TestIntegrationEndpointParity(t *testing.T) {
	now := func() time.Time { return base.Add(time.Minute) }
	memory := flowstore.NewMemory(10, flowstore.WithClock(now))
	sqlite := openIntegrationStore(t, func(o *Options) { o.Now = now })
	counts := func(tx int64) flowstore.Counts {
		return flowstore.Counts{TxBytes: tx, RxBytes: 3, TxPkts: 2, RxPkts: 1, Flows: 1}
	}

	obs := []flowstore.Observation{
		{SrcNode: "router", SrcUser: "owner@example.com", SrcTags: "tag:alpha, , tag:shared",
			DstTags: "tag:beta,tag:shared", Verdict: flowstore.VerdictNoRule, Counts: counts(10)},
		{SrcNode: "unknown", SrcAddr: "192.0.2.10:41100", DstNode: "server",
			DstUser: "operator@example.com", Verdict: flowstore.VerdictNoRule, Counts: counts(20)},
		{SrcNode: "external", Verdict: flowstore.VerdictNoRule, Counts: counts(30)},
		{SrcNode: "external", SrcAddr: "[2001:db8::10]:41641", Path: flowstore.PathDERP, Counts: counts(40)},
		{SrcNode: "unknown", Path: flowstore.PathDirectIPv4, Counts: counts(50)},
		{SrcNode: "router", SrcAddr: "192.0.2.11:41641", SrcUser: "owner@example.com", SrcTags: "tag:alpha",
			Path: flowstore.PathDirectIPv4, Counts: counts(60)},
	}
	for _, o := range obs {
		o.Time = base
		memory.Record(o)
		sqlite.Record(o)
	}
	waitForPersistedRows(t, sqlite, int64(len(obs)))

	wantTags := []flowstore.LabelStat{
		{Label: "tag:alpha", Counts: flowstore.Counts{TxBytes: 70, RxBytes: 6, TxPkts: 4, RxPkts: 2, Flows: 2}},
		{Label: "tag:beta", Counts: counts(10)},
		{Label: "tag:shared", Counts: counts(10)}, // Counts once even though it appears on both endpoints.
	}
	wantMatrix := []flowstore.MatrixCell{
		{MatrixKey: flowstore.MatrixKey{Src: "tag:alpha", Dst: "tag:beta"}, Counts: counts(10)},
		{MatrixKey: flowstore.MatrixKey{Src: "tag:alpha", Dst: "tag:shared"}, Counts: counts(10)},
		{MatrixKey: flowstore.MatrixKey{Src: "tag:shared", Dst: "tag:beta"}, Counts: counts(10)},
		{MatrixKey: flowstore.MatrixKey{Src: "tag:shared", Dst: "tag:shared"}, Counts: counts(10)},
	}
	wantUnexplained := []flowstore.UnexplainedStat{
		{UnexplainedKey: flowstore.UnexplainedKey{Src: "external", Dst: "unidentified"}, Counts: counts(30)},
		{UnexplainedKey: flowstore.UnexplainedKey{Src: "192.0.2.10", Dst: "operator@example.com"}, Counts: counts(20)},
		{UnexplainedKey: flowstore.UnexplainedKey{Src: "tag:alpha, , tag:shared", Dst: "tag:beta,tag:shared"}, Counts: counts(10)},
	}
	wantPeers := []flowstore.PeerPathStat{
		{Peer: "2001:db8::10", Relayed: counts(40)},
		{Peer: "router", Direct: counts(60)},
		{Peer: "unknown", Direct: counts(50)},
	}
	for _, backend := range []struct {
		name  string
		store flowstore.Store
	}{{"memory", memory}, {"sqlite", sqlite}} {
		t.Run(backend.name, func(t *testing.T) {
			got := backend.store.Query(flowstore.Query{Start: base, End: now(), TopN: 10})
			if !slices.Equal(got.Tags, wantTags) {
				t.Errorf("Tags = %+v, want %+v", got.Tags, wantTags)
			}
			if !slices.Equal(got.TagMatrix, wantMatrix) {
				t.Errorf("TagMatrix = %+v, want %+v", got.TagMatrix, wantMatrix)
			}
			if !slices.Equal(got.Unexplained, wantUnexplained) {
				t.Errorf("Unexplained = %+v, want %+v", got.Unexplained, wantUnexplained)
			}
			if !slices.Equal(got.PeerPaths, wantPeers) {
				t.Errorf("PeerPaths = %+v, want %+v", got.PeerPaths, wantPeers)
			}
		})
	}
}
