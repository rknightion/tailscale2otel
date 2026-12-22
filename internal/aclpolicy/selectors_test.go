package aclpolicy_test

import (
	"net/netip"
	"testing"

	"github.com/rknightion/tailscale2otel/v5/internal/aclpolicy"
)

const groups = `"groups": {"group:eng": ["alice@example.com"]}, `

const hosts = `"hosts": {"nas": "192.168.1.5", "office": "192.168.1.0/24"}, `

func TestSourceSelectors(t *testing.T) {
	admin := user("admin@example.com", "100.64.0.4")
	owner := user("owner@example.com", "100.64.0.5")
	stranger := user("stranger@example.net", "100.64.0.6")
	from := func(src aclpolicy.Endpoint) aclpolicy.Conn { return tcpConn(src, db, 443) }

	cases := []refCase{
		{"wildcard covers a user's device", docGrants, grant("*", "tag:db", ""), from(alice), permitted},
		{"wildcard covers a tagged device", docGrants, grant("*", "tag:db", ""), from(web), permitted},
		{"wildcard covers an approved subnet", docGrants, grant("*", "tag:db", ""), from(host("192.168.1.5")), permitted},

		{"user covers their device", docGrants, grant("alice@example.com", "tag:db", ""), from(alice), permitted},
		{"user does not cover another user", docGrants, grant("alice@example.com", "tag:db", ""), from(bob), noRule},
		{"user does not cover a tagged device", docTags, grant("alice@example.com", "tag:db", ""), from(web), noRule},

		{"group covers a member", docPolicyFile, grant("group:eng", "tag:db", groups), from(alice), permitted},
		{"group does not cover others", docPolicyFile, grant("group:eng", "tag:db", groups), from(bob), noRule},
		{"group does not cover a tagged device", docTags, grant("group:eng", "tag:db", groups), from(web), noRule},
		{"undeclared group is undecidable", docFlowView, grant("group:synced@example.com", "tag:db", groups), from(alice), undetermined},

		{"tag covers a device with it", docGrants, grant("tag:web", "tag:db", ""), from(web), permitted},
		{"tag covers a device with several", docTags, grant("tag:web", "tag:db", ""), from(tagDevice("100.64.0.12", "tag:ci", "tag:web")), permitted},
		{"tag does not cover other tags", docGrants, grant("tag:web", "tag:db", ""), from(tagDevice("100.64.0.12", "tag:ci")), noRule},
		{"tag does not cover a user", docTags, grant("tag:web", "tag:db", ""), from(alice), noRule},

		{"address covers itself", docGrants, grant("100.64.0.1", "tag:db", ""), from(alice), permitted},
		{"address does not cover its neighbor", docGrants, grant("100.64.0.1", "tag:db", ""), from(alice2), noRule},
		{"CIDR covers an address in it", docGrants, grant("192.168.1.0/24", "tag:db", ""), from(host("192.168.1.255")), permitted},
		{"CIDR does not cover an address outside", docGrants, grant("192.168.1.0/24", "tag:db", ""), from(host("192.168.2.0")), noRule},
		{"IPv6 address covers itself", docGrants, grant("fd7a:115c:a1e0::1", "tag:db", ""), from(host("fd7a:115c:a1e0::1")), permitted},
		{"IPv6 CIDR does not cover IPv4", docGrants, grant("2001:db8::/32", "tag:db", ""), from(host("192.168.1.5")), noRule},

		{"host alias for an address", docGrants, grant("nas", "tag:db", hosts), from(host("192.168.1.5")), permitted},
		{"host alias does not cover others", docGrants, grant("nas", "tag:db", hosts), from(host("192.168.1.6")), noRule},
		{"host alias for a CIDR", docPolicyFile, grant("office", "tag:db", hosts), from(host("192.168.1.6")), permitted},
		{"host alias with the host prefix", docTargets, grant("host:nas", "tag:db", hosts), from(host("192.168.1.5")), permitted},
		{"host prefix with an undeclared name", docFlowView, grant("host:nowhere", "tag:db", hosts), from(host("192.168.1.5")), undetermined},

		{"owner role covers the Owner", docTargets, grant("autogroup:owner", "tag:db", ""), from(owner), permitted},
		{"owner role does not cover an Admin", docTargets, grant("autogroup:owner", "tag:db", ""), from(admin), noRule},
		{"admin role covers an Admin", docTargets, grant("autogroup:admin", "tag:db", ""), from(admin), permitted},
		{"admin role includes the Owner", docFlowView, grant("autogroup:admin", "tag:db", ""), from(owner), permitted},
		{"admin role does not cover a Member", docTargets, grant("autogroup:admin", "tag:db", ""), from(alice), noRule},
		{"admin role does not cover a tagged device", docTags, grant("autogroup:admin", "tag:db", ""), from(web), noRule},
		{"member covers a Member", docTargets, grant("autogroup:member", "tag:db", ""), from(alice), permitted},
		{"member covers an Admin", docTargets, grant("autogroup:member", "tag:db", ""), from(admin), permitted},
		{"member covers the Owner", docTargets, grant("autogroup:member", "tag:db", ""), from(owner), permitted},
		{"legacy members still works", docPolicyFile, grant("autogroup:members", "tag:db", ""), from(alice), permitted},
		{"member does not cover a tagged device", docTags, grant("autogroup:member", "tag:db", ""), from(web), noRule},
		{"admin role is undecidable for an unknown login", docFlowView, grant("autogroup:admin", "tag:db", ""), from(stranger), undetermined},

		{"tagged covers a tagged device", docTargets, grant("autogroup:tagged", "tag:db", ""), from(web), notNoRule},
		{"tagged does not cover a user", docTargets, grant("autogroup:tagged", "tag:db", ""), from(alice), notPermitted},
		{"danger-all covers every source", docTargets, grant("autogroup:danger-all", "tag:db", ""), from(alice), notNoRule},
		{"shared does not cover a member", docTargets, grant("autogroup:shared", "tag:db", ""), from(alice), notPermitted},
		{"domain covers a member in it", docPolicyFile, grant("user:*@example.org", "tag:db", ""), from(user("carol@example.org", "100.64.0.7")), permitted},
		{"domain does not cover another", docPolicyFile, grant("user:*@example.org", "tag:db", ""), from(alice), noRule},
		{"domain does not cover a longer one", docPolicyFile, grant("user:*@example.org", "tag:db", ""), from(user("mallory@sub.example.org", "100.64.0.7")), noRule},
		{"domain does not cover a tagged device", docTags, grant("user:*@example.org", "tag:db", ""), from(web), noRule},
		// The domain and member autogroups leave out users of shared devices, and an
		// unlisted login may be one.
		{"domain is undecidable for an unknown login", docPolicyFile, grant("user:*@example.net", "tag:db", ""), from(stranger), undetermined},
		{"member is undecidable for an unknown login", docPolicyFile, grant("autogroup:member", "tag:db", ""), from(stranger), undetermined},
		{"other user patterns are undecidable", docFlowView, grant("user:a*@example.com", "tag:db", ""), from(alice), undetermined},

		{"tag is undecidable for an unidentified device", docFlowView, grant("tag:web", "tag:db", ""), from(host("100.64.0.9")), undetermined},
		{"user is undecidable for an unidentified device", docFlowView, grant("alice@example.com", "tag:db", ""), from(host("100.64.0.9")), undetermined},
		{"group is undecidable for an unidentified device", docFlowView, grant("group:eng", "tag:db", groups), from(host("100.64.0.9")), undetermined},
		{"role is undecidable for an unidentified device", docFlowView, grant("autogroup:admin", "tag:db", ""), from(host("100.64.0.9")), undetermined},
		{"member is undecidable for an unidentified device", docFlowView, grant("autogroup:member", "tag:db", ""), from(host("100.64.0.9")), undetermined},
		{"tag is undecidable for an unidentified IPv6 device", docFlowView, grant("tag:web", "tag:db", ""), from(host("fd7a:115c:a1e0::9")), undetermined},
		{"tag does not cover a subnet address", docTags, grant("tag:web", "tag:db", ""), from(host("192.168.1.5")), noRule},
		{"user does not cover a subnet address", docGrants, grant("alice@example.com", "tag:db", ""), from(host("192.168.1.5")), noRule},
		// A record can name the device's owner or tags and carry no address.
		{"tag does not cover a user without an address", docTags, grant("tag:web", "tag:db", ""), from(aclpolicy.Endpoint{User: "alice@example.com"}), noRule},
		{"tag does not cover other tags without an address", docTags, grant("tag:web", "tag:db", ""), from(aclpolicy.Endpoint{Tags: []string{"tag:ci"}}), noRule},
		{"user does not cover a tagged device without an address", docTags, grant("alice@example.com", "tag:db", ""), from(aclpolicy.Endpoint{Tags: []string{"tag:web"}}), noRule},
		{"role does not cover a tagged device without an address", docTags, grant("autogroup:admin", "tag:db", ""), from(aclpolicy.Endpoint{Tags: []string{"tag:web"}}), noRule},
		{"tag is undecidable with nothing known", docFlowView, grant("tag:web", "tag:db", ""), from(aclpolicy.Endpoint{}), undetermined},
		{"user is undecidable with nothing known", docFlowView, grant("alice@example.com", "tag:db", ""), from(aclpolicy.Endpoint{}), undetermined},
		{"address is undecidable without an address", docFlowView, grant("192.168.1.0/24", "tag:db", ""), from(aclpolicy.Endpoint{User: "alice@example.com"}), undetermined},
	}
	for _, r := range []struct{ role, login string }{
		{"it-admin", "it@example.com"},
		{"network-admin", "network@example.com"},
		{"billing-admin", "billing@example.com"},
		{"auditor", "auditor@example.com"},
	} {
		doc := grant("autogroup:"+r.role, "tag:db", "")
		cases = append(cases,
			refCase{r.role + " covers its holder", docTargets, doc, from(user(r.login, "100.64.0.8")), notNoRule},
			refCase{r.role + " does not cover a Member", docTargets, doc, from(alice), notPermitted})
	}
	runCases(t, cases)
}

