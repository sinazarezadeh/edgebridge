package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/edgebridge/edgebridge/integrations/rathole"
)

type heartbeat struct {
	ID       string `json:"id"`
	NodeID   string `json:"node_id"`
	Version  string `json:"version"`
	Platform string `json:"platform,omitempty"`
}
type guest struct {
	ID       string        `json:"id"`
	NodeID   string        `json:"node_id"`
	Type     string        `json:"type"`
	Name     string        `json:"name"`
	Status   string        `json:"status"`
	IP       string        `json:"ip,omitempty"`
	Services []hostService `json:"services,omitempty"`
}
type hostService struct {
	Name        string `json:"name"`
	DisplayName string `json:"display_name,omitempty"`
	Status      string `json:"status"`
	Startup     string `json:"startup,omitempty"`
}

type desiredState struct {
	Services    []service           `json:"services"`
	HostActions []hostServiceAction `json:"host_actions"`
}
type service struct {
	ID         string `json:"id"`
	TargetIP   string `json:"target_ip"`
	TargetPort int    `json:"target_port"`
	InPort     int    `json:"in_port"`
	TunnelTLS  bool   `json:"tunnel_tls"`
	Status     string `json:"status"`
}
type hostServiceAction struct {
	ServiceName string `json:"service_name"`
	Action      string `json:"action"`
	Status      string `json:"status"`
}
type tunnelManager struct {
	mu                                   sync.Mutex
	running                              map[string]bool
	binary, dir, remote, token, apiToken string
}

func (m *tunnelManager) sync(controller, agentID string, client *http.Client) {
	req, err := http.NewRequest(http.MethodGet, controller+"/api/v1/agents/"+url.PathEscape(agentID)+"/desired-state", nil)
	if err != nil {
		return
	}
	if m.apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiToken)
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("desired state failed: %v", err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		log.Printf("desired state rejected: HTTP %s", resp.Status)
		return
	}
	var state desiredState
	if err := json.NewDecoder(resp.Body).Decode(&state); err != nil {
		log.Printf("desired state decode failed: %v", err)
		return
	}
	wanted := map[string]bool{}
	for _, s := range state.Services {
		if s.Status != "Active" && s.Status != "Provisioning" || s.TargetIP == "" || s.TargetPort < 1 {
			continue
		}
		wanted[s.ID] = true
		route := rathole.Route{Name: s.ID, ListenPort: s.InPort, TargetIP: s.TargetIP, TargetPort: s.TargetPort, TLS: s.TunnelTLS}
		if route.ListenPort == 0 {
			route.ListenPort = 18000 + len(s.ID)%1000
		}
		var cfg string
		var err error
		if transport := os.Getenv("RATHOLE_TRANSPORT"); transport != "" {
			cfg, err = rathole.ClientConfigWithTransport(m.remote, m.token, route, transport, os.Getenv("RATHOLE_NOISE_REMOTE_PUBLIC_KEY"))
		} else {
			cfg, err = rathole.ClientConfig(m.remote, m.token, route)
		}
		if err != nil {
			m.report(client, controller, s.ID, "Failed", err.Error())
			continue
		}
		if err := os.MkdirAll(m.dir, 0700); err != nil {
			m.report(client, controller, s.ID, "Failed", err.Error())
			continue
		}
		path := filepath.Join(m.dir, "tunnel-"+safeName(s.ID)+".toml")
		if err := os.WriteFile(path, []byte(cfg), 0600); err != nil {
			m.report(client, controller, s.ID, "Failed", err.Error())
			continue
		}
		m.mu.Lock()
		active := m.running[s.ID]
		m.mu.Unlock()
		if !active && m.binary != "" {
			cmd := exec.Command(m.binary, "--client", path)
			if err := cmd.Start(); err != nil {
				m.report(client, controller, s.ID, "Failed", err.Error())
				continue
			}
			m.mu.Lock()
			m.running[s.ID] = true
			m.mu.Unlock()
			go func(id string, c *exec.Cmd) {
				if err := c.Wait(); err != nil {
					log.Printf("tunnel %s exited: %v", id, err)
				}
				m.mu.Lock()
				delete(m.running, id)
				m.mu.Unlock()
			}(s.ID, cmd)
		}
		m.report(client, controller, s.ID, "Active", "")
	}
	for _, action := range state.HostActions {
		if action.Status != "Pending" {
			continue
		}
		status, message := applyHostServiceAction(strings.ToLower(strings.TrimSpace(os.Getenv("EDGE_CLIENT_PLATFORM"))), action)
		m.reportHostService(client, controller, action, status, message)
	}
}
func (m *tunnelManager) report(client *http.Client, controller, serviceID, status, message string) {
	b, _ := json.Marshal(map[string]string{"service_id": serviceID, "status": status, "error": message})
	req, _ := http.NewRequest(http.MethodPost, controller+"/api/v1/agents/"+url.PathEscape(os.Getenv("EDGE_AGENT_ID"))+"/report", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if m.apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiToken)
	}
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
}
func (m *tunnelManager) reportHostService(client *http.Client, controller string, action hostServiceAction, status, message string) {
	b, _ := json.Marshal(map[string]string{"host_service": action.ServiceName, "action": action.Action, "status": status, "error": message})
	req, _ := http.NewRequest(http.MethodPost, controller+"/api/v1/agents/"+url.PathEscape(os.Getenv("EDGE_AGENT_ID"))+"/report", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	if m.apiToken != "" {
		req.Header.Set("Authorization", "Bearer "+m.apiToken)
	}
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
	}
}

