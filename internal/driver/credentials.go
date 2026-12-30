package driver

import (
	"errors"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/onyx"
	"golang.org/x/crypto/ssh"
)

type HostKeyError = transport.HostKeyError

var ErrHostTrust = transport.ErrHostTrust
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
func WithSSH(mode, address, user string, auth ...ssh.AuthMethod) (Driver, error) {
	config, err := transport.ClientConfig(mode, user, auth...)
	if err != nil {
		return nil, err
	}
	return newDriver(mode, address, transport.SwitchConfig{SSH: config})
}

func OnyxPassword(password string) ssh.AuthMethod { return onyx.OnyxPassword(password) }