func TestDestinationSelectors(t *testing.T) {
	to := func(dst aclpolicy.Endpoint) aclpolicy.Conn { return tcpConn(alice, dst, 443) }
	runCases(t, []refCase{
		{"wildcard covers a tailnet device", docGrants, grant("alice@example.com", "*", ""), to(db), permitted},
		{"wildcard covers an approved subnet", docGrants, grant("alice@example.com", "*", ""), to(host("192.168.1.5")), permitted},
		{"user covers their device", docGrants, grant("alice@example.com", "bob@example.com", ""), to(bob), permitted},
		{"user does not cover another user", docGrants, grant("alice@example.com", "bob@example.com", ""), to(alice2), noRule},
		{"group covers a member", docGrants, grant("alice@example.com", "group:ops", `"groups": {"group:ops": ["bob@example.com"]}, `), to(bob), permitted},
		{"tag covers a device with it", docGrants, grant("alice@example.com", "tag:db", ""), to(db), permitted},
		{"tag does not cover other tags", docGrants, grant("alice@example.com", "tag:db", ""), to(web), noRule},
		{"role covers its holder", docGrants, grant("alice@example.com", "autogroup:admin", ""), to(user("admin@example.com", "100.64.0.4")), permitted},
		{"CIDR covers a subnet host", docGrants, grant("alice@example.com", "192.168.1.0/24", ""), to(host("192.168.1.5")), permitted},
		{"CIDR does not cover another subnet", docGrants, grant("alice@example.com", "192.168.1.0/24", ""), to(host("192.168.2.5")), noRule},
		{"IPv6 CIDR covers a host", docGrants, grant("alice@example.com", "2001:db8::/32", ""), to(host("2001:db8::5")), permitted},
		{"host alias covers its address", docGrants, grant("alice@example.com", "nas", hosts), to(host("192.168.1.5")), permitted},
		{"service is undecidable", docFlowView, grant("alice@example.com", "svc:web", ""), to(db), undetermined},

		{"self covers the user's own device", docPolicyFile, grant("autogroup:member", "autogroup:self", ""), to(alice2), permitted},
		{"self does not cover another user's device", docPolicyFile, grant("autogroup:member", "autogroup:self", ""), to(bob), noRule},
		{"self does not cover a tagged device", docPolicyFile, grant("autogroup:member", "autogroup:self", ""), to(db), noRule},
		{"self does not cover two tagged devices", docPolicyFile, grant("*", "autogroup:self", ""), tcpConn(web, tagDevice("100.64.0.12", "tag:web"), 443), noRule},
		{"self does not cover a tagged device without an address", docPolicyFile, grant("autogroup:member", "autogroup:self", ""), to(aclpolicy.Endpoint{Tags: []string{"tag:db"}}), noRule},
		{"self does not cover a tagged source without an address", docPolicyFile, grant("*", "autogroup:self", ""), tcpConn(aclpolicy.Endpoint{Tags: []string{"tag:web"}}, alice, 443), noRule},
		{"self does not cover a subnet address", docPolicyFile, grant("autogroup:member", "autogroup:self", ""), to(host("192.168.1.5")), noRule},
		{"self is undecidable for an unidentified device", docFlowView, grant("autogroup:member", "autogroup:self", ""), to(host("100.64.0.9")), undetermined},
	})
}

