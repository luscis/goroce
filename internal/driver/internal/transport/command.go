package transport

import (
	"context"
	"fmt"
	"io"
	"net"
	"os/exec"

	"golang.org/x/crypto/ssh"
)

// Shell executes fixed collector commands over an SSH alias or a bound host.
type Shell struct {
	openSSH       OpenSSH
	publicKeyOnly bool
	telnet        *telnetLogin
	Target        string
	Address       string
	Config        *ssh.ClientConfig
	Run           func(context.Context, string, string) ([]byte, error)
}

func NewShell(target, address string, config *ssh.ClientConfig) Shell {
	return OpenSSH{}.NewShell(target, address, config, false)
}

func NewSwitchShell(target, address string, config SwitchConfig) Shell {
	if config.telnet == nil {
		return config.OpenSSH.NewShell(target, address, config.SSH, true)
	}
	s := Shell{Target: target, Address: address, telnet: config.telnet}
	s.Run = func(ctx context.Context, _ string, command string) ([]byte, error) {
		ctx, cancel := context.WithCancel(ctx)
		defer cancel()
		run, err := s.OpenSampler(ctx, command)
		if err != nil {
			return nil, err
		}
		return run()
	}
	return s
}

func (s Shell) Protocol() string {
	if s.telnet != nil {
		return "telnet"
	}
	return "ssh"
}

func (o OpenSSH) NewShell(target, address string, config *ssh.ClientConfig, publicKeyOnly bool) Shell {
	s := Shell{openSSH: o, Target: target, Address: address, Config: config, publicKeyOnly: publicKeyOnly}
	s.Run = func(ctx context.Context, host, command string) ([]byte, error) {
		if config != nil {
			return runCommand(ctx, address, config, command, nil)
		}
		args := append(o.sshArgs("-T", publicKeyOnly), host, command)
		cmd := exec.CommandContext(ctx, "ssh", args...)
		cmd.Stderr = o.Stderr
		return cmd.Output()
	}
	return s
}

// RunInput streams a payload only to an authenticated, bound SSH endpoint.
func (s Shell) RunInput(ctx context.Context, command string, input io.Reader) ([]byte, error) {
	if s.Config == nil {
		return nil, fmt.Errorf("file transfer requires a bound SSH identity")
	}
	return runCommand(ctx, s.Address, s.Config, command, input)
}

func runCommand(ctx context.Context, address string, config *ssh.ClientConfig, command string, input io.Reader) ([]byte, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", address)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	c, ch, req, err := ssh.NewClientConn(conn, address, config)
	if err != nil {
		return nil, err
	}
	client := ssh.NewClient(c, ch, req)
	defer client.Close()
	session, err := client.NewSession()
	if err != nil {
		return nil, err
	}
	defer session.Close()
	session.Stdin = input
	stdout, err := session.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = session.Start(command); err != nil {
		return nil, err
	}
	const limit = 8 << 20
	b, err := io.ReadAll(io.LimitReader(stdout, limit+1))
	if err != nil {
		return nil, err
	}
	if len(b) > limit {
		return nil, fmt.Errorf("SSH output exceeds 8 MiB")
	}
	return b, session.Wait()
}
