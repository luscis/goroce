package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testNodeBinaries() map[string]nodeBinary {
	fixture := []byte(`#!/bin/sh
case "$1" in
version) echo 'GoRoCE test' ;;
join) echo 'Join diagnostics ran' ;;
*) exit 1 ;;
esac
`)
	return map[string]nodeBinary{"amd64": {fixture, fmt.Sprintf("%x", sha256.Sum256(fixture))}}
}

func testController(t *testing.T) (inventory, http.Handler) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	path := filepath.Join(t.TempDir(), "control.controller-key")
	i := inventory{db: db, open: driver.Open, bins: testNodeBinaries()}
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
	if ssh.FingerprintSHA256(pub) != ssh.FingerprintSHA256(i.signer.PublicKey()) {
		t.Fatal("unstable controller identity")
	}
	api, err := i.handler(http.NotFoundHandler(), scenarioToken)
	if err != nil {
		t.Fatal(err)
	}
	return i, api
}

// Exercise key authentication, host pinning, and command execution over a
// real SSH connection with a simulated Linux inventory as command output.
func nodeSSH(t *testing.T, host ssh.Signer, controller ssh.PublicKey, installed bool) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	who, _ := user.Current()
	config := &ssh.ServerConfig{PublicKeyCallback: func(m ssh.ConnMetadata, p ssh.PublicKey) (*ssh.Permissions, error) {
		if (m.User() != "collector" && m.User() != who.Username) || !bytes.Equal(controller.Marshal(), p.Marshal()) {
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
						if r.Type != "exec" || ssh.Unmarshal(r.Payload, &cmd) != nil ||
							(installed && cmd.Command != `"$HOME/.local/bin/goroce" collect`) ||
							(!installed && !strings.HasPrefix(cmd.Command, "python3 -c ")) {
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

func TestLegacyManaged(t *testing.T) {
	i, h := testController(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	addr := nodeSSH(t, host, i.signer.PublicKey(), false)
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,target) VALUES('worker','linux-managed',?)", addr); err != nil {
		t.Fatal(err)
	}
	if _, err := i.db.Exec("INSERT INTO managed_nodes VALUES(1,'collector',?)", host.PublicKey().Marshal()); err != nil {
		t.Fatal(err)
	}
	scenarioCall(t, h, "POST", "devices/1/scan", nil, nil)
	scenarioCall(t, h, "DELETE", "devices/1", nil, nil)
	var n int
	if err := i.db.QueryRow("SELECT count(*) FROM managed_nodes").Scan(&n); err != nil || n != 0 {
		t.Fatal("orphaned binding")
	}
	for _, route := range []string{"invitations", "join", "join/check"} {
		qosCall(t, h, "POST", route, scenarioToken, nil, 404, nil)
	}
	qosCall(t, h, "GET", "join-status", scenarioToken, nil, 404, nil)
}

func TestScriptOnboarding(t *testing.T) {
	t.Run("direct", func(t *testing.T) { testScriptOnboarding(t, false) })
	t.Run("enrolled", func(t *testing.T) { testScriptOnboarding(t, true) })
}

func testScriptOnboarding(t *testing.T, prepare bool) {
	i, h := testController(t)
	web := httptest.NewServer(h)
	defer web.Close()
	home := t.TempDir()
	secret := filepath.Join(home, "token")
	if err := os.WriteFile(secret, []byte(scenarioToken), 0600); err != nil {
		t.Fatal(err)
	}
	issue := func(args ...string) error {
		cmd := exec.Command(os.Args[0], "-test.run=^TestInviteHelper$", "--", "invite", "-port", strconv.Itoa(web.Listener.Addr().(*net.TCPAddr).Port), "-token-file", secret)
		cmd.Args = append(cmd.Args, args...)
		cmd.Dir = home
		cmd.Env = append(os.Environ(), "GOROCE_INVITE_HELPER=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Log(string(out))
		}
		return err
	}
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	addr := nodeSSH(t, host, i.signer.PublicKey(), true)
	path := filepath.Join(home, "host.pub")
	if err := os.WriteFile(path, ssh.MarshalAuthorizedKey(host.PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(home, "nodes.json")
	prepareNode := func() {
		t.Helper()
		if err := runCLI([]string{"enroll", "-port", strconv.Itoa(web.Listener.Addr().(*net.TCPAddr).Port), "-token-file", secret, "-file", manifest, "-scan"}); err != nil {
			t.Fatal(err)
		}
	}
	if prepare {
		data, _ := json.Marshal([]deviceInput{{Name: "node-1", Target: addr, Plan: &nodePlan{
			Interfaces:  []plannedInterface{{Name: "enp1s0f0", RDMA: "mlx5_0"}},
			Connections: []driver.Neighbor{{Local: "enp1s0f0", Remote: "planned-leaf", Port: "Eth1/4"}},
		}}})
		if err := os.WriteFile(manifest, data, 0600); err != nil {
			t.Fatal(err)
		}
		prepareNode()
		prepareNode()
		var list []asset
		scenarioCall(t, h, "GET", "devices", nil, &list)
		if len(list) != 1 || list[0].Driver != enrolled || list[0].ID != 1 || list[0].Snapshot != nil || list[0].Plan == nil || len(list[0].Plan.Connections) != 1 {
			t.Fatal("unexpected initial inventory", list)
		}
		qosCall(t, h, "POST", "devices/1/scan", scenarioToken, nil, 409, nil)
		if err := issue("-file", manifest); err != nil {
			t.Fatal(err)
		}
	} else if err := issue("-name", "node-1", "-target", addr); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(home, "node-1.sh")
	contents, err := os.ReadFile(script)
	if err != nil || bytes.Contains(contents, []byte(scenarioToken)) || bytes.Contains(contents, []byte("planned-leaf")) {
		t.Fatal("missing or unsafe script")
	}
	// Simulate the target OS only. Exercise the issued script, pinned HTTPS,
	// download, checksum, local install, and SSH callback on any test host.
	linux := strings.NewReplacer(
		`pathlib.Path("/etc/os-release").read_text()`, `"ID=debian\nVERSION_ID=12"`,
		`os.uname().machine`, `"x86_64"`, `os.uname().nodename`, `"worker1"`, `sys.platform`, `"linux"`,
	).Replace(string(contents))
	run := func(body string) (string, error) {
		cmd := exec.Command("sh", "-s", "--", path)
		cmd.Stdin = strings.NewReader(body)
		cmd.Env = append(os.Environ(), "HOME="+home)
		msg, err := cmd.CombinedOutput()
		return string(msg), err
	}
	dst := filepath.Join(home, ".local", "bin", "goroce")
	tampered := strings.Replace(linux, `binding = call("/check")`, `binding = call("/check")
binding["SHA256"] = "bad"`, 1)
	if out, err := run(tampered); err == nil || !strings.Contains(out, "verification failed") {
		t.Fatalf("corrupted binary accepted: %v %s", err, out)
	}
	for _, path := range []string{dst, filepath.Join(home, ".ssh", "authorized_keys")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("changed node before verification", path)
		}
	}
	if out, err := run(linux); err != nil || !strings.Contains(out, "Join diagnostics ran") || !strings.Contains(out, "Scan OK") {
		t.Fatalf("%v %s", err, out)
	}
	if info, err := os.Stat(dst); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("missing executable", err)
	}
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, i.bins["amd64"].data) {
		t.Fatal("incorrect node binary")
	}
	if _, err := run(linux); err == nil {
		t.Fatal("invitation reused")
	}
	b, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if err != nil || bytes.Count(b, []byte("GoRoCE-controller")) != 1 {
		t.Fatal("wrong key installation")
	}
	var profiles struct{ Managed []managedIdentity }
	qosCall(t, h, "GET", "credentials", scenarioToken, nil, 200, &profiles)
	if len(profiles.Managed) != 1 || profiles.Managed[0].Hostname != "worker1" || profiles.Managed[0].Distro != "debian" || profiles.Managed[0].Version != "12" || profiles.Managed[0].Arch != "amd64" || profiles.Managed[0].Fingerprint != ssh.FingerprintSHA256(host.PublicKey()) {
		t.Fatal("missing host identity")
	}
	var devices []asset
	scenarioCall(t, h, "GET", "devices", nil, &devices)
	if len(devices) != 1 || devices[0].ID != 1 || devices[0].Driver != managed || devices[0].Snapshot == nil ||
		devices[0].Snapshot.BeforeJoin || len(devices[0].Snapshot.Neighbors) != 1 || len(devices[0].Snapshot.Interfaces) != 1 {
		t.Fatal("missing initial scan or device identity")
	}
	if prepare {
		prepareNode()
		d := devices[0]
		if d.Plan == nil || len(d.Plan.Connections) != 1 || d.Plan.Connections[0].Remote != "planned-leaf" || d.Snapshot.Neighbors[0].Remote != "leaf1" {
			t.Fatal("plan and observations mixed during join")
		}
		d.Plan.Connections = d.Snapshot.Neighbors
		change := planEdit{Revision: &d.Revision, Plan: d.Plan}
		// prepareNode rescanned after the original read, invalidating even a confirmed edit.
		change.ConfirmPort = "enp1s0f0"
		qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, change, 409, nil)
		var latest []asset
		scenarioCall(t, h, "GET", "devices", nil, &latest)
		change.Revision = &latest[0].Revision
		change.ConfirmPort = ""
		qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, change, 409, nil)
		change.ConfirmPort = "enp1s0f0"
		qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, change, 204, nil)
		qosCall(t, h, "PUT", "devices/1/plan", scenarioToken, change, 409, nil)
		scenarioCall(t, h, "GET", "devices", nil, &devices)
		if devices[0].Plan.Connections[0].Remote != "leaf1" || devices[0].Snapshot.Neighbors[0].Remote != "leaf1" {
			t.Fatal("correction did not persist")
		}
		qosCall(t, h, "POST", "join-scripts", scenarioToken, []nodeSpec{{Name: "node-1", Target: addr}}, 409, nil)
	}
	scenarioCall(t, h, "POST", "devices/1/scan", nil, nil)
	scenarioCall(t, h, "DELETE", "devices/1", nil, nil)
	var count int
	if err := i.db.QueryRow("SELECT (SELECT count(*) FROM node_installs)+(SELECT count(*) FROM join_reports)+(SELECT count(*) FROM node_plans)").Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned node data", err)
	}
	batch := filepath.Join(home, "batch.json")
	if err = os.WriteFile(batch, []byte(`[{"Name":"node-2","Target":"node-2"},{"Name":"node-3","Target":"node-3"}]`), 0600); err != nil {
		t.Fatal(err)
	}
	if err = issue("-file", batch); err != nil {
		t.Fatal(err)
	}
	z, err := zip.OpenReader(filepath.Join(home, "goroce-nodes.zip"))
	if err != nil {
		t.Fatal(err)
	}
	defer z.Close()
	if len(z.File) != 2 || z.File[0].Name != "node-2.sh" || z.File[1].Name != "node-3.sh" {
		t.Fatal("bad archive")
	}
	scenarioCall(t, h, "DELETE", "join-scripts/node-2", nil, nil)
	var pending struct{ Items []nodeSpec }
	scenarioCall(t, h, "GET", "join-scripts", nil, &pending)
	if len(pending.Items) != 1 || pending.Items[0].Name != "node-3" {
		t.Fatal(pending)
	}
}

