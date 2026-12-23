package aclpolicy_test

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/rknightion/tailscale2otel/v6/internal/aclpolicy"
)

// The store's promises come from its callers and their published behavior:
// docs/flow-view.md (Reading the policy section and The JSON API), issue #302 in
// archive/github-issues-2026-08-14.json (retained traffic must never be joined to
// a rule list that did not judge it) and the exported comments on Store.

const ownerPolicy = `{"grants": [{"src": ["autogroup:owner"], "dst": ["tag:db"], "ip": ["*"]}]}`

func setDocument(t *testing.T, s *aclpolicy.Store, doc string) {
	t.Helper()
	if err := s.SetDocument([]byte(doc)); err != nil {
		t.Fatalf("SetDocument: %v", err)
	}
}

func numbered(i int) string {
	return fmt.Sprintf(`{"grants": [{"src": ["tag:n%d"], "dst": ["*"], "ip": ["*"]}]}`, i)
}

func TestStoreStartsWithoutAPolicy(t *testing.T) {
	var s aclpolicy.Store
	if s.Policy() != nil || s.Err() != nil {
		t.Errorf("zero store: policy %v, error %v, want neither", s.Policy(), s.Err())
	}
	if err := s.SetDirectory(aclpolicy.Directory{Roles: roles}); err != nil {
		t.Errorf("SetDirectory: %v", err)
	}
	if s.Policy() != nil {
		t.Error("roles alone made a policy")
	}
}

func TestStoreCombinesInputsInEitherOrder(t *testing.T) {
	owner := tcpConn(user("owner@example.com", "100.64.0.5"), db, 1)
	verdict := func(s *aclpolicy.Store) aclpolicy.Verdict { return evaluate(t, s.Policy(), owner).Verdict }
	set := func(s *aclpolicy.Store, r map[string]string) {
		if err := s.SetDirectory(aclpolicy.Directory{Roles: r}); err != nil {
			t.Fatalf("SetDirectory: %v", err)
		}
	}

	var docFirst, rolesFirst aclpolicy.Store
	setDocument(t, &docFirst, ownerPolicy)
	if got := verdict(&docFirst); got != aclpolicy.Undetermined {
		t.Errorf("before the roles arrive = %v, want undetermined", got)
	}
	set(&docFirst, roles)
	set(&rolesFirst, roles)
	setDocument(t, &rolesFirst, ownerPolicy)
	for name, s := range map[string]*aclpolicy.Store{"document first": &docFirst, "roles first": &rolesFirst} {
		if got := verdict(s); got != aclpolicy.Permitted {
			t.Errorf("%s = %v, want permitted", name, got)
		}
	}

	set(&docFirst, map[string]string{"owner@example.com": "member"})
	if got := verdict(&docFirst); got != aclpolicy.NoRule {
		t.Errorf("after the role is taken away = %v, want no_rule", got)
	}
}

// SetDocument and SetDirectory promise that an unchanged input is a no-op.
func TestStoreIgnoresUnchangedInputs(t *testing.T) {
	var s aclpolicy.Store
	for range 2 {
		before := s.Policy()
		setDocument(t, &s, ownerPolicy)
		if before != nil && s.Policy() != before {
			t.Error("the same document compiled again")
		}
	}
	var before *aclpolicy.Policy
	for range 2 {
		if err := s.SetDirectory(aclpolicy.Directory{Roles: roles}); err != nil {
			t.Fatalf("SetDirectory: %v", err)
		}
		if before != nil && s.Policy() != before {
			t.Error("the same roles compiled again")
		}
		before = s.Policy()
	}
}

func TestStoreKeepsTheLastGoodPolicy(t *testing.T) {
	var s aclpolicy.Store
	setDocument(t, &s, numbered(1))
	good := s.Policy().Version()

	if err := s.SetDocument([]byte(`{"grants": "not a list"}`)); err == nil {
		t.Fatal("SetDocument accepted a malformed policy")
	}
	if s.Err() == nil {
		t.Error("the store does not report the failure")
	}
	if p := s.Policy(); p == nil || p.Version() != good {
		t.Errorf("policy = %v, want the last one that compiled", p)
	}

	setDocument(t, &s, numbered(2))
	if err := s.Err(); err != nil {
		t.Errorf("a good policy left the old error behind: %v", err)
	}
	if s.Policy().Version() == good {
		t.Error("the new policy is not in force")
	}
}

func TestPolicyVersionIdentifiesTheRuleList(t *testing.T) {
	const a, b = `{"src": ["tag:a"], "dst": ["*"], "ip": ["*"]}`, `{"src": ["tag:b"], "dst": ["*"], "ip": ["*"]}`
	version := func(rules string, r map[string]string) string {
		return compilePolicy(t, `{"grants": [`+rules+`]}`, r).Version()
	}
	base := version(a+","+b, nil)
	if base == "" {
		t.Fatal("empty version")
	}
	if got := version(a+","+b, roles); got != base {
		t.Error("the same rules have two versions")
	}
	if got := version("\n  "+b+",\n// moved\n"+a, nil); got != version(b+","+a, nil) {
		t.Error("reformatting the same rules changed the version")
	}
	if version("", nil) == "" {
		t.Error("a policy without rules has no version, so its traffic looks never evaluated")
	}
	for name, rules := range map[string]string{"reordered": b + "," + a, "shortened": a, "edited": a + "," + a} {
		if version(rules, nil) == base {
			t.Errorf("%s rules keep the old version", name)
		}
	}
	grantOnly := version(a, nil)
	if aclOnly := compilePolicy(t, `{"acls": [{"action": "accept", "src": ["tag:a"], "dst": ["*:*"]}]}`, nil).Version(); aclOnly == grantOnly {
		t.Error("a grant and an acl share a version")
	}
}

