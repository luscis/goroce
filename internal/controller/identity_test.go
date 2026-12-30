package controller

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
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
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/node"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func testNodeBinaries() map[string]nodeBinary {
	fixture := []byte(`#!/bin/sh
case "$1" in
version) echo 'GoRoCE test' ;;
join) [ "$2" = "--local-only" ] && [ "$3" = "--install-service" ] || exit 1; echo 'Join diagnostics ran' ;;
*) exit 1 ;;
esac
`)
	return map[string]nodeBinary{"amd64": {fixture, fmt.Sprintf("%x", sha256.Sum256(fixture))}}
}

func testController(t *testing.T) (inventory, http.Handler) {
	t.Helper()
	return testControllerWithHTTPS(t, nil, "")
}

func testControllerWithHTTPS(t *testing.T, https *http.Server, addr string) (inventory, http.Handler) {
	t.Helper()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	path := filepath.Join(t.TempDir(), "control.controller-key")
	i := inventory{db: db, open: driver.Open, bins: testNodeBinaries()}
	srv, i, err := i.startJoin(addr, path, https)
	if err != nil {
		t.Fatal(err)
	}

	if srv != nil {
		t.Cleanup(func() { srv.Close() })
	}
	if https != nil && (addr == "" || addr == https.Addr) && srv != nil {
		t.Fatal("unexpected extra registration listener")
	}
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
func nodeSSH(t *testing.T, host ssh.Signer, controller ssh.PublicKey, installed bool, additional ...ssh.Signer) string {
	t.Helper()
	return nodeSSHWithInstall(t, host, controller, installed, nil, additional...)
}

func nodeSSHWithInstall(t *testing.T, host ssh.Signer, controller ssh.PublicKey, installed bool, handle func(ssh.Channel, string), additional ...ssh.Signer) string {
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
	for _, key := range additional {
		config.AddHostKey(key)
	}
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
							(handle == nil && installed && cmd.Command != `"$HOME/.local/bin/goroce" collect`) ||
							(handle == nil && !installed && !strings.HasPrefix(cmd.Command, "python3 -c ")) {
							r.Reply(false, nil)
							continue
						}
						r.Reply(true, nil)
						if handle != nil {
							handle(stream, cmd.Command)
						} else {
							fmt.Fprint(stream, `{"Interfaces":[{"Name":"enp1s0f0","State":"up","RDMA":{"Device":"mlx5_0","Port":"1"}}],"LLDP":"lldpcli","Neighbors":[{"Local":"enp1s0f0","Remote":"leaf1","Port":"Eth1/1"}]}`)
						}
						stream.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
						return
					}
				}
			}()
		}
	}()
	return l.Addr().String()
}

