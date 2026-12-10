package main

import "testing"

type recordingTunnel struct{ ensured, removed int }
func (r *recordingTunnel) Ensure(Service) error { r.ensured++; return nil }
func (r *recordingTunnel) Remove(Service) error { r.removed++; return nil }
type recordingProxy struct{ ensured, removed int }
func (r *recordingProxy) Ensure(Service,string) error { r.ensured++; return nil }
func (r *recordingProxy) Remove(Service) error { r.removed++; return nil }
type recordingDNS struct{ ensured int }
func (r *recordingDNS) EnsureRecord(string,string) error { r.ensured++; return nil }
func (r *recordingDNS) DeleteRecord(string) error { return nil }

func TestPipelineDirectPortSkipsCaddyRoute(t *testing.T) {
	tunnel, proxy, dns := &recordingTunnel{}, &recordingProxy{}, &recordingDNS{}
	p := Pipeline{Tunnel:tunnel, Proxy:proxy, DNS:dns, PublicAddress:"141.11.107.166"}
	s := Service{ID:"direct", Hostname:"j.example.com", TargetIP:"192.168.31.101", TargetPort:8096, InPort:8096}
	if err:=p.Provision(s); err!=nil { t.Fatal(err) }
	if tunnel.ensured!=1 || proxy.ensured!=0 || proxy.removed!=1 || dns.ensured!=1 { t.Fatalf("unexpected calls: tunnel=%+v proxy=%+v dns=%+v",tunnel,proxy,dns) }
}

func TestPipelineProxyModeUsesCaddy(t *testing.T) {
	tunnel, proxy, dns := &recordingTunnel{}, &recordingProxy{}, &recordingDNS{}
	p := Pipeline{Tunnel:tunnel, Proxy:proxy, DNS:dns, PublicAddress:"141.11.107.166"}
	s := Service{ID:"proxy", Hostname:"p.example.com", TargetIP:"192.168.31.101", TargetPort:80}
	if err:=p.Provision(s); err!=nil { t.Fatal(err) }
	if tunnel.ensured!=1 || proxy.ensured!=1 || proxy.removed!=0 || dns.ensured!=1 { t.Fatalf("unexpected calls: tunnel=%+v proxy=%+v dns=%+v",tunnel,proxy,dns) }
}
