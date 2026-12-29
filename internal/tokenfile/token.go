package tokenfile

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const DefaultDays = 30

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

func writeToken(f *os.File) (string, int64, error) {
	var key [32]byte
	issued := time.Now().Unix()
	var value string
	_, err := rand.Read(key[:])
	if err == nil {
		value = fmt.Sprintf("gr1.%d.%s", issued, base64.RawURLEncoding.EncodeToString(key[:]))
		_, err = fmt.Fprintln(f, value)
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return value, issued, err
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
			if _, _, e = writeToken(f); e != nil {
				os.Remove(path)
				return "", e
			}
		} else if !os.IsExist(e) {
			return "", e
		}
	}
	value, _, err := Read(path)
	return value, err
}

// Read the private file on each authentication so an atomic rotation is
// effective without a restart. Never take the issue time from a request.
func Read(path string) (string, time.Time, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return "", time.Time{}, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", time.Time{}, fmt.Errorf("device token requires a private file (chmod 600): %s", path)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", time.Time{}, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || opened.Mode().Perm()&0077 != 0 {
		return "", time.Time{}, fmt.Errorf("token file changed while opening %s", path)
	}
	b, err := io.ReadAll(f)
	if err != nil {
		return "", time.Time{}, err
	}
	token := strings.TrimSpace(string(b))
	if !bearerValue.MatchString(token) {
		return "", time.Time{}, fmt.Errorf("invalid device token in %s", path)
	}
	// Existing single-line tokens have no embedded issue time.
	issued := opened.ModTime()
	if rest, ok := strings.CutPrefix(token, "gr1."); ok {
		stamp, secret, found := strings.Cut(rest, ".")
		t, e := strconv.ParseInt(stamp, 10, 64)
		if !found || e != nil || t <= 0 || t > time.Now().Unix() || len(secret) != 43 {
			return "", time.Time{}, fmt.Errorf("invalid token file %s", path)
		}
		issued = time.Unix(t, 0)
	}
	return token, issued, nil
}

func Reset(path string) error {
	_, _, err := Rotate(path)
	return err
}

// Rotate returns only the value written by this call. Never read the secret
// back from the shared pathname after another process could have replaced it.
func Rotate(path string) (string, int64, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", 0, err
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
			return "", 0, fmt.Errorf("refusing to replace non-private or non-regular file %s", path)
		}
	} else if !os.IsNotExist(err) {
		return "", 0, err
	}
	tmp, err := os.CreateTemp(dir, ".goroce-token-*")
	if err != nil {
		return "", 0, err
	}
	defer os.Remove(tmp.Name())
	value, issued, err := writeToken(tmp)
	if err != nil {
		return "", 0, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return "", 0, err
	}
	return value, issued, nil
}
