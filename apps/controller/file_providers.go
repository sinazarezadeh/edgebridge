package main

import (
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

func (p fileTunnelProvider) Ensure(s Service) error {
	listenPort := s.InPort
	if listenPort == 0 { listenPort = 18000 + (len(s.ID) % 1000) }
	route := rathole.Route{Name: s.ID, ListenPort: listenPort, TargetIP: s.TargetIP, TargetPort: s.TargetPort, TLS: s.TunnelTLS}
	var cfg string
	var err error
	if p.remote != "" {
		cfg, err = rathole.ClientConfig(p.remote, p.token, route)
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
}

func (p fileProxyProvider) Ensure(s Service, upstream string) error {
	cfg, err := caddy.Route(s.Hostname, s.TargetIP, s.TargetPort, s.Protocol == "https")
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
	return Pipeline{Tunnel: fileTunnelProvider{dir: dir, remote: os.Getenv("RATHOLE_REMOTE_ADDR"), token: os.Getenv("RATHOLE_TOKEN"), binary: os.Getenv("RATHOLE_BINARY"), supervisor: sup}, Proxy: fileProxyProvider{dir: dir, runtime: rt}, DNS: dns, PublicAddress: publicIP}
}
