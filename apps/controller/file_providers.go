package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/edgebridge/edgebridge/integrations/caddy"
	"github.com/edgebridge/edgebridge/integrations/rathole"
)

type fileTunnelProvider struct {
	dir, remote, token, binary string
	supervisor                 *processSupervisor
}

// fileServerTunnelProvider owns the Rathole server process when the Controller
// is deployed on the VPS. Keeping this here makes Rathole an explicit runtime
// subsystem while the Agent remains the only component that runs client-side.
type fileServerTunnelProvider struct {
	dir, bind, token, binary, transport, noisePrivateKey string
	supervisor                                           *processSupervisor
	mu                                                   sync.Mutex
	routes                                               map[string]string
	ports                                                map[int]string
}

func (p *fileServerTunnelProvider) Ensure(s Service) error {
	port := s.InPort
	if port == 0 {
		port = 18000 + (len(s.ID) % 1000)
	}
	if p.bind == "" {
		p.bind = "0.0.0.0"
	}
	if p.token == "" {
		return fmt.Errorf("rathole token is required")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.routes == nil {
		p.routes = map[string]string{}
	}
	if p.ports == nil {
		p.ports = map[int]string{}
	}
	if owner := p.ports[port]; owner != "" && owner != s.ID {
		return fmt.Errorf("public port %d is already assigned to service %s", port, owner)
	}
	for oldPort, owner := range p.ports {
		if owner == s.ID && oldPort != port {
			delete(p.ports, oldPort)
		}
	}
	p.routes[s.ID] = fmt.Sprintf("[server.services.%s]\ntoken = \"%s\"\nbind_addr = \"0.0.0.0:%d\"\n", safeName(s.ID), p.token, port)
	p.ports[port] = s.ID
	var b strings.Builder
	transport := p.transport
	if transport == "" {
		transport = "tcp"
	}
	fmt.Fprintf(&b, "[server]\nbind_addr = \"%s:2333\"\n[server.transport]\ntype = \"%s\"\n[server.transport.tcp]\nkeepalive_secs = 30\n", p.bind, transport)
	if transport == "noise" {
		if p.noisePrivateKey == "" {
			return fmt.Errorf("noise private key is required")
		}
		fmt.Fprintf(&b, "[server.transport.noise]\nlocal_private_key = \"%s\"\n", p.noisePrivateKey)
	}
	keys := make([]string, 0, len(p.routes))
	for k := range p.routes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		b.WriteString(p.routes[k])
	}
	path := filepath.Join(p.dir, "rathole-server.toml")
	if err := atomicWrite(path, b.String()); err != nil {
		return err
	}
	if p.binary != "" && p.supervisor != nil {
		_ = p.supervisor.Stop("rathole-server")
		if err := p.supervisor.Start("rathole-server", p.binary, "--server", path); err != nil {
			return err
		}
	}
	return nil
}

func (p *fileServerTunnelProvider) Remove(s Service) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.routes, s.ID)
	for port, owner := range p.ports {
		if owner == s.ID {
			delete(p.ports, port)
		}
	}
	return nil
}