func applyHostServiceAction(platform string, action hostServiceAction) (string, string) {
	if action.Action != "start" && action.Action != "stop" && action.Action != "restart" {
		return "Failed", "unsupported action"
	}
	if !validLocalServiceName(action.ServiceName) {
		return "Failed", "invalid service name"
	}
	if platform != "linux" && platform != "windows" {
		return "Failed", "host service lifecycle is supported only on linux and windows clients"
	}
	known := false
	for _, svc := range discoverLocalServices(platform) {
		if svc.Name == action.ServiceName {
			known = true
			break
		}
	}
	if !known {
		return "Failed", "service is not present in the reported host inventory"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	var cmd *exec.Cmd
	if platform == "windows" {
		if action.Action == "restart" {
			if err := exec.CommandContext(ctx, "sc.exe", "stop", action.ServiceName).Run(); err != nil {
				return "Failed", err.Error()
			}
			cmd = exec.CommandContext(ctx, "sc.exe", "start", action.ServiceName)
		} else {
			cmd = exec.CommandContext(ctx, "sc.exe", action.Action, action.ServiceName)
		}
	} else {
		cmd = exec.CommandContext(ctx, "systemctl", action.Action, action.ServiceName)
	}
	if output, err := cmd.CombinedOutput(); err != nil {
		message := strings.TrimSpace(string(output))
		if message == "" {
			message = err.Error()
		}
		return "Failed", message
	}
	return "Active", ""
}

func validLocalServiceName(name string) bool {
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
func safeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "service"
	}
	return b.String()
}