func TestInviteHelper(t *testing.T) {
	if os.Getenv("GOROCE_INVITE_HELPER") != "1" {
		return
	}
	if err := runCLI(flag.Args()); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialLifecycle(t *testing.T) {
	i, h := testController(t)
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"devices", "scan"}}, 201, &token)
	qosCall(t, h, "GET", "credentials", token.Token, nil, 403, nil)
	c := credentialInput{Name: "rack", User: "collector", Kind: "password", Secret: "test-unique-password"}
	a := deviceInput{Name: "leaf1", Driver: "sonic-ssh", Target: "leaf1", Credential: &c}
	qosCall(t, h, "POST", "devices", token.Token, a, 403, nil)
	qosCall(t, h, "POST", "devices/test", token.Token, a, 403, nil)
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, nil)
	a.Credential = nil
	a.CredentialID = 1
	a.Name, a.Target = "leaf2", "leaf2"
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, nil)
	qosCall(t, h, "PUT", "devices/2", token.Token, deviceInput{Name: "leaf2", Target: "x", Driver: "sonic-ssh"}, 403, nil)
	qosCall(t, h, "DELETE", "credentials/1", scenarioToken, nil, 409, nil)
	var listed struct{ Items []credentialInfo }
	qosCall(t, h, "GET", "credentials", scenarioToken, nil, 200, &listed)
	if len(listed.Items) != 1 || listed.Items[0].Uses != 2 {
		t.Fatal(listed)
	}
	var b []byte
	if err := i.db.QueryRow("SELECT encrypted FROM ssh_credentials").Scan(&b); err != nil || bytes.Contains(b, []byte(c.Secret)) {
		t.Fatal("secret in database")
	}
	for _, endpoint := range []string{"devices", "credentials", "operations"} {
		var out json.RawMessage
		qosCall(t, h, "GET", endpoint, scenarioToken, nil, 200, &out)
		if bytes.Contains(out, []byte(c.Secret)) {
			t.Fatal("secret in " + endpoint)
		}
	}
	c.Secret = "rotated"
	qosCall(t, h, "PUT", "credentials/1", scenarioToken, c, 200, nil)
	got, err := i.readCredential(i.db, 1)
	if err != nil || got != c {
		t.Fatal("rotation failed")
	}
	if _, err = i.db.Exec("UPDATE ssh_credentials SET username='changed'"); err != nil {
		t.Fatal(err)
	}
	if _, err = i.readCredential(i.db, 1); err == nil {
		t.Fatal("unverified metadata")
	}
	for _, id := range []string{"1", "2"} {
		qosCall(t, h, "DELETE", "devices/"+id, scenarioToken, nil, 204, nil)
	}
	qosCall(t, h, "DELETE", "credentials/1", scenarioToken, nil, 204, nil)
}

