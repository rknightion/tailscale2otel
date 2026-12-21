package tsapi_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// servicesFixture mirrors a real /services response, including the
// addrs/comment/annotations the collector must NOT surface.
const servicesFixture = `{"vipServices":[
  {"id":"vExampleCNTRL","name":"svc:argocd","displayName":"Argo CD","addrs":["100.124.43.64","fd7a:115c:a1e0::7501:2b54"],
   "comment":"managed by the operator","annotations":{"tailscale.com/owner-references":"{...}"},
   "ports":["tcp:443"],"tags":["tag:k8s"]},
  {"name":"svc:grpc","addrs":["100.69.161.118"],"ports":["tcp:443","tcp:80"],"tags":["tag:k8s"]}
]}`

func TestServices_DecodesNameDisplayNamePortsTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/tailnet/example.com/services" {
			http.Error(w, "bad path: "+r.URL.Path, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(servicesFixture))
	}))
	defer srv.Close()

	svcs, err := newClient(t, srv.URL).Services(context.Background())
	if err != nil {
		t.Fatalf("Services: %v", err)
	}
	if len(svcs) != 2 {
		t.Fatalf("len = %d, want 2", len(svcs))
	}
	if svcs[0].ID != "vExampleCNTRL" || svcs[1].ID != "" {
		t.Errorf("service IDs = %q, %q", svcs[0].ID, svcs[1].ID)
	}
	if svcs[0].Name != "svc:argocd" {
		t.Errorf("name = %q", svcs[0].Name)
	}
	if svcs[0].DisplayName != "Argo CD" {
		t.Errorf("display name = %q, want Argo CD", svcs[0].DisplayName)
	}
	if len(svcs[0].Ports) != 1 || svcs[0].Ports[0] != "tcp:443" {
		t.Errorf("ports = %v", svcs[0].Ports)
	}
	if len(svcs[0].Tags) != 1 || svcs[0].Tags[0] != "tag:k8s" {
		t.Errorf("tags = %v", svcs[0].Tags)
	}
	if len(svcs[1].Ports) != 2 {
		t.Errorf("svc grpc ports = %v, want 2", svcs[1].Ports)
	}
}

func TestServiceAddrs_DecodesNameAndAddrs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/tailnet/example.com/services" {
			http.Error(w, "bad path: "+r.URL.Path, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(servicesFixture))
	}))
	defer srv.Close()

	svcs, err := newClient(t, srv.URL).ServiceAddrs(context.Background())
	if err != nil {
		t.Fatalf("ServiceAddrs: %v", err)
	}
	if len(svcs) != 2 {
		t.Fatalf("len = %d, want 2", len(svcs))
	}
	if svcs[0].Name != "svc:argocd" {
		t.Errorf("name = %q, want svc:argocd", svcs[0].Name)
	}
	wantAddrs := []string{"100.124.43.64", "fd7a:115c:a1e0::7501:2b54"}
	if len(svcs[0].Addrs) != len(wantAddrs) || svcs[0].Addrs[0] != wantAddrs[0] || svcs[0].Addrs[1] != wantAddrs[1] {
		t.Errorf("addrs = %v, want %v", svcs[0].Addrs, wantAddrs)
	}
	if svcs[1].Name != "svc:grpc" || len(svcs[1].Addrs) != 1 || svcs[1].Addrs[0] != "100.69.161.118" {
		t.Errorf("svcs[1] = %+v", svcs[1])
	}
}

func TestServiceHosts_Decodes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/tailnet/example.com/services/svc:argocd/devices" {
			http.Error(w, "bad path: "+r.URL.Path, http.StatusNotFound)
			return
		}
		_, _ = w.Write([]byte(`{"hosts":[
		  {"stableNodeID":"n72PkCQgkF11CNTRL","approvalLevel":"approved:auto","configured":"ready"},
		  {"stableNodeID":"nzesx9PCUy11CNTRL","approvalLevel":"pending","configured":"pending"},
		  {"nodeId":"nExampleHost","approvalLevel":"approved:manual","configured":"ready"},
		  {"stableNodeID":"nPrimary","nodeId":"nOther"},
		  {"nodeId":42},
		  {}
		]}`))
	}))
	defer srv.Close()

	hosts, err := newClient(t, srv.URL).ServiceHosts(context.Background(), "svc:argocd")
	if err != nil {
		t.Fatalf("ServiceHosts: %v", err)
	}
	wantIDs := []string{"n72PkCQgkF11CNTRL", "nzesx9PCUy11CNTRL", "nExampleHost", "nPrimary", "", ""}
	if len(hosts) != len(wantIDs) {
		t.Fatalf("len = %d, want %d", len(hosts), len(wantIDs))
	}
	for i, want := range wantIDs {
		if hosts[i].NodeID != want {
			t.Errorf("host[%d] node ID = %q, want %q", i, hosts[i].NodeID, want)
		}
	}
	if hosts[0].NodeID != "n72PkCQgkF11CNTRL" || hosts[0].ApprovalLevel != "approved:auto" || hosts[0].Configured != "ready" {
		t.Errorf("host[0] = %+v", hosts[0])
	}
}

func TestHostInventoryPresence(t *testing.T) {
	for _, body := range []string{`{}`, `{"hosts":null}`, `{"hosts":[]}`} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(body)) }))
		defer srv.Close()
		hosts, err := newClient(t, srv.URL).ServiceHosts(t.Context(), "svc:fixture")
		if err != nil || (hosts != nil) != (body == `{"hosts":[]}`) {
			t.Errorf("hosts response %s: error %v", body, err)
		}
	}
}

func TestDeviceOnlinePresence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"devices":[{},{"connectedToControl":false}]}`))
	}))
	defer srv.Close()
	devs, err := newClient(t, srv.URL).DevicesRich(t.Context())
	if err != nil || len(devs) != 2 || devs[0].ConnectionKnown() || !devs[1].ConnectionKnown() {
		t.Fatalf("missing and offline device states must differ: %v, %v", devs, err)
	}
}