func TestStoreRetainsRecentRuleLists(t *testing.T) {
	var s aclpolicy.Store
	if _, ok := s.Snapshot("nothing"); ok {
		t.Error("an empty store has a snapshot")
	}

	versions := make([]string, aclpolicy.MaxRetainedPolicies+1)
	rules := make([][]aclpolicy.Rule, len(versions))
	for i := range versions {
		setDocument(t, &s, numbered(i))
		// Reporting an unchanged policy again is not an edit, so it must not push
		// an older one out.
		setDocument(t, &s, numbered(i))
		versions[i], rules[i] = s.Policy().Version(), s.Policy().Rules()
	}

	if _, ok := s.Snapshot(versions[0]); ok {
		t.Errorf("more than %d rule lists are retained", aclpolicy.MaxRetainedPolicies)
	}
	for i, v := range versions[1:] {
		got, ok := s.Snapshot(v)
		if !ok || len(got) != 1 || got[0].Source != rules[i+1][0].Source || got[0].Kind != rules[i+1][0].Kind {
			t.Errorf("version %d = %+v, %v, want %+v", i+1, got, ok, rules[i+1])
		}
	}
	// Role updates recompile the same rules, so they must not use up the history.
	for i := range len(versions) {
		if err := s.SetDirectory(aclpolicy.Directory{Roles: map[string]string{fmt.Sprintf("u%d@example.com", i): "admin"}}); err != nil {
			t.Fatalf("SetDirectory: %v", err)
		}
	}
	if _, ok := s.Snapshot(versions[1]); !ok {
		t.Error("role updates pushed out a retained rule list")
	}
	if _, ok := s.Snapshot("not a version"); ok {
		t.Error("an unknown version has a snapshot")
	}
}

// Collectors write while the flow path reads. This needs the race detector, which
// hosted CI runs.
func TestStoreConcurrentUse(t *testing.T) {
	var s aclpolicy.Store
	setDocument(t, &s, ownerPolicy)
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			for i := range 10 {
				p := s.Policy()
				if p == nil {
					t.Error("the policy disappeared")
					return
				}
				p.Evaluate(tcpConn(alice, db, 1))
				s.Snapshot(p.Version())
				_ = s.Err()
				_ = s.SetDocument([]byte(numbered(i)))
				_ = s.SetDirectory(aclpolicy.Directory{Roles: roles})
			}
		})
	}
	wg.Wait()
}

func TestSnapshotStateStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	stores := map[string]struct{ write, read aclpolicy.SnapshotStateStore }{}
	mem := aclpolicy.NewMemorySnapshotStateStore()
	stores["memory"] = struct{ write, read aclpolicy.SnapshotStateStore }{mem, mem}
	// A second store on the same path stands in for the restarted exporter.
	stores["file"] = struct{ write, read aclpolicy.SnapshotStateStore }{
		aclpolicy.NewFileSnapshotStateStore(path), aclpolicy.NewFileSnapshotStateStore(path),
	}
	for name, s := range stores {
		t.Run(name, func(t *testing.T) {
			got, err := s.read.Load()
			if err != nil || !reflect.DeepEqual(got, aclpolicy.SnapshotState{}) {
				t.Fatalf("first Load = %+v, %v, want nothing and no error", got, err)
			}
			for _, body := range []string{"{\n  // first\n}", "second"} {
				want := aclpolicy.SnapshotState{Revision: "rev-" + body, Emitted: time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC), Body: body}
				if err := s.write.Save(want); err != nil {
					t.Fatalf("Save: %v", err)
				}
				got, err := s.read.Load()
				if err != nil || got.Revision != want.Revision || got.Body != want.Body || !got.Emitted.Equal(want.Emitted) {
					t.Errorf("Load = %+v, %v, want %+v", got, err, want)
				}
			}
		})
	}
}

// The file holds the raw policy, so the type promises an owner-only file.
func TestSnapshotStateFileIsPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := aclpolicy.NewFileSnapshotStateStore(path).Save(aclpolicy.SnapshotState{Body: "secret"}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("mode = %o, want 600", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("Save left other files behind: %v", entries)
	}
}

func TestSnapshotStateFileErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	if err := os.WriteFile(path, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := aclpolicy.NewFileSnapshotStateStore(path).Load(); err == nil {
		t.Errorf("Load of a damaged file = %+v, want an error (%s)", got, unconfirmed)
	}
	if err := aclpolicy.NewFileSnapshotStateStore(filepath.Join(path, "below-a-file")).Save(aclpolicy.SnapshotState{}); err == nil {
		t.Error("Save under a file succeeded, want an error")
	}
}
