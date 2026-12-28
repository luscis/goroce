package main

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/luscis/goroce/internal/driver"
)

// Registration and subsequent node requests share the SSH concurrency
// limit and must never race a configuration apply.
func (reg *registration) acquire(w http.ResponseWriter, r *http.Request) bool {
	if !reg.applyLock.TryRLock() {
		http.Error(w, "A device change is in progress. Retry later.", 409)
		return false
	}
	select {
	case reg.slots <- struct{}{}:
		return true
	case <-r.Context().Done():
	case <-time.After(5 * time.Second):
		http.Error(w, "Controller busy. Retry later.", 503)
	}
	reg.applyLock.RUnlock()
	return false
}

func (reg *registration) release() {
	<-reg.slots
	reg.applyLock.RUnlock()
}

// The credential determines the only possible target. Never accept caller
// supplied inventory, credentials, addresses or a device ID.
func (i inventory) nodeScan(w http.ResponseWriter, r *http.Request) {
	hash, ok := invitationHash(w, r)
	if !ok {
		return
	}
	if r.ContentLength != 0 || r.URL.RawQuery != "" {
		http.Error(w, "Unexpected scan arguments.", 400)
		return
	}
	var id int64
	var name string
	err := i.db.QueryRowContext(r.Context(), `SELECT d.id,d.name FROM node_scans s
 JOIN devices d ON d.id=s.id WHERE s.hash=? AND d.driver='linux-ssh' AND d.access_method='join'`, hash).Scan(&id, &name)
	if err == sql.ErrNoRows {
		http.Error(w, "Invalid node scan credential.", 401)
		return
	}
	if err != nil {
		http.Error(w, "Database unavailable.", 500)
		return
	}
	op := auditEntry(r)
	op.Actor, op.Target = "node", fmt.Sprintf("%s #%d", name, id)
	if !i.reg.acquire(w, r) {
		return
	}
	defer i.reg.release()
	retry, err := i.scanJoinedNode(id, hash)
	if err != nil {
		http.Error(w, "SSH scan failed. Check the node and retry.", 502)
		return
	}
	if retry {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func waitingForLLDP(s driver.Snapshot) bool {
	if s.LLDP != "lldpcli" {
		return false
	}
	peers := map[string]bool{}
	for _, n := range s.Neighbors {
		peers[n.Local] = true
	}
	// A bonded RDMA device can be reported on only one physical member.
	roceBonds := map[string]bool{}
	for _, n := range s.Interfaces {
		if n.Bond != "" && n.RDMA != nil && n.RDMA.LinkLayer == "Ethernet" {
			roceBonds[n.Bond] = true
		}
	}
	for _, n := range s.Interfaces {
		roce := roceBonds[n.Bond] || (n.RDMA != nil && n.RDMA.LinkLayer == "Ethernet")
		if roce && n.State == "up" && !peers[n.Name] {
			return true
		}
	}
	return false
}

func (i inventory) scanJoinedNode(id int64, hash []byte) (bool, error) {
	key := strconv.FormatInt(id, 10)
	raw, _, err := i.snapshot(context.Background(), key)
	if err != nil {
		return false, err
	}
	var s driver.Snapshot
	if json.Unmarshal(raw, &s) != nil || !waitingForLLDP(s) {
		return false, nil
	}
	// Allow a switch advertisement to arrive without blocking the CLI.
	// Any newer scan, upgrade or deletion supersedes this one retry.
	stamp := s.Time.Format(time.RFC3339Nano)
	time.AfterFunc(35*time.Second, func() { i.retryLLDP(key, hash, stamp) })
	return true, nil
}

func (i inventory) retryLLDP(id string, hash []byte, stamp string) {
	if !i.reg.applyLock.TryRLock() {
		return
	}
	defer i.reg.applyLock.RUnlock()
	select {
	case i.reg.slots <- struct{}{}:
		defer func() { <-i.reg.slots }()
	default:
		return
	}
	var valid int
	if i.db.QueryRow(`SELECT 1 FROM devices d JOIN node_scans s ON d.id=s.id
 WHERE d.id=? AND s.hash=? AND d.driver='linux-ssh' AND d.access_method='join' AND json_extract(d.snapshot,'$.Time')=?`, id, hash, stamp).Scan(&valid) == nil {
		i.snapshot(context.Background(), id)
	}
}

// Use only the TLS leaf provisioned by the single-use registration script.
// The node never needs a controller management token.
func notifyJoinScan(home string) error {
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