func TestManagedSSHMultipleHostKeys(t *testing.T) {
	i, _ := testController(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	alt, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	other, _ := ssh.NewSignerFromKey(alt)
	addr := nodeSSH(t, host, i.signer.PublicKey(), true, other)
	scan := func(pinned ssh.PublicKey) error {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, err := driver.Managed(addr, addr, "collector", pinned, i.signer, true).Snapshot(ctx)
		return err
	}
	if err := scan(host.PublicKey()); err != nil {
		t.Fatal(err)
	}
	if err := scan(i.signer.PublicKey()); err == nil {
		t.Fatal("accepted a different Ed25519 host key")
	}
}

func TestLegacyManaged(t *testing.T) {
	i, h := testController(t)
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	addr := nodeSSH(t, host, i.signer.PublicKey(), false)
	if _, err := i.db.Exec("INSERT INTO devices(name,driver,target,access_method) VALUES('worker','linux-ssh',?,'join')", addr); err != nil {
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
	for _, tc := range []struct {
		name            string
		prepare, shared bool
		existing        string
		args            []string
	}{
		{name: "direct"},
		{name: "enrolled", prepare: true},
		{name: "sharedHTTPS", prepare: true, shared: true},
		{name: "noPTY", args: []string{"--no-pty"}},
		{name: "preserveExisting", existing: "restrict"},
	} {
		t.Run(tc.name, func(t *testing.T) { testScriptOnboarding(t, tc.prepare, tc.shared, tc.existing, tc.args) })
	}
}

func testScriptOnboarding(t *testing.T, prepare, shared bool, existing string, args []string) {
	var i inventory
	var h http.Handler
	if shared {
		i, h = sharedController(t)
	} else {
		i, h = testController(t)
	}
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
		} else if !bytes.Contains(out, []byte("python3 ./")) || !bytes.Contains(out, []byte("single use")) {
			t.Fatal("missing English Join instructions")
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
		if err := Enroll(flag.NewFlagSet("enroll", flag.ContinueOnError), []string{"-port", strconv.Itoa(web.Listener.Addr().(*net.TCPAddr).Port), "-token-file", secret, "-file", manifest, "-scan"}); err != nil {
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
		if len(list) != 1 || list[0].Driver != "linux-ssh" || list[0].AccessMethod != accessJoin || list[0].ConnectionStatus != "pending" || list[0].ID != 1 || list[0].Snapshot != nil || list[0].Plan == nil || len(list[0].Plan.Connections) != 1 {
			t.Fatal("unexpected initial inventory", list)
		}
		qosCall(t, h, "POST", "devices/1/scan", scenarioToken, nil, 409, nil)
		if err := issue("-file", manifest); err != nil {
			t.Fatal(err)
		}
	} else if err := issue("-name", "node-1", "-target", addr); err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(home, "node-1.py")
	contents, err := os.ReadFile(script)
	if err != nil || bytes.Contains(contents, []byte(scenarioToken)) || bytes.Contains(contents, []byte("planned-leaf")) {
		t.Fatal("missing or unsafe script")
	}
	// Simulate the target OS only. Exercise the issued script, pinned HTTPS,
	// download, checksum, local install, and SSH callback on any test host.
	simulateLinux := strings.NewReplacer(
		`pathlib.Path("/etc/os-release").read_text()`, `"ID=debian\nVERSION_ID=12"`,
		`os.uname().machine`, `"x86_64"`, `os.uname().nodename`, `"worker1"`, `sys.platform`, `"linux"`,
	)
	linux := simulateLinux.Replace(string(contents))
	run := func(body string, args ...string) (string, error) {
		if err := os.WriteFile(script, []byte(body), 0700); err != nil {
			t.Fatal(err)
		}
		cmd := exec.Command("python3", append([]string{script, path}, args...)...)
		cmd.Env = append(os.Environ(), "HOME="+home)
		msg, err := cmd.CombinedOutput()
		return string(msg), err
	}
	dst := filepath.Join(home, ".local", "bin", "goroce")
	if shared {
		// Expose the Python 3.6 ssl API without changing the SSL module used
		// internally by Python's HTTPSConnection. Keep the real TLS handshake.
		linux = strings.Replace(linux, "ctx = ssl.create_default_context()", `import types
ssl = types.SimpleNamespace(**{k: v for k, v in vars(ssl).items() if k not in ("TLSVersion", "HAS_TLSv1_3")})
ctx = ssl.create_default_context()`, 1)
		unsupported := strings.Replace(linux, "ctx = ssl.create_default_context()", "ssl.HAS_TLSv1_3 = False\nctx = ssl.create_default_context()", 1)
		if out, err := run(unsupported); err == nil || !strings.Contains(out, "Join requires TLS 1.3") || strings.Contains(out, "Traceback") {
			t.Fatalf("expected incompatible SSL diagnostic: %v %s", err, out)
		}
		// A legacy client that only negotiated TLS 1.2 must stop before
		// sending even the preflight request with the invitation.
		legacy := strings.Replace(linux, "binding = call(\"/check\")", `ssl.SSLSocket.version = lambda self: "TLSv1.2"
def unexpected_request(*args, **kwargs):
    raise AssertionError("sent invitation over TLS 1.2")
http.client.HTTPSConnection.request = unexpected_request
binding = call("/check")`, 1)
		if out, err := run(legacy); err == nil || !strings.Contains(out, "Join requires TLS 1.3") {
			t.Fatalf("missing TLS 1.3 check: %v %s", err, out)
		}
	}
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
	keysPath := filepath.Join(home, ".ssh", "authorized_keys")
	pub := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(i.signer.PublicKey())))
	wantKeys := "\nrestrict,pty " + pub + " GoRoCE-controller\n"
	if slices.Contains(args, "--no-pty") {
		wantKeys = "\nrestrict " + pub + " GoRoCE-controller\n"
	}
	if existing != "" {
		wantKeys = existing + " " + pub + " provisioned-by-admin\n"
		if err := os.MkdirAll(filepath.Dir(keysPath), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(keysPath, []byte(wantKeys), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if out, err := run(linux, args...); err != nil || !strings.Contains(out, "Join diagnostics ran") || !strings.Contains(out, "Scan OK") {
		t.Fatalf("%v %s", err, out)
	}
	if info, err := os.Stat(dst); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("missing executable", err)
	}
	if b, err := os.ReadFile(dst); err != nil || !bytes.Equal(b, i.bins["amd64"].data) {
		t.Fatal("incorrect node binary")
	}
	if out, err := run(linux, "--install-lldpd"); err == nil || !strings.Contains(out, "~/.local/bin/goroce join --install-lldpd") || strings.Contains(out, "Join diagnostics ran") {
		t.Fatalf("expected a used invitation to direct the user to local setup: %v %s", err, out)
	}
	b, err := os.ReadFile(keysPath)
	if err != nil || string(b) != wantKeys {
		t.Fatal("wrong key installation")
	}
	var profiles struct{ Managed []managedIdentity }
	qosCall(t, h, "GET", "credentials", scenarioToken, nil, 200, &profiles)
	if len(profiles.Managed) != 1 || profiles.Managed[0].Hostname != "worker1" || profiles.Managed[0].Distro != "debian" || profiles.Managed[0].Version != "12" || profiles.Managed[0].Arch != "amd64" || profiles.Managed[0].Fingerprint != ssh.FingerprintSHA256(host.PublicKey()) {
		t.Fatal("missing host identity")
	}
	var devices []asset
	scenarioCall(t, h, "GET", "devices", nil, &devices)
	if len(devices) != 1 || devices[0].ID != 1 || devices[0].Driver != "linux-ssh" || devices[0].AccessMethod != accessJoin || devices[0].ConnectionStatus != "connected" || devices[0].Snapshot == nil ||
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
		qosCall(t, h, "POST", "join-scripts", scenarioToken, []nodeSpec{{ID: 2, Name: "node-1", Target: addr}}, 409, nil)
	}
	// Use the actual file produced by the Python installer and exercise both
	// the dedicated listener and the console's shared HTTPS listener.
	scanFile := filepath.Join(home, ".local", "share", "goroce", "scan.json")
	if info, err := os.Stat(scanFile); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("scan configuration must be private", err)
	}
	before, err := os.ReadFile(scanFile)
	var cfg invitation
	if err != nil || json.Unmarshal(before, &cfg) != nil || len(cfg.Token) != 43 || bytes.Contains(contents, []byte(cfg.Token)) || bytes.Contains(before, []byte(scenarioToken)) {
		t.Fatal("missing or reused scan credential")
	}
	revision := func() int64 {
		var rev int64
		if err := i.db.QueryRow("SELECT revision FROM devices WHERE id=1").Scan(&rev); err != nil {
			t.Fatal(err)
		}
		return rev
	}
	rev := revision()
	if err := node.NotifyJoinScan(home); err != nil || revision() != rev+1 {
		t.Fatal("notification did not refresh the device exactly once", err)
	}
	var audits int
	if err := i.db.QueryRow("SELECT count(*) FROM operations WHERE action='device.scan' AND actor='node' AND channel='node' AND status=204").Scan(&audits); err != nil || audits != 1 {
		t.Fatal("missing scan audit record", err)
	}
	scanRequest := func(path, body, token string, code int) {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/join/scan"+path, strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		i.joinHandler().ServeHTTP(w, r)
		if w.Code != code || bytes.Contains(w.Body.Bytes(), []byte("Interfaces")) {
			t.Fatal("unexpected scan response", w.Code)
		}
	}
	scanRequest("?id=2", "", cfg.Token, 400)
	scanRequest("", `{"ID":2}`, cfg.Token, 400)
	scanRequest("", "", strings.Repeat("z", 43), 401)
	i.reg.applyLock.Lock()
	err = node.NotifyJoinScan(home)
	i.reg.applyLock.Unlock()
	if err == nil || revision() != rev+1 {
		t.Fatal("scan during apply")
	}
	stale := sha256.Sum256([]byte(cfg.Token))
	var stamp string
	if err := i.db.QueryRow("SELECT json_extract(snapshot,'$.Time') FROM devices WHERE id=1").Scan(&stamp); err != nil {
		t.Fatal(err)
	}
	i.retryLLDP("1", stale[:], stamp)
	i.retryLLDP("1", stale[:], stamp)
	if revision() != rev+2 {
		t.Fatal("stale retry superseded a newer scan")
	}
	if _, err := i.db.Exec("UPDATE node_scans SET expires=unixepoch() WHERE id=1"); err != nil {
		t.Fatal(err)
	}
	scanRequest("", "", cfg.Token, 401)
	// A newly issued script upgrades the same node, even across OS releases.
	// Simulate a release change before starting the next download.
	updated := bytes.Replace(i.bins["amd64"].data, []byte("GoRoCE test"), []byte("GoRoCE next"), 1)
	i.bins["amd64"] = nodeBinary{updated, fmt.Sprintf("%x", sha256.Sum256(updated))}
	if err := issue("-name", "node-1", "-target", addr, "-out", "upgrade.py"); err != nil {
		t.Fatal(err)
	}
	next, err := os.ReadFile(filepath.Join(home, "upgrade.py"))
	if err != nil {
		t.Fatal(err)
	}
	upgrade := strings.Replace(simulateLinux.Replace(string(next)), "VERSION_ID=12", "VERSION_ID=13", 1)
	other, _, _ := ed25519.GenerateKey(rand.Reader)
	otherHost, _ := ssh.NewPublicKey(other)
	if err := os.WriteFile(path, ssh.MarshalAuthorizedKey(otherHost), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := run(upgrade); err == nil || !strings.Contains(out, "fingerprint does not match") || strings.Contains(out, "Join diagnostics ran") {
		t.Fatalf("unexpected host key mismatch result: %v %s", err, out)
	}
	if err := os.WriteFile(path, ssh.MarshalAuthorizedKey(host.PublicKey()), 0600); err != nil {
		t.Fatal(err)
	}
	wrongUser := strings.Replace(upgrade, "User=account.pw_name", "User='anotheruser_' + account.pw_name", 1)
	if out, err := run(wrongUser); err == nil || !strings.Contains(out, "original SSH collection user") {
		t.Fatalf("unexpected collection user mismatch result: %v %s", err, out)
	}
	if before, err := os.ReadFile(dst); err != nil || bytes.Equal(before, updated) {
		t.Fatal("failed preflight changed the node binary")
	}
	if out, err := run(upgrade, "--install-lldpd"); err != nil || !strings.Contains(out, "Upgraded 1 Scan OK") {
		t.Fatalf("upgrade failed: %v %s", err, out)
	}
	scanRequest("", "", cfg.Token, 401)
	if err := node.NotifyJoinScan(home); err != nil {
		t.Fatal("upgraded node cannot request scan", err)
	}
	if after, err := os.ReadFile(dst); err != nil || !bytes.Equal(after, updated) {
		t.Fatal("upgrade did not install the new binary")
	}
	if keys, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys")); err != nil || !bytes.Equal(keys, b) {
		t.Fatal("upgrade changed SSH authorization")
	}
	if _, err := run(upgrade); err == nil {
		t.Fatal("upgrade invitation reused")
	}
	var version, digest string
	if err := i.db.QueryRow("SELECT version,sha256 FROM node_installs WHERE id=1").Scan(&version, &digest); err != nil || version != "13" || digest != i.bins["amd64"].digest {
		t.Fatal("incorrect upgrade record", err)
	}
	scenarioCall(t, h, "GET", "devices", nil, &devices)
	if len(devices) != 1 || devices[0].ID != 1 || devices[0].Driver != "linux-ssh" || devices[0].AccessMethod != accessJoin || (prepare && (devices[0].Plan == nil || len(devices[0].Plan.Connections) != 1 || devices[0].Plan.Connections[0].Remote != "leaf1")) {
		t.Fatal("upgrade changed the enrolled device or plan")
	}
	scenarioCall(t, h, "POST", "devices/1/scan", nil, nil)
	scenarioCall(t, h, "DELETE", "devices/1", nil, nil)
	if err := node.NotifyJoinScan(home); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatal("deleted node could still request scans", err)
	}
	var count int
	if err := i.db.QueryRow("SELECT (SELECT count(*) FROM node_scans)+(SELECT count(*) FROM node_installs)+(SELECT count(*) FROM join_reports)+(SELECT count(*) FROM node_plans)").Scan(&count); err != nil || count != 0 {
		t.Fatal("orphaned node data", err)
	}
	// The management target is deliberately an IP, different from the
	// reported hostname. A nonstandard default label should only warn.
	if prepare {
		scenarioCall(t, h, "POST", "devices", deviceInput{Driver: "linux-ssh", AccessMethod: accessJoin, Target: addr}, nil)
	}
	if err := issue("-target", addr); err != nil {
		t.Fatal(err)
	}
	auto, err := os.ReadFile(filepath.Join(home, "join.py"))
	if err != nil {
		t.Fatal(err)
	}
	if out, err := run(simulateLinux.Replace(string(auto))); err != nil || !strings.Contains(out, "WARNING: Device label") || !strings.Contains(out, "Scan OK") {
		t.Fatalf("default label: %v %s", err, out)
	}
	devices = nil
	scenarioCall(t, h, "GET", "devices", nil, &devices)
	if len(devices) != 1 || devices[0].Name != "worker1" || devices[0].Hostname != "worker1" || devices[0].LabelWarning == "" {
		t.Fatal("missing hostname default or warning", devices)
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
	if len(z.File) != 2 || z.File[0].Name != "node-2.py" || z.File[1].Name != "node-3.py" {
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
	if err := Invite(flag.NewFlagSet("invite", flag.ContinueOnError), flag.Args()[1:]); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialLifecycle(t *testing.T) {
	i, h := testController(t)
	var token accessKey
	qosCall(t, h, "POST", "tokens", scenarioToken, map[string]any{"Name": "reader", "Days": 1, "Permissions": []string{"devices", "scan"}}, 201, &token)
	qosCall(t, h, "GET", "credentials", token.Token, nil, 403, nil)
	c := credentialInput{Name: "rack", User: "collector", Kind: "password", Secret: "test-unique-password"}
	a := deviceInput{Name: "leaf-a1", Driver: "sonic-ssh", Target: "leaf1", Credential: &c}
	qosCall(t, h, "POST", "devices", token.Token, a, 403, nil)
	qosCall(t, h, "POST", "devices/test", token.Token, a, 403, nil)
	qosCall(t, h, "POST", "devices", scenarioToken, a, 400, nil)
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 400, nil)
	qosCall(t, h, "POST", "credentials", scenarioToken, c, 201, nil)
	a.Credential = nil
	a.CredentialID = 1
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, nil)
	qosCall(t, h, "PUT", "devices/1", scenarioToken, deviceInput{Name: a.Name, Target: a.Target, Driver: a.Driver, Credential: &c}, 400, nil)
	a.Name, a.Target = "leaf-a2", "leaf2"
	qosCall(t, h, "POST", "devices", scenarioToken, a, 200, nil)
	qosCall(t, h, "PUT", "devices/2", token.Token, deviceInput{Name: "leaf-a2", Target: "x", Driver: "sonic-ssh"}, 403, nil)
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
	a := deviceInput{Name: "node-15-3", Driver: "linux-ssh", Target: addr, Credential: &credentialInput{Name: "test", Kind: "controller", User: "collector"}}
	qosCall(t, h, "POST", "devices/test", scenarioToken, a, 502, nil)
	if _, err := os.Stat(known); !os.IsNotExist(err) {
		t.Fatal("testing an unknown host must not trust it automatically")
	}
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
