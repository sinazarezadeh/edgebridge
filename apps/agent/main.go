package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strconv"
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
	var out []guest
	if raw, err := exec.Command("pvesh", "get", "/nodes/"+nodeID+"/lxc", "--output-format", "json").Output(); err == nil {
		var rows []struct {
			VMID   int    `json:"vmid"`
			Name   string `json:"name"`
			Status string `json:"status"`
		}
		if json.Unmarshal(raw, &rows) == nil {
			for _, x := range rows {
				g := guest{ID: strconv.Itoa(x.VMID), NodeID: nodeID, Type: "lxc", Name: x.Name, Status: x.Status}
				g.IP = guestIP(g.ID)
				out = append(out, g)
			}
		}
	}
	if raw, err := exec.Command("pvesh", "get", "/nodes/"+nodeID+"/qemu", "--output-format", "json").Output(); err == nil {
		var rows []struct {
			VMID   int    `json:"vmid"`
			Name   string `json:"name"`
			Status string `json:"status"`
		}
		if json.Unmarshal(raw, &rows) == nil {
			for _, x := range rows {
				out = append(out, guest{ID: strconv.Itoa(x.VMID), NodeID: nodeID, Type: "qemu", Name: x.Name, Status: x.Status})
			}
		}
	}
	return out
}

func guestIP(id string) string {
	raw, err := exec.Command("pct", "exec", id, "--", "ip", "-j", "addr", "show").Output()
	if err != nil {
		return ""
	}
	var ifaces []struct {
		AddrInfo []struct {
			Local string `json:"local"`
		} `json:"addr_info"`
	}
	if json.Unmarshal(raw, &ifaces) != nil {
		return ""
	}
	for _, in := range ifaces {
		for _, a := range in.AddrInfo {
			if !strings.HasPrefix(a.Local, "127.") && !strings.HasPrefix(a.Local, "169.254.") && strings.Contains(a.Local, ".") {
				return a.Local
			}
		}
	}
	return ""
}
