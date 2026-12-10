package rathole

import "testing"

func TestRouteConfig(t *testing.T) {
	x, err := RouteConfig(Route{Name: "svc", ListenPort: 18096, TargetIP: "192.168.1.10", TargetPort: 8096})
	if err != nil || len(x) == 0 {
		t.Fatal(err)
	}
}
func TestClientConfig(t *testing.T) {
	x, err := ClientConfig("vps.example.com:2333", "secret", Route{Name: "svc", ListenPort: 18080, TargetIP: "192.168.1.10", TargetPort: 80})
	if err != nil || len(x) == 0 {
		t.Fatal(err)
	}
}

func TestNoiseClientConfig(t *testing.T) {
	x, err := ClientConfigWithTransport("vps.example.com:2333", "secret", Route{Name: "svc", ListenPort: 18080, TargetIP: "192.168.1.10", TargetPort: 80}, "noise", "public-key")
	if err != nil || len(x) == 0 {
		t.Fatal(err)
	}
}