func (p fileTunnelProvider) Ensure(s Service) error {
	listenPort := s.InPort
	if listenPort == 0 {
		listenPort = 18000 + (len(s.ID) % 1000)
	}
	route := rathole.Route{Name: s.ID, ListenPort: listenPort, TargetIP: s.TargetIP, TargetPort: s.TargetPort, TLS: s.TunnelTLS}
	var cfg string
	var err error
	if p.remote != "" {
		transport := os.Getenv("RATHOLE_TRANSPORT")
		if transport != "" {
			cfg, err = rathole.ClientConfigWithTransport(p.remote, p.token, route, transport, os.Getenv("RATHOLE_NOISE_REMOTE_PUBLIC_KEY"))
		} else {
			cfg, err = rathole.ClientConfig(p.remote, p.token, route)
		}
	} else {
		cfg, err = rathole.RouteConfig(route)
	}
	if err != nil {
		return err
	}
	path := filepath.Join(p.dir, "tunnel-"+safeName(s.ID)+".toml")
	if err := atomicWrite(path, cfg); err != nil {
		return err
	}
	if p.binary != "" {
		if err := p.supervisor.Start(s.ID, p.binary, "--client", path); err != nil {
			return err
		}
	}
	return nil
}
func (p fileTunnelProvider) Remove(s Service) error {
	if p.supervisor != nil {
		_ = p.supervisor.Stop(s.ID)
	}
	err := os.Remove(filepath.Join(p.dir, "tunnel-"+safeName(s.ID)+".toml"))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

type proxyRuntime struct {
	mu         sync.Mutex
	configs    map[string]string
	binary     string
	supervisor *processSupervisor
	started    bool
	path       string
}
type fileProxyProvider struct {
	dir     string
	runtime *proxyRuntime
	certs   *certificateManager
}

func (p fileProxyProvider) Ensure(s Service, upstream string) error {
	proxyUpstream := upstream
	backendTLS := s.Protocol == "https"
	if os.Getenv("RATHOLE_MODE") == "server" {
		listenPort := s.InPort
		if listenPort == 0 {
			listenPort = 18000 + (len(s.ID) % 1000)
		}
		proxyHost := os.Getenv("CADDY_UPSTREAM_HOST")
		if proxyHost == "" {
			proxyHost = "127.0.0.1"
		}
		proxyUpstream = fmt.Sprintf("%s:%d", proxyHost, listenPort)
		backendTLS = false
	}
	certFile, keyFile := "", ""
	var err error
	if s.TLSMode == "wildcard" || s.TLSMode == "acme" {
		if p.certs == nil {
			return fmt.Errorf("wildcard certificate manager is not configured")
		}
		certFile, keyFile, err = p.certs.Ensure(s.Hostname, s.CertEmail)
		if err != nil {
			return fmt.Errorf("certificate: %w", err)
		}
		name := safeName(s.Hostname)
		certFile = "/tmp/edgebridge-certs/" + name + "/fullchain.pem"
		keyFile = "/tmp/edgebridge-certs/" + name + "/privkey.pem"
	} else if s.TLSMode == "custom" {
		if s.CertificateID == "" {
			return fmt.Errorf("custom certificate is not selected")
		}
		name := safeName(s.CertificateID)
		hostCertFile := filepath.Join(p.dir, "certs", "custom", name, "fullchain.pem")
		hostKeyFile := filepath.Join(p.dir, "certs", "custom", name, "privkey.pem")
		if _, err := os.Stat(hostCertFile); err != nil {
			return fmt.Errorf("custom certificate file is missing")
		}
		if _, err := os.Stat(hostKeyFile); err != nil {
			return fmt.Errorf("custom private key file is missing")
		}
		certFile = "/tmp/edgebridge-certs/custom/" + name + "/fullchain.pem"
		keyFile = "/tmp/edgebridge-certs/custom/" + name + "/privkey.pem"
	}
	cfg, err := caddy.RouteUpstreamWithCertificate(s.Hostname, proxyUpstream, backendTLS, certFile, keyFile)
	if err != nil {
		return err
	}
	if p.runtime == nil {
		return atomicWrite(filepath.Join(p.dir, "proxy-"+safeName(s.ID)+".Caddyfile"), cfg)
	}
	p.runtime.mu.Lock()
	p.runtime.configs[s.ID] = cfg
	err = writeAggregateCaddy(p.runtime.path, p.runtime.configs)
	if err == nil && p.runtime.binary != "" {
		if !p.runtime.started {
			err = p.runtime.supervisor.Start("caddy", p.runtime.binary, "run", "--config", p.runtime.path, "--adapter", "caddyfile")
			p.runtime.started = err == nil
		} else {
			err = p.runtime.supervisor.Run(p.runtime.binary, "reload", "--config", p.runtime.path, "--adapter", "caddyfile")
		}
	}
	p.runtime.mu.Unlock()
	return err
}
func (p fileProxyProvider) Remove(s Service) error {
	if p.runtime == nil {
		err := os.Remove(filepath.Join(p.dir, "proxy-"+safeName(s.ID)+".Caddyfile"))
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	p.runtime.mu.Lock()
	delete(p.runtime.configs, s.ID)
	err := writeAggregateCaddy(p.runtime.path, p.runtime.configs)
	if len(p.runtime.configs) == 0 && p.runtime.started {
		_ = p.runtime.supervisor.Stop("caddy")
		p.runtime.started = false
	}
	p.runtime.mu.Unlock()
	return err
}
func writeAggregateCaddy(path string, configs map[string]string) error {
	keys := make([]string, 0, len(configs))
	for k := range configs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(configs[k])
		b.WriteString("\n")
	}
	return atomicWrite(path, b.String())
}
func atomicWrite(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(content), 0600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}
func safeName(s string) string {
	out := ""
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			out += string(r)
		}
	}
	if out == "" {
		return "service"
	}
	return out
}
func runtimePipeline(dir, publicIP string, dns DNSProvider) Provisioner {
	sup := newProcessSupervisor()
	rt := &proxyRuntime{configs: map[string]string{}, binary: os.Getenv("CADDY_BINARY"), supervisor: sup, path: filepath.Join(dir, "Caddyfile")}
	var certs *certificateManager
	if token := os.Getenv("CLOUDFLARE_API_TOKEN"); token != "" {
		certs = &certificateManager{dir: dir, email: os.Getenv("ACME_EMAIL"), cloudflareToken: token}
	}
	return Pipeline{Tunnel: fileTunnelProvider{dir: dir, remote: os.Getenv("RATHOLE_REMOTE_ADDR"), token: os.Getenv("RATHOLE_TOKEN"), binary: os.Getenv("RATHOLE_BINARY"), supervisor: sup}, Proxy: fileProxyProvider{dir: dir, runtime: rt, certs: certs}, DNS: dns, PublicAddress: publicIP}
}
