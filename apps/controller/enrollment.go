package main

import (
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"os"
	"strings"
	"time"
)

func enrollHandler(caCertFile, caKeyFile, caPEMFile, enrollToken string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			writeJSON(w, 405, map[string]string{"error": "method_not_allowed"})
			return
		}
		if enrollToken == "" || r.Header.Get("X-Enrollment-Token") != enrollToken {
			writeJSON(w, 401, map[string]string{"error": "invalid_enrollment_token"})
			return
		}
		var in struct {
			AgentID string `json:"agent_id"`
			NodeID  string `json:"node_id"`
			CSRPEM  string `json:"csr_pem"`
		}
		if decode(r, &in) != nil || in.AgentID == "" || in.NodeID == "" || in.CSRPEM == "" {
			writeJSON(w, 400, map[string]string{"error": "agent_id,node_id,csr_pem_required"})
			return
		}
		caPEM, err := os.ReadFile(caCertFile)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "ca_unavailable"})
			return
		}
		keyPEM, err := os.ReadFile(caKeyFile)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "ca_key_unavailable"})
			return
		}
		caBlock, _ := pem.Decode(caPEM)
		keyBlock, _ := pem.Decode(keyPEM)
		if caBlock == nil || keyBlock == nil {
			writeJSON(w, 500, map[string]string{"error": "invalid_ca_material"})
			return
		}
		ca, err := x509.ParseCertificate(caBlock.Bytes)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "invalid_ca_certificate"})
			return
		}
		caKey, err := parsePrivateKey(keyBlock.Bytes)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "invalid_ca_key"})
			return
		}
		csrBlock, _ := pem.Decode([]byte(in.CSRPEM))
		if csrBlock == nil {
			writeJSON(w, 400, map[string]string{"error": "invalid_csr"})
			return
		}
		csr, err := x509.ParseCertificateRequest(csrBlock.Bytes)
		if err != nil || csr.CheckSignature() != nil {
			writeJSON(w, 400, map[string]string{"error": "invalid_csr"})
			return
		}
		serial, err := rand.Int(rand.Reader, big.NewInt(1<<62))
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "serial_generation_failed"})
			return
		}
		now := time.Now().UTC()
		cert := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: in.AgentID, Organization: []string{"EdgeBridge Agents"}}, NotBefore: now.Add(-5 * time.Minute), NotAfter: now.Add(90 * 24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}, BasicConstraintsValid: true}
		der, err := x509.CreateCertificate(rand.Reader, cert, ca, csr.PublicKey, caKey)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": "certificate_signing_failed"})
			return
		}
		var out strings.Builder
		_ = pem.Encode(&out, &pem.Block{Type: "CERTIFICATE", Bytes: der})
		resp := map[string]string{"agent_id": in.AgentID, "node_id": in.NodeID, "certificate_pem": out.String(), "ca_pem": string(caPEM), "expires_at": cert.NotAfter.Format(time.RFC3339)}
		if caPEMFile != "" {
			if p, e := os.ReadFile(caPEMFile); e == nil {
				resp["ca_pem"] = string(p)
			}
		}
		writeJSON(w, 200, resp)
	}
}
func parsePrivateKey(b []byte) (any, error) {
	if k, e := x509.ParsePKCS8PrivateKey(b); e == nil {
		return k, nil
	}
	if k, e := x509.ParsePKCS1PrivateKey(b); e == nil {
		return k, nil
	}
	if k, e := x509.ParseECPrivateKey(b); e == nil {
		return k, nil
	}
	return nil, fmt.Errorf("unsupported private key")
}
