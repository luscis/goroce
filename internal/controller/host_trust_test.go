package controller

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestHostKeyReview(t *testing.T) {
	i, h := testController(t)
	file := filepath.Join(t.TempDir(), "known")
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", file)
	addr := nodeSSH(t, i.signer, i.signer.PublicKey(), false)
	input := deviceInput{Name: "node-1", Driver: "linux-ssh", Target: addr, Credential: &credentialInput{Name: "host", Kind: "controller", User: "collector"}}
	review := func(path string, input any) hostReview {
		t.Helper()
		raw, _ := json.Marshal(input)
		req := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/"+path, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+scenarioToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		var v hostReview
		if w.Code != 502 || json.Unmarshal([]byte(w.Header().Get("X-GoRoCE-Host-Key")), &v) != nil || v.Target != addr || v.Fingerprint != ssh.FingerprintSHA256(i.signer.PublicKey()) {
			t.Fatal(w.Code, w.Body.String(), v)
		}
		return v
	}
	const route = "credentials/trust-host"
	var delegated accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "ops", "Days": 1, "Permissions": []string{"scan", "credentials", "devices"}}, 201, &delegated)
	v := review("devices/test", input)
	if v.Challenge == "" || v.Changed {
		t.Fatal(v)
	}
	confirm := map[string]string{"Target": addr, "Challenge": v.Challenge, "Fingerprint": v.Fingerprint}
	qosCall(t, h, "POST", route, delegated.Token, confirm, 403, nil)
	confirm["Fingerprint"] = "wrong"
	qosCall(t, h, "POST", route, scenarioToken, confirm, 409, nil)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("unconfirmed key persisted")
	}
	var dev struct{ ID int64 }
	qosCall(t, h, "POST", "devices", scenarioToken, input, 200, &dev)
	if dev.ID != 1 {
		t.Fatal(dev)
	}
	v = review("devices/1/scan", nil)
	confirm["Challenge"], confirm["Fingerprint"] = v.Challenge, v.Fingerprint
	qosCall(t, h, "POST", route, scenarioToken, confirm, 204, nil)
	qosCall(t, h, "POST", route, scenarioToken, confirm, 409, nil)
	qosCall(t, h, "POST", "devices/1/scan", scenarioToken, nil, 200, nil)
	qosCall(t, h, "POST", "devices/test", scenarioToken, input, 200, nil)
	other, _ := testController(t)
	changed := []byte(knownhosts.Line([]string{addr}, other.signer.PublicKey()) + "\n")
	if err := os.WriteFile(file, changed, 0600); err != nil {
		t.Fatal(err)
	}
	v = review("devices/test", input)
	if !v.Changed || v.Challenge != "" {
		t.Fatal(v)
	}
}
