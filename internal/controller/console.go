package controller

import (
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"
)

// The CLI and SSH tunnels continue using the local HTTP listener. Only a
// specific management address may serve the same handler over HTTPS.
func managementServer(addr, certFile, keyFile string) (*http.Server, error) {
	if addr == "" && certFile == "" && keyFile == "" {
		return nil, nil
	}
	ap, err := netip.ParseAddrPort(addr)
	if err != nil || ap.Port() == 0 || ap.Addr().Zone() != "" || !ap.Addr().Unmap().IsGlobalUnicast() {
		return nil, fmt.Errorf("-https-addr requires a specific management IP and port")
	}
	if certFile == "" || keyFile == "" {
		return nil, fmt.Errorf("-https-addr requires -tls-cert and -tls-key")
	}
	pair, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		return nil, fmt.Errorf("console TLS: %w", err)
	}
	leaf, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, err
	}
	if err := leaf.VerifyHostname(ap.Addr().String()); err != nil {
		return nil, fmt.Errorf("console certificate: %w", err)
	}
	now := time.Now()
	if now.Before(leaf.NotBefore) || now.After(leaf.NotAfter) {
		return nil, fmt.Errorf("console certificate is outside its validity period")
	}
	return &http.Server{
		Addr:              netip.AddrPortFrom(ap.Addr().Unmap(), ap.Port()).String(),
		ReadHeaderTimeout: 5 * time.Second,
		TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}},
	}, nil
}

func consoleOrigin(r *http.Request, httpsAddr string) string {
	// Never infer the listener or the scheme from client forwarding headers.
	if r.TLS != nil {
		if httpsAddr == "" {
			return ""
		}
		host := strings.TrimSuffix(httpsAddr, ":443")
		if r.Host != host && r.Host != httpsAddr {
			return ""
		}
		return "https://" + host
	}
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil || (host != "127.0.0.1" && host != "localhost") {
		return ""
	}
	return "http://" + r.Host
}