func runAgent() {
	controller := os.Getenv("EDGE_CONTROLLER_URL")
	if controller == "" {
		controller = "http://localhost:8080"
	}
	id := os.Getenv("EDGE_AGENT_ID")
	if id == "" {
		id = "agent-local"
	}
	node := os.Getenv("EDGE_NODE_ID")
	if node == "" {
		node = "node-local"
	}
	token := os.Getenv("EDGE_API_TOKEN")
	enrollController := os.Getenv("EDGE_CONTROLLER_ENROLL_URL")
	if enrollController == "" {
		enrollController = controller
	}
	enrollToken := os.Getenv("EDGE_AGENT_ENROLL_TOKEN")
	if enrollToken != "" {
		if err := enroll(enrollController, id, node, enrollToken, newEnrollmentHTTPClient()); err != nil {
			log.Fatal(err)
		}
	}
	client, err := newAgentHTTPClient()
	if err != nil {
		log.Fatal(err)
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	rotation := time.NewTicker(6 * time.Hour)
	defer rotation.Stop()
	tunnels := &tunnelManager{running: map[string]bool{}, binary: os.Getenv("RATHOLE_BINARY"), dir: os.Getenv("EDGE_RUNTIME_DIR"), remote: os.Getenv("RATHOLE_REMOTE_ADDR"), token: os.Getenv("RATHOLE_TOKEN")}
	tunnels.apiToken = token
	if tunnels.dir == "" {
		tunnels.dir = "/var/lib/edgebridge"
	}
	send := func() {
		platform := strings.ToLower(strings.TrimSpace(os.Getenv("EDGE_CLIENT_PLATFORM")))
		if platform == "" {
			platform = "proxmox"
		}
		b, _ := json.Marshal(heartbeat{ID: id, NodeID: node, Version: "0.1.0", Platform: platform})
		req, _ := http.NewRequest(http.MethodPost, controller+"/api/v1/agents", bytes.NewReader(b))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("heartbeat failed: %v", err)
			return
		}
		resp.Body.Close()
		log.Printf("heartbeat sent")
		postInventory(controller, id, node, token, client)
		tunnels.sync(controller, id, client)
	}
	send()
	for {
		select {
		case <-ticker.C:
			send()
		case <-rotation.C:
			if enrollToken != "" {
				if err := enroll(enrollController, id, node, enrollToken, newEnrollmentHTTPClient()); err != nil {
					log.Printf("certificate rotation failed: %v", err)
				} else if next, e := newAgentHTTPClient(); e != nil {
					log.Printf("TLS client reload failed: %v", e)
				} else {
					client = next
					log.Printf("certificate rotation complete")
				}
			}
		}
	}
}

func postInventory(controller, agentID, nodeID, token string, client *http.Client) {
	guests := discoverGuests(nodeID)
	b, _ := json.Marshal(map[string]any{"node_id": nodeID, "guests": guests})
	req, err := http.NewRequest(http.MethodPost, controller+"/api/v1/agents/"+agentID+"/inventory", bytes.NewReader(b))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		log.Printf("inventory report failed: %v", err)
		return
	}
	resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		log.Printf("inventory report rejected: HTTP %s", resp.Status)
		return
	}
	log.Printf("inventory reported: %d guests", len(guests))
}

func discoverGuests(nodeID string) []guest {
	platform := strings.ToLower(strings.TrimSpace(os.Getenv("EDGE_CLIENT_PLATFORM")))
	if platform != "" && platform != "proxmox" {
		return discoverLocalGuests(nodeID, platform)
	}
	base, tokenID, tokenSecret := os.Getenv("PROXMOX_API_URL"), os.Getenv("PROXMOX_TOKEN_ID"), os.Getenv("PROXMOX_TOKEN_SECRET")
	if base == "" || tokenID == "" || tokenSecret == "" {
		return nil
	}
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: os.Getenv("PROXMOX_INSECURE_TLS") == "true"}
	c := &http.Client{Transport: t, Timeout: 15 * time.Second}
	get := func(path string, out any) error {
		req, _ := http.NewRequest(http.MethodGet, strings.TrimRight(base, "/")+path, nil)
		req.Header.Set("Authorization", "PVEAPIToken="+tokenID+"="+tokenSecret)
		resp, e := c.Do(req)
		if e != nil {
			return e
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			return fmt.Errorf("proxmox %s", resp.Status)
		}
		raw, _ := io.ReadAll(resp.Body)
		var env struct {
			Data json.RawMessage `json:"data"`
		}
		if json.Unmarshal(raw, &env) != nil {
			return fmt.Errorf("invalid proxmox response")
		}
		return json.Unmarshal(env.Data, out)
	}
	var l []struct {
		VMID         int `json:"vmid"`
		Name, Status string
	}
	var q []struct {
		VMID         int `json:"vmid"`
		Name, Status string
	}
	var out []guest
	if get("/api2/json/nodes/"+url.PathEscape(nodeID)+"/lxc", &l) == nil {
		for _, x := range l {
			g := guest{ID: fmt.Sprint(x.VMID), NodeID: nodeID, Type: "lxc", Name: x.Name, Status: x.Status}
			g.IP = guestIP(get, nodeID, g.ID)
			out = append(out, g)
		}
	}
	if get("/api2/json/nodes/"+url.PathEscape(nodeID)+"/qemu", &q) == nil {
		for _, x := range q {
			g := guest{ID: fmt.Sprint(x.VMID), NodeID: nodeID, Type: "qemu", Name: x.Name, Status: x.Status}
			g.IP = qemuGuestIP(get, nodeID, g.ID)
			out = append(out, g)
		}
	}
	return out
}

