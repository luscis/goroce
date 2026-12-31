package transport

import (
	"context"
	"errors"
	"io"
	"net"

	"golang.org/x/crypto/ssh"
)

// SwitchConfig selects one transport for every operation on a switch.
// The zero value uses the controller's OpenSSH configuration.
type SwitchConfig struct {
	OpenSSH OpenSSH
	SSH     *ssh.ClientConfig
	telnet  *telnetLogin
}

type telnetLogin struct{ user, password string }

func TelnetConfig(user, password string) SwitchConfig {
	return SwitchConfig{telnet: &telnetLogin{user, password}}
}

func (c SwitchConfig) Protocol() string {
	if c.telnet != nil {
		return "telnet"
	}
	return "ssh"
}

// Stream returns a bound connection. Its owner controls deadlines and close.
func (c SwitchConfig) Stream(ctx context.Context, address string) (net.Conn, io.Writer, io.Reader, error) {
	if c.telnet != nil {
		return c.telnet.connect(ctx, address)
	}
	if c.SSH == nil {
		return nil, nil, nil, errors.New("missing switch credentials")
	}
	return SSHStream(ctx, address, c.SSH, "")
}
