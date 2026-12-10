package main

// External integrations are deliberately expressed as small ports. Concrete
// Proxmox, Cloudflare, Rathole and Caddy adapters can be added without making
// the service lifecycle depend on a vendor SDK.
type ProxmoxClient interface {
	ListNodes() ([]Node, error)
	ListGuests(nodeID string) ([]Guest, error)
	TestGuestPort(guest Guest, port int) error
}

type GuestResolver interface {
	FindGuest(nodeID, guestID string) (Guest, error)
}

type Node struct{ ID, Name, Status string }
type Guest struct {
	ID     string `json:"id"`
	NodeID string `json:"node_id"`
	Type   string `json:"type"`
	Name   string `json:"name"`
	Status string `json:"status"`
	IP     string `json:"ip,omitempty"`
}

type DNSProvider interface {
	EnsureRecord(hostname, address string) error
	DeleteRecord(hostname string) error
}

// PortAwareDNSProvider can enforce provider-specific record policies, such as
// Cloudflare's limited set of proxied HTTP/TCP ports.
type PortAwareDNSProvider interface {
	EnsureRecordWithPort(hostname, address string, publicPort int) error
}
type TunnelProvider interface {
	Ensure(service Service) error
	Remove(service Service) error
}
type ProxyProvider interface {
	Ensure(service Service, upstream string) error
	Remove(service Service) error
}
