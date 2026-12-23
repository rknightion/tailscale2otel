package aclpolicy_test

import (
	"net/netip"
	"slices"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/aclpolicy"
)

// Where the expected results in this package's tests come from. Every case names
// one of these, so a disagreement with the code can be settled by reading the
// page. A case nobody could source says unconfirmed: it pins what the code does
// today, and a deliberate change to that behavior may change the case.
//
// The behavior list is the set of case names: run the tests with -v to read it.
const (
	docPolicyFile = "https://tailscale.com/docs/reference/syntax/policy-file"
	docGrants     = "https://tailscale.com/docs/reference/syntax/grants"
	docTargets    = "https://tailscale.com/docs/reference/targets-and-selectors"
	docIPSets     = "https://tailscale.com/docs/features/tailnet-policy-file/ip-sets"
	docTags       = "https://tailscale.com/docs/features/tags"
	docVia        = "https://tailscale.com/docs/features/access-control/grants/grants-via"
	docACLs       = "https://tailscale.com/docs/features/access-control/acls"
	docExamples   = "https://tailscale.com/docs/reference/examples/acls"
	docExitNodes  = "https://tailscale.com/docs/features/exit-nodes/how-to/setup"

	// The open source client that enforces the rules on each node.
	srcFilter = "https://github.com/tailscale/tailscale/blob/main/wgengine/filter/filter.go"

	// This project's own published promises about the evaluator.
	docFlowView = "docs/flow-view.md, What the evaluator covers and The four verdicts"

	unconfirmed = "current behavior, unconfirmed"
)

// Acceptable outcomes. The last two are for selectors and fields that Tailscale
// documents but docs/flow-view.md does not promise to evaluate: the evaluator may
// say it does not know, but it must not claim the opposite of the page.
var (
	permitted    = []aclpolicy.Verdict{aclpolicy.Permitted}
	noRule       = []aclpolicy.Verdict{aclpolicy.NoRule}
	undetermined = []aclpolicy.Verdict{aclpolicy.Undetermined}
	notNoRule    = []aclpolicy.Verdict{aclpolicy.Permitted, aclpolicy.Undetermined}
	notPermitted = []aclpolicy.Verdict{aclpolicy.NoRule, aclpolicy.Undetermined}
)

// roles is a directory with one login for each role in the Tailscale users API.
var roles = map[string]string{
	"owner@example.com":   "owner",
	"admin@example.com":   "admin",
	"alice@example.com":   "member",
	"bob@example.com":     "member",
	"it@example.com":      "it-admin",
	"network@example.com": "network-admin",
	"billing@example.com": "billing-admin",
	"auditor@example.com": "auditor",
	"carol@example.org":   "member",
}

type refCase struct {
	name   string
	source string
	policy string
	conn   aclpolicy.Conn
	want   []aclpolicy.Verdict
}

func runCases(t *testing.T, cases []refCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.source == "" {
				t.Fatal("the case names no source")
			}
			p := compilePolicy(t, tc.policy, roles)
			got := evaluate(t, p, tc.conn)
			if !slices.Contains(tc.want, got.Verdict) {
				t.Errorf("verdict = %v (%s), want one of %v\nsource: %s\npolicy: %s\nconn: %+v",
					got.Verdict, got.Reason, tc.want, tc.source, tc.policy, tc.conn)
			}
		})
	}
}

func compilePolicy(t *testing.T, doc string, r map[string]string) *aclpolicy.Policy {
	t.Helper()
	p, err := aclpolicy.Compile([]byte(doc), aclpolicy.Directory{Roles: r})
	if err != nil {
		t.Fatalf("Compile: %v\npolicy: %s", err, doc)
	}
	return p
}

