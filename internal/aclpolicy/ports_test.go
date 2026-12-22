package aclpolicy_test

import (
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/aclpolicy"
)

func TestGrantPortsAndProtocols(t *testing.T) {
	runCases(t, []refCase{
		{"wildcard covers TCP", docGrants, grantIP(`"*"`), tcpConn(alice, db, 1), permitted},
		{"wildcard covers UDP", docGrants, grantIP(`"*"`), conn("udp", alice, db, 65535), permitted},
		{"wildcard covers ICMP", docGrants, grantIP(`"*"`), portless("icmp", alice, db), permitted},
		{"wildcard covers ICMPv6", docGrants, grantIP(`"*"`), portless("ipv6-icmp", alice, db), permitted},
		// The page says "*" implies TCP, UDP and ICMP, and the filter's defaultProtos
		// (wgengine/filter/tailcfg.go) are the same.
		{"wildcard does not cover GRE", docGrants, grantIP(`"*"`), portless("gre", alice, db), noRule},
		{"wildcard does not cover SCTP", docGrants, grantIP(`"*"`), conn("sctp", alice, db, 9), noRule},

		{"port covers TCP", docGrants, grantIP(`"443"`), tcpConn(alice, db, 443), permitted},
		{"port covers UDP", docGrants, grantIP(`"443"`), conn("udp", alice, db, 443), permitted},
		{"port covers ICMP", docGrants, grantIP(`"443"`), portless("icmp", alice, db), permitted},
		{"port does not cover SCTP", docGrants, grantIP(`"443"`), conn("sctp", alice, db, 443), noRule},
		{"port does not cover GRE", docGrants, grantIP(`"443"`), portless("gre", alice, db), noRule},
		{"port does not cover another", docGrants, grantIP(`"443"`), tcpConn(alice, db, 444), noRule},
		{"range start", docGrants, grantIP(`"80-443"`), tcpConn(alice, db, 80), permitted},
		{"range end", docGrants, grantIP(`"80-443"`), tcpConn(alice, db, 443), permitted},
		{"before a range", docGrants, grantIP(`"80-443"`), tcpConn(alice, db, 79), noRule},
		{"after a range", docGrants, grantIP(`"80-443"`), tcpConn(alice, db, 444), noRule},
		{"several entries", docGrants, grantIP(`"22", "tcp:8080"`), tcpConn(alice, db, 8080), permitted},

		{"protocol and port", docGrants, grantIP(`"tcp:443"`), tcpConn(alice, db, 443), permitted},
		{"protocol and port, other port", docGrants, grantIP(`"tcp:443"`), tcpConn(alice, db, 80), noRule},
		{"protocol and port, other protocol", docGrants, grantIP(`"tcp:443"`), conn("udp", alice, db, 443), noRule},
		{"protocol and range", docGrants, grantIP(`"tcp:80-443"`), tcpConn(alice, db, 443), permitted},
		{"protocol and range, outside", docGrants, grantIP(`"tcp:80-443"`), tcpConn(alice, db, 444), noRule},
		{"protocol with every port", docGrants, grantIP(`"sctp:*"`), conn("sctp", alice, db, 9), permitted},
		{"protocol with every port, other protocol", docGrants, grantIP(`"sctp:*"`), tcpConn(alice, db, 9), noRule},
		{"protocol number", docGrants, grantIP(`"6:443"`), tcpConn(alice, db, 443), permitted},
		{"ICMP alone", docGrants, grantIP(`"icmp:*"`), portless("icmp", alice, db), permitted},
		{"ICMP alone does not cover TCP", docGrants, grantIP(`"icmp:*"`), tcpConn(alice, db, 443), noRule},

		{"any open port lets ICMP through", srcFilter, grantIP(`"tcp:443"`), portless("icmp", alice, db), permitted},
		{"ICMP alone lets ICMPv6 through", srcFilter, grantIP(`"icmp:*"`), portless("ipv6-icmp", alice, db), permitted},
		{"any open port lets ICMPv6 through", srcFilter, grantIP(`"tcp:443"`), portless("ipv6-icmp", alice, db), permitted},
		{"ICMP still needs the pair", srcFilter, grantIP(`"tcp:443"`), portless("icmp", alice, web), noRule},
		{"Tailscale's own messages pass between a covered pair", srcFilter, grantIP(`"tcp:443"`), portless("tsmp", alice, db), permitted},
		{"Tailscale's own messages need no rule", srcFilter, grantIP(`"tcp:443"`), portless("tsmp", alice, web), permitted},
		{"no ip field lets no ICMP through", docGrants, `{"grants": [{"src": ["*"], "dst": ["tag:db"]}]}`, portless("icmp", alice, db), noRule},

		{"no ip field gives no network access", docGrants,
			`{"grants": [{"src": ["*"], "dst": ["tag:db"], "app": {"example.com/cap/x": [{}]}}]}`, tcpConn(alice, db, 443), noRule},
		{"an app field does not limit the ip field", docGrants,
			`{"grants": [{"src": ["*"], "dst": ["tag:db"], "ip": ["443"], "app": {"example.com/cap/x": [{}]}}]}`, tcpConn(alice, db, 443), permitted},

		{"a missing port is undecidable against a port", docFlowView, grantIP(`"443"`), portless("tcp", alice, db), undetermined},
		{"a missing port is covered by every port", docGrants, grantIP(`"*"`), portless("tcp", alice, db), permitted},
		{"a missing protocol is undecidable against one", docFlowView, grantIP(`"tcp:443"`), conn("unknown", alice, db, 443), undetermined},
		{"a missing protocol is undecidable against every port of one", docFlowView, grantIP(`"tcp:*"`), portless("unknown", alice, db), undetermined},
		{"a missing protocol is undecidable against a bare port", docFlowView, grantIP(`"443"`), conn("unknown", alice, db, 443), undetermined},
		{"a missing protocol does not hide another port", docFlowView, grantIP(`"tcp:443"`), conn("unknown", alice, db, 80), noRule},
	})
}

