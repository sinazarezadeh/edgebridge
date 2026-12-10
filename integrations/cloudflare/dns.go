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
	BaseURL, ZoneID, Token string
	Proxied                bool
	HTTP                   *http.Client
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
	q := url.QueryEscape(hostname)
	var found listResponse
	var rd *bytes.Reader = bytes.NewReader(nil)
	req, err := http.NewRequest(http.MethodGet, c.BaseURL+"/zones/"+c.ZoneID+"/dns_records?type=A&name="+q, rd)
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
func (c *Client) EnsureRecord(hostname, address string) error {
	if c.ZoneID == "" || c.Token == "" {
		return fmt.Errorf("cloudflare zone and token are required")
	}
	found, err := c.list(hostname)
	if err != nil {
		return err
	}
	payload := map[string]any{"type": "A", "name": hostname, "content": address, "ttl": 1, "proxied": c.Proxied}
	if len(found) > 0 {
		var out response
		return c.request(http.MethodPut, "/zones/"+c.ZoneID+"/dns_records/"+found[0].ID, payload, &out)
	}
	var out response
	return c.request(http.MethodPost, "/zones/"+c.ZoneID+"/dns_records", payload, &out)
}
func (c *Client) DeleteRecord(hostname string) error {
	if c.ZoneID == "" || c.Token == "" {
		return fmt.Errorf("cloudflare zone and token are required")
	}
	found, err := c.list(hostname)
	if err != nil {
		return err
	}
	for _, r := range found {
		var out response
		if err := c.request(http.MethodDelete, "/zones/"+c.ZoneID+"/dns_records/"+r.ID, nil, &out); err != nil {
			return err
		}
	}
	return nil
}
