package aclpolicy_test

import (
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/aclpolicy"
)

// docConn is one connection from tag:a to a tagged destination. ICMP and the
// other portless protocols pass port 0.
func docConn(dstTag, proto string, port uint16) aclpolicy.Conn {
	return aclpolicy.Conn{
		Src: tagged("100.64.0.1", "tag:a"), Dst: tagged("100.64.0.2", dstTag),
		Proto: proto, DstPort: port, HasPort: port != 0,
	}
}

type docCase struct {
	name string
	conn aclpolicy.Conn
	want aclpolicy.Verdict
}

func runDocCases(t *testing.T, doc string, cases []docCase) {
	t.Helper()
	p := compile(t, doc)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := verdictOf(t, p, tc.conn); got != tc.want {
				t.Errorf("verdict = %v, want %v", got, tc.want)
			}
		})
	}
}

// https://tailscale.com/kb/1538/grants-syntax: a port or port range "implies
// TCP, UDP, and ICMP access".
func TestTailscaleDocs_GrantPortImpliesICMP(t *testing.T) {
	runDocCases(t, `{"grants": [
		{"src": ["tag:a"], "dst": ["tag:b"], "ip": ["443"]},
		{"src": ["tag:a"], "dst": ["tag:c"], "ip": ["80-443"]},
		{"src": ["tag:a"], "dst": ["tag:d"], "ip": ["tcp:443"]}
	]}`, []docCase{
		{"port icmp", docConn("tag:b", "icmp", 0), aclpolicy.Permitted},
		{"port icmpv6", docConn("tag:b", "ipv6-icmp", 0), aclpolicy.Permitted},
		{"range icmp", docConn("tag:c", "icmp", 0), aclpolicy.Permitted},
		{"port does not imply sctp", docConn("tag:b", "sctp", 443), aclpolicy.NoRule},
		// The page does not list ICMP for "tcp:443", but the packet filter
		// admits it: see TestTailscaleSource_ICMPFollowsTheAddressPair.
		{"proto qualified grant allows icmp", docConn("tag:d", "icmp", 0), aclpolicy.Permitted},
	})
}

// https://tailscale.com/kb/1337/policy-syntax (acls, dst): each destination is
// "<host>:<ports>", so its ports belong to that host alone.
func TestTailscaleDocs_ACLPortsStayWithTheirDestination(t *testing.T) {
	runDocCases(t, `{"acls": [
		{"action": "accept", "src": ["tag:a"], "dst": ["tag:web:443", "tag:db:5432"]}
	]}`, []docCase{
		{"first pair", docConn("tag:web", "tcp", 443), aclpolicy.Permitted},
		{"second pair", docConn("tag:db", "tcp", 5432), aclpolicy.Permitted},
		{"second port on first host", docConn("tag:web", "tcp", 5432), aclpolicy.NoRule},
		{"first port on second host", docConn("tag:db", "tcp", 443), aclpolicy.NoRule},
	})
}

// https://tailscale.com/kb/1337/policy-syntax (acls, dst): ports may be "two or
// more port numbers separated by commas", such as 80,443.
func TestTailscaleDocs_ACLPortList(t *testing.T) {
	runDocCases(t, `{"acls": [
		{"action": "accept", "src": ["tag:a"], "dst": ["tag:b:80,443,1000-2000"]}
	]}`, []docCase{
		{"first", docConn("tag:b", "tcp", 80), aclpolicy.Permitted},
		{"second", docConn("tag:b", "udp", 443), aclpolicy.Permitted},
		{"range in list", docConn("tag:b", "tcp", 1500), aclpolicy.Permitted},
		{"not listed", docConn("tag:b", "tcp", 81), aclpolicy.NoRule},
	})
}

// https://tailscale.com/kb/1337/policy-syntax (acls, proto): an IANA number or a
// named alias limits the rule to that protocol; without it the rule covers TCP
// and UDP; and "if traffic is allowed for a given pair of IP addresses, then
// ICMP will also be allowed".
func TestTailscaleDocs_ACLProto(t *testing.T) {
	runDocCases(t, `{"acls": [
		{"action": "accept", "src": ["tag:a"], "proto": "udp", "dst": ["tag:udp:53"]},
		{"action": "accept", "src": ["tag:a"], "proto": "6",   "dst": ["tag:tcp:*"]},
		{"action": "accept", "src": ["tag:a"], "proto": "gre", "dst": ["tag:gre:*"]},
		{"action": "accept", "src": ["tag:a"], "dst": ["tag:any:*"]}
	]}`, []docCase{
		{"named proto", docConn("tag:udp", "udp", 53), aclpolicy.Permitted},
		{"named proto excludes tcp", docConn("tag:udp", "tcp", 53), aclpolicy.NoRule},
		{"numbered proto", docConn("tag:tcp", "tcp", 22), aclpolicy.Permitted},
		{"numbered proto excludes udp", docConn("tag:tcp", "udp", 22), aclpolicy.NoRule},
		{"portless proto", docConn("tag:gre", "gre", 0), aclpolicy.Permitted},
		{"portless proto excludes tcp", docConn("tag:gre", "tcp", 22), aclpolicy.NoRule},
		{"icmp beside a proto rule", docConn("tag:udp", "icmp", 0), aclpolicy.Permitted},
		{"no proto covers tcp", docConn("tag:any", "tcp", 22), aclpolicy.Permitted},
		{"no proto covers udp", docConn("tag:any", "udp", 22), aclpolicy.Permitted},
		{"no proto covers icmp", docConn("tag:any", "icmp", 0), aclpolicy.Permitted},
		{"no proto excludes sctp", docConn("tag:any", "sctp", 22), aclpolicy.NoRule},
		// Tailscale's packet filter accepts TSMP whatever the rules say
		// (wgengine/filter in tailscale.com), so it is never a finding here.
		{"tsmp stays covered", docConn("tag:any", "tsmp", 0), aclpolicy.Permitted},
	})
}

