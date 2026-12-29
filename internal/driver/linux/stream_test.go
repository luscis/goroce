package linux

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"fmt"
	"net"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"golang.org/x/crypto/ssh"
)

// The fixture accepts exactly one TCP connection, one channel and one exec.
// Execute only the fixed collector after replacing its sysfs root.
func TestManagedDiagnosticStream(t *testing.T) {
	t.Run("single", func(t *testing.T) { testDiagnosticStream(t, false) })
	t.Run("batch", func(t *testing.T) { testDiagnosticStream(t, true) })
}

func testDiagnosticStream(t *testing.T, batch bool) {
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
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	root := t.TempDir()
	done := make(chan error, 1)
	serve := func() error {
		conn, err := listener.Accept()
		if err != nil {
			return err
		}
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(9 * time.Second))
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
		command := transport.SamplingCommand(sampleCommand())
		if batch {
			command = batchCommand()
		}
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
	if batch {
		read, err := d.(device).OpenDiagnosticBatch(ctx)
		if err != nil {
			t.Fatal(err)
		}
		initial, err := read()
		if err != nil || len(initial) != 1 {
			t.Fatal(initial, err)
		}
		prev := initial[0].Time
		rows, err := read()
		if err != nil || len(rows) != 3 {
			t.Fatal(rows, err)
		}
		for _, row := range rows {
			delta := row.Time.Sub(prev)
			if row.Interfaces == nil || row.Target != "test" || delta < 500*time.Millisecond || delta > 1500*time.Millisecond {
				t.Fatalf("invalid batch sample: %+v after %v", row, delta)
			}
			prev = row.Time
		}
	} else {
		read, err := d.(device).OpenInterfaceSampler(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; n < 3; n++ {
			s, err := read()
			if err != nil || s.Interfaces == nil || s.Target != "test" {
				t.Fatal(s, err)
			}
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
