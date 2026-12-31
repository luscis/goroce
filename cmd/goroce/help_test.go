package main

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"

	"github.com/luscis/goroce/internal/buildinfo"
)

func TestInspectRequiresDriverAndTarget(t *testing.T) {
	for _, args := range [][]string{
		{"inspect"},
		{"inspect", "-driver", "linux-ssh"},
		{"inspect", "-target", "node-001"},
	} {
		err := runCLI(args)
		if err == nil || !strings.Contains(err.Error(), "inspect -driver DRIVER -target TARGET") {
			t.Errorf("%v: expected inspect usage, got %v", args, err)
		}
	}
}

func TestCLIHelp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("GOROCE_TOKEN_FILE", filepath.Join(dir, "unused.token"))
	output := func(args ...string) string {
		t.Helper()
		f, err := os.CreateTemp(dir, "help")
		if err != nil {
			t.Fatal(err)
		}
		prev := os.Stdout
		os.Stdout = f
		defer func() { os.Stdout = prev; f.Close() }()
		if err := runCLI(args); err != nil && err != flag.ErrHelp {
			t.Fatal(args, err)
		}
		b, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		if strings.IndexFunc(string(b), func(r rune) bool { return unicode.Is(unicode.Han, r) }) >= 0 {
			t.Fatalf("expected English help for %v: %s", args, b)
		}
		return string(b)
	}
	root := output()
	if !strings.HasPrefix(root, "GoRoCE "+buildinfo.Version) || !strings.Contains(root, "Examples") {
		t.Fatal(root)
	}
	for _, alias := range []string{"help", "-h", "--help"} {
		if output(alias) != root {
			t.Fatal(alias)
		}
	}
	for topic := range topics {
		cmd := strings.Fields(topic)
		if !strings.Contains(root, "  "+cmd[0]+" ") {
			t.Fatalf("missing command %s", cmd[0])
		}
		got := output(append([]string{"help"}, cmd...)...)
		if !strings.Contains(got, "goroce "+topic) || !strings.Contains(got, "Examples") || got != output(append(cmd, "--help")...) {
			t.Fatalf("inconsistent help for %q: %s", topic, got)
		}
	}
	rotate := output("help", "token", "rotate")
	for _, alias := range []string{"recover", "reset"} {
		for _, args := range [][]string{{"help", "token", alias}, {"token", "help", alias}, {"token", alias, "--help"}, {"token", alias, "help"}} {
			if got := output(args...); got != rotate {
				t.Fatalf("%v: inconsistent alias help: %s", args, got)
			}
		}
	}
	if _, err := os.Stat(os.Getenv("GOROCE_TOKEN_FILE")); !os.IsNotExist(err) {
		t.Fatal("help wrote a token")
	}
	if got := output("token", "reset"); !strings.Contains(got, "on the next request") {
		t.Fatal("missing live rotation instructions")
	}
	for _, args := range [][]string{{"help", "unknown"}, {"help", "token", "reset", "-port", "9999"}, {"unknown"}} {
		if runCLI(args) == nil {
			t.Fatal("accepted", args)
		}
	}
}
