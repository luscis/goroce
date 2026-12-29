package transport

import (
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"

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
	check, err := hostChecker(file)
	if err != nil {
		return nil, ErrHostTrust
	}
	config := &ssh.ClientConfig{User: user, Auth: auth, HostKeyCallback: func(host string, remote net.Addr, key ssh.PublicKey) error {
		err := check(host, remote, key)
		if err == nil {
			return nil
		}
		var mismatch *knownhosts.KeyError
		if !errors.As(err, &mismatch) {
			return ErrHostTrust
		}
		return &HostKeyError{Target: host, Algorithm: key.Type(), Fingerprint: ssh.FingerprintSHA256(key),
			Changed: len(mismatch.Want) > 0, file: file, remote: remote, key: key}
	}}
	return config, nil
}

// Retain only the host key presented by the SSH handshake, never a client-supplied key.
type HostKeyError struct {
	Target, Algorithm, Fingerprint string
	Changed                        bool
	file                           string
	remote                         net.Addr
	key                            ssh.PublicKey
}

func (e *HostKeyError) Error() string { return ErrHostTrust.Error() }
func (e *HostKeyError) Unwrap() error { return ErrHostTrust }

func hostChecker(file string) (ssh.HostKeyCallback, error) {
	check, err := knownhosts.New(file)
	if errors.Is(err, os.ErrNotExist) {
		return func(string, net.Addr, ssh.PublicKey) error { return &knownhosts.KeyError{} }, nil
	}
	return check, err
}

var hostFileMu sync.Mutex

// Trust rechecks the live file before adding a first key. A changed, revoked
// or malformed entry must be resolved outside of the enrollment flow.
func (e *HostKeyError) Trust() error {
	hostFileMu.Lock()
	defer hostFileMu.Unlock()
	if e.Changed || e.key == nil {
		return ErrHostTrust
	}
	if _, cert := e.key.(*ssh.Certificate); cert {
		return ErrHostTrust
	}
	check, err := hostChecker(e.file)
	if err != nil {
		return err
	}
	err = check(e.Target, e.remote, e.key)
	if err == nil {
		return nil
	}
	var mismatch *knownhosts.KeyError
	if !errors.As(err, &mismatch) || len(mismatch.Want) != 0 {
		return ErrHostTrust
	}
	if err = os.MkdirAll(filepath.Dir(e.file), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(e.file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err = file.WriteString("\n" + knownhosts.Line([]string{e.Target}, e.key) + "\n"); err != nil {
		return err
	}
	return file.Sync()
}
