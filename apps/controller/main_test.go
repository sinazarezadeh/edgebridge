package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type fakeProxmox struct{}

func (fakeProxmox) ListNodes() ([]Node, error) {
	return []Node{{ID: "n1", Name: "node-1", Status: "online"}}, nil
}
func (fakeProxmox) ListGuests(string) ([]Guest, error) {
	return []Guest{{ID: "100", Type: "lxc", Status: "running"}}, nil
}
func (fakeProxmox) TestGuestPort(Guest, int) error { return nil }

type fakeTunnel struct {
	fail             bool
	ensured, removed int
}

func (p *fakeTunnel) Ensure(Service) error {
	p.ensured++
	if p.fail {
		return fmt.Errorf("forced failure")
	}
	return nil
}
func (p *fakeTunnel) Remove(Service) error { p.removed++; return nil }

type fakeProxy struct{ removed int }

func (p *fakeProxy) Ensure(Service, string) error { return nil }
func (p *fakeProxy) Remove(Service) error         { p.removed++; return nil }

type fakeDNS struct{ fail bool }

func (p *fakeDNS) EnsureRecord(string, string) error {
	if p.fail {
		return fmt.Errorf("forced failure")
	}
	return nil
}
func (p *fakeDNS) DeleteRecord(string) error { return nil }

func TestProxmoxInventoryClient(t *testing.T) {
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("Authorization") != "PVEAPIToken=id=secret" {
			t.Fatalf("missing token")
		}
		var data any
		switch r.URL.Path {
		case "/api2/json/nodes":
			data = []map[string]string{{"node": "pve-1", "status": "online"}}
		case "/api2/json/nodes/pve-1/qemu":
			data = []map[string]any{{"vmid": 101, "name": "vm", "status": "running"}}
		case "/api2/json/nodes/pve-1/lxc":
			data = []map[string]any{{"vmid": 102, "name": "ct", "status": "stopped"}}
		default:
			return &http.Response{StatusCode: 404, Body: io.NopCloser(strings.NewReader(`{}`)), Header: make(http.Header), Request: r}, nil
		}
		body, _ := json.Marshal(map[string]any{"data": data})
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(body))), Header: make(http.Header), Request: r}, nil
	})}
	p, err := NewProxmoxAPI("https://pve.local", "id", "secret", false)
	if err != nil {
		t.Fatal(err)
	}
	p.client = client
	nodes, err := p.ListNodes()
	if err != nil || len(nodes) != 1 {
		t.Fatalf("nodes: %v %#v", err, nodes)
	}
	guests, err := p.ListGuests("pve-1")
	if err != nil || len(guests) != 2 {
		t.Fatalf("guests: %v %#v", err, guests)
	}
}

func TestCreateAndListService(t *testing.T) {
	s := NewStore()
	req := httptest.NewRequest("POST", "/api/v1/services", strings.NewReader(`{"name":"jellyfin","hostname":"jellyfin.example.com","target_port":8096}`))
	w := httptest.NewRecorder()
	s.servicesHandler(w, req)
	if w.Code != 201 {
		t.Fatalf("create status %d", w.Code)
	}
	req = httptest.NewRequest("GET", "/api/v1/services", nil)
	w = httptest.NewRecorder()
	s.servicesHandler(w, req)
	if w.Code != 200 {
		t.Fatalf("list status %d", w.Code)
	}
	s.RLock()
	var id string
	for key := range s.services {
		id = key
		break
	}
	s.RUnlock()
	req = httptest.NewRequest("POST", "/api/v1/services/"+id+"/publish", nil)
	w = httptest.NewRecorder()
	s.servicesHandler(w, req)
	if w.Code != 202 {
		t.Fatalf("publish status %d", w.Code)
	}
}

