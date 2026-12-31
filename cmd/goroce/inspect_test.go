package main

import (
	"bufio"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

func inspectSigner(t *testing.T) ssh.Signer {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return signer
}

func TestInspectSSHPassword(t *testing.T) {
	signer := inspectSigner(t)
	const secret = " fixture password "
	for _, tc := range []struct {
		name    string
		wantErr string
	}{
		{"password", ""},
		{"Onyx keyboard-interactive", ""},
		{"wrong password", "unable to authenticate"},
		{"unknown host", "key is unknown"},
		{"changed host", "key mismatch"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer l.Close()
			addr := l.Addr().String()
			known := filepath.Join(t.TempDir(), "known hosts")
			key := signer.PublicKey()
			if tc.name == "changed host" {
				key = inspectSigner(t).PublicKey()
			}
			entry := knownhosts.Line([]string{addr}, key) + "\n"
			if tc.name == "unknown host" {
				entry = ""
			}
			if err := os.WriteFile(known, []byte(entry), 0600); err != nil {
				t.Fatal(err)
			}
			var attempted atomic.Bool
			login := func(c ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
				attempted.Store(true)
				if c.User() != "reader" || string(password) != secret || tc.name == "wrong password" {
					return nil, errors.New("rejected")
				}
				return nil, nil
			}
			cfg := &ssh.ServerConfig{PasswordCallback: login}
			cfg.AddHostKey(signer)
			args := []string{"inspect", "-driver", driver.NvidiaSN2010, "-known-hosts", known}
			if tc.name == "Onyx keyboard-interactive" {
				args = append(args, "-target", "reader@"+addr)
				cfg.PasswordCallback = nil
				cfg.KeyboardInteractiveCallback = func(c ssh.ConnMetadata, challenge ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					a, err := challenge(c.User(), "", []string{"Password: "}, []bool{false})
					if err != nil || len(a) != 1 {
						return nil, errors.New("missing password")
					}
					return login(c, []byte(a[0]))
				}
			} else {
				args = append(args, "-ssh-user", "reader", "-target", addr)
			}
			t.Setenv("GOROCE_SSH_KNOWN_HOSTS", known+".wrong")
			t.Setenv("GOROCE_SSH_PASSWORD", secret)
			t.Setenv("GOROCE_SSH_USER", "other")
			go serveInspectSwitch(l, cfg)
			out, err := os.CreateTemp(t.TempDir(), "snapshot")
			if err != nil {
				t.Fatal(err)
			}
			defer out.Close()
			orig := os.Stdout
			os.Stdout = out
			defer func() { os.Stdout = orig }()
			err = runCLI(args)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) || strings.Contains(err.Error(), secret) {
					t.Fatalf("unexpected error %v", err)
				}
				if tc.name != "wrong password" && (attempted.Load() || !strings.Contains(err.Error(), ssh.FingerprintSHA256(signer.PublicKey()))) {
					t.Fatal("host key verification failed", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(out.Name())
			var got struct{ Snapshot driver.Snapshot }
			if err != nil || json.Unmarshal(raw, &got) != nil || strings.Contains(string(raw), secret) || got.Snapshot.ProductModel != "MSN2010-CB2F" || len(got.Snapshot.Interfaces) != 1 {
				t.Fatal("invalid inspect output", err)
			}
		})
	}
}

func serveInspectSwitch(l net.Listener, cfg *ssh.ServerConfig) {
	conn, err := l.Accept()
	if err != nil {
		return
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, channels, requests, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	next, ok := <-channels
	if !ok {
		return
	}
	ch, reqs, err := next.Accept()
	if err != nil {
		return
	}
	defer ch.Close()
	for req := range reqs {
		req.Reply(true, nil)
		if req.Type == "shell" {
			break
		}
	}
	fmt.Fprint(ch, "leaf# ")
	input := bufio.NewScanner(ch)
	for input.Scan() {
		reply := ""
		switch input.Text() {
		case "show inventory":
			reply = "CHASSIS MSN2010-CB2F TEST"
		case "show interfaces ethernet status":
			reply = "Eth1/1 Up 25G Auto"
		}
		fmt.Fprint(ch, reply, "\r\nleaf# ")
	}
}

func TestInspectOpenSSHError(t *testing.T) {
	dir := t.TempDir()
	known := filepath.Join(dir, "known hosts")
	if err := os.WriteFile(known, nil, 0600); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
for arg in "$@"; do
  case "$arg" in
    "reader@leaf") user=yes ;;
    "-oStrictHostKeyChecking=yes") strict=yes ;;
    "-oUserKnownHostsFile=\"$GOROCE_SSH_KNOWN_HOSTS\"") file=yes ;;
  esac
done
if [ "$user$strict$file" = yesyesyes ]; then
    echo "Host key verification failed." >&2
fi
exit 255
`
	if err := os.WriteFile(filepath.Join(dir, "ssh"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("GOROCE_SSH_USER", "reader")
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", known)
	t.Setenv("GOROCE_SSH_PASSWORD", "")
	os.Unsetenv("GOROCE_SSH_PASSWORD")
	for _, mode := range []string{driver.NvidiaSN2010, driver.LinuxSSH, "sonic-ssh"} {
		err := runCLI([]string{"inspect", "-driver", mode, "-target", "leaf"})
		if err == nil || !strings.Contains(err.Error(), "Host key verification failed.") {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestInspectSSHOptions(t *testing.T) {
	t.Setenv("GOROCE_SSH_USER", "")
	t.Setenv("GOROCE_SSH_PASSWORD", "fixture-secret")
	t.Setenv("GOROCE_SSH_KNOWN_HOSTS", filepath.Join(t.TempDir(), "missing"))
	for _, tc := range []struct {
		target  string
		options []string
		want    string
	}{
		{"host", nil, "requires a username"},
		{"alice@host", []string{"-ssh-user", "bob"}, "conflicting"},
		{"alice@host:0", nil, "host:port"},
		{"alice@host:65536", nil, "host:port"},
		{"alice@host", nil, "known_hosts"},
		{"alice@host", []string{"-ssh-password=fixture-secret"}, "without a value"},
		{"host", []string{"-protocol", "telnet", "-ssh-user", "alice"}, "require -protocol ssh"},
	} {
		args := append([]string{"inspect", "-driver", driver.NvidiaSN2010, "-target", tc.target}, tc.options...)
		err := runCLI(args)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "fixture-secret") {
			t.Errorf("%s: expected %q, got %v", tc.target, tc.want, err)
		}
	}
}

func TestSSHDiagnosticKeepsLastError(t *testing.T) {
	var d sshDiagnostic
	for _, chunk := range []string{strings.Repeat("a", 5000), "\x1b[31mPermission denied.\r\n"} {
		if n, err := d.Write([]byte(chunk)); n != len(chunk) || err != nil {
			t.Fatal(n, err)
		}
	}
	if len(d) > 4096 || strings.Contains(d.message(), "\x1b") || !strings.HasSuffix(d.message(), "Permission denied.") {
		t.Fatal("lost or unsafe SSH diagnostic")
	}
}
