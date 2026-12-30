package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func inspect(fs *flag.FlagSet, args []string) error {
	mode := fs.String("driver", "", "linux-ssh, fakenos, nvidia-msn2010-cb2f, cisco-93180yc-fx3, maipu-nss5820-54xqfp, huawei-s5720s-28p-si-ac, h3c-comware7, networkos-e550-24t16x or sonic-ssh")
	protocol := fs.String("protocol", "", "Switch connection protocol (ssh or telnet)")
	target := fs.String("target", "", "SSH host or alias, host:port for FakeNOS, or Telnet host[:port]")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if *mode == "" || *target == "" || fs.NArg() != 0 {
		return fmt.Errorf("Usage  goroce %s", topics["inspect"].usage)
	}
	var d driver.Driver
	var e error
	if *protocol == "" {
		*protocol = driver.DefaultSwitchProtocol(*mode)
	}
	switch *protocol {
	case "telnet":
		d, e = driver.WithTelnet(*mode, *target, os.Getenv("GOROCE_TELNET_USER"), os.Getenv("GOROCE_TELNET_PASSWORD"))
	case "ssh":
		d, e = driver.Open(*mode, *target)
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
		return e
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"capabilities": d.Capabilities(), "snapshot": snap})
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
