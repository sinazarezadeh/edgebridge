package caddy

import "testing"

func TestRoute(t *testing.T) {
	x, err := Route("jellyfin.example.com", "127.0.0.1", 18096, true)
	if err != nil || len(x) == 0 {
		t.Fatal(err)
	}
}
