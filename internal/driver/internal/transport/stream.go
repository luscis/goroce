package transport

import (
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"time"

	"golang.org/x/crypto/ssh"
)

// An empty command requests an interactive switch terminal.
func SSHStream(ctx context.Context, address string, config *ssh.ClientConfig, command string) (net.Conn, io.Writer, io.Reader, error) {
	conn, session, err := openSession(ctx, address, config)
	if err != nil {
		return nil, nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	in, err := session.StdinPipe()
	if err != nil {
		conn.Close()
		return nil, nil, nil, err
	}
	out, err := session.StdoutPipe()
	if err != nil {
		conn.Close()
		return nil, nil, nil, err
	}
	if command != "" {
		err = session.Start(command)
	} else if err = session.RequestPty("vt100", 48, 256, ssh.TerminalModes{}); err == nil {
		err = session.Shell()
	}
	if err != nil {
		conn.Close()
		return nil, nil, nil, err
	}
	return conn, in, out, nil
}

func openSession(ctx context.Context, address string, config *ssh.ClientConfig) (net.Conn, *ssh.Session, error) {
	conn, err := new(net.Dialer).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, nil, err
	}
	ready := false
	defer func() {
		if !ready {
			conn.Close()
		}
	}()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	conn.SetDeadline(deadline)
	c, ch, req, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		return nil, nil, err
	}
	client := ssh.NewClient(c, ch, req)

	session, err := client.NewSession()
	if err != nil {
		return nil, nil, err
	}

	go keepSSHAlive(client)
	ready = true
	return conn, session, nil
}

// OpenSSH options are scoped to a single driver. Only the local inspect
// command collects ssh diagnostics, never the controller or its API.
type OpenSSH struct {
	KnownHosts string
	Stderr     io.Writer
}

func (o OpenSSH) aliasStream(ctx context.Context, target, command string, publicKeyOnly bool) (io.Writer, io.Reader, func(), error) {
	tty := "-T"
	if command == "" {
		tty = "-tt"
	}
	args := o.sshArgs(tty, publicKeyOnly)
	args = append(args, "-oServerAliveInterval=30", "-oServerAliveCountMax=1", target)
	if command != "" {
		args = append(args, command)
	}
	cmd := exec.CommandContext(ctx, "ssh", args...)
	cmd.Stderr = o.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, nil, nil, err
	}
	return in, out, func() { in.Close(); cmd.Process.Kill(); cmd.Wait() }, nil
}

// A negative reply still proves that the peer is alive.
func keepSSHAlive(client *ssh.Client) {
	done := make(chan struct{})
	go func() { client.Wait(); close(done) }()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-done:
			return
		case <-tick.C:
			timeout := time.AfterFunc(10*time.Second, func() { client.Close() })
			_, _, err := client.SendRequest("keepalive@openssh.com", true, nil)
			timeout.Stop()
			if err != nil {
				client.Close()
				return
			}
		}
	}
}

func (o OpenSSH) sshArgs(tty string, publicKeyOnly bool) []string {
	args := []string{tty}
	if publicKeyOnly {
		args = append(args, "-oPreferredAuthentications=publickey")
	}
	if o.KnownHosts != "" {
		args = append(args, "-oUserKnownHostsFile="+strconv.Quote(o.KnownHosts),
			"-oGlobalKnownHostsFile=none", "-oUpdateHostKeys=no")
	}
	if config := os.Getenv("GOROCE_SSH_CONFIG"); config != "" {
		args = append(args, "-F", config)
	}
	args = append(args, "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oConnectTimeout=5", "-oClearAllForwardings=yes", "-oForwardAgent=no")
	return args
}
