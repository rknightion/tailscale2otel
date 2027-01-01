package flowlog_test

import (
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/flowlog"
)

// TestConnectionKeyBytesWithSubSecondNonUTCWindow pins the exact identity
// bytes, including the unknown traffic class, that persisted replay keys hash.
func TestConnectionKeyBytesWithSubSecondNonUTCWindow(t *testing.T) {
	zone := time.FixedZone("fixture", 60*60)
	fl := flowlog.FlowLog{
		NodeID: "n-one",
		Start:  time.Date(2026, 7, 26, 13, 0, 0, 123456789, zone),
		End:    time.Date(2026, 7, 26, 13, 0, 5, 100000000, zone),
	}
	cc := flowlog.ConnectionCounts{Proto: -1, Src: "a", Dst: "b"}
	for class, wantClass := range map[string]string{
		"virtual": "virtual", "subnet": "subnet", "exit": "exit", "physical": "physical", "bogus": "unknown", "": "unknown",
	} {
		want := "n-one|2026-07-26T12:00:00.123456789Z|2026-07-26T12:00:05.1Z|" + wantClass + "|-1|a|b"
		if got := flowlog.ConnectionKey(fl, class, cc); got != want {
			t.Errorf("ConnectionKey(%q) = %q, want %q", class, got, want)
		}
	}
}
