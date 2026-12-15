package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestDiscoverGuestsIncludesQEMUGuestAgentIP(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var data any
		switch r.URL.Path {
		case "/api2/json/nodes/h-s1/lxc":
			data = []any{}
		case "/api2/json/nodes/h-s1/qemu":
			data = []map[string]any{{"vmid": 200, "name": "vm200", "status": "running"}}
		case "/api2/json/nodes/h-s1/qemu/200/agent/network-get-interfaces":
			data = map[string]any{"result": []map[string]any{{"ip-addresses": []map[string]string{{"ip-address": "127.0.0.1"}, {"ip-address": "192.168.31.240"}}}}}
		default:
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	defer server.Close()
	t.Setenv("PROXMOX_API_URL", server.URL)
	t.Setenv("PROXMOX_TOKEN_ID", "id")
	t.Setenv("PROXMOX_TOKEN_SECRET", "secret")
	t.Setenv("PROXMOX_INSECURE_TLS", "false")
	guests := discoverGuests("h-s1")
	if len(guests) != 1 || guests[0].Type != "qemu" || guests[0].IP != "192.168.31.240" {
		t.Fatalf("unexpected inventory: %#v", guests)
	}
}

func TestDiscoverLocalGuestForCrossPlatformClient(t *testing.T) {
	t.Setenv("EDGE_CLIENT_PLATFORM", "windows")
	t.Setenv("PROXMOX_API_URL", "")
	t.Setenv("PROXMOX_TOKEN_ID", "")
	t.Setenv("PROXMOX_TOKEN_SECRET", "")
	guests := discoverGuests("win-node")
	if len(guests) != 1 || guests[0].ID != "host" || guests[0].NodeID != "win-node" || guests[0].Type != "windows" || guests[0].Status != "running" {
		t.Fatalf("unexpected local inventory: %#v", guests)
	}
}

func TestDiscoverLocalServicesIsSafeWhenServiceManagerUnavailable(t *testing.T) {
	if got := discoverLocalServices("unsupported"); got == nil {
		// A nil result is valid on minimal containers without systemd; the
		// important property is that discovery is best-effort and non-fatal.
		return
	}
}

func TestApplyHostServiceActionRejectsUnsupportedPlatformAndUnsafeNames(t *testing.T) {
	if status, _ := applyHostServiceAction("proxmox", hostServiceAction{ServiceName: "sshd.service", Action: "restart"}); status != "Failed" {
		t.Fatalf("expected unsupported platform failure, got %s", status)
	}
	if status, _ := applyHostServiceAction("linux", hostServiceAction{ServiceName: "../../etc", Action: "restart"}); status != "Failed" {
		t.Fatalf("expected unsafe name failure, got %s", status)
	}
}
