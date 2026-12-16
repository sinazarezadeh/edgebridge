package main

import (
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	cloudflare "github.com/edgebridge/edgebridge/integrations/cloudflare"
)

type ServiceStatus string

const (
	Draft        ServiceStatus = "Draft"
	Validating   ServiceStatus = "Validating"
	Provisioning ServiceStatus = "Provisioning"
	Active       ServiceStatus = "Active"
	Degraded     ServiceStatus = "Degraded"
	Suspended    ServiceStatus = "Suspended"
	Failed       ServiceStatus = "Failed"
	Deleted      ServiceStatus = "Deleted"
)

type Service struct {
	ID            string        `json:"id"`
	Name          string        `json:"name"`
	NodeID        string        `json:"node_id,omitempty"`
	GuestID       string        `json:"guest_id"`
	TargetIP      string        `json:"target_ip"`
	Hostname      string        `json:"hostname"`
	TargetPort    int           `json:"target_port"`
	InPort        int           `json:"in_port,omitempty"`
	OutPort       int           `json:"out_port,omitempty"`
	Protocol      string        `json:"protocol"`
	TLS           bool          `json:"tls"`
	TunnelTLS     bool          `json:"tunnel_tls"`
	TLSMode       string        `json:"tls_mode,omitempty"`
	CertEmail     string        `json:"cert_email,omitempty"`
	CertificateID string        `json:"certificate_id,omitempty"`
	Public        bool          `json:"public"`
	Status        ServiceStatus `json:"status"`
	Error         string        `json:"error,omitempty"`
	CreatedAt     time.Time     `json:"created_at"`
	UpdatedAt     time.Time     `json:"updated_at"`
}

func hostActionKey(agentID, serviceName string) string { return agentID + "\x00" + serviceName }

func validHostServiceName(name string) bool {
	if name == "" || len(name) > 256 || strings.ContainsAny(name, "/\\\x00\r\n\t ") {
		return false
	}
	for _, r := range name {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || strings.ContainsRune("@._:-", r) {
			continue
		}
		return false
	}
	return true
}

func validHostServiceAction(action string) bool {
	return action == "start" || action == "stop" || action == "restart"
}

