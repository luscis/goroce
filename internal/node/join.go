package node

import (
	_ "embed"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"

	"github.com/luscis/goroce/internal/driver/linux"
)

//go:embed join_check.py
var joinCheck string

func Join(fs *flag.FlagSet, args []string) error {
	local := fs.Bool("local-only", false, "Skip controller notification")
	service := fs.Bool("install-service", false, "Set up goroce.service even during a local Join check")
	install := fs.Bool("install-lldpd", false, "Install and enable lldpd using yum, dnf, apt-get or apt")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 0 {
		return fmt.Errorf("usage: goroce join [--install-lldpd] [--local-only] [--install-service]")
	}
	if runtime.GOOS != "linux" {
		return fmt.Errorf("join checks require a Linux node")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if !*local || *service {
		if err := linux.InstallLocalService(exe); err != nil {
			return fmt.Errorf("install goroce.service: %w", err)
		}
	}
	cmd := exec.Command("python3", "-I", "-u", "-c", joinCheck, exe, strconv.FormatBool(*install))
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Run(); err != nil || *local {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return NotifyJoinScan(home)
}
