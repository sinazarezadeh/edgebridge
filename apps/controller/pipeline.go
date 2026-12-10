package main

import (
	"fmt"
	"net"
	"strconv"
)

type Pipeline struct {
	Tunnel        TunnelProvider
	Proxy         ProxyProvider
	DNS           DNSProvider
	PublicAddress string
}

func (p Pipeline) Validate(s Service) error {
	if s.Hostname == "" || s.TargetPort < 1 || s.TargetPort > 65535 {
		return fmt.Errorf("hostname and valid target port are required")
	}
	ip := net.ParseIP(s.TargetIP)
	if ip == nil {
		return fmt.Errorf("target IP is required")
	}
	if ip.IsLoopback() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() {
		return fmt.Errorf("target IP is not an allowed guest address")
	}
	return nil
}
func (p Pipeline) Provision(s Service) error {
	if err := p.Validate(s); err != nil {
		return err
	}
	if p.Tunnel == nil || p.Proxy == nil || p.DNS == nil {
		return fmt.Errorf("publish providers are not configured")
	}
	if err := p.Tunnel.Ensure(s); err != nil {
		return fmt.Errorf("tunnel: %w", err)
	}
	upstream := s.TargetIP + ":" + strconv.Itoa(s.TargetPort)
	// An explicit public port means direct TCP publishing. Caddy/443 is only
	// used for services that leave the public port empty (HTTP/TLS proxy mode).
	if s.InPort > 0 {
		// Remove a stale proxy route if this service was previously published
		// through Caddy and was later switched to direct-port mode.
		_ = p.Proxy.Remove(s)
	} else if err := p.Proxy.Ensure(s, upstream); err != nil {
		_ = p.Tunnel.Remove(s)
		return fmt.Errorf("proxy: %w", err)
	}
	address := p.PublicAddress
	if address == "" {
		address = "127.0.0.1"
	}
	var dnsErr error
	if d, ok := p.DNS.(PortAwareDNSProvider); ok {
		port := s.InPort
		if port == 0 {
			port = 443
		}
		dnsErr = d.EnsureRecordWithPort(s.Hostname, address, port)
	} else {
		dnsErr = p.DNS.EnsureRecord(s.Hostname, address)
	}
	if dnsErr != nil {
		_ = p.Proxy.Remove(s)
		_ = p.Tunnel.Remove(s)
		return fmt.Errorf("dns: %w", dnsErr)
	}
	return nil
}
func (p Pipeline) Suspend(s Service) error {
	if p.Proxy != nil {
		return p.Proxy.Remove(s)
	}
	return nil
}
func (p Pipeline) Delete(s Service) error {
	if p.DNS != nil {
		_ = p.DNS.DeleteRecord(s.Hostname)
	}
	if p.Proxy != nil {
		_ = p.Proxy.Remove(s)
	}
	if p.Tunnel != nil {
		_ = p.Tunnel.Remove(s)
	}
	return nil
}

type noopPipeline struct{}

func (noopPipeline) Validate(Service) error  { return nil }
func (noopPipeline) Provision(Service) error { return nil }
func (noopPipeline) Suspend(Service) error   { return nil }
func (noopPipeline) Delete(Service) error    { return nil }
