package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"time"
)

type heartbeat struct{ ID, NodeID, Version string }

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
