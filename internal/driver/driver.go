// Package driver exposes the same read-only contract for servers and switches.
package driver

import (
	"errors"
	"fmt"
	"regexp"

	"github.com/luscis/goroce/internal/driver/fakenos"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/linux"
	"github.com/luscis/goroce/internal/driver/nxos"
	"github.com/luscis/goroce/internal/driver/onyx"
	"github.com/luscis/goroce/internal/driver/sonic"
	"golang.org/x/crypto/ssh"
)

const LinuxSSH = "linux-ssh"

var alias = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9._-]*@)?[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// Open uses an OpenSSH alias except for the FakeNOS lab endpoint.
func Open(mode, target string) (Driver, error) {
	if mode == "linux-inventory" {
		mode = LinuxSSH
	}
	if mode == "fakenos" {
		return fakenos.Open(target)
	}
	if !alias.MatchString(target) {
		return nil, fmt.Errorf("expected SSH config alias or hostname")
	}
	return newDriver(mode, target, nil)
}

func newDriver(mode, target string, config *ssh.ClientConfig) (Driver, error) {
	switch mode {
	case LinuxSSH:
		return linux.New(transport.NewShell(target, target, config)), nil
	case "sonic-ssh":
		return sonic.New(transport.NewShell(target, target, config)), nil
	case "nxos-ssh":
		return nxos.New(target, config), nil
	case "onyx-ssh":
		return onyx.New(target, config), nil
	case "fakenos":
		return fakenos.New(target, config), nil
	default:
		if config != nil {
			return nil, errors.New("unsupported SSH driver")
		}
		return nil, fmt.Errorf("unknown driver %q", mode)
	}
}
