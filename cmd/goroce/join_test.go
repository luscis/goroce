package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"database/sql"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

func testController(t *testing.T) (inventory, http.Handler) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	path := filepath.Join(t.TempDir(), "control.controller-key")
	i := inventory{db: db}
	srv, i, err := i.startJoin("127.0.0.1:0", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { srv.Close() })
	key, err := controllerKey(path)
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := ssh.NewPublicKey(key.Public())
	if ssh.FingerprintSHA256(pub) != i.reg.info.Fingerprint {
		t.Fatal("unstable controller identity")
	}
	api, err := i.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	return i, api
}

func testNode(t *testing.T) (ssh.Signer, joinRequest) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer, joinRequest{"collector", string(ssh.MarshalAuthorizedKey(signer.PublicKey()))}
}

// Exercise key authentication, host pinning, and command execution over a
// real SSH connection with a simulated Linux inventory as command output.
func nodeSSH(t *testing.T, host ssh.Signer, controller ssh.PublicKey) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	config := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, p ssh.PublicKey) (*ssh.Permissions, error) {
		if m.User() != "collector" || !bytes.Equal(controller.Marshal(), p.Marshal()) {
			return nil, fmt.Errorf("wrong SSH identity")
		}
		return nil, nil
	}}
	config.AddHostKey(host)
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				conn.SetDeadline(time.Now().Add(5 * time.Second))
				c, chs, requests, err := ssh.NewServerConn(conn, config)
				if err != nil {
					return
				}
				defer c.Close()
				go ssh.DiscardRequests(requests)
				for ch := range chs {
					if ch.ChannelType() != "session" {
						ch.Reject(ssh.UnknownChannelType, "session only")
						continue
					}
					stream, reqs, err := ch.Accept()
					if err != nil {
						return
					}
					defer stream.Close()
					for r := range reqs {
						var cmd struct{ Command string }
						if r.Type != "exec" || ssh.Unmarshal(r.Payload, &cmd) != nil || cmd.Command != "goroce collect" {
							r.Reply(false, nil)
							continue
						}
						r.Reply(true, nil)
						fmt.Fprint(stream, `{"Interfaces":[{"Name":"enp1s0f0","State":"up","RDMA":{"Device":"mlx5_0","Port":"1"}}],"LLDP":"lldpcli","Neighbors":[{"Local":"enp1s0f0","Remote":"leaf1","Port":"Eth1/1"}]}`)
						stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
						return
					}
				}
			}()
		}
	}()
	return l.Addr().String()
}

func TestNodeJoin(t *testing.T) {
	i, api := testController(t)
	host, node := testNode(t)
	addr := nodeSSH(t, host, i.reg.identity.PublicKey())
	issue := func() invitation {
		var v invitation
		scenarioCall(t, api, "POST", "invitations", map[string]string{"Name": "worker", "Target": addr}, &v)
		return v
	}
	r := httptest.NewRequest("POST", "http://127.0.0.1:8080/api/v1/invitations", nil)
	w := httptest.NewRecorder()
	api.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("missing admin authentication")
	}
	w = httptest.NewRecorder()
	i.joinHandler().ServeHTTP(w, r)
	if w.Code != 404 {
		t.Fatal("management API reachable via registration listener")
	}
	home := t.TempDir()
	const exe = "/usr/local/bin/goroce"
	auth := filepath.Join(home, ".ssh", "authorized_keys")
	old := issue()
	if _, err := i.db.Exec("UPDATE invitations SET expires=0"); err != nil {
		t.Fatal(err)
	}
	if _, err := old.register(node, home, exe); err == nil {
		t.Fatal("expired invite accepted")
	}
	old = issue()
	v := issue()
	if _, err := old.register(node, home, exe); err == nil {
		t.Fatal("superseded invite accepted")
	}
	fake := v
	fake.PublicKey = node.HostKey
	if _, err := fake.register(node, home, exe); err == nil {
		t.Fatal("wrong key accepted")
	}
	fake = v
	fake.Target = "other:22"
	if _, err := fake.register(node, home, exe); err == nil {
		t.Fatal("wrong target accepted")
	}
	if _, err := os.Stat(auth); !os.IsNotExist(err) {
		t.Fatal("unauthorized key added")
	}
	if err := os.MkdirAll(filepath.Dir(auth), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(auth, []byte("# existing keys"), 0600); err != nil {
		t.Fatal(err)
	}
	result, err := v.register(node, home, exe)
	if err != nil || !result.Ready || result.ID == 0 {
		t.Fatalf("join: %+v %v", result, err)
	}
	if _, err = v.register(node, home, exe); err == nil {
		t.Fatal("reused invitation")
	}
	if err = authorizeCollector(home, exe, v.PublicKey); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(auth)
	if err != nil || string(raw) != "# existing keys\nrestrict,command=\"/usr/local/bin/goroce collect\" "+v.PublicKey+" GoRoCE-managed\n" {
		t.Fatal("incorrect SSH restrictions")
	}
	var devices []asset
	scenarioCall(t, api, "GET", "devices", nil, &devices)
	if len(devices) != 1 || devices[0].Driver != managed || devices[0].Snapshot == nil || len(devices[0].Snapshot.Neighbors) != 1 || devices[0].Snapshot.Interfaces[0].RDMA.Device != "mlx5_0" {
		t.Fatal("missing snapshot")
	}
	var state joinResult
	scenarioCall(t, api, "GET", "join-status?name=worker&target="+addr, nil, &state)
	if state != result {
		t.Fatal("join state", state)
	}
	scenarioCall(t, api, "POST", "devices/1/scan", nil, nil)
	scenarioCall(t, api, "DELETE", "devices/1", nil, nil)
	var count int
	if err = i.db.QueryRow("SELECT count(*) FROM managed_nodes").Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned binding")
	}
	_, wrong := testNode(t)
	v = issue()
	result, err = v.register(wrong, home, exe)
	if err != nil || result.Ready || result.ID == 0 {
		t.Fatal("host key mismatch should register without a snapshot", err)
	}
	if _, err = v.register(wrong, home, exe); err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatal("failed SSH must not make token reusable")
	}
}
