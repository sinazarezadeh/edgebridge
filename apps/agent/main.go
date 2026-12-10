package main

import (
	"bytes"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

type heartbeat struct {
	ID      string `json:"id"`
	NodeID  string `json:"node_id"`
	Version string `json:"version"`
}
type guest struct {
	ID     string `json:"id"`
	NodeID string `json:"node_id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	Status string `json:"status"`
	IP     string `json:"ip,omitempty"`
}

func main() {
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
	client, err := newAgentHTTPClient()
	if err != nil {
		log.Fatal(err)
	}
	if enrollToken := os.Getenv("EDGE_AGENT_ENROLL_TOKEN"); enrollToken != "" {
		if err := enroll(controller, id, node, enrollToken, client); err != nil {
			log.Fatal(err)
		}
		client, err = newAgentHTTPClient()
		if err != nil {
			log.Fatal(err)
		}
	}
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	rotation := time.NewTicker(6 * time.Hour)
	defer rotation.Stop()
	enrollToken := os.Getenv("EDGE_AGENT_ENROLL_TOKEN")
	send := func() {
		b, _ := json.Marshal(heartbeat{ID: id, NodeID: node, Version: "0.1.0"})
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
	}
	send()
	for {
		select {
		case <-ticker.C:
			send()
		case <-rotation.C:
			if enrollToken != "" {
				if err := enroll(controller, id, node, enrollToken, client); err != nil {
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
			out = append(out, guest{ID: fmt.Sprint(x.VMID), NodeID: nodeID, Type: "qemu", Name: x.Name, Status: x.Status})
		}
	}
	return out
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
			if net.ParseIP(a.IP) != nil && !strings.HasPrefix(a.IP, "127.") && !strings.HasPrefix(a.IP, "169.254.") {
				return a.IP
			}
		}
	}
	return ""
}
