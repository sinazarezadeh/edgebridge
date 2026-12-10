package caddy

import "testing"

func TestRoute(t *testing.T) {
	x, err := Route("jellyfin.example.com", "127.0.0.1", 18096, true)
	if err != nil || len(x) == 0 {
		t.Fatal(err)
	}
}

func TestWildcardRouteWithCertificate(t *testing.T) {
	x, err := RouteUpstreamWithCertificate("*.example.com", "172.17.0.1:18080", false, "/tmp/fullchain.pem", "/tmp/privkey.pem")
	if err != nil || len(x) == 0 {
		t.Fatal(err)
	}
}
