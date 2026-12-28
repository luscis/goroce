package node

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// Use only the TLS leaf provisioned by the single-use registration script.
// The node never needs a controller management token.
func NotifyJoinScan(home string) error {
	path := filepath.Join(home, ".local", "share", "goroce", "scan.json")
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		fmt.Println("Local check only. Run a new Join or upgrade script to enable controller scans.")
		return nil
	}
	if err != nil {
		return err
	}
	var cfg struct {
		Controller, Token string
		Certificate       []byte
	}
	if json.Unmarshal(raw, &cfg) != nil || len(cfg.Token) != 43 {
		return fmt.Errorf("invalid scan configuration. Run a new Join upgrade script")
	}
	cert, err := x509.ParseCertificate(cfg.Certificate)
	if err != nil {
		return fmt.Errorf("invalid controller certificate. Run a new Join upgrade script")
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{
		RootCAs: roots, MinVersion: tls.VersionTLS13,
		VerifyConnection: func(state tls.ConnectionState) error {
			if !bytes.Equal(state.PeerCertificates[0].Raw, cfg.Certificate) {
				return fmt.Errorf("controller certificate changed")
			}
			return nil
		},
	}}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", "https://"+cfg.Controller+"/api/v1/join/scan", nil)
	if err != nil {
		return fmt.Errorf("invalid controller address")
	}
	req.Header.Set("Authorization", "Bearer "+cfg.Token)
	// RoundTrip never forwards the credential to a redirect target.
	resp, err := transport.RoundTrip(req)
	if err != nil {
		return fmt.Errorf("notify controller scan: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNoContent:
		fmt.Println("Controller scan OK")
	case http.StatusAccepted:
		fmt.Println("Controller scan OK. Waiting for LLDP neighbors. Automatic rescan in 35 seconds.")
	case http.StatusUnauthorized:
		return fmt.Errorf("scan credential rejected. Run a new Join upgrade script")
	default:
		return fmt.Errorf("controller scan failed (HTTP %d). Check SSH and retry goroce join", resp.StatusCode)
	}
	return nil
}
