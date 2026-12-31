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

// SSHAuth selects the same authentication order for inspect, collection and
// interactive consoles. Only Onyx accepts the restricted password challenge.
func SSHAuth(mode, kind, secret string) ([]ssh.AuthMethod, error) {
	switch kind {
	case "password":
		if secret != "" {
			if ModelDriver(mode) == NvidiaSN2010 {
				return []ssh.AuthMethod{onyx.OnyxPassword(secret), ssh.Password(secret)}, nil
			}
			return []ssh.AuthMethod{ssh.Password(secret)}, nil
		}
	case "key":
		signer, err := ssh.ParsePrivateKey([]byte(secret))
		if err == nil {
			return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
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
