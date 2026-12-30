package transport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"time"

	"golang.org/x/crypto/ssh"
)

// A terminal owns a dedicated connection. Never attach users to a sampler.
type Terminal interface {
	io.ReadWriteCloser
	Resize(cols, rows int) error
}

type sshTerminal struct {
	io.Reader
	io.Writer
	io.Closer
	session *ssh.Session
}

func (t *sshTerminal) Resize(cols, rows int) error {
	return t.session.WindowChange(rows, cols)
}

var (
	ErrTerminalPTY   = errors.New("SSH PTY request failed")
	ErrTerminalShell = errors.New("SSH shell request failed")
)

func SSHConsole(ctx context.Context, addr string, config *ssh.ClientConfig, cols, rows int) (Terminal, error) {
	setup, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	conn, session, err := openSession(setup, addr, config)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	in, err := session.StdinPipe()
	if err != nil {
		conn.Close()
		return nil, err
	}
	out, err := session.StdoutPipe()
	if err == nil {
		if err = session.RequestPty("xterm-256color", rows, cols, ssh.TerminalModes{}); err != nil {
			err = errors.Join(ErrTerminalPTY, err)
		}
	}
	if err == nil {
		if err = session.Shell(); err != nil {
			err = errors.Join(ErrTerminalShell, err)
		}
	}
	if err == nil {
		err = conn.SetDeadline(time.Time{})
	}
	if err != nil {
		conn.Close()
		return nil, err
	}
	return &sshTerminal{out, in, conn, session}, nil
}

type telnetTerminal struct {
	*Telnet
	afterCR bool
}

func TelnetConsole(ctx context.Context, addr string) (Terminal, error) {
	t, err := DialTelnet(ctx, addr)
	if err != nil {
		return nil, err
	}
	return &telnetTerminal{Telnet: t}, nil
}

// The Telnet negotiator declines NAWS. Do not send unsolicited subnegotiation.
func (*telnetTerminal) Resize(cols, rows int) error { return nil }

func (t *telnetTerminal) Write(p []byte) (int, error) {
	var data bytes.Buffer
	for _, b := range p {
		cr := t.afterCR
		t.afterCR = b == '\r'
		switch {
		case cr && b == '\n':
			continue
		case b == '\r' || b == '\n':
			data.WriteByte('\n')
		default:
			data.WriteByte(b)
		}
	}
	if data.Len() != 0 {
		if err := t.SetWriteDeadline(time.Now().Add(10 * time.Second)); err != nil {
			return 0, err
		}
		_, err := t.Telnet.Write(data.Bytes())
		t.SetWriteDeadline(time.Time{})
		if err != nil {
			return 0, err
		}
	}
	return len(p), nil
}
