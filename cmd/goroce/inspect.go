package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/luscis/goroce/internal/driver"
	"github.com/luscis/goroce/internal/fabric"
)

func inspect(fs *flag.FlagSet, args []string) error {
	mode := fs.String("driver", "", "linux-ssh, fakenos, onyx-ssh, nxos-ssh or sonic-ssh")
	target := fs.String("target", "", "SSH host or alias, or host:port for FakeNOS")
	if e := fs.Parse(args); e != nil {
		return e
	}
	if *mode == "" || *target == "" || fs.NArg() != 0 {
		return fmt.Errorf("Usage  goroce %s", topics["inspect"].usage)
	}
	d, e := driver.Open(*mode, *target)
	if e != nil {
		return e
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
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
