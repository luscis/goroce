package controller

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/luscis/goroce/internal/driver"
	"golang.org/x/crypto/hkdf"
	"golang.org/x/crypto/ssh"
)

type controllerIdentity struct {
	private ed25519.PrivateKey
	signer  ssh.Signer
	vault   cipher.AEAD
}

func (i *inventory) loadIdentity(path string) error {
	key, err := controllerKey(path)
	if err != nil {
		return err
	}
	i.private = key
	i.signer, err = ssh.NewSignerFromKey(key)
	if err != nil {
		return err
	}
	var secret [32]byte
	if _, err = io.ReadFull(hkdf.New(sha256.New, key.Seed(), nil, []byte("GoRoCE SSH credentials v1")), secret[:]); err != nil {
		return err
	}
	block, err := aes.NewCipher(secret[:])
	if err != nil {
		return err
	}
	i.vault, err = cipher.NewGCM(block)
	return err
}

func controllerKey(path string) (ed25519.PrivateKey, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return nil, err
	}
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
		if err != nil {
			return nil, err
		}
		_, err = f.Write(key.Seed())
		closeErr := f.Close()
		if err != nil {
			return nil, err
		}
		if closeErr != nil {
			return nil, closeErr
		}
	}
	stat, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !stat.Mode().IsRegular() || stat.Mode().Perm()&0077 != 0 {
		return nil, fmt.Errorf("controller key requires a private file: %s", path)
	}
	seed, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(seed) != ed25519.SeedSize {
		return nil, fmt.Errorf("invalid controller key: %s", path)
	}
	return ed25519.NewKeyFromSeed(seed), nil
}

var sshUser = regexp.MustCompile("^[a-zA-Z0-9_][a-zA-Z0-9_.-]{0,63}$")

var sshHost = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

func managementAddress(target string) (string, error) {
	return deviceAddress("", target)
}

func deviceAddress(mode, target string) (string, error) {
	host, port := target, "22"
	if mode == driver.HuaweiS5720S {
		port = "23"
	}
	if strings.Contains(target, ":") {
		var err error
		host, port, err = net.SplitHostPort(target)
		if err != nil {
			return "", err
		}
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || len(host) > 253 || (!sshHost.MatchString(host) && net.ParseIP(host) == nil) {
		return "", fmt.Errorf("invalid address")
	}
	return net.JoinHostPort(host, strconv.Itoa(n)), nil
}

func (i inventory) openManaged(id, target string) (driver.Driver, error) {
	if i.signer == nil {
		return nil, fmt.Errorf("未配置控制器密钥")
	}
	var raw []byte
	var user string
	var installed bool
	if err := i.db.QueryRow("SELECT username,host_key,EXISTS(SELECT 1 FROM node_installs WHERE id=?) FROM managed_nodes WHERE id=?", id, id).Scan(&user, &raw, &installed); err != nil {
		return nil, err
	}
	host, err := ssh.ParsePublicKey(raw)
	if err != nil {
		return nil, err
	}
	return driver.Managed(target, target, user, host, i.signer, installed), nil
}
