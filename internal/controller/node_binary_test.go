package controller

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func TestNodeDownloadBinding(t *testing.T) {
	i, api := testController(t)
	token := strings.Repeat("a", 43)
	hash := sha256.Sum256([]byte(token))
	if _, err := i.db.Exec("INSERT INTO invitations(hash,name,target,expires) VALUES(?,?,?,?)", hash[:], "node1", "node1:22", time.Now().Add(time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	pub, _, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewPublicKey(pub)
	report := joinRequest{User: "collector", HostKey: string(ssh.MarshalAuthorizedKey(host)), Hostname: "node1", Distro: "centos", Version: "9", Arch: "amd64"}
	call := func(path string, want int) []byte {
		t.Helper()
		method := "POST"
		if path == "/binary" {
			method = "GET"
		}
		body, _ := json.Marshal(report)
		r := httptest.NewRequest(method, "/api/v1/join"+path, bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		i.joinHandler().ServeHTTP(w, r)
		if w.Code != want || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	call("/binary", 401)
	report.Arch = "arm64"
	if msg := string(call("/check", 503)); !strings.Contains(msg, "Missing goroce-linux-arm64") || !strings.Contains(msg, "-node-bin-dir") {
		t.Fatalf("unexpected missing binary message: %s", msg)
	}
	// An unavailable binary must leave the original invitation usable.
	arm := []byte("arm64 test binary")
	i.bins["arm64"] = nodeBinary{arm, fmt.Sprintf("%x", sha256.Sum256(arm))}
	call("/check", 200)
	if !bytes.Equal(call("/binary", 200), arm) {
		t.Fatal("wrong ARM64 binary")
	}
	report.Arch = "../invalid"
	call("/check", 400)
	report.Arch = "amd64"
	call("/check", 200)
	if !bytes.Equal(call("/binary", 200), i.bins["amd64"].data) {
		t.Fatal("download mismatch")
	}
	report.SHA256 = "wrong"
	call("", 409)
	report.SHA256 = i.bins["amd64"].digest
	report.Hostname = "other"
	call("", 409)
	scenarioCall(t, api, "DELETE", "join-scripts/node1", nil, nil)
	call("/binary", 401)
	call("/check", 401)
	var count int
	if err := i.db.QueryRow("SELECT count(*) FROM join_reports").Scan(&count); err != nil || count != 0 {
		t.Fatal("stale report", err)
	}
}