type Agent struct {
	ID            string    `json:"id"`
	NodeID        string    `json:"node_id"`
	Platform      string    `json:"platform,omitempty"`
	Version       string    `json:"version"`
	Status        string    `json:"status"`
	LastHeartbeat time.Time `json:"last_heartbeat"`
	Inventory     []Guest   `json:"inventory,omitempty"`
}
type Job struct {
	ID         string     `json:"id"`
	ServiceID  string     `json:"service_id"`
	Type       string     `json:"type"`
	Status     string     `json:"status"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}
type AuditLog struct {
	ID           int64          `json:"id"`
	ActorID      string         `json:"actor_id,omitempty"`
	Action       string         `json:"action"`
	ResourceType string         `json:"resource_type"`
	ResourceID   string         `json:"resource_id"`
	Metadata     map[string]any `json:"metadata,omitempty"`
	CreatedAt    time.Time      `json:"created_at"`
}
type Store struct {
	sync.RWMutex
	services       map[string]Service
	agents         map[string]Agent
	next           int
	repo           ServiceRepository
	proxmox        ProxmoxClient
	provisioner    Provisioner
	jobs           map[string]Job
	jobNext        int
	audits         []AuditLog
	certificates   map[string]Certificate
	certificateDir string
	hostActions    map[string]HostServiceAction
}

func (s *Store) audit(action, resourceType, resourceID string, metadata map[string]any) {
	a := AuditLog{Action: action, ResourceType: resourceType, ResourceID: resourceID, Metadata: metadata, CreatedAt: time.Now().UTC()}
	s.Lock()
	s.audits = append(s.audits, a)
	s.Unlock()
	if r, ok := s.repo.(AuditRepository); ok {
		_ = r.SaveAuditLog(a)
	}
}
func (s *Store) auditHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
		return
	}
	if ar, ok := s.repo.(AuditRepository); ok {
		out, err := ar.ListAuditLogs()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 200, out)
		return
	}
	s.RLock()
	out := append([]AuditLog(nil), s.audits...)
	s.RUnlock()
	writeJSON(w, 200, out)
}

func (s *Store) inventoryHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	if s.proxmox == nil {
		s.RLock()
		out := make([]map[string]any, 0)
		for _, a := range s.agents {
			if len(a.Inventory) > 0 {
				out = append(out, map[string]any{"node": Node{ID: a.NodeID, Name: a.NodeID, Status: a.Status}, "guests": a.Inventory})
			}
		}
		s.RUnlock()
		if len(out) > 0 {
			writeJSON(w, http.StatusOK, out)
			return
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "proxmox_not_configured"})
		return
	}
	nodes, err := s.proxmox.ListNodes()
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "proxmox_unavailable"})
		return
	}
	type nodeInventory struct {
		Node   Node    `json:"node"`
		Guests []Guest `json:"guests"`
	}
	out := make([]nodeInventory, 0, len(nodes))
	for _, n := range nodes {
		guests, e := s.proxmox.ListGuests(n.ID)
		if e != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "proxmox_unavailable"})
			return
		}
		out = append(out, nodeInventory{Node: n, Guests: guests})
	}
	writeJSON(w, http.StatusOK, out)
}

func NewStore() *Store {
	return &Store{services: map[string]Service{}, agents: map[string]Agent{}, jobs: map[string]Job{}, certificates: map[string]Certificate{}, hostActions: map[string]HostServiceAction{}, provisioner: noopPipeline{}}
}
func (s *Store) id() string {
	s.Lock()
	defer s.Unlock()
	s.next++
	return "svc-" + time.Now().Format("20060102150405") + "-" + string(rune('a'+s.next))
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func decode(r *http.Request, v any) error { return json.NewDecoder(r.Body).Decode(v) }

func (s *Store) servicesHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/api/v1/services" && r.URL.Path != "/api/v1/services/" {
		s.serviceDetail(w, r)
		return
	}
	if r.Method == http.MethodGet {
		if s.repo != nil {
			out, err := s.repo.ListServices()
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "storage_error"})
				return
			}
			writeJSON(w, 200, out)
			return
		}
		s.RLock()
		out := make([]Service, 0, len(s.services))
		for _, x := range s.services {
			out = append(out, x)
		}
		s.RUnlock()
		writeJSON(w, 200, out)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
		return
	}
	var in struct {
		Name          string `json:"name"`
		NodeID        string `json:"node_id"`
		GuestID       string `json:"guest_id"`
		TargetIP      string `json:"target_ip"`
		Hostname      string `json:"hostname"`
		Protocol      string `json:"protocol"`
		TargetPort    int    `json:"target_port"`
		InPort        int    `json:"in_port"`
		OutPort       int    `json:"out_port"`
		TLS           bool   `json:"tls"`
		TunnelTLS     bool   `json:"tunnel_tls"`
		TLSMode       string `json:"tls_mode"`
		CertEmail     string `json:"cert_email"`
		CertificateID string `json:"certificate_id"`
		Public        bool   `json:"public"`
	}
	if err := decode(r, &in); err != nil || in.Name == "" || in.Hostname == "" {
		writeJSON(w, 400, map[string]string{"error": "invalid_service"})
		return
	}
	if in.GuestID != "" && strings.EqualFold(strings.TrimSpace(in.NodeID), "undefined") {
		writeJSON(w, 400, map[string]string{"error": "invalid_guest_selection"})
		return
	}
	now := time.Now().UTC()
	if in.OutPort > 0 {
		in.TargetPort = in.OutPort
	}
	if in.TargetPort == 0 {
		in.TargetPort = 80
	}
	if in.InPort < 0 || in.InPort > 65535 || in.TargetPort < 1 || in.TargetPort > 65535 {
		writeJSON(w, 400, map[string]string{"error": "invalid_port"})
		return
	}
	svc := Service{ID: s.id(), Name: in.Name, NodeID: in.NodeID, GuestID: in.GuestID, TargetIP: in.TargetIP, Hostname: in.Hostname, TargetPort: in.TargetPort, OutPort: in.TargetPort, InPort: in.InPort, Protocol: in.Protocol, TLS: in.TLS, TunnelTLS: in.TunnelTLS, TLSMode: in.TLSMode, CertEmail: in.CertEmail, CertificateID: in.CertificateID, Public: in.Public, Status: Draft, CreatedAt: now, UpdatedAt: now}
	s.Lock()
	s.services[svc.ID] = svc
	s.Unlock()
	s.audit("service.created", "service", svc.ID, map[string]any{"hostname": svc.Hostname})
	if s.repo != nil {
		if err := s.repo.SaveService(svc); err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
	}
	writeJSON(w, 201, svc)
}

func (s *Store) serviceDetail(w http.ResponseWriter, r *http.Request) {
	tail := strings.TrimPrefix(r.URL.Path, "/api/v1/services/")
	parts := strings.Split(strings.Trim(tail, "/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	}
	id := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	var svc Service
	var ok bool
	var lookupErr error
	if s.repo != nil {
		svc, lookupErr = s.repo.GetService(id)
		ok = lookupErr == nil
	} else {
		s.Lock()
		svc, ok = s.services[id]
		s.Unlock()
	}
	if !ok {
		writeJSON(w, 404, map[string]string{"error": "not_found"})
		return
	}
	if r.Method == http.MethodPut && action == "" {
		var in struct {
			Name          string  `json:"name"`
			NodeID        string  `json:"node_id"`
			GuestID       string  `json:"guest_id"`
			Hostname      string  `json:"hostname"`
			TargetIP      string  `json:"target_ip"`
			TargetPort    *int    `json:"target_port"`
			InPort        *int    `json:"in_port"`
			Protocol      string  `json:"protocol"`
			TLS           *bool   `json:"tls"`
			TunnelTLS     *bool   `json:"tunnel_tls"`
			TLSMode       string  `json:"tls_mode"`
			CertEmail     string  `json:"cert_email"`
			CertificateID *string `json:"certificate_id"`
			Public        *bool   `json:"public"`
		}
		if decode(r, &in) != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid_json"})
			return
		}
		if in.Name != "" {
			svc.Name = in.Name
		}
		if in.NodeID != "" {
			if strings.EqualFold(strings.TrimSpace(in.NodeID), "undefined") {
				writeJSON(w, 400, map[string]string{"error": "invalid_guest_selection"})
				return
			}
			svc.NodeID = in.NodeID
		}
		if in.GuestID != "" {
			svc.GuestID = in.GuestID
		}
		if in.Hostname != "" {
			svc.Hostname = in.Hostname
		}
		if in.TargetIP != "" {
			svc.TargetIP = in.TargetIP
		}
		if in.TargetPort != nil {
			svc.TargetPort = *in.TargetPort
		}
		if in.InPort != nil {
			svc.InPort = *in.InPort
		}
		if in.Protocol != "" {
			svc.Protocol = in.Protocol
		}
		if in.TLSMode != "" {
			svc.TLSMode = in.TLSMode
		}
		if in.CertEmail != "" {
			svc.CertEmail = in.CertEmail
		}
		if in.CertificateID != nil {
			svc.CertificateID = *in.CertificateID
		}
		if in.TLS != nil {
			svc.TLS = *in.TLS
		}
		if in.TunnelTLS != nil {
			svc.TunnelTLS = *in.TunnelTLS
		}
		if in.Public != nil {
			svc.Public = *in.Public
		}
		if svc.TargetPort < 1 || svc.TargetPort > 65535 || svc.InPort < 0 || svc.InPort > 65535 {
			writeJSON(w, 400, map[string]string{"error": "invalid_port"})
			return
		}
		svc.OutPort = svc.TargetPort
		svc.Status = Draft
		svc.Error = ""
		svc.UpdatedAt = time.Now().UTC()
		if s.repo != nil {
			if err := s.repo.SaveService(svc); err != nil {
				writeJSON(w, 500, map[string]string{"error": "storage_error"})
				return
			}
		} else {
			s.Lock()
			s.services[id] = svc
			s.Unlock()
		}
		s.audit("service.updated", "service", id, nil)
		writeJSON(w, 200, svc)
		return
	}
	if r.Method == http.MethodPost && action == "validate" {
		if err := s.provisioner.Validate(svc); err != nil {
			writeJSON(w, 200, map[string]any{"valid": false, "error": err.Error(), "status": svc.Status})
			return
		}
		writeJSON(w, 200, map[string]any{"valid": true, "status": svc.Status})
		return
	}
	if r.Method == http.MethodDelete {
		svc.Status = Deleted
		svc.UpdatedAt = time.Now().UTC()
		if s.provisioner != nil {
			_ = s.provisioner.Delete(svc)
		}
		if s.repo != nil {
			lookupErr = s.repo.DeleteService(id)
		} else {
			s.Lock()
			s.services[id] = svc
			s.Unlock()
		}
		if lookupErr != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 200, svc)
		s.audit("service.deleted", "service", id, nil)
		return
	}
	if r.Method == http.MethodPost && action == "publish" {
		svc.Status = Provisioning
		svc.UpdatedAt = time.Now().UTC()
		if s.repo != nil {
			lookupErr = s.repo.SaveService(svc)
		} else {
			s.Lock()
			s.services[id] = svc
			s.Unlock()
		}
		if lookupErr != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		s.queueJob(id)
		go s.reconcile(id)
		s.audit("service.published", "service", id, nil)
		writeJSON(w, 202, svc)
		return
	}
	if r.Method == http.MethodPost && action == "resume" {
		if svc.Status != Suspended && svc.Status != Failed {
			writeJSON(w, 409, map[string]string{"error": "service_not_suspended_or_failed"})
			return
		}
		svc.Status = Provisioning
		svc.Error = ""
		svc.UpdatedAt = time.Now().UTC()
		if s.repo != nil {
			lookupErr = s.repo.SaveService(svc)
		} else {
			s.Lock()
			s.services[id] = svc
			s.Unlock()
		}
		if lookupErr != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		s.queueJob(id)
		go s.reconcile(id)
		writeJSON(w, 202, svc)
		return
	}
	if r.Method == http.MethodPost && action == "suspend" {
		svc.Status = Suspended
		svc.UpdatedAt = time.Now().UTC()
		if s.provisioner != nil {
			_ = s.provisioner.Suspend(svc)
		}
		if s.repo != nil {
			lookupErr = s.repo.SaveService(svc)
		} else {
			s.Lock()
			s.services[id] = svc
			s.Unlock()
		}
		if lookupErr != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 200, svc)
		s.audit("service.suspended", "service", id, nil)
		return
	}
	if r.Method == http.MethodGet {
		writeJSON(w, 200, svc)
		return
	}
	writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
}

func (s *Store) reconcile(id string) {
	time.Sleep(10 * time.Millisecond)
	var svc Service
	var ok bool
	if s.repo != nil {
		var err error
		svc, err = s.repo.GetService(id)
		ok = err == nil
	} else {
		s.Lock()
		svc, ok = s.services[id]
		s.Unlock()
	}
	if !ok || svc.Status == Deleted || svc.Status == Suspended {
		return
	}
	if resolver, ok := s.proxmox.(GuestResolver); ok && svc.GuestID != "" && svc.TargetIP == "" {
		if guest, err := resolver.FindGuest(svc.NodeID, svc.GuestID); err == nil {
			svc.TargetIP, svc.NodeID = guest.IP, guest.NodeID
			if s.repo != nil {
				_ = s.repo.SaveService(svc)
			} else {
				s.Lock()
				s.services[id] = svc
				s.Unlock()
			}
		}
	}
	if svc.GuestID != "" && svc.TargetIP == "" {
		s.RLock()
		for _, a := range s.agents {
			for _, g := range a.Inventory {
				if g.ID == svc.GuestID && (svc.NodeID == "" || g.NodeID == svc.NodeID) {
					svc.TargetIP = g.IP
					if svc.NodeID == "" {
						svc.NodeID = g.NodeID
					}
					break
				}
			}
		}
		s.RUnlock()
		if svc.TargetIP != "" {
			if s.repo != nil {
				_ = s.repo.SaveService(svc)
			} else {
				s.Lock()
				s.services[id] = svc
				s.Unlock()
			}
		}
	}
	var jobID string
	s.Lock()
	var runningJob Job
	for id0, j := range s.jobs {
		if j.ServiceID == id && j.Status == "Queued" {
			jobID = id0
			j.Status = "Running"
			j.StartedAt = time.Now().UTC()
			s.jobs[id0] = j
			runningJob = j
			break
		}
	}
	s.Unlock()
	if runningJob.ID != "" {
		s.persistJob(runningJob)
	}
	if err := s.provisioner.Provision(svc); err != nil {
		svc.Status = Failed
		svc.Error = err.Error()
		svc.UpdatedAt = time.Now().UTC()
		if jobID != "" {
			s.Lock()
			now := time.Now().UTC()
			j := s.jobs[jobID]
			j.Status = "Failed"
			j.Error = err.Error()
			j.FinishedAt = &now
			s.jobs[jobID] = j
			s.Unlock()
			s.persistJob(j)
		}
		if s.repo != nil {
			_ = s.repo.SaveService(svc)
		} else {
			s.Lock()
			s.services[id] = svc
			s.Unlock()
		}
		return
	}
	svc.Status = Active
	svc.UpdatedAt = time.Now().UTC()
	if s.repo != nil {
		_ = s.repo.SaveService(svc)
	} else {
		s.Lock()
		s.services[id] = svc
		s.Unlock()
	}
	if jobID != "" {
		s.Lock()
		now := time.Now().UTC()
		j := s.jobs[jobID]
		j.Status = "Succeeded"
		j.FinishedAt = &now
		s.jobs[jobID] = j
		s.Unlock()
		s.persistJob(j)
	}
}
func (s *Store) persistJob(j Job) {
	s.Lock()
	s.jobs[j.ID] = j
	s.Unlock()
	if r, ok := s.repo.(JobRepository); ok {
		_ = r.SaveJob(j)
	}
}
func (s *Store) queueJob(serviceID string) string {
	s.Lock()
	s.jobNext++
	id := fmt.Sprintf("job-%d", s.jobNext)
	s.Unlock()
	s.persistJob(Job{ID: id, ServiceID: serviceID, Type: "publish", Status: "Queued", StartedAt: time.Now().UTC()})
	return id
}
func (s *Store) domainsHandler(w http.ResponseWriter, r *http.Request) {
	dr, ok := s.repo.(DomainRepository)
	if !ok {
		writeJSON(w, 503, map[string]string{"error": "domain_storage_unavailable"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		x, err := dr.ListDomains()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 200, x)
	case http.MethodPost:
		var body struct {
			Hostname string `json:"hostname"`
		}
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid_json"})
			return
		}
		h := strings.ToLower(strings.TrimSpace(body.Hostname))
		if !validDomain(h) {
			writeJSON(w, 400, map[string]string{"error": "invalid_domain"})
			return
		}
		if err := dr.SaveDomain(h); err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 201, map[string]string{"hostname": h})
	case http.MethodDelete:
		h := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(r.URL.Path, "/api/v1/domains/")))
		if !validDomain(h) {
			writeJSON(w, 400, map[string]string{"error": "invalid_domain"})
			return
		}
		if err := dr.DeleteDomain(h); err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 204, nil)
	default:
		writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
	}
}
func validDomain(x string) bool {
	if len(x) < 3 || len(x) > 253 || !strings.Contains(x, ".") || strings.HasPrefix(x, ".") || strings.HasSuffix(x, ".") {
		return false
	}
	for _, r := range x {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '.' || r == '-') {
			return false
		}
	}
	return true
}
func settingsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet && r.URL.Path == "/api/v1/settings/cloudflare/zones" {
		base := os.Getenv("CLOUDFLARE_API_URL")
		if base == "" {
			base = "https://api.cloudflare.com/client/v4"
		}
		// Cloudflare paginates zone listings. Follow every page so an account
		// with more than 100 zones is not silently truncated in the UI.
		out := make([]map[string]string, 0)
		for page := 1; ; page++ {
			req, err := http.NewRequest(http.MethodGet, strings.TrimRight(base, "/")+"/zones", nil)
			if err != nil {
				writeJSON(w, 500, map[string]string{"error": "request_failed"})
				return
			}
			q := req.URL.Query()
			q.Set("page", fmt.Sprint(page))
			q.Set("per_page", "100")
			if account := os.Getenv("CLOUDFLARE_ACCOUNT_ID"); account != "" {
				q.Set("account.id", account)
			}
			req.URL.RawQuery = q.Encode()
			req.Header.Set("Authorization", "Bearer "+os.Getenv("CLOUDFLARE_API_TOKEN"))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				writeJSON(w, 502, map[string]string{"error": "cloudflare_unreachable"})
				return
			}
			var body struct {
				Result     []struct{ ID, Name, Status string } `json:"result"`
				ResultInfo struct {
					TotalPages int `json:"total_pages"`
				} `json:"result_info"`
			}
			if resp.StatusCode/100 != 2 {
				resp.Body.Close()
				writeJSON(w, 502, map[string]string{"error": "cloudflare_rejected_request"})
				return
			}
			decodeErr := json.NewDecoder(resp.Body).Decode(&body)
			resp.Body.Close()
			if decodeErr != nil {
				writeJSON(w, 502, map[string]string{"error": "invalid_cloudflare_response"})
				return
			}
			for _, z := range body.Result {
				out = append(out, map[string]string{"id": z.ID, "name": z.Name, "status": z.Status})
			}
			if page >= body.ResultInfo.TotalPages || len(body.Result) == 0 {
				break
			}
		}
		writeJSON(w, 200, out)
		return
	}
	if r.Method == http.MethodPost {
		var in map[string]string
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid_json"})
			return
		}
		allowed := map[string]bool{"PROXMOX_API_URL": true, "PROXMOX_TOKEN_ID": true, "PROXMOX_TOKEN_SECRET": true, "PROXMOX_INSECURE_TLS": true, "CLOUDFLARE_ZONE_ID": true, "CLOUDFLARE_ACCOUNT_ID": true, "CLOUDFLARE_API_TOKEN": true, "CLOUDFLARE_PROXIED": true}
		dir := os.Getenv("EDGE_RUNTIME_DIR")
		if dir == "" {
			dir = "/app/runtime"
		}
		_ = os.MkdirAll(dir, 0700)
		path := filepath.Join(dir, "settings.json")
		clean := map[string]string{}
		if old, err := os.ReadFile(path); err == nil {
			if decoded, _, decodeErr := decodeSettings(old); decodeErr == nil {
				clean = decoded
			}
		}
		for k, v := range in {
			if !allowed[k] {
				continue
			}
			v = strings.TrimSpace(v)
			if v == "" {
				// These fields are intentionally clearable. Keeping an explicit
				// empty value also overrides an older value supplied by Compose.
				switch k {
				case "CLOUDFLARE_ZONE_ID", "CLOUDFLARE_ACCOUNT_ID", "PROXMOX_API_URL":
					clean[k] = ""
				}
				continue
			}
			clean[k] = v
		}
		b, err := encodeSettings(clean)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "settings_encryption_failed"})
			return
		}
		if err := os.WriteFile(path, b, 0600); err != nil {
			writeJSON(w, 500, map[string]string{"error": "settings_write_failed"})
			return
		}
		writeJSON(w, 202, map[string]string{"status": "saved", "note": "controller_restarting"})
		go func() { time.Sleep(250 * time.Millisecond); os.Exit(0) }()
		return
	}
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
		return
	}
	proxmoxMode := os.Getenv("EDGE_PROXMOX_MODE")
	if proxmoxMode == "" {
		proxmoxMode = "agent"
	}
	directProxmoxConfigured := os.Getenv("PROXMOX_API_URL") != "" && os.Getenv("PROXMOX_TOKEN_ID") != ""
	writeJSON(w, 200, map[string]any{
		"proxmox":    map[string]any{"configured": directProxmoxConfigured || proxmoxMode == "agent", "mode": proxmoxMode, "url": os.Getenv("PROXMOX_API_URL"), "token_id": os.Getenv("PROXMOX_TOKEN_ID"), "secret_configured": os.Getenv("PROXMOX_TOKEN_SECRET") != "", "insecure_tls": os.Getenv("PROXMOX_INSECURE_TLS") == "true"},
		"cloudflare": map[string]any{"configured": os.Getenv("CLOUDFLARE_API_TOKEN") != "" && (os.Getenv("CLOUDFLARE_ZONE_ID") != "" || os.Getenv("CLOUDFLARE_ACCOUNT_ID") != ""), "zone_id": os.Getenv("CLOUDFLARE_ZONE_ID"), "account_id": os.Getenv("CLOUDFLARE_ACCOUNT_ID"), "token_configured": os.Getenv("CLOUDFLARE_API_TOKEN") != "", "proxied": os.Getenv("CLOUDFLARE_PROXIED") == "true"},
	})
}
func (s *Store) jobsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
		return
	}
	if jr, ok := s.repo.(JobRepository); ok {
		out, err := jr.ListJobs()
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		writeJSON(w, 200, out)
		return
	}
	s.RLock()
	out := make([]Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, j)
	}
	s.RUnlock()
	writeJSON(w, 200, out)
}
func (s *Store) agentsHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.RLock()
		out := make([]Agent, 0, len(s.agents))
		for _, a := range s.agents {
			out = append(out, a)
		}
		s.RUnlock()
		writeJSON(w, 200, out)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
		return
	}
	var a Agent
	if decode(r, &a) != nil || a.ID == "" {
		writeJSON(w, 400, map[string]string{"error": "invalid_agent"})
		return
	}
	a.Status = "Online"
	a.LastHeartbeat = time.Now().UTC()
	s.Lock()
	s.agents[a.ID] = a
	s.Unlock()
	s.audit("agent.heartbeat", "agent", a.ID, map[string]any{"node_id": a.NodeID, "version": a.Version})
	writeJSON(w, 200, a)
}
func (s *Store) agentDetailHandler(w http.ResponseWriter, r *http.Request) {
	tail := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/agents/"), "/")
	parts := strings.Split(tail, "/")
	if len(parts) < 1 || parts[0] == "" {
		writeJSON(w, 404, map[string]string{"error": "not_found"})
		return
	}
	agentID := parts[0]
	action := ""
	if len(parts) > 1 {
		action = parts[1]
	}
	if action == "host-services" && r.Method == http.MethodPost && len(parts) == 4 && parts[3] == "action" {
		serviceName, err := url.PathUnescape(parts[2])
		if err != nil || !validHostServiceName(serviceName) {
			writeJSON(w, 400, map[string]string{"error": "invalid_host_service"})
			return
		}
		var in struct {
			Action string `json:"action"`
		}
		if decode(r, &in) != nil || !validHostServiceAction(in.Action) {
			writeJSON(w, 400, map[string]string{"error": "invalid_host_service_action"})
			return
		}
		item := HostServiceAction{AgentID: agentID, ServiceName: serviceName, Action: in.Action, Status: "Pending", UpdatedAt: time.Now().UTC()}
		if repo, ok := s.repo.(HostServiceActionRepository); ok {
			if err := repo.SaveHostServiceAction(item); err != nil {
				writeJSON(w, 500, map[string]string{"error": "storage_error"})
				return
			}
		}
		s.Lock()
		s.hostActions[hostActionKey(agentID, serviceName)] = item
		s.Unlock()
		s.audit("agent.host_service_action", "host_service", agentID+"/"+serviceName, map[string]any{"action": in.Action})
		writeJSON(w, http.StatusAccepted, item)
		return
	}
	if action == "desired-state" && r.Method == http.MethodGet {
		var services []Service
		if s.repo != nil {
			services, _ = s.repo.ListServices()
		} else {
			s.RLock()
			for _, x := range s.services {
				services = append(services, x)
			}
			s.RUnlock()
		}
		s.RLock()
		agentNodeID := s.agents[agentID].NodeID
		s.RUnlock()
		if agentNodeID != "" {
			filtered := services[:0]
			for _, x := range services {
				if x.NodeID == "" || x.NodeID == agentNodeID {
					filtered = append(filtered, x)
				}
			}
			services = filtered
		}
		hostActions := []HostServiceAction{}
		if repo, ok := s.repo.(HostServiceActionRepository); ok {
			hostActions, _ = repo.ListPendingHostServiceActions(agentID)
		} else {
			s.RLock()
			for _, x := range s.hostActions {
				if x.AgentID == agentID && x.Status == "Pending" {
					hostActions = append(hostActions, x)
				}
			}
			s.RUnlock()
		}
		writeJSON(w, 200, map[string]any{"agent_id": agentID, "generated_at": time.Now().UTC(), "services": services, "host_actions": hostActions})
		return
	}
	if action == "report" && r.Method == http.MethodPost {
		var in struct {
			ServiceID   string        `json:"service_id"`
			HostService string        `json:"host_service"`
			Action      string        `json:"action"`
			Status      ServiceStatus `json:"status"`
			Error       string        `json:"error"`
		}
		if decode(r, &in) != nil || (in.ServiceID == "" && in.HostService == "") {
			writeJSON(w, 400, map[string]string{"error": "service_id_required"})
			return
		}
		if in.HostService != "" {
			if !validHostServiceName(in.HostService) || !validHostServiceAction(in.Action) || (in.Status != Active && in.Status != Failed) {
				writeJSON(w, 400, map[string]string{"error": "invalid_host_service_report"})
				return
			}
			key := hostActionKey(agentID, in.HostService)
			var item HostServiceAction
			var ok bool
			if repo, repoOK := s.repo.(HostServiceActionRepository); repoOK {
				var lookupErr error
				item, lookupErr = repo.GetHostServiceAction(agentID, in.HostService)
				ok = lookupErr == nil
			} else {
				s.RLock()
				item, ok = s.hostActions[key]
				s.RUnlock()
			}
			if !ok {
				writeJSON(w, 404, map[string]string{"error": "host_service_action_not_found"})
				return
			}
			item.Action = in.Action
			item.Status = string(in.Status)
			item.Error = in.Error
			item.UpdatedAt = time.Now().UTC()
			if repo, ok := s.repo.(HostServiceActionRepository); ok {
				if err := repo.SaveHostServiceAction(item); err != nil {
					writeJSON(w, 500, map[string]string{"error": "storage_error"})
					return
				}
			}
			s.Lock()
			s.hostActions[key] = item
			s.Unlock()
			s.audit("agent.host_service_report", "host_service", agentID+"/"+in.HostService, map[string]any{"action": in.Action, "status": in.Status, "error": in.Error})
			writeJSON(w, 200, item)
			return
		}
		var svc Service
		var err error
		if s.repo != nil {
			svc, err = s.repo.GetService(in.ServiceID)
		} else {
			s.RLock()
			var ok bool
			svc, ok = s.services[in.ServiceID]
			if !ok {
				err = fmt.Errorf("not found")
			}
			s.RUnlock()
		}
		if err != nil {
			writeJSON(w, 404, map[string]string{"error": "service_not_found"})
			return
		}
		if in.Status != "" {
			svc.Status = in.Status
		}
		svc.Error = in.Error
		svc.UpdatedAt = time.Now().UTC()
		if s.repo != nil {
			err = s.repo.SaveService(svc)
		} else {
			s.Lock()
			s.services[svc.ID] = svc
			s.Unlock()
		}
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "storage_error"})
			return
		}
		s.audit("agent.report", "service", svc.ID, map[string]any{"agent_id": agentID, "status": svc.Status})
		writeJSON(w, 200, svc)
		return
	}
	if action == "inventory" && r.Method == http.MethodPost {
		var in struct {
			NodeID string  `json:"node_id"`
			Guests []Guest `json:"guests"`
		}
		if decode(r, &in) != nil || in.NodeID == "" {
			writeJSON(w, 400, map[string]string{"error": "invalid_inventory"})
			return
		}
		s.Lock()
		a := s.agents[agentID]
		a.ID = agentID
		a.NodeID = in.NodeID
		a.Status = "Online"
		a.Inventory = in.Guests
		a.LastHeartbeat = time.Now().UTC()
		s.agents[agentID] = a
		s.Unlock()
		s.audit("agent.inventory", "agent", agentID, map[string]any{"node_id": in.NodeID, "guests": len(in.Guests)})
		writeJSON(w, 200, map[string]any{"agent_id": agentID, "node_id": in.NodeID, "guests": len(in.Guests)})
		return
	}
	writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
}

func cors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization, Idempotency-Key")
		if r.Method == "OPTIONS" {
			w.WriteHeader(204)
			return
		}
		next.ServeHTTP(w, r)
	})
}

type rateWindow struct {
	started time.Time
	count   int
}

type rateLimiter struct {
	mu      sync.Mutex
	clients map[string]rateWindow
	limit   int
	window  time.Duration
}

type cachedResponse struct {
	status  int
	headers http.Header
	body    []byte
}

type idempotencyStore struct {
	mu    sync.Mutex
	items map[string]cachedResponse
}

func idempotency(next http.Handler, repo IdempotencyRepository) http.Handler {
	store := &idempotencyStore{items: map[string]cachedResponse{}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
		if key == "" || (r.Method != http.MethodPost && r.Method != http.MethodPut && r.Method != http.MethodDelete) {
			next.ServeHTTP(w, r)
			return
		}
		rawKey := r.Header.Get("Authorization") + "\x00" + r.Method + "\x00" + r.URL.RequestURI() + "\x00" + key
		cacheKey := fmt.Sprintf("%x", sha256.Sum256([]byte(rawKey)))
		store.mu.Lock()
		if cached, ok := store.items[cacheKey]; ok {
			store.mu.Unlock()
			replayResponse(w, cached)
			return
		}
		store.mu.Unlock()
		if repo != nil {
			if persisted, err := repo.GetIdempotencyRecord(cacheKey); err == nil {
				replayResponse(w, cachedResponse{status: persisted.Status, body: persisted.Body})
				return
			}
		}
		recorder := httptest.NewRecorder()
		next.ServeHTTP(recorder, r)
		if recorder.Code < 500 {
			cached := cachedResponse{status: recorder.Code, headers: recorder.Header().Clone(), body: append([]byte(nil), recorder.Body.Bytes()...)}
			store.mu.Lock()
			store.items[cacheKey] = cached
			store.mu.Unlock()
			if repo != nil {
				_ = repo.SaveIdempotencyRecord(IdempotencyRecord{Key: cacheKey, Status: cached.status, Body: cached.body, CreatedAt: time.Now().UTC()})
			}
		}
		replayResponse(w, cachedResponse{status: recorder.Code, headers: recorder.Header(), body: recorder.Body.Bytes()})
	})
}

func replayResponse(w http.ResponseWriter, cached cachedResponse) {
	for key, values := range cached.headers {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}
	w.WriteHeader(cached.status)
	_, _ = w.Write(cached.body)
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{clients: map[string]rateWindow{}, limit: limit, window: window}
}

func (l *rateLimiter) allow(client string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	w := l.clients[client]
	if w.started.IsZero() || now.Sub(w.started) >= l.window {
		l.clients[client] = rateWindow{started: now, count: 1}
		return true
	}
	if w.count >= l.limit {
		return false
	}
	w.count++
	l.clients[client] = w
	return true
}

func requestControls(next http.Handler) http.Handler {
	limiter := newRateLimiter(120, time.Minute)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
		if requestID == "" || len(requestID) > 128 {
			requestID = fmt.Sprintf("req-%d", time.Now().UTC().UnixNano())
		}
		w.Header().Set("X-Request-ID", requestID)
		client := r.RemoteAddr
		if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
			client = host
		}
		if !limiter.allow(client, time.Now()) {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limit_exceeded", "request_id": requestID})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func auth(token, adminUser, adminPassword string) func(http.Handler) http.Handler {
	return authRoles(map[string]string{"admin": token}, adminUser, adminPassword)
}
func authRoles(tokens map[string]string, adminUser, adminPassword string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			configured := false
			for _, t := range tokens {
				if t != "" {
					configured = true
					break
				}
			}
			// The web application must be able to load its HTML/JS bundle before
			// login. API endpoints remain protected below.
			if !strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/health" || r.URL.Path == "/api/v1/auth/login" || r.URL.Path == "/api/v1/agents/enroll" || !configured {
				next.ServeHTTP(w, r)
				return
			}
			if r.Method == http.MethodOptions {
				next.ServeHTTP(w, r)
				return
			}
			presented := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			role := ""
			for candidate, token := range tokens {
				if token != "" && presented == token {
					role = candidate
					break
				}
			}
			if role == "" {
				writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
				return
			}
			if role == "viewer" && r.Method != "GET" && r.Method != "HEAD" {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
				return
			}
			if role == "operator" && (strings.HasPrefix(r.URL.Path, "/api/v1/agents") || (r.URL.Path == "/api/v1/settings" && r.Method != http.MethodGet && r.Method != http.MethodHead)) {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden"})
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func loginHandler(token, adminUser, adminPassword string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
			return
		}
		var in struct {
			Username string `json:"username"`
			Password string `json:"password"`
		}
		if decode(r, &in) != nil || in.Username == "" || in.Password == "" || in.Username != adminUser || in.Password != adminPassword {
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid_credentials"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"token": token, "token_type": "Bearer"})
	}
}

func main() {
	loadRuntimeSettings()
	addr := os.Getenv("EDGE_CONTROLLER_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	store := NewStore()
	if runtimeDir := os.Getenv("EDGE_RUNTIME_DIR"); runtimeDir != "" {
		store.loadCertificates(runtimeDir)
	}
	repo, closeRepo, err := openRepository()
	if err != nil {
		log.Fatal(err)
	}
	store.repo = repo
	if pveURL := os.Getenv("PROXMOX_API_URL"); pveURL != "" {
		pve, e := NewProxmoxAPI(pveURL, os.Getenv("PROXMOX_TOKEN_ID"), os.Getenv("PROXMOX_TOKEN_SECRET"), os.Getenv("PROXMOX_INSECURE_TLS") == "true")
		if e != nil {
			log.Fatal(e)
		}
		store.proxmox = pve
	}
	if runtimeDir := os.Getenv("EDGE_RUNTIME_DIR"); runtimeDir != "" {
		var dns DNSProvider
		if zone, account, token := os.Getenv("CLOUDFLARE_ZONE_ID"), os.Getenv("CLOUDFLARE_ACCOUNT_ID"), os.Getenv("CLOUDFLARE_API_TOKEN"); token != "" && (zone != "" || account != "") {
			cf := cloudflare.New(os.Getenv("CLOUDFLARE_API_URL"), zone, token)
			cf.AccountID = account
			cf.Proxied = os.Getenv("CLOUDFLARE_PROXIED") == "true"
			dns = cf
		}
		if os.Getenv("RATHOLE_MODE") == "server" {
			p := runtimePipeline(runtimeDir, os.Getenv("EDGE_PUBLIC_IP"), dns).(Pipeline)
			p.Tunnel = &fileServerTunnelProvider{
				dir: runtimeDir, bind: os.Getenv("RATHOLE_SERVER_BIND"),
				token: os.Getenv("RATHOLE_TOKEN"), binary: os.Getenv("RATHOLE_BINARY"),
				transport: os.Getenv("RATHOLE_TRANSPORT"), noisePrivateKey: os.Getenv("RATHOLE_NOISE_PRIVATE_KEY"),
				supervisor: newProcessSupervisor(), routes: map[string]string{},
			}
			store.provisioner = p
		} else {
			store.provisioner = runtimePipeline(runtimeDir, os.Getenv("EDGE_PUBLIC_IP"), dns)
		}
	}
	// Rebuild the runtime state after a Controller restart. This is important
	// for Rathole because its server process is intentionally supervised here
	// rather than left as an unmanaged container.
	if store.repo != nil {
		if services, e := store.repo.ListServices(); e == nil {
			for _, svc := range services {
				if svc.Status == Active {
					go store.reconcile(svc.ID)
				}
			}
		}
	}
	if p, ok := store.provisioner.(Pipeline); ok {
		if proxy, ok := p.Proxy.(fileProxyProvider); ok && proxy.certs != nil {
			go func(manager *certificateManager) {
				ticker := time.NewTicker(12 * time.Hour)
				defer ticker.Stop()
				for range ticker.C {
					services, e := store.repo.ListServices()
					if e != nil {
						log.Printf("certificate renewal scan failed: %v", e)
						continue
					}
					for _, svc := range services {
						if svc.Status == Active && svc.TLSMode == "wildcard" {
							if _, _, e = manager.Ensure(svc.Hostname, svc.CertEmail); e != nil {
								log.Printf("certificate renewal failed for %s: %v", svc.Hostname, e)
							}
						}
					}
				}
			}(proxy.certs)
		}
	}
	defer closeRepo()
	apiToken := os.Getenv("EDGE_API_TOKEN")
	adminUser := os.Getenv("EDGE_ADMIN_USER")
	adminPassword := os.Getenv("EDGE_ADMIN_PASSWORD")
	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/services", store.servicesHandler)
	mux.HandleFunc("/api/v1/services/", store.servicesHandler)
	mux.HandleFunc("/api/v1/agents", store.agentsHandler)
	mux.HandleFunc("/api/v1/agents/", store.agentDetailHandler)
	mux.HandleFunc("/api/v1/agents/enroll", enrollHandler(os.Getenv("EDGE_TLS_CA_CERT_FILE"), os.Getenv("EDGE_TLS_CA_KEY_FILE"), os.Getenv("EDGE_TLS_CA_FILE"), os.Getenv("EDGE_AGENT_ENROLL_TOKEN")))
	mux.HandleFunc("/api/v1/inventory", store.inventoryHandler)
	mux.HandleFunc("/api/v1/jobs", store.jobsHandler)
	mux.HandleFunc("/api/v1/audit-logs", store.auditHandler)
	mux.HandleFunc("/api/v1/domains", store.domainsHandler)
	mux.HandleFunc("/api/v1/certificates", store.certificateHandler)
	mux.HandleFunc("/api/v1/certificates/", store.certificateHandler)
	mux.HandleFunc("/api/v1/settings", settingsHandler)
	mux.HandleFunc("/api/v1/settings/", settingsHandler)
	mux.HandleFunc("/api/v1/auth/login", loginHandler(apiToken, adminUser, adminPassword))
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.Handle("/releases/", http.StripPrefix("/releases/", http.FileServer(http.Dir("releases"))))
	webRoot := "apps/web/dist"
	if _, err := os.Stat(webRoot); err != nil {
		// Docker copies the production build into public; local go run uses dist
		// when the frontend has been built and keeps the dependency-free fallback
		// only when no frontend build is available.
		webRoot = "apps/web/public"
	}
	mux.Handle("/", http.FileServer(http.Dir(webRoot)))
	log.Printf("edgebridge controller listening on %s", addr)
	tokens := map[string]string{"admin": apiToken}
	if v := os.Getenv("EDGE_ADMIN_TOKEN"); v != "" {
		tokens["admin"] = v
	}
	tokens["operator"] = os.Getenv("EDGE_OPERATOR_TOKEN")
	tokens["viewer"] = os.Getenv("EDGE_VIEWER_TOKEN")
	var idempotencyRepo IdempotencyRepository
	if repo, ok := store.repo.(IdempotencyRepository); ok {
		idempotencyRepo = repo
	}
	handler := requestControls(idempotency(cors(authRoles(tokens, adminUser, adminPassword)(mux)), idempotencyRepo))
	server := &http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	certFile, keyFile := os.Getenv("EDGE_TLS_CERT_FILE"), os.Getenv("EDGE_TLS_KEY_FILE")
	mtlsAddr := os.Getenv("EDGE_MTLS_ADDR")
	mtlsCertFile, mtlsKeyFile := os.Getenv("EDGE_MTLS_CERT_FILE"), os.Getenv("EDGE_MTLS_KEY_FILE")
	mtlsCAFile := os.Getenv("EDGE_MTLS_CA_FILE")
	if mtlsAddr != "" {
		if mtlsCertFile == "" {
			mtlsCertFile = certFile
		}
		if mtlsKeyFile == "" {
			mtlsKeyFile = keyFile
		}
		if mtlsCAFile == "" {
			mtlsCAFile = os.Getenv("EDGE_TLS_CA_FILE")
		}
		if mtlsCertFile == "" || mtlsKeyFile == "" || mtlsCAFile == "" {
			log.Printf("mTLS listener disabled: EDGE_MTLS_ADDR requires certificate, key and CA files")
		} else {
			caPEM, e := os.ReadFile(mtlsCAFile)
			if e != nil {
				log.Printf("mTLS listener disabled: %v", e)
			} else {
				pool := x509.NewCertPool()
				if !pool.AppendCertsFromPEM(caPEM) {
					log.Printf("mTLS listener disabled: invalid CA file")
				} else {
					mtlsServer := &http.Server{Addr: mtlsAddr, Handler: handler, ReadHeaderTimeout: 10 * time.Second, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert}}
					go func() {
						log.Printf("edgebridge mTLS listener listening on %s", mtlsAddr)
						if e := mtlsServer.ListenAndServeTLS(mtlsCertFile, mtlsKeyFile); e != nil && e != http.ErrServerClosed {
							log.Printf("mTLS listener stopped: %v", e)
						}
					}()
				}
			}
		}
	}
	if certFile != "" && keyFile != "" {
		cfg := &tls.Config{MinVersion: tls.VersionTLS12}
		if caFile := os.Getenv("EDGE_TLS_CA_FILE"); caFile != "" {
			pem, e := os.ReadFile(caFile)
			if e != nil {
				log.Fatal(e)
			}
			pool := x509.NewCertPool()
			if !pool.AppendCertsFromPEM(pem) {
				log.Fatal("invalid EDGE_TLS_CA_FILE")
			}
			cfg.ClientCAs = pool
			cfg.ClientAuth = tls.RequireAndVerifyClientCert
		}
		server.TLSConfig = cfg
		log.Fatal(server.ListenAndServeTLS(certFile, keyFile))
	}
	log.Fatal(server.ListenAndServe())
}

func loadRuntimeSettings() {
	dir := os.Getenv("EDGE_RUNTIME_DIR")
	if dir == "" {
		return
	}
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		return
	}
	m, encrypted, err := decodeSettings(b)
	if err != nil {
		return
	}
	for k, v := range m {
		os.Setenv(k, v)
	}
	if (!encrypted || os.Getenv("EDGE_SETTINGS_ENCRYPTION_KEY_PREVIOUS") != "") && os.Getenv("EDGE_SETTINGS_ENCRYPTION_KEY") != "" {
		if secured, err := encodeSettings(m); err == nil {
			_ = os.WriteFile(filepath.Join(dir, "settings.json"), secured, 0600)
		}
	}
}

func getenv(key string) string { return os.Getenv(key) }
