package driver

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver/internal/transport"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// InspectSSH keeps alias-based public key login separate from direct password
// login. Never pass a password to an external program or accept a new host key.
func InspectSSH(mode, target, user, password, file string, stderr io.Writer) (Driver, error) {
	if login, host, ok := strings.Cut(target, "@"); ok {
		if login == "" || (user != "" && login != user) {
			return nil, errors.New("invalid or conflicting SSH usernames")
		}
		user, target = login, host
	}
	if file != "" {
		path, err := filepath.Abs(file)
		if err != nil {
			return nil, err
		}
		file = path
	}
	if password == "" && mode != "fakenos" {
		if user != "" {
			target = user + "@" + target
		}
		if file != "" {
			if _, err := os.Stat(file); err != nil {
				return nil, err
			}
		}
		return openAlias(mode, target, transport.OpenSSH{KnownHosts: file, Stderr: stderr})
	}
	if mode == "fakenos" && password == "" {
		if user == "" && file == "" {
			return Open(mode, target)
		}
		if user == "" {
			user = os.Getenv("GOROCE_FAKENOS_USER")
		}
		password = os.Getenv("GOROCE_FAKENOS_PASSWORD")
		if file == "" {
			file = os.Getenv("GOROCE_FAKENOS_KNOWN_HOSTS")
		}
	}
	if user == "" || password == "" {
		return nil, errors.New("SSH password authentication requires a username (-ssh-user or user@host) and a non-empty password")
	}
	if mode == "linux-inventory" {
		mode = LinuxSSH
	}
	if net.ParseIP(target) != nil || !strings.Contains(target, ":") {
		target = net.JoinHostPort(target, "22")
	}
	host, port, err := net.SplitHostPort(target)
	n, portErr := strconv.ParseUint(port, 10, 16)
	if err != nil || host == "" || strings.ContainsAny(host, "@ \r\n\t") || portErr != nil || n == 0 {
		return nil, errors.New("expected SSH host, host:port or [IPv6]:port")
	}
	if file == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		file = filepath.Join(home, ".ssh", "known_hosts")
	}
	check, err := knownhosts.New(file)
	if err != nil {
		return nil, fmt.Errorf("SSH known_hosts: %w", err)
	}
	auth, err := SSHAuth(mode, "password", password)
	if err != nil {
		return nil, err
	}
	cfg := &ssh.ClientConfig{User: user, Auth: auth, HostKeyCallback: func(addr string, remote net.Addr, key ssh.PublicKey) error {
		if err := check(addr, remote, key); err != nil {
			return fmt.Errorf("%s (%s %s, %s): %w", addr, key.Type(), ssh.FingerprintSHA256(key), file, err)
		}
		return nil
	}}
	return newDriver(mode, target, transport.SwitchConfig{SSH: cfg})
}
