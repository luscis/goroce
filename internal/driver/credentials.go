package driver

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

var ErrHostTrust = errors.New("SSH 主机密钥未受信任，请核对 known_hosts")
var ErrSSHSecret = errors.New("请提供有效的密码或无口令 SSH 私钥")

func SSHAuth(kind, secret string) (ssh.AuthMethod, error) {
	switch kind {
	case "password":
		if secret != "" {
			return ssh.Password(secret), nil
		}
	case "key":
		signer, err := ssh.ParsePrivateKey([]byte(secret))
		if err == nil {
			return ssh.PublicKeys(signer), nil
		}
	}
	return nil, ErrSSHSecret
}

// Direct connections never consult an agent or silently accept an unknown host.
func WithSSH(mode, address, user string, auth ssh.AuthMethod) (Driver, error) {
	file := os.Getenv("GOROCE_SSH_KNOWN_HOSTS")
	if file == "" && mode == "fakenos" {
		file = os.Getenv("GOROCE_FAKENOS_KNOWN_HOSTS")
	}
	if file == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, ErrHostTrust
		}
		file = filepath.Join(home, ".ssh", "known_hosts")
	}
	check, err := knownhosts.New(file)
	if err != nil {
		return nil, ErrHostTrust
	}
	config := &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{auth}, HostKeyCallback: func(host string, remote net.Addr, key ssh.PublicKey) error {
		if check(host, remote, key) != nil {
			return ErrHostTrust
		}
		return nil
	}}
	switch mode {
	case "fakenos":
		return fakeNOS{address, config}, nil
	case "sonic-ssh", "linux-inventory", "linux-ssh":
		return device{mode, address, func(ctx context.Context, _, command string) ([]byte, error) {
			return runCommand(ctx, address, config, command)
		}}, nil
	default:
		return nil, errors.New("unsupported SSH driver")
	}
}