// Tailscale's packet filter accepts TSMP whatever an acls rule's proto says
// (runIn4 and runIn6 in tailscale.com/wgengine/filter), and a record with no
// protocol cannot be ruled out, so naming a proto must not turn either into a
// finding.
func TestTailscaleDocs_ACLProtoKeepsTSMP(t *testing.T) {
	runDocCases(t, `{"acls": [
		{"action": "accept", "src": ["tag:a"], "proto": "tcp", "dst": ["tag:b:*"]}
	]}`, []docCase{
		{"tsmp", docConn("tag:b", "tsmp", 0), aclpolicy.Permitted},
		{"unknown", docConn("tag:b", "unknown", 0), aclpolicy.Permitted},
		{"udp still excluded", docConn("tag:b", "udp", 22), aclpolicy.NoRule},
	})
}

// https://github.com/tailscale/tailscale/blob/28851d94edfa08fbda26cfd40367f77ee6c33ea1/wgengine/filter/filter.go
// (runIn4, runIn6): TSMP returns Accept without consulting any rule.
func TestTailscaleSource_TSMPIgnoresRules(t *testing.T) {
	for _, doc := range []string{
		`{}`,
		`{"grants": [{"src": ["tag:a"], "dst": ["tag:b"], "ip": ["443"]}]}`,
		`{"grants": [{"src": ["tag:x"], "dst": ["tag:y"], "ip": ["*"]}]}`,
		`{"acls": [{"action": "accept", "src": ["tag:a"], "dst": ["tag:b:443"]}]}`,
	} {
		res := compile(t, doc).Evaluate(docConn("tag:b", "tsmp", 0))
		// No rule is responsible, so none may be counted as exercised.
		if res.Verdict != aclpolicy.Permitted || res.Rule != -1 {
			t.Errorf("%s: tsmp = %v rule %d, want permitted rule -1", doc, res.Verdict, res.Rule)
		}
	}
}

// https://github.com/tailscale/tailscale/blob/28851d94edfa08fbda26cfd40367f77ee6c33ea1/wgengine/filter/match.go
// (matchIPsOnly, used by runIn4 and runIn6 for ICMP): a rule's addresses admit
// ICMP and ICMPv6 whatever protocols it names. The "icmp" alias itself is
// ICMPv4 only (types/ipproto), which does not narrow this.
func TestTailscaleSource_ICMPFollowsTheAddressPair(t *testing.T) {
	runDocCases(t, `{"grants": [
		{"src": ["tag:a"], "dst": ["tag:tcp"],  "ip": ["tcp:443"]},
		{"src": ["tag:a"], "dst": ["tag:ping"], "ip": ["icmp:*"]},
		{"src": ["tag:a"], "dst": ["tag:none"]}
	]}`, []docCase{
		{"tcp grant icmp", docConn("tag:tcp", "icmp", 0), aclpolicy.Permitted},
		{"tcp grant icmpv6", docConn("tag:tcp", "ipv6-icmp", 0), aclpolicy.Permitted},
		{"icmp grant icmpv6", docConn("tag:ping", "ipv6-icmp", 0), aclpolicy.Permitted},
		{"icmp grant still excludes tcp", docConn("tag:ping", "tcp", 443), aclpolicy.NoRule},
		{"a grant with no ip opens nothing", docConn("tag:none", "icmp", 0), aclpolicy.NoRule},
	})
}

// https://tailscale.com/docs/reference/syntax/grants: "*" and a bare port each
// imply "TCP, UDP, and ICMP access". The packet filter agrees: a filter rule
// with no IPProto gets defaultProtos (wgengine/filter/tailcfg.go).
func TestTailscaleDocs_GrantStarIsNotEveryProtocol(t *testing.T) {
	runDocCases(t, `{"grants": [{"src": ["tag:a"], "dst": ["tag:b"], "ip": ["*"]}]}`, []docCase{
		{"tcp", docConn("tag:b", "tcp", 22), aclpolicy.Permitted},
		{"udp", docConn("tag:b", "udp", 22), aclpolicy.Permitted},
		{"icmpv6", docConn("tag:b", "ipv6-icmp", 0), aclpolicy.Permitted},
		{"sctp", docConn("tag:b", "sctp", 22), aclpolicy.NoRule},
		{"gre", docConn("tag:b", "gre", 0), aclpolicy.NoRule},
	})
}

// https://tailscale.com/docs/reference/syntax/grants: a protocol may be "an
// IANA IP protocol number (1-255) or one of the named aliases".
func TestTailscaleDocs_GrantProtocolNumbersAndAliases(t *testing.T) {
	runDocCases(t, `{"grants": [
		{"src": ["tag:a"], "dst": ["tag:num"],   "ip": ["6:443"]},
		{"src": ["tag:a"], "dst": ["tag:sctp"],  "ip": ["132:*"]},
		{"src": ["tag:a"], "dst": ["tag:alias"], "ip": ["ip-in-ip:*"]}
	]}`, []docCase{
		{"numbered tcp", docConn("tag:num", "tcp", 443), aclpolicy.Permitted},
		{"numbered sctp", docConn("tag:sctp", "sctp", 22), aclpolicy.Permitted},
		{"alias", docConn("tag:alias", "4", 0), aclpolicy.Permitted},
		{"numbered tcp excludes udp", docConn("tag:num", "udp", 443), aclpolicy.NoRule},
	})
}