func TestUpdateService(t *testing.T) {
	s := NewStore()
	create := httptest.NewRequest("POST", "/api/v1/services", strings.NewReader(`{"name":"demo","hostname":"demo.example.com","target_port":80}`))
	cw := httptest.NewRecorder()
	s.servicesHandler(cw, create)
	if cw.Code != http.StatusCreated {
		t.Fatalf("create status=%d", cw.Code)
	}
	var svc Service
	if err := json.Unmarshal(cw.Body.Bytes(), &svc); err != nil {
		t.Fatal(err)
	}
	update := httptest.NewRequest("PUT", "/api/v1/services/"+svc.ID, strings.NewReader(`{"name":"updated","hostname":"new.example.com","node_id":"n1","guest_id":"101","target_port":8096,"in_port":8096}`))
	uw := httptest.NewRecorder()
	s.servicesHandler(uw, update)
	if uw.Code != http.StatusOK {
		t.Fatalf("update status=%d body=%s", uw.Code, uw.Body.String())
	}
	var got Service
	if err := json.Unmarshal(uw.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "updated" || got.Hostname != "new.example.com" || got.NodeID != "n1" || got.GuestID != "101" || got.TargetPort != 8096 || got.InPort != 8096 || got.Status != Draft {
		t.Fatalf("unexpected updated service: %#v", got)
	}
}

func TestRejectsUndefinedGuestNode(t *testing.T) {
	s := NewStore()
	r := httptest.NewRequest("POST", "/api/v1/services", strings.NewReader(`{"name":"ssh","hostname":"ssh.example.com","node_id":"undefined","guest_id":"100","target_port":22}`))
	w := httptest.NewRecorder()
	s.servicesHandler(w, r)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "invalid_guest_selection") {
		t.Fatalf("expected invalid guest selection, status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestHostServiceActionLifecycle(t *testing.T) {
	s := NewStore()
	create := httptest.NewRequest("POST", "/api/v1/agents/linux-1/host-services/nginx.service/action", strings.NewReader(`{"action":"restart"}`))
	cw := httptest.NewRecorder()
	s.agentDetailHandler(cw, create)
	if cw.Code != 202 || !strings.Contains(cw.Body.String(), `"status":"Pending"`) {
		t.Fatalf("expected pending host action, got %d %s", cw.Code, cw.Body.String())
	}
	desired := httptest.NewRecorder()
	s.agentDetailHandler(desired, httptest.NewRequest("GET", "/api/v1/agents/linux-1/desired-state", nil))
	if desired.Code != 200 || !strings.Contains(desired.Body.String(), `"service_name":"nginx.service"`) {
		t.Fatalf("expected host action in desired state, got %s", desired.Body.String())
	}
	report := httptest.NewRecorder()
	s.agentDetailHandler(report, httptest.NewRequest("POST", "/api/v1/agents/linux-1/report", strings.NewReader(`{"host_service":"nginx.service","action":"restart","status":"Active"}`)))
	if report.Code != 200 || !strings.Contains(report.Body.String(), `"status":"Active"`) {
		t.Fatalf("expected host action report, got %d %s", report.Code, report.Body.String())
	}
	desired = httptest.NewRecorder()
	s.agentDetailHandler(desired, httptest.NewRequest("GET", "/api/v1/agents/linux-1/desired-state", nil))
	if strings.Contains(desired.Body.String(), `"service_name":"nginx.service"`) {
		t.Fatalf("completed action should not remain pending: %s", desired.Body.String())
	}
}

func TestHostServiceActionRejectsUnsafeInput(t *testing.T) {
	if validHostServiceName("../../etc") || validHostServiceName("service name") {
		t.Fatal("unsafe host service names must be rejected")
	}
}

func TestDesiredStateIsScopedToAgentNode(t *testing.T) {
	s := NewStore()
	s.agents["agent-1"] = Agent{ID: "agent-1", NodeID: "linux-1"}
	s.services["svc-1"] = Service{ID: "svc-1", NodeID: "linux-1", Status: Active}
	s.services["svc-2"] = Service{ID: "svc-2", NodeID: "other-node", Status: Active}
	w := httptest.NewRecorder()
	s.agentDetailHandler(w, httptest.NewRequest("GET", "/api/v1/agents/agent-1/desired-state", nil))
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"svc-1"`) || strings.Contains(w.Body.String(), `"id":"svc-2"`) {
		t.Fatalf("desired state was not node-scoped: %s", w.Body.String())
	}
}

func TestAuthMiddleware(t *testing.T) {
	h := auth("secret", "admin", "password")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	r := httptest.NewRequest("GET", "/api/v1/services", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatalf("unauthenticated status %d", w.Code)
	}
	r.Header.Set("Authorization", "Bearer secret")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("authenticated status %d", w.Code)
	}
}

func TestSettingsReportsAgentMode(t *testing.T) {
	t.Setenv("EDGE_PROXMOX_MODE", "agent")
	t.Setenv("PROXMOX_API_URL", "")
	t.Setenv("PROXMOX_TOKEN_ID", "")
	w := httptest.NewRecorder()
	settingsHandler(w, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"mode":"agent"`) || !strings.Contains(w.Body.String(), `"configured":true`) {
		t.Fatalf("unexpected settings response: %s", w.Body.String())
	}
}

func TestRBACRoles(t *testing.T) {
	h := authRoles(map[string]string{"admin": "a", "operator": "o", "viewer": "v"}, "admin", "password")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	r := httptest.NewRequest("POST", "/api/v1/services", nil)
	r.Header.Set("Authorization", "Bearer v")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("viewer write status=%d", w.Code)
	}
	r.Header.Set("Authorization", "Bearer o")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("operator write status=%d", w.Code)
	}
	r.URL.Path = "/api/v1/agents"
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatalf("operator agents status=%d", w.Code)
	}
	for _, role := range []string{"viewer", "operator"} {
		r = httptest.NewRequest("POST", "/api/v1/settings", nil)
		r.Header.Set("Authorization", "Bearer "+map[string]string{"viewer": "v", "operator": "o"}[role])
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatalf("%s settings write status=%d", role, w.Code)
		}
	}
	r = httptest.NewRequest("POST", "/api/v1/settings", nil)
	r.Header.Set("Authorization", "Bearer a")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 204 {
		t.Fatalf("admin settings status=%d", w.Code)
	}
}

