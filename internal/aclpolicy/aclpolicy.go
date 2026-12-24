// Package aclpolicy compiles a Tailscale network policy and decides whether an
// observed connection is explained by it.
//
// It exists so the admin flow view can reconcile what a tailnet's policy ALLOWS
// against what it actually CARRIED. That is a security-adjacent readout, so the
// design is built around one rule: never state more than the data supports.
//
// Three properties follow, and must be preserved:
//
//   - Matching is THREE-VALUED. A selector matches, definitely does not match,
//     or cannot be decided (an undeclared group, a VIP service, an endpoint
//     carrying no identity). A connection is reported as unexplained only when
//     EVERY rule definitively fails. Collapsing "unknown" into "no" is what
//     would turn this from a diagnostic into a source of confident false alarms.
//   - Return traffic is matched in REVERSE. Flow logs report both halves of a
//     connection, but a policy governs only the direction it was established in.
//     On a live 3h capture, 37% of connections were explained only by the
//     reversed tuple; treating them as unexplained would have buried the real
//     findings under thousands of false ones.
//   - It allows by default only where Tailscale does. A policy that was read and
//     has neither an acls nor a grants section allows everything, as Tailscale's
//     default policy does. An empty section allows nothing. A policy that cannot
//     be read, an empty document included, does not compile: it gives no verdict
//     at all, never "permitted". TSMP alone needs no rule, because the Tailscale
//     packet filter accepts it without one.
//
// Only `accept` rules are evaluated: `grants` (the current syntax) and the
// legacy `acls` list. The `ssh`, `nodeAttrs`, `postures` and `autoApprovers`
// sections govern other things entirely and are out of scope.
package aclpolicy

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	"github.com/tailscale/hujson"

	"github.com/rknightion/tailscale2otel/v6/internal/enrich"
)

// Verdict is the outcome of evaluating one connection against the policy.
type Verdict uint8

const (
	// Undetermined means the policy could not be fully applied — not that the
	// connection is allowed, and not that it is unexplained.
	Undetermined Verdict = iota
	// Permitted means at least one rule definitively covers the connection.
	Permitted
	// NoRule means every rule definitively fails to cover it.
	NoRule
)

func (v Verdict) String() string {
	switch v {
	case Permitted:
		return "permitted"
	case NoRule:
		return "no_rule"
	default:
		return "undetermined"
	}
}

// Directory carries the identity facts a policy REFERENCES but does not
// CONTAIN: which login holds which tailnet role. Without it every autogroup
// over people is undecidable, which the evaluator reports honestly rather than
// guessing.
type Directory struct {
	// Roles maps a login name to its tailnet role ("owner", "admin", "member",
	// …), as the users collector reports it.
	Roles map[string]string
}

// Endpoint is one side of an observed connection.
type Endpoint struct {
	// User is the login the device belongs to; empty on a tag-owned machine.
	User string
	// Tags are the device's ACL tags; empty on a user-owned device.
	Tags []string
	// Addr is the address seen on the wire. Invalid when the record did not
	// carry it, or when the PII filter removed it.
	Addr netip.Addr
}

// unidentified reports whether this endpoint may be a tailnet device whose owner
// and tags the record did not name. No selector over people or tags can be
// decided for one. An address outside Tailscale's ranges is a subnet or internet
// host, which certainly has neither.
func (e Endpoint) unidentified() bool {
	return e.User == "" && len(e.Tags) == 0 &&
		(!e.Addr.IsValid() || enrich.IsTailscaleAddr(e.Addr))
}

// Conn is one observed connection, as the flow processor has it.
type Conn struct {
	Src, Dst Endpoint
	// Proto is the lowercase transport name ("tcp", "udp", "icmp", …).
	Proto string
	// DstPort/SrcPort are valid only when the corresponding Has flag is set;
	// ICMP and truncated records carry none.
	DstPort    uint16
	HasPort    bool
	SrcPort    uint16
	HasSrcPort bool
	// IsExit marks traffic leaving the tailnet through an exit node, which
	// autogroup:internet covers whatever its destination.
	IsExit bool
}

// reversed returns the connection as its return half would appear, so a rule
// written for the establishing direction can be matched against it.
func (c Conn) reversed() Conn {
	return Conn{
		Src: c.Dst, Dst: c.Src,
		Proto:   c.Proto,
		DstPort: c.SrcPort, HasPort: c.HasSrcPort,
		SrcPort: c.DstPort, HasSrcPort: c.HasPort,
		IsExit: c.IsExit,
	}
}

// Result is the outcome of one evaluation.
type Result struct {
	Verdict Verdict
	// Rule indexes into Rules(); -1 when no rule is responsible.
	Rule int
	// Reversed reports that the match was against the return direction.
	Reversed bool
	// Reason explains an Undetermined verdict, for display.
	Reason string
}

// Rule is one evaluable accept rule.
type Rule struct {
	// Kind is "grant" or "acl".
	Kind string
	// Source is the compact original text, for display next to a finding.
	Source string

	src     []selector
	targets []target
}

// target pairs destinations with the ports the rule allows on them. A grant has
// one, shared by all its destinations; an acls rule has one per destination,
// because each carries its own ports.
type target struct {
	dst   []selector
	ports []portSpec
}

// Policy is a compiled, evaluable policy. It is immutable after Compile and
// safe for concurrent use, so it can be swapped in atomically when the ACL
// changes and read from the emit path without locking.
type Policy struct {
	rules []Rule
	// version identifies the rule list, so retained traffic can be joined to the
	// rules it was actually evaluated against rather than to whatever the policy
	// says today (#302). Set once by Compile; see version.go.
	version string
}

