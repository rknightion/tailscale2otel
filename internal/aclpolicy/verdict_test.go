package aclpolicy_test

import (
	"strings"
	"testing"

	"github.com/rknightion/tailscale2otel/v6/internal/aclpolicy"
)

func TestRulesCombine(t *testing.T) {
	const two = `{"grants": [
		{"src": ["alice@example.com"], "dst": ["tag:db"], "ip": ["tcp:5432"]},
		{"src": ["*"], "dst": ["tag:db"], "ip": ["tcp:22"]},
	]}`
	runCases(t, []refCase{
		{"any source in a list", docGrants, `{"grants": [{"src": ["alice@example.com", "bob@example.com"], "dst": ["tag:db"], "ip": ["*"]}]}`, tcpConn(bob, db, 1), permitted},
		{"any destination in a list", docGrants, `{"grants": [{"src": ["*"], "dst": ["tag:db", "tag:web"], "ip": ["*"]}]}`, tcpConn(bob, web, 1), permitted},
		{"a narrower grant adds to a wider one", docGrants, two, tcpConn(alice, db, 22), permitted},
		{"grants are not mixed across rules", docGrants, two, tcpConn(bob, db, 5432), noRule},
		{"acls and grants coexist", docPolicyFile, `{"acls": [{"action": "accept", "src": ["*"], "dst": ["tag:web:80"]}], "grants": [{"src": ["*"], "dst": ["tag:db"], "ip": ["22"]}]}`, tcpConn(alice, web, 80), permitted},
		{"a definite rule beats an undecidable one", docFlowView, `{"grants": [{"src": ["*"], "dst": ["svc:x"], "ip": ["*"]}, {"src": ["*"], "dst": ["tag:db"], "ip": ["*"]}]}`, tcpConn(alice, db, 1), permitted},
		{"one undecidable rule prevents a no", docFlowView, `{"grants": [{"src": ["*"], "dst": ["svc:x"], "ip": ["*"]}, {"src": ["*"], "dst": ["tag:web"], "ip": ["*"]}]}`, tcpConn(alice, db, 1), undetermined},
		{"an undecidable half of a failed rule does not matter", docFlowView, `{"grants": [{"src": ["bob@example.com"], "dst": ["svc:x"], "ip": ["*"]}]}`, tcpConn(alice, db, 1), noRule},

		{"legacy users and ports fields", docPolicyFile, `{"acls": [{"action": "accept", "users": ["alice@example.com"], "ports": ["tag:db:22"]}]}`, tcpConn(alice, db, 22), permitted},
		{"legacy fields still limit", docPolicyFile, `{"acls": [{"action": "accept", "users": ["alice@example.com"], "ports": ["tag:db:22"]}]}`, tcpConn(bob, db, 22), noRule},
		{"human JSON", docPolicyFile, "{\n// a comment\n\"grants\": [{\"src\": [\"*\"], /* another */ \"dst\": [\"*\"], \"ip\": [\"*\",],},],\n}", tcpConn(alice, db, 1), permitted},

		{"only accept grants anything", docPolicyFile, `{"acls": [{"action": "deny", "src": ["*"], "dst": ["tag:db:*"]}]}`, tcpConn(alice, db, 1), noRule},
		{"no acls section means allow all", docExamples, `{}`, tcpConn(alice, db, 1), permitted},
		{"the default still leaves out GRE", docExamples, `{"groups": {}}`, portless("gre", alice, db), noRule},
		{"an empty acls section denies all", docExamples, `{"acls": []}`, tcpConn(alice, db, 1), noRule},
		{"grants alone replace the default", docExitNodes, `{"grants": [{"src": ["*"], "dst": ["tag:db"], "ip": ["*"]}]}`, tcpConn(alice, web, 1), noRule},
		{"an empty grants section is not the default", docGrants, `{"grants": []}`, tcpConn(alice, db, 1), noRule},
		{"SSH rules open no port", docFlowView, `{"acls": [], "ssh": [{"action": "accept", "src": ["*"], "dst": ["tag:db"], "users": ["root"]}]}`, tcpConn(alice, db, 22), noRule},

		{"a routed grant still grants", docVia, `{"grants": [{"src": ["*"], "dst": ["192.0.2.0/24"], "ip": ["*"], "via": ["tag:router"]}]}`, tcpConn(alice, host("192.0.2.5"), 1), notNoRule},
		{"a posture condition is not a no", docGrants, `{"grants": [{"src": ["*"], "dst": ["tag:db"], "ip": ["*"], "srcPosture": ["posture:mac"]}]}`, tcpConn(alice, db, 1), notNoRule},
	})
}