func TestRBACMutationMatrix(t *testing.T) {
	h := authRoles(map[string]string{"admin": "a", "operator": "o", "viewer": "v"}, "admin", "password")(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	cases := []struct {
		method, path string
		operator     int
	}{
		{http.MethodPost, "/api/v1/services", http.StatusNoContent},
		{http.MethodPut, "/api/v1/services/svc-1", http.StatusNoContent},
		{http.MethodDelete, "/api/v1/services/svc-1", http.StatusNoContent},
		{http.MethodPost, "/api/v1/services/svc-1/publish", http.StatusNoContent},
		{http.MethodPost, "/api/v1/services/svc-1/validate", http.StatusNoContent},
		{http.MethodPost, "/api/v1/services/svc-1/resume", http.StatusNoContent},
		{http.MethodPost, "/api/v1/services/svc-1/suspend", http.StatusNoContent},
		{http.MethodPost, "/api/v1/domains", http.StatusNoContent},
		{http.MethodDelete, "/api/v1/domains/example.com", http.StatusNoContent},
		{http.MethodPost, "/api/v1/certificates", http.StatusNoContent},
		{http.MethodDelete, "/api/v1/certificates/cert-1", http.StatusNoContent},
		{http.MethodPost, "/api/v1/settings", http.StatusForbidden},
		{http.MethodPost, "/api/v1/agents", http.StatusForbidden},
		{http.MethodPost, "/api/v1/agents/a/report", http.StatusForbidden},
		{http.MethodPost, "/api/v1/agents/a/inventory", http.StatusForbidden},
		{http.MethodPost, "/api/v1/agents/a/host-services/sshd.service/action", http.StatusForbidden},
	}
	for _, tc := range cases {
		for role, token := range map[string]string{"admin": "a", "operator": "o", "viewer": "v"} {
			r := httptest.NewRequest(tc.method, tc.path, nil)
			r.Header.Set("Authorization", "Bearer "+token)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			want := tc.operator
			if role == "admin" {
				want = http.StatusNoContent
			} else if role == "viewer" {
				want = http.StatusForbidden
			}
			if w.Code != want {
				t.Fatalf("%s %s as %s: got %d want %d", tc.method, tc.path, role, w.Code, want)
			}
		}
	}
}

func TestRequestControlsAddsCorrelationIDAndLimitsClients(t *testing.T) {
	h := requestControls(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	r := httptest.NewRequest("GET", "/health", nil)
	r.RemoteAddr = "192.0.2.10:1234"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNoContent || w.Header().Get("X-Request-ID") == "" {
		t.Fatalf("missing request correlation ID: status=%d headers=%v", w.Code, w.Header())
	}
	limiter := newRateLimiter(1, time.Minute)
	now := time.Now()
	if !limiter.allow("client", now) || limiter.allow("client", now) {
		t.Fatal("rate limiter did not reject the second request")
	}
}

func TestIdempotencyReplaysMutationResponse(t *testing.T) {
	calls := 0
	h := idempotency(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeJSON(w, http.StatusCreated, map[string]int{"calls": calls})
	}), nil)
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest("POST", "/api/v1/services", nil)
		r.Header.Set("Idempotency-Key", "same-request")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusCreated || w.Body.String() != `{"calls":1}`+"\n" {
			t.Fatalf("unexpected replay %d: %d %s", i, w.Code, w.Body.String())
		}
	}
	if calls != 1 {
		t.Fatalf("mutation executed %d times", calls)
	}
}

