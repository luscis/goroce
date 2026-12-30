package driver

import (
	"context"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"golang.org/x/crypto/ssh"
)

type Terminal = transport.Terminal

var ErrTerminalPTY = transport.ErrTerminalPTY
var ErrTerminalShell = transport.ErrTerminalShell

func SSHConsole(ctx context.Context, mode, address, user string, pin ssh.PublicKey, cols, rows int, auth ...ssh.AuthMethod) (Terminal, error) {
	var config *ssh.ClientConfig
	if pin != nil {
		config = &ssh.ClientConfig{User: user, Auth: auth, HostKeyAlgorithms: []string{pin.Type()}, HostKeyCallback: ssh.FixedHostKey(pin)}
	} else {
		var err error
		config, err = transport.ClientConfig(mode, user, auth...)
		if err != nil {
			return nil, err
		}
	}
	return transport.SSHConsole(ctx, address, config, cols, rows)
}

func TelnetConsole(ctx context.Context, address string) (Terminal, error) {
	return transport.TelnetConsole(ctx, address)
}