// The page defines autogroup:internet as 0.0.0.0/0 and 2000::/3 less a list of
// ranges, so the edges of each range matter.
func TestAutogroupInternet(t *testing.T) {
	doc := grant("alice@example.com", "autogroup:internet", "")
	var cases []refCase
	add := func(a netip.Addr, in bool) {
		name, want := "excludes ", noRule
		if in {
			name, want = "includes ", permitted
		}
		cases = append(cases, refCase{name + a.String(), docTargets, doc, tcpConn(alice, host(a.String()), 443), want})
	}
	edges := func(cidr string, inside bool) {
		first, last := bounds(netip.MustParsePrefix(cidr))
		add(first, inside)
		add(last, inside)
		add(first.Prev(), !inside)
		add(last.Next(), !inside)
	}
	// The page also excludes the largest private range. It has no case here because
	// this repository's commit checks refuse addresses in it.
	for _, cidr := range []string{"172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10", "169.254.0.0/16"} {
		edges(cidr, false)
	}
	edges("2000::/3", true)
	// The page says the documentation ranges count, and Tailscale's own IPv6
	// range is outside 2000::/3.
	for _, a := range []string{"192.0.2.1", "198.51.100.1", "203.0.113.1", "2001:db8::1"} {
		add(netip.MustParseAddr(a), true)
	}
	add(netip.MustParseAddr("fd7a:115c:a1e0::1"), false)
	runCases(t, append(cases,
		refCase{"does not cover a tailnet device without an address", docTargets, doc, tcpConn(alice, aclpolicy.Endpoint{Tags: []string{"tag:db"}}, 443), noRule},
		refCase{"is undecidable without a destination", docFlowView, doc, tcpConn(alice, aclpolicy.Endpoint{}, 443), undetermined},
		refCase{"covers exit traffic", docExitNodes, doc, exit(alice), permitted},
		refCase{"does not grant exit traffic to another source", docExitNodes, doc, exit(bob), notPermitted},
		refCase{"a grant to a tag does not grant exit traffic", docExitNodes, grant("alice@example.com", "tag:db", ""), exit(alice), notPermitted},
		refCase{"the default policy allows exit nodes", docExitNodes, acl("*", "*:*", ""), exit(alice), notNoRule},
	))
}