// evaluate also holds every result to the contract its consumers rely on
// (internal/flowstore, Observation.Rule): the rule index is a real index when a
// rule matched, and -1 otherwise.
func evaluate(t *testing.T, p *aclpolicy.Policy, c aclpolicy.Conn) aclpolicy.Result {
	t.Helper()
	r := p.Evaluate(c)
	if c.Proto == "tsmp" {
		// The packet filter accepts TSMP before it reads any rule (runIn4 and runIn6
		// in srcFilter), so no rule may be credited with it.
		if r.Verdict != aclpolicy.Permitted || r.Rule != -1 {
			t.Errorf("tsmp = %v by rule %d, want permitted by none", r.Verdict, r.Rule)
		}
	} else if r.Verdict == aclpolicy.Permitted {
		if r.Rule < 0 || r.Rule >= len(p.Rules()) {
			t.Errorf("permitted by rule %d, but the policy has %d rules", r.Rule, len(p.Rules()))
		}
	} else if r.Rule != -1 {
		t.Errorf("verdict %v names rule %d, want -1", r.Verdict, r.Rule)
	}
	if r.Verdict == aclpolicy.Undetermined && r.Reason == "" {
		t.Error("undetermined without a reason, which Result.Reason promises for display")
	}
	return r
}

func user(login, addr string) aclpolicy.Endpoint {
	return aclpolicy.Endpoint{User: login, Addr: netip.MustParseAddr(addr)}
}

func tagDevice(addr string, tags ...string) aclpolicy.Endpoint {
	return aclpolicy.Endpoint{Tags: tags, Addr: netip.MustParseAddr(addr)}
}

func host(addr string) aclpolicy.Endpoint {
	return aclpolicy.Endpoint{Addr: netip.MustParseAddr(addr)}
}

var (
	alice  = user("alice@example.com", "100.64.0.1")
	alice2 = user("alice@example.com", "100.64.0.2")
	bob    = user("bob@example.com", "100.64.0.3")
	db     = tagDevice("100.64.0.10", "tag:db")
	web    = tagDevice("100.64.0.11", "tag:web")
)

const ephemeral = 50000

// conn is a connection as the flow processor reports it: from an ephemeral port
// to a service port.
func conn(proto string, src, dst aclpolicy.Endpoint, port uint16) aclpolicy.Conn {
	return aclpolicy.Conn{
		Src: src, Dst: dst, Proto: proto,
		SrcPort: ephemeral, HasSrcPort: true,
		DstPort: port, HasPort: true,
	}
}

func tcpConn(src, dst aclpolicy.Endpoint, port uint16) aclpolicy.Conn {
	return conn("tcp", src, dst, port)
}

// portless is a connection over a protocol without ports. The flow processor
// drops the ":0" that Tailscale writes there (docs/flow-view.md, Protocols with
// no ports).
func portless(proto string, src, dst aclpolicy.Endpoint) aclpolicy.Conn {
	return aclpolicy.Conn{Src: src, Dst: dst, Proto: proto}
}

// exit is a connection through an exit node, which carries no destination and no
// protocol (https://tailscale.com/docs/features/logging/network-flow-logs). The
// flow processor names a missing protocol "unknown".
func exit(src aclpolicy.Endpoint) aclpolicy.Conn {
	return aclpolicy.Conn{Src: src, Proto: "unknown", IsExit: true}
}

// grant is a policy with one grant of every port and protocol, plus any further
// top level sections.
func grant(src, dst, sections string) string {
	return `{` + sections + `"grants": [{"src": ["` + src + `"], "dst": ["` + dst + `"], "ip": ["*"]}]}`
}

// grantIP is a policy with one grant to tag:db limited by its ip field.
func grantIP(ip string) string {
	return `{"grants": [{"src": ["*"], "dst": ["tag:db"], "ip": [` + ip + `]}]}`
}

// acl is a policy with one legacy rule. extra goes inside the rule.
func acl(src, dst, extra string) string {
	return `{"acls": [{"action": "accept", ` + extra + `"src": ["` + src + `"], "dst": ["` + dst + `"]}]}`
}
