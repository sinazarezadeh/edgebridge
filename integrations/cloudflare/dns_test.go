package cloudflare

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type rt func(*http.Request) (*http.Response, error)

func (f rt) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestEnsureRecordUpdatesExisting(t *testing.T) {
	calls := 0
	c := New("https://cf.test", "zone", "token")
	c.HTTP = &http.Client{Transport: rt(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Header.Get("Authorization") != "Bearer token" {
			t.Fatal("auth")
		}
		if r.Method == http.MethodGet {
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":[{"id":"rec1"}]}`)), Header: make(http.Header)}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"success":true,"result":{}}`)), Header: make(http.Header)}, nil
	})}
	if err := c.EnsureRecord("demo.example.com", "1.2.3.4"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("calls=%d", calls)
	}
}

func TestEnsureRecordWithPortDisablesUnsupportedProxy(t *testing.T) {
	c := New("https://cf.test", "zone", "token")
	c.Proxied = true
	var payload map[string]any
	c.HTTP = &http.Client{Transport: rt(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodPut || r.Method == http.MethodPost {
			_ = json.NewDecoder(r.Body).Decode(&payload)
		}
		body := `{"success":true,"result":[{"id":"rec1"}]}`
		if r.Method != http.MethodGet {
			body = `{"success":true,"result":{}}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	if err := c.EnsureRecordWithPort("demo.example.com", "1.2.3.4", 8096); err != nil {
		t.Fatal(err)
	}
	if payload["proxied"] != false {
		t.Fatalf("unsupported port was proxied: %#v", payload["proxied"])
	}
	if err := c.EnsureRecordWithPort("demo.example.com", "1.2.3.4", 443); err != nil {
		t.Fatal(err)
	}
	if payload["proxied"] != true {
		t.Fatalf("supported port was not proxied: %#v", payload["proxied"])
	}
}