// bounds returns the first and last address of a range.
func bounds(p netip.Prefix) (first, last netip.Addr) {
	first = p.Masked().Addr()
	b := first.AsSlice()
	for i := p.Bits(); i < len(b)*8; i++ {
		b[i/8] |= 1 << (7 - i%8)
	}
	last, _ = netip.AddrFromSlice(b)
	return first, last
}

func TestIPSets(t *testing.T) {
	const sets = `"hosts": {"sql-server-1": "192.0.2.70"}, "ipsets": {
		"ipset:plain":  ["192.0.2.0/24", "host:sql-server-1", "198.51.100.7"],
		"ipset:range":  ["192.0.2.50-192.0.2.100", "2001:db8::5-2001:db8::9"],
		"ipset:minus":  ["add 192.0.2.0/24", "add 2001:db8::/32", "remove 192.0.2.33"],
		"ipset:order":  ["add 192.0.2.0/24", "remove 192.0.2.0/25", "add 192.0.2.33"],
		"ipset:host":   ["host:sql-server-1"],
		"ipset:nested": ["add 192.0.2.0/24", "remove ipset:host"],
		"ipset:reuse":  ["ipset:host"],
		"ipset:cdn":    ["203.0.113.9"],
		"ipset:net":    ["add autogroup:internet", "remove ipset:cdn"],
		"ipset:loop":   ["add 192.0.2.0/24", "remove ipset:pool"],
		"ipset:pool":   ["ipset:loop"],
		"ipset:half":   ["192.0.2.50-nowhere"],
		"ipset:start":  ["nowhere-192.0.2.100"],
		"ipset:mixed":  ["192.0.2.50-2001:db8::9"],
		"ipset:upside": ["192.0.2.100-192.0.2.50"],
		"ipset:typo":   ["add 192.0.2.0/24", "remove host:nowhere"],
	}, `
	in := func(name, source, set, addr string, want []aclpolicy.Verdict) refCase {
		return refCase{name, source, grant("alice@example.com", set, sets), tcpConn(alice, host(addr), 443), want}
	}
	runCases(t, []refCase{
		in("a bare target is an add", docIPSets, "ipset:plain", "192.0.2.9", permitted),
		in("a bare address is an add", docIPSets, "ipset:plain", "198.51.100.7", permitted),
		in("outside every target", docIPSets, "ipset:plain", "198.51.100.8", noRule),
		in("host target", docIPSets, "ipset:host", "192.0.2.70", permitted),
		in("host target only", docIPSets, "ipset:host", "192.0.2.71", noRule),
		in("range start", docIPSets, "ipset:range", "192.0.2.50", permitted),
		in("range end", docIPSets, "ipset:range", "192.0.2.100", permitted),
		in("before a range", docIPSets, "ipset:range", "192.0.2.49", noRule),
		in("after a range", docIPSets, "ipset:range", "192.0.2.101", noRule),
		in("IPv6 range", docIPSets, "ipset:range", "2001:db8::7", permitted),
		in("after an IPv6 range", docIPSets, "ipset:range", "2001:db8::a", noRule),
		in("removed address", docIPSets, "ipset:minus", "192.0.2.33", noRule),
		in("the rest of a set with a removal", docIPSets, "ipset:minus", "192.0.2.34", permitted),
		in("IPv6 in a set with a removal", docIPSets, "ipset:minus", "2001:db8::1", permitted),
		in("a later add restores a removed address", docIPSets, "ipset:order", "192.0.2.33", permitted),
		in("a removal before it still holds", docIPSets, "ipset:order", "192.0.2.34", noRule),
		in("another set removed", docIPSets, "ipset:nested", "192.0.2.70", noRule),
		in("the rest after another set is removed", docIPSets, "ipset:nested", "192.0.2.71", permitted),
		in("another set added", docIPSets, "ipset:reuse", "192.0.2.70", permitted),
		in("internet in a set", docIPSets, "ipset:net", "203.0.113.8", permitted),
		in("internet less another set", docIPSets, "ipset:net", "203.0.113.9", noRule),
		in("internet in a set excludes private ranges", docIPSets, "ipset:net", "192.168.1.1", noRule),
		// The page forbids both, so what they hold is unknown and must not be guessed.
		in("a set that refers to itself is undecidable", docIPSets, "ipset:loop", "192.0.2.9", undetermined),
		in("a set with an unreadable target is undecidable", docIPSets, "ipset:typo", "192.0.2.9", undetermined),
		in("a range without an end is undecidable", docIPSets, "ipset:half", "192.0.2.60", undetermined),
		in("a range without a start is undecidable", docIPSets, "ipset:start", "192.0.2.60", undetermined),
		in("a range across families is undecidable", docIPSets, "ipset:mixed", "192.0.2.60", undetermined),
		in("a range that runs backwards is undecidable", docIPSets, "ipset:upside", "192.0.2.60", undetermined),
		in("undeclared set is undecidable", docFlowView, "ipset:nowhere", "192.0.2.9", undetermined),
		{"exit traffic to part of the internet is undecidable", docFlowView, grant("alice@example.com", "ipset:net", sets), exit(alice), undetermined},
		{"set as a source", docIPSets, grant("ipset:plain", "tag:db", sets), tcpConn(host("192.0.2.9"), db, 443), permitted},
		{"set as a source excludes others", docIPSets, grant("ipset:plain", "tag:db", sets), tcpConn(host("203.0.113.9"), db, 443), noRule},
		{"set as an acls destination", docIPSets,
			`{"ipsets": {"ipset:prod": ["192.0.2.0/24"]}, "acls": [{"action": "accept", "src": ["*"], "dst": ["ipset:prod:*"]}]}`,
			tcpConn(alice, host("192.0.2.9"), 443), permitted},
	})
}
