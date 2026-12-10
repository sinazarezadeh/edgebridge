package main

import (
	"bytes"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

func newAgentHTTPClient() (*http.Client, error) {
	c := &http.Client{Timeout: 15 * time.Second}
	caFile := os.Getenv("EDGE_TLS_CA_FILE")
	if caFile == "" {
		return c, nil
	}
	pemBytes, err := os.ReadFile(caFile)
	if err != nil {
		return nil, err
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("invalid EDGE_TLS_CA_FILE")
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	certFile, keyFile := os.Getenv("EDGE_TLS_CLIENT_CERT_FILE"), os.Getenv("EDGE_TLS_CLIENT_KEY_FILE")
	if certFile != "" && keyFile != "" {
		cert, err := tls.LoadX509KeyPair(certFile, keyFile)
		if err != nil {
			return nil, err
		}
		cfg.Certificates = []tls.Certificate{cert}
	} else if os.Getenv("EDGE_TLS_CLIENT_CERT_REQUIRED") == "true" {
		return nil, fmt.Errorf("client certificate is required")
	}
	c.Transport = &http.Transport{TLSClientConfig: cfg}
	return c, nil
}

// Enrollment is intentionally sent to the public HTTPS endpoint. The Agent
// has no client certificate on first boot, and the mTLS listener is reserved
// for post-enrollment traffic.
func newEnrollmentHTTPClient() *http.Client {
	return &http.Client{Timeout: 15 * time.Second}
}

func enroll(controller, id, node, token string, client *http.Client) error {
	certPath, keyPath := os.Getenv("EDGE_TLS_CLIENT_CERT_FILE"), os.Getenv("EDGE_TLS_CLIENT_KEY_FILE")
	if token == "" || certPath == "" || keyPath == "" {
		return fmt.Errorf("enrollment requires token and client certificate/key paths")
	}
	if data, err := os.ReadFile(certPath); err == nil {
		if block, _ := pem.Decode(data); block != nil {
			if cert, e := x509.ParseCertificate(block.Bytes); e == nil && time.Until(cert.NotAfter) > 24*time.Hour {
				return nil
			}
		}
	}
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		return err
	}
	csrDER, err := x509.CreateCertificateRequest(rand.Reader, &x509.CertificateRequest{Subject: pkix.Name{CommonName: id, Organization: []string{"EdgeBridge Agents"}}}, key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(keyPath), 0700); err != nil {
		return err
	}
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: mustPKCS8(key)}), 0600); err != nil {
		return err
	}
	body, _ := json.Marshal(map[string]string{"agent_id": id, "node_id": node, "csr_pem": string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE REQUEST", Bytes: csrDER}))})
	req, err := http.NewRequest(http.MethodPost, controller+"/api/v1/agents/enroll", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Enrollment-Token", token)
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("enrollment failed: %s", string(raw))
	}
	var out struct {
		CertificatePEM string `json:"certificate_pem"`
		CAPEM          string `json:"ca_pem"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return err
	}
	if out.CertificatePEM == "" {
		return fmt.Errorf("enrollment returned no certificate")
	}
	if err := os.WriteFile(certPath, []byte(out.CertificatePEM), 0600); err != nil {
		return err
	}
	if caFile := os.Getenv("EDGE_TLS_CA_FILE"); caFile != "" && out.CAPEM != "" {
		_ = os.WriteFile(caFile, []byte(out.CAPEM), 0600)
	}
	return nil
}
func mustPKCS8(k *rsa.PrivateKey) []byte {
	b, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		panic(err)
	}
	return b
}
