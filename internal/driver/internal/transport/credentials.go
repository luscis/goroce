package transport

import (
	"errors"
	"net"
	"os"
	"path/filepath"

	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

var ErrHostTrust = errors.New("SSH 主机密钥未受信任，请核对 known_hosts")

// Direct connections never consult an agent or silently accept an unknown host.
func ClientConfig(mode, user string, auth ...ssh.AuthMethod) (*ssh.ClientConfig, error) {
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
	config := &ssh.ClientConfig{User: user, Auth: auth, HostKeyCallback: func(host string, remote net.Addr, key ssh.PublicKey) error {
		if check(host, remote, key) != nil {
			return ErrHostTrust
		}
		return nil
	}}
	return config, nil
}
