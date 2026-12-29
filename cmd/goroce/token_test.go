package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/luscis/goroce/internal/tokenfile"
)

func TestLocalTokenReset(t *testing.T) {
	file := filepath.Join(t.TempDir(), "controller.token")
	t.Setenv("GOROCE_TOKEN_FILE", file)
	if err := tokenCommand([]string{"recover", "-port", "8080"}); err != nil {
		t.Fatal(err)
	}
	secret, err := tokenfile.Load("", 8080, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []string{"rotate", "recover", "reset"} {
		if err = tokenCommand([]string{action, "-token-file", file}); err != nil {
			t.Fatal(err)
		}
		next, err := tokenfile.Load("", 8080, false)
		if err != nil || next == secret {
			t.Fatalf("%s failed", action)
		}
		secret = next
	}
	if info, err := os.Stat(file); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("token permissions")
	}
	link := file + ".link"
	if err = os.Symlink(file, link); err != nil {
		t.Fatal(err)
	}
	if tokenfile.Reset(link) == nil {
		t.Fatal("replaced symlink")
	}
}