func TestDirectSSH(t *testing.T) {
	i, h := testController(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	addr := nodeSSH(t, host, i.signer.PublicKey(), false)
	known := filepath.Join(t.TempDir(), "known_hosts")
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", known)
	a := deviceInput{Name: "node-test", Driver: "linux-inventory", Target: addr, Credential: &credentialInput{Name: "test", Kind: "controller", User: "collector"}}
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 400, nil)
	writeHost := func(pub ssh.PublicKey) {
		if err := os.WriteFile(known, []byte(knownhosts.Line([]string{addr}, pub)+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeHost(i.signer.PublicKey())
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 502, nil)
	writeHost(host.PublicKey())
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 200, nil)
	var n int
	if err := i.db.QueryRow("SELECT (SELECT count(*) FROM devices)+(SELECT count(*) FROM ssh_credentials)").Scan(&n); err != nil || n > 0 {
		t.Fatal("connection test persisted data")
	}
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, nil)
	qosCall(t, h, "POST", "devices/1/scan", scenarioToken, nil, 200, nil)
	a.Credential.Name = "duplicate-test"
	qosCall(t, h, "POST", "devices", scenarioToken, a, 409, nil)
	if err := i.db.QueryRow("SELECT count(*) FROM ssh_credentials").Scan(&n); err != nil || n != 1 {
		t.Fatal("orphaned credential")
	}
}
