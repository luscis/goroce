package cli

import (
	"errors"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLocalClient(t *testing.T) {
	token := strings.Repeat("a", 43)
	path := filepath.Join(t.TempDir(), "local.token")
	if err := os.WriteFile(path, []byte(token), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOROCE_URL", "https://example.org")
	t.Setenv("GOROCE_TOKEN", "remote")
	t.Setenv("GOROCE_TOKEN_FILE", path)
	fs := flag.NewFlagSet("local", flag.ContinueOnError)
	local := LocalFlags(fs)
	if err := fs.Parse([]string{"-port", "18082"}); err != nil {
		t.Fatal(err)
	}
	client, err := local.Client(20 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	r, err := client.Request("POST", "/join-scripts", []byte("[]"))
	if err != nil {
		t.Fatal(err)
	}
	if r.URL.String() != "http://127.0.0.1:18082/api/v1/join-scripts" || r.Header.Get("Authorization") != "Bearer "+token || r.Header.Get("X-GoRoCE-Client") != "cli" || r.Header.Get("Content-Type") != "application/json" {
		t.Fatal("local CLI request used incorrect endpoint or headers")
	}
}

func TestWritePrivate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "node.py")
	failed := errors.New("download interrupted")
	err := WritePrivate(path, func(f *os.File) error {
		if _, err := f.WriteString("partial"); err != nil {
			return err
		}
		return failed
	})
	if !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if _, err = os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("partial download was retained")
	}
	if err = WritePrivate(path, func(f *os.File) error { return f.Chmod(0700) }); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0700 {
		t.Fatal("script permissions", err)
	}
	err = WritePrivate(path, func(*os.File) error { t.Fatal("issued a second download"); return nil })
	if !os.IsExist(err) {
		t.Fatal("existing output not protected", err)
	}
}
