package cloudflare

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type Client struct {
	BaseURL, ZoneID, AccountID, Token string
	Proxied                           bool
	HTTP                              *http.Client
}
type record struct {
	ID, Type, Name, Content string
	TTL                     int
	Proxied                 bool
}
type response struct {
	Success bool   `json:"success"`
	Result  record `json:"result"`
	Errors  []struct {
		Message string `json:"message"`
	} `json:"errors"`
}
type listResponse struct {
	Success bool     `json:"success"`
	Result  []record `json:"result"`
	Errors  []struct {
		Message string `json:"message"`
	} `json:"errors"`
}
type zoneListResponse struct {
	Success bool                        `json:"success"`
	Result  []struct{ ID, Name string } `json:"result"`
	Errors  []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

func New(baseURL, zoneID, token string) *Client {
	if baseURL == "" {
		baseURL = "https://api.cloudflare.com/client/v4"
	}
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), ZoneID: zoneID, Token: token, HTTP: &http.Client{Timeout: 15 * time.Second}}
}
func (c *Client) request(method, path string, body any, out *response) error {
	var rd *bytes.Reader
	if body == nil {
		rd = bytes.NewReader(nil)
	} else {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if err = json.NewDecoder(resp.Body).Decode(out); err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 || !out.Success {
		if len(out.Errors) > 0 {
			return fmt.Errorf("cloudflare: %s", out.Errors[0].Message)
		}
		return fmt.Errorf("cloudflare returned %s", resp.Status)
	}
	return nil
}
func (c *Client) list(hostname string) ([]record, error) {
	zone, err := c.zoneForHostname(hostname)
	if err != nil {
		return nil, err
	}
	q := url.QueryEscape(hostname)
	var found listResponse
	var rd *bytes.Reader = bytes.NewReader(nil)
	req, err := http.NewRequest(http.MethodGet, c.BaseURL+"/zones/"+zone+"/dns_records?type=A&name="+q, rd)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err = json.NewDecoder(resp.Body).Decode(&found); err != nil {
		return nil, err
	}
	if resp.StatusCode/100 != 2 || !found.Success {
		return nil, fmt.Errorf("cloudflare record lookup failed")
	}
	return found.Result, nil
}
func (c *Client) zoneForHostname(hostname string) (string, error) {
	if c.Token == "" {
		return "", fmt.Errorf("cloudflare API token is required")
	}
	if c.AccountID == "" && c.ZoneID != "" {
		return c.ZoneID, nil
	}
	hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	endpoint := c.BaseURL + "/zones?per_page=100"
	if c.AccountID != "" {
		endpoint += "&account.id=" + url.QueryEscape(c.AccountID)
	}
	req, err := http.NewRequest(http.MethodGet, endpoint, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out zoneListResponse
	if err = json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	if resp.StatusCode/100 != 2 || !out.Success {
		return "", fmt.Errorf("cloudflare zone lookup failed")
	}
	best := struct{ ID, Name string }{}
	for _, z := range out.Result {
		name := strings.ToLower(strings.TrimSuffix(z.Name, "."))
		if (hostname == name || strings.HasSuffix(hostname, "."+name)) && len(name) > len(best.Name) {
			best.ID, best.Name = z.ID, name
		}
	}
	if best.ID == "" {
		return "", fmt.Errorf("no Cloudflare zone found for %s", hostname)
	}
	return best.ID, nil
}
func (c *Client) EnsureRecord(hostname, address string) error {
	return c.ensureRecord(hostname, address, c.Proxied)
}

// EnsureRecordWithPort keeps direct services DNS-only when their public port
// is not supported by Cloudflare's proxy. This prevents a successful DNS API
// call from producing a hostname that later times out through the proxy.
func (c *Client) EnsureRecordWithPort(hostname, address string, publicPort int) error {
	proxied := c.Proxied && (publicPort == 80 || publicPort == 443 || publicPort == 2052 || publicPort == 2053 || publicPort == 2082 || publicPort == 2083 || publicPort == 2086 || publicPort == 2087 || publicPort == 2095 || publicPort == 2096 || publicPort == 8080 || publicPort == 8443 || publicPort == 8880)
	return c.ensureRecord(hostname, address, proxied)
}

func (c *Client) ensureRecord(hostname, address string, proxied bool) error {
	if c.Token == "" {
		return fmt.Errorf("cloudflare API token is required")
	}
	zone, err := c.zoneForHostname(hostname)
	if err != nil {
		return err
	}
	found, err := c.list(hostname)
	if err != nil {
		return err
	}
	payload := map[string]any{"type": "A", "name": hostname, "content": address, "ttl": 1, "proxied": proxied}
	if len(found) > 0 {
		var out response
		return c.request(http.MethodPut, "/zones/"+zone+"/dns_records/"+found[0].ID, payload, &out)
	}
	var out response
	return c.request(http.MethodPost, "/zones/"+zone+"/dns_records", payload, &out)
}
func (c *Client) DeleteRecord(hostname string) error {
	if c.Token == "" {
		return fmt.Errorf("cloudflare API token is required")
	}
	zone, err := c.zoneForHostname(hostname)
	if err != nil {
		return err
	}
	found, err := c.list(hostname)
	if err != nil {
		return err
	}
	for _, r := range found {
		var out response
		if err := c.request(http.MethodDelete, "/zones/"+zone+"/dns_records/"+r.ID, nil, &out); err != nil {
			return err
		}
	}
	return nil
}
