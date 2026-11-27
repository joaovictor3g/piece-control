package main

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// ---------- HTTPS over Tailscale ----------
//
// When Tailscale is running and "HTTPS Certificates" is enabled for the tailnet, the app asks
// Tailscale for a real certificate for this PC's MagicDNS name (e.g. my-pc.tail1234.ts.net) and serves
// the remote over HTTPS on port+1. On HTTPS the phone's browser can keep its key non-extractable.
// Note: certificates are public (Certificate Transparency logs list the machine + tailnet name).

type tsTLS struct {
	mu      sync.Mutex
	dnsName string // without the trailing dot; "" when unknown
	cert    *tls.Certificate
	err     string // last problem, shown on the PC page
	checked time.Time
}

var tailscaleTLS = &tsTLS{}

func tlsDir() string { return filepath.Join(configDir(), "tls") }

type tsStatus struct {
	BackendState string
	Self         struct {
		DNSName      string
		TailscaleIPs []string
	}
	CertDomains []string
}

func tailscaleStatus(ctx context.Context) (*tsStatus, error) {
	out, err := runTailscale(ctx, "status", "--json")
	if err != nil {
		return nil, err
	}
	var st tsStatus
	if err := json.Unmarshal(out, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// refresh (re)issues the certificate. Tailscale caches it and renews it when it gets close to expiry.
func (t *tsTLS) refresh() {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	setErr := func(format string, args ...any) {
		t.mu.Lock()
		t.err, t.checked = fmt.Sprintf(format, args...), time.Now()
		t.mu.Unlock()
	}

	st, err := tailscaleStatus(ctx)
	if err != nil {
		setErr("Tailscale não encontrado")
		return
	}
	if st.BackendState != "Running" {
		setErr("Tailscale está desligado neste PC")
		return
	}
	name := strings.TrimSuffix(st.Self.DNSName, ".")
	if name == "" || len(st.CertDomains) == 0 {
		t.mu.Lock()
		t.dnsName = name
		t.mu.Unlock()
		setErr("certificados HTTPS desligados no Tailscale")
		return
	}

	os.MkdirAll(tlsDir(), 0o700)
	certFile, keyFile := filepath.Join(tlsDir(), "cert.pem"), filepath.Join(tlsDir(), "key.pem")
	if out, err := runTailscale(ctx, "cert", "--cert-file", certFile, "--key-file", keyFile, name); err != nil {
		log.Printf("tailscale cert: %v: %s", err, strings.TrimSpace(string(out)))
		setErr("não consegui obter o certificado do Tailscale")
		return
	}
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		setErr("certificado inválido: %v", err)
		return
	}
	t.mu.Lock()
	t.dnsName, t.cert, t.err, t.checked = name, &cert, "", time.Now()
	t.mu.Unlock()
	log.Printf("HTTPS certificate ready for %s", name)
}

// keepFresh refreshes now and then once a day (and every 5 min while it isn't working).
func (t *tsTLS) keepFresh() {
	for {
		t.refresh()
		wait := 24 * time.Hour
		if !t.status().Cert {
			wait = 5 * time.Minute
		}
		time.Sleep(wait)
	}
}

type tsTLSStatus struct {
	DNSName string `json:"dnsName"`
	Cert    bool   `json:"cert"`
	Error   string `json:"error,omitempty"`
}

func (t *tsTLS) status() tsTLSStatus {
	t.mu.Lock()
	defer t.mu.Unlock()
	return tsTLSStatus{DNSName: t.dnsName, Cert: t.cert != nil, Error: t.err}
}

// host returns the HTTPS name when a certificate is available.
func (t *tsTLS) host() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.cert == nil {
		return ""
	}
	return t.dnsName
}

func (t *tsTLS) tlsConfig() *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
			t.mu.Lock()
			defer t.mu.Unlock()
			if t.cert == nil {
				return nil, fmt.Errorf("no certificate yet")
			}
			return t.cert, nil
		},
	}
}
