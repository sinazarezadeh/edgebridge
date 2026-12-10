package rathole

import (
	"fmt"
	"net"
	"strconv"
)

type Route struct {
	Name       string
	ListenPort int
	TargetIP   string
	TargetPort int
	TLS        bool
}

func ValidateRoute(r Route) error {
	if r.Name == "" {
		return fmt.Errorf("route name is required")
	}
	if r.ListenPort < 1 || r.ListenPort > 65535 || r.TargetPort < 1 || r.TargetPort > 65535 {
		return fmt.Errorf("port out of range")
	}
	if net.ParseIP(r.TargetIP) == nil {
		return fmt.Errorf("target IP is invalid")
	}
	return nil
}
func ServerConfig(bind, token string) (string, error) {
	if net.ParseIP(bind) == nil && bind != "0.0.0.0" {
		return "", fmt.Errorf("invalid bind address")
	}
	if token == "" {
		return "", fmt.Errorf("token is required")
	}
	return fmt.Sprintf("[server]\nbind_addr = \"%s:2333\"\n[server.transport]\ntype = \"tcp\"\n[server.transport.tcp]\nkeepalive_secs = 30\n[server.services]\n# routes are appended by RouteConfig\n", bind), nil
}
func RouteConfig(r Route) (string, error) {
	if err := ValidateRoute(r); err != nil {
		return "", err
	}
	return fmt.Sprintf("[server.services.%s]\ntoken = \"managed-by-edgebridge\"\nbind_addr = \"127.0.0.1:%d\"\n# client forwards to %s:%s\n", r.Name, r.ListenPort, r.TargetIP, strconv.Itoa(r.TargetPort)), nil
}

func ClientConfig(remoteAddr, token string, r Route) (string, error) {
	transport := "tcp"
	if r.TLS {
		transport = "tls"
	}
	return ClientConfigWithTransport(remoteAddr, token, r, transport, "")
}

func ClientConfigWithTransport(remoteAddr, token string, r Route, transport, remotePublicKey string) (string, error) {
	if err := ValidateRoute(r); err != nil {
		return "", err
	}
	if remoteAddr == "" || token == "" {
		return "", fmt.Errorf("remote address and token are required")
	}
	if transport == "" {
		transport = "tcp"
	}
	if transport != "tcp" && transport != "tls" && transport != "noise" {
		return "", fmt.Errorf("unsupported transport")
	}
	security := ""
	if transport == "noise" {
		if remotePublicKey == "" {
			return "", fmt.Errorf("noise remote public key is required")
		}
		security = fmt.Sprintf("[client.transport.noise]\nremote_public_key = \"%s\"\n", remotePublicKey)
	}
	return fmt.Sprintf("[client]\nremote_addr = \"%s\"\n[client.transport]\ntype = \"%s\"\n[client.transport.tcp]\nkeepalive_secs = 30\n%s[client.services.%s]\ntoken = \"%s\"\nlocal_addr = \"%s:%d\"\n", remoteAddr, transport, security, r.Name, token, r.TargetIP, r.TargetPort), nil
}
