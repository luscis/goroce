package driver

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// The fixture accepts exactly one TCP connection, one channel and one exec.
// Execute only the fixed collector after replacing its sysfs root.
func TestManagedDiagnosticStream(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	host, _ := ssh.NewSignerFromKey(key)
	cfg := &ssh.ServerConfig{NoClientAuth: true}
	cfg.AddHostKey(host)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	root := t.TempDir()
	done := make(chan error, 1)
	serve := func() error {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(5 * time.Second))
		_, channels, requests, err := ssh.NewServerConn(conn, cfg)
		if err != nil {
			return err
		}
		go ssh.DiscardRequests(requests)
		channel := <-channels
		if channel == nil || channel.ChannelType() != "session" {
			return fmt.Errorf("expected one session")
		}
		ch, reqs, err := channel.Accept()
		if err != nil {
			return err
		}
		defer ch.Close()
		req := <-reqs
		var payload struct{ Command string }
		command := samplingCommand("linux-managed")
		if req == nil || req.Type != "exec" || ssh.Unmarshal(req.Payload, &payload) != nil || payload.Command != command {
			return fmt.Errorf("unexpected collector")
		}
		req.Reply(true, nil)
		command = strings.ReplaceAll(command, "/sys/class/net", root)
		cmd := exec.Command("sh", "-c", command)
		cmd.Stdin, cmd.Stdout = ch, ch
		return cmd.Run()
	}
	go func() { done <- serve() }()
	d := Managed("test", listener.Addr().String(), "collector", host.PublicKey(), host, true)
	read, err := OpenInterfaceSampler(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 3; n++ {
		s, err := read()
		if err != nil || s.Interfaces == nil || s.Target != "test" {
			t.Fatal(s, err)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("collector still running after cancel")
	}
}

func TestDiagnosticCommandFrames(t *testing.T) {
	for _, mode := range []string{"linux-ssh", "sonic-ssh"} {
		t.Run(mode, func(t *testing.T) {
			script := `python3() { return 1; }
goroce() { echo probe-result; }
show() { echo counters-result; }
` + samplingCommand(mode)
			cmd := exec.Command("sh", "-c", script)
			cmd.Stdin = strings.NewReader("sample\nprobe\n")
			if mode == "sonic-ssh" {
				cmd.Stdin = strings.NewReader("sample\nsample\n")
			}
			data, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			reader := bufio.NewReader(bytes.NewReader(data))
			for n := 0; n < 2; n++ {
				frame, err := readSample(reader)
				if mode == "linux-ssh" && n == 0 {
					if err == nil {
						t.Fatal("collector failure went unnoticed")
					}
					continue
				}
				want := "counters-result"
				if mode == "linux-ssh" {
					want = "probe-result"
				}
				if err != nil || strings.TrimSpace(string(frame)) != want {
					t.Fatal(string(frame), err)
				}
			}
		})
	}
}
