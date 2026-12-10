package main

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Certificate is metadata only. PEM and private-key material never leave the
// Controller through the API.
type Certificate struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	Domains       []string  `json:"domains"`
	Subject       string    `json:"subject"`
	Issuer        string    `json:"issuer"`
	NotBefore     time.Time `json:"not_before"`
	NotAfter      time.Time `json:"not_after"`
	HasPrivateKey bool      `json:"has_private_key"`
	Source        string    `json:"source"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type certificateInput struct {
	Name    string `json:"name"`
	CertPEM string `json:"cert_pem"`
	KeyPEM  string `json:"key_pem"`
}

func certificateKeyPublic(key any) (any, error) {
	switch k := key.(type) {
	case *rsa.PrivateKey:
		return &k.PublicKey, nil
	case *ecdsa.PrivateKey:
		return &k.PublicKey, nil
	case ed25519.PrivateKey:
		return k.Public(), nil
	default:
		return nil, fmt.Errorf("unsupported private key type")
	}
}

func parseCertificatePair(certPEM, keyPEM string) (*x509.Certificate, error) {
	block, _ := pem.Decode([]byte(certPEM))
	if block == nil || block.Type != "CERTIFICATE" {
		return nil, fmt.Errorf("certificate PEM is invalid")
	}
	leaf, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("certificate is invalid: %w", err)
	}
	keyBlock, _ := pem.Decode([]byte(keyPEM))
	if keyBlock == nil {
		return nil, fmt.Errorf("private key PEM is invalid")
	}
	var key any
	if key, err = x509.ParsePKCS8PrivateKey(keyBlock.Bytes); err != nil {
		if key, err = x509.ParsePKCS1PrivateKey(keyBlock.Bytes); err != nil {
			if key, err = x509.ParseECPrivateKey(keyBlock.Bytes); err != nil {
				return nil, fmt.Errorf("private key is invalid")
			}
		}
	}
	publicKey, err := certificateKeyPublic(key)
	if err != nil {
		return nil, err
	}
	certPublic, err := x509.MarshalPKIXPublicKey(leaf.PublicKey)
	if err != nil {
		return nil, fmt.Errorf("certificate public key is invalid")
	}
	keyPublic, err := x509.MarshalPKIXPublicKey(publicKey)
	if err != nil || string(certPublic) != string(keyPublic) {
		return nil, fmt.Errorf("certificate and private key do not match")
	}
	return leaf, nil
}

func certificateStatus(now, notBefore, notAfter time.Time) string {
	if now.Before(notBefore) {
		return "not_yet_valid"
	}
	if !now.Before(notAfter) {
		return "expired"
	}
	return "active"
}

func (s *Store) loadCertificates(dir string) {
	s.certificateDir = dir
	if s.certificates == nil {
		s.certificates = map[string]Certificate{}
	}
	entries, err := os.ReadDir(filepath.Join(dir, "custom"))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, "custom", entry.Name(), "metadata.json"))
		if err != nil {
			continue
		}
		var c Certificate
		if json.Unmarshal(raw, &c) == nil && c.ID != "" {
			c.Status = certificateStatus(time.Now(), c.NotBefore, c.NotAfter)
			s.certificates[c.ID] = c
		}
	}
}

func (s *Store) certificateHandler(w http.ResponseWriter, r *http.Request) {
	tail := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/certificates"), "/")
	if tail == "" {
		if r.Method == http.MethodGet {
			s.RLock()
			out := make([]Certificate, 0, len(s.certificates))
			for _, c := range s.certificates {
				c.Status = certificateStatus(time.Now(), c.NotBefore, c.NotAfter)
				out = append(out, c)
			}
			s.RUnlock()
			writeJSON(w, http.StatusOK, out)
			return
		}
		if r.Method != http.MethodPost {
			writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
			return
		}
		var in certificateInput
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil || strings.TrimSpace(in.Name) == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_certificate"})
			return
		}
		leaf, err := parseCertificatePair(in.CertPEM, in.KeyPEM)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		dir := s.certificateDir
		if dir == "" {
			dir = filepath.Join(os.TempDir(), "edgebridge-certificates")
		}
		id := "cert-" + safeName(in.Name) + "-" + time.Now().UTC().Format("20060102150405.000000000")
		certDir := filepath.Join(dir, "custom", safeName(id))
		if err := os.MkdirAll(certDir, 0700); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "certificate_storage_failed"})
			return
		}
		if err := atomicWrite(filepath.Join(certDir, "fullchain.pem"), in.CertPEM); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "certificate_storage_failed"})
			return
		}
		if err := atomicWrite(filepath.Join(certDir, "privkey.pem"), in.KeyPEM); err != nil {
			_ = os.RemoveAll(certDir)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "certificate_storage_failed"})
			return
		}
		domains := append([]string(nil), leaf.DNSNames...)
		if len(domains) == 0 && leaf.Subject.CommonName != "" {
			domains = []string{leaf.Subject.CommonName}
		}
		now := time.Now().UTC()
		c := Certificate{ID: id, Name: strings.TrimSpace(in.Name), Domains: domains, Subject: leaf.Subject.String(), Issuer: leaf.Issuer.String(), NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, HasPrivateKey: true, Source: "custom", Status: certificateStatus(now, leaf.NotBefore, leaf.NotAfter), CreatedAt: now, UpdatedAt: now}
		metadata, _ := json.Marshal(c)
		if err := atomicWrite(filepath.Join(certDir, "metadata.json"), string(metadata)); err != nil {
			_ = os.RemoveAll(certDir)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "certificate_storage_failed"})
			return
		}
		s.Lock()
		s.certificates[id] = c
		s.Unlock()
		s.audit("certificate.created", "certificate", id, map[string]any{"name": c.Name})
		writeJSON(w, http.StatusCreated, c)
		return
	}
	if r.Method != http.MethodDelete {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method_not_allowed"})
		return
	}
	id := tail
	s.RLock()
	_, ok := s.certificates[id]
	services := make([]Service, 0, len(s.services))
	for _, svc := range s.services {
		if svc.CertificateID == id {
			services = append(services, svc)
		}
	}
	s.RUnlock()
	if s.repo != nil {
		if stored, err := s.repo.ListServices(); err == nil {
			for _, svc := range stored {
				if svc.CertificateID == id {
					services = append(services, svc)
				}
			}
		}
	}
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
		return
	}
	if len(services) > 0 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "certificate_in_use"})
		return
	}
	if s.certificateDir != "" {
		_ = os.RemoveAll(filepath.Join(s.certificateDir, "custom", safeName(id)))
	}
	s.Lock()
	delete(s.certificates, id)
	s.Unlock()
	s.audit("certificate.deleted", "certificate", id, nil)
	writeJSON(w, http.StatusOK, map[string]string{"status": "deleted"})
}