func discoverLocalGuests(nodeID, platform string) []guest {
	name, err := os.Hostname()
	if err != nil || name == "" {
		name = nodeID
	}
	if platform == "" {
		platform = "linux"
	}
	return []guest{{ID: "host", NodeID: nodeID, Type: platform, Name: name, Status: "running", IP: localHostIP(), Services: discoverLocalServices(platform)}}
}

func discoverLocalServices(platform string) []hostService {
	if platform == "windows" {
		return discoverWindowsServices()
	}
	return discoverLinuxServices()
}

func discoverLinuxServices() []hostService {
	cmd := exec.Command("systemctl", "list-units", "--type=service", "--all", "--no-legend", "--no-pager")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	services := make([]hostService, 0, 64)
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 4 || !strings.HasSuffix(fields[0], ".service") {
			continue
		}
		services = append(services, hostService{Name: fields[0], DisplayName: strings.Join(fields[3:], " "), Status: fields[2]})
		if len(services) >= 500 {
			break
		}
	}
	return services
}

func discoverWindowsServices() []hostService {
	cmd := exec.Command("sc.exe", "query", "state=", "all")
	out, err := cmd.Output()
	if err != nil {
		return nil
	}
	services := make([]hostService, 0, 64)
	var current *hostService
	for _, line := range strings.Split(string(out), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "SERVICE_NAME:") {
			if current != nil {
				services = append(services, *current)
			}
			current = &hostService{Name: strings.TrimSpace(strings.TrimPrefix(trimmed, "SERVICE_NAME:"))}
			continue
		}
		if current == nil {
			continue
		}
		if strings.HasPrefix(trimmed, "DISPLAY_NAME:") {
			current.DisplayName = strings.TrimSpace(strings.TrimPrefix(trimmed, "DISPLAY_NAME:"))
		} else if strings.HasPrefix(trimmed, "STATE") {
			parts := strings.Fields(trimmed)
			if len(parts) >= 4 {
				current.Status = strings.ToLower(parts[3])
			}
		}
	}
	if current != nil {
		services = append(services, *current)
	}
	if len(services) > 500 {
		services = services[:500]
	}
	return services
}

func localHostIP() string {
	interfaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range interfaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addresses, _ := iface.Addrs()
		for _, address := range addresses {
			var ip net.IP
			switch value := address.(type) {
			case *net.IPNet:
				ip = value.IP
			case *net.IPAddr:
				ip = value.IP
			}
			if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				return ip4.String()
			}
		}
	}
	return ""
}

func qemuGuestIP(get func(string, any) error, nodeID, id string) string {
	var result struct {
		Interfaces []struct {
			Addresses []struct {
				IP string `json:"ip-address"`
			} `json:"ip-addresses"`
		} `json:"result"`
	}
	if get("/api2/json/nodes/"+url.PathEscape(nodeID)+"/qemu/"+url.PathEscape(id)+"/agent/network-get-interfaces", &result) != nil {
		return ""
	}
	for _, iface := range result.Interfaces {
		for _, address := range iface.Addresses {
			ip := net.ParseIP(address.IP)
			if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				return address.IP
			}
		}
	}
	return ""
}

func guestIP(get func(string, any) error, nodeID, id string) string {
	var rows []struct {
		Addresses []struct {
			IP string `json:"ip-address"`
		} `json:"ip-addresses"`
	}
	if get("/api2/json/nodes/"+url.PathEscape(nodeID)+"/lxc/"+url.PathEscape(id)+"/interfaces", &rows) != nil {
		return ""
	}
	for _, row := range rows {
		for _, a := range row.Addresses {
			ip := net.ParseIP(a.IP)
			if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				return a.IP
			}
		}
	}
	return ""
}
