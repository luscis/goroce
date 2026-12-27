package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func TestSSHKeyCredentials(t *testing.T) {
	i, h := testController(t)
	var reader accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"devices", "scan"}}, 201, &reader)
	gen := map[string]any{"Name": "rack", "User": "collector", "Kind": "key", "Generate": true}
	qosCall(t, h, "POST", "credentials", reader.Token, gen, 403, nil)
	qosCall(t, h, "POST", "credentials", scenarioToken, map[string]any{"Kind": "password", "Generate": true, "Name": "wrong", "User": "collector"}, 400, nil)
	gen["Secret"] = "conflict"
	qosCall(t, h, "POST", "credentials", scenarioToken, gen, 400, nil)
	delete(gen, "Secret")
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	upload := credentialInput{Name: "pem", Kind: "key", User: "collector", Secret: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))}
	uploaded, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	known := filepath.Join(t.TempDir(), "known_hosts")
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", known)
	for index, body := range []any{gen, upload} {
		var saved map[string]int64
		qosCall(t, h, "POST", "credentials", scenarioToken, body, 201, &saved)
		id := saved["ID"]
		if len(saved) != 1 || id < 1 {
			t.Fatal("invalid save response")
		}
		path := fmt.Sprintf("credentials/%d", id)
		qosCall(t, h, "GET", path+"/public-key", reader.Token, nil, 403, nil)
		getPublic := func() string {
			var k map[string]string
			qosCall(t, h, "GET", path+"/public-key", scenarioToken, nil, 200, &k)
			pub, _, _, _, err := ssh.ParseAuthorizedKey([]byte(k["PublicKey"]))
			if err != nil || len(k) != 2 || pub.Type() != ssh.KeyAlgoED25519 || k["Fingerprint"] != ssh.FingerprintSHA256(pub) {
				t.Fatal("invalid public key response")
			}
			return k["PublicKey"]
		}
		original := getPublic()
		public, _, _, _, _ := ssh.ParseAuthorizedKey([]byte(original))
		if bytes.Equal(public.Marshal(), i.signer.PublicKey().Marshal()) || bytes.Equal(public.Marshal(), uploaded.PublicKey().Marshal()) != (index == 1) {
			t.Fatal("wrong SSH identity")
		}
		var ciphertext []byte
		if err := i.db.QueryRow("SELECT encrypted FROM ssh_credentials WHERE id=?", id).Scan(&ciphertext); err != nil || bytes.Contains(ciphertext, []byte("PRIVATE KEY")) {
			t.Fatal("private key storage")
		}
		addr := nodeSSH(t, i.signer, public, false)
		if err := os.WriteFile(known, []byte(knownhosts.Line([]string{addr}, i.signer.PublicKey())+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		qosCall(t, h, "POST", "devices/test", scenarioToken, deviceInput{Name: "node-test", Driver: "linux-inventory", Target: addr, CredentialID: id}, 200, nil)
		edit := credentialInput{Name: fmt.Sprintf("rename-%d", id), User: "collector", Kind: "key"}
		qosCall(t, h, "PUT", path, scenarioToken, edit, 200, nil)
		edit.Secret = original
		qosCall(t, h, "PUT", path, scenarioToken, edit, 400, nil)
		if getPublic() != original {
			t.Fatal("unexpected rotation")
		}
		gen["Name"] = edit.Name
		qosCall(t, h, "PUT", path, scenarioToken, gen, 200, nil)
		if getPublic() == original {
			t.Fatal("key did not rotate")
		}
	}
	for _, path := range []string{"credentials", "operations"} {
		var out json.RawMessage
		qosCall(t, h, "GET", path, scenarioToken, nil, 200, &out)
		if bytes.Contains(out, []byte("PRIVATE KEY")) || bytes.Contains(out, []byte("Secret")) {
			t.Fatal("private key in " + path)
		}
	}
}