func TestAuditLogRecordsEvents(t *testing.T) {
	s := NewStore()
	s.audit("service.created", "service", "svc-1", map[string]any{"hostname": "demo.example.com"})
	r := httptest.NewRequest("GET", "/api/v1/audit-logs", nil)
	w := httptest.NewRecorder()
	s.auditHandler(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "service.created") {
		t.Fatalf("audit status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestInventoryHandler(t *testing.T) {
	s := NewStore()
	s.proxmox = fakeProxmox{}
	r := httptest.NewRequest("GET", "/api/v1/inventory", nil)
	w := httptest.NewRecorder()
	s.inventoryHandler(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "node-1") {
		t.Fatalf("inventory status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestCloudflareZoneImportFollowsPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer cf-token" {
			t.Fatalf("missing Cloudflare authorization")
		}
		page := r.URL.Query().Get("page")
		if page == "1" {
			_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z1","name":"one.example","status":"active"}],"result_info":{"total_pages":2}}`))
			return
		}
		_, _ = w.Write([]byte(`{"success":true,"result":[{"id":"z2","name":"two.example","status":"active"}],"result_info":{"total_pages":2}}`))
	}))
	defer server.Close()
	t.Setenv("CLOUDFLARE_API_URL", server.URL)
	t.Setenv("CLOUDFLARE_API_TOKEN", "cf-token")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "account")
	w := httptest.NewRecorder()
	settingsHandler(w, httptest.NewRequest("GET", "/api/v1/settings/cloudflare/zones", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "one.example") || !strings.Contains(w.Body.String(), "two.example") {
		t.Fatalf("pagination import failed: %d %s", w.Code, w.Body.String())
	}
}

func TestPipelineRollsBackWhenDNSFails(t *testing.T) {
	tunnel := &fakeTunnel{}
	proxy := &fakeProxy{}
	dns := &fakeDNS{fail: true}
	p := Pipeline{Tunnel: tunnel, Proxy: proxy, DNS: dns}
	err := p.Provision(Service{Hostname: "demo.example.com", TargetIP: "192.168.1.10", TargetPort: 80})
	if err == nil || tunnel.removed != 1 || proxy.removed != 1 {
		t.Fatalf("rollback failed: err=%v tunnel=%d proxy=%d", err, tunnel.removed, proxy.removed)
	}
}

func TestPipelineRejectsUnsafeTargets(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "0.0.0.0", "169.254.169.254"} {
		if err := (Pipeline{}).Validate(Service{Hostname: "demo.example.com", TargetIP: ip, TargetPort: 80}); err == nil {
			t.Fatalf("accepted unsafe target %s", ip)
		}
	}
}

func TestRuntimeProvidersWriteAtomically(t *testing.T) {
	dir := t.TempDir()
	s := Service{ID: "svc-1", Hostname: "demo.example.com", TargetIP: "192.168.1.10", TargetPort: 80, Protocol: "http"}
	tunnel := fileTunnelProvider{dir: dir}
	p := fileProxyProvider{dir: dir}
	if err := tunnel.Ensure(s); err != nil {
		t.Fatal(err)
	}
	if err := p.Ensure(s, "192.168.1.10:80"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "tunnel-svc-1.toml")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "proxy-svc-1.Caddyfile")); err != nil {
		t.Fatal(err)
	}
}

