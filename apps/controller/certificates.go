package main

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/go-acme/lego/v4/certificate"
	"github.com/go-acme/lego/v4/challenge/dns01"
	lego "github.com/go-acme/lego/v4/lego"
	"github.com/go-acme/lego/v4/providers/dns/cloudflare"
	"github.com/go-acme/lego/v4/registration"
)

type acmeUser struct {
	email string
	key   *rsa.PrivateKey
	reg   *registration.Resource
}

func (u *acmeUser) GetEmail() string                        { return u.email }
func (u *acmeUser) GetRegistration() *registration.Resource { return u.reg }
func (u *acmeUser) GetPrivateKey() crypto.PrivateKey        { return u.key }

type certificateManager struct {
	dir, email, cloudflareToken string
	mu                          sync.Mutex
}

func (m *certificateManager) Ensure(host, email string) (certPath, keyPath string, err error) {
	if m == nil || m.cloudflareToken == "" {
		return "", "", fmt.Errorf("wildcard TLS requires a Cloudflare DNS API token")
	}
	if email == "" {
		email = m.email
	}
	if email == "" {
		return "", "", fmt.Errorf("ACME_EMAIL is required for wildcard TLS")
	}
	host = strings.TrimSuffix(host, ".")
	if host == "" || !strings.Contains(host, ".") {
		return "", "", fmt.Errorf("certificate hostname is invalid")
	}
	name := safeName(host)
	dir := filepath.Join(m.dir, "certs", name)
	certPath, keyPath = filepath.Join(dir, "fullchain.pem"), filepath.Join(dir, "privkey.pem")
	if cert, key := readCertificatePair(certPath, keyPath); certificateUsable(cert, key) {
		return certPath, keyPath, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if cert, key := readCertificatePair(certPath, keyPath); certificateUsable(cert, key) {
		return certPath, keyPath, nil
	}
	accountKey, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		return "", "", e
	}
	user := &acmeUser{email: email}
	user.key = accountKey
	clientConfig := lego.NewConfig(user)
	clientConfig.CADirURL = "https://acme-v02.api.letsencrypt.org/directory"
	client, e := lego.NewClient(clientConfig)
	if e != nil {
		return "", "", e
	}
	cfConfig := cloudflare.NewDefaultConfig()
	cfConfig.AuthToken = m.cloudflareToken
	provider, e := cloudflare.NewDNSProviderConfig(cfConfig)
	if e != nil {
		return "", "", e
	}
	if e = client.Challenge.SetDNS01Provider(provider, dns01.PropagationWait(30*time.Second, false)); e != nil {
		return "", "", e
	}
	user.reg, e = client.Registration.Register(registration.RegisterOptions{TermsOfServiceAgreed: true})
	if e != nil {
		return "", "", e
	}
	domains := []string{host}
	resource, e := client.Certificate.Obtain(certificate.ObtainRequest{Domains: domains, Bundle: true})
	if e != nil {
		return "", "", e
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return "", "", e
	}
	if e = atomicWrite(certPath, string(resource.Certificate)); e != nil {
		return "", "", e
	}
	if e = atomicWrite(keyPath, string(resource.PrivateKey)); e != nil {
		return "", "", e
	}
	// Wake the host Caddy synchronizer so renewed certificate files are copied
	// into the existing proxy container and reloaded.
	_ = os.Chtimes(filepath.Join(m.dir, "Caddyfile"), time.Now(), time.Now())
	return certPath, keyPath, nil
}

func readCertificatePair(certPath, keyPath string) (*pem.Block, *pem.Block) {
	certPEM, err1 := os.ReadFile(certPath)
	keyPEM, err2 := os.ReadFile(keyPath)
	if err1 != nil || err2 != nil {
		return nil, nil
	}
	cert, _ := pem.Decode(certPEM)
	key, _ := pem.Decode(keyPEM)
	return cert, key
}

func certificateUsable(cert, key *pem.Block) bool {
	if cert == nil || key == nil {
		return false
	}
	x, err := x509.ParseCertificate(cert.Bytes)
	return err == nil && x.NotAfter.After(time.Now().Add(14*24*time.Hour))
}
