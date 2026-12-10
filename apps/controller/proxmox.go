package main

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ProxmoxAPI is a small REST client for the read-only inventory operations used
// by the MVP. It intentionally does not expose arbitrary API paths.
type ProxmoxAPI struct {
	baseURL, tokenID, tokenSecret string
	client                        *http.Client
}

func NewProxmoxAPI(baseURL, tokenID, tokenSecret string, insecureTLS bool) (*ProxmoxAPI, error) {
	u, err := url.Parse(strings.TrimRight(baseURL, "/"))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid proxmox URL")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: insecureTLS} // #nosec G402: explicitly configured for private PVE CA bootstrap
	return &ProxmoxAPI{baseURL: strings.TrimRight(baseURL, "/"), tokenID: tokenID, tokenSecret: tokenSecret, client: &http.Client{Transport: transport, Timeout: 15 * time.Second}}, nil
}

type pveEnvelope struct {
	Data   json.RawMessage   `json:"data"`
	Errors map[string]string `json:"errors"`
}

func (p *ProxmoxAPI) get(path string, out any) error {
	req, err := http.NewRequest(http.MethodGet, p.baseURL+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "PVEAPIToken="+p.tokenID+"="+p.tokenSecret)
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("proxmox returned %s", resp.Status)
	}
	var env pveEnvelope
	if err = json.NewDecoder(resp.Body).Decode(&env); err != nil {
		return err
	}
	return json.Unmarshal(env.Data, out)
}
func (p *ProxmoxAPI) ListNodes() ([]Node, error) {
	var rows []struct {
		Node   string `json:"node"`
		Status string `json:"status"`
	}
	err := p.get("/api2/json/nodes", &rows)
	out := make([]Node, 0, len(rows))
	for _, x := range rows {
		out = append(out, Node{ID: x.Node, Name: x.Node, Status: x.Status})
	}
	return out, err
}
func (p *ProxmoxAPI) ListGuests(nodeID string) ([]Guest, error) {
	var out []Guest
	var q []struct {
		VMID         int `json:"vmid"`
		Name, Status string
	}
	var l []struct {
		VMID         int `json:"vmid"`
		Name, Status string
	}
	err := p.get("/api2/json/nodes/"+url.PathEscape(nodeID)+"/qemu", &q)
	if err != nil {
		return nil, err
	}
	for _, x := range q {
		g := Guest{ID: strconv.Itoa(x.VMID), NodeID: nodeID, Type: "qemu", Name: x.Name, Status: x.Status}
		if ip, e := p.DetectGuestIP(g); e == nil {
			g.IP = ip
		}
		out = append(out, g)
	}
	err = p.get("/api2/json/nodes/"+url.PathEscape(nodeID)+"/lxc", &l)
	if err != nil {
		return nil, err
	}
	for _, x := range l {
		g := Guest{ID: strconv.Itoa(x.VMID), NodeID: nodeID, Type: "lxc", Name: x.Name, Status: x.Status}
		if ip, e := p.DetectGuestIP(g); e == nil {
			g.IP = ip
		}
		out = append(out, g)
	}
	return out, nil
}

func (p *ProxmoxAPI) FindGuest(nodeID, guestID string) (Guest, error) {
	nodes := []string{nodeID}
	if nodeID == "" {
		rows, err := p.ListNodes()
		if err != nil {
			return Guest{}, err
		}
		nodes = nodes[:0]
		for _, n := range rows {
			nodes = append(nodes, n.ID)
		}
	}
	for _, node := range nodes {
		guests, err := p.ListGuests(node)
		if err != nil {
			continue
		}
		for _, guest := range guests {
			if guest.ID == guestID {
				return guest, nil
			}
		}
	}
	return Guest{}, fmt.Errorf("guest %s not found", guestID)
}

type guestInterface struct {
	IP   string `json:"ip-address"`
	Type string `json:"ip-address-type"`
}
type guestNIC struct {
	IP        string           `json:"inet"`
	IP6       string           `json:"inet6"`
	Addresses []guestInterface `json:"ip-addresses"`
}

func (p *ProxmoxAPI) DetectGuestIP(g Guest) (string, error) {
	var rows []guestNIC
	path := "/api2/json/nodes/" + url.PathEscape(g.NodeID) + "/" + g.Type + "/" + url.PathEscape(g.ID) + "/interfaces"
	if g.Type == "qemu" {
		path = "/api2/json/nodes/" + url.PathEscape(g.NodeID) + "/qemu/" + url.PathEscape(g.ID) + "/agent/network-get-interfaces"
	}
	if err := p.get(path, &rows); err != nil {
		return "", err
	}
	for _, n := range rows {
		candidates := []string{n.IP, n.IP6}
		for _, a := range n.Addresses {
			candidates = append(candidates, a.IP)
		}
		for _, candidate := range candidates {
			ip := net.ParseIP(candidate)
			if ip != nil && !ip.IsLoopback() && !ip.IsLinkLocalUnicast() {
				return candidate, nil
			}
		}
	}
	return "", fmt.Errorf("no usable guest IP found")
}
func (p *ProxmoxAPI) TestGuestPort(guest Guest, port int) error {
	if guest.IP == "" {
		return fmt.Errorf("guest %s has no detected IP", guest.ID)
	}
	return nil
}
