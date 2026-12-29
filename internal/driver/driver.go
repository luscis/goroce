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

const (
	LinuxSSH = "linux-ssh"

	Cisco93180   = "cisco-93180yc-fx3"
	NvidiaSN2010 = "nvidia-msn2010-cb2f"
)

// ModelDriver resolves legacy inventory names without changing stored
// driver IDs, which are also part of the saved policy identity.
func ModelDriver(mode string) string {
	switch mode {
	case "onyx-ssh":
		return NvidiaSN2010
	case "nxos-ssh":
		return Cisco93180
	}
	return mode
}

func HasSwitchQoS(mode string) bool {
	switch ModelDriver(mode) {
	case Cisco93180, NvidiaSN2010:
		return true
	}
	return false
}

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
	switch ModelDriver(mode) {

	case LinuxSSH:
		return linux.New(transport.NewShell(target, target, config)), nil
	case "sonic-ssh":
		return sonic.New(transport.NewShell(target, target, config)), nil
	case Cisco93180:
		return nxos.New(target, config), nil
	case NvidiaSN2010:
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