// Each named alias and its number select the same protocol, whichever form the
// flow record produced.
func TestProtocolAliases(t *testing.T) {
	for _, tc := range []struct{ alias, number, seen string }{
		{"igmp", "2", "igmp"},
		{"ipv4", "4", "4"},
		{"ip-in-ip", "4", "4"},
		{"tcp", "6", "tcp"},
		{"egp", "8", "8"},
		{"igp", "9", "9"},
		{"udp", "17", "udp"},
		{"gre", "47", "gre"},
		{"esp", "50", "esp"},
		{"ah", "51", "ah"},
		{"sctp", "132", "sctp"},
	} {
		c := portless(tc.seen, alice, db)
		switch tc.seen {
		case "tcp", "udp", "sctp":
			c = conn(tc.seen, alice, db, 9)
		}
		other := portless("89", alice, db)
		var cases []refCase
		for _, form := range []string{tc.alias, tc.number} {
			g, a := grantIP(`"`+form+`:*"`), acl("*", "tag:db:*", `"proto": "`+form+`", `)
			cases = append(cases,
				refCase{"grants " + form, docGrants, g, c, permitted},
				refCase{"grants " + form + " only", docGrants, g, other, noRule},
				refCase{"acls " + form, docPolicyFile, a, c, permitted},
				refCase{"acls " + form + " only", docPolicyFile, a, other, noRule})
		}
		t.Run(tc.alias, func(t *testing.T) { runCases(t, cases) })
	}
}