func TestServerTunnelProviderRejectsPortCollision(t *testing.T) {
	p := &fileServerTunnelProvider{dir: t.TempDir(), bind: "0.0.0.0", token: "token"}
	first := Service{ID: "svc-a", InPort: 2200}
	second := Service{ID: "svc-b", InPort: 2200}
	if err := p.Ensure(first); err != nil {
		t.Fatal(err)
	}
	if err := p.Ensure(second); err == nil || !strings.Contains(err.Error(), "already assigned") {
		t.Fatalf("expected port collision, got %v", err)
	}
	if err := p.Remove(first); err != nil {
		t.Fatal(err)
	}
	if err := p.Ensure(second); err != nil {
		t.Fatalf("port was not released after removal: %v", err)
	}
}

func TestACMETLSModeRequiresCertificateManager(t *testing.T) {
	p := fileProxyProvider{dir: t.TempDir()}
	err := p.Ensure(Service{ID: "svc-acme", Hostname: "tls.example.test", TLSMode: "acme", TargetIP: "192.0.2.10", TargetPort: 443}, "192.0.2.10:443")
	if err == nil || !strings.Contains(err.Error(), "certificate manager") {
		t.Fatalf("ACME mode did not select certificate manager: %v", err)
	}
}

func TestEnrollmentSignsClientCertificate(t *testing.T) {
	caKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	caT := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "EdgeBridge CA"}, IsCA: true, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(24 * time.Hour), KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	caDER, _ := x509.CreateCertificate(rand.Reader, caT, caT, &caKey.PublicKey, caKey)
	agentKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	csrDER, _ := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: "agent"}}, agentKey)
	dir := t.TempDir()
	caPath, keyPath := filepath.Join(dir, "ca.pem"), filepath.Join(dir, "ca.key")
	_ = os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}), 0600)
	_ = os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(caKey)}), 0600)
	body, _ := json.Marshal(map[string]string{"agent_id": "a1", "node_id": "n1", "csr_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}))})
	req := httptest.NewRequest("POST", "/api/v1/agents/enroll", bytes.NewReader(body))
	req.Header.Set("X-Enrollment-Token", "enroll")
	w := httptest.NewRecorder()
	enrollHandler(caPath, keyPath, caPath, "enroll")(w, req)
	if w.Code != 200 {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
}

func TestPublishLifecycleE2E(t *testing.T) {
	s := NewStore()
	s.provisioner = Pipeline{Tunnel: &fakeTunnel{}, Proxy: &fakeProxy{}, DNS: &fakeDNS{}}
	create := httptest.NewRequest("POST", "/api/v1/services", strings.NewReader(`{"name":"demo","hostname":"demo.example.com","target_ip":"192.168.1.10","target_port":80}`))
	cw := httptest.NewRecorder()
	s.servicesHandler(cw, create)
	if cw.Code != 201 {
		t.Fatalf("create=%d", cw.Code)
	}
	var svc Service
	_ = json.Unmarshal(cw.Body.Bytes(), &svc)
	publish := httptest.NewRequest("POST", "/api/v1/services/"+svc.ID+"/publish", nil)
	pw := httptest.NewRecorder()
	s.servicesHandler(pw, publish)
	if pw.Code != 202 {
		t.Fatalf("publish=%d", pw.Code)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		s.RLock()
		current := s.services[svc.ID]
		s.RUnlock()
		if current.Status == Active {
			break
		}
		time.Sleep(time.Millisecond * 10)
	}
	s.RLock()
	current := s.services[svc.ID]
	jobs := len(s.jobs)
	s.RUnlock()
	if current.Status != Active || jobs != 1 {
		t.Fatalf("status=%s error=%s jobs=%d", current.Status, current.Error, jobs)
	}
	ar := httptest.NewRecorder()
	s.auditHandler(ar, httptest.NewRequest("GET", "/api/v1/audit-logs", nil))
	if !strings.Contains(ar.Body.String(), "service.published") {
		t.Fatal("publish audit missing")
	}
}
