// Package driver exposes the same read-only contract for servers and switches.
package driver

import (
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"

	"github.com/luscis/goroce/internal/driver/fakenos"
	"github.com/luscis/goroce/internal/driver/h3c"
	"github.com/luscis/goroce/internal/driver/huawei"
	"github.com/luscis/goroce/internal/driver/internal/transport"
	"github.com/luscis/goroce/internal/driver/linux"
	"github.com/luscis/goroce/internal/driver/maipu"
	"github.com/luscis/goroce/internal/driver/networkos"
	"github.com/luscis/goroce/internal/driver/nxos"
	"github.com/luscis/goroce/internal/driver/onyx"
	"github.com/luscis/goroce/internal/driver/sonic"
)

const (
	LinuxSSH      = "linux-ssh"
	NetworkOSE550 = "networkos-e550-24t16x"
	H3CComware    = "h3c-comware7"
	HuaweiS5720S  = "huawei-s5720s-28p-si-ac"
	MaipuNSS5820  = "maipu-nss5820-54xqfp"
	Cisco93180    = "cisco-93180yc-fx3"
	NvidiaSN2010  = "nvidia-msn2010-cb2f"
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

func SupportsPVID(mode string) bool {
	switch ModelDriver(mode) {
	case H3CComware, HuaweiS5720S, MaipuNSS5820, Cisco93180:
		return true
	}
	return false
}

// DefaultSwitchProtocol preserves the transport of legacy inventories
// and inspect commands that did not specify a protocol.
func DefaultSwitchProtocol(mode string) string {
	if mode == HuaweiS5720S {
		return "telnet"
	}
	return "ssh"
}

func IsSwitch(mode string) bool {
	switch ModelDriver(mode) {
	case NetworkOSE550, H3CComware, HuaweiS5720S, MaipuNSS5820, Cisco93180, NvidiaSN2010, "sonic-ssh", "fakenos":
		return true
	}
	return false
}

func NonFabricDevice(mode, chassis string) bool {
	return mode == H3CComware && h3c.ReadOnly(chassis)
}

func ReadOnlyPorts(mode, chassis string) bool {
	return mode == NetworkOSE550 || NonFabricDevice(mode, chassis)
}

func HasSwitchQoS(mode string) bool {
	switch ModelDriver(mode) {
	case MaipuNSS5820, Cisco93180, NvidiaSN2010:
		return true
	}
	return false
}

var alias = regexp.MustCompile(`^([a-zA-Z0-9][a-zA-Z0-9._-]*@)?[a-zA-Z0-9][a-zA-Z0-9._-]*$`)

// Open uses an OpenSSH alias except for the FakeNOS lab endpoint.
func Open(mode, target string) (Driver, error) {
	return openAlias(mode, target, transport.OpenSSH{})
}

func openAlias(mode, target string, opts transport.OpenSSH) (Driver, error) {
	if mode == "linux-inventory" {
		mode = LinuxSSH
	}
	if mode == "fakenos" {
		return fakenos.Open(target)
	}
	if !alias.MatchString(target) {
		return nil, fmt.Errorf("expected SSH config alias or hostname")
	}
	return newDriver(mode, target, transport.SwitchConfig{OpenSSH: opts})
}

func newDriver(mode, target string, config transport.SwitchConfig) (Driver, error) {
	switch ModelDriver(mode) {
	case NetworkOSE550:
		return networkos.New(target, config), nil
	case HuaweiS5720S:
		return huawei.New(target, config), nil
	case H3CComware:
		return h3c.New(target, config), nil
	case MaipuNSS5820:
		return maipu.New(target, config), nil
	case LinuxSSH:
		return linux.New(config.OpenSSH.NewShell(target, target, config.SSH, false)), nil
	case "sonic-ssh":
		return sonic.New(transport.NewSwitchShell(target, target, config)), nil
	case Cisco93180:
		return nxos.New(target, config), nil
	case NvidiaSN2010:
		return onyx.New(target, config), nil
	case "fakenos":
		return fakenos.New(target, config), nil
	default:
		if config.SSH != nil {
			return nil, errors.New("unsupported SSH driver")
		}
		return nil, fmt.Errorf("unknown driver %q", mode)
	}
}

// WithTelnet requires an explicit model and credentials. Never fall back from SSH.
func WithTelnet(mode, target, user, password string) (Driver, error) {
	if !IsSwitch(mode) {
		return nil, errors.New("unsupported Telnet driver")
	}
	if err := ValidateTelnetLogin(user, password); err != nil {
		return nil, err
	}
	if !strings.Contains(target, ":") || net.ParseIP(target) != nil {
		target = net.JoinHostPort(target, "23")
	}
	return newDriver(mode, target, transport.TelnetConfig(user, password))
}

func ValidateTelnetLogin(user, password string) error {
	if user == "" || password == "" || strings.ContainsFunc(user+password, func(r rune) bool { return r < 32 || r == 127 }) {
		return errors.New("请填写有效的 Telnet 用户名和密码")
	}
	return nil
}
