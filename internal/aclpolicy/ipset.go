package aclpolicy

import (
	"net/netip"
	"strings"
)

// addrSet is a fixed collection of addresses.
type addrSet interface {
	contains(a netip.Addr) bool
}

type prefixSet netip.Prefix

func (p prefixSet) contains(a netip.Addr) bool { return netip.Prefix(p).Contains(a) }

// addrRange is an inclusive range within one address family.
type addrRange struct{ lo, hi netip.Addr }

func (r addrRange) contains(a netip.Addr) bool {
	return a.BitLen() == r.lo.BitLen() && r.lo.Compare(a) <= 0 && a.Compare(r.hi) <= 0
}

var (
	cgnat4    = netip.MustParsePrefix("100.64.0.0/10")
	unicast6  = netip.MustParsePrefix("2000::/3")
	publicSet = internetSet{}
)

// internetSet is autogroup:internet: every IPv4 address except the private,
// CGNAT and link-local ranges, and 2000::/3. Reserved and documentation ranges
// count, because Tailscale defines the group by exclusion:
// https://tailscale.com/docs/reference/targets-and-selectors#autogroupinternet
type internetSet struct{}

func (internetSet) contains(a netip.Addr) bool {
	if !a.Is4() {
		return unicast6.Contains(a)
	}
	return !a.IsPrivate() && !a.IsLinkLocalUnicast() && !cgnat4.Contains(a)
}

// setOp adds a target to an IP set or removes it.
type setOp struct {
	add    bool
	target addrSet
}

// ipSet is a named IP set. Its operations apply in order, so the last one that
// covers an address decides:
// https://tailscale.com/docs/features/tailnet-policy-file/ip-sets#operations
type ipSet struct {
	ops []setOp
	// problem says why the set cannot be read, and is empty when it can. One
	// unreadable operation spoils the whole set: skipping a removal would report
	// a removed address as permitted.
	problem string
}

func (s ipSet) contains(a netip.Addr) bool {
	for i := len(s.ops) - 1; i >= 0; i-- {
		if s.ops[i].target.contains(a) {
			return s.ops[i].add
		}
	}
	return false
}

func compileIPSets(defs map[string][]string, hosts map[string]string) map[string]ipSet {
	out := make(map[string]ipSet, len(defs))
	for name := range defs {
		compileIPSet(name, defs, hosts, out)
	}
	return out
}

// compileIPSet compiles one set, and first the sets it refers to, into out.
func compileIPSet(name string, defs map[string][]string, hosts map[string]string, out map[string]ipSet) ipSet {
	if s, done := out[name]; done {
		return s
	}
	entries, ok := defs[name]
	if !ok {
		return ipSet{problem: name + " is referenced but not declared in the policy"}
	}
	// A set that leads back here finds this entry instead of recursing for ever.
	out[name] = ipSet{problem: name + " refers to itself"}

	var s ipSet
	for _, e := range entries {
		// An entry without an operation adds.
		op, text := "add", strings.TrimSpace(e)
		if first, rest, ok := strings.Cut(text, " "); ok {
			op, text = first, strings.TrimSpace(rest)
		}
		var target addrSet
		if strings.HasPrefix(text, "ipset:") {
			nested := compileIPSet(text, defs, hosts, out)
			if nested.problem != "" {
				s = ipSet{problem: nested.problem}
				break
			}
			target = nested
		} else {
			target = parseSetTarget(text, hosts)
		}
		if target == nil || (op != "add" && op != "remove") {
			s = ipSet{problem: name + " has an entry this evaluator does not understand: " + e}
			break
		}
		s.ops = append(s.ops, setOp{add: op == "add", target: target})
	}
	out[name] = s
	return s
}

// parseSetTarget reads any IP set target except another set. It returns nil for
// one it cannot read.
func parseSetTarget(s string, hosts map[string]string) addrSet {
	if s == "autogroup:internet" {
		return publicSet
	}
	if name, ok := strings.CutPrefix(s, "host:"); ok {
		s = hosts[name]
	}
	if lo, hi, ok := strings.Cut(s, "-"); ok {
		a, errLo := netip.ParseAddr(lo)
		b, errHi := netip.ParseAddr(hi)
		if errLo != nil || errHi != nil || a.BitLen() != b.BitLen() || b.Less(a) {
			return nil
		}
		return addrRange{lo: a, hi: b}
	}
	if p, ok := parsePrefix(s); ok {
		return prefixSet(p)
	}
	return nil
}
