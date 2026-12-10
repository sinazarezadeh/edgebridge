package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestCustomCertificateLifecycle(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Add(-time.Minute)
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: "panel.example.test"}, DNSNames: []string{"panel.example.test"}, NotBefore: now, NotAfter: now.Add(24 * time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	s := NewStore()
	s.certificateDir = t.TempDir()
	body, _ := json.Marshal(map[string]string{"name": "Panel certificate", "cert_pem": string(certPEM), "key_pem": string(keyPEM)})
	w := httptest.NewRecorder()
	s.certificateHandler(w, httptest.NewRequest(http.MethodPost, "/api/v1/certificates", strings.NewReader(string(body))))
	if w.Code != http.StatusCreated {
		t.Fatalf("create=%d body=%s", w.Code, w.Body.String())
	}
	var created Certificate
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created.Status != "active" || !created.HasPrivateKey || len(created.Domains) != 1 {
		t.Fatalf("unexpected certificate: %#v", created)
	}
	if _, err := os.Stat(s.certificateDir + "/custom/" + safeName(created.ID) + "/privkey.pem"); err != nil {
		t.Fatal(err)
	}
	w = httptest.NewRecorder()
	s.certificateHandler(w, httptest.NewRequest(http.MethodGet, "/api/v1/certificates", nil))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), created.ID) {
		t.Fatalf("list=%d body=%s", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	s.certificateHandler(w, httptest.NewRequest(http.MethodDelete, "/api/v1/certificates/"+created.ID, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("delete=%d body=%s", w.Code, w.Body.String())
	}
}