// Flow logs report both halves of a connection and a policy governs only the
// half that opened it (docs/flow-view.md, The four verdicts). Rules are
// directional (https://tailscale.com/docs/features/access-control/acls), so the
// result has to say which half matched.
func TestReturnTraffic(t *testing.T) {
	const doc = `{"grants": [{"src": ["alice@example.com"], "dst": ["tag:db"], "ip": ["tcp:5432"]}]}`
	p := compilePolicy(t, doc, roles)
	reply := func(c aclpolicy.Conn) aclpolicy.Conn {
		c.Src, c.Dst = c.Dst, c.Src
		c.SrcPort, c.DstPort = c.DstPort, c.SrcPort
		c.HasSrcPort, c.HasPort = c.HasPort, c.HasSrcPort
		return c
	}
	opened := tcpConn(alice, db, 5432)

	for _, tc := range []struct {
		name     string
		conn     aclpolicy.Conn
		verdict  aclpolicy.Verdict
		reversed bool
	}{
		{"opening half", opened, aclpolicy.Permitted, false},
		{"replying half", reply(opened), aclpolicy.Permitted, true},
		{"a connection the other way", tcpConn(db, alice, 5432), aclpolicy.NoRule, false},
		{"a reply from another port", reply(tcpConn(alice, db, 5433)), aclpolicy.NoRule, false},
		{"a reply without its port", aclpolicy.Conn{Src: db, Dst: alice, Proto: "tcp", DstPort: ephemeral, HasPort: true}, aclpolicy.Undetermined, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := evaluate(t, p, tc.conn)
			if got.Verdict != tc.verdict || (got.Verdict == aclpolicy.Permitted && got.Reversed != tc.reversed) {
				t.Errorf("= %v, reversed %v (%s), want %v, reversed %v", got.Verdict, got.Reversed, got.Reason, tc.verdict, tc.reversed)
			}
		})
	}

	t.Run("a rule for the direction seen comes first", func(t *testing.T) {
		both := compilePolicy(t, `{"grants": [
			{"src": ["alice@example.com"], "dst": ["tag:db"], "ip": ["*"]},
			{"src": ["tag:db"], "dst": ["alice@example.com"], "ip": ["*"]}
		]}`, roles)
		got := evaluate(t, both, tcpConn(db, alice, 9))
		if got.Verdict != aclpolicy.Permitted || got.Reversed || got.Rule != 1 {
			t.Errorf("= %+v, want permitted by rule 1 as seen", got)
		}
	})
	t.Run("exit replies", func(t *testing.T) {
		out := compilePolicy(t, grant("alice@example.com", "autogroup:internet", ""), roles)
		// The reply half of exit traffic carries only the tailnet end, as its
		// destination (https://tailscale.com/docs/features/logging/network-flow-logs).
		got := evaluate(t, out, aclpolicy.Conn{Dst: alice, Proto: "unknown", IsExit: true})
		if got.Verdict != aclpolicy.Permitted || !got.Reversed {
			t.Errorf("= %+v, want permitted, reversed", got)
		}
	})
}

// Without the users collector there are no roles, and docs/flow-view.md says the
// evaluator then degrades instead of guessing.
func TestNoRoleDirectory(t *testing.T) {
	for _, sel := range []string{"autogroup:owner", "autogroup:admin", "autogroup:member", "user:*@example.com"} {
		t.Run(sel, func(t *testing.T) {
			p := compilePolicy(t, grant(sel, "tag:db", ""), nil)
			if got := evaluate(t, p, tcpConn(alice, db, 1)); got.Verdict != aclpolicy.Undetermined {
				t.Errorf("without roles = %v, want undetermined", got.Verdict)
			}
		})
	}
	p := compilePolicy(t, grant("alice@example.com", "tag:db", ""), nil)
	if got := evaluate(t, p, tcpConn(alice, db, 1)); got.Verdict != aclpolicy.Permitted {
		t.Errorf("a named user without roles = %v, want permitted", got.Verdict)
	}
}

