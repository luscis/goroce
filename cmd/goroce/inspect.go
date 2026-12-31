package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"unicode"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
	"golang.org/x/term"
)

func inspect(fs *flag.FlagSet, args []string) error {
	mode := fs.String("driver", "", "linux-ssh, fakenos, nvidia-msn2010-cb2f, cisco-93180yc-fx3, maipu-nss5820-54xqfp, huawei-s5720s-28p-si-ac, h3c-comware7, networkos-e550-24t16x or sonic-ssh")
	protocol := fs.String("protocol", "", "Switch connection protocol (ssh or telnet)")
	target := fs.String("target", "", "SSH host or alias, host:port for FakeNOS, or host[:port] for SSH passwords and Telnet")
	user := fs.String("ssh-user", "", "SSH username (or GOROCE_SSH_USER)")
	prompt := fs.Bool("ssh-password", false, "Prompt for the SSH password without echo (or set GOROCE_SSH_PASSWORD)")
	known := fs.String("known-hosts", "", "Verified OpenSSH known_hosts file (or GOROCE_SSH_KNOWN_HOSTS)")
	// flag.Parse includes invalid boolean values in its error output.
	for _, arg := range args {
		if strings.HasPrefix(arg, "-ssh-password=") || strings.HasPrefix(arg, "--ssh-password=") {
			return errors.New("use -ssh-password without a value to enter the password securely")
		}
	}
	if e := fs.Parse(args); e != nil {
		return e
	}
	if *mode == "" || *target == "" || fs.NArg() != 0 {
		return fmt.Errorf("Usage  goroce %s", topics["inspect"].usage)
	}
	var stderr sshDiagnostic
	var d driver.Driver
	var e error
	if *protocol == "" {
		*protocol = driver.DefaultSwitchProtocol(*mode)
	}
	switch *protocol {
	case "telnet":
		if *user != "" || *prompt || *known != "" {
			return errors.New("SSH options require -protocol ssh")
		}
		d, e = driver.WithTelnet(*mode, *target, os.Getenv("GOROCE_TELNET_USER"), os.Getenv("GOROCE_TELNET_PASSWORD"))
	case "ssh":
		if *user == "" && !strings.Contains(*target, "@") {
			*user = os.Getenv("GOROCE_SSH_USER")
		}
		if *known == "" {
			*known = os.Getenv("GOROCE_SSH_KNOWN_HOSTS")
		}
		password, err := inspectPassword(*prompt)
		if err != nil {
			return err
		}
		d, e = driver.InspectSSH(*mode, *target, *user, password, *known, &stderr)
	default:
		return fmt.Errorf("expected -protocol ssh or telnet")
	}
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), driver.SnapshotTimeout(*mode))
	defer cancel()
	snap, e := d.Snapshot(ctx)
	if e != nil {
		if msg := stderr.message(); msg != "" {
			var exit *exec.ExitError
			if errors.Is(e, io.EOF) || errors.As(e, &exit) {
				return errors.New(msg)
			}
			return fmt.Errorf("%w (ssh: %s)", e, msg)
		}
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"capabilities": d.Capabilities(), "snapshot": snap})
}

func inspectPassword(prompt bool) (string, error) {
	if !prompt {
		password, set := os.LookupEnv("GOROCE_SSH_PASSWORD")
		if set && password == "" {
			return "", errors.New("empty SSH password")
		}
		return password, nil
	}
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("-ssh-password requires a terminal, use GOROCE_SSH_PASSWORD for non-interactive input")
	}
	fmt.Fprint(os.Stderr, "SSH password: ")
	secret, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	defer clear(secret)
	if err != nil {
		return "", err
	}
	if len(secret) == 0 {
		return "", errors.New("empty SSH password")
	}
	return string(secret), nil
}

// Keep the end of OpenSSH stderr, where it reports the final login error.
type sshDiagnostic []byte

func (d *sshDiagnostic) Write(p []byte) (int, error) {
	const limit = 4096
	n := len(p)
	if n >= limit {
		*d = append((*d)[:0], p[n-limit:]...)
	} else {
		if extra := len(*d) + n - limit; extra > 0 {
			*d = (*d)[extra:]
		}
		*d = append(*d, p...)
	}
	return n, nil
}

func (d sshDiagnostic) message() string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' {
			return -1
		}
		return r
	}, string(d)))
}

func check(fs *flag.FlagSet, args []string) error {
	src := fs.String("inventory", "", "Path to the planned topology YAML file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	f, err := os.Open(*src)
	if err != nil {
		return err
	}
	defer f.Close()
	p, err := fabric.Parse(f)
	if err != nil {
		return err
	}
	fmt.Printf("%s: %d hosts, %d switches, %d uplinks\n", p.Name, len(p.Hosts), len(p.Switches), len(p.Uplinks))
	return nil
}