func TestACLDestinations(t *testing.T) {
	const sections = `"hosts": {"nas": "192.168.1.5"}, "groups": {"group:ops": ["bob@example.com"]}, `
	rule := func(dst string) string {
		return `{` + sections + `"acls": [{"action": "accept", "src": ["alice@example.com"], "dst": ["` + dst + `"]}]}`
	}
	to := func(dst aclpolicy.Endpoint, port uint16) aclpolicy.Conn { return tcpConn(alice, dst, port) }
	runCases(t, []refCase{
		{"any host, any port", docPolicyFile, rule("*:*"), to(db, 443), permitted},
		{"any host, one port", docPolicyFile, rule("*:22"), to(db, 22), permitted},
		{"any host, another port", docPolicyFile, rule("*:22"), to(db, 23), noRule},
		{"port list, first", docPolicyFile, rule("tag:db:80,443"), to(db, 80), permitted},
		{"port list, last", docPolicyFile, rule("tag:db:80,443"), to(db, 443), permitted},
		{"port list, between", docPolicyFile, rule("tag:db:80,443"), to(db, 100), noRule},
		{"port range, start", docPolicyFile, rule("tag:db:1000-2000"), to(db, 1000), permitted},
		{"port range, end", docPolicyFile, rule("tag:db:1000-2000"), to(db, 2000), permitted},
		{"port range, after", docPolicyFile, rule("tag:db:1000-2000"), to(db, 2001), noRule},
		{"tag", docPolicyFile, rule("tag:db:22"), to(web, 22), noRule},
		{"user", docPolicyFile, rule("bob@example.com:22"), to(bob, 22), permitted},
		{"group", docPolicyFile, rule("group:ops:22"), to(bob, 22), permitted},
		{"host alias", docPolicyFile, rule("nas:22"), to(host("192.168.1.5"), 22), permitted},
		{"address", docPolicyFile, rule("100.64.0.10:22"), to(db, 22), permitted},
		{"CIDR", docPolicyFile, rule("192.168.1.0/24:22"), to(host("192.168.1.9"), 22), permitted},
		{"bracketed IPv6 address", docPolicyFile, rule("[2001:db8::4]:80"), to(host("2001:db8::4"), 80), permitted},
		{"bracketed IPv6 address, another port", docPolicyFile, rule("[2001:db8::4]:80"), to(host("2001:db8::4"), 81), noRule},
		{"own devices", docExamples, rule("autogroup:self:*"), to(alice2, 22), permitted},
		{"internet", docPolicyFile, rule("autogroup:internet:*"), exit(alice), permitted},
		{"each destination keeps its own ports", docPolicyFile,
			`{"acls": [{"action": "accept", "src": ["*"], "dst": ["tag:db:5432", "tag:web:443"]}]}`, to(db, 443), noRule},
	})
}

func TestACLProtocols(t *testing.T) {
	runCases(t, []refCase{
		{"no proto covers TCP", docPolicyFile, acl("*", "tag:db:*", ""), tcpConn(alice, db, 443), permitted},
		{"no proto covers UDP", docPolicyFile, acl("*", "tag:db:*", ""), conn("udp", alice, db, 53), permitted},
		{"no proto does not cover SCTP", docPolicyFile, acl("*", "tag:db:*", ""), conn("sctp", alice, db, 9), noRule},
		{"no proto does not cover GRE", docPolicyFile, acl("*", "tag:db:*", ""), portless("gre", alice, db), noRule},
		{"proto excludes other protocols", docPolicyFile, acl("*", "tag:db:*", `"proto": "tcp", `), conn("udp", alice, db, 53), noRule},
		{"proto keeps the ports", docPolicyFile, acl("*", "tag:db:443", `"proto": "tcp", `), tcpConn(alice, db, 80), noRule},
		{"ICMP follows any allowed pair", docPolicyFile, acl("*", "tag:db:443", `"proto": "tcp", `), portless("icmp", alice, db), permitted},
		{"ICMP does not follow another pair", docPolicyFile, acl("*", "tag:db:443", ""), portless("icmp", alice, web), noRule},
		{"Tailscale's own messages pass between a covered pair", srcFilter, acl("*", "tag:db:443", `"proto": "tcp", `), portless("tsmp", alice, db), permitted},
		{"a missing protocol is undecidable against a proto", docFlowView, acl("*", "tag:db:*", `"proto": "tcp", `), portless("unknown", alice, db), undetermined},
	})
}