// The verdict names, rule kinds and rule order are the public JSON API
// (docs/flow-view.md, The JSON API; internal/app/flowsdata, PolicyRule).
func TestPublishedNames(t *testing.T) {
	for v, want := range map[aclpolicy.Verdict]string{
		aclpolicy.Permitted:    "permitted",
		aclpolicy.NoRule:       "no_rule",
		aclpolicy.Undetermined: "undetermined",
	} {
		if got := v.String(); got != want {
			t.Errorf("Verdict(%d) = %q, want %q", v, got, want)
		}
	}

	p := compilePolicy(t, `{
		"grants": [
			{"src": ["tag:one"],   "dst": ["*"], "ip": ["*"]},
			{"src": ["tag:two"],   "dst": ["*"], "ip": ["*"]},
		],
		"acls": [{"action": "accept", "src": ["tag:three"], "dst": ["*:*"]}],
	}`, nil)
	rules := p.Rules()
	if len(rules) != 3 {
		t.Fatalf("%d rules, want 3: %+v", len(rules), rules)
	}
	for _, tc := range []struct{ tag, kind string }{{"tag:one", "grant"}, {"tag:two", "grant"}, {"tag:three", "acl"}} {
		got := evaluate(t, p, tcpConn(tagDevice("100.64.0.20", tc.tag), bob, 1))
		if got.Verdict != aclpolicy.Permitted {
			t.Errorf("%s = %v, want permitted", tc.tag, got.Verdict)
			continue
		}
		r := rules[got.Rule]
		if r.Kind != tc.kind || !strings.Contains(r.Source, tc.tag) {
			t.Errorf("%s matched %+v, want kind %q and its own text", tc.tag, r, tc.kind)
		}
		if strings.Contains(r.Source, "   ") {
			t.Errorf("rule text is not compacted: %q", r.Source)
		}
	}
}

// The flow processor evaluates every connection it emits, so a busy tailnet would
// turn an allocation here into garbage collector load. The budget of zero is
// current behavior, unconfirmed.
func TestEvaluateDoesNotAllocate(t *testing.T) {
	p := compilePolicy(t, `{"grants": [
		{"src": ["alice@example.com"], "dst": ["tag:db"], "ip": ["tcp:5432"]},
		{"src": ["autogroup:admin"], "dst": ["192.168.1.0/24"], "ip": ["22", "udp:53"]}
	]}`, roles)
	for name, c := range map[string]aclpolicy.Conn{
		"permitted": tcpConn(alice, db, 5432),
		"reply":     {Src: db, Dst: alice, Proto: "tcp", SrcPort: 5432, HasSrcPort: true, DstPort: ephemeral, HasPort: true},
		"no rule":   tcpConn(bob, web, 9),
	} {
		if n := testing.AllocsPerRun(100, func() { p.Evaluate(c) }); n != 0 {
			t.Errorf("%s: %v allocations, want none", name, n)
		}
	}
}

func TestMalformedPolicy(t *testing.T) {
	for name, doc := range map[string]string{
		"not JSON":          `{"grants": [`,
		"grants is no list": `{"grants": "not a list"}`,
		"acls is no list":   `{"acls": "not a list"}`,
		// Leaving acls out allows everything, so a policy that cannot be read must not
		// look like one that leaves it out.
		"empty":                    "",
		"only a comment":           "// nothing here",
		"null":                     "null",
		"acls is null":             `{"acls": null}`,
		"grants is null":           `{"grants": null}`,
		"acls is null with grants": `{"acls": null, "grants": []}`,
		"grants is null with acls": `{"grants": null, "acls": []}`,
		"a source is a number":     `{"grants": [{"src": [1], "dst": ["*"], "ip": ["*"]}]}`,
	} {
		if p, err := aclpolicy.Compile([]byte(doc), aclpolicy.Directory{}); err == nil {
			t.Errorf("%s: compiled to %+v, want an error (%s)", name, p.Rules(), unconfirmed)
		}
	}
}
