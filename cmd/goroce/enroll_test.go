package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
)

func TestJoinScriptBinding(t *testing.T) {
	i, h := testController(t)
	input := deviceInput{Name: "node-15-3", Target: "worker", Driver: enrolled}
	scenarioCall(t, h, "POST", "devices", input, nil)
	spec := nodeSpec{ID: 1, Name: "node-15-3", Target: "worker:22"}
	for _, invalid := range []nodeSpec{{Name: "node-15-3", Target: "other"}, {Name: "other", Target: "worker"}, {ID: 2, Name: "node-15-3", Target: "worker"}} {
		qosCall(t, h, "POST", "join-scripts", scenarioToken, []nodeSpec{invalid}, 409, nil)
	}
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"devices"}}, 201, &token)
	qosCall(t, h, "POST", "join-scripts", token.Token, []nodeSpec{spec}, 403, nil)
	scenarioCall(t, h, "POST", "join-scripts", []nodeSpec{spec}, nil)
	input.Target = "worker2"
	scenarioCall(t, h, "PUT", "devices/1", input, nil)
	var n int
	if err := i.db.QueryRow("SELECT count(*) FROM invitations").Scan(&n); err != nil || n != 0 {
		t.Fatal("edit left active invitation", err)
	}
	spec.Target = input.Target
	scenarioCall(t, h, "POST", "join-scripts", []nodeSpec{spec}, nil)
	scenarioCall(t, h, "DELETE", "devices/1", nil, nil)
	if err := i.db.QueryRow("SELECT count(*) FROM invitations").Scan(&n); err != nil || n != 0 {
		t.Fatal("delete left active invitation", err)
	}
}

func TestPromoteConnectedServer(t *testing.T) {
	i, h := testController(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	// This SSH fixture accepts only the old Python command. The new collector
	// must fail on its first attempt without discarding the last good snapshot.
	addr := nodeSSH(t, host, i.signer.PublicKey(), false)
	input := deviceInput{Name: "node-15-3", Target: addr, Driver: "linux-inventory", Credential: &credentialInput{Name: "shared", Kind: "controller", User: "collector"}}
	scenarioCall(t, h, "POST", "devices", input, nil)
	for _, q := range []string{
		`UPDATE devices SET snapshot='{"Interfaces":[{"Name":"eth0"}],"Neighbors":[{"Local":"eth0","Remote":"leaf"}]}'`,
		`INSERT INTO network_policy VALUES('asset','1',1,'{}')`,
		`INSERT INTO network_address VALUES('asset','10.10.1.1','1')`,
		`INSERT INTO port_policy SELECT 'asset/1/linux-inventory/'||target,name,'eth0','{}' FROM devices`,
	} {
		if _, err := i.db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := json.Marshal([]nodeSpec{{ID: 1, Name: "node-15-3", Target: addr}})
	issue := func() invitation {
		r := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/join-scripts", bytes.NewReader(data))
		r.Header.Set("Authorization", "Bearer "+scenarioToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("cannot issue: %d", w.Code)
		}
		if w.Header().Get("Content-Disposition") != `attachment; filename="node-15-3.py"` ||
			!strings.HasPrefix(w.Body.String(), "#!/usr/bin/env python3\n") {
			t.Fatal("expected a standalone Python 3 download")
		}
		_, rest, _ := strings.Cut(w.Body.String(), "v = json.loads(r'''")
		raw, _, _ := strings.Cut(rest, "'''")
		var v invitation
		if err := json.Unmarshal([]byte(raw), &v); err != nil {
			t.Fatal(err)
		}
		if v.Controller != i.reg.info.Controller || v.Controller != w.Header().Get("X-GoRoCE-Join") {
			t.Fatal("script and listener disagree on the registration address")
		}
		return v
	}
	report := joinRequest{User: "collector", HostKey: string(ssh.MarshalAuthorizedKey(host.PublicKey())), Hostname: "worker", Distro: "debian", Version: "12", Arch: "amd64"}
	post := func(v invitation, path string, code int) []byte {
		b, _ := json.Marshal(report)
		r := httptest.NewRequest("POST", "/api/v1/join"+path, bytes.NewReader(b))
		r.Header.Set("Authorization", "Bearer "+v.Token)
		w := httptest.NewRecorder()
		i.joinHandler().ServeHTTP(w, r)
		if w.Code != code {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body.String())
		}
		return w.Body.Bytes()
	}
	first := issue()
	post(first, "/check", 200)
	v := issue()
	post(first, "/check", 401)
	post(v, "/check", 200)
	report.SHA256 = i.bins["amd64"].digest
	var result joinResult
	if err := json.Unmarshal(post(v, "", 200), &result); err != nil || result.ID != 1 || result.Ready {
		t.Fatal(result, err)
	}
	post(v, "", 401)
	var list []asset
	scenarioCall(t, h, "GET", "devices", nil, &list)
	if len(list) != 1 || list[0].Driver != managed || list[0].CredentialID != 0 || list[0].Snapshot == nil || !list[0].Snapshot.BeforeJoin || len(list[0].Snapshot.Neighbors) != 1 {
		t.Fatal("lost previous inventory", list)
	}
	for _, q := range []string{
		"SELECT count(*) FROM network_policy WHERE asset=1",
		"SELECT count(*) FROM network_address WHERE device='1'",
		"SELECT count(*) FROM port_policy WHERE scope='asset/1/linux-managed/" + addr + "'",
		"SELECT count(*) FROM ssh_credentials WHERE name='shared'",
		"SELECT count(*) FROM operations WHERE action='device.add' AND status=200",
		"SELECT count(*) FROM operations WHERE action='device.join' AND status=200",
		"SELECT NOT EXISTS(SELECT 1 FROM join_reports)",
	} {
		var n int
		if err := i.db.QueryRow(q).Scan(&n); err != nil || n != 1 {
			t.Fatal(q, n, err)
		}
	}
}