// Rules returns the compiled rules in document order. The index is stable and
// is what an "exercised" report joins on.
func (p *Policy) Rules() []Rule { return p.rules }

// tri is a three-valued match outcome.
type tri uint8

const (
	triNo tri = iota
	triYes
	triUnknown
)

// ---------------------------------------------------------------- compiling

// document is the subset of a policy this package evaluates.
type document struct {
	Groups map[string][]string `json:"groups"`
	Hosts  map[string]string   `json:"hosts"`
	IPSets map[string][]string `json:"ipsets"`
	Grants []grant             `json:"grants"`
	ACLs   []legacyACL         `json:"acls"`
}

type grant struct {
	Src []string `json:"src"`
	Dst []string `json:"dst"`
	IP  []string `json:"ip"`
}

type legacyACL struct {
	Action string   `json:"action"`
	Src    []string `json:"src"`
	Proto  string   `json:"proto,omitempty"`
	Dst    []string `json:"dst"`
	// Users and Ports are the legacy names of Src and Dst, which Tailscale still
	// accepts: https://tailscale.com/docs/reference/syntax/policy-file#acls
	Users []string `json:"users,omitempty"`
	Ports []string `json:"ports,omitempty"`
}

// compileCtx carries what selectors need beyond their own text.
type compileCtx struct {
	groups map[string][]string
	hosts  map[string]string
	ipsets map[string]ipSet
	dir    Directory
}

// defaultACL is the rule Tailscale applies to a policy that leaves out its acls
// section: https://tailscale.com/docs/reference/examples/acls#allow-all-default-acl
var defaultACL = legacyACL{Action: "accept", Src: []string{"*"}, Dst: []string{"*:*"}}

// applyDefault adds defaultACL to a policy that has no rule section. A grants
// section replaces the default even without an acls section:
// https://tailscale.com/docs/features/exit-nodes/how-to/setup#grant-access-to-use-an-exit-node
//
// It fails when std is not an object or gives a rule section as null. Tailscale
// documents neither, and reading them as "left out" would allow everything.
func (d *document) applyDefault(std []byte) error {
	var sections map[string]json.RawMessage
	if err := json.Unmarshal(std, &sections); err != nil {
		return err
	}
	if sections == nil {
		return errors.New("the policy is null")
	}
	for name, raw := range sections {
		if (strings.EqualFold(name, "acls") || strings.EqualFold(name, "grants")) &&
			bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
			return fmt.Errorf("the %s section is null", name)
		}
	}
	if d.ACLs != nil || d.Grants != nil {
		return nil
	}
	d.ACLs = []legacyACL{defaultACL}
	return nil
}

// Compile parses a HuJSON policy document into an evaluable Policy. It fails
// rather than degrading on a malformed document: half a policy would produce
// confident, wrong findings.
func Compile(doc []byte, dir Directory) (*Policy, error) {
	std, err := hujson.Standardize(doc)
	if err != nil {
		return nil, fmt.Errorf("standardize policy: %w", err)
	}
	var d document
	if err := json.Unmarshal(std, &d); err != nil {
		return nil, fmt.Errorf("parse policy: %w", err)
	}
	if err := d.applyDefault(std); err != nil {
		return nil, fmt.Errorf("parse policy: %w", err)
	}

	ctx := compileCtx{
		groups: d.Groups,
		hosts:  d.Hosts,
		ipsets: compileIPSets(d.IPSets, d.Hosts),
		dir:    dir,
	}

	p := &Policy{}
	for _, g := range d.Grants {
		ports := g.IP
		if len(ports) == 0 {
			// A grant with no ip: covers no traffic; keep it so it can be
			// reported as unexercised rather than silently dropped.
			ports = nil
		}
		p.rules = append(p.rules, Rule{
			Kind:   "grant",
			Source: compactJSON(g),
			src:    compileSelectors(g.Src, ctx),
			targets: []target{{
				dst:   compileSelectors(g.Dst, ctx),
				ports: compilePorts(ports),
			}},
		})
	}
	for _, a := range d.ACLs {
		// Tailscale's acls list has no deny form; anything else is not an
		// accept rule and must not be treated as one.
		if a.Action != "accept" {
			continue
		}
		if len(a.Src) == 0 {
			a.Src, a.Users = a.Users, nil
		}
		if len(a.Dst) == 0 {
			a.Dst, a.Ports = a.Ports, nil
		}
		// Legacy destinations carry their ports on the string itself.
		targets := make([]target, 0, len(a.Dst))
		for _, dst := range a.Dst {
			host, ports := splitLegacyDst(dst)
			targets = append(targets, target{
				dst:   compileSelectors([]string{host}, ctx),
				ports: compileLegacyPorts(a.Proto, ports),
			})
		}
		p.rules = append(p.rules, Rule{
			Kind:    "acl",
			Source:  compactJSON(a),
			src:     compileSelectors(a.Src, ctx),
			targets: targets,
		})
	}
	p.version = computeVersion(p.rules)
	return p, nil
}

func compactJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

// splitLegacyDst splits "host:port" from a legacy acls destination, handling the
// bracketed form an IPv6 literal takes.
func splitLegacyDst(s string) (host, port string) {
	if strings.HasPrefix(s, "[") {
		if end := strings.LastIndex(s, "]"); end >= 0 {
			host = s[1:end]
			rest := s[end+1:]
			return host, strings.TrimPrefix(rest, ":")
		}
	}
	if i := strings.LastIndex(s, ":"); i >= 0 {
		return s[:i], s[i+1:]
	}
	return s, "*"
}

// parsePrefix accepts a CIDR or a bare address, which stands for a host route.
func parsePrefix(s string) (netip.Prefix, bool) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p, err == nil
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, false
	}
	return netip.PrefixFrom(a, a.BitLen()), true
}
