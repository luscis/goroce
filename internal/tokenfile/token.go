package tokenfile

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var bearerValue = regexp.MustCompile(`^[A-Za-z0-9._~+/-]{32,}={0,2}$`)

func Path(path string, port int) (string, error) {
	if port < 1 || port > 65535 {
		return "", fmt.Errorf("invalid port")
	}
	if path == "" {
		path = os.Getenv("GOROCE_TOKEN_FILE")
	}
	if path == "" {
		root, e := os.UserConfigDir()
		if e != nil {
			return "", e
		}
		path = filepath.Join(root, "GoRoCE", fmt.Sprintf("%d.token", port))
	}
	return path, nil
}

func writeToken(f *os.File) error {
	var key [32]byte
	_, err := rand.Read(key[:])
	if err == nil {
		_, err = fmt.Fprintln(f, base64.RawURLEncoding.EncodeToString(key[:]))
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func Load(path string, port int, create bool) (string, error) {
	path, err := Path(path, port)
	if err != nil {
		return "", err
	}
	if create {
		if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
			return "", e
		}
		f, e := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if e == nil {
			if e = writeToken(f); e != nil {
				os.Remove(path)
				return "", e
			}
		} else if !os.IsExist(e) {
			return "", e
		}
	}
	info, e := os.Lstat(path)
	if e != nil {
		return "", e
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", fmt.Errorf("device token requires a private file (chmod 600): %s", path)
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return "", e
	}
	token := strings.TrimSpace(string(b))
	if !bearerValue.MatchString(token) {
		return "", fmt.Errorf("invalid device token in %s", path)
	}
	return token, nil
}

// Write a complete private file before replacing the previous credential.
func Reset(path string) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return fmt.Errorf("refusing to replace non-private or non-regular file %s", path)
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".goroce-token-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err = writeToken(tmp); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
